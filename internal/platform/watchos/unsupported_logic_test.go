package watchos

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// watchUnsupportedHarness drives a real core.Tree configured with the watchOS
// environment against watchOS's unsupported view and service handlers.
type watchUnsupportedHarness struct {
	root   *core.Scope
	tree   *core.Tree
	events map[driver.NodeID]driver.EventMask
	queue  []driver.Event
	posts  []func()
}

func newWatchUnsupportedHarness(t *testing.T, build func(*core.Scope) core.Node) *watchUnsupportedHarness {
	t.Helper()
	env := buildEnvironment(2, driver.Edges{}, 0, "en-US", false, driver.LocaleSettings{},
		driver.OSVersion{Major: 11, Minor: 2}, driver.LifecycleActive)
	h := &watchUnsupportedHarness{events: map[driver.NodeID]driver.EventMask{}}
	root := core.NewRoot(core.RootOptions{
		Post: func(fn func()) { h.posts = append(h.posts, fn) },
	})
	t.Cleanup(root.Dispose)
	tree := core.NewTree(root, core.ApproxTextEngine{})
	tree.SetEnvironment(env)
	tree.Resize(driver.Size{Width: 198, Height: 242}, driver.Geometry{})
	tree.Mount(build)
	h.root, h.tree = root, tree
	h.flush()
	return h
}

func (h *watchUnsupportedHarness) report(ev driver.Event) {
	if ev.ID == 0 || h.events[ev.ID].Has(ev.Kind) {
		h.queue = append(h.queue, ev)
	}
}

func (h *watchUnsupportedHarness) apply(b *driver.MountBatch) {
	for i := range b.Items {
		it := &b.Items[i]
		switch it.Kind {
		case driver.ItemEvents:
			h.events[it.ID] = it.Events
		case driver.ItemDelete:
			delete(h.events, it.ID)
		case driver.ItemWeb:
			if it.Web() != nil {
				h.report(unsupportedWebEvent(it.ID, it.Web().Source))
			}
		case driver.ItemWebCommand:
			if ev, ok := unsupportedWebCommandEvent(it); ok {
				h.report(ev)
			}
		case driver.ItemVideo:
			if it.Video() != nil {
				h.report(unsupportedVideoEvent(it.ID))
			}
		case driver.ItemNative:
			if c := it.Native(); c != nil && c.Component != driver.SymbolComponent {
				h.report(unsupportedNativeEvent(it.ID))
			}
		case driver.ItemShader:
			if it.Shader() != nil {
				h.report(unsupportedShaderEvent(it.ID))
			}
		default:
			if ev, ok := unsupportedServiceEvent(it); ok {
				h.queue = append(h.queue, ev)
			}
		}
	}
}

func (h *watchUnsupportedHarness) flush() {
	for range 12 {
		batch := h.tree.Commit()
		if batch != nil && len(batch.Items) > 0 {
			h.apply(batch)
		}
		if len(h.posts) > 0 {
			posts := h.posts
			h.posts = nil
			for _, fn := range posts {
				fn()
			}
		}
		if len(h.queue) == 0 && len(h.posts) == 0 {
			if batch == nil || len(batch.Items) == 0 {
				return
			}
			continue
		}
		evs := h.queue
		h.queue = nil
		for _, ev := range evs {
			h.tree.Dispatch(ev)
		}
	}
}

