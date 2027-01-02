//go:build ios && nsgotest

package watchos_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/watchos"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestWatchOSUnsupportedWebView(t *testing.T) {
	var (
		hasWebView atomic.Bool
		mu         sync.Mutex
		webErrs    []error
		source     *core.Signal[core.WebSource]
		ref        core.Ref
		scope      *core.Scope
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		hasWebView.Store(cx.Env().HasWebView())
		source = core.NewSignal(cx, core.WebSrc("https://watch.example/first"))
		return core.WebView{
			Ref:        &ref,
			SourceFunc: source.Get,
			Style:      core.Style{Width: core.Pt(80), Height: core.Pt(40)},
			OnError: func(err error) {
				mu.Lock()
				webErrs = append(webErrs, err)
				mu.Unlock()
			},
		}
	})
	if hasWebView.Load() {
		t.Fatal("Env.HasWebView() = true on watchOS, want false")
	}

	waitWebErrs := func(want int) []error {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(webErrs) >= want
		})
		mu.Lock()
		defer mu.Unlock()
		return append([]error(nil), webErrs...)
	}
	checkWebErr := func(got error, wantURL string) {
		t.Helper()
		we, ok := errors.AsType[*core.WebError](got)
		if !ok {
			t.Fatalf("WebView error = %T (%v), want *core.WebError", got, got)
		}
		if !errors.Is(got, errors.ErrUnsupported) {
			t.Fatalf("WebView error %v does not match errors.ErrUnsupported", got)
		}
		if we.URL != wantURL || we.Domain != "" || we.Code != 0 || !strings.Contains(we.Message, "watchOS") {
			t.Fatalf("WebError = %#v, want URL %q with watchOS message and empty Domain/Code", we, wantURL)
		}
	}

	checkWebErr(waitWebErrs(1)[0], "https://watch.example/first")

	app.Post(func() { source.Set(core.WebSrc("https://watch.example/second")) })
	checkWebErr(waitWebErrs(2)[1], "https://watch.example/second")

	app.Post(func() { ref.Load(core.WebSrc("https://watch.example/loaded")) })
	checkWebErr(waitWebErrs(3)[2], "https://watch.example/loaded")

	type namedErr struct {
		name string
		err  error
	}
	results := make(chan namedErr, 6)
	app.Post(func() {
		ref.Evaluate("1 + 1", func(_ string, err error) { results <- namedErr{"Evaluate", err} })
		ref.Snapshot(core.WebSnapshot{}, func(_ []byte, err error) { results <- namedErr{"Snapshot", err} })
		ref.Find(core.WebFind{Text: "watch"}, func(_ core.WebFindResult, err error) { results <- namedErr{"Find", err} })
		ref.Reload()
		ref.GoBack()
		ref.GoForward()
		ref.StopLoading()
		ref.PostMessage("hello")
		ref.InjectJavaScript("void 0")
		ref.SendInput(core.WebClick(1, 1))
		scope.SetWebCookies([]core.WebCookie{{Name: "s", Value: "1", Domain: "watch.example", Secure: true}}, func(err error) {
			results <- namedErr{"SetWebCookies", err}
		})
		scope.WebCookies(core.WebCookieFilter{URL: "https://watch.example/"}, func(_ []core.WebCookie, err error) {
			results <- namedErr{"WebCookies", err}
		})
		scope.ClearWebsiteData(func(err error) {
			results <- namedErr{"ClearWebsiteData", err}
		})
	})
	app.WaitUntil(5*time.Second, func() bool { return len(results) == 6 })
	for range 6 {
		r := <-results
		if !errors.Is(r.err, errors.ErrUnsupported) {
			t.Errorf("%s err = %v, want errors.ErrUnsupported", r.name, r.err)
		}
		if r.name != "Evaluate" && core.ErrorCode(r.err) != core.CodeUnavailable {
			t.Errorf("%s code = %q, want %q", r.name, core.ErrorCode(r.err), core.CodeUnavailable)
		}
	}
}

