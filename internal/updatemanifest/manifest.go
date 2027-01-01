// Package updatemanifest reads, writes, signs and verifies nsgo-update.yaml, the manifest that lists every target's update packages of a release, or of several releases on different release channels ([updates]). nsgo build and nsgo sign updates write a release's, nsgo sign feed merges them into a feed, and the apps that update from it will read it, so it links no YAML library: the manifest is a strict subset of YAML this package reads itself.
//
// The manifest is signed, not each package: its signatures, the last top-level key, cover the exact bytes before their line, and each names its algorithm and its key's ID ([updatekey]). The packages it lists are checked by their size and SHA-256.
//
// [updates]: https://github.com/nsgo-dev/nsgo/blob/main/docs/architecture/updates.md
package updatemanifest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/appcast"
	"github.com/nsgo-dev/nsgo/updater/updatekey"
)

// FileName is the manifest's name, beside the packages it lists.
const FileName = "nsgo-update.yaml"

// Format is the version of the manifest's layout this package reads and writes. A reader refuses a manifest of a newer one, and ignores keys it does not know in one of its own, which later fields of this format add.
const Format = 1

// MaxSize bounds a manifest, whose notes are its largest part.
const MaxSize = 1 << 20

// MaxNotes bounds a release's notes in one language, in bytes, whether the manifest carries them or a file beside it does.
const MaxNotes = 64 << 10

// Kind is how a package installs.
type Kind string

// The kinds a manifest lists.
const (
	// Binary is a standalone desktop executable. No application installer handles it.
	Binary Kind = "binary"
	// DMG is a macOS disk image holding the app.
	DMG Kind = "dmg"
	// Zip is a zip archive holding the macOS app.
	Zip Kind = "zip"
	// Setup is a Windows installer that runs quietly with /S and starts the app again with /RELAUNCH.
	Setup Kind = "setup"
	// Exe is a portable Windows executable that replaces the running one.
	Exe Kind = "exe"
	// Deb is a Debian package for dpkg.
	Deb Kind = "deb"
	// Pacman is an Arch package for pacman.
	Pacman Kind = "pacman"
	// AppImage is an AppImage that replaces the running one.
	AppImage Kind = "appimage"
	// APK is an Android package for its package installer.
	APK Kind = "apk"
)

// kindSystems are the systems each kind installs on.
var kindSystems = map[Kind]string{DMG: "macos", Zip: "macos", Setup: "windows", Exe: "windows", Deb: "linux", Pacman: "linux", AppImage: "linux", APK: "android"}

// Patchable reports whether a copy installed from a package of the kind is the package itself, which a patch from it applies to (Patch): an AppImage, a portable executable and an APK.
func (k Kind) Patchable() bool { return k == AppImage || k == Exe || k == APK }

// System is the system the kind installs on, "" for a kind this package does not know, which a reader skips.
func (k Kind) System() string { return kindSystems[k] }

// Manifest lists one or more releases of an app: a release's own manifest lists it alone, and a feed may list the newest release of each release channel ([Merge]).
type Manifest struct {
	// Name is the app's name as users see it; "" for none.
	Name string
	// App is the app's identifier, nsgo.yaml's id, such as dev.example.hello: a reader that knows its own refuses the manifest of another app, which a key that signs several apps' manifests would otherwise verify (Reader.App). "" names none, as manifests made before it did.
	App string
	// Releases are the releases it lists, in the order it lists them.
	Releases []Release
}

// Release is one release's update.
type Release struct {
	// Version is the release's version, as users see it, and Build its build number, which orders releases.
	Version, Build string
	// Published is when the release was made, which a phased rollout counts from.
	Published time.Time
	// Page is the release's page, "" for none.
	Page string
	// Channel is the release channel it is offered on, "" for the default stream.
	Channel string
	// PhasedRollout is the interval, in whole seconds, between a phased rollout's seven groups; 0 offers it to everyone at once.
	PhasedRollout time.Duration
	// Notes are the release's notes in Markdown, by the BCP 47 tag of the language they are written in, such as zh-Hans, "" for the release's default language; nil for none.
	Notes map[string]Notes
	// Targets lists each target's packages, such as linux_x64's, in the order a reader prefers them.
	Targets map[string][]Package
}

