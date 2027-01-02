package main

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

const ghosttyDir = "../../base/terminal/internal/library"

// repoGhostty returns platform's libghostty-vt as builds of this repository take it.
func repoGhostty(t *testing.T, platform string) []byte {
	t.Helper()
	path, err := ghosttyLibrary(t.Context(), ghosttyDir, platform)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// prebuiltMirror serves files by name as $NSGO_DOWNLOADS_URL, with an empty downloads folder, and returns the folder and the names asked for.
func prebuiltMirror(t *testing.T, files map[string][]byte) (dir string, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var names []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/mirror/")
		mu.Lock()
		names = append(names, name)
		mu.Unlock()
		data, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(server.Close)
	dir = t.TempDir()
	t.Setenv(downloadsDirEnv, dir)
	t.Setenv(downloadsURLEnv, server.URL+"/mirror/")
	return dir, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(names)
		slices.Sort(out)
		return out
	}
}

// manifestOf is a manifest pinning files, by key, under the names it returns.
func manifestOf(files map[string][]byte) (manifest string, named map[string][]byte) {
	var b strings.Builder
	b.WriteString("version test\nurl https://releases.invalid/prebuilt\n")
	named = map[string][]byte{}
	for key, data := range files {
		fmt.Fprintf(&b, "file %s pinned-%s %d %x\n", key, key, len(data), sha256.Sum256(data))
		named["pinned-"+key] = data
	}
	return b.String(), named
}

// ghosttyModule writes a module whose manifest pins files and returns its library package's directory.
func ghosttyModule(t *testing.T, files map[string][]byte) (dir string, named map[string][]byte) {
	t.Helper()
	root := t.TempDir()
	manifest, named := manifestOf(files)
	writeFiles(t, root, map[string]string{prebuilt.GhosttyPath: manifest})
	dir = filepath.Join(root, "base", "terminal", "internal", "library")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, named
}

func TestGhosttyLibraryFetchesOnlyItsPlatform(t *testing.T) {
	dir, files := ghosttyModule(t, map[string][]byte{"linux-amd64": []byte("linux build"), "windows-amd64": []byte("windows build")})
	downloads, asked := prebuiltMirror(t, files)
	for range 2 {
		path, err := ghosttyLibrary(t.Context(), dir, "linux-amd64")
		if err != nil || path != filepath.Join(downloads, "pinned-linux-amd64") {
			t.Fatalf("library = %q, %v", path, err)
		}
	}
	if got := asked(); !slices.Equal(got, []string{"pinned-linux-amd64"}) {
		t.Fatalf("downloaded %v, want the Linux build once", got)
	}
	if _, err := ghosttyLibrary(t.Context(), dir, "linux-riscv64"); err == nil || !strings.Contains(err.Error(), "no build for linux-riscv64") {
		t.Fatalf("a platform without a build: %v", err)
	}
	// A library in the module, as tools/libghostty writes it, comes before the pinned one.
	local := filepath.Join(dir, "lib", "windows-amd64", "ghostty-vt.dll")
	writeFiles(t, dir, map[string]string{"lib/windows-amd64/ghostty-vt.dll": "my build"})
	if path, err := ghosttyLibrary(t.Context(), dir, "windows-amd64"); err != nil || path != local {
		t.Fatalf("local library = %q, %v", path, err)
	}
}

func TestGhosttyLibraryRefusesOtherBytes(t *testing.T) {
	dir, files := ghosttyModule(t, map[string][]byte{"linux-amd64": []byte("linux build")})
	files["pinned-linux-amd64"] = []byte("evil! build")
	downloads, _ := prebuiltMirror(t, files)
	if _, err := ghosttyLibrary(t.Context(), dir, "linux-amd64"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a mirror's other bytes: %v", err)
	}
	if _, err := os.Stat(filepath.Join(downloads, "pinned-linux-amd64")); !os.IsNotExist(err) {
		t.Fatalf("refused bytes stayed in the folder: %v", err)
	}
}

func TestGhosttyLibraryOffline(t *testing.T) {
	dir, files := ghosttyModule(t, map[string][]byte{"linux-amd64": []byte("linux build")})
	downloads, asked := prebuiltMirror(t, nil)
	path := filepath.Join(downloads, "pinned-linux-amd64")
	if _, err := ghosttyLibrary(t.Context(), dir, "linux-amd64"); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("a failed download does not name %s: %v", path, err)
	}
	before := len(asked())
	if err := os.WriteFile(path, files["pinned-linux-amd64"], 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ghosttyLibrary(t.Context(), dir, "linux-amd64"); err != nil || got != path || len(asked()) != before {
		t.Fatalf("prefetched library = %q, %v after %d requests", got, err, len(asked())-before)
	}
}

