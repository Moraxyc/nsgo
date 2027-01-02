//go:build linux && !android

package linux

import (
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestBackdropReleaseAndClear(t *testing.T) {
	origUnref := gskRenderNodeUnref
	origDisconnect := gSignalHandlerDisconnect
	t.Cleanup(func() {
		gskRenderNodeUnref = origUnref
		gSignalHandlerDisconnect = origDisconnect
	})

	var unreffed []uintptr
	gskRenderNodeUnref = func(node uintptr) { unreffed = append(unreffed, node) }
	type disconnectCall struct {
		obj uintptr
		id  uint64
	}
	var disconnected []disconnectCall
	gSignalHandlerDisconnect = func(obj uintptr, id uint64) {
		disconnected = append(disconnected, disconnectCall{obj, id})
	}

	v1 := &view{id: 1}
	v2 := &view{id: 2}
	w := &window{
		backdropClock:        0x10,
		backdropClockHandler: 77,
		backdrops: map[*view]uintptr{
			v1: 0x101,
			v2: 0x102,
		},
	}

	w.releaseBackdrop(v1)
	if !slices.Equal(unreffed, []uintptr{0x101}) {
		t.Fatalf("after releaseBackdrop(v1), unreffed = %x, want [101]", unreffed)
	}
	if _, ok := w.backdrops[v1]; ok {
		t.Fatal("v1 still in w.backdrops after releaseBackdrop")
	}
	if w.backdrops[v2] != 0x102 {
		t.Fatalf("v2 backdrop = %x, want 102", w.backdrops[v2])
	}

	w.clearBackdrops()
	if !slices.Equal(unreffed, []uintptr{0x101, 0x102}) {
		t.Fatalf("after clearBackdrops, unreffed = %x, want [101 102]", unreffed)
	}
	if len(disconnected) != 1 || disconnected[0] != (disconnectCall{0x10, 77}) {
		t.Fatalf("disconnected = %+v, want [{0x10 77}]", disconnected)
	}
	if w.backdropClock != 0 || w.backdropClockHandler != 0 || len(w.backdrops) != 0 {
		t.Fatalf("backdrops not cleared: clock=%x handler=%d len=%d", w.backdropClock, w.backdropClockHandler, len(w.backdrops))
	}
}

func TestReleaseSurfaceTeardownOwnedBackdropsPinchAndTasks(t *testing.T) {
	origUnrefNode := gskRenderNodeUnref
	origDisconnect := gSignalHandlerDisconnect
	origSourceRemove := gSourceRemove
	origWinDestroy := gtkWindowDestroy
	origObjUnref := gObjectUnref
	origIdleAdd := gIdleAdd
	t.Cleanup(func() {
		gskRenderNodeUnref = origUnrefNode
		gSignalHandlerDisconnect = origDisconnect
		gSourceRemove = origSourceRemove
		gtkWindowDestroy = origWinDestroy
		gObjectUnref = origObjUnref
		gIdleAdd = origIdleAdd
	})

	var unreffedNodes []uintptr
	gskRenderNodeUnref = func(node uintptr) { unreffedNodes = append(unreffedNodes, node) }
	var disconnected []uint64
	gSignalHandlerDisconnect = func(_ uintptr, id uint64) { disconnected = append(disconnected, id) }
	var removedSources []uint32
	gSourceRemove = func(id uint32) { removedSources = append(removedSources, id) }
	var destroyedWins []uintptr
	gtkWindowDestroy = func(win uintptr) { destroyedWins = append(destroyedWins, win) }
	gObjectUnref = func(uintptr) {}
	gIdleAdd = func(uintptr, uintptr) uint32 { return 1 }

	parent := &window{
		handle:               0x9001,
		embedded:             true,
		backdropClock:        0x20,
		backdropClockHandler: 88,
		pinchTimeout:         33,
		keyWait:              keyWait{src: 35},
	}
	bv := &view{id: 1, win: parent}
	parent.backdrops = map[*view]uintptr{bv: 0x201}

	child := &window{
		handle:               0x9002,
		opener:               parent,
		win:                  0x3001,
		backdropClock:        0x21,
		backdropClockHandler: 89,
		pinchTimeout:         34,
	}
	cv := &view{id: 1, win: child}
	child.backdrops = map[*view]uintptr{cv: 0x202}

	windowHandles.Store(parent.handle, parent)
	windowHandles.Store(child.handle, child)
	t.Cleanup(func() {
		windowHandles.Delete(parent.handle)
		windowHandles.Delete(child.handle)
	})

	var pipes [2]int
	if err := syscall.Pipe(pipes[:]); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipes[1])
	fd := int32(pipes[0])

	var drainedUnderClosing bool
	var reentrantAccepted bool
	if !parent.post(func() {
		drainedUnderClosing = parent.closing.Load()
		reentrantAccepted = parent.post(func() { t.Error("re-entrant post during closeTasks should not run") })
		syscall.Close(int(fd))
	}) {
		t.Fatal("parent.post rejected before releaseSurface")
	}

	parent.releaseSurface()

	if !drainedUnderClosing {
		t.Fatal("queued task did not drain under w.closing == true")
	}
	if reentrantAccepted {
		t.Fatal("re-entrant w.post during closeTasks returned true")
	}
	if err := syscall.Close(int(fd)); err != syscall.EBADF {
		t.Fatalf("fd close after drain = %v, want EBADF (already closed)", err)
	}
	if parent.post(func() { t.Error("post after releaseSurface should not run") }) {
		t.Fatal("parent.post accepted after releaseSurface")
	}
	if windowOf(parent.handle) != nil {
		t.Fatal("parent handle remained in windowHandles")
	}
	if windowOf(child.handle) != nil {
		t.Fatal("owned child handle remained in windowHandles")
	}
	if child.win != 0 || !slices.Contains(destroyedWins, uintptr(0x3001)) {
		t.Fatalf("owned child window not destroyed: win=%x destroyed=%x", child.win, destroyedWins)
	}
	if parent.pinchTimeout != 0 || child.pinchTimeout != 0 || parent.keyWait.src != 0 {
		t.Fatalf("timeouts not cleared: parent=%d child=%d keyWait=%d", parent.pinchTimeout, child.pinchTimeout, parent.keyWait.src)
	}
	if !slices.Contains(removedSources, uint32(33)) || !slices.Contains(removedSources, uint32(34)) || !slices.Contains(removedSources, uint32(35)) {
		t.Fatalf("removedSources = %v, want 33, 34 and 35", removedSources)
	}
	if parent.backdropClock != 0 || parent.backdropClockHandler != 0 || len(parent.backdrops) != 0 {
		t.Fatalf("parent backdrops not cleared: clock=%x handler=%d len=%d", parent.backdropClock, parent.backdropClockHandler, len(parent.backdrops))
	}
	if child.backdropClock != 0 || child.backdropClockHandler != 0 || len(child.backdrops) != 0 {
		t.Fatalf("child backdrops not cleared: clock=%x handler=%d len=%d", child.backdropClock, child.backdropClockHandler, len(child.backdrops))
	}
	if !slices.Contains(unreffedNodes, uintptr(0x201)) || !slices.Contains(unreffedNodes, uintptr(0x202)) {
		t.Fatalf("unreffedNodes = %x, want 201 and 202", unreffedNodes)
	}
	if !slices.Contains(disconnected, uint64(88)) || !slices.Contains(disconnected, uint64(89)) {
		t.Fatalf("disconnected = %v, want 88 and 89", disconnected)
	}
}

