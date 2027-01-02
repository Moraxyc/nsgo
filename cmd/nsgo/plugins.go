package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/filelock"
	projectcfg "github.com/nsgo-dev/nsgo/project"
	"github.com/nsgo-dev/nsgo/toolplugin"
	"go.yaml.in/yaml/v3"
)

// Tool plugins are Go tools the app's module pins in go.mod and nsgo.yaml enables under plugins, which nsgo runs at points of build, dev, check and test, speaking package toolplugin's protocol: nsgo-tsx's (github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx) compiles an app's TSX into its builds that way, so the tool links none of it (docs/architecture/tool.md#plugins).

// plugin is one of the app's tool plugins.
type plugin struct {
	name, tool string
	// settings is its nsgo.yaml value, with -plugin's over it, as JSON.
	settings json.RawMessage
}

// plugins are the app's plugins, resolved against go.mod's tools once for p.
func (p *project) plugins(ctx context.Context) ([]*plugin, error) {
	if p.pluginsResolved {
		return p.pluginList, nil
	}
	list, err := p.resolvePlugins(ctx)
	if err != nil {
		return nil, err
	}
	p.pluginList, p.pluginsResolved = list, true
	return list, nil
}

func (p *project) resolvePlugins(ctx context.Context) ([]*plugin, error) {
	declared, err := p.ParsePlugins()
	if err != nil {
		return nil, err
	}
	overrides, err := parsePluginFlags(p.pluginFlags)
	if err != nil {
		return nil, err
	}
	for name := range overrides {
		if !slices.ContainsFunc(declared, func(d projectcfg.Plugin) bool { return d.Name == name }) {
			return nil, fmt.Errorf("-plugin %s: nsgo.yaml enables no plugin named %s", name, name)
		}
	}
	if len(declared) == 0 {
		return nil, nil
	}
	tools, err := moduleTools(ctx, p.Dir)
	if err != nil {
		return nil, err
	}
	var out []*plugin
	for _, d := range declared {
		if !slices.Contains(tools, d.Tool) {
			return nil, fmt.Errorf("nsgo.yaml: plugins: go.mod declares no tool %s; add it with go get -tool %s", d.Tool, d.Tool)
		}
		settings := d.Settings
		if set := overrides[d.Name]; len(set) > 0 {
			m, ok := settings.(map[string]any)
			if settings != nil && !ok {
				return nil, fmt.Errorf("-plugin %s: nsgo.yaml's settings of %s are not a mapping of names to values", d.Name, d.Name)
			}
			m = maps.Clone(m)
			if m == nil {
				m = map[string]any{}
			}
			maps.Copy(m, set)
			settings = m
		}
		data, err := json.Marshal(settings)
		if err != nil {
			return nil, fmt.Errorf("nsgo.yaml: plugins: %s: %w", d.Tool, err)
		}
		out = append(out, &plugin{name: d.Name, tool: d.Tool, settings: data})
	}
	return out, nil
}

// parsePluginFlags reads -plugin's name.key=value flags into each plugin's settings, the value read as YAML reads a scalar, so -plugin tsx.limits=true gives true.
func parsePluginFlags(flags []string) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	for _, f := range flags {
		key, value, ok := strings.Cut(f, "=")
		name, setting, dotted := strings.Cut(key, ".")
		if !ok || !dotted || name == "" || setting == "" {
			return nil, fmt.Errorf("-plugin %s: use name.setting=value, as -plugin tsx.limits=default", f)
		}
		var v any
		if err := yaml.Unmarshal([]byte(value), &v); err != nil {
			v = value
		}
		if _, scalar := v.(map[string]any); scalar || v == nil && value != "" {
			v = value
		}
		if out[name] == nil {
			out[name] = map[string]any{}
		}
		out[name][setting] = v
	}
	return out, nil
}

// pluginExecutables are the plugins' executables, by module directory and tool, so a run builds each once; pluginBuilds keeps two targets of a build from building one at once.
var (
	pluginExecutables sync.Map
	pluginBuilds      sync.Mutex
)