// TestPrebuiltGhosttyPins holds the manifest to the targets the tool packages, and to the builds in the repository while it has them.
func TestPrebuiltGhosttyPins(t *testing.T) {
	files, err := prebuilt.Parse(prebuilt.Ghostty)
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]prebuilt.File{}
	for _, f := range files {
		pins[f.Key] = f
	}
	for _, target := range targets {
		for _, embed := range []bool{false, true} {
			for _, platform := range ghosttyPlatforms(target, embed) {
				if _, ok := pins[platform]; !ok && platform != "android-amd64" && !strings.HasPrefix(platform, "watchos") && !strings.HasPrefix(platform, "mini") && !strings.HasPrefix(platform, "harmonyos") {
					t.Errorf("%s needs %s, which the manifest does not pin", target, platform)
				}
			}
		}
	}
}

func TestLoadAndroidRuntime(t *testing.T) {
	manifest, files := manifestOf(map[string][]byte{"classes.dex": []byte("dex\n035 pinned"), "classes.jar": []byte("PK pinned")})
	old := androidruntime.Prebuilt
	androidruntime.Prebuilt = manifest
	t.Cleanup(func() { androidruntime.Prebuilt = old })
	_, asked := prebuiltMirror(t, files)
	root, app, hash := makeSyntheticNSGoTree(t, "class Main {}\n")
	load := func(want string) {
		t.Helper()
		rt, err := loadAndroidRuntime(t.Context(), app)
		if err != nil || string(rt.dex) != want {
			t.Fatalf("runtime = %q, %v; want %q", rt.dex, err, want)
		}
	}
	write := func(dex string, jar []byte) {
		writeFiles(t, filepath.Join(root, "internal", "platform", "android", "runtime"), map[string]string{"classes.dex": dex, "classes.jar": string(jar)})
	}

	// What the repository holds of the pinned files needs no download.
	write("dex\n035 pinned", []byte("PK pinned"))
	load("dex\n035 pinned")
	// Nor does a build.sh run on the Java as it is.
	write("dex\n035 mine", makeRuntimeJar(t, map[string]string{androidruntime.JarSourceHashEntry: hash + "\n"}))
	load("dex\n035 mine")
	if got := asked(); len(got) != 0 {
		t.Fatalf("downloaded %v beside a runtime that matches", got)
	}
	// One of other Java does not count.
	write("dex\n035 stale", makeRuntimeJar(t, map[string]string{androidruntime.JarSourceHashEntry: strings.Repeat("ab", 32) + "\n"}))
	load("dex\n035 pinned")
	if got := asked(); !slices.Equal(got, []string{"pinned-classes.dex", "pinned-classes.jar"}) {
		t.Fatalf("downloaded %v, want the two files once", got)
	}
}

func TestLoadAndroidRuntimeRefusesOtherBytes(t *testing.T) {
	files, err := prebuilt.Parse(androidruntime.Prebuilt)
	if err != nil || len(files) != 2 {
		t.Fatalf("pins = %v, %v", files, err)
	}
	prebuiltMirror(t, map[string][]byte{files[0].Name: []byte("dex\n035 evil"), files[1].Name: []byte("PK evil")})
	if _, err := loadAndroidRuntime(t.Context(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("a mirror's other bytes: %v", err)
	}
}

// strippedNSGo copies the module's Go files and what they embed without the tracked libraries, as the repository is once it holds none, and returns an app beside it that links the terminal and prints the library it finds.
func strippedNSGo(t *testing.T, target string) (app string, env []string) {
	t.Helper()
	keyOnNSGo(t, target)
	p := ghosttyProject(t, true)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "nsgo")
	// The directories of the packages the app and, with nsgocheck, its tests link alone, so the copy stays small.
	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-tags", "nsgocheck", "-f", `{{if and .Module (eq .Module.Path "`+nsgoModule+`")}}{{$d := .Dir}}{{$d}}/*{{range .EmbedFiles}}{{"\n"}}{{$d}}/{{.}}{{end}}{{end}}`, ".")
	list.Dir = p.Dir
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	files := []string{filepath.Join(root, "go.mod"), filepath.Join(root, "go.sum"), filepath.Join(root, filepath.FromSlash(prebuilt.GhosttyPath))}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSpace(line)
		dir, all := strings.CutSuffix(line, "/*")
		if !all {
			if line != "" {
				files = append(files, filepath.FromSlash(line))
			}
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() && !strings.HasSuffix(entry.Name(), "_test.go") {
				files = append(files, filepath.Join(dir, entry.Name()))
			}
		}
	}
	for _, file := range files {
		if strings.Contains(filepath.Base(file), "ghostty-vt.") {
			continue
		}
		rel, err := filepath.Rel(root, file)
		if err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("%s is outside the module", file)
		}
		if err := copyLibrary(file, filepath.Join(copied, rel)); err != nil {
			t.Fatal(err)
		}
	}
	writeFiles(t, p.Dir, map[string]string{
		"go.mod": "module example.com/ghosttyfixture\ngo 1.27.5\nrequire github.com/nsgo-dev/nsgo v0.0.0\nreplace github.com/nsgo-dev/nsgo => " + filepath.ToSlash(copied) + "\n",
		"main.go": `package main

import (
	"fmt"
	"os"

	"github.com/nsgo-dev/nsgo/base/terminal"
)

func main() {
	path, err := terminal.LibraryPath()
	if err == nil {
		err = terminal.Load()
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println(path)
}
`,
		"main_test.go": `package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/base/terminal"
)

func TestLoads(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Fatal(err)
	}
}
`,
	})
	return p.Dir, []string{"NSGO_GHOSTTY_VT=", "XDG_CACHE_HOME=" + t.TempDir(), "LocalAppData=" + t.TempDir()}
}

