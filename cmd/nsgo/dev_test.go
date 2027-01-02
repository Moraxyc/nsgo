package main

import (
	"context"
	"flag"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	buildtargets "github.com/nsgo-dev/nsgo/targets"
)

func TestUnknownDevTargetListsAcceptedNames(t *testing.T) {
	p := &project{Name: "App"}
	p.Dev.Target = "amiga"
	_, err := sessionFor(p, devOptions{})
	if err == nil || !strings.Contains(err.Error(), "unknown dev target") {
		t.Fatalf("sessionFor error = %v, want an unknown dev target error", err)
	}
	for _, name := range buildtargets.DevNames() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}

func TestDevDebugOptions(t *testing.T) {
	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	f := bindDevFlags(fs)
	if err := fs.Parse([]string{"-debug"}); err != nil {
		t.Fatal(err)
	}
	opts := f.options()
	if !opts.debug {
		t.Fatal("-debug did not reach the dev options")
	}
	p := &project{}
	p.Dev.Target = "web"
	if err := checkDevDebug(p, opts); err == nil || !strings.Contains(err.Error(), "-target native") {
		t.Fatalf("web debugging: %v", err)
	}
	p.Dev.Target = "native"
	opts.release = true
	if err := checkDevDebug(p, opts); err == nil || !strings.Contains(err.Error(), "-release") {
		t.Fatalf("release debugging: %v", err)
	}
}

func TestDevServerKeepsBindAddressWhenPortIsTaken(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	if port == 65535 {
		t.Skip("no higher port to try")
	}

	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	f := bindDevFlags(fs)
	if err := fs.Parse([]string{"-host", "127.0.0.1", "-port", strconv.Itoa(port)}); err != nil {
		t.Fatal(err)
	}
	opts := f.options()
	s, err := startDevServer(opts.host, opts.port, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if !s.addr.IP.Equal(net.IPv4(127, 0, 0, 1)) || s.addr.Port <= port {
		t.Fatalf("listener = %s, want 127.0.0.1 on a port above %d", s.addr, port)
	}
	if urls := s.lanURLs(); len(urls) != 0 {
		t.Errorf("a loopback listener advertised LAN addresses: %v", urls)
	}
	resp := request(t, s, "GET", "/_nsgo/devtools/", "", "", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("DevTools at %s returned %s", s.url(), resp.Status)
	}
}

func TestDevNewEmbeddedFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module embedprobe\n\ngo 1.26\n",
		"main.go": `package main
import "embed"
//go:embed notes/*.txt
var notes embed.FS
//go:embed static
var static embed.FS
//go:embed all:raw
var raw embed.FS
func main() {}
`,
		"notes/a.txt":     "a",
		"static/index.md": "index",
		"raw/a":           "a",
	})
	pkgs, err := goPackages(t.Context(), dir, false, nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || len(pkgs[0].embeds) != 3 || len(pkgs[0].embedPatterns) != 3 {
		t.Fatalf("go list = %+v, want one package with 3 files and 3 patterns embedded", pkgs)
	}
	dirs, globs := sourceDirs(dir, pkgs), embedGlobs(pkgs)
	fingerprint := func() string { return scan(dirs) + embedMatches(globs) }
	for _, tc := range []struct {
		file    string
		rebuild bool
	}{
		{"notes/b.txt", true},
		{"notes/b.md", false},
		{"static/deep/page.md", true},
		{"static/_draft.md", false},
		{"static/.hidden/page.md", false},
		{"raw/_kept", true},
		// No build of the app reads a test file.
		{"recorded_test.go", false},
		{"more.go", true},
	} {
		before := fingerprint()
		writeFiles(t, dir, map[string]string{tc.file: "new"})
		if rebuilt := fingerprint() != before; rebuilt != tc.rebuild {
			t.Errorf("creating %s: rebuild = %t, want %t", tc.file, rebuilt, tc.rebuild)
		}
	}
}