type fakeTrackFrames struct {
	closed atomic.Int32
}

func (*fakeTrackFrames) frames(int, int) ([]byte, bool, bool) { return nil, true, true }
func (*fakeTrackFrames) length() time.Duration                { return 0 }
func (f *fakeTrackFrames) close()                             { f.closed.Add(1) }

func TestWindowPostRejectionTriggersImmediateResourceCleanup(t *testing.T) {
	origIdleAdd := gIdleAdd
	t.Cleanup(func() { gIdleAdd = origIdleAdd })
	gIdleAdd = func(uintptr, uintptr) uint32 { return 1 }

	// Case 1: PipeWire FD and trackFrames queued before closeTasks are closed exactly once during drain.
	w1 := &window{}
	w1.closing.Store(true)
	var pipe1 [2]int
	if err := syscall.Pipe(pipe1[:]); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipe1[1])
	fd1 := int32(pipe1[0])
	track1 := &fakeTrackFrames{}

	if !w1.post(func() { syscall.Close(int(fd1)) }) {
		t.Fatal("w1.post(fd1) rejected unexpectedly")
	}
	if !w1.post(func() { track1.close() }) {
		t.Fatal("w1.post(track1) rejected unexpectedly")
	}
	w1.closeTasks()
	if err := syscall.Close(int(fd1)); err != syscall.EBADF {
		t.Fatalf("fd1 close = %v, want EBADF", err)
	}
	if got := track1.closed.Load(); got != 1 {
		t.Fatalf("track1 closed %d times, want 1", got)
	}

	// Case 2: PipeWire FD and trackFrames posted after closeTasks get false and close immediately.
	var pipe2 [2]int
	if err := syscall.Pipe(pipe2[:]); err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(pipe2[1])
	fd2 := int32(pipe2[0])
	track2 := &fakeTrackFrames{}

	if !w1.post(func() {
		t.Error("closed window ran fd2 closure")
	}) {
		syscall.Close(int(fd2))
	}
	if !w1.post(func() {
		t.Error("closed window ran track2 closure")
	}) {
		track2.close()
	}
	if err := syscall.Close(int(fd2)); err != syscall.EBADF {
		t.Fatalf("fd2 close = %v, want EBADF", err)
	}
	if got := track2.closed.Load(); got != 1 {
		t.Fatalf("track2 closed %d times, want 1", got)
	}
}

