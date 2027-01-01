package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// resourcesDir is the directory beside nsgo.yaml whose files packages
// carry, unless nsgo.yaml's resources lists others. Files the project keeps
// but does not ship, such as its icons, go in assets instead.
const resourcesDir = "resources"

// copyResources copies the app's resources directory into root, the
// package's resource root, where "asset:" images resolve. An executable
// stays executable, for programs the app ships and starts.
func copyResources(p *project, root string) error {
	return walkResourcesFiltered(p, nil, func(rel string, data []byte, mode fs.FileMode) error {
		if (p.channel() == channelSteam || p.steamDevelopment()) && strings.EqualFold(path.Base(rel), steamAppIDFile) {
			return nil
		}
		return writeResource(root, rel, data, mode)
	})
}

// copyQuickLookResources copies only the app resources matching ql.Resources
// into a QuickLook extension's Contents/Resources. When ql.Resources is nil
// (omitted), all of resources/ is copied; an explicit empty list copies none
// without reading app resources from disk.
func copyQuickLookResources(p *project, ql *projectcfg.QuickLook, root string) error {
	if ql != nil && ql.Resources != nil && len(ql.Resources) == 0 {
		return nil
	}
	var excluded func(root, rel string) bool
	if ql != nil && ql.Resources != nil {
		excluded = func(_, rel string) bool { return !ql.IncludesResource(rel) }
	}
	return walkResourcesFiltered(p, excluded, func(rel string, data []byte, mode fs.FileMode) error {
		if (p.channel() == channelSteam || p.steamDevelopment()) && strings.EqualFold(path.Base(rel), steamAppIDFile) {
			return nil
		}
		return writeResource(root, rel, data, mode)
	})
}

// copyMobileResources is copyResources for a phone's package.
func copyMobileResources(p *project, root string) error {
	return walkResourcesFiltered(p, p.excludeMobileResource, func(rel string, data []byte, mode fs.FileMode) error {
		return writeResource(root, rel, data, mode)
	})
}

func writeResource(root, rel string, data []byte, mode fs.FileMode) error {
	out := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, data, mode); err != nil {
		return err
	}
	// WriteFile keeps the mode of a file that was there.
	return os.Chmod(out, mode)
}