// executable is the plugin's executable for the module in dir: the one go tool keeps in Go's cache, which go tool -n names, else, when go tool built it in a directory it removed as it ended, as it does for a tool its cache does not keep, one go build writes to the module's .nsgo/plugins.
func (pl *plugin) executable(ctx context.Context, dir string) (string, error) {
	root := moduleRoot(dir)
	key := root + "\x00" + pl.tool
	if exe, ok := pluginExecutables.Load(key); ok {
		return exe.(string), nil
	}
	pluginBuilds.Lock()
	defer pluginBuilds.Unlock()
	if exe, ok := pluginExecutables.Load(key); ok {
		return exe.(string), nil
	}
	failed := func(err error) error {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			err = fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("building plugin %s: %w", pl.name, err)
	}
	out, err := execute(ctx, processCommand{name: "go", args: []string{"tool", "-n", pl.tool}, dir: dir})
	if err != nil {
		return "", failed(err)
	}
	exe, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if exe == "" {
		return "", fmt.Errorf("building plugin %s: go tool -n %s named no executable", pl.name, pl.tool)
	}
	if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() {
		pluginsDir := filepath.Join(cmp.Or(root, dir), ".nsgo", "plugins")
		exe = filepath.Join(pluginsDir, pl.name)
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		if err := withFileLock(ctx, exe+".lock", func() error {
			tmpPattern := "." + pl.name + "-*"
			if runtime.GOOS == "windows" {
				tmpPattern += ".exe"
			}
			tmp, err := os.CreateTemp(pluginsDir, tmpPattern)
			if err != nil {
				return err
			}
			tmpPath := tmp.Name()
			if err := tmp.Close(); err != nil {
				_ = os.Remove(tmpPath)
				return err
			}
			defer os.Remove(tmpPath)
			if _, err := execute(ctx, processCommand{name: "go", args: []string{"build", "-o", tmpPath, pl.tool}, dir: dir}); err != nil {
				return err
			}
			return filelock.ReplaceFile(tmpPath, exe)
		}); err != nil {
			return "", failed(err)
		}
	}
	pluginExecutables.Store(key, exe)
	return exe, nil
}

// request is the Request for hook that p's state gives pl.
func (p *project) pluginRequest(pl *plugin, hook toolplugin.Hook) toolplugin.Request {
	dir, err := filepath.Abs(p.Dir)
	if err != nil {
		dir = p.Dir
	}
	return toolplugin.Request{Hook: hook, Protocol: toolplugin.Protocol, Name: pl.name, Tool: toolVersion(), Dir: dir,
		Cache: filepath.Join(dir, ".nsgo"), Settings: pl.settings, Release: p.Release, Dev: p.devClient, DevServer: p.devURL, TestBinary: p.testBinary}
}

// call runs pl for req and returns its response, printing its notes and warnings.
func (p *project) callPlugin(ctx context.Context, pl *plugin, req toolplugin.Request) (*toolplugin.Response, error) {
	exe, err := pl.executable(ctx, p.Dir)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	out, err := execute(ctx, processCommand{name: exe, dir: req.Dir, stdin: bytes.NewReader(data),
		env: append(os.Environ(), toolplugin.EnvHook+"="+string(req.Hook), "NSGO_VERSION="+toolVersion())})
	if err != nil {
		msg := ""
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			msg = strings.TrimSpace(string(exit.Stderr))
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("plugin %s: %s", pl.name, msg)
	}
	var resp toolplugin.Response
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("plugin %s: reading its answer to %s: %w", pl.name, req.Hook, err)
	}
	for _, n := range resp.Notes {
		detailIn(ctx, "%s: %s", pl.name, n)
	}
	for _, w := range resp.Warnings {
		warnIn(ctx, "%s: %s", pl.name, w)
	}
	return &resp, nil
}

// pluginFiles writes files a plugin gave to .nsgo, adding each to into by its name in the package, zz_nsgo_<plugin>-<hash>_<name>.
func (p *project) pluginFiles(pl *plugin, files []toolplugin.File, into map[string]string) error {
	given := map[string]bool{}
	for _, f := range files {
		if f.Name == "" || f.Name != filepath.Base(f.Name) || !strings.HasSuffix(f.Name, ".go") {
			return fmt.Errorf("plugin %s: %q is not a Go file's name", pl.name, f.Name)
		}
		if given[f.Name] {
			return fmt.Errorf("plugin %s: gave %s twice", pl.name, f.Name)
		}
		given[f.Name] = true
		path, err := p.cacheFile(pl.name, "_"+f.Name, f.Content)
		if err != nil {
			return err
		}
		into[overlayName(path)] = path
	}
	return nil
}