func TestWatchOSUnsupportedVideoNativeAndShader(t *testing.T) {
	prog, err := core.CompileWGSL("fn shade(uv: vec2f) -> vec4f { return vec4f(0.0, 1.0, 0.0, 1.0); }")
	if err != nil {
		t.Fatalf("CompileWGSL: %v", err)
	}
	var (
		supportsGPU atomic.Bool
		videoRef    core.Ref
		nativeRef   core.Ref
		videoErr    = make(chan error, 2)
		nativeErr   = make(chan error, 2)
		shaderErr   = make(chan error, 2)
		effectErr   = make(chan error, 2)
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		supportsGPU.Store(cx.Env().SupportsGPU())
		return core.View{
			Style: core.Style{Gap: 4},
			Children: []core.Node{
				core.Video{
					TestID:  "video",
					Ref:     &videoRef,
					Source:  "https://watch.example/clip.mp4",
					Style:   core.Style{Width: core.Pt(40), Height: core.Pt(30)},
					OnError: func(err error) { videoErr <- err },
				},
				core.Native{
					TestID:    "native",
					Ref:       &nativeRef,
					Component: "custom/map",
					Props:     map[string]any{"zoom": 5},
					Style:     core.Style{Width: core.Pt(40), Height: core.Pt(30)},
					OnError:   func(err error) { nativeErr <- err },
				},
				core.Icon{
					TestID:  "symbol",
					SVGFunc: lucide.Heart,
					Symbol:  &core.Symbol{Name: "heart.fill"},
				},
				core.Shader{
					TestID:  "shader",
					Program: prog,
					Style:   core.Style{Width: core.Pt(40), Height: core.Pt(30)},
					OnError: func(err error) { shaderErr <- err },
				},
				core.ShaderEffect{
					TestID:   "effect",
					Program:  prog,
					OnError:  func(err error) { effectErr <- err },
					Children: []core.Node{core.Text{Content: "fx"}},
				},
			},
		}
	})
	app.WaitFor("id:symbol", 5*time.Second)
	if supportsGPU.Load() {
		t.Fatal("Env.SupportsGPU() = true on watchOS, want false")
	}
	if v := app.Find("id:symbol"); v.Component != driver.SymbolComponent {
		t.Fatalf("SF Symbol mounted %q, want %q", v.Component, driver.SymbolComponent)
	}

	app.WaitUntil(5*time.Second, func() bool {
		return len(videoErr) > 0 && len(nativeErr) > 0 && len(shaderErr) > 0 && len(effectErr) > 0
	})

	ve := <-videoErr
	me, ok := errors.AsType[*core.MediaError](ve)
	if !ok || me.Reason != core.MediaErrorNoPlayer || !errors.Is(ve, errors.ErrUnsupported) {
		t.Fatalf("Video OnError = %#v, want *core.MediaError (MediaErrorNoPlayer) wrapping errors.ErrUnsupported", ve)
	}
	app.Post(func() { videoRef.Seek(time.Second) })
	app.Settle()

	ne := <-nativeErr
	if core.ErrorCode(ne) != core.CodeUnavailable || !errors.Is(ne, errors.ErrUnsupported) {
		t.Fatalf("Native OnError = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported", ne, core.ErrorCode(ne))
	}
	app.Post(func() { nativeRef.Command("recenter", nil) })
	app.Settle()

	se := <-shaderErr
	if core.ErrorCode(se) != core.CodeUnavailable || !errors.Is(se, errors.ErrUnsupported) {
		t.Fatalf("Shader OnError = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported", se, core.ErrorCode(se))
	}

	fe := <-effectErr
	if core.ErrorCode(fe) != core.CodeUnavailable || !errors.Is(fe, errors.ErrUnsupported) {
		t.Fatalf("ShaderEffect OnError = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported", fe, core.ErrorCode(fe))
	}
}

