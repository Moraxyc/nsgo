//go:build linux && !android

package linux

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestVideoControlsReportAndHoldPlayback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "controls.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 20)
	loads := make(chan struct{}, 1)
	failures := make(chan error, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		return core.Video{Source: path, Muted: true, Controls: true, Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, OnLoad: func(core.VideoInfo) { loads <- struct{}{} }, OnPause: func(reason core.VideoPauseReason) {
			if reason != core.VideoPauseControls {
				events <- "wrong reason"
			} else {
				events <- "pause"
			}
		}, OnPlay: func() { events <- "play" }, OnError: func(err error) { failures <- err }}
	}, Options{Width: 400, Height: 300})
	select {
	case <-loads:
	case err := <-failures:
		skipWithoutPlayer(t, err)
		t.Fatal(err)
	// GStreamer starts the pipeline on its own thread, and a runner building
	// other packages at the same time can take longer than ten seconds to get
	// there: wait as long as the other native tests wait for a first event.
	case <-time.After(30 * time.Second):
		t.Fatal("video did not load")
	}
	var v *view
	w.onLoop(t, func() {
		for _, candidate := range w.views {
			if candidate != nil && candidate.video != nil {
				v = candidate
				break
			}
		}
	})
	if v == nil {
		t.Fatal("no native video")
	}
	event := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("event %s, want %s", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("missing %s callback", want)
		}
	}
	quiet := func() {
		t.Helper()
		time.Sleep(100 * time.Millisecond)
		select {
		case got := <-events:
			t.Fatalf("unexpected callback %s", got)
		default:
		}
	}
	var iconName func(uintptr) uintptr
	purego.RegisterLibFunc(&iconName, gtkLib, "gtk_button_get_icon_name")
	// Activate GtkMediaControls’ own button, which must report through the stream’s notification and then core’s callbacks.
	control := func() {
		var button uintptr
		w.onLoop(t, func() {
			wanted := "media-playback-start"
			if gtkMediaStreamGetPlaying(v.video.stream) != 0 {
				wanted = "media-playback-pause"
			}
			var find func(uintptr)
			find = func(widget uintptr) {
				if button != 0 {
					return
				}
				if goString(gTypeNameFromInstance(widget)) == "GtkButton" && strings.HasPrefix(goString(iconName(widget)), wanted) {
					button = widget
					return
				}
				for child := gtkWidgetGetFirstChild(widget); child != 0; child = gtkWidgetGetNextSibling(child) {
					find(child)
				}
			}
			find(v.video.child)
			if button != 0 {
				gSignalEmitByName(button, cstr("clicked"))
			}
		})
		if button == 0 {
			t.Fatal("GtkMediaControls has no play/pause button")
		}
	}
	configure := func(change func(*driver.VideoConfig)) {
		w.onLoop(t, func() { c := v.video.config; change(&c); w.configureVideo(v, &c) })
	}
	check := func(playing bool) {
		t.Helper()
		var got bool
		w.onLoop(t, func() { got = gtkMediaStreamGetPlaying(v.video.stream) != 0 })
		if got != playing {
			t.Fatalf("playing=%v, want %v", got, playing)
		}
	}
	quiet()
	control()
	event("pause")
	configure(func(c *driver.VideoConfig) { c.Volume = .3 })
	quiet()
	check(false)
	control()
	event("play")
	configure(func(c *driver.VideoConfig) { c.Paused = true })
	quiet()
	check(false)
	control()
	event("play")
	configure(func(c *driver.VideoConfig) { c.Rate = 1.25 })
	quiet()
	check(true)
	configure(func(c *driver.VideoConfig) { c.Paused = false })
	quiet()
	configure(func(c *driver.VideoConfig) { c.Paused = true })
	quiet()
	check(false)
}