func TestWatchOSUnsupportedViews(t *testing.T) {
	prog, err := core.CompileWGSL("fn shade(uv: vec2f) -> vec4f { return vec4f(1.0, 0.0, 0.0, 1.0); }")
	if err != nil {
		t.Fatalf("CompileWGSL: %v", err)
	}
	var (
		scope        *core.Scope
		webRef       core.Ref
		videoRef     core.Ref
		nativeRef    core.Ref
		webSrc       *core.Signal[core.WebSource]
		videoSrc     *core.Signal[string]
		webErrs      []error
		videoErrs    []error
		nativeErr    error
		shaderErr    error
		effectErr    error
		hasWebView   bool
		supportsGPU  bool
		evalRes      string
		evalErr      error
		evalDone     bool
		snapErr      error
		snapDone     bool
		findErr      error
		findDone     bool
		setCookieErr error
		listCookie   error
		clearDataErr error
	)
	h := newWatchUnsupportedHarness(t, func(cx *core.Scope) core.Node {
		scope = cx
		hasWebView = cx.Env().HasWebView()
		supportsGPU = cx.Env().SupportsGPU()
		webSrc = core.NewSignal(cx, core.WebSrc("https://watch.example/first"))
		videoSrc = core.NewSignal(cx, "https://watch.example/clip.mp4")
		return core.View{Children: []core.Node{
			core.WebView{
				Ref:        &webRef,
				SourceFunc: webSrc.Get,
				OnError:    func(err error) { webErrs = append(webErrs, err) },
			},
			core.Video{
				Ref:        &videoRef,
				SourceFunc: videoSrc.Get,
				OnError:    func(err error) { videoErrs = append(videoErrs, err) },
			},
			core.Native{
				Ref:       &nativeRef,
				Component: "custom/map",
				Props:     map[string]any{"zoom": 10},
				OnError:   func(err error) { nativeErr = err },
			},
			core.Shader{
				Program: prog,
				OnError: func(err error) { shaderErr = err },
			},
			core.ShaderEffect{
				Program:  prog,
				OnError:  func(err error) { effectErr = err },
				Children: []core.Node{core.Text{Content: "fx"}},
			},
		}}
	})
	if hasWebView {
		t.Fatal("Env.HasWebView() = true on watchOS, want false")
	}
	if supportsGPU {
		t.Fatal("Env.SupportsGPU() = true on watchOS, want false")
	}

	// WebView: initial mount, SourceFunc update, Ref.Load, Evaluate, Snapshot, Find, and WebCookies.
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
			t.Fatalf("WebError = %#v, want URL %q, empty Domain/Code, watchOS message", we, wantURL)
		}
	}
	if len(webErrs) != 1 {
		t.Fatalf("initial WebView errors = %v, want 1", webErrs)
	}
	checkWebErr(webErrs[0], "https://watch.example/first")

	h.root.Run(func() { webSrc.Set(core.WebSrc("https://watch.example/second")) })
	h.flush()
	if len(webErrs) != 2 {
		t.Fatalf("WebView errors after SourceFunc = %v, want 2", webErrs)
	}
	checkWebErr(webErrs[1], "https://watch.example/second")

	h.root.Run(func() { webRef.Load(core.WebSrc("https://watch.example/loaded")) })
	h.flush()
	if len(webErrs) != 3 {
		t.Fatalf("WebView errors after Ref.Load = %v, want 3", webErrs)
	}
	checkWebErr(webErrs[2], "https://watch.example/loaded")

	h.root.Run(func() {
		webRef.Evaluate("1 + 1", func(res string, err error) {
			evalDone, evalRes, evalErr = true, res, err
		})
		webRef.Snapshot(core.WebSnapshot{}, func(_ []byte, err error) {
			snapDone, snapErr = true, err
		})
		webRef.Find(core.WebFind{Text: "watch"}, func(_ core.WebFindResult, err error) {
			findDone, findErr = true, err
		})
		webRef.Reload()
		webRef.GoBack()
		webRef.GoForward()
		webRef.StopLoading()
		webRef.PostMessage("hi")
		webRef.InjectJavaScript("void 0")
		webRef.SendInput(core.WebClick(1, 1))
		scope.SetWebCookies([]core.WebCookie{{Name: "s", Value: "1", Domain: "watch.example", Secure: true}}, func(err error) {
			setCookieErr = err
		})
		scope.WebCookies(core.WebCookieFilter{URL: "https://watch.example/"}, func(_ []core.WebCookie, err error) {
			listCookie = err
		})
		scope.ClearWebsiteData(func(err error) { clearDataErr = err })
	})
	h.flush()
	if !evalDone || evalRes != "" || !errors.Is(evalErr, errors.ErrUnsupported) {
		t.Fatalf("Evaluate = done:%v res:%q err:%v, want errors.ErrUnsupported", evalDone, evalRes, evalErr)
	}
	for _, tc := range []struct {
		name string
		done bool
		err  error
	}{
		{"Snapshot", snapDone, snapErr},
		{"Find", findDone, findErr},
		{"SetWebCookies", setCookieErr != nil, setCookieErr},
		{"WebCookies", listCookie != nil, listCookie},
		{"ClearWebsiteData", clearDataErr != nil, clearDataErr},
	} {
		if !tc.done || core.ErrorCode(tc.err) != core.CodeUnavailable || !errors.Is(tc.err, errors.ErrUnsupported) {
			t.Errorf("%s = done:%v err:%v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported",
				tc.name, tc.done, tc.err, core.ErrorCode(tc.err))
		}
	}

	// Video: initial mount, source change, and Seek no-op.
	if len(videoErrs) != 1 {
		t.Fatalf("initial Video errors = %v, want 1", videoErrs)
	}
	checkVideoErr := func(got error) {
		t.Helper()
		me, ok := errors.AsType[*core.MediaError](got)
		if !ok {
			t.Fatalf("Video error = %T (%v), want *core.MediaError", got, got)
		}
		if me.Reason != core.MediaErrorNoPlayer || !errors.Is(got, errors.ErrUnsupported) {
			t.Fatalf("MediaError = %#v, want MediaErrorNoPlayer matching errors.ErrUnsupported", me)
		}
	}
	checkVideoErr(videoErrs[0])
	h.root.Run(func() {
		videoSrc.Set("https://watch.example/clip2.mp4")
		videoRef.Seek(time.Second)
	})
	h.flush()
	if len(videoErrs) != 2 {
		t.Fatalf("Video errors after source change = %v, want 2", videoErrs)
	}
	checkVideoErr(videoErrs[1])

	// Non-symbol Native component.
	if core.ErrorCode(nativeErr) != core.CodeUnavailable || !errors.Is(nativeErr, errors.ErrUnsupported) {
		t.Fatalf("Native OnError = %v (code=%q), want CodeUnavailable matching errors.ErrUnsupported",
			nativeErr, core.ErrorCode(nativeErr))
	}
	h.root.Run(func() { nativeRef.Command("recenter", nil) })
	h.flush()

	// Shader and ShaderEffect.
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"Shader", shaderErr},
		{"ShaderEffect", effectErr},
	} {
		if core.ErrorCode(tc.err) != core.CodeUnavailable || !errors.Is(tc.err, errors.ErrUnsupported) {
			t.Errorf("%s OnError = %v (code=%q), want CodeUnavailable matching errors.ErrUnsupported",
				tc.name, tc.err, core.ErrorCode(tc.err))
		}
	}
}

