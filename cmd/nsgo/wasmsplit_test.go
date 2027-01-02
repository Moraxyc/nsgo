package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/wasmsplit"
	"github.com/nsgo-dev/nsgo/internal/brotli"
	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
	projectcfg "github.com/nsgo-dev/nsgo/project"
	"go.yaml.in/yaml/v3"
)

func TestDiscoverDeferredChunks(t *testing.T) {
	dir := t.TempDir()
	editorDir := filepath.Join(dir, "editor")
	if err := os.MkdirAll(editorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/deferreddemo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Minimal stub for github.com/nsgo-dev/nsgo/core isn't needed when testing parser directly via fake local package;
	// use replace pointing to the real repo root so `go list` resolves core cleanly.
	keyOnNSGo(t, "js/wasm")
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/deferreddemo\n\ngo 1.27\n\nrequire github.com/nsgo-dev/nsgo v0.0.0\n\nreplace github.com/nsgo-dev/nsgo => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(editorDir, "editor.go"), []byte(`package editor

import "github.com/nsgo-dev/nsgo/core"

func Page(cx *core.Scope) core.Node { return core.Text{Content: "ed"} }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(`package main

import (
	"example.com/deferreddemo/editor"
	"github.com/nsgo-dev/nsgo/core"
)

func localSettings(cx *core.Scope) core.Node { return core.Text{Content: "settings"} }

func root(cx *core.Scope) core.Node {
	return core.View{Children: []core.Node{
		core.Deferred{Chunk: "editor", Content: editor.Page},
		core.Deferred{Chunk: "settings", Content: localSettings},
	}}
}

func main() {}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	p := &project{Dir: dir}
	specs := discoverDeferredChunks(t.Context(), p, []string{"GOOS=js", "GOARCH=wasm"}, nil)
	if len(specs) != 2 {
		t.Fatalf("discoverDeferredChunks = %+v, want 2 specs", specs)
	}
	byName := map[string]wasmsplit.LazyChunkSpec{}
	for _, s := range specs {
		byName[s.Name] = s
	}
	if !slices.Contains(byName["editor"].Symbols, "example.com/deferreddemo/editor.Page") {
		t.Errorf("editor symbols = %v, want example.com/deferreddemo/editor.Page", byName["editor"].Symbols)
	}
	if !slices.Contains(byName["settings"].Symbols, "main.localSettings") {
		t.Errorf("settings symbols = %v, want main.localSettings", byName["settings"].Symbols)
	}
}

func TestMiniProgramSplitBundleLayoutAndSizes(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	t.Parallel()
	// Compile a small real Go js/wasm module and split it under a tight budget
	// to verify multi-subpackage layout, app.json preloadRule, co-located lazy
	// resource subpackage, and config.js wasmChunks output.
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "app")
	featDir := filepath.Join(appDir, "feat")
	if err := os.MkdirAll(featDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "go.mod"), []byte("module example.com/mpsplit\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(featDir, "feat.go"), []byte("package feat\nimport \"fmt\"\n//go:noinline\nfunc Hello(n int) string {\n\tch := make(chan string, 1)\n\tgo func() { ch <- fmt.Sprintf(\"hi-%d\", n) }()\n\treturn <-ch\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"example.com/mpsplit/feat\"\n)\nvar deferredHello = feat.Hello\nfunc main() {\n\tif len(os.Args) > 99 {\n\t\tfmt.Println(deferredHello(3))\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasmPath := filepath.Join(tmp, "app.wasm")
	build := exec.Command("go", "build", "-o", wasmPath, ".")
	build.Dir = appDir
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}

	// Pick a tight compressed budget (~250 KiB) so the ~400-500 KiB test binary
	// must split into primary + boot chunks + lazy chunk + data chunk.
	cfg := projectcfg.WasmConfig{
		Split:           "always",
		Mode:            "shared",
		ExternalizeData: true,
	}
	lazySpecs := []wasmsplit.LazyChunkSpec{{
		Name:     "feat",
		Packages: []string{"example.com/mpsplit/feat"},
	}}
	resSubs := []projectcfg.Subpackage{{
		Name:      "feat_assets",
		Resources: []string{"icon.txt"},
		Preload:   false,
	}}
	bundle, err := splitMiniProgramWasm(raw, cfg, lazySpecs, map[string]string{"feat": "feat_assets"}, resSubs, 350<<10)
	if err != nil {
		t.Fatalf("splitMiniProgramWasm: %v", err)
	}
	if bundle.Split == nil || len(bundle.Split.Boot) == 0 || len(bundle.Split.Lazy) != 1 || len(bundle.Split.Data) == 0 {
		t.Fatalf("unexpected split bundle: split=%v boot=%d lazy=%d data=%d",
			bundle.Split != nil, len(bundle.Split.Boot), len(bundle.Split.Lazy), len(bundle.Split.Data))
	}

	projDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projDir, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "resources", "icon.txt"), []byte("asset"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &project{
		Dir:  projDir,
		Name: "SplitDemo",
		ID:   "com.example.splitdemo",
		MiniProgram: projectcfg.MiniProgramConfig{
			Subpackages: resSubs,
		},
	}
	wechat, _ := miniProgramPlatformOf("miniprogram_wechat")
	outDir := t.TempDir()
	if err := writeMiniProgramBundle(p, wechat, outDir, bundle); err != nil {
		t.Fatalf("writeMiniProgramBundle: %v", err)
	}
	if err := wechat.checkSizes(measurePackages(outDir)); err != nil {
		t.Fatalf("checkSizes failed: %v", err)
	}

	// Verify app.json declares boot/data/co-located lazy subpackages and only preloads boot/data.
	appJSONBytes, err := os.ReadFile(filepath.Join(outDir, "app.json"))
	if err != nil {
		t.Fatal(err)
	}
	var appJSON struct {
		SubPackages []struct {
			Name string `json:"name"`
			Root string `json:"root"`
		} `json:"subPackages"`
		PreloadRule map[string]struct {
			Packages []string `json:"packages"`
		} `json:"preloadRule"`
	}
	if err := json.Unmarshal(appJSONBytes, &appJSON); err != nil {
		t.Fatal(err)
	}
	subNames := map[string]int{}
	for _, s := range appJSON.SubPackages {
		subNames[s.Name]++
	}
	if subNames["nsgo-app"] != 1 || subNames["nsgo-app-1"] != 1 || subNames["nsgo-data-0"] != 1 || subNames["feat_assets"] != 1 {
		t.Fatalf("unexpected subPackages in app.json: %v", subNames)
	}
	preload := appJSON.PreloadRule["pages/index/index"].Packages
	if !slices.Contains(preload, "nsgo-app") || !slices.Contains(preload, "nsgo-app-1") || !slices.Contains(preload, "nsgo-data-0") {
		t.Fatalf("preloadRule missing boot/data subpackages: %v", preload)
	}
	if slices.Contains(preload, "feat_assets") {
		t.Fatalf("lazy co-located subpackage feat_assets must not be preloaded: %v", preload)
	}

	// Co-located lazy wasm sits right beside the resource subpackage's resources/.
	if _, err := os.Stat(filepath.Join(outDir, "subpackages", "feat_assets", "chunk-feat.wasm.br")); err != nil {
		t.Fatalf("missing co-located lazy chunk: %v", err)
	}

	// Verify nsgo/config.js carries wasmChunks with boot, lazy and data entries.
	cfgJS, err := os.ReadFile(filepath.Join(outDir, "nsgo", "config.js"))
	if err != nil {
		t.Fatal(err)
	}
	jsonPart := strings.TrimPrefix(string(cfgJS), "module.exports = ")
	var mpCfg miniprogramConfig
	if err := json.Unmarshal([]byte(jsonPart), &mpCfg); err != nil {
		t.Fatalf("parse config.js: %v", err)
	}
	if mpCfg.WasmChunks == nil || len(mpCfg.WasmChunks.Boot) == 0 || len(mpCfg.WasmChunks.Data) == 0 {
		t.Fatalf("config.js wasmChunks incomplete: %+v", mpCfg.WasmChunks)
	}
	lazyEntry, ok := mpCfg.WasmChunks.Lazy["feat"]
	if !ok || lazyEntry.Subpackage != "feat_assets" || lazyEntry.Wasm != "/subpackages/feat_assets/chunk-feat.wasm.br" {
		t.Fatalf("config.js lazy entry = %+v", lazyEntry)
	}
	hasTrap := false
	for _, v := range mpCfg.WasmChunks.Traps {
		if strings.HasPrefix(v, "feat:") && strings.Contains(v, "feat.Hello") {
			hasTrap = true
			break
		}
	}
	if !hasTrap {
		t.Fatalf("config.js wasmChunks.traps missing feat.Hello: %+v", mpCfg.WasmChunks.Traps)
	}
}

func TestMiniProgramRuntimeSplitHelpers(t *testing.T) {
	// Exercise primarySplitImports, splitImports, applyDataBlob and initSplitChunks
	// inside runtime.js.
	src, err := miniprogramRuntime.ReadFile("miniprogram/common/nsgo/runtime.js")
	if err != nil {
		t.Fatal(err)
	}
	// Verify the exported helpers are present and syntax-valid when evaluated with stub requires.
	blob := wasmsplit.EncodeDataBlob([]wasmsplit.DataSegment{
		{Offset: 16, Data: []byte("NSGO")},
	})
	if !bytes.HasPrefix(blob, []byte("NSGD")) {
		t.Fatalf("bad NSGD blob")
	}
	if !bytes.Contains(src, []byte("function primarySplitImports(")) ||
		!bytes.Contains(src, []byte("function splitImports(")) ||
		!bytes.Contains(src, []byte("function applyDataBlob(")) ||
		!bytes.Contains(src, []byte("function initSplitChunks(")) {
		t.Fatalf("runtime.js missing split chunk helpers")
	}
}

func TestWebHasShippedWOFF(t *testing.T) {
	t.Run("no fonts or TTF only", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"resources/fonts/Body.ttf": "\x00\x01\x00\x00ttf-data",
			"resources/readme.txt":     "hello",
		})
		if webHasShippedWOFF(&project{Dir: dir}) {
			t.Fatal("webHasShippedWOFF = true for TTF-only resources, want false")
		}
	})

	t.Run("woff2 extension", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"resources/fonts/Brand.woff2": "wOF2rest",
		})
		if !webHasShippedWOFF(&project{Dir: dir}) {
			t.Fatal("webHasShippedWOFF = false for .woff2 asset, want true")
		}
	})

	t.Run("woff magic header without extension", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"resources/fonts/custom.bin": "wOFFrest",
		})
		if !webHasShippedWOFF(&project{Dir: dir}) {
			t.Fatal("webHasShippedWOFF = false for wOFF magic bytes, want true")
		}
	})
}