func TestVideoSourceClearStopsProgressTimerAndRapidClose(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	path := filepath.Join(t.TempDir(), "swap.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	loads := make(chan struct{}, 4)
	failures := make(chan error, 4)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		return core.Video{
			Source:           path,
			Muted:            true,
			ProgressInterval: 20 * time.Millisecond,
			Style:            core.Style{Width: core.Pt(240), Height: core.Pt(180)},
			OnLoad:           func(core.VideoInfo) { loads <- struct{}{} },
			OnError:          func(err error) { failures <- err },
		}
	}, Options{Width: 300, Height: 240})

	select {
	case <-loads:
	case err := <-failures:
		skipWithoutPlayer(t, err)
		t.Fatal(err)
	case <-time.After(30 * time.Second):
		t.Fatal("video did not load")
	}

	w.onLoop(t, func() {
		var v *view
		for _, candidate := range w.views {
			if candidate != nil && candidate.video != nil {
				v = candidate
				break
			}
		}
		if v == nil {
			t.Fatal("no native video view")
		}
		if v.video.timer == 0 || v.video.timerData == 0 {
			t.Fatal("progress timer was not started for playing video")
		}
		oldTimerData := v.video.timerData

		// Rapidly swap, clear, reopen, and close the stream.
		for range 3 {
			c := v.video.config
			c.Source = ""
			w.configureVideo(v, &c)
			if v.video.timer != 0 || v.video.timerData != 0 {
				t.Fatalf("clearing source leaked progress timer: timer=%d data=%d", v.video.timer, v.video.timerData)
			}
			if _, ok := videoTimers.Load(oldTimerData); ok {
				t.Fatal("cleared source left stale entry in videoTimers")
			}
			c.Source = path
			w.configureVideo(v, &c)
			oldTimerData = v.video.timerData
		}
		w.closeVideo(v)
		if _, ok := videoTimers.Load(oldTimerData); ok {
			t.Fatal("closeVideo left stale entry in videoTimers")
		}
	})
}