func TestWatchOSUnsupportedServices(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	var scope *core.Scope
	h := newWatchUnsupportedHarness(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})

	var (
		writeResult    core.ClipboardWrite
		writeDone      bool
		readText       = "sentinel"
		readTextDone   bool
		hasText        = true
		hasTextDone    bool
		hasImage       = true
		hasImageDone   bool
		readFiles      = []string{"sentinel"}
		readFilesDone  bool
		readImgOK      = true
		readImgErr     error
		readImgDone    bool
		readItemsErr   error
		writeItemsErr  error
		writeFilesErr  error
		changeCount    int64
		changeDone     bool
		formats        = []string{"sentinel"}
		formatsDone    bool
		pickedImages   = []core.PickedFile{{Name: "sentinel"}}
		pickImagesDone bool
		photoErr       error
		scanErr        error
		pickMediaErr   error
		pickFilesErr   error
		pickDirsErr    error
		openDirErr     error
		releaseDirErr  error
		openFileErr    error
		revealFileErr  error
		trashFileErr   error
		shareErr       error
		saveFileErr    error
		chooseSaveErr  error
		savePhotoErr   error
		saveVideoErr   error
		speechErr      error
		speechDone     bool
		captureErr     error
	)

	h.root.Run(func() {
		scope.SetClipboard("watch", core.ClipboardOptions{Done: func(w core.ClipboardWrite) {
			writeDone, writeResult = true, w
		}})
		scope.SetClipboardImage([]byte{0x89, 'P', 'N', 'G'})
		scope.ReadClipboard(func(text string) { readTextDone, readText = true, text })
		scope.HasClipboardText(func(ok bool) { hasTextDone, hasText = true, ok })
		scope.HasClipboardImage(func(ok bool) { hasImageDone, hasImage = true, ok })
		scope.ReadClipboardFiles(func(uris []string) { readFilesDone, readFiles = true, uris })
		scope.ReadClipboardImage(func(_ core.ClipboardImage, ok bool, err error) {
			readImgDone, readImgOK, readImgErr = true, ok, err
		})
		scope.ReadClipboardItems(func(_ []core.ClipboardItem, err error) { readItemsErr = err })
		scope.WriteClipboardItems([]core.ClipboardItem{{Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte("a")}}}}, func(err error) {
			writeItemsErr = err
		})
		scope.WriteClipboardFiles([]string{tmpFile}, func(err error) { writeFilesErr = err })
		scope.ClipboardChangeCount(func(n int64) { changeDone, changeCount = true, n })
		scope.ClipboardFormats(func(f []string) { formatsDone, formats = true, f })

		scope.PickImages(core.PickOptions{}, func(files []core.PickedFile) {
			pickImagesDone, pickedImages = true, files
		})
		scope.TakePhoto(core.PhotoOptions{}, func(_ *core.PickedFile, err error) { photoErr = err })
		scope.ScanCode(core.ScanOptions{}, func(_ *core.ScannedCode, err error) { scanErr = err })
		scope.PickMedia(core.PickMediaOptions{}, func(_ []core.File, err error) { pickMediaErr = err })
		scope.PickFiles(core.PickFilesOptions{}, func(_ []core.File, err error) { pickFilesErr = err })
		scope.PickDirectories(core.PickDirectoriesOptions{}, func(_ []core.Directory, err error) { pickDirsErr = err })
		scope.OpenDirectory("tok", func(_ core.Directory, err error) { openDirErr = err })
		scope.ReleaseDirectory("tok", func(err error) { releaseDirErr = err })
		scope.OpenFile(core.SharedFile{Path: tmpFile}, func(_ bool, err error) { openFileErr = err })
		scope.RevealFile(tmpFile, func(err error) { revealFileErr = err })
		scope.TrashFile(tmpFile, func(_ string, err error) { trashFileErr = err })
		scope.Share(core.ShareOptions{Text: "hello"}, func(_ bool, err error) { shareErr = err })
		scope.SaveFile(core.SaveOptions{Name: "out.txt", Data: []byte("x")}, func(_ bool, _ string, err error) { saveFileErr = err })
		scope.ChooseSaveDestination(core.SaveOptions{Name: "out.txt"}, func(_ string, err error) { chooseSaveErr = err })
		scope.SavePhoto(core.PhotoSaveOptions{Name: "a.png", Data: []byte{1}}, func(_ bool, _ string, err error) { savePhotoErr = err })
		scope.SaveVideo(core.VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}, func(_ bool, _ string, err error) { saveVideoErr = err })
		if _, err := scope.StartSpeech(core.SpeechOptions{OnEnd: func(_ string, err error) {
			speechDone, speechErr = true, err
		}}); err != nil {
			speechDone, speechErr = true, err
		}
		scope.Capture(nil, func(_ []byte, err error) { captureErr = err })
	})
	h.flush()

	if !writeDone || writeResult != core.ClipboardFailed {
		t.Errorf("SetClipboard = done:%v result:%v, want ClipboardFailed", writeDone, writeResult)
	}
	if !readTextDone || readText != "" {
		t.Errorf("ReadClipboard = done:%v text:%q, want empty string", readTextDone, readText)
	}
	if !hasTextDone || hasText {
		t.Errorf("HasClipboardText = done:%v ok:%v, want false", hasTextDone, hasText)
	}
	if !hasImageDone || hasImage {
		t.Errorf("HasClipboardImage = done:%v ok:%v, want false", hasImageDone, hasImage)
	}
	if !readFilesDone || len(readFiles) != 0 {
		t.Errorf("ReadClipboardFiles = done:%v files:%v, want empty", readFilesDone, readFiles)
	}
	if !readImgDone || readImgOK || core.ErrorCode(readImgErr) != core.CodeUnavailable || !errors.Is(readImgErr, errors.ErrUnsupported) {
		t.Errorf("ReadClipboardImage = done:%v ok:%v err:%v (code=%q), want CodeUnavailable + ErrUnsupported",
			readImgDone, readImgOK, readImgErr, core.ErrorCode(readImgErr))
	}
	if !changeDone || changeCount != -1 {
		t.Errorf("ClipboardChangeCount = done:%v count:%d, want -1", changeDone, changeCount)
	}
	if !formatsDone || len(formats) != 0 {
		t.Errorf("ClipboardFormats = done:%v formats:%v, want empty", formatsDone, formats)
	}
	if !pickImagesDone || len(pickedImages) != 0 {
		t.Errorf("PickImages = done:%v files:%v, want empty", pickImagesDone, pickedImages)
	}
	if !errors.Is(photoErr, core.ErrNoCamera) || !errors.Is(photoErr, errors.ErrUnsupported) || core.ErrorCode(photoErr) != core.CodeUnavailable {
		t.Errorf("TakePhoto err = %v (code=%q), want ErrNoCamera wrapping ErrUnsupported", photoErr, core.ErrorCode(photoErr))
	}
	if !errors.Is(scanErr, core.ErrNoScanner) || !errors.Is(scanErr, errors.ErrUnsupported) || core.ErrorCode(scanErr) != core.CodeUnavailable {
		t.Errorf("ScanCode err = %v (code=%q), want ErrNoScanner wrapping ErrUnsupported", scanErr, core.ErrorCode(scanErr))
	}
	if !errors.Is(trashFileErr, core.ErrNoTrash) || !errors.Is(trashFileErr, errors.ErrUnsupported) || core.ErrorCode(trashFileErr) != core.CodeUnavailable {
		t.Errorf("TrashFile err = %v (code=%q), want ErrNoTrash wrapping ErrUnsupported", trashFileErr, core.ErrorCode(trashFileErr))
	}
	if !speechDone || !errors.Is(speechErr, core.SpeechUnavailable) || !errors.Is(speechErr, errors.ErrUnsupported) {
		t.Errorf("StartSpeech = done:%v err:%v, want SpeechUnavailable matching ErrUnsupported", speechDone, speechErr)
	}

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"ReadClipboardItems", readItemsErr},
		{"WriteClipboardItems", writeItemsErr},
		{"WriteClipboardFiles", writeFilesErr},
		{"PickMedia", pickMediaErr},
		{"PickFiles", pickFilesErr},
		{"PickDirectories", pickDirsErr},
		{"OpenDirectory", openDirErr},
		{"ReleaseDirectory", releaseDirErr},
		{"OpenFile", openFileErr},
		{"RevealFile", revealFileErr},
		{"Share", shareErr},
		{"SaveFile", saveFileErr},
		{"ChooseSaveDestination", chooseSaveErr},
		{"SavePhoto", savePhotoErr},
		{"SaveVideo", saveVideoErr},
		{"Capture", captureErr},
	} {
		if core.ErrorCode(tc.err) != core.CodeUnavailable || !errors.Is(tc.err, errors.ErrUnsupported) {
			t.Errorf("%s err = %v (code=%q), want CodeUnavailable wrapping errors.ErrUnsupported",
				tc.name, tc.err, core.ErrorCode(tc.err))
		}
	}
}