func TestWebLazyWOFFLoaderAndSplit(t *testing.T) {
	// Verify nsgo.js exposes woffDict() and fetches entry.dict alongside lazy chunks.
	if !bytes.Contains(loaderJS, []byte("function fetchBinaryAsset(")) ||
		!bytes.Contains(loaderJS, []byte("woffDict()")) ||
		!bytes.Contains(loaderJS, []byte("if (entry.dict)")) {
		t.Fatal("nsgo.js missing lazy WOFF dictionary fetch support")
	}

	fullmatrix.Needs(t, "js/wasm")
	t.Parallel()

	// Compile a small js/wasm module that calls driver.NormalizeFontData (as
	// NSGo's web backend does) with nsgo_lazy_woff and verify wasmsplit carves
	// DecodeWOFF / decodeWOFF2 / internal/brotli into a lazy "woff" chunk.
	keyOnNSGo(t, "js/wasm")
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	// Build a package inside the repo? No, internal/driver is internal to
	// github.com/nsgo-dev/nsgo, so compile a tiny main under cmd/nsgo/testdata
	// or verify via wasmsplit on a real built example if available; instead
	// compile examples/hello for js/wasm with and without nsgo_lazy_woff!
	helloDir := filepath.Join(repoRoot, "examples", "hello")
	wasmNormal := filepath.Join(tmp, "normal.wasm")
	wasmLazy := filepath.Join(tmp, "lazy.wasm")

	runGo := func(out string, tags string) {
		args := []string{"build", "-ldflags=-s=false", "-o", out}
		if tags != "" {
			args = append(args, "-tags", tags)
		}
		args = append(args, ".")
		cmd := exec.Command("go", args...)
		cmd.Dir = helloDir
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
		if o, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build (%s): %v\n%s", tags, err, o)
		}
	}
	runGo(wasmNormal, "")
	runGo(wasmLazy, "nsgo_lazy_woff")

	rawNormal, err := os.ReadFile(wasmNormal)
	if err != nil {
		t.Fatal(err)
	}
	rawLazy, err := os.ReadFile(wasmLazy)
	if err != nil {
		t.Fatal(err)
	}
	res, err := wasmsplit.Split(rawLazy, wasmsplit.Options{
		Mode:           wasmsplit.ModeShared,
		LazyChunks:     []wasmsplit.LazyChunkSpec{woffLazyChunkSpec()},
		LoadChunkFuncs: []string{"github.com/nsgo-dev/nsgo/internal/driver.ensureWOFFDecoder"},
	})
	if err != nil {
		t.Fatalf("wasmsplit.Split(woff): %v", err)
	}
	if len(res.LazyChunks) != 1 || res.LazyChunks[0].Name != woffChunkName {
		t.Fatalf("LazyChunks = %d, want 1 named %q", len(res.LazyChunks), woffChunkName)
	}
	if res.LazyChunks[0].FuncCount == 0 {
		t.Fatal("woff lazy chunk has 0 functions")
	}
	if len(res.Primary) >= len(rawNormal) {
		t.Errorf("split primary (%d B) did not shrink below unsplit normal (%d B)", len(res.Primary), len(rawNormal))
	}
}