func TestWatchOSUnsupportedClipboard(t *testing.T) {
	watchos.UseRealServicesForTest(t)
	tmpFile := filepath.Join(t.TempDir(), "clip.txt")
	if err := os.WriteFile(tmpFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var (
		scope       *core.Scope
		writeRes    = make(chan core.ClipboardWrite, 1)
		readText    = make(chan string, 1)
		hasText     = make(chan bool, 1)
		hasImage    = make(chan bool, 1)
		readFiles   = make(chan []string, 1)
		readImgErr  = make(chan error, 1)
		readImgOK   atomic.Bool
		readItems   = make(chan error, 1)
		writeItems  = make(chan error, 1)
		writeFiles  = make(chan error, 1)
		changeCount = make(chan int64, 1)
		formats     = make(chan []string, 1)
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{TestID: "root", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	app.WaitFor("id:root", 5*time.Second)

	app.Post(func() {
		scope.SetClipboard("watch", core.ClipboardOptions{Done: func(w core.ClipboardWrite) { writeRes <- w }})
		scope.SetClipboardImage([]byte{0x89, 'P', 'N', 'G'})
		scope.ReadClipboard(func(s string) { readText <- s })
		scope.HasClipboardText(func(ok bool) { hasText <- ok })
		scope.HasClipboardImage(func(ok bool) { hasImage <- ok })
		scope.ReadClipboardFiles(func(u []string) { readFiles <- u })
		scope.ReadClipboardImage(func(_ core.ClipboardImage, ok bool, err error) {
			readImgOK.Store(ok)
			readImgErr <- err
		})
		scope.ReadClipboardItems(func(_ []core.ClipboardItem, err error) { readItems <- err })
		scope.WriteClipboardItems([]core.ClipboardItem{{Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte("a")}}}}, func(err error) {
			writeItems <- err
		})
		scope.WriteClipboardFiles([]string{tmpFile}, func(err error) { writeFiles <- err })
		scope.ClipboardChangeCount(func(n int64) { changeCount <- n })
		scope.ClipboardFormats(func(f []string) { formats <- f })
	})
	app.WaitUntil(5*time.Second, func() bool {
		return len(writeRes) == 1 && len(readText) == 1 && len(hasText) == 1 && len(hasImage) == 1 &&
			len(readFiles) == 1 && len(readImgErr) == 1 && len(readItems) == 1 && len(writeItems) == 1 &&
			len(writeFiles) == 1 && len(changeCount) == 1 && len(formats) == 1
	})

	if got := <-writeRes; got != core.ClipboardFailed {
		t.Errorf("SetClipboard = %v, want ClipboardFailed", got)
	}
	if got := <-readText; got != "" {
		t.Errorf("ReadClipboard = %q, want empty string", got)
	}
	if got := <-hasText; got {
		t.Errorf("HasClipboardText = true, want false")
	}
	if got := <-hasImage; got {
		t.Errorf("HasClipboardImage = true, want false")
	}
	if got := <-readFiles; len(got) != 0 {
		t.Errorf("ReadClipboardFiles = %v, want empty", got)
	}
	if readImgOK.Load() {
		t.Error("ReadClipboardImage ok = true, want false")
	}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"ReadClipboardImage", <-readImgErr},
		{"ReadClipboardItems", <-readItems},
		{"WriteClipboardItems", <-writeItems},
		{"WriteClipboardFiles", <-writeFiles},
	} {
		if core.ErrorCode(tc.err) != core.CodeUnavailable || !errors.Is(tc.err, errors.ErrUnsupported) {
			t.Errorf("%s err = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported",
				tc.name, tc.err, core.ErrorCode(tc.err))
		}
	}
	if got := <-changeCount; got != -1 {
		t.Errorf("ClipboardChangeCount = %d, want -1", got)
	}
	if got := <-formats; len(got) != 0 {
		t.Errorf("ClipboardFormats = %v, want empty", got)
	}
}

