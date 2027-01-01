// Package toolplugin is the contract between the nsgo tool and its plugins: Go tools an app's module pins in go.mod (tool …) and its nsgo.yaml enables under plugins, which nsgo runs at points of build, dev, check and test, as git runs hooks.
//
// nsgo runs a plugin's executable, which go tool builds, once per hook, with the hook's name in the environment (EnvHook), a Request as JSON on standard input, and reads a Response as JSON from standard output. A plugin answers a hook it does not know, or has nothing for, with an empty Response; it fails a hook by exiting with a non-zero status, and nsgo shows what it wrote to standard error. Handle does this for a plugin's main function, which runs its own commands otherwise, as nsgo runs a tool named nsgo-X as its extension X.
package toolplugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// Protocol is the version of the contract this package speaks, which Request.Protocol carries; a version that changes what a field means takes a new number.
const Protocol = 1

// EnvHook is the environment variable holding the hook nsgo runs a plugin for; a run without it is a command's, such as nsgo X's of a tool named nsgo-X.
const EnvHook = "NSGO_PLUGIN"

// Hook names a point where nsgo runs its plugins.
type Hook string

const (
	// Build runs before each Go build of the app's main package, a test binary's included: the plugin adds files to the package (Response.Files), build tags and linker flags, and the files a web release's site serves (Response.Web).
	Build Hook = "build"
	// Test runs before nsgo test builds or lists the app's tests: the plugin adds test files to the package (Response.Files), and for nsgo test <file> names the tests that run it (Response.Tests).
	Test Hook = "test"
	// Check runs once nsgo check has vetted the app, or in place of vetting for an app without Go: the plugin checks what it owns, failing by its exit status.
	Check Hook = "check"
	// Watch runs before each build of nsgo dev: the plugin names the extensions of the files it reloads itself (Response.Watch), which change without a Go build, and the directories outside the build's inputs that hold more of them (Response.WatchDirs).
	Watch Hook = "watch"
	// Built runs after each build of nsgo dev that succeeded, for what editors read, such as declarations.
	Built Hook = "built"
	// Reload runs when files with the extensions Watch named change (Request.Changed): the plugin gives the files the dev server serves (Response.Serve) and the events the running apps get (Response.Events), or the failure to show over them (Response.Error).
	Reload Hook = "reload"
)

// Request is what nsgo gives a plugin for a hook.
type Request struct {
	Hook     Hook `json:"hook"`
	Protocol int  `json:"protocol"`
	// Name is the plugin's name: its tool's command name, without a leading nsgo-.
	Name string `json:"name"`
	// Tool is the nsgo tool's version, empty for a build that records none.
	Tool string `json:"tool,omitempty"`
	// Dir is the app's directory, which holds its nsgo.yaml, and Cache the directory under it where nsgo keeps what it writes (.nsgo), which a plugin may write under too.
	Dir   string `json:"dir"`
	Cache string `json:"cache"`
	// Settings are the plugin's value in nsgo.yaml's plugins, with the -plugin flags' over it, as JSON; null when it has none.
	Settings json.RawMessage `json:"settings,omitempty"`
	// Env is the build's environment over nsgo's, such as GOOS and GOARCH; Tags its build tags, which Check and Built get too, the app's for the host; Flags the go build flags it adds.
	Env   []string `json:"env,omitempty"`
	Tags  []string `json:"tags,omitempty"`
	Flags []string `json:"flags,omitempty"`
	// Release is set for builds of what users run: nsgo build, and nsgo dev -release.
	Release bool `json:"release,omitempty"`
	// Dev is set for nsgo dev's builds, which link its client; DevServer is the dev server's address for a target that passes the app no environment.
	Dev       bool   `json:"dev,omitempty"`
	DevServer string `json:"devServer,omitempty"`
	// TestBinary is set when the build or the tests are a test binary that runs on a target, away from the app's directory.
	TestBinary bool `json:"testBinary,omitempty"`
	// Site is set for the build of a web release, whose site serves the files of Response.Web.
	Site bool `json:"site,omitempty"`
	// Entry is the file nsgo test <file> runs, relative to Dir, and Steps what standard input held; a plugin that runs no such file leaves Response.Tests empty.
	Entry string `json:"entry,omitempty"`
	Steps string `json:"steps,omitempty"`
	// Changed are the files whose change Reload follows, absolute, those removed included.
	Changed []string `json:"changed,omitempty"`
}