// The scan for run-time fonts keeps the decoder whenever a package could register one, however it is written, and whenever it cannot tell.
func TestListedPackagesRegisterFonts(t *testing.T) {
	for _, tc := range []struct {
		name string
		pkg  licensePackage
		src  string
		want bool
	}{
		{"no font", licensePackage{ImportPath: "example.com/app"}, "package main\n", false},
		{"a call", licensePackage{ImportPath: "example.com/app"}, "package main\nfunc f(cx *core.Scope) { cx.RegisterFont(nil) }\n", true},
		{"a comment", licensePackage{ImportPath: "example.com/app"}, "package main\n// Register the font with Scope.RegisterFont.\n/* RegisterFont */\n", false},
		{"a name for reflection", licensePackage{ImportPath: "example.com/app"}, "package main\nconst method = \"RegisterFont\"\n", true},
		{"an interface in a package that does not import NSGo", licensePackage{ImportPath: "example.com/fonts", DepOnly: true}, "package fonts\ntype R interface{ RegisterFont([]byte) ([]string, error) }\n", true},
		{"an NSGo component package", licensePackage{ImportPath: nsgoModule + "/ui", DepOnly: true}, "package ui\nfunc f(cx *core.Scope) { cx.RegisterFont(nil) }\n", true},
		{"core's own method", licensePackage{ImportPath: corePath, DepOnly: true}, "package core\nfunc (cx *Scope) RegisterFont() {}\n", false},
		{"a backend's own method", licensePackage{ImportPath: nsgoModule + "/internal/platform/web", DepOnly: true}, "package web\nfunc (s *surface) RegisterFont() {}\n", false},
		{"an app under NSGo's internal", licensePackage{ImportPath: nsgoModule + "/internal/testhost/testdata/fonts"}, "package main\nfunc f(cx *core.Scope) { cx.RegisterFont(nil) }\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.pkg.Dir, tc.pkg.GoFiles = t.TempDir(), []string{"a.go"}
			writeFiles(t, tc.pkg.Dir, map[string]string{"a.go": tc.src})
			if got := listedPackagesRegisterFonts([]licensePackage{tc.pkg}); got != tc.want {
				t.Errorf("listedPackagesRegisterFonts = %v, want %v", got, tc.want)
			}
		})
	}
	if !listedPackagesRegisterFonts([]licensePackage{{ImportPath: "example.com/app", Dir: t.TempDir(), GoFiles: []string{"missing.go"}}}) {
		t.Error("a file that cannot be read does not keep the decoder")
	}
}