func TestGSTVideoCloseDisconnectsAdapterSignalsBeforeRetiringPlay(t *testing.T) {
	origDisconnect := gSignalHandlerDisconnect
	origUnref := gObjectUnref
	origElementState := gstElementGetState
	origSetState := gstElementSetState
	origDispatcher := pangoDispatcher
	origBind, origNew, origContextUnref, origPush, origPop := bindMainContext, gMainContextNew, gMainContextUnref, gMainContextPushThreadDefault, gMainContextPopThreadDefault
	orig := videoGST
	t.Cleanup(func() {
		gSignalHandlerDisconnect = origDisconnect
		gObjectUnref = origUnref
		gstElementGetState = origElementState
		gstElementSetState = origSetState
		pangoDispatcher = origDispatcher
		bindMainContext, gMainContextNew, gMainContextUnref, gMainContextPushThreadDefault, gMainContextPopThreadDefault = origBind, origNew, origContextUnref, origPush, origPop
		videoGST = orig
	})

	type event struct {
		op  string
		obj uintptr
		id  uint64
	}
	var mu sync.Mutex
	var log []event
	record := func(op string, obj uintptr, id uint64) {
		mu.Lock()
		log = append(log, event{op, obj, id})
		mu.Unlock()
	}
	const (
		stream   uintptr = 0x5100
		adapter  uintptr = 0x5200
		play     uintptr = 0x5300
		sink     uintptr = 0x5400
		image    uintptr = 0x5500
		source   uintptr = 0x5600
		pipeline uintptr = 0x5700
		context  uintptr = 0x5800
	)
	closed, retired := make(chan struct{}), make(chan struct{})
	gSignalHandlerDisconnect = func(obj uintptr, id uint64) { record("disconnect", obj, id) }
	gObjectUnref = func(obj uintptr) { record("unref", obj, 0) }
	pangoDispatcher = newTextDispatcher(func() bool { return false }, func() { close(retired) })
	bindMainContext = func() {}
	gMainContextNew = func() uintptr { return context }
	gMainContextUnref = func(uintptr) {}
	gMainContextPushThreadDefault = func(c uintptr) { record("push", c, 0) }
	gMainContextPopThreadDefault = func(c uintptr) { record("pop", c, 0) }
	videoGST.lockState = func(obj uintptr, locked int32) int32 { record("lock", obj, uint64(locked)); return 1 }
	gstElementSetState = func(obj uintptr, state int32) int32 { record("state", obj, uint64(state)); return 1 }
	videoGST.stop = func(play uintptr) { record("stop", play, 0) }
	videoGST.findSource = func(_, data uintptr) uintptr {
		if data != adapter {
			t.Errorf("looked up the source of %#x, want the adapter %#x", data, adapter)
		}
		return source
	}
	videoGST.destroySource = func(s uintptr) { record("destroy source", s, 0) }
	videoGST.pipeline = func(uintptr) uintptr { return pipeline }
	gstElementGetState = func(_ uintptr, state, pending *int32, _ uint64) int32 {
		*state, *pending = 3, 0 // GST_STATE_PAUSED, GST_STATE_VOID_PENDING
		return 1                // GST_STATE_CHANGE_SUCCESS
	}
	videoGST.runDispose = func(obj uintptr) {
		// Disposing joins the player's thread, which can block for good, so the video must close without waiting for it.
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Error("the player was disposed before its video finished closing")
		}
		record("dispose", obj, 0)
	}

	p := &gstVideo{
		stream:           stream,
		adapter:          adapter,
		play:             play,
		sink:             sink,
		image:            image,
		adapterSignals:   [7]uint64{11, 12, 13, 14, 15, 16, 17},
		paintableSignals: [2]uint64{21, 22},
	}
	gstVideos[stream] = p
	t.Cleanup(func() { delete(gstVideos, stream) })

	p.close()
	close(closed)

	if gstVideos[stream] != nil {
		t.Fatal("stream remained in gstVideos after close")
	}
	if p.adapterSignals != [7]uint64{} {
		t.Fatalf("adapterSignals not zeroed: %v", p.adapterSignals)
	}
	if p.paintableSignals != [2]uint64{} {
		t.Fatalf("paintableSignals not zeroed: %v", p.paintableSignals)
	}
	select {
	case <-retired:
	case <-time.After(20 * time.Second):
		t.Fatal("the closed player was not retired")
	}

	mu.Lock()
	defer mu.Unlock()
	index := func(op string, obj uintptr) int {
		return slices.IndexFunc(log, func(ev event) bool { return ev.op == op && ev.obj == obj })
	}
	var disconnectedAdapter []uint64
	for _, ev := range log {
		if ev.op == "disconnect" && ev.obj == adapter {
			disconnectedAdapter = append(disconnectedAdapter, ev.id)
		}
	}
	if want := []uint64{11, 12, 13, 14, 15, 16, 17}; !slices.Equal(disconnectedAdapter, want) {
		t.Fatalf("disconnected adapter handlers = %v, want %v", disconnectedAdapter, want)
	}
	lastDisconnect := slices.IndexFunc(log, func(ev event) bool { return ev.op == "disconnect" && ev.id == 17 })
	destroyed, disposed, released := index("destroy source", source), index("dispose", play), index("unref", adapter)
	if destroyed < lastDisconnect || disposed < destroyed || released < disposed {
		t.Fatalf("want adapter signals disconnected, then its source destroyed, then the player disposed, then the adapter released; log %+v", log)
	}
	// The sink stops under a main context of its own before the player's thread can stop it.
	steps := []int{index("push", context), index("lock", sink), index("state", sink), index("pop", context), disposed}
	if slices.Contains(steps, -1) || !slices.IsSorted(steps) {
		t.Fatalf("want the sink stopped under a context of its own before the player is disposed; log %+v", log)
	}
	if i := index("unref", sink); i != -1 {
		t.Fatalf("the sink was released off the GTK thread; log %+v", log)
	}
	mu.Unlock()
	pangoDispatcher.drain(true) // as the GTK thread does
	mu.Lock()
	if i := index("unref", sink); i == -1 {
		t.Fatalf("the GTK thread did not release the sink; log %+v", log)
	}
	if i := index("unref", play); i != -1 {
		t.Fatalf("the disposed player was unreferenced; log %+v", log)
	}
	if i := index("stop", play); i != -1 {
		t.Fatalf("the player was stopped rather than disposed; log %+v", log)
	}
}