func TestDevDebugKeepsSymbols(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module debugprobe\n\ngo 1.26\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	p := &project{Dir: dir, Name: "Debug probe", ID: "dev.nsgo.debugprobe"}
	p.Build.LDFlags = []string{"-s -w"}
	p.prepareDev(devOptions{debug: true})
	cmd, done, err := goBuildCommand(t.Context(), p, filepath.Join(dir, "app"), nil, buildExtra{})
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if !slices.Contains(cmd.Args, "-gcflags=all=-N -l") {
		t.Errorf("debug build flags %q omit the optimization override", cmd.Args)
	}
	i := slices.Index(cmd.Args, "-ldflags")
	if i < 0 || !strings.HasSuffix(cmd.Args[i+1], " -s=false -w=false") {
		t.Errorf("debug linker flags %q can strip symbols", cmd.Args)
	}
}

func TestNativeSessionFollowsTheHost(t *testing.T) {
	p := &project{}
	p.Dev.Target = "native"
	s, err := sessionFor(p, devOptions{})
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
		if err != nil {
			t.Fatal(err)
		}
		if s.build == nil || s.start == nil {
			t.Fatal("the native session is missing a step")
		}
	default:
		if err == nil || !strings.Contains(err.Error(), "web") {
			t.Fatalf("native on %s: %v", runtime.GOOS, err)
		}
	}
}