func TestWatchOSUnsupportedPickersFilesShareAndSpeech(t *testing.T) {
	watchos.UseRealServicesForTest(t)
	tmpFile := filepath.Join(t.TempDir(), "doc.txt")
	if err := os.WriteFile(tmpFile, []byte("watch"), 0o600); err != nil {
		t.Fatal(err)
	}
	var (
		scope        *core.Scope
		pickedImages = make(chan []core.PickedFile, 1)
		takePhotoErr = make(chan error, 1)
		scanCodeErr  = make(chan error, 1)
		trashErr     = make(chan error, 1)
		speechErr    = make(chan error, 1)
	)
	type namedErr struct {
		name string
		err  error
	}
	const wantErrs = 13
	errs := make(chan namedErr, wantErrs)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{TestID: "root", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}}
	})
	app.WaitFor("id:root", 5*time.Second)

	app.Post(func() {
		scope.PickImages(core.PickOptions{}, func(files []core.PickedFile) { pickedImages <- files })
		scope.TakePhoto(core.PhotoOptions{}, func(_ *core.PickedFile, err error) { takePhotoErr <- err })
		scope.ScanCode(core.ScanOptions{}, func(_ *core.ScannedCode, err error) { scanCodeErr <- err })
		scope.PickMedia(core.PickMediaOptions{}, func(_ []core.File, err error) { errs <- namedErr{"PickMedia", err} })
		scope.PickFiles(core.PickFilesOptions{}, func(_ []core.File, err error) { errs <- namedErr{"PickFiles", err} })
		scope.PickDirectories(core.PickDirectoriesOptions{}, func(_ []core.Directory, err error) { errs <- namedErr{"PickDirectories", err} })
		scope.OpenDirectory("tok", func(_ core.Directory, err error) { errs <- namedErr{"OpenDirectory", err} })
		scope.ReleaseDirectory("tok", func(err error) { errs <- namedErr{"ReleaseDirectory", err} })
		scope.OpenFile(core.SharedFile{Path: tmpFile}, func(_ bool, err error) { errs <- namedErr{"OpenFile", err} })
		scope.RevealFile(tmpFile, func(err error) { errs <- namedErr{"RevealFile", err} })
		scope.TrashFile(tmpFile, func(_ string, err error) { trashErr <- err })
		scope.Share(core.ShareOptions{Text: "hello"}, func(_ bool, err error) { errs <- namedErr{"Share", err} })
		scope.SaveFile(core.SaveOptions{Name: "out.txt", Data: []byte("x")}, func(_ bool, _ string, err error) { errs <- namedErr{"SaveFile", err} })
		scope.ChooseSaveDestination(core.SaveOptions{Name: "out.txt"}, func(_ string, err error) { errs <- namedErr{"ChooseSaveDestination", err} })
		scope.SavePhoto(core.PhotoSaveOptions{Name: "a.png", Data: []byte{1}}, func(_ bool, _ string, err error) { errs <- namedErr{"SavePhoto", err} })
		scope.SaveVideo(core.VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}, func(_ bool, _ string, err error) { errs <- namedErr{"SaveVideo", err} })
		scope.Capture(nil, func(_ []byte, err error) { errs <- namedErr{"Capture", err} })
		if _, err := scope.StartSpeech(core.SpeechOptions{OnEnd: func(_ string, err error) { speechErr <- err }}); err != nil {
			speechErr <- err
		}
	})

	app.WaitUntil(5*time.Second, func() bool {
		return len(pickedImages) == 1 && len(takePhotoErr) == 1 && len(scanCodeErr) == 1 &&
			len(trashErr) == 1 && len(speechErr) == 1 && len(errs) == cap(errs)
	})

	if files := <-pickedImages; len(files) != 0 {
		t.Errorf("PickImages returned %d files on watchOS, want 0", len(files))
	}
	if err := <-takePhotoErr; !errors.Is(err, core.ErrNoCamera) || !errors.Is(err, errors.ErrUnsupported) || core.ErrorCode(err) != core.CodeUnavailable {
		t.Errorf("TakePhoto err = %v (code=%q), want ErrNoCamera wrapping ErrUnsupported", err, core.ErrorCode(err))
	}
	if err := <-scanCodeErr; !errors.Is(err, core.ErrNoScanner) || !errors.Is(err, errors.ErrUnsupported) || core.ErrorCode(err) != core.CodeUnavailable {
		t.Errorf("ScanCode err = %v (code=%q), want ErrNoScanner wrapping ErrUnsupported", err, core.ErrorCode(err))
	}
	if err := <-trashErr; !errors.Is(err, core.ErrNoTrash) || !errors.Is(err, errors.ErrUnsupported) || core.ErrorCode(err) != core.CodeUnavailable {
		t.Errorf("TrashFile err = %v (code=%q), want ErrNoTrash wrapping ErrUnsupported", err, core.ErrorCode(err))
	}
	if err := <-speechErr; !errors.Is(err, core.SpeechUnavailable) || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("StartSpeech err = %v, want SpeechUnavailable matching ErrUnsupported", err)
	}
	for range cap(errs) {
		r := <-errs
		if core.ErrorCode(r.err) != core.CodeUnavailable || !errors.Is(r.err, errors.ErrUnsupported) {
			t.Errorf("%s err = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported",
				r.name, r.err, core.ErrorCode(r.err))
		}
	}
}