// TestBuildsWithoutTrackedGhostty builds and tests an app against a module that holds no libghostty-vt: nsgo embeds the one it fetched, and the plain go command compiles without it and finds the prefetched one.
func TestBuildsWithoutTrackedGhostty(t *testing.T) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	pin, ok, err := prebuilt.Find(prebuilt.Ghostty, platform)
	if err != nil || !ok || runtime.GOOS == "darwin" {
		// A Mac's library finder needs HOME, which its Go build cache needs too; Linux and Windows cover the same code.
		t.Skipf("no library to embed on %s: %v", platform, err)
	}
	library := repoGhostty(t, platform)
	app, env := strippedNSGo(t, "")
	downloads, asked := prebuiltMirror(t, map[string][]byte{pin.Name: library})
	runApp := func(bin, dir string) (string, error) {
		cmd := exec.CommandContext(t.Context(), bin)
		cmd.Env = append(append(os.Environ(), env...), downloadsDirEnv+"="+dir)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	goCommand := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", args...)
		cmd.Dir = app
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	plain := filepath.Join(t.TempDir(), "plain.exe")
	goCommand("list", "-deps", ".")
	goCommand("vet", ".")
	goCommand("build", "-o", plain, ".")
	if out, err := runApp(plain, downloads); err == nil || !strings.Contains(out, "carries no libghostty-vt") || !strings.Contains(out, filepath.Join(downloads, pin.Name)) {
		t.Fatalf("plain build without a library: %v\n%s", err, out)
	}
	prefetched := filepath.Join(downloads, pin.Name)
	if err := os.WriteFile(prefetched, []byte("other bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runApp(plain, downloads); err == nil || !strings.Contains(out, "SHA-256") {
		t.Fatalf("plain build loaded other bytes: %v\n%s", err, out)
	}
	if err := os.Remove(prefetched); err != nil {
		t.Fatal(err)
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("the plain go command downloaded %v", got)
	}

	p := &project{Dir: app, Name: "GhosttyFixture", ID: "dev.nsgo.test.ghostty5122", Version: "1.0.0"}
	embedded := filepath.Join(t.TempDir(), "embedded.exe")
	if err := goBuildWith(t.Context(), p, embedded, []string{"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}, buildExtra{target: map[string]string{"linux": "linux_", "windows": "windows_"}[runtime.GOOS] + goArchName(runtime.GOARCH)}); err != nil {
		t.Fatal(err)
	}
	if got := asked(); !slices.Equal(got, []string{pin.Name}) {
		t.Fatalf("nsgo downloaded %v, want %s alone", got, pin.Name)
	}
	if data, err := os.ReadFile(embedded); err != nil || !bytes.Contains(data, library) {
		t.Fatalf("the executable does not embed the library: %v", err)
	}
	// With an empty folder, the embedded library is all it has.
	if out, err := runApp(embedded, t.TempDir()); err != nil || !strings.Contains(out, filepath.Join("nsgo", "libghostty-vt")) {
		t.Fatalf("nsgo's build: %v\n%s", err, out)
	}
	if out, err := runApp(plain, downloads); err != nil || out != prefetched {
		t.Fatalf("plain build with the prefetched library: %v\n%s", err, out)
	}

	// The package's tests embed it too.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestCLIProcess$", "--", "test", "-run", "TestLoads", ".")
	cmd.Dir = app
	cmd.Env = append(os.Environ(), "NSGO_CLI_PROCESS=1", "NSGO_DELEGATED=1", "NSGO_GHOSTTY_VT=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("nsgo test: %v\n%s", err, out)
	}
}

// TestWebBuildWithoutTrackedGhostty embeds the browser's library in a module that holds none.
func TestWebBuildWithoutTrackedGhostty(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	pin, _, err := prebuilt.Find(prebuilt.Ghostty, "js-wasm")
	if err != nil {
		t.Fatal(err)
	}
	library := repoGhostty(t, "js-wasm")
	t.Setenv("GOOS", "js")
	t.Setenv("GOARCH", "wasm")
	app, _ := strippedNSGo(t, "js/wasm")
	_, asked := prebuiltMirror(t, map[string][]byte{pin.Name: library})
	out := filepath.Join(t.TempDir(), "app.wasm")
	p := &project{Dir: app, Name: "GhosttyFixture", ID: "dev.nsgo.test.ghostty5122", Version: "1.0.0"}
	if err := goBuildWith(t.Context(), p, out, []string{"GOOS=js", "GOARCH=wasm"}, buildExtra{}); err != nil {
		t.Fatal(err)
	}
	// The linker leaves runs of zeros out of a module's data, so look for a piece without any.
	piece := library[len(library)/2:]
	for i := 0; i+256 <= len(piece); i += 256 {
		if !bytes.Contains(piece[i:i+256], make([]byte, 4)) {
			piece = piece[i : i+256]
			break
		}
	}
	if data, err := os.ReadFile(out); err != nil || !bytes.Contains(data, piece) {
		t.Fatalf("the module does not embed the library: %v", err)
	}
	if got := asked(); !slices.Equal(got, []string{pin.Name}) {
		t.Fatalf("nsgo downloaded %v, want %s alone", got, pin.Name)
	}
}

func TestGhosttyAndroidArm64ELF(t *testing.T) {
	f, err := elf.NewFile(bytes.NewReader(repoGhostty(t, "android-arm64")))
	if err != nil {
		t.Fatal(err)
	}
	if f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || f.Machine != elf.EM_AARCH64 || f.Type != elf.ET_DYN {
		t.Fatalf("unexpected ELF header: class=%v data=%v machine=%v type=%v", f.Class, f.Data, f.Machine, f.Type)
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			t.Fatal("shared library unexpectedly carries PT_INTERP")
		}
	}
	needed, err := f.DynString(elf.DT_NEEDED)
	if err != nil {
		t.Fatalf("DT_NEEDED: %v", err)
	}
	allowed := []string{"libc.so", "libm.so", "libdl.so"}
	for _, lib := range needed {
		if !slices.Contains(allowed, lib) {
			t.Errorf("unexpected DT_NEEDED %q (allowed bionic libs: %v)", lib, allowed)
		}
	}
	if !slices.Contains(needed, "libc.so") {
		t.Errorf("DT_NEEDED %v missing libc.so", needed)
	}
	syms, err := f.DynamicSymbols()
	if err != nil {
		t.Fatalf("DynamicSymbols: %v", err)
	}
	exported := map[string]bool{}
	for _, s := range syms {
		if s.Section != elf.SHN_UNDEF && s.Name != "" {
			exported[s.Name] = true
		}
	}
	for _, want := range []string{
		"ghostty_terminal_new",
		"ghostty_terminal_free",
		"ghostty_terminal_vt_write",
		"ghostty_render_state_new",
		"ghostty_type_json",
	} {
		if !exported[want] {
			t.Errorf("android-arm64 libghostty-vt.so does not export %s", want)
		}
	}
}

// TestAndroidRuntimeHasNoProprietaryPlaySDK verifies that the DEX defines no Google Play or Play Services classes (#3111, #3634); embedding hosts supply those SDKs via Gradle.
func TestAndroidRuntimeHasNoProprietaryPlaySDK(t *testing.T) {
	rt, err := loadAndroidRuntime(t.Context(), ".")
	if err != nil {
		t.Fatal(err)
	}
	data := rt.dex
	if len(data) < 112 {
		t.Fatal("runtime DEX header is missing")
	}
	u32 := func(at uint32) uint32 { return binary.LittleEndian.Uint32(data[at : at+4]) }
	stringsAt, typesAt := u32(60), u32(68)
	classes, classesAt := u32(96), u32(100)
	for i := range classes {
		class := u32(classesAt + i*32)
		name := u32(typesAt + class*4)
		at := u32(stringsAt + name*4)
		// DEX string_data starts with its UTF-16 length as ULEB128.
		for {
			b := data[at]
			at++
			if b < 128 {
				break
			}
		}
		end := at
		for data[end] != 0 {
			end++
		}
		desc := string(data[at:end])
		if strings.HasPrefix(desc, "Lcom/google/android/play/") || strings.HasPrefix(desc, "Lcom/google/android/gms/") {
			t.Errorf("standalone runtime unexpectedly defines proprietary SDK class %s", desc)
		}
	}
}