func TestWindowsDevBuildKeepsThePreviousExecutable(t *testing.T) {
	fullmatrix.Needs(t, "windows/arm64")
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module windowsdevprobe\n\ngo 1.26\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	p := &project{Dir: dir, Name: "Windows dev probe", ID: "dev.nsgo.windowsprobe", Version: "1.0.0"}
	p.Dev.Target = "native"
	opts := devOptions{nativeDir: t.TempDir()}
	p.prepareDev(opts)
	s := windowsSession(opts)
	for count := 1; count <= 2; count++ {
		if err := s.build(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		binaries, err := filepath.Glob(filepath.Join(opts.nativeDir, "app-*", p.Name+".exe"))
		if err != nil || len(binaries) != count {
			t.Fatalf("after %d builds, got %v and %v", count, binaries, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package invalid-build"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.build(t.Context(), p); err == nil {
		t.Fatal("the invalid project built")
	}
	if dirs, err := os.ReadDir(opts.nativeDir); err != nil || len(dirs) != 2 {
		t.Fatalf("after failed build, got %v and %v", dirs, err)
	}
}

func TestAndroidSessionInstallsOverADB(t *testing.T) {
	p := &project{}
	p.Dev.Target = "android"
	s, err := sessionFor(p, devOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if s.build == nil || s.start == nil {
		t.Fatal("the Android session is missing a step")
	}
}

func TestOpenCommandShowsURLs(t *testing.T) {
	name, args := openCommand("https://nsh.dev")
	if got := append([]string{name}, args...); len(got) == 0 || got[len(got)-1] != "https://nsh.dev" {
		t.Fatalf("open command = %q, want the target last", got)
	}
	switch runtime.GOOS {
	case "darwin":
		if name != "open" {
			t.Fatalf("macOS opens with %q", name)
		}
	case "windows":
		if name != "rundll32" || len(args) != 2 || args[0] != "url.dll,FileProtocolHandler" {
			t.Fatalf("Windows opens with %q %q", name, args)
		}
	case "linux":
		if name != "xdg-open" || len(args) != 1 {
			t.Fatalf("Linux opens with %q %q", name, args)
		}
	}
}

func TestDevGraphSnapshotReuse(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":    "module example.com/devcache\n\ngo 1.27\n",
		"nsgo.yaml": "name: DevCache\nid: dev.example.cache\n",
		"main.go":   "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v1\") }\n",
	})
	p := &project{Dir: dir}
	p.Dev.Target = "native"
	dirs := []string{dir}
	headers := map[fileStatKey]string{}
	snap := newDevGraphSnapshot(p, session{}, nil, dirs, nil, nil, headers)

	// Editing a Go function body without changing imports/tags/embeds reuses the snapshot.
	writeFiles(t, dir, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v2 — longer body\") }\n",
	})
	if !snap.canReuse(p, devOptions{}, session{}, headers) {
		t.Fatal("function-body edit invalidated dev graph snapshot")
	}

	// Adding an import invalidates the snapshot.
	writeFiles(t, dir, map[string]string{
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() { fmt.Println(os.Args) }\n",
	})
	if snap.canReuse(p, devOptions{}, session{}, headers) {
		t.Fatal("import edit should invalidate dev graph snapshot")
	}
	snap = newDevGraphSnapshot(p, session{}, nil, dirs, nil, nil, headers)

	// Adding a //go:embed directive invalidates the snapshot.
	writeFiles(t, dir, map[string]string{
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\n//go:embed nsgo.yaml\nvar cfg string\nfunc main() { fmt.Println(os.Args, cfg) }\n",
	})
	if snap.canReuse(p, devOptions{}, session{}, headers) {
		t.Fatal("go:embed edit should invalidate dev graph snapshot")
	}
	snap = newDevGraphSnapshot(p, session{}, nil, dirs, nil, nil, headers)

	// Adding a new file invalidates the snapshot.
	writeFiles(t, dir, map[string]string{
		"extra.go": "package main\n",
	})
	if snap.canReuse(p, devOptions{}, session{}, headers) {
		t.Fatal("adding a new Go file should invalidate dev graph snapshot")
	}
}

// TestDevAppArguments hands the arguments after -- to a native or terminal app after the engine's flags, and refuses them for targets dev does not start as a process here.
func TestDevAppArguments(t *testing.T) {
	devArgs, appArgs := splitAppArgs([]string{"-fps", "app", "--", "a b", "--port", "42", "--"})
	if !slices.Equal(devArgs, []string{"-fps", "app"}) || !slices.Equal(appArgs, []string{"a b", "--port", "42", "--"}) {
		t.Fatalf("split = %q, %q", devArgs, appArgs)
	}
	if devArgs, appArgs := splitAppArgs([]string{"app"}); !slices.Equal(devArgs, []string{"app"}) || appArgs != nil {
		t.Fatalf("without -- the split = %q, %q; want no app arguments", devArgs, appArgs)
	}
	if _, appArgs := splitAppArgs([]string{"--"}); appArgs == nil || len(appArgs) != 0 {
		t.Fatalf("a bare -- gives %#v; want empty app arguments", appArgs)
	}
	opts := devOptions{fps: true, lang: "de", appArgs: appArgs}
	if got, want := opts.processArgs(), []string{"--nsgo-fps", "--nsgo-lang=de", "a b", "--port", "42", "--"}; !slices.Equal(got, want) {
		t.Fatalf("processArgs = %q, want %q", got, want)
	}
	if got := opts.appFlags(); !slices.Equal(got, []string{"--nsgo-fps", "--nsgo-lang=de"}) {
		t.Fatalf("appFlags = %q, want the engine's flags alone", got)
	}
	for target, ok := range map[string]bool{"native": true, "tui": true, "web": false, "ios_simulator": false, "android": false} {
		p := &project{}
		p.Dev.Target = target
		if err := checkDevAppArgs(p, opts); (err == nil) != ok {
			t.Errorf("-target %s with app arguments: %v", target, err)
		}
		if err := checkDevAppArgs(p, devOptions{}); err != nil {
			t.Errorf("-target %s without app arguments: %v", target, err)
		}
	}
}

func TestDevServerStrictPortRefusesATakenPort(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port

	s, err := startDevServer("127.0.0.1", port, true)
	if err == nil {
		s.close()
		t.Fatalf("a strict dev server listened on %s beside the listener on port %d", s.addr, port)
	}
	if !strings.Contains(err.Error(), "port "+strconv.Itoa(port)) || !strings.Contains(err.Error(), "-strict-port") {
		t.Errorf("error = %q, want it to name port %d and -strict-port", err, port)
	}
	_, lsofErr := exec.LookPath("lsof")
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux" && lsofErr == nil {
		if want := "pid " + strconv.Itoa(os.Getpid()); !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name the holder, %s", err, want)
		}
	}

	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = free.Addr().(*net.TCPAddr).Port
	free.Close()
	s, err = startDevServer("127.0.0.1", port, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if s.addr.Port != port {
		t.Errorf("a strict dev server listened on %s, want port %d", s.addr, port)
	}
}