// pluginBuild runs the plugins' Build hook for a Go build of the main package with env, tags and flags, returning the files, tags and linker flags they add; a web release's site files are kept in p.pluginWeb.
func (p *project) pluginBuild(ctx context.Context, env, tags, flags []string) (files map[string]string, addTags, ldflags []string, err error) {
	plugins, err := p.plugins(ctx)
	if err != nil || len(plugins) == 0 {
		return nil, nil, nil, err
	}
	files = map[string]string{}
	for _, pl := range plugins {
		stage(ctx, "running plugin %s", pl.name)
		req := p.pluginRequest(pl, toolplugin.Build)
		req.Env, req.Tags, req.Flags, req.Site = env, tags, flags, p.site
		resp, err := p.callPlugin(ctx, pl, req)
		if err != nil {
			return nil, nil, nil, err
		}
		if err := p.pluginFiles(pl, resp.Files, files); err != nil {
			return nil, nil, nil, err
		}
		addTags = append(addTags, resp.Tags...)
		ldflags = append(ldflags, resp.LDFlags...)
		if resp.Web != nil && p.site {
			p.pluginWeb = append(p.pluginWeb, *resp.Web)
		}
	}
	return files, addTags, ldflags, nil
}

// pluginTests are the test files the plugins add to the package, by name in it, and the tests nsgo test <file> runs alone; a run asks once for each kind of test build.
func (p *project) pluginTests(ctx context.Context) (map[string]string, []string, error) {
	if cached, ok := p.pluginTestCache[p.testBinary]; ok {
		return cached.files, cached.tests, nil
	}
	plugins, err := p.plugins(ctx)
	if err != nil {
		return nil, nil, err
	}
	files := map[string]string{}
	var tests []string
	for _, pl := range plugins {
		req := p.pluginRequest(pl, toolplugin.Test)
		if e := p.testEntry; e != nil {
			req.Entry, req.Steps = e.entry, e.steps
		}
		resp, err := p.callPlugin(ctx, pl, req)
		if err != nil {
			return nil, nil, err
		}
		if err := p.pluginFiles(pl, resp.Files, files); err != nil {
			return nil, nil, err
		}
		tests = append(tests, resp.Tests...)
	}
	if e := p.testEntry; e != nil && len(tests) == 0 {
		return nil, nil, fmt.Errorf("test: no plugin nsgo.yaml enables runs %s", e.entry)
	}
	if p.pluginTestCache == nil {
		p.pluginTestCache = map[bool]pluginTestFiles{}
	}
	p.pluginTestCache[p.testBinary] = pluginTestFiles{files, tests}
	return files, tests, nil
}

// pluginTestFiles is what pluginTests found.
type pluginTestFiles struct {
	files map[string]string
	tests []string
}

// testOverlay is the -overlay flag adding the plugins' test files to the package, and the files of more, none without any.
func (p *project) testOverlay(ctx context.Context, more map[string]string) ([]string, error) {
	tests, _, err := p.pluginTests(ctx)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	maps.Copy(files, more)
	maps.Copy(files, tests)
	if len(files) == 0 {
		return nil, nil
	}
	ov, err := p.overlay(files)
	if err != nil {
		return nil, err
	}
	return []string{"-overlay", ov}, nil
}

// checkPlugins runs the plugins' Check hook, a step each.
func (p *project) checkPlugins(ctx context.Context) error {
	plugins, err := p.plugins(ctx)
	if err != nil {
		return err
	}
	if len(plugins) == 0 {
		return nil
	}
	// The app's own tags, as its host builds take them.
	tags, err := goTags(ctx, p, nil)
	if err != nil {
		return err
	}
	for _, pl := range plugins {
		s := begin("checking with %s", pl.name)
		req := p.pluginRequest(pl, toolplugin.Check)
		req.Tags = tags
		if _, err := p.callPlugin(withStep(ctx, s), pl, req); err != nil {
			s.fail()
			if col := checkCollectorOf(ctx); col != nil {
				col.add(checkDiagnostic{
					Code:     "nsgo-plugin",
					Severity: severityError,
					Source:   pl.name,
					Message:  strings.TrimSpace(err.Error()),
				})
			}
			return err
		}
		s.done("checked with "+pl.name, "")
	}
	return nil
}

// watchedPlugin is a plugin nsgo dev reloads files for, with the files it reloads and their state at its last reload.
type watchedPlugin struct {
	*plugin
	// inputs are the build's inputs it reloads; dirs the directories it names, searched for files with exts, but for the ignored ones.
	inputs, dirs, exts, ignored []string
	// files are inputs and those found in dirs, as list last saw them.
	files  []string
	stamps map[string]string
}