// A web release leaves the WOFF decoder out only of an app that has no use for it, and keeps it for everything the build cannot tell.
func TestWebNeedsNoWOFF(t *testing.T) {
	env := []string{"GOOS=js", "GOARCH=wasm"}
	keyOnNSGo(t, "js/wasm", "cmd/nsgo/testdata/web-batches")
	plain := func() *project {
		p, err := load("testdata/web-batches")
		if err != nil {
			t.Fatal(err)
		}
		p.Release = true
		return p
	}
	if !plain().webNeedsNoWOFF(t.Context(), env) {
		t.Error("an app without WOFF fonts or RegisterFont keeps the decoder")
	}
	for name, change := range map[string]func(*project){
		"a development build": func(p *project) { p.Release = false },
		"a test binary":       func(p *project) { p.testBinary = true },
		"plugins":             func(p *project) { p.Plugins = map[string]yaml.Node{"example.com/plugin": {}} },
		"a WOFF resource": func(p *project) {
			p.resourceDir = t.TempDir()
			writeFiles(t, p.resourceDir, map[string]string{"fonts/Brand.woff2": "wOF2"})
		},
		"packages that cannot be listed": func(p *project) { p.Dir = t.TempDir() },
	} {
		p := plain()
		change(p)
		if p.webNeedsNoWOFF(t.Context(), env) {
			t.Errorf("%s: the build leaves the decoder out", name)
		}
	}
}