// Response is what a plugin answers a hook with; each hook reads the fields its comment names.
type Response struct {
	// Files are Go files added to the package through go's -overlay: the main package's for Build, the package under test's for Test. A name is a file's base name, which nsgo prefixes with zz_nsgo_, the plugin's name and a hash of the content, so it replaces none of the package's own and no other build's file passes for it in go's package index.
	Files []File `json:"files,omitempty"`
	// Tags and LDFlags are added to the build's.
	Tags    []string `json:"tags,omitempty"`
	LDFlags []string `json:"ldflags,omitempty"`
	// Web is what a web release's site serves beside the app (Request.Site).
	Web *Web `json:"web,omitempty"`
	// Tests, when nsgo test <file> names an entry the plugin runs, are the only tests the run runs.
	Tests []string `json:"tests,omitempty"`
	// Watch are the extensions, such as .tsx, of the files the plugin reloads (Reload) rather than a Go build.
	Watch []string `json:"watch,omitempty"`
	// WatchDirs are directories, absolute or relative to Request.Dir, that nsgo dev watches recursively for files with the extensions in Watch, beside the build's inputs, skipping .nsgo and node_modules.
	WatchDirs []string `json:"watchDirs,omitempty"`
	// Serve are what nsgo dev's server serves at /_nsgo/plugin/<name>/<file name> until the next Reload.
	Serve []File `json:"serve,omitempty"`
	// Events are sent to the running apps on /_nsgo/events, each as "<name> <event>".
	Events []string `json:"events,omitempty"`
	// Error is a reload's failure, which the running apps show over themselves.
	Error string `json:"error,omitempty"`
	// Notes and Warnings are lines nsgo prints for the plugin.
	Notes    []string `json:"notes,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// File is a text file a plugin gives nsgo.
type File struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// Web is what a web release's site serves for a plugin. Files' names are relative to the site and final: a release names each by its content (HashedName), so hosts cache them for good. Realm names the scripts, in order, that the loader runs in a frame of the page's own before the app starts, so a Content-Security-Policy needs no 'unsafe-eval'.
type Web struct {
	Files []File   `json:"files,omitempty"`
	Realm []string `json:"realm,omitempty"`
}

// HashedName is name with the first ten hex digits of data's SHA-256 before its extension, as a release names the site's files.
func HashedName(name string, data []byte) string {
	sum := sha256.Sum256(data)
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "." + hex.EncodeToString(sum[:])[:10] + ext
}

// Hooked reports whether nsgo ran the program for a hook.
func Hooked() bool { return os.Getenv(EnvHook) != "" }

// Handle answers the hook nsgo ran the program for with handle's response, and exits: with status 1, after writing handle's error to standard error, when it fails. It returns at once when nsgo ran the program for no hook, leaving the program its own commands.
func Handle(handle func(*Request) (*Response, error)) {
	if !Hooked() {
		return
	}
	if err := serve(os.Stdin, os.Stdout, handle); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// serve reads a request from r, answers it with handle and writes the response to w.
func serve(r io.Reader, w io.Writer, handle func(*Request) (*Response, error)) error {
	var req Request
	if err := json.NewDecoder(r).Decode(&req); err != nil {
		return fmt.Errorf("reading nsgo's request: %w", err)
	}
	resp, err := handle(&req)
	if err != nil {
		return err
	}
	if resp == nil {
		resp = &Response{}
	}
	return json.NewEncoder(w).Encode(resp)
}

// Decode decodes the plugin's settings into v, which an absent value leaves as it is.
func (r *Request) Decode(v any) error {
	if len(r.Settings) == 0 || string(r.Settings) == "null" {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(r.Settings)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("nsgo.yaml: plugins: %s: %w", r.Name, err)
	}
	return nil
}