func TestGSTVideoCallbacksIgnoreClosedStream(t *testing.T) {
	origPrepared := gtkMediaStreamIsPrepared
	origGetError := gtkMediaStreamGetError
	origUpdate := videoGST.gtkUpdate
	origSeekPending := videoGST.gtkSeekPending
	origSeekDone := videoGST.gtkSeekDone
	origLoop := videoGST.gtkLoop
	origEnded := videoGST.gtkEnded
	origError := videoGST.gtkError
	origInvContents := videoGST.invalidateContents
	origInvSize := videoGST.invalidateSize
	origCurrentInfo := videoGST.currentInfo
	t.Cleanup(func() {
		gtkMediaStreamIsPrepared = origPrepared
		gtkMediaStreamGetError = origGetError
		videoGST.gtkUpdate = origUpdate
		videoGST.gtkSeekPending = origSeekPending
		videoGST.gtkSeekDone = origSeekDone
		videoGST.gtkLoop = origLoop
		videoGST.gtkEnded = origEnded
		videoGST.gtkError = origError
		videoGST.invalidateContents = origInvContents
		videoGST.invalidateSize = origInvSize
		videoGST.currentInfo = origCurrentInfo
	})

	fail := func(name string) { t.Errorf("callback invoked %s for closed stream", name) }
	gtkMediaStreamIsPrepared = func(uintptr) int32 { fail("gtkMediaStreamIsPrepared"); return 0 }
	gtkMediaStreamGetError = func(uintptr) uintptr { fail("gtkMediaStreamGetError"); return 0 }
	videoGST.gtkUpdate = func(uintptr, int64) { fail("gtkUpdate") }
	videoGST.gtkSeekPending = func(uintptr) int32 { fail("gtkSeekPending"); return 0 }
	videoGST.gtkSeekDone = func(uintptr) { fail("gtkSeekDone") }
	videoGST.gtkLoop = func(uintptr) int32 { fail("gtkLoop"); return 0 }
	videoGST.gtkEnded = func(uintptr) { fail("gtkEnded") }
	videoGST.gtkError = func(uintptr, uintptr) { fail("gtkError") }
	videoGST.invalidateContents = func(uintptr) { fail("invalidateContents") }
	videoGST.invalidateSize = func(uintptr) { fail("invalidateSize") }
	videoGST.currentInfo = func(uintptr) uintptr { fail("currentInfo"); return 0 }

	const deadStream uintptr = 0xdeadbeef
	delete(gstVideos, deadStream)

	videoTimeChanged(0, 1000, deadStream)
	videoMediaInfo(0, 0x1234, deadStream)
	videoStateChanged(0, 3, deadStream)
	videoSeekDone(0, 1000, deadStream)
	videoStreamEnd(0, deadStream)
	videoStreamBuffer(0, 50, deadStream)
	videoStreamError(0, 0x5678, 0, deadStream)
	videoContentsChanged(0, deadStream)
	videoSizeChanged(0, deadStream)
}