// TestDevServerOnEveryInterfaceLeavesATakenPort has another server on one address of the machine alone.
func TestDevServerOnEveryInterfaceLeavesATakenPort(t *testing.T) {
	hosts := []string{"127.0.0.1"}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			hosts = append(hosts, n.IP.String())
			break
		}
	}
	for _, host := range hosts {
		t.Run(host, func(t *testing.T) {
			busy, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
			if err != nil {
				t.Fatal(err)
			}
			defer busy.Close()
			port := busy.Addr().(*net.TCPAddr).Port
			if port == 65535 {
				t.Skip("no higher port to try")
			}

			s, err := startDevServer("", port, true)
			if err == nil {
				s.close()
				t.Fatalf("a strict dev server listened on %s while another listener held %s", s.addr, busy.Addr())
			}
			if !strings.Contains(err.Error(), "port "+strconv.Itoa(port)) || !strings.Contains(err.Error(), "-strict-port") {
				t.Errorf("error = %q, want it to name port %d and -strict-port", err, port)
			}

			if s, err = startDevServer("", port, false); err != nil {
				t.Fatal(err)
			}
			defer s.close()
			if s.addr.Port <= port {
				t.Errorf("listener = %s, want a port above %d, which %s holds", s.addr, port, busy.Addr())
			}
		})
	}
}

func TestDevStrictPortFlagReplacesNSGoYAML(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		yaml, want bool
	}{
		{nil, false, false},
		{nil, true, true},
		{[]string{"-strict-port"}, false, true},
		{[]string{"-strict-port=false"}, true, false},
	} {
		fs := flag.NewFlagSet("dev", flag.ContinueOnError)
		f := bindDevFlags(fs)
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		p := &project{Name: "App"}
		p.Dev.StrictPort = tc.yaml
		if err := f.apply(p); err != nil {
			t.Fatal(err)
		}
		if p.Dev.StrictPort != tc.want {
			t.Errorf("%v with dev.strict_port %v: strict port %v, want %v", tc.args, tc.yaml, p.Dev.StrictPort, tc.want)
		}
	}
}

func TestPortHolderParsers(t *testing.T) {
	if got := lsofHolder([]byte("p4242\ncpython3\nf3\np4243\ncpython3\nf3\n")); got != "python3 (pid 4242)" {
		t.Errorf("lsofHolder = %q", got)
	}
	if got := lsofHolder(nil); got != "" {
		t.Errorf("lsofHolder of nothing = %q", got)
	}
	netstat := []byte(`
Active Connections

  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:135            0.0.0.0:0              LISTENING       1100
  TCP    127.0.0.1:8080         127.0.0.1:50000        ESTABLISHED     77
  TCP    [::]:8080              [::]:0                 ABHÖREN         5150
  TCP    127.0.0.1:18080        0.0.0.0:0              LISTENING       9
  UDP    0.0.0.0:8080           *:*                                    12
`)
	if got := netstatListener(netstat, 8080); got != "5150" {
		t.Errorf("netstatListener(8080) = %q, want 5150", got)
	}
	if got := netstatListener(netstat, 9090); got != "" {
		t.Errorf("netstatListener(9090) = %q, want none", got)
	}
	if got := tasklistHolder([]byte("\"python.exe\",\"5150\",\"Console\",\"1\",\"10,000 K\"\r\n"), "5150"); got != "python.exe (pid 5150)" {
		t.Errorf("tasklistHolder = %q", got)
	}
	if got := tasklistHolder([]byte("INFO: No tasks are running which match the specified criteria.\r\n"), "5150"); got != "pid 5150" {
		t.Errorf("tasklistHolder without a match = %q", got)
	}
}

func TestDevServerHeadersOnTheAppOnly(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"index.html":      "<!doctype html>",
		"app.wasm":        "\x00asm",
		"app-1.wasm":      "\x00asm",
		"nsgo-worker.js":  "// worker",
		"resources/a.png": "png",
	})
	s, err := startDevServer("127.0.0.1", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	s.serve(dir)
	const csp = "frame-ancestors https://portal.example"
	s.setHeaders(map[string]string{"Content-Security-Policy": csp, "Cross-Origin-Opener-Policy": "same-origin"})

	get := func(path, accept string) *http.Response {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set(tokenHeader, s.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	for _, path := range []string{"/", "/index.html", "/settings", "/app.wasm", "/app-1.wasm", "/nsgo-worker.js", "/resources/a.png"} {
		resp := get(path, "text/html")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: %s", path, resp.Status)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != csp {
			t.Errorf("GET %s: Content-Security-Policy %q, want %q", path, got, csp)
		}
		if got := resp.Header.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
			t.Errorf("GET %s: Cross-Origin-Opener-Policy %q", path, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s: Cache-Control %q, want the dev server's no-cache", path, got)
		}
	}
	for _, path := range []string{"/_nsgo/events", "/_nsgo/state", "/_nsgo/metrics", "/_nsgo/devtools/"} {
		resp := get(path, "")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: %s", path, resp.Status)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got != "" {
			t.Errorf("GET %s carries dev.headers' Content-Security-Policy %q", path, got)
		}
	}

	s.setHeaders(nil)
	if got := get("/", "text/html").Header.Get("Content-Security-Policy"); got != "" {
		t.Errorf("GET / after nsgo.yaml dropped dev.headers: Content-Security-Policy %q", got)
	}
}