// Package is an update package of a target.
type Package struct {
	// URL is where it downloads from: a path relative to the manifest, an origin-absolute path ("/releases/..."), or an absolute https URL, any of which may carry a query string.
	URL string
	// Size is its length in bytes and SHA256 its digest in lowercase hex.
	Size   int64
	SHA256 string
	Kind   Kind
	// Patches make the package from earlier versions' packages of the same kind (updatepatch), for a copy that is one of them, as a running AppImage, a portable executable or Android's APK is.
	Patches []Patch
}

// Patch is a binary patch that makes its package from another package, the base: a copy whose file has BaseSize bytes and digest BaseSHA256 downloads it, at URL, a path relative to the manifest or an absolute https URL as a package's is, of Size bytes and digest SHA256, instead of the whole package.
type Patch struct {
	URL        string
	Size       int64
	SHA256     string
	BaseSize   int64
	BaseSHA256 string
}

// Notes are a release's notes in one language, in Markdown: the manifest carries their Text, or a File beside it holds them, whose size and SHA-256 the signed manifest pins, so that long notes in many languages keep the manifest small and mirrors serve them as they serve the packages.
type Notes struct {
	Text string
	File NotesFile
}

// NotesFile is a file of a release's notes in one language: URL is a path relative to the manifest, or an absolute https URL, as a package's is, and Size and SHA256 its length and digest.
type NotesFile struct {
	URL    string
	Size   int64
	SHA256 string
}

// Resolve is the file's URL against base, the manifest's own.
func (f NotesFile) Resolve(base *url.URL) (*url.URL, error) {
	return Package{URL: f.URL}.Resolve(base)
}

// Signature is a signature of the manifest.
type Signature struct {
	Algorithm updatekey.Algorithm
	// Key is the ID of the key that made it (updatekey.PublicKey.ID).
	Key   string
	Value []byte
}

// File is a manifest as read.
type File struct {
	Manifest
	// Signed is the bytes the signatures cover: everything before them.
	Signed     []byte
	Signatures []Signature
}

// The names a manifest's fields take, checked by hand rather than with package-level regular expressions, which every Linux and Android app, reading manifests, would compile as it starts.
var (
	// targetName is a target, such as linux_x64: lowercase letters and digits on each side of one underscore.
	targetName = matcher(func(s string) bool {
		os, arch, ok := strings.Cut(s, "_")
		return ok && runs(os, lowerDigit) && runs(arch, lowerDigit)
	})
	// channelName is a release channel: a letter or digit, then letters, digits, periods, hyphens and underscores.
	channelName = matcher(func(s string) bool {
		return s != "" && alnum(s[0]) && runs(s, func(c byte) bool { return alnum(c) || c == '.' || c == '_' || c == '-' })
	})
	// kindName is a package's kind: lowercase letters and digits.
	kindName = matcher(func(s string) bool { return runs(s, lowerDigit) })
	// algName is a signature's algorithm: a lowercase letter or digit, then those and hyphens.
	algName = matcher(func(s string) bool {
		return s != "" && lowerDigit(s[0]) && runs(s, func(c byte) bool { return lowerDigit(c) || c == '-' })
	})
	// languageTag is a BCP 47 language tag, such as zh-Hans or pt-BR: a language of two to eight letters, then subtags of one to eight letters and digits, each after a hyphen; one YAML reads as a boolean, such as no, cannot be a key.
	languageTag = matcher(func(s string) bool {
		lang, rest, _ := strings.Cut(s, "-")
		if len(lang) < 2 || len(lang) > 8 || !runs(lang, alpha) || !validKey(s) {
			return false
		}
		for rest != "" {
			var sub string
			sub, rest, _ = strings.Cut(rest, "-")
			if len(sub) > 8 || !runs(sub, func(c byte) bool { return alnum(c) }) {
				return false
			}
		}
		return !strings.HasSuffix(s, "-")
	})
	// keyID is a key's ID, and sha256Hex a digest: lowercase hex of 16 and 64 digits.
	keyID     = matcher(func(s string) bool { return len(s) == 16 && runs(s, lowerHex) })
	sha256Hex = matcher(func(s string) bool { return len(s) == 64 && runs(s, lowerHex) })
)

// ValidLanguage reports whether tag may name the language of a release's notes: a BCP 47 tag, such as zh-Hans or pt-BR, other than one YAML reads as a boolean, which leaves Norwegian to nb and nn.
func ValidLanguage(tag string) bool { return languageTag.MatchString(tag) }

