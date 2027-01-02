package main

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestListedPackagesUseThirdPartyNotices(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.go")
	if err := os.WriteFile(plain, []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.View{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs := []licensePackage{{
		ImportPath: "example.com/app",
		Dir:        dir,
		GoFiles:    []string{"plain.go"},
		Imports:    []string{"github.com/nsgo-dev/nsgo/core"},
	}}
	if listedPackagesUseThirdPartyNotices(pkgs, nil) {
		t.Fatal("reported ThirdPartyNotices used when no package references it")
	}

	using := filepath.Join(dir, "notices.go")
	if err := os.WriteFile(using, []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nfunc f() string { return core.ThirdPartyNotices() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs[0].GoFiles = append(pkgs[0].GoFiles, "notices.go")
	if !listedPackagesUseThirdPartyNotices(pkgs, nil) {
		t.Fatal("missed ThirdPartyNotices reference")
	}
}

func TestListedPackagesCoreFeatures(t *testing.T) {
	dir := t.TempDir()
	thirdPartyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.Text{Content: \"hi\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A third-party package that does not import NSGo (such as x/net/html with atom.Class) must not trigger optional NSGo features.
	if err := os.WriteFile(filepath.Join(thirdPartyDir, "html.go"), []byte("package html\nconst Class = \"class\"\nconst Busy = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs := []licensePackage{
		{
			ImportPath: "example.com/app",
			Dir:        dir,
			GoFiles:    []string{"app.go"},
			Imports:    []string{"github.com/nsgo-dev/nsgo/core"},
		},
		{
			ImportPath: "golang.org/x/net/html",
			Dir:        thirdPartyDir,
			GoFiles:    []string{"html.go"},
			DepOnly:    true,
		},
	}
	got := listedPackagesCoreFeatures(pkgs, nil)
	if got != (coreFeatureUsage{}) {
		t.Fatalf("plain app features = %+v, want all false", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "feats.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.View{Class: \"p-4\", Style: core.Style{CursorImage: &core.CustomCursor{}, Display: core.DisplayGrid, GlassEffect: core.GlassRegular}, SelectionBlock: &core.SelectionBlock{}}\nvar _ = core.CompileWGSL\nfunc f(cx *core.Scope) { cx.ScanCode(core.ScanOptions{}, nil); cx.CallHost(\"x\", nil, nil); cx.AuthSession(nil, core.AuthSessionOptions{}, nil); cx.AuthenticateUser(\"why\", core.UserAuthOptions{}, nil); cx.Speak(\"hi\", core.Voice{}, nil); cx.OnDownloadUpdate(nil); core.DecodeImageFrames(nil, nil, core.DecodeImageOptions{}) }\nvar _ = core.WebView{}\nvar _ = core.Image{}\nvar _ = struct{ Busy func() bool }{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs[0].GoFiles = append(pkgs[0].GoFiles, "feats.go")
	got = listedPackagesCoreFeatures(pkgs, nil)
	want := coreFeatureUsage{
		selectionFormat: true,
		tailwind:        true,
		customCursor:    true,
		shaders:         true,
		grid:            true,
		scanCode:        true,
		buttonBusy:      true,
		hostBridge:      true,
		authSession:     true,
		speak:           true,
		webView:         true,
		glass:           true,
		imageDecode:     true,
		imageFrames:     true,
		downloads:       true,
		userAuth:        true,
	}
	if got != want {
		t.Fatalf("feature app = %+v, want %+v", got, want)
	}
}

// TestListedPackagesCoreFeaturesAnimatedCursor keeps the decoders of animated images, which play its frames, in an app with a custom cursor that calls no DecodeImageFrames: without them (nsgo_noimageframes) an animated PNG cursor shows nothing.
func TestListedPackagesCoreFeaturesAnimatedCursor(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"main.go": "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar cursor core.CustomCursor\nvar _ = core.Style{CursorImage: &cursor}\n"})
	pkgs := []licensePackage{{ImportPath: "example.com/app", Dir: dir, Imports: []string{nsgoModule + "/core"}, GoFiles: []string{"main.go"}}}
	if got := listedPackagesCoreFeatures(pkgs, nil); !got.customCursor || !got.imageFrames {
		t.Fatalf("an app with a custom cursor: customCursor %v, imageFrames %v, want both", got.customCursor, got.imageFrames)
	}
}

// TestListedPackagesCoreFeaturesFormRow keeps CSS Grid in an app whose only grid is the one a ui.FormRow lays its Value out with.
func TestListedPackagesCoreFeaturesFormRow(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"main.go": "package main\nimport \"github.com/nsgo-dev/nsgo/ui\"\nvar _ = ui.FormRow{Title: \"Version\", Value: func() string { return \"1.0\" }}\n"})
	pkgs := []licensePackage{{ImportPath: "example.com/app", Dir: dir, Imports: []string{nsgoModule + "/ui"}, GoFiles: []string{"main.go"}}}
	if !listedPackagesCoreFeatures(pkgs, nil).grid {
		t.Fatal("an app with a ui.FormRow is built without CSS Grid")
	}
}

func TestListedPackagesCoreFeaturesDownloads(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "plain_text",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.Text{Content: \"hi\"}\n",
			want: false,
		},
		{
			name: "webview_ondownload_not_background_downloads",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.WebView{OnDownload: nil}\n",
			want: false,
		},
		{
			name: "user_dir_downloads_not_background_downloads",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/desktop\"\nvar _ = desktop.UserDirDownloads\n",
			want: false,
		},
		{
			name: "scope_download_call",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nfunc f(cx *core.Scope) { _, _ = cx.Download(core.DownloadRequest{}, \"/tmp/a\", core.DownloadOptions{}) }\n",
			want: true,
		},
		{
			name: "on_download_update",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nfunc f(cx *core.Scope) { cx.OnDownloadUpdate(func(core.DownloadProgress) {}) }\n",
			want: true,
		},
		{
			name: "download_task_type",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nfunc f(t core.DownloadTask) { t.Cancel() }\n",
			want: true,
		},
		{
			name: "err_download_unavailable",
			src:  "package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.ErrDownloadUnavailable\n",
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			got := listedPackagesCoreFeatures([]licensePackage{{
				ImportPath: "example.com/app",
				Dir:        dir,
				GoFiles:    []string{"app.go"},
				Imports:    []string{"github.com/nsgo-dev/nsgo/core"},
			}}, nil)
			if got.downloads != tc.want {
				t.Fatalf("downloads = %v, want %v", got.downloads, tc.want)
			}
		})
	}
}

func TestListedPackagesCoreFeaturesScansInternalMainPackage(t *testing.T) {
	mainDir := t.TempDir()
	depDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mainDir, "main.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.Notification{Icon: core.ImageSource{}, Image: core.ImageSource{}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(depDir, "dep.go"), []byte("package dep\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.Image{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A dependency under nsgo/internal/ must still be skipped so framework internals do not trigger optional features.
	plainDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(plainDir, "main.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.Text{Content: \"hi\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotDep := listedPackagesCoreFeatures([]licensePackage{
		{
			ImportPath: "example.com/app",
			Dir:        plainDir,
			GoFiles:    []string{"main.go"},
			Imports:    []string{corePath},
		},
		{
			ImportPath: nsgoModule + "/internal/platform/windows",
			Dir:        depDir,
			GoFiles:    []string{"dep.go"},
			Imports:    []string{corePath},
			DepOnly:    true,
		},
	}, nil)
	if gotDep.imageDecode {
		t.Fatalf("internal dependency triggered imageDecode (%+v)", gotDep)
	}

	// A non-dependency main package under nsgo/internal/ (such as internal/testhost/testdata fixtures) must have its own feature usage scanned.
	gotMain := listedPackagesCoreFeatures([]licensePackage{
		{
			ImportPath: nsgoModule + "/internal/testhost/testdata/notificationpictures",
			Dir:        mainDir,
			GoFiles:    []string{"main.go"},
			Imports:    []string{corePath},
		},
	}, nil)
	if !gotMain.imageDecode {
		t.Fatalf("internal main package missed imageDecode (%+v)", gotMain)
	}
}

func TestListedPackagesCoreFeaturesEffortPicker(t *testing.T) {
	chatDir, err := filepath.Abs(filepath.Join("..", "..", "ui", "chat"))
	if err != nil {
		t.Fatal(err)
	}
	chatPkg := licensePackage{
		ImportPath: nsgoModule + "/ui/chat",
		Dir:        chatDir,
		GoFiles:    []string{"effort.go"},
		Imports:    []string{corePath},
		DepOnly:    true,
	}

	// Importing ui/chat without referencing EffortPicker must not force shaders
	// to be linked just because ui/chat/effort.go loads shaders internally.
	withoutDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(withoutDir, "app.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/ui/chat\"\nvar _ = chat.Chip{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := listedPackagesCoreFeatures([]licensePackage{
		{
			ImportPath: "example.com/app",
			Dir:        withoutDir,
			GoFiles:    []string{"app.go"},
			Imports:    []string{nsgoModule + "/ui/chat"},
		},
		chatPkg,
	}, nil)
	if got.shaders {
		t.Fatalf("app importing ui/chat without EffortPicker set shaders=true (%+v)", got)
	}

	// Referencing chat.EffortPicker without any direct core shader API must keep
	// shaders linked so release builds do not add -tags=nsgo_noshader.
	withDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(withDir, "app.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/ui/chat\"\nvar _ = chat.EffortPicker{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = listedPackagesCoreFeatures([]licensePackage{
		{
			ImportPath: "example.com/app",
			Dir:        withDir,
			GoFiles:    []string{"app.go"},
			Imports:    []string{nsgoModule + "/ui/chat"},
		},
		chatPkg,
	}, nil)
	if !got.shaders {
		t.Fatalf("app using chat.EffortPicker had shaders=false (%+v)", got)
	}
}

// TestFrameworkShaderComponentsTracked guards listedPackagesCoreFeatures's
// shaderNeedles against new framework components that compile or load shaders
// internally: since framework packages are skipped when scanning for shader
// usage, any new file under base/, ui/, desktop/, mobile/, icons/ or updater/
// calling core's shader compilers or loaders must have its component name added
// to shaderNeedles in build.go and recorded here.
func TestFrameworkShaderComponentsTracked(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, root := range []string{"base", "ui", "desktop", "mobile", "icons", "updater"} {
		dir := filepath.Join(repoRoot, root)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			if compilesShader(path) != "" {
				rel, err := filepath.Rel(repoRoot, path)
				if err != nil {
					return err
				}
				got = append(got, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(got)
	want := []string{"ui/chat/effort.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("framework files compiling shaders = %v, want %v; add any new component's name to shaderNeedles in cmd/nsgo/build.go", got, want)
	}
}

func TestListedPackagesKageCompileDetection(t *testing.T) {
	// Precompiled IR or gpu.CompileShader (WGSL) must mark shaders=true and kageCompile=false.
	dir := t.TempDir()
	src := `package main
import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)
var _ = core.MustLoadShaderIR
var _ = func() { _, _ = gpu.CompileShader(gpu.ShaderDesc{}) }
`
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs := []licensePackage{{
		ImportPath: "example.com/game",
		Dir:        dir,
		GoFiles:    []string{"app.go"},
		Imports:    []string{"github.com/nsgo-dev/nsgo/core", "github.com/nsgo-dev/nsgo/gpu"},
	}}
	got := listedPackagesCoreFeatures(pkgs, nil)
	if !got.shaders || got.kageCompile {
		t.Fatalf("precompiled/gpu shader app = (shaders=%v, kageCompile=%v), want (true, false)", got.shaders, got.kageCompile)
	}

	// Calling core.CompileShader must mark kageCompile=true.
	if err := os.WriteFile(filepath.Join(dir, "editor.go"), []byte("package main\nimport \"github.com/nsgo-dev/nsgo/core\"\nvar _ = core.CompileShader\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs[0].GoFiles = append(pkgs[0].GoFiles, "editor.go")
	got = listedPackagesCoreFeatures(pkgs, nil)
	if !got.shaders || !got.kageCompile {
		t.Fatalf("kage editor app = (shaders=%v, kageCompile=%v), want (true, true)", got.shaders, got.kageCompile)
	}
}

func TestShaderIRFixtureCoreFeatures(t *testing.T) {
	keyOnNSGo(t, "js/wasm", "testdata/shaderir")
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "shaderir"))
	if err != nil {
		t.Fatal(err)
	}
	listed, err := listLicensePackages(t.Context(), "go", dir, append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0"), []string{"nsgo_release"}, nil, "", []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	got := listedPackagesCoreFeatures(listed, nil)
	if !got.shaders || got.kageCompile {
		t.Fatalf("testdata/shaderir features = (shaders=%v, kageCompile=%v), want (true, false)", got.shaders, got.kageCompile)
	}
}
func TestExamplesHelloCoreFeatures(t *testing.T) {
	keyOnNSGo(t, "")
	helloDir, err := filepath.Abs(filepath.Join("..", "..", "examples", "hello"))
	if err != nil {
		t.Fatal(err)
	}
	listed, err := listLicensePackages(t.Context(), "go", helloDir, os.Environ(), []string{"nsgo_release"}, nil, "", []string{"."})
	if err != nil {
		t.Fatal(err)
	}
	got := listedPackagesCoreFeatures(listed, nil)
	if got != (coreFeatureUsage{}) {
		for _, pkg := range listed {
			u := listedPackagesCoreFeatures([]licensePackage{pkg}, nil)
			if u != (coreFeatureUsage{}) {
				t.Logf("pkg %s triggered %+v (imports=%v)", pkg.ImportPath, u, pkg.Imports)
			}
		}
		t.Fatalf("examples/hello features = %+v, want all false", got)
	}
}

func TestZipMethodFor(t *testing.T) {
	for _, stored := range []string{"app.wasm.br", "app.wasm.brotli", "app.wasm.gz", "app.wasm.gzip", "icon.png", "photo.JPG", "font.woff2", "a.zip"} {
		if got := zipMethodFor(stored); got != zip.Store {
			t.Errorf("zipMethodFor(%q) = %d, want Store", stored, got)
		}
	}
	for _, deflated := range []string{"app.wasm", "index.html", "nsgo.js", "Hello", "THIRD_PARTY_NOTICES.txt"} {
		if got := zipMethodFor(deflated); got != zip.Deflate {
			t.Errorf("zipMethodFor(%q) = %d, want Deflate", deflated, got)
		}
	}
}