func TestCloseStreamStopsProgressTimer(t *testing.T) {
	origSourceRemove := gSourceRemove
	origDisconnect := gSignalHandlerDisconnect
	origSetPlaying := gtkMediaStreamSetPlaying
	origMediaClear := gtkMediaFileClear
	origUnref := gObjectUnref
	t.Cleanup(func() {
		gSourceRemove = origSourceRemove
		gSignalHandlerDisconnect = origDisconnect
		gtkMediaStreamSetPlaying = origSetPlaying
		gtkMediaFileClear = origMediaClear
		gObjectUnref = origUnref
	})

	var removed []uint32
	gSourceRemove = func(id uint32) { removed = append(removed, id) }
	gSignalHandlerDisconnect = func(uintptr, uint64) {}
	gtkMediaStreamSetPlaying = func(uintptr, int32) {}
	gtkMediaFileClear = func(uintptr) {}
	gObjectUnref = func(uintptr) {}

	w := &window{natives: map[uintptr]*view{}}
	v := &view{id: 1, win: w, video: &video{stream: 0x777}}
	timerData := registerVideo(w, v)
	v.video.timer = 42
	v.video.timerData = timerData
	w.natives[0x777] = v

	w.closeStream(v)

	if !slices.Equal(removed, []uint32{42}) {
		t.Fatalf("removed sources = %v, want [42]", removed)
	}
	if v.video.timer != 0 || v.video.timerData != 0 {
		t.Fatalf("timer not cleared: timer=%d data=%d", v.video.timer, v.video.timerData)
	}
	if _, ok := videoTimers.Load(timerData); ok {
		t.Fatal("timerData remained in videoTimers after closeStream")
	}
}

func TestCloseStreamStopsLoadTimeout(t *testing.T) {
	origSourceRemove := gSourceRemove
	origDisconnect := gSignalHandlerDisconnect
	origSetPlaying := gtkMediaStreamSetPlaying
	origMediaClear := gtkMediaFileClear
	origUnref := gObjectUnref
	t.Cleanup(func() {
		gSourceRemove = origSourceRemove
		gSignalHandlerDisconnect = origDisconnect
		gtkMediaStreamSetPlaying = origSetPlaying
		gtkMediaFileClear = origMediaClear
		gObjectUnref = origUnref
	})

	var removed []uint32
	gSourceRemove = func(id uint32) { removed = append(removed, id) }
	gSignalHandlerDisconnect = func(uintptr, uint64) {}
	gtkMediaStreamSetPlaying = func(uintptr, int32) {}
	gtkMediaFileClear = func(uintptr) {}
	gObjectUnref = func(uintptr) {}

	w := &window{natives: map[uintptr]*view{}}
	v := &view{id: 2, win: w, video: &video{stream: 0x888}}
	loadData := registerVideo(w, v)
	v.video.loadTimer = 99
	v.video.loadTimerData = loadData
	w.natives[0x888] = v

	w.closeStream(v)

	if !slices.Equal(removed, []uint32{99}) {
		t.Fatalf("removed sources = %v, want [99]", removed)
	}
	if v.video.loadTimer != 0 || v.video.loadTimerData != 0 {
		t.Fatalf("load timer not cleared: timer=%d data=%d", v.video.loadTimer, v.video.loadTimerData)
	}
	if _, ok := videoTimers.Load(loadData); ok {
		t.Fatal("loadTimerData remained in videoTimers after closeStream")
	}
}