// matcher has the MatchString method of the regular expression it stands for.
type matcher func(string) bool

func (m matcher) MatchString(s string) bool { return m(s) }

// runs reports whether s is not empty and each of its bytes is one ok takes.
func runs(s string, ok func(byte) bool) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

func lowerDigit(c byte) bool { return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' }
func lowerHex(c byte) bool   { return 'a' <= c && c <= 'f' || '0' <= c && c <= '9' }
func alnum(c byte) bool      { return lowerDigit(c) || 'A' <= c && c <= 'Z' }
func alpha(c byte) bool      { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

// Marshal writes the manifest, unsigned: Sign appends its signatures. It writes the same manifest as the same bytes: a single release's fields at the top level, as a release's own manifest has them, and several releases as a list under releases.
func (m *Manifest) Marshal() ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	w := writer{b: make([]byte, 0, 1024)}
	w.int("", "format", Format)
	if m.Name != "" {
		w.value("", "name", m.Name)
	}
	if m.App != "" {
		w.value("", "app", m.App)
	}
	if len(m.Releases) == 1 {
		m.Releases[0].write(&w, "", "")
	} else {
		w.open("", "releases")
		for _, r := range m.Releases {
			r.write(&w, "  - ", "    ")
		}
	}
	return w.b, nil
}

// write writes the release's fields, the first after first and the others after indent.
func (r *Release) write(w *writer, first, indent string) {
	w.value(first, "version", r.Version)
	w.value(indent, "build", r.Build)
	w.value(indent, "published", r.Published.UTC().Format(time.RFC3339))
	if r.Page != "" {
		w.value(indent, "page", r.Page)
	}
	if r.Channel != "" {
		w.value(indent, "channel", r.Channel)
	}
	if r.PhasedRollout > 0 {
		w.int(indent, "phased_rollout", int64(r.PhasedRollout/time.Second))
	}
	if n, ok := r.Notes[""]; ok {
		if n.File.URL != "" {
			w.open(indent, "notes_file")
			n.File.write(w, indent+"  ")
		} else {
			w.value(indent, "notes", n.Text)
		}
	}
	if tags := slices.DeleteFunc(slices.Sorted(maps.Keys(r.Notes)), func(tag string) bool { return tag == "" }); len(tags) > 0 {
		w.open(indent, "localized_notes")
		for _, tag := range tags {
			if n := r.Notes[tag]; n.File.URL != "" {
				w.open(indent+"  ", tag)
				n.File.write(w, indent+"    ")
			} else {
				w.value(indent+"  ", tag, n.Text)
			}
		}
	}
	w.open(indent, "targets")
	for _, target := range slices.Sorted(maps.Keys(r.Targets)) {
		w.open(indent+"  ", target)
		for _, pkg := range r.Targets[target] {
			w.value(indent+"    - ", "url", pkg.URL)
			w.int(indent+"      ", "size", pkg.Size)
			w.value(indent+"      ", "sha256", pkg.SHA256)
			w.value(indent+"      ", "kind", string(pkg.Kind))
			if len(pkg.Patches) > 0 {
				w.open(indent+"      ", "patches")
				for _, p := range pkg.Patches {
					w.value(indent+"        - ", "url", p.URL)
					w.int(indent+"          ", "size", p.Size)
					w.value(indent+"          ", "sha256", p.SHA256)
					w.int(indent+"          ", "base_size", p.BaseSize)
					w.value(indent+"          ", "base_sha256", p.BaseSHA256)
				}
			}
		}
	}
}

func (f NotesFile) write(w *writer, indent string) {
	w.value(indent, "url", f.URL)
	w.int(indent, "size", f.Size)
	w.value(indent, "sha256", f.SHA256)
}

// validate checks what Marshal writes, as Parse would read it.
func (m *Manifest) validate() error {
	if !utf8.ValidString(m.Name) || !utf8.ValidString(m.App) {
		return errors.New("text that is not UTF-8")
	}
	if len(m.Releases) == 0 {
		return errors.New("no releases")
	}
	for i := range m.Releases {
		r := &m.Releases[i]
		if err := r.validate(); err != nil {
			if len(m.Releases) == 1 {
				return err
			}
			return fmt.Errorf("release %s (build %s): %w", r.Version, r.Build, err)
		}
		for _, other := range m.Releases[:i] {
			if other.Channel == r.Channel && appcast.Compare(other.Build, r.Build) == 0 {
				return fmt.Errorf("two releases of build %s on release channel %q", r.Build, r.Channel)
			}
		}
	}
	return nil
}

func (r *Release) validate() error {
	for _, s := range [4]string{r.Version, r.Build, r.Page, r.Channel} {
		if !utf8.ValidString(s) {
			return errors.New("text that is not UTF-8")
		}
	}
	if r.Version == "" || r.Build == "" {
		return errors.New("no version or build")
	}
	if r.Published.IsZero() {
		return errors.New("no publication date")
	}
	if r.Page != "" && !httpsURL(r.Page) {
		return fmt.Errorf("page %q is not an https URL", r.Page)
	}
	if r.Channel != "" && !channelName.MatchString(r.Channel) {
		return fmt.Errorf("release channel %q: use letters, digits, periods, hyphens and underscores", r.Channel)
	}
	if r.PhasedRollout < 0 || r.PhasedRollout%time.Second != 0 {
		return fmt.Errorf("phased rollout %v is not a whole number of seconds", r.PhasedRollout)
	}
	for _, tag := range slices.Sorted(maps.Keys(r.Notes)) {
		if tag != "" && !languageTag.MatchString(tag) {
			return fmt.Errorf("notes in language %q: name it with a BCP 47 tag, such as zh-Hans, and Norwegian as nb or nn", tag)
		}
		if err := r.Notes[tag].validate(); err != nil {
			if tag == "" {
				return fmt.Errorf("notes: %w", err)
			}
			return fmt.Errorf("notes in %s: %w", tag, err)
		}
	}
	if len(r.Targets) == 0 {
		return errors.New("no targets")
	}
	for target, pkgs := range r.Targets {
		if !targetName.MatchString(target) {
			return fmt.Errorf("target %q", target)
		}
		if len(pkgs) == 0 {
			return fmt.Errorf("%s: no packages", target)
		}
		for _, pkg := range pkgs {
			if err := pkg.validate(); err != nil {
				return fmt.Errorf("%s: %w", target, err)
			}
		}
	}
	return nil
}

func (n Notes) validate() error {
	switch {
	case n.Text != "" && n.File != (NotesFile{}):
		return errors.New("both text and a file")
	case n.File != (NotesFile{}):
		f := n.File
		if !validURL(f.URL) {
			return fmt.Errorf("file URL %q is neither a relative path nor an https URL", f.URL)
		}
		if f.Size <= 0 || f.Size > MaxNotes {
			return fmt.Errorf("%s: size %d is not 1 to %d bytes", f.URL, f.Size, MaxNotes)
		}
		if !sha256Hex.MatchString(f.SHA256) {
			return fmt.Errorf("%s: SHA-256 %q is not 64 lowercase hex digits", f.URL, f.SHA256)
		}
	case n.Text == "":
		return errors.New("empty")
	case len(n.Text) > MaxNotes:
		return fmt.Errorf("%d bytes, more than %d", len(n.Text), MaxNotes)
	case !utf8.ValidString(n.Text):
		return errors.New("text that is not UTF-8")
	}
	return nil
}

func (pkg Package) validate() error {
	if !validURL(pkg.URL) {
		return fmt.Errorf("package URL %q is neither a relative path nor an https URL", pkg.URL)
	}
	if pkg.Size <= 0 {
		return fmt.Errorf("%s: size %d", pkg.URL, pkg.Size)
	}
	if !sha256Hex.MatchString(pkg.SHA256) {
		return fmt.Errorf("%s: SHA-256 %q is not 64 lowercase hex digits", pkg.URL, pkg.SHA256)
	}
	if !kindName.MatchString(string(pkg.Kind)) {
		return fmt.Errorf("%s: kind %q", pkg.URL, pkg.Kind)
	}
	for i, p := range pkg.Patches {
		if err := p.validate(); err != nil {
			return fmt.Errorf("%s: patch %s: %w", pkg.URL, p.URL, err)
		}
		if p.BaseSHA256 == pkg.SHA256 {
			return fmt.Errorf("%s: patch %s: patches the package itself", pkg.URL, p.URL)
		}
		for _, other := range pkg.Patches[:i] {
			if other.BaseSHA256 == p.BaseSHA256 {
				return fmt.Errorf("%s: two patches from base %s", pkg.URL, p.BaseSHA256)
			}
		}
	}
	return nil
}

func (p Patch) validate() error {
	if !validURL(p.URL) {
		return fmt.Errorf("URL %q is neither a relative path nor an https URL", p.URL)
	}
	if p.Size <= 0 || p.BaseSize <= 0 {
		return fmt.Errorf("size %d of a base of %d bytes", p.Size, p.BaseSize)
	}
	if !sha256Hex.MatchString(p.SHA256) || !sha256Hex.MatchString(p.BaseSHA256) {
		return errors.New("a SHA-256 that is not 64 lowercase hex digits")
	}
	return nil
}

// Resolve is the patch's URL against base, the manifest's own.
func (p Patch) Resolve(base *url.URL) (*url.URL, error) {
	return Package{URL: p.URL}.Resolve(base)
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// hasScheme reports whether s starts with an RFC 3986 scheme before "://", so a relative URL carrying "://" in its query (such as "app.tar?from=https://mirror.example/a") is not treated as absolute.
func hasScheme(s string) bool {
	scheme, _, ok := strings.Cut(s, "://")
	if !ok || scheme == "" || !alpha(scheme[0]) {
		return false
	}
	return runs(scheme, func(c byte) bool { return alnum(c) || c == '+' || c == '-' || c == '.' })
}

// validURL reports whether s is an https URL, an origin-absolute path ("/path"), or a relative path, any of which may carry a query string. It rejects non-https schemes, protocol-relative URLs ("//host/..."), fragments, backslashes, whitespace, and "." or ".." path segments.
func validURL(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n#") {
		return false
	}
	if hasScheme(s) {
		u, err := url.Parse(s)
		return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == "" && !strings.Contains(u.Path, "\\")
	}
	if strings.HasPrefix(s, "//") {
		return false
	}
	pathPart, _, _ := strings.Cut(s, "?")
	if strings.Contains(pathPart, "\\") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	p := strings.TrimPrefix(u.Path, "/")
	if p == "" || strings.Contains(u.Path, "\\") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Resolve is pkg's URL against base, the manifest's own.
func (pkg Package) Resolve(base *url.URL) (*url.URL, error) {
	if base == nil {
		return nil, errors.New("updatemanifest: missing base URL")
	}
	if !validURL(pkg.URL) {
		return nil, fmt.Errorf("updatemanifest: invalid URL %q", pkg.URL)
	}
	ref, err := url.Parse(pkg.URL)
	if err != nil {
		return nil, err
	}
	return base.ResolveReference(ref), nil
}

// Parse reads a manifest and its signatures, without verifying them. A manifest lists its one release's fields at the top level, or its releases as a list under releases, never both.
func Parse(data []byte) (*File, error) {
	if len(data) > MaxSize {
		return nil, fmt.Errorf("%s is larger than %d bytes", FileName, MaxSize)
	}
	root, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	f := &File{Signed: data}
	d := decoder{}
	if format := d.int(root, "format", true); d.err == nil && format != Format {
		if format > Format {
			return nil, fmt.Errorf("format %d is newer than %d, which this reads", format, Format)
		}
		return nil, fmt.Errorf("format %d", format)
	}
	m := &f.Manifest
	m.Name = d.str(root, "name", false)
	m.App = d.str(root, "app", false)
	if list := root.get("releases"); list != nil {
		for _, key := range releaseKeys {
			if root.get(key) != nil {
				d.fail(root.get(key), "%s beside releases: a manifest of several releases gives each its own", key)
			}
		}
		for _, item := range d.sequence(list, "releases") {
			if item.kind != mappingNode {
				d.fail(item, "expected a release's mapping")
				break
			}
			m.Releases = append(m.Releases, d.release(item))
		}
	} else {
		m.Releases = []Release{d.release(root)}
	}
	if d.err != nil {
		return nil, d.err
	}
	if i := slices.Index(root.keys, "signatures"); i >= 0 {
		if i != len(root.keys)-1 {
			return nil, &syntaxError{root.values[i].line - 1, "signatures must be the last key"}
		}
		f.Signed = data[:root.starts[i]]
		for _, item := range d.sequence(root.values[i], "signatures") {
			if item.kind != mappingNode {
				d.fail(item, "expected a signature's mapping")
				break
			}
			sig := Signature{Algorithm: updatekey.Algorithm(d.str(item, "algorithm", true)), Key: d.str(item, "key", true)}
			value := d.str(item, "signature", true)
			if d.err != nil {
				break
			}
			if !algName.MatchString(string(sig.Algorithm)) || !keyID.MatchString(sig.Key) {
				d.fail(item, "signature of algorithm %q by key %q", sig.Algorithm, sig.Key)
				break
			}
			if sig.Value, err = base64.StdEncoding.Strict().DecodeString(value); err != nil || len(sig.Value) == 0 {
				d.fail(item, "signature by key %s is not base64", sig.Key)
				break
			}
			f.Signatures = append(f.Signatures, sig)
		}
		if d.err != nil {
			return nil, d.err
		}
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return f, nil
}

// releaseKeys are a release's keys, which a manifest of one release has at its top level.
var releaseKeys = []string{"version", "build", "published", "page", "channel", "phased_rollout", "notes", "notes_file", "localized_notes", "targets"}

// release reads the release whose fields are n's.
func (d *decoder) release(n *node) Release {
	var r Release
	r.Version = d.str(n, "version", true)
	r.Build = d.str(n, "build", true)
	if published := d.str(n, "published", true); d.err == nil {
		var err error
		r.Published, err = time.Parse(time.RFC3339, published)
		if err != nil {
			d.fail(n.get("published"), "published %q is not an RFC 3339 time", published)
		}
	}
	r.Page = d.str(n, "page", false)
	r.Channel = d.str(n, "channel", false)
	if seconds := d.int(n, "phased_rollout", false); seconds > 0 && seconds <= int64(1<<63-1)/int64(time.Second) {
		r.PhasedRollout = time.Duration(seconds) * time.Second
	} else if d.err == nil && n.get("phased_rollout") != nil {
		d.fail(n.get("phased_rollout"), "phased_rollout %d is not a positive number of seconds", seconds)
	}
	notes := map[string]Notes{}
	if text := d.str(n, "notes", false); text != "" {
		notes[""] = Notes{Text: text}
	}
	if v := n.get("notes_file"); v != nil {
		if _, ok := notes[""]; ok {
			d.fail(v, "notes beside notes_file: give the default notes once")
		}
		notes[""] = Notes{File: d.notesFile(v, "notes_file")}
	}
	if v := n.get("localized_notes"); v != nil {
		if v.kind != mappingNode {
			d.fail(v, "localized_notes: expected a mapping of languages")
		} else {
			for i, tag := range v.keys {
				if item := v.values[i]; item.kind == scalarNode {
					notes[tag] = Notes{Text: d.str(v, tag, true)}
				} else {
					notes[tag] = Notes{File: d.notesFile(item, tag)}
				}
			}
		}
	}
	if len(notes) > 0 {
		r.Notes = notes
	}
	if targets := d.mapping(n, "targets"); targets != nil {
		r.Targets = map[string][]Package{}
		for i, target := range targets.keys {
			pkgs := d.sequence(targets.values[i], target)
			for _, item := range pkgs {
				if item.kind != mappingNode {
					d.fail(item, "%s: expected a package's mapping", target)
					break
				}
				pkg := Package{
					URL: d.str(item, "url", true), Size: d.int(item, "size", true), SHA256: d.str(item, "sha256", true), Kind: Kind(d.str(item, "kind", true)),
				}
				if v := item.get("patches"); v != nil {
					for _, p := range d.sequence(v, "patches") {
						if p.kind != mappingNode {
							d.fail(p, "patches: expected a patch's mapping")
							break
						}
						pkg.Patches = append(pkg.Patches, Patch{
							URL: d.str(p, "url", true), Size: d.int(p, "size", true), SHA256: d.str(p, "sha256", true),
							BaseSize: d.int(p, "base_size", true), BaseSHA256: d.str(p, "base_sha256", true),
						})
					}
				}
				r.Targets[target] = append(r.Targets[target], pkg)
			}
		}
	}
	return r
}

// notesFile reads the notes file whose fields are n's, the value of key.
func (d *decoder) notesFile(n *node, key string) NotesFile {
	if n.kind != mappingNode {
		d.fail(n, "%s: expected a file's url, size and sha256", key)
		return NotesFile{}
	}
	return NotesFile{URL: d.str(n, "url", true), Size: d.int(n, "size", true), SHA256: d.str(n, "sha256", true)}
}

// decoder reads typed values from the nodes, keeping its first error.
type decoder struct{ err error }

func (d *decoder) fail(n *node, format string, args ...any) {
	if d.err == nil {
		d.err = &syntaxError{n.line, fmt.Sprintf(format, args...)}
	}
}

func (d *decoder) field(m *node, key string, required bool) *node {
	v := m.get(key)
	if v == nil && required {
		d.fail(m, "no %s", key)
	}
	return v
}

func (d *decoder) str(m *node, key string, required bool) string {
	v := d.field(m, key, required)
	if v == nil {
		return ""
	}
	if v.kind != scalarNode || (v.plain && plainInt(v.text)) {
		d.fail(v, "%s: expected a string", key)
		return ""
	}
	return v.text
}

func (d *decoder) int(m *node, key string, required bool) int64 {
	v := d.field(m, key, required)
	if v == nil {
		return 0
	}
	if v.kind != scalarNode || !v.plain || !plainInt(v.text) {
		d.fail(v, "%s: expected an integer", key)
		return 0
	}
	n, _ := strconv.ParseInt(v.text, 10, 64)
	return n
}

func (d *decoder) mapping(m *node, key string) *node {
	v := d.field(m, key, true)
	if v != nil && v.kind != mappingNode {
		d.fail(v, "%s: expected a mapping", key)
		return nil
	}
	return v
}

func (d *decoder) sequence(v *node, key string) []*node {
	if v.kind != sequenceNode {
		d.fail(v, "%s: expected a list", key)
		return nil
	}
	return v.values
}

// Sign appends signatures of signed, a manifest Marshal wrote, by each key to those it already has, replacing one a key made before.
func Sign(signed []byte, have []Signature, keys ...updatekey.SecretKey) ([]byte, error) {
	sigs := slices.Clone(have)
	for _, key := range keys {
		value, err := key.Sign(signed)
		if err != nil {
			return nil, err
		}
		pub := key.Public()
		sig := Signature{Algorithm: pub.Algorithm(), Key: pub.ID(), Value: value}
		if i := slices.IndexFunc(sigs, func(s Signature) bool { return s.Key == sig.Key }); i >= 0 {
			sigs[i] = sig
		} else {
			sigs = append(sigs, sig)
		}
	}
	if len(sigs) == 0 {
		return slices.Clone(signed), nil
	}
	w := writer{b: make([]byte, 0, len(signed)+128*len(sigs)+16)}
	w.b = append(w.b, signed...)
	w.open("", "signatures")
	for _, sig := range sigs {
		w.value("  - ", "algorithm", string(sig.Algorithm))
		w.value("    ", "key", sig.Key)
		w.value("    ", "signature", base64.StdEncoding.EncodeToString(sig.Value))
	}
	return w.b, nil
}

// Errors Verify returns.
var (
	ErrUnsigned  = errors.New("the manifest is unsigned")
	ErrUntrusted = errors.New("no signature by a trusted key")
)

// Verify checks the manifest's signatures against the trusted keys: each signature by one of them must verify, and at least one must be there. Signatures by other keys, or of algorithms this does not know, are left alone, so that a manifest can carry signatures for clients that trust other keys.
func (f *File) Verify(keys ...updatekey.PublicKey) error {
	if len(f.Signatures) == 0 {
		return ErrUnsigned
	}
	verified := false
	for _, sig := range f.Signatures {
		i := slices.IndexFunc(keys, func(k updatekey.PublicKey) bool { return k.ID() == sig.Key })
		if i < 0 {
			continue
		}
		key := keys[i]
		if sig.Algorithm != key.Algorithm() {
			return fmt.Errorf("the signature by key %s is %s, but the key is %s", sig.Key, sig.Algorithm, key.Algorithm())
		}
		if !key.Verify(f.Signed, sig.Value) {
			return fmt.Errorf("the %s signature by key %s does not verify", sig.Algorithm, sig.Key)
		}
		verified = true
	}
	if !verified {
		return ErrUntrusted
	}
	return nil
}