// pluginWatches asks the plugins which files they reload: those of the build's inputs, which it takes out of inputs, leaving what a Go build follows, and those of the directories they name.
func (p *project) pluginWatches(ctx context.Context, inputs []string) (rest []string, watched []*watchedPlugin) {
	plugins, err := p.plugins(ctx)
	if err != nil {
		// The build reports it.
		return inputs, nil
	}
	taken := map[string]bool{}
	ignored := ignoredWatchPaths(p.Dev.Ignore, p.Dir)
	for _, pl := range plugins {
		req := p.pluginRequest(pl, toolplugin.Watch)
		resp, err := p.callPlugin(ctx, pl, req)
		if err != nil {
			warnIn(ctx, "%v", err)
			continue
		}
		if len(resp.Watch) == 0 {
			continue
		}
		w := &watchedPlugin{plugin: pl, exts: resp.Watch, ignored: ignored}
		for _, dir := range resp.WatchDirs {
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(req.Dir, dir)
			}
			w.dirs = append(w.dirs, filepath.Clean(dir))
		}
		for _, in := range inputs {
			if slices.Contains(resp.Watch, filepath.Ext(in)) {
				if info, err := os.Stat(in); err == nil && !info.IsDir() {
					w.inputs = append(w.inputs, in)
					taken[in] = true
				}
			}
		}
		w.stamps = fileStamps(w.list())
		watched = append(watched, w)
	}
	for _, in := range inputs {
		if !taken[in] {
			rest = append(rest, in)
		}
	}
	return rest, watched
}

// list finds w's files again, as those of its directories come and go.
func (w *watchedPlugin) list() []string {
	files := slices.Clone(w.inputs)
	for _, root := range w.dirs {
		// A directory that cannot be read, such as one not there yet, has no files.
		_ = fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			path := filepath.Join(root, name)
			skip := name != "." && d.IsDir() && (d.Name() == ".nsgo" || d.Name() == "node_modules")
			if skip || isWatchPathIgnored(path, w.ignored) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() && slices.Contains(w.exts, filepath.Ext(path)) {
				files = append(files, path)
			}
			return nil
		})
	}
	slices.Sort(files)
	w.files = slices.Compact(files)
	return w.files
}

// fileStamps are files' sizes and modification times, by name.
func fileStamps(files []string) map[string]string {
	out := make(map[string]string, len(files))
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			out[f] = fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
		} else {
			out[f] = ""
		}
	}
	return out
}

// changed are the files added, removed or whose stamps differ since w's last, which it then keeps.
func (w *watchedPlugin) changed() []string {
	now := fileStamps(w.list())
	var out []string
	for _, f := range w.files {
		if now[f] != w.stamps[f] {
			out = append(out, f)
		}
	}
	for f, stamp := range w.stamps {
		if _, ok := now[f]; !ok && stamp != "" {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	w.stamps = now
	return out
}

// pluginsBuilt runs the plugins' Built hook after a build of nsgo dev succeeded, warning of their failures, which leave the app running.
func (p *project) pluginsBuilt(ctx context.Context) {
	plugins, err := p.plugins(ctx)
	if err != nil || len(plugins) == 0 {
		return
	}
	tags, err := goTags(ctx, p, nil)
	if err != nil {
		warn("%v", err)
		return
	}
	for _, pl := range plugins {
		req := p.pluginRequest(pl, toolplugin.Built)
		req.Tags = tags
		if _, err := p.callPlugin(ctx, pl, req); err != nil && ctx.Err() == nil {
			warn("%v", err)
		}
	}
}

// reloadPlugin runs w's Reload hook for changed and gives the running apps what it answers: the files the server serves and its events, or the failure to show over them.
func (p *project) reloadPlugin(ctx context.Context, srv *devServer, w *watchedPlugin, changed []string) {
	progress := begin("reloading %s", w.name)
	req := p.pluginRequest(w.plugin, toolplugin.Reload)
	req.Changed = changed
	resp, err := p.callPlugin(ctx, w.plugin, req)
	if err == nil && resp.Error != "" {
		err = errors.New(resp.Error)
	}
	if err != nil {
		progress.fail()
		srv.send("error", strings.TrimSpace(err.Error()))
		report(err)
		return
	}
	served := map[string]string{}
	for _, f := range resp.Serve {
		served[f.Name] = f.Content
	}
	srv.setPluginFiles(w.name, served)
	progress.done("reloaded "+w.name, "")
	srv.send("ok", "")
	for _, e := range resp.Events {
		srv.send(w.name, e)
	}
}