func TestVideoPrerollProgressResetsTimeoutMonotonically(t *testing.T) {
	origTimeoutAdd := gTimeoutAdd
	origSourceRemove := gSourceRemove
	origPrepared := gtkMediaStreamIsPrepared
	origMediaDuration := videoGST.mediaDuration
	origSeekable := videoGST.seekable
	origCurrentInfo := videoGST.currentInfo
	origPrerollTimeout := videoPrerollTimeout
	t.Cleanup(func() {
		gTimeoutAdd = origTimeoutAdd
		gSourceRemove = origSourceRemove
		gtkMediaStreamIsPrepared = origPrepared
		videoGST.mediaDuration = origMediaDuration
		videoGST.seekable = origSeekable
		videoGST.currentInfo = origCurrentInfo
		videoPrerollTimeout = origPrerollTimeout
	})

	var nextID uint32 = 100
	var added []uint32
	var removed []uint32
	gTimeoutAdd = func(_ uint32, _ uintptr, _ uintptr) uint32 {
		nextID++
		added = append(added, nextID)
		return nextID
	}
	gSourceRemove = func(id uint32) { removed = append(removed, id) }
	gtkMediaStreamIsPrepared = func(uintptr) int32 { return 0 }
	videoGST.mediaDuration = func(uintptr) uint64 { return 0 }
	videoGST.seekable = func(uintptr) int32 { return 1 }
	videoGST.currentInfo = func(uintptr) uintptr { return 0 }
	videoPrerollTimeout = 5 * time.Second

	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	defer eng.Close()

	const stream uintptr = 0x5151
	w := &window{engine: eng}
	v := &view{id: 10, win: w, events: 1 << driver.EventBuffer}
	p := &gstVideo{w: w, v: v, stream: stream}
	v.video = &video{stream: stream, player: p}
	gstVideos[stream] = p
	t.Cleanup(func() {
		delete(gstVideos, stream)
		w.stopLoadTimeout(v.video)
	})

	w.startLoadTimeout(v)
	if len(added) != 1 {
		t.Fatalf("initial startLoadTimeout added %d timers, want 1", len(added))
	}

	// 0% buffering is not forward progress.
	videoStreamBuffer(0, 0, stream)
	if len(added) != 1 {
		t.Fatalf("0%% buffering reset timeout: added=%v", added)
	}
	// Monotonic buffering progress resets the timer; equal or lower values do not.
	videoStreamBuffer(0, 20, stream)
	videoStreamBuffer(0, 20, stream)
	videoStreamBuffer(0, 10, stream)
	videoStreamBuffer(0, 50, stream)
	if len(added) != 3 {
		t.Fatalf("buffering progress resets = %d, want 3 (added=%v)", len(added), added)
	}

	// Forward state transitions reset once per higher state.
	videoStateChanged(0, 1, stream) // GST_PLAY_STATE_BUFFERING
	videoStateChanged(0, 1, stream)
	videoStateChanged(0, 0, stream)
	videoStateChanged(0, 2, stream) // GST_PLAY_STATE_PAUSED
	if len(added) != 5 {
		t.Fatalf("state progress resets = %d, want 5 (added=%v)", len(added), added)
	}

	// Media info resets once before loaded.
	videoMediaInfo(0, 0x1234, stream)
	videoMediaInfo(0, 0x1234, stream)
	if len(added) != 6 {
		t.Fatalf("media info resets = %d, want 6 (added=%v)", len(added), added)
	}

	// Once dying, further signals do not re-arm the cancelled load timeout.
	v.dying = true
	w.stopLoadTimeout(v.video)
	beforeDying := len(added)
	videoStreamBuffer(0, 75, stream)
	if len(added) != beforeDying {
		t.Fatalf("signals while dying re-armed timeout: before=%d after=%d", beforeDying, len(added))
	}
	v.dying = false

	// Once loaded, further signals do not arm a new load timeout.
	v.video.loaded = true
	w.stopLoadTimeout(v.video)
	beforeLoaded := len(added)
	videoStreamBuffer(0, 100, stream)
	videoStateChanged(0, 3, stream)
	if len(added) != beforeLoaded {
		t.Fatalf("signals after loaded re-armed timeout: before=%d after=%d", beforeLoaded, len(added))
	}
	if len(removed) != len(added) {
		t.Fatalf("removed %d timers, added %d", len(removed), len(added))
	}
}