func resourceMode(info fs.FileInfo) fs.FileMode {
	if info.Mode()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// walkMobileResources is walkResources without what nsgo.yaml's
// mobile.exclude_resources leaves out of phones' packages.
func walkMobileResources(p *project, f func(rel string, data []byte) error) error {
	return walkResourcesFiltered(p, p.excludeMobileResource, func(rel string, data []byte, _ fs.FileMode) error {
		return f(rel, data)
	})
}

func (p *project) excludeMobileResource(root, rel string) bool {
	if p.inAssetPack(filepath.Join(root, filepath.FromSlash(rel))) {
		return true
	}
	for _, out := range p.Mobile.ExcludeResources {
		if out = strings.Trim(out, "/"); rel == out || strings.HasPrefix(rel, out+"/") {
			return true
		}
	}
	for _, out := range p.androidExtraExcludes {
		if out = strings.Trim(out, "/"); rel == out || strings.HasPrefix(rel, out+"/") {
			return true
		}
	}
	return false
}

// resourceRoots are the directories whose files the app's packages carry.
func (p *project) resourceRoots() []string {
	if p.Resources != nil {
		return p.Resources
	}
	if p.resourceDir != "" {
		return []string{p.resourceDir}
	}
	return []string{filepath.Join(p.Dir, resourcesDir)}
}

// checkResources refuses resources that no package could carry, without
// reading the files, for commands that package nothing. Only a list in
// nsgo.yaml can hold a file twice.
func (p *project) checkResources() error {
	if p.Resources == nil {
		return nil
	}
	return walkResourcesFiltered(p, func(_, _ string) bool { return true }, func(string, []byte, fs.FileMode) error { return nil })
}

// walkResources calls f with each file under the app's resources
// directories, by its slash-separated path inside its own.
func walkResources(p *project, f func(rel string, data []byte) error) error {
	return walkResourcesFiltered(p, nil, func(rel string, data []byte, _ fs.FileMode) error {
		return f(rel, data)
	})
}

// walkResourcesFiltered is walkResources without the files excluded names by
// their directory and path inside it. Two directories with the same file are
// an error even if it is excluded, so every target refuses the same lists.
func walkResourcesFiltered(p *project, excluded func(root, rel string) bool, f func(string, []byte, fs.FileMode) error) error {
	visit := func(rel, name string, file *os.File, info fs.FileInfo, allowed bool) error {
		var buf bytes.Buffer
		if size := info.Size(); size > 0 && size <= int64(math.MaxInt-bytes.MinRead) {
			buf.Grow(int(size) + bytes.MinRead)
		}
		if _, err := buf.ReadFrom(file); err != nil {
			return err
		}
		data := buf.Bytes()
		if !allowed && privateKeyHeader.Match(data) {
			return credentialResourceError(name, "contains a PEM private-key header")
		}
		return f(rel, data, resourceMode(info))
	}
	type source struct{ root, name string }
	sources := map[string]source{}
	for _, root := range p.resourceRoots() {
		filter := func(rel, name string) (bool, error) {
			if rel == noticesName && p.thirdPartyNotices != "" {
				return false, fmt.Errorf("%s is reserved for generated license notices", name)
			}
			// macOS and Windows keep one of two names that differ only in case.
			key := strings.ToLower(rel)
			if other, ok := sources[key]; ok && other.root != root {
				return false, fmt.Errorf("resources %q and %q ship at the same path; rename or remove one", other.name, name)
			}
			sources[key] = source{root, name}
			return excluded != nil && excluded(root, rel), nil
		}
		if err := p.walkResourceDir(root, p.Resources == nil, filter, visit); err != nil {
			return err
		}
	}
	if p.thirdPartyNotices != "" {
		return f(noticesName, []byte(p.thirdPartyNotices), 0o644)
	}
	return nil
}

// walkResourceDir visits vetted regular files through an open directory
// tree. Names in errors and the allowlist are relative to nsgo.yaml.
func (p *project) walkResourceDir(src string, optional bool, filter func(rel, name string) (bool, error), visit func(rel, name string, file *os.File, info fs.FileInfo, allowed bool) error) error {
	base := p.Dir
	if p.resourceDir != "" {
		base = filepath.Dir(p.resourceDir)
	}
	prefix, err := filepath.Rel(base, src)
	allow := p.Build.AllowResources
	name := "."
	if err != nil || !filepath.IsLocal(prefix) {
		// Explicit resource and asset pack directories may be outside the
		// project, but project-relative exceptions never apply to them.
		name = filepath.ToSlash(filepath.Dir(src))
		if up, err := filepath.Rel(base, filepath.Dir(src)); err == nil {
			name = filepath.ToSlash(up)
		}
		base, prefix = filepath.Dir(src), filepath.Base(src)
		allow = nil
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer func() { root.Close() }()
	for part := range strings.SplitSeq(filepath.ToSlash(prefix), "/") {
		if part == "." {
			continue
		}
		name = path.Join(name, part)
		next, err := openResourceDir(root, part, name)
		if optional && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		root.Close()
		root = next
		if hiddenResource(part) && !allowsResource(allow, name, true) {
			if optional {
				return nil
			}
			return fmt.Errorf("resource %q is a dot-directory, which packages leave out", name)
		}
	}
	return walkResourceTree(root, name, "", allow, filter, visit)
}

func openResourceDir(root *os.Root, part, name string) (*os.Root, error) {
	info, err := root.Lstat(part)
	if err != nil {
		return nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, resourceLinkError(name)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("resource %q must be a directory", name)
	}
	child, err := root.OpenRoot(part)
	if err != nil {
		return nil, fmt.Errorf("opening resource %q: %w", name, err)
	}
	opened, err := child.Stat(".")
	if err == nil && !os.SameFile(info, opened) {
		err = fmt.Errorf("resource directory %q changed during packaging", name)
	}
	if err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

func walkResourceTree(root *os.Root, prefix, dir string, allow []string, filter func(rel, name string) (bool, error), visit func(rel, name string, file *os.File, info fs.FileInfo, allowed bool) error) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("reading resource directory %q: %w", path.Join(prefix, dir), err)
	}
	for _, entry := range entries {
		part := entry.Name()
		rel := path.Join(dir, part)
		name := path.Join(prefix, rel)
		if entry.Type()&fs.ModeSymlink != 0 {
			return resourceLinkError(name)
		}
		allowed := allowsResource(allow, name, entry.IsDir())
		if hiddenResource(part) && !allowed {
			continue
		}
		if entry.IsDir() {
			child, err := openResourceDir(root, part, name)
			if err != nil {
				return err
			}
			err = walkResourceTree(child, prefix, rel, allow, filter, visit)
			child.Close()
			if err != nil {
				return err
			}
			continue
		}
		if filter != nil {
			skip, err := filter(rel, name)
			if err != nil {
				return err
			}
			if skip {
				continue
			}
		}
		if !allowed && credentialResourceName(part) {
			return credentialResourceError(name, "has a credential-like filename")
		}
		if err := visitResourceFile(root, part, name, func(file *os.File, info fs.FileInfo) error {
			return visit(rel, name, file, info, allowed)
		}); err != nil {
			return err
		}
	}
	return nil
}

func visitResourceFile(root *os.Root, part, name string, visit func(*os.File, fs.FileInfo) error) error {
	info, err := root.Lstat(part)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return resourceLinkError(name)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("resource %q must be a regular file", name)
	}
	file, err := root.Open(part)
	if err != nil {
		return fmt.Errorf("opening resource %q: %w", name, err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	// The root stops escapes during open. Compare the opened file with the
	// entry inspected above before consuming bytes, and use its own mode.
	if !os.SameFile(info, opened) {
		return fmt.Errorf("resource %q changed during packaging", name)
	}
	return visit(file, opened)
}

// allowsResource reports whether build.allow_resources names the file or
// directory name. A directory matches with or without a trailing slash.
func allowsResource(allow []string, name string, dir bool) bool {
	return slices.Contains(allow, name) || dir && slices.Contains(allow, name+"/")
}

func hiddenResource(part string) bool {
	return strings.HasPrefix(part, ".")
}

func credentialResourceName(name string) bool {
	name = strings.ToLower(name)
	switch path.Ext(name) {
	case ".pem", ".key", ".p8", ".p12", ".pfx", ".jks", ".keystore":
		return true
	}
	return name == "credentials.json" || strings.HasPrefix(name, "id_rsa") || strings.HasPrefix(name, "id_ed25519") ||
		strings.HasPrefix(name, "service-account") && strings.HasSuffix(name, ".json")
}

var privateKeyHeader = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9-]+ )*PRIVATE KEY-----`)

func resourceLinkError(name string) error {
	return fmt.Errorf("resource %q is a symbolic link; remove it or replace it with a regular file or directory", name)
}

func credentialResourceError(name, reason string) error {
	if !fs.ValidPath(name) {
		// build.allow_resources takes only paths inside the project.
		return fmt.Errorf("resource %q %s; move it out of the packaged directory", name, reason)
	}
	return fmt.Errorf("resource %q %s; move it out of the packaged directory or, only if safe to ship, list the exact file under build.allow_resources in nsgo.yaml", name, reason)
}