// TestVideoSourceSwapsReleaseGstPlayOffTheGTKThread swaps a video's source again and again while each new GstPlay is still starting. Every player must be disposed explicitly, off the GTK thread, while a reference still keeps it alive: joining the player's thread blocks for good where GStreamer deadlocks tearing a source down, and the player's own thread and GStreamer's streaming threads must not drop its last reference.
func TestVideoSourceSwapsReleaseGstPlayOffTheGTKThread(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	path := filepath.Join(t.TempDir(), "swaps.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	loads := make(chan struct{}, 1)
	failures := make(chan error, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		return core.Video{
			Source:  path,
			Muted:   true,
			Style:   core.Style{Width: core.Pt(240), Height: core.Pt(180)},
			OnLoad:  func(core.VideoInfo) { loads <- struct{}{} },
			OnError: func(err error) { failures <- err },
		}
	}, Options{Width: 300, Height: 240})
	select {
	case <-loads:
	case err := <-failures:
		skipWithoutPlayer(t, err)
		t.Fatal(err)
	case <-time.After(30 * time.Second):
		t.Fatal("video did not load")
	}

	type disposal struct {
		thread int
		refs   uint32
	}
	var weakRef func(uintptr, uintptr, uintptr)
	purego.RegisterLibFunc(&weakRef, gobjectLib, "g_object_weak_ref")
	var mu sync.Mutex
	var disposals []disposal
	notify := purego.NewCallback(func(_, object uintptr) {
		// GObject keeps its reference count after the GTypeInstance pointer. Dropping the last reference disposes an object holding one; g_object_run_dispose holds another of its own.
		refs := atomic.LoadUint32((*uint32)(cPointer(object + unsafe.Sizeof(uintptr(0)))))
		mu.Lock()
		disposals = append(disposals, disposal{syscall.Gettid(), refs})
		mu.Unlock()
	})
	var gtkThread, players int
	var v *view
	watch := func() {
		if v.video.player == nil {
			t.Fatal("the video has no GstPlay player")
		}
		weakRef(v.video.player.play, notify, 0)
		players++
	}
	w.onLoop(t, func() {
		gtkThread = syscall.Gettid()
		for _, candidate := range w.views {
			if candidate != nil && candidate.video != nil {
				v = candidate
				break
			}
		}
		if v == nil {
			t.Fatal("no native video view")
		}
		watch()
	})
	for range 10 {
		w.onLoop(t, func() {
			for range 3 {
				c := v.video.config
				c.Source = ""
				w.configureVideo(v, &c)
				c.Source = path
				w.configureVideo(v, &c)
				watch()
			}
		})
	}
	w.onLoop(t, func() { w.closeVideo(v) })

	deadline := time.Now().Add(15 * time.Second)
	for {
		mu.Lock()
		disposed := slices.Clone(disposals)
		mu.Unlock()
		if len(disposed) == players || time.Now().After(deadline) {
			for i, d := range disposed {
				if d.thread == gtkThread || d.refs < 2 {
					t.Errorf("player %d of %d was disposed on thread %d holding %d references; the GTK thread is %d", i+1, players, d.thread, d.refs, gtkThread)
				}
			}
			if stuck := players - len(disposed); stuck > 0 {
				// GStreamer before 1.24.11 can deadlock tearing a pipeline down for good (gstreamer#4075); that keeps a retiring goroutine and its player, but no more.
				if gstreamerAtLeast(1, 24, 11) {
					t.Fatalf("%d of %d players were disposed after their sources closed", len(disposed), players)
				}
				t.Logf("%d of %d players are stuck in a GStreamer teardown deadlock", stuck, players)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestVideoClosesItsPaintableSinkOnTheGTKThread closes a video playing through gtk4paintablesink and keeps the GTK thread out of its main context until the player is gone, as the loop does between two iterations and after its end. The sink's flush must wait for the GTK thread rather than run on GstPlay's, where glib-rs aborts the process, and the sink's last reference must go on the GTK thread too.
func TestVideoClosesItsPaintableSinkOnTheGTKThread(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if !gstFeature("gtk4paintablesink") {
		t.Skip("GStreamer has no gtk4paintablesink")
	}
	path := filepath.Join(t.TempDir(), "sink.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	var weakRef func(uintptr, uintptr, uintptr)
	purego.RegisterLibFunc(&weakRef, gobjectLib, "g_object_weak_ref")
	var thread atomic.Pointer[chan int]
	disposed := purego.NewCallback(func(_, _ uintptr) { *thread.Load() <- syscall.Gettid() })
	for _, paused := range []bool{false, true} {
		t.Run(map[bool]string{false: "playing", true: "paused"}[paused], func(t *testing.T) {
			frames := make(chan struct{}, 1)
			failures := make(chan error, 1)
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				return core.Video{
					Source:       path,
					Muted:        true,
					Repeat:       true,
					Paused:       paused,
					Style:        core.Style{Width: core.Pt(240), Height: core.Pt(180)},
					OnFirstFrame: func() { frames <- struct{}{} },
					OnError:      func(err error) { failures <- err },
				}
			}, Options{Width: 300, Height: 240})
			select {
			case <-frames:
			case err := <-failures:
				skipWithoutPlayer(t, err)
				t.Fatal(err)
			case <-time.After(30 * time.Second):
				t.Fatal("the video showed no frame")
			}
			disposals := make(chan int, 2)
			thread.Store(&disposals)
			var gtkThread int
			w.onLoop(t, func() {
				gtkThread = syscall.Gettid()
				var v *view
				for _, candidate := range w.views {
					if candidate != nil && candidate.video != nil {
						v = candidate
					}
				}
				if v == nil || v.video.player == nil || v.video.player.appSink {
					t.Fatal("the video does not play through gtk4paintablesink")
				}
				// The player's ends once its thread has stopped the pipeline.
				weakRef(v.video.player.play, disposed, 0)
				weakRef(v.video.player.sink, disposed, 0)
				w.closeVideo(v)
				select {
				case got := <-disposals:
					if got == gtkThread {
						t.Error("the player was disposed on the GTK thread")
					}
				case <-time.After(8 * time.Second):
					t.Fatal("the player was not disposed while the GTK thread was busy")
				}
			})
			select {
			case got := <-disposals:
				if got != gtkThread {
					t.Errorf("the sink was disposed on thread %d; the GTK thread is %d", got, gtkThread)
				}
			case <-time.After(10 * time.Second):
				t.Error("the sink was not disposed")
			}
		})
	}
}

// gstreamerAtLeast reports whether the GStreamer library in use is at least major.minor.micro.
func gstreamerAtLeast(major, minor, micro uint32) bool {
	var version func(*uint32, *uint32, *uint32, *uint32)
	h, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return false
	}
	purego.RegisterLibFunc(&version, h, "gst_version")
	var gotMajor, gotMinor, gotMicro, nano uint32
	version(&gotMajor, &gotMinor, &gotMicro, &nano)
	return slices.Compare([]uint32{gotMajor, gotMinor, gotMicro}, []uint32{major, minor, micro}) >= 0
}

// skipWithoutPlayer skips a test whose video failed because GStreamer has no playbin3 to play it with.
func skipWithoutPlayer(t *testing.T, err error) {
	t.Helper()
	if me, ok := err.(*core.MediaError); ok && me.Reason == core.MediaErrorNoPlayer {
		t.Skip(err)
	}
}

// TestVideoPrerollsWhenItsSourceStartsBeforeItsDecoder holds the thread that takes a playbin3 to PAUSED right after uridecodebin3 has started its source, as a busy machine does now and then. uridecodebin3 brings its decodebin3 to PAUSED only after that (gstreamer#5450): unless videoSourceAdded moves decodebin3 first, the source's stream reaches a decodebin3 still in READY and the pipeline never prerolls.
func TestVideoPrerollsWhenItsSourceStartsBeforeItsDecoder(t *testing.T) {
	if testing.Short() {
		t.Skip("plays a video")
	}
	if !bindVideoGST() {
		t.Skip("GstPlay or scaletempo is not installed")
	}
	path := filepath.Join(t.TempDir(), "preroll.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	var filenameToURI func(*byte, uintptr, uintptr) uintptr
	purego.RegisterLibFunc(&filenameToURI, glibLib, "g_filename_to_uri")
	const (
		paused       = 3 // GST_STATE_PAUSED
		null         = 1 // GST_STATE_NULL
		stateSuccess = 1 // GST_STATE_CHANGE_SUCCESS
		iteratorOK   = 1 // GST_ITERATOR_OK
	)
	uri := filenameToURI(cstr(path), 0, 0)
	defer gFree(uri)
	pipeline := videoGST.element(cstr("playbin3"), nil)
	if pipeline == 0 {
		t.Skip("GStreamer has no playbin3")
	}
	videoGST.refSink(pipeline)
	defer func() {
		gstElementSetState(pipeline, null)
		gObjectUnref(pipeline)
	}()
	videoGST.setObject(pipeline, cstr("uri"), uri,
		cstr("video-sink"), videoGST.element(cstr("fakesink"), nil),
		cstr("audio-sink"), videoGST.element(cstr("fakesink"), nil), uintptr(0))
	gSignalConnect(pipeline, "deep-element-added", videoGST.sourceAdded, 0)

	// uridecodebin3 announces its current URI once it has started the source, before GstBin moves its children to PAUSED: hold the state change there, after the source's state lock is released.
	var held atomic.Int32
	hold := purego.NewCallback(func(bin, _, _ uintptr) {
		var state, pending int32
		if gstElementGetState(bin, &state, &pending, 0); pending == paused && held.Add(1) == 1 {
			time.Sleep(300 * time.Millisecond)
		}
	})
	children := videoGST.children(pipeline)
	var child gValue
	for videoGST.nextChild(children, &child) == iteratorOK {
		if e := videoGST.valueObject(&child); goString(videoGST.typeName(e)) == "GstURIDecodeBin3" {
			gSignalConnect(e, "notify::current-uri", hold, 0)
		}
	}
	videoGST.unsetValue(&child)
	videoGST.freeChildren(children)

	gstElementSetState(pipeline, paused)
	var state, pending int32
	if ret := gstElementGetState(pipeline, &state, &pending, uint64(10*time.Second)); ret != stateSuccess || state != paused {
		t.Fatalf("the pipeline did not preroll: get_state returned %d, state %d, pending %d", ret, state, pending)
	}
	if held.Load() == 0 {
		t.Fatal("uridecodebin3 never announced its URI on its way to PAUSED, so the state change was never held")
	}
}

// TestVideoPrerollStallReportsLoadError blocks a GstPlay pipeline's source
// during preroll so it never reaches PAUSED or emits media info, and asserts
// that the bounded preroll timeout delivers a load error to the app without
// ever delivering OnLoad, then verifies a subsequent working source loads.
func TestVideoPrerollStallReportsLoadError(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	dir := t.TempDir()
	stalledPath := filepath.Join(dir, "stalled.webm")
	okPath := filepath.Join(dir, "ok.webm")
	if err := os.WriteFile(stalledPath, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(okPath, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}

	// The root runs on the window's loop, which may build it after startTestWindow returns, so the setter comes back through a channel rather than a variable the test reads.
	setters := make(chan func(string), 1)
	loads := make(chan core.VideoInfo, 4)
	failures := make(chan error, 4)
	pauses := make(chan core.VideoPauseReason, 4)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		src := core.NewSignal(cx, "")
		select {
		case setters <- func(s string) { cx.Post(func() { src.Set(s) }) }:
		default:
		}
		return core.Video{
			SourceFunc: src.Get,
			Muted:      true,
			Style:      core.Style{Width: core.Pt(240), Height: core.Pt(180)},
			OnLoad:     func(info core.VideoInfo) { loads <- info },
			OnPause:    func(r core.VideoPauseReason) { pauses <- r },
			OnError:    func(err error) { failures <- err },
		}
	}, Options{Width: 300, Height: 240})
	var setSource func(string)
	select {
	case setSource = <-setters:
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not build its root")
	}

	var hasGST, hasHTTP bool
	w.onLoop(t, func() {
		hasGST = bindVideoGST()
		if hasGST {
			hasHTTP = gstFeature("souphttpsrc")
		}
	})
	if !hasGST {
		t.Skip("GstPlay or scaletempo is not installed")
	}

	origTimeout := videoPrerollTimeout
	origHook := videoPipelineHook
	unblock := make(chan struct{})
	var unblockOnce sync.Once
	release := func() { unblockOnce.Do(func() { close(unblock) }) }
	t.Cleanup(func() {
		release()
		w.onLoop(t, func() {
			videoPrerollTimeout = origTimeout
			videoPipelineHook = origHook
		})
	})

	stalled := make(chan struct{}, 1)
	var stallActive atomic.Bool
	stallActive.Store(true)
	blockSource := purego.NewCallback(func(_, _, _ uintptr) {
		if !stallActive.Load() {
			return
		}
		select {
		case stalled <- struct{}{}:
		default:
		}
		<-unblock
	})

	w.onLoop(t, func() {
		videoPrerollTimeout = time.Second
		videoPipelineHook = func(pipeline uintptr) {
			if stallActive.Load() {
				gSignalConnect(pipeline, "source-setup", blockSource, 0)
			}
		}
	})

	setSource(stalledPath)

	select {
	case <-stalled:
	case <-time.After(10 * time.Second):
		t.Fatal("pipeline never reached source-setup")
	}

	select {
	case err := <-failures:
		me, ok := err.(*core.MediaError)
		if !ok || me.Reason != core.MediaErrorOther || me.Message == "" {
			t.Fatalf("unexpected preroll timeout error: %T %v", err, err)
		}
	case info := <-loads:
		t.Fatalf("stalled video unexpectedly loaded: %+v", info)
	case <-time.After(5 * time.Second):
		t.Fatal("stalled video did not report a load error within the preroll timeout")
	}

	// Releasing the blocked source must not deliver a late OnLoad or spurious OnPause.
	release()
	time.Sleep(200 * time.Millisecond)
	select {
	case info := <-loads:
		t.Fatalf("retired stalled pipeline delivered late OnLoad: %+v", info)
	case r := <-pauses:
		t.Fatalf("stalled video delivered spurious OnPause: %v", r)
	default:
	}

	// Switching to a healthy source recovers and loads normally.
	stallActive.Store(false)
	w.onLoop(t, func() {
		videoPrerollTimeout = origTimeout
		videoPipelineHook = nil
	})
	setSource(okPath)
	select {
	case <-loads:
	case err := <-failures:
		t.Fatalf("recovery video failed: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("recovery video did not load")
	}

	if hasHTTP {
		t.Run("stalled HTTP source", func(t *testing.T) {
			httpUnblock := make(chan struct{})
			var httpOnce sync.Once
			releaseHTTP := func() { httpOnce.Do(func() { close(httpUnblock) }) }
			requested := make(chan struct{}, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				select {
				case requested <- struct{}{}:
				default:
				}
				select {
				case <-httpUnblock:
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(func() {
				releaseHTTP()
				srv.Close()
				w.onLoop(t, func() { videoPrerollTimeout = origTimeout })
			})

			w.onLoop(t, func() { videoPrerollTimeout = time.Second })
			setSource(srv.URL + "/stall.webm")

			select {
			case <-requested:
			case <-time.After(10 * time.Second):
				t.Fatal("souphttpsrc never requested the stalled HTTP URL")
			}
			select {
			case err := <-failures:
				if me, ok := err.(*core.MediaError); !ok || me.Reason != core.MediaErrorOther {
					t.Fatalf("unexpected HTTP stall error: %T %v", err, err)
				}
			case info := <-loads:
				t.Fatalf("stalled HTTP video unexpectedly loaded: %+v", info)
			case <-time.After(5 * time.Second):
				t.Fatal("stalled HTTP video did not time out before souphttpsrc's own timeout")
			}
			select {
			case r := <-pauses:
				t.Fatalf("stalled HTTP video delivered spurious OnPause: %v", r)
			default:
			}
			releaseHTTP()
		})
	}
}

// TestVideoPlaybinDisablesDeinterlaceAndHandlesRapidOpenClose verifies that
// openGSTVideo clears GST_PLAY_FLAG_DEINTERLACE on playbin3 so playsink never
// constructs its vdbin/deinterlace chain upstream of vqueue (nsgo#6813), that
// both paused and autoplaying sources load, and that rapid open/close and
// source swaps while opening retire cleanly.
func TestVideoPlaybinDisablesDeinterlaceAndHandlesRapidOpenClose(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "deinterlace.webm")
	path2 := filepath.Join(dir, "deinterlace-paused.webm")
	if err := os.WriteFile(path, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path2, videoRateClip, 0600); err != nil {
		t.Fatal(err)
	}

	var (
		mu             sync.Mutex
		sawFlags       []uint32
		sawDeinterlace atomic.Int32
	)
	checkElement := purego.NewCallback(func(_, _, element, _ uintptr) {
		if goString(videoGST.typeName(element)) == "GstDeinterlace" {
			sawDeinterlace.Add(1)
		}
	})

	setters := make(chan func(src string, paused bool), 1)
	loads := make(chan core.VideoInfo, 8)
	failures := make(chan error, 8)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		src := core.NewSignal(cx, "")
		paused := core.NewSignal(cx, false)
		select {
		case setters <- func(s string, p bool) {
			cx.Post(func() {
				paused.Set(p)
				src.Set(s)
			})
		}:
		default:
		}
		return core.Video{
			SourceFunc: src.Get,
			PausedFunc: paused.Get,
			Muted:      true,
			Style:      core.Style{Width: core.Pt(240), Height: core.Pt(180)},
			OnLoad:     func(info core.VideoInfo) { loads <- info },
			OnError:    func(err error) { failures <- err },
		}
	}, Options{Width: 300, Height: 240})

	var setVideo func(string, bool)
	select {
	case setVideo = <-setters:
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not build its root")
	}

	var hasGST bool
	origHook := videoPipelineHook
	t.Cleanup(func() {
		w.onLoop(t, func() { videoPipelineHook = origHook })
	})
	w.onLoop(t, func() {
		hasGST = bindVideoGST()
		if hasGST {
			videoPipelineHook = func(pipeline uintptr) {
				var flags uint32
				gObjectGet(pipeline, cstr("flags"), &flags, uintptr(0))
				mu.Lock()
				sawFlags = append(sawFlags, flags)
				mu.Unlock()
				gSignalConnect(pipeline, "deep-element-added", checkElement, 0)
			}
		}
	})
	if !hasGST {
		t.Skip("GstPlay or scaletempo is not installed")
	}

	// 1. Autoplaying video loads cleanly with GST_PLAY_FLAG_DEINTERLACE cleared.
	setVideo(path, false)
	select {
	case <-loads:
	case err := <-failures:
		skipWithoutPlayer(t, err)
		t.Fatal(err)
	case <-time.After(30 * time.Second):
		t.Fatal("autoplaying video did not load")
	}

	// 2. Swapping to a second source reloads cleanly without deinterlace.
	setVideo(path2, false)
	select {
	case <-loads:
	case err := <-failures:
		t.Fatalf("second video failed: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("second video did not load")
	}

	// 3. Rapid open/close and source-swap cycles across paused and playing configs.
	var v *view
	w.onLoop(t, func() {
		for _, candidate := range w.views {
			if candidate != nil && candidate.video != nil {
				v = candidate
				break
			}
		}
	})
	if v == nil {
		t.Fatal("no native video view")
	}
	for i := range 20 {
		paused := i%2 == 0
		w.onLoop(t, func() {
			c := v.video.config
			c.Source = ""
			w.configureVideo(v, &c)
			c.Paused = paused
			c.Source = path
			w.configureVideo(v, &c)
		})
		if i%5 == 4 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	w.onLoop(t, func() { w.closeVideo(v) })

	const (
		gstPlayFlagVideo       uint32 = 0x001
		gstPlayFlagAudio       uint32 = 0x002
		gstPlayFlagDeinterlace uint32 = 0x200
	)
	mu.Lock()
	flagsCopy := slices.Clone(sawFlags)
	mu.Unlock()
	if len(flagsCopy) < 2 {
		t.Fatalf("pipeline hook saw %d pipelines, want at least 2", len(flagsCopy))
	}
	for i, f := range flagsCopy {
		if f&gstPlayFlagDeinterlace != 0 {
			t.Errorf("pipeline %d kept GST_PLAY_FLAG_DEINTERLACE set (flags=%#x)", i, f)
		}
		if f&(gstPlayFlagVideo|gstPlayFlagAudio) != (gstPlayFlagVideo | gstPlayFlagAudio) {
			t.Errorf("pipeline %d lost video/audio playbin flags (flags=%#x)", i, f)
		}
	}
	if n := sawDeinterlace.Load(); n != 0 {
		t.Fatalf("playsink added %d GstDeinterlace elements, want 0", n)
	}
}