func TestVideoLoadTimeoutReportsErrorAndRetiresPlayer(t *testing.T) {
	origTimeoutAdd := gTimeoutAdd
	origSourceRemove := gSourceRemove
	origDisconnect := gSignalHandlerDisconnect
	origSetPlaying := gtkMediaStreamSetPlaying
	origGetPlaying := gtkMediaStreamGetPlaying
	origGetEnded := gtkMediaStreamGetEnded
	origGetError := gtkMediaStreamGetError
	origMediaClear := gtkMediaFileClear
	origUnref := gObjectUnref
	origGtkError := videoGST.gtkError
	origNewError := videoGST.newError
	origIOErrorQuark := videoGST.ioErrorQuark
	origFindSource := videoGST.findSource
	origDestroySource := videoGST.destroySource
	origPipeline := videoGST.pipeline
	origElementState := gstElementGetState
	origRunDispose := videoGST.runDispose
	origPrerollTimeout := videoPrerollTimeout
	t.Cleanup(func() {
		gTimeoutAdd = origTimeoutAdd
		gSourceRemove = origSourceRemove
		gSignalHandlerDisconnect = origDisconnect
		gtkMediaStreamSetPlaying = origSetPlaying
		gtkMediaStreamGetPlaying = origGetPlaying
		gtkMediaStreamGetEnded = origGetEnded
		gtkMediaStreamGetError = origGetError
		gtkMediaFileClear = origMediaClear
		gObjectUnref = origUnref
		videoGST.gtkError = origGtkError
		videoGST.newError = origNewError
		videoGST.ioErrorQuark = origIOErrorQuark
		videoGST.findSource = origFindSource
		videoGST.destroySource = origDestroySource
		videoGST.pipeline = origPipeline
		gstElementGetState = origElementState
		videoGST.runDispose = origRunDispose
		videoPrerollTimeout = origPrerollTimeout
	})

	var disposed atomic.Bool
	var clearCalls, gtkErrorCalls int
	var streamErr uintptr
	var removed []uint32
	gTimeoutAdd = func(_ uint32, _ uintptr, _ uintptr) uint32 { return 77 }
	gSourceRemove = func(id uint32) { removed = append(removed, id) }
	gSignalHandlerDisconnect = func(uintptr, uint64) {}
	gtkMediaStreamGetPlaying = func(uintptr) int32 { return 0 }
	gtkMediaStreamGetEnded = func(uintptr) int32 { return 0 }
	gtkMediaStreamGetError = func(uintptr) uintptr { return streamErr }
	gObjectUnref = func(uintptr) {}
	videoGST.newError = func(_ uint32, _ int32, _ *byte) uintptr { return 0x444 }
	videoGST.ioErrorQuark = func() uint32 { return 1 }
	videoGST.findSource = func(uintptr, uintptr) uintptr { return 0 }
	videoGST.destroySource = func(uintptr) {}
	videoGST.pipeline = func(uintptr) uintptr { return 0x333 }
	gstElementGetState = func(_ uintptr, state, pending *int32, _ uint64) int32 {
		*state, *pending = 3, 0
		return 1
	}
	videoGST.runDispose = func(uintptr) { disposed.Store(true) }
	videoPrerollTimeout = 100 * time.Millisecond

	events := make(chan driver.Event, 8)
	eng := engine.Start(noopPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
		Event: func(_ uint32, ev driver.Event) {
			events <- ev
		},
	})
	defer eng.Close()

	const stream uintptr = 0x6262
	w := &window{engine: eng, natives: map[uintptr]*view{}}
	w.handle = registerWindow(w)
	t.Cleanup(func() { windowHandles.Delete(w.handle) })
	// Simulate GTK firing notify::playing (and notify::error) when the stream is paused or errored.
	gtkMediaStreamSetPlaying = func(s uintptr, playing int32) {
		if playing == 0 {
			videoPlayingCallback(s, 0, w.handle)
		}
	}
	videoGST.gtkError = func(s uintptr, err uintptr) {
		gtkErrorCalls++
		streamErr = err
		videoPlayingCallback(s, 0, w.handle)
		videoErrorCallback(s, 0, w.handle)
	}
	gtkMediaFileClear = func(s uintptr) {
		clearCalls++
		videoPlayingCallback(s, 0, w.handle)
	}

	v := &view{
		id:     11,
		win:    w,
		events: (1 << driver.EventError) | (1 << driver.EventBuffer) | (1 << driver.EventVideoPause),
	}
	p := &gstVideo{w: w, v: v, stream: stream, play: 0x111, adapter: 0x222}
	v.video = &video{
		stream:    stream,
		player:    p,
		buffering: true,
		playing:   true,
		config:    driver.VideoConfig{Source: "https://video.example/stalled.webm"},
	}
	v.video.playback.Applied(true)
	w.natives[stream] = v
	gstVideos[stream] = p
	t.Cleanup(func() { delete(gstVideos, stream) })

	w.startLoadTimeout(v)
	staleData := v.video.loadTimerData
	// Re-arming replaces loadTimerData; firing the stale token must be a no-op.
	w.startLoadTimeout(v)
	activeData := v.video.loadTimerData
	if got := videoLoadTimeoutCallback(staleData); got != 0 {
		t.Fatalf("stale callback returned %d, want 0", got)
	}
	if v.video.failed {
		t.Fatal("stale timeout marked video failed")
	}

	if got := videoLoadTimeoutCallback(activeData); got != 0 {
		t.Fatalf("active callback returned %d, want 0", got)
	}
	if !v.video.failed {
		t.Fatal("timeout did not mark video failed")
	}
	if gtkErrorCalls != 1 {
		t.Fatalf("videoGST.gtkError calls = %d, want 1", gtkErrorCalls)
	}
	if v.video.loadTimer != 0 || v.video.loadTimerData != 0 {
		t.Fatalf("timeout did not clear timer state: timer=%d data=%d", v.video.loadTimer, v.video.loadTimerData)
	}
	if _, ok := gstVideos[stream]; ok {
		t.Fatal("timeout did not detach stream from gstVideos")
	}
	if p.play != 0 {
		t.Fatalf("timeout did not retire play handle: %#x", p.play)
	}

	// Collect buffering-off and error events; notify::playing must not emit a spurious pause.
	var gotBufferOff, gotError bool
	deadline := time.After(2 * time.Second)
	for !(gotBufferOff && gotError) {
		select {
		case ev := <-events:
			switch ev.Kind {
			case driver.EventVideoPause:
				t.Fatalf("timeout emitted spurious EventVideoPause: %+v", ev)
			case driver.EventBuffer:
				if !ev.Buffering {
					gotBufferOff = true
				}
			case driver.EventError:
				if ev.Index != driver.VideoErrorOther || ev.Text != videoPrerollTimeoutMessage {
					t.Fatalf("unexpected error event: %+v", ev)
				}
				gotError = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events: bufferOff=%v error=%v", gotBufferOff, gotError)
		}
	}
	select {
	case ev := <-events:
		t.Fatalf("unexpected extra event after timeout: %+v", ev)
	default:
	}

	// Closing the stream after timeout must not call gtkMediaFileClear on NsgoMediaStream
	// and must not call gSourceRemove on the already-expired loadTimer.
	removedBeforeClose := len(removed)
	w.closeStream(v)
	if clearCalls != 0 {
		t.Fatalf("closeStream called gtkMediaFileClear %d times on NsgoMediaStream", clearCalls)
	}
	if len(removed) != removedBeforeClose {
		t.Fatalf("closeStream removed expired loadTimer again: removed=%v", removed)
	}
	for wait := time.Now().Add(2 * time.Second); !disposed.Load() && time.Now().Before(wait); time.Sleep(5 * time.Millisecond) {
	}
	if !disposed.Load() {
		t.Fatal("retired player was not disposed")
	}

	// Fallback GtkMediaFile path: clearing the stream must also not emit a spurious pause.
	const fallbackStream uintptr = 0x7373
	v2 := &view{
		id:     12,
		win:    w,
		events: (1 << driver.EventError) | (1 << driver.EventVideoPause),
	}
	v2.video = &video{
		stream:  fallbackStream,
		playing: true,
		config:  driver.VideoConfig{Source: "https://video.example/fallback.webm"},
	}
	v2.video.playback.Applied(true)
	w.natives[fallbackStream] = v2
	w.startLoadTimeout(v2)
	if got := videoLoadTimeoutCallback(v2.video.loadTimerData); got != 0 {
		t.Fatalf("fallback callback returned %d, want 0", got)
	}
	if clearCalls != 1 {
		t.Fatalf("fallback gtkMediaFileClear calls = %d, want 1", clearCalls)
	}
	select {
	case ev := <-events:
		if ev.Kind != driver.EventError || ev.Index != driver.VideoErrorOther || ev.Text != videoPrerollTimeoutMessage {
			t.Fatalf("unexpected fallback event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fallback EventError")
	}
}

func TestCloseStreamDetachesGSTPlayerBeforeClearingPlaying(t *testing.T) {
	origDisconnect := gSignalHandlerDisconnect
	origSetPlaying := gtkMediaStreamSetPlaying
	origUnref := gObjectUnref
	origElementState := gstElementGetState
	orig := videoGST
	t.Cleanup(func() {
		gSignalHandlerDisconnect = origDisconnect
		gtkMediaStreamSetPlaying = origSetPlaying
		gObjectUnref = origUnref
		gstElementGetState = origElementState
		videoGST = orig
	})

	const (
		stream   uintptr = 0x8100
		adapter  uintptr = 0x8200
		play     uintptr = 0x8300
		pipeline uintptr = 0x8400
	)
	var pauseCalls atomic.Int32
	retired := make(chan struct{})

	gSignalHandlerDisconnect = func(uintptr, uint64) {}
	gObjectUnref = func(obj uintptr) {
		if obj == adapter {
			close(retired)
		}
	}
	videoGST.pause = func(uintptr) { pauseCalls.Add(1) }
	videoGST.findSource = func(uintptr, uintptr) uintptr { return 0 }
	videoGST.destroySource = func(uintptr) {}
	videoGST.pipeline = func(uintptr) uintptr { return pipeline }
	videoGST.runDispose = func(uintptr) {}
	gstElementGetState = func(_ uintptr, state, pending *int32, _ uint64) int32 {
		*state, *pending = 3, 0
		return 1
	}
	// Simulate GTK calling NsgoMediaStream's pause vfunc when playing is cleared.
	gtkMediaStreamSetPlaying = func(s uintptr, playing int32) {
		if playing == 0 {
			videoStreamPause(s)
		}
	}

	w := &window{natives: map[uintptr]*view{}}
	p := &gstVideo{stream: stream, play: play, adapter: adapter}
	v := &view{id: 13, win: w, video: &video{stream: stream, player: p}}
	w.natives[stream] = v
	gstVideos[stream] = p
	t.Cleanup(func() { delete(gstVideos, stream) })

	w.closeStream(v)

	if got := pauseCalls.Load(); got != 0 {
		t.Fatalf("closeStream queued %d gst_play_pause calls on the retiring player, want 0", got)
	}
	select {
	case <-retired:
	case <-time.After(10 * time.Second):
		t.Fatal("the closed player was not retired")
	}
}

func TestGSTPlayAudioSkipsRedundantInitialApply(t *testing.T) {
	origMute := videoGST.mute
	origVolume := videoGST.volume
	t.Cleanup(func() {
		videoGST.mute = origMute
		videoGST.volume = origVolume
	})

	var mu sync.Mutex
	var mutes []int32
	var volumes []float64
	videoGST.mute = func(_ uintptr, m int32) {
		mu.Lock()
		mutes = append(mutes, m)
		mu.Unlock()
	}
	videoGST.volume = func(_ uintptr, v float64) {
		mu.Lock()
		volumes = append(volumes, v)
		mu.Unlock()
	}

	var a gstPlayAudio
	a.init(1, 0.5)
	a.set(0x100, 1, 0.5)
	a.wait()

	mu.Lock()
	if len(mutes) != 0 || len(volumes) != 0 {
		t.Fatalf("unchanged initial mute/volume invoked GstPlay: mutes=%v volumes=%v", mutes, volumes)
	}
	mu.Unlock()

	a.set(0x100, 0, 0.25)
	a.wait()

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(mutes, []int32{0}) || !slices.Equal(volumes, []float64{0.25}) {
		t.Fatalf("updated audio applied mutes=%v volumes=%v, want [0] [0.25]", mutes, volumes)
	}
}