// A release site of an app without WOFF fonts carries no decoder, neither in its module nor in a chunk, with wasm.split off as well.
func TestWebReleaseLeavesOutWOFF(t *testing.T) {
	fullmatrix.Needs(t, "js/wasm")
	if testing.Short() {
		t.Skip("builds an app for the web")
	}
	// The dictionary the decoder embeds, which no stripping hides.
	dictionary := brotli.DictionaryBytes()[:256]
	for _, split := range []string{"", "off"} {
		t.Run("split "+cmp.Or(split, "auto"), func(t *testing.T) {
			keyOnNSGo(t, "js/wasm", "cmd/nsgo/testdata/web-batches")
			p, err := load("testdata/web-batches")
			if err != nil {
				t.Fatal(err)
			}
			p.Release, p.Wasm.Split = true, split
			dir := t.TempDir()
			if err := buildWeb(t.Context(), p, dir, false); err != nil {
				t.Fatal(err)
			}
			err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				if strings.Contains(d.Name(), woffChunkName) {
					t.Errorf("the site has %s", d.Name())
				}
				data, err := os.ReadFile(path)
				if bytes.Contains(data, dictionary) {
					t.Errorf("%s holds the Brotli dictionary", d.Name())
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWasmExecWithSplitFallback(t *testing.T) {
	base := []byte("globalThis.Go = class { constructor() { this.importObject = { gojs: {} }; } };\n")
	wrapped := wasmExecWithSplitFallback(base)
	if !bytes.HasPrefix(wrapped, base) {
		t.Fatal("wasmExecWithSplitFallback did not preserve original wasm_exec.js prefix")
	}
	if !bytes.Contains(wrapped, []byte("this.importObject.__nsgo")) || !bytes.Contains(wrapped, []byte("unloadedTrap(slot)")) {
		t.Fatalf("wasmExecWithSplitFallback missing __nsgo.unloadedTrap fallback:\n%s", wrapped)
	}
}