func TestWatchOSUnsupportedDirectItems(t *testing.T) {
	// Direct ItemSpeech start answers SpeechUnavailable; stop/abort are silent no-ops.
	if ev, ok := unsupportedServiceEvent(&driver.MountItem{
		Kind: driver.ItemSpeech, Count: 7, Payload: &driver.SpeechRequest{Command: driver.SpeechStart},
	}); !ok || ev.Kind != driver.EventSpeech || ev.Count != 7 {
		t.Fatalf("ItemSpeech start = (%+v, %v)", ev, ok)
	} else if se, _ := ev.Data.(*driver.SpeechEvent); se == nil || se.Phase != driver.SpeechEnded || se.Error != driver.SpeechUnavailable {
		t.Fatalf("ItemSpeech start data = %#v, want SpeechEnded + SpeechUnavailable", ev.Data)
	}
	for _, cmd := range []driver.SpeechCommand{driver.SpeechStop, driver.SpeechAbort} {
		if ev, ok := unsupportedServiceEvent(&driver.MountItem{
			Kind: driver.ItemSpeech, Count: 7, Payload: &driver.SpeechRequest{Command: cmd},
		}); ok {
			t.Errorf("ItemSpeech cmd=%v unexpectedly answered %+v", cmd, ev)
		}
	}

	// Direct ItemSetClipboard / ItemSetClipboardItems / ItemSetClipboardFiles with Count != 0 carry errors.ErrUnsupported.
	for _, kind := range []driver.ItemKind{driver.ItemSetClipboard, driver.ItemSetClipboardItems, driver.ItemSetClipboardFiles} {
		ev, ok := unsupportedServiceEvent(&driver.MountItem{Kind: kind, Count: 11})
		if !ok || ev.Kind != driver.EventClipboard || ev.Count != 11 {
			t.Fatalf("%v = (%+v, %v)", kind, ev, ok)
		}
		res, _ := ev.Data.(driver.ClipboardResult)
		if !errors.Is(res.Err, errors.ErrUnsupported) {
			t.Errorf("%v ClipboardResult.Err = %v, want errors.ErrUnsupported", kind, res.Err)
		}
		if _, ok := unsupportedServiceEvent(&driver.MountItem{Kind: kind, Count: 0}); ok {
			t.Errorf("%v with Count=0 unexpectedly answered", kind)
		}
	}

	// Direct WebInjectJavaScript evaluate marker decodes to errors.ErrUnsupported.
	const marker = "nsgo-eval:1234:"
	script := "/* " + marker + " */"
	if _, ok := driver.WebEvaluateMarker(script); ok {
		ev, answered := unsupportedWebCommandEvent(&driver.MountItem{
			Kind: driver.ItemWebCommand, ID: 5, WebCommand: driver.WebInjectJavaScript, Value: script,
		})
		if !answered || ev.Kind != driver.EventMessage || ev.ID != 5 {
			t.Fatalf("WebInjectJavaScript eval = (%+v, %v)", ev, answered)
		}
		if _, err := driver.WebEvaluateAnswer(ev.Text[len(marker):]); !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("WebEvaluateAnswer = %v, want errors.ErrUnsupported", err)
		}
	}
}