func TestDevIgnoreWatchPaths(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "app")
	sharedDir := filepath.Join(root, "shared")
	shared2Dir := filepath.Join(root, "shared2")
	for _, d := range []string{appDir, sharedDir, shared2Dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	canonRoot := normalizeWatchPath(root)
	ignored := ignoredWatchPaths([]string{"../shared", "../generated/types"}, appDir)
	want := []string{
		filepath.Join(canonRoot, "shared"),
		filepath.Join(canonRoot, "generated", "types"),
	}
	if !slices.Equal(ignored, want) {
		t.Fatalf("ignoredWatchPaths = %q, want %q", ignored, want)
	}

	writeFiles(t, appDir, map[string]string{"main.go": "package main\n"})
	writeFiles(t, sharedDir, map[string]string{"lib.go": "package shared\n"})
	writeFiles(t, shared2Dir, map[string]string{"keep.go": "package shared2\n"})

	dirs := []string{appDir, sharedDir, shared2Dir}
	before := scanWithIgnore(dirs, ignored)
	beforeStats := scanFileStatsWithIgnore(dirs, ignored)
	if _, ok := beforeStats[filepath.Join(sharedDir, "lib.go")]; ok {
		t.Fatal("ignored sibling file appeared in scanFileStatsWithIgnore")
	}
	if _, ok := beforeStats[filepath.Join(shared2Dir, "keep.go")]; !ok {
		t.Fatal("shared2 sibling was falsely ignored by ../shared prefix")
	}

	// Mutating an ignored sibling does not change the scan fingerprint.
	writeFiles(t, sharedDir, map[string]string{"lib.go": "package shared\n// updated\n"})
	if after := scanWithIgnore(dirs, ignored); after != before {
		t.Fatalf("ignored sibling edit changed fingerprint:\nbefore: %s\nafter:  %s", before, after)
	}

	// Creating a file inside a previously non-existent ignored directory stays ignored.
	genDir := filepath.Join(root, "generated", "types")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, genDir, map[string]string{"gen.go": "package types\n"})
	if after := scanWithIgnore(append(dirs, genDir), ignored); after != before {
		t.Fatalf("newly created ignored dir changed fingerprint:\nbefore: %s\nafter:  %s", before, after)
	}

	// Editing an unignored file changes the fingerprint.
	writeFiles(t, shared2Dir, map[string]string{"keep.go": "package shared2\n// edited\n"})
	if after := scanWithIgnore(dirs, ignored); after == before {
		t.Fatal("unignored sibling edit did not change fingerprint")
	}

	// embedMatchesWithIgnore skips ignored files.
	embedDir := filepath.Join(appDir, "assets")
	if err := os.MkdirAll(embedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, embedDir, map[string]string{"keep.txt": "a", "skip.txt": "b"})
	embedIgnored := ignoredWatchPaths([]string{"assets/skip.txt"}, appDir)
	gotEmbed := embedMatchesWithIgnore([]string{filepath.Join(embedDir, "*")}, embedIgnored)
	if !strings.Contains(gotEmbed, "keep.txt") || strings.Contains(gotEmbed, "skip.txt") {
		t.Fatalf("embedMatchesWithIgnore = %q", gotEmbed)
	}

	// CLI -ignore flag appends to dev.ignore and rejects empty entries.
	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	f := bindDevFlags(fs)
	if err := fs.Parse([]string{"-ignore", sharedDir, "-ignore", genDir}); err != nil {
		t.Fatal(err)
	}
	p := &project{Dir: appDir, Name: "Demo"}
	if err := f.apply(p); err != nil {
		t.Fatalf("apply -ignore: %v", err)
	}
	if len(p.Dev.Ignore) != 2 {
		t.Fatalf("Dev.Ignore = %q, want 2 entries", p.Dev.Ignore)
	}
}
