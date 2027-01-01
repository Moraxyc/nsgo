package nsgotest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

type settlingSurface struct {
	noSurface
	sync      func()
	animating func() bool
}

// Native edits precede the app's controlled value; applying the two in separate groups used to put the old native text back over that value.
func TestTargetModelKeepsEventsAndCommitsInOrder(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.Input{TestID: "field"} })
	v := a.Find("id:field")
	tg := &target{a: a}
	tg.event(driver.Event{Kind: driver.EventChangeText, ID: v.ID, Text: "loud", Count: 1})
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInputValue, ID: v.ID, Value: "LOUD", Count: 1}}})
	tg.drain()
	if v.Text != "LOUD" {
		t.Fatalf("controlled text = %q, want LOUD", v.Text)
	}
	// A subsequent native edit wins over a preceding commit.
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInputValue, ID: v.ID, Value: "OTHER", Count: 1}}})
	tg.event(driver.Event{Kind: driver.EventChangeText, ID: v.ID, Text: "OTHER!", Count: 2})
	tg.drain()
	if v.Text != "OTHER!" {
		t.Fatalf("subsequent edit = %q, want OTHER!", v.Text)
	}
	// A slow response to an earlier edit must be rejected just as the native field rejects an ItemInputValue with an old edit count.
	tg.event(driver.Event{Kind: driver.EventChangeText, ID: v.ID, Text: "OTHER!!", Count: 3})
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemInputValue, ID: v.ID, Value: "STALE", Count: 2}}})
	tg.drain()
	if v.Text != "OTHER!!" {
		t.Fatalf("a stale controlled value replaced the latest edit with %q", v.Text)
	}
	// An old view's focus must not reach a new view reusing its ID.
	tg.event(driver.Event{Kind: driver.EventFocus, ID: v.ID})
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: v.ID},
		{Kind: driver.ItemCreate, ID: v.ID, View: driver.KindInput},
	}})
	tg.drain()
	if a.views[v.ID].Focused {
		t.Fatal("a focus event for the deleted field reached its replacement")
	}
}

func (s settlingSurface) Sync() { s.sync() }
func (s settlingSurface) Animating() bool {
	return s.animating != nil && s.animating()
}

func settleFixture(t *testing.T) (*target, *View, *driver.MountBatch) {
	t.Helper()
	a := Start(t, func(*core.Scope) core.Node { return core.Text{Content: "before"} })
	v := a.Find("text:before")
	batch := &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemText, ID: v.ID,
		Text: &driver.TextContent{Text: "after"}}}}
	return &target{a: a}, v, batch
}

func TestTargetSettleWaitsForThePendingCommit(t *testing.T) {
	tg, view, batch := settleFixture(t)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	var calls int
	tg.surface = settlingSurface{sync: func() {
		calls++
		if calls == 1 {
			close(entered)
			<-release
			tg.observe(0, batch)
		}
	}}
	go func() { tg.settle(); close(done) }()
	t.Cleanup(func() { once.Do(func() { close(release) }); <-done })
	select {
	case <-entered:
	case <-done:
		t.Fatal("Settle returned without waiting for the engine")
	case <-time.After(5 * time.Second):
		t.Fatal("Settle did not synchronize with the engine")
	}
	select {
	case <-done:
		t.Fatal("Settle treated the pending commit as a quiet app")
	case <-time.After(2 * quietFor):
	}
	once.Do(func() { close(release) })
	<-done
	if !tg.quiet || view.Text != "after" {
		t.Fatalf("quiet=%v, text=%q, want the completed commit", tg.quiet, view.Text)
	}
}

func TestTargetSettleChecksTheEngineBeforeReturningQuiet(t *testing.T) {
	tg, view, batch := settleFixture(t)
	calls := 0
	tg.surface = settlingSurface{sync: func() {
		calls++
		if calls == 2 {
			// A commit started after the first barrier but did not send its batch until the second barrier completed.
			tg.observe(0, batch)
		}
	}}
	tg.settle()
	if !tg.quiet || view.Text != "after" {
		t.Fatalf("quiet=%v, text=%q, want the commit that finished during the quiet interval", tg.quiet, view.Text)
	}
}

func TestTargetSettleTakesFocusReportedAtItsLastNativeCheck(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.Input{TestID: "field"} })
	field := a.Find("id:field")
	tg := &target{a: a, live: true}
	a.target = tg
	defer func() { a.target = nil }()
	tg.observe(0, &driver.MountBatch{Root: a.rootID, Items: []driver.MountItem{{Kind: driver.ItemFocus, ID: field.ID}}})
	tg.drain()
	if field.Focused {
		t.Fatal("the engine's focus request changed focus before the platform reported it")
	}
	syncs := 0
	reported := false
	tg.surface = settlingSurface{sync: func() { syncs++ }, animating: func() bool {
		if syncs == 2 && !reported {
			tg.event(driver.Event{Kind: driver.EventFocus, ID: field.ID})
			reported = true
		}
		return false
	}}
	tg.settle()
	if !tg.quiet || !field.Focused {
		t.Fatalf("quiet=%v, focused=%v, want the native focus in the returned model", tg.quiet, field.Focused)
	}
}

func TestTargetFocusFollowsReportedEventsOnEveryTarget(t *testing.T) {
	for _, targetName := range []string{"web", "ios_simulator", "tvos_simulator", "watchos_simulator", "android", "harmonyos"} {
		t.Run(targetName, func(t *testing.T) {
			a := Start(t, func(*core.Scope) core.Node {
				return core.View{Children: []core.Node{
					core.Input{TestID: "first"},
					core.Input{TestID: "second"},
				}}
			})
			t.Setenv("NSGO_TEST_TARGET", targetName)
			first, second := a.Find("id:first"), a.Find("id:second")
			tg := &target{a: a}
			a.target = tg
			defer func() { a.target = nil }()

			// Focus requests do not mutate the target model before native focus events arrive.
			tg.observe(0, &driver.MountBatch{Root: a.rootID, Items: []driver.MountItem{{Kind: driver.ItemFocus, ID: first.ID}}})
			tg.drain()
			if first.Focused || second.Focused {
				t.Fatalf("ItemFocus mutated focus on %s: first=%v second=%v", targetName, first.Focused, second.Focused)
			}

			// A reported focus event moves focus into first.
			tg.surfaceEvent(0, driver.Event{Kind: driver.EventFocus, ID: first.ID})
			tg.drain()
			if !first.Focused || second.Focused {
				t.Fatalf("EventFocus did not focus first on %s: first=%v second=%v", targetName, first.Focused, second.Focused)
			}

			// Blur requests also wait for the platform's reported EventBlur.
			tg.observe(0, &driver.MountBatch{Root: a.rootID, Items: []driver.MountItem{{Kind: driver.ItemBlur, ID: first.ID}}})
			tg.drain()
			if !first.Focused {
				t.Fatalf("ItemBlur cleared focus on %s before EventBlur", targetName)
			}

			// A settle waits for animating() to finish queued mounts and takes the focus/blur events reported there.
			tg.observe(0, &driver.MountBatch{Root: a.rootID, Items: []driver.MountItem{{Kind: driver.ItemFocus, ID: second.ID}}})
			applied := false
			tg.surface = settlingSurface{sync: func() {}, animating: func() bool {
				if !applied {
					applied = true
					tg.surfaceEvent(0, driver.Event{Kind: driver.EventBlur, ID: first.ID})
					tg.surfaceEvent(0, driver.Event{Kind: driver.EventFocus, ID: second.ID})
					return true
				}
				return false
			}}
			tg.settle()
			if !tg.quiet || first.Focused || !second.Focused {
				t.Fatalf("settle on %s: quiet=%v first=%v second=%v", targetName, tg.quiet, first.Focused, second.Focused)
			}
		})
	}
}

func TestTargetSettleBoundsABlockedEngineAndReusesItsWaiter(t *testing.T) {
	tg, _, _ := settleFixture(t)
	release := make(chan struct{})
	var calls atomic.Int32
	tg.surface = settlingSurface{sync: func() { calls.Add(1); <-release }}
	t.Cleanup(func() { close(release); <-tg.syncing })
	for range 3 {
		start := time.Now()
		tg.settleUntil(start.Add(20 * time.Millisecond))
		if tg.quiet || time.Since(start) > time.Second {
			t.Fatalf("quiet=%v after %s with a blocked engine", tg.quiet, time.Since(start))
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("started %d engine waiters, want one across timed-out steps", got)
	}
}

func TestTargetSettleBoundsChangingAppsAndPreservesMeasure(t *testing.T) {
	for _, measure := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "measure"}[measure], func(t *testing.T) {
			tg, _, batch := settleFixture(t)
			tg.a.measure = measure
			tg.surface = settlingSurface{sync: func() {}, animating: func() bool {
				tg.observe(0, batch) // The app keeps committing between polls.
				return false
			}}
			start := time.Now()
			tg.settleUntil(start.Add(500 * time.Millisecond))
			if tg.quiet != measure {
				t.Fatalf("quiet=%v, want %v for an app that keeps committing", tg.quiet, measure)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("Settle outlasted its deadline")
			}
		})
	}
}

// engineFixture is a target whose engine runs posts and barriers in order on a goroutine of its own, which owns the app's graph, as a platform's does.
func engineFixture(t *testing.T) (tg *target, count *core.Signal[int], ranOnEngine func() bool) {
	t.Helper()
	tg, _, _ = settleFixture(t)
	tg.a.target = tg
	queue := make(chan func(), 1024)
	stop := make(chan struct{})
	ready := make(chan *core.Scope)
	var engine atomic.Uint64
	go func() {
		engine.Store(currentGoroutineForTest())
		root := core.NewRoot(core.RootOptions{CheckCommits: true, Post: func(fn func()) { queue <- fn }})
		count = core.NewSignal(root, 0)
		ready <- root
		for {
			select {
			case fn := <-queue:
				fn()
			case <-stop:
				return
			}
		}
	}()
	tg.appScope = <-ready
	t.Cleanup(func() { close(stop) })
	tg.surface = settlingSurface{sync: func() {
		done := make(chan struct{})
		queue <- func() { close(done) }
		<-done
	}}
	return tg, count, func() bool { return engine.Load() == currentGoroutineForTest() }
}

func TestTargetPostsRunOnTheEngineAndSettleWhatTheyPost(t *testing.T) {
	tg, count, onEngine := engineFixture(t)
	var off atomic.Int32
	var hop func(left int)
	hop = func(left int) {
		if !onEngine() {
			off.Add(1)
		}
		count.Update(func(n int) int { return n + 1 })
		if left > 0 {
			tg.a.Post(func() { hop(left - 1) })
		}
	}
	tg.a.Post(func() { hop(40) })
	tg.settle()
	if !tg.quiet {
		t.Fatal("Settle did not find the app quiet after the posts")
	}
	if off.Load() != 0 {
		t.Fatalf("%d posted functions ran off the engine's goroutine", off.Load())
	}
	var got int
	tg.a.Post(func() { got = count.Get() })
	tg.settle()
	if got != 41 {
		t.Fatalf("the step ran %d of 41 chained posts", got)
	}
}

func TestTargetAdvanceRunsPostsInItsFirstFrame(t *testing.T) {
	tg, _, _ := engineFixture(t)
	tg.a.Clock = core.NewManualClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	var posted, seen atomic.Bool
	tg.a.Clock.AfterFunc(time.Second, func() { seen.Store(posted.Load()) })
	tg.a.Post(func() { posted.Store(true) })
	tg.advance(2*time.Second, true)
	if !seen.Load() {
		t.Fatal("a timer a second later ran before the post")
	}
}

func currentGoroutineForTest() uint64 {
	var buf [64]byte
	fields := strings.Fields(string(buf[:runtime.Stack(buf[:], false)]))
	id, _ := strconv.ParseUint(fields[1], 10, 64)
	return id
}

type recordingSurface struct {
	noSurface
	presses []driver.Point
	drags   [][]driver.Point
}

func (s *recordingSurface) Press(at driver.Point, _ time.Duration, _ driver.Modifiers) error {
	s.presses = append(s.presses, at)
	return nil
}

func (s *recordingSurface) Drag(path []driver.Point) error {
	s.drags = append(s.drags, slices.Clone(path))
	return nil
}

func (s *recordingSurface) Sync() {}

func TestTargetPressesTheCharactersASelectorNames(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(20)}, Children: []core.Node{
			core.Text{TestID: "note", Style: core.Style{Width: core.Pt(300)}, Spans: []core.Span{
				{Content: "See "}, {Content: "the notes", OnPress: func(core.PressEvent) {}, OnLongPress: func(core.PressEvent) {}}, {Content: "."},
			}},
		}}
	}, Size(400, 200))
	surf := &recordingSurface{}
	a.target = &target{a: a, surface: surf}
	defer func() { a.target = nil }()

	v := a.Find("id:note")
	a.Press("text:the notes")
	a.Press("text:/notes/")
	a.Press("id:note")
	if len(surf.presses) != 3 {
		t.Fatalf("presses = %v, want three", surf.presses)
	}
	link := v.Spans[1]
	for i, at := range surf.presses[:2] {
		if got := v.textIndexAt(at); got < link.Start || got >= link.End {
			t.Errorf("press %d at %v lands on byte %d, outside the link", i, at, got)
		}
	}
	if surf.presses[0].X >= surf.presses[1].X {
		t.Errorf("presses at %v, want the second on the later word", surf.presses)
	}
	if _, middle := v.center(); surf.presses[2] != middle {
		t.Errorf("a selector that names the view presses %v, want its middle %v", surf.presses[2], middle)
	}
}

type pinchRecordingSurface struct {
	recordingSurface
	pinchAt     driver.Point
	pinchScales []float32
}

func (s *pinchRecordingSurface) Pinch(at driver.Point, scales []float32) error {
	s.pinchAt = at
	s.pinchScales = slices.Clone(scales)
	return nil
}

type skipCaptureTB struct {
	testing.TB
	skipped string
}

func (s *skipCaptureTB) Helper() {}
func (s *skipCaptureTB) Skipf(format string, args ...any) {
	s.skipped = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestTargetDoublePressPanAndPinch(t *testing.T) {
	stage := func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(40)}, Children: []core.Node{
			core.View{
				TestID:  "stage",
				Style:   core.Style{Width: core.Pt(80), Height: core.Pt(60)},
				OnPress: func(core.PressEvent) {},
				OnPan:   func(core.PanEvent) {},
				OnPinch: func(core.GestureEvent) {},
			},
		}}
	}

	t.Run("supported pinch host", func(t *testing.T) {
		a := Start(t, stage, Size(240, 200))
		surf := &pinchRecordingSurface{}
		a.target = &target{a: a, surface: surf}
		defer func() { a.target = nil }()

		a.DoublePress("id:stage")
		wantCenter := driver.Point{X: 80, Y: 70}
		if len(surf.presses) != 2 || surf.presses[0] != wantCenter || surf.presses[1] != wantCenter {
			t.Fatalf("DoublePress presses = %v, want two presses at %v", surf.presses, wantCenter)
		}

		a.Pan("id:stage", core.Point{X: 15, Y: 10}, core.Point{X: 30, Y: 20})
		wantDrag := []driver.Point{wantCenter, {X: 95, Y: 80}, {X: 110, Y: 90}}
		if len(surf.drags) != 1 || !slices.Equal(surf.drags[0], wantDrag) {
			t.Fatalf("Pan drags = %v, want [%v]", surf.drags, wantDrag)
		}

		a.Pinch("id:stage", 1, 1.5, 2)
		if surf.pinchAt != wantCenter || !slices.Equal(surf.pinchScales, []float32{1, 1.5, 2}) {
			t.Fatalf("Pinch at=%v scales=%v, want at=%v scales=[1 1.5 2]", surf.pinchAt, surf.pinchScales, wantCenter)
		}
	})

	t.Run("unsupported pinch host runs prior steps then skips at pinch", func(t *testing.T) {
		a := Start(t, stage, Size(240, 200))
		t.Setenv("NSGO_TEST_TARGET", "watchos_simulator")
		surf := &recordingSurface{}
		capTB := &skipCaptureTB{TB: t}
		a.t = capTB
		a.target = &target{a: a, surface: surf}
		defer func() { a.target = nil; a.t = t }()

		reachedAfterPinch := false
		done := make(chan struct{})
		go func() {
			defer close(done)
			a.DoublePress("id:stage")
			a.Pan("id:stage", core.Point{X: 20, Y: 0})
			a.Pinch("id:stage", 1.5, 2)
			reachedAfterPinch = true
		}()
		<-done

		if len(surf.presses) != 2 || len(surf.drags) != 1 {
			t.Fatalf("prior steps did not run before pinch skip: presses=%d drags=%d", len(surf.presses), len(surf.drags))
		}
		if reachedAfterPinch {
			t.Fatal("execution continued past unsupported Pinch step")
		}
		if !strings.Contains(capTB.skipped, "pinch(id:stage, [1.5 2])") || !strings.Contains(capTB.skipped, "watchos_simulator") {
			t.Fatalf("skip reason = %q, want step name and target", capTB.skipped)
		}
	})
}

// Reproduces the target-mode sprite animation race: the engine commits pooled
// canvas drawings at frame rate, the platform immediately releases each
// superseded drawing, and target.drain applies queued batches concurrently on
// the test goroutine.
func TestTargetObserveRetainsPooledCanvasDrawingsUnderConcurrentDrain(t *testing.T) {
	clock := core.NewManualClock(time.Unix(0, 0))
	root := core.NewRoot(core.RootOptions{Post: func(func()) {}, Clock: clock})
	defer root.Dispose()
	tree := core.NewTree(root, core.ApproxTextEngine{})
	tree.Resize(core.Size{Width: 400, Height: 300}, core.Geometry{})

	atlas := core.Src("asset:perf/sprite-atlas.png")
	sprites := []core.AtlasSprite{{
		Rect:      core.Bounds{Size: core.Size{Width: 32, Height: 32}},
		Transform: core.AtlasTransform{A: 1, D: 1, TX: 8, TY: 8},
	}}
	var frame *core.Signal[int]
	tree.Mount(func(cx *core.Scope) core.Node {
		frame = core.NewSignal(cx, 0)
		return core.Canvas{
			TestID: "sprites",
			Style:  core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			Draw: func(d *core.Drawing, _ core.Size) {
				v := frame.Get()
				for i := range 64 {
					d.DrawImageFrom(atlas, 0, 0, 32, 32, float32((i*17+v)%300), float32((i*13+v)%200), 16, 16)
				}
				d.DrawAtlas(atlas, sprites)
			},
		}
	})

	a := &App{
		t:     t,
		Clock: clock,
		start: clock.Now(),
		views: map[driver.NodeID]*View{},
		edits: map[driver.NodeID]uint32{},
		anim:  driver.NewAnimator(func(driver.Event) {}),
	}
	tg := &target{a: a}
	a.target = tg

	// Initial commit populates the canvas view and starts the platform lease.
	first := tree.Commit()
	if first == nil {
		t.Fatal("initial commit returned nil batch")
	}
	tg.observe(0, first)
	driver.RetainBatchDrawings(first)
	var platformDrawing *driver.Drawing
	for _, it := range first.Items {
		if it.Kind == driver.ItemCanvas {
			platformDrawing = it.Drawing
		}
	}
	tg.drain()
	before := a.Find("id:sprites").Drawing
	beforeOps := before.Ops

	var done atomic.Bool
	var wg sync.WaitGroup
	wg.Go(func() {
		for !done.Load() {
			tg.drain()
			runtime.Gosched()
		}
		tg.drain()
	})

	seen := []*driver.Drawing{platformDrawing}
	for i := 1; i <= 250; i++ {
		frame.Set(i)
		b := tree.Commit()
		if b == nil {
			continue
		}
		// Order matches engine.observed.Mount: observe queues for the test
		// goroutine, then the platform retains the new drawing and releases the
		// previous one before target.drain necessarily runs.
		tg.observe(0, b)
		driver.RetainBatchDrawings(b)
		for _, it := range b.Items {
			if it.Kind == driver.ItemCanvas {
				seen = append(seen, it.Drawing)
				was := platformDrawing
				platformDrawing = it.Drawing
				was.Release()
			}
		}
		if i%5 == 0 {
			runtime.Gosched()
		}
	}

	done.Store(true)
	wg.Wait()

	v := a.Find("id:sprites")
	if v == nil || v.Drawing == nil {
		t.Fatal("canvas view missing drawing after concurrent drain")
	}
	if len(v.Drawing.Ops) != 65 || v.Drawing.Ops[0].X != 250 {
		t.Fatalf("latest drawing = %d ops, want 65 with first image at x=250", len(v.Drawing.Ops))
	}

	// The platform and the model release their leases independently; the
	// snapshots kept by the test do not hold any of the recording pool.
	platformDrawing.Release()
	if !platformDrawing.InUse() {
		t.Fatal("the active model released its source before the surface closed")
	}
	tg.mainClosed()
	tg.releaseUpdates()
	for i, d := range seen {
		if d.InUse() {
			t.Fatalf("drawing %d still InUse after platform and model release", i)
		}
	}
	if len(before.Ops) != 65 || before.Ops[0].X != 0 || beforeOps[0].X != 0 {
		t.Fatal("initial drawing changed after later commits and surface close")
	}
}

type detailedScreenshotSurface struct {
	noSurface
	png      []byte
	fallback bool
}

func (s detailedScreenshotSurface) Sync() {}
func (s detailedScreenshotSurface) ScreenshotDetailed() (testhost.ScreenshotResult, error) {
	return testhost.ScreenshotResult{PNG: s.png, Fallback: s.fallback}, nil
}

func TestScreenshotMarksFallbackSurface(t *testing.T) {
	captureStdout := func(fn func()) string {
		t.Helper()
		old := os.Stdout
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stdout = w
		var buf bytes.Buffer
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(&buf, r)
			close(done)
		}()
		fn()
		w.Close()
		os.Stdout = old
		<-done
		r.Close()
		return buf.String()
	}

	root := func(*core.Scope) core.Node { return core.View{TestID: "root"} }
	pngBytes := []byte("\x89PNG\r\n\x1a\n")

	a := Start(t, root, Size(100, 100))
	a.target = &target{a: a, surface: detailedScreenshotSurface{png: pngBytes, fallback: false}}
	normalOut := captureStdout(func() { a.Screenshot("composite") })
	if strings.Contains(normalOut, ":fallback") || !strings.Contains(normalOut, "nsgo-screenshot ") {
		t.Errorf("composite screenshot stdout = %q, want nsgo-screenshot without :fallback", normalOut)
	}

	a.target = &target{a: a, surface: detailedScreenshotSurface{png: pngBytes, fallback: true}}
	fallbackOut := captureStdout(func() { a.Screenshot("degraded") })
	if !strings.Contains(fallbackOut, ":fallback ") {
		t.Errorf("fallback screenshot stdout = %q, want :fallback marker on nsgo-screenshot line", fallbackOut)
	}
	a.target = nil
}

// A target answers the permission requests the test answers, through the dispatch of the surface asking, and leaves the others to the platform, whose prompt may wait for a user (#3090).
func TestTargetAnswersOnlyThePermissionsTheTestAnswers(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.View{} })
	tg := &target{a: a}
	camera := driver.MountItem{Kind: driver.ItemPermission, Count: 7, Payload: &driver.PermissionRequest{Command: driver.PermissionAsk, Name: string(core.PermissionCamera)}}
	notify := driver.MountItem{Kind: driver.ItemNotificationPermission, Count: 8, On: true}
	var got []driver.Event
	dispatch := func(ev driver.Event) { got = append(got, ev) }
	tg.syncAnswers()
	if tg.take(0, &camera, dispatch) {
		t.Fatal("the target took a request the test does not answer")
	}
	a.PermissionAnswers[core.PermissionCamera] = core.PermissionDenied
	tg.syncAnswers()
	if !tg.take(0, &camera, dispatch) || tg.take(0, &notify, dispatch) {
		t.Fatal("the target took other requests than the camera's, the one the test answers")
	}
	a.target = tg
	defer func() { a.target = nil }()
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{camera, notify}})
	tg.drain()
	if len(got) != 1 || got[0].Kind != driver.EventPermission || got[0].Count != 7 || core.PermissionStatus(got[0].Index) != core.PermissionDenied {
		t.Fatalf("answers = %+v, want the camera's, denied", got)
	}
	if len(tg.taken) != 0 {
		t.Fatalf("taken = %v, want none left once applied", tg.taken)
	}
}

// A target answers every URL the app opens as the test says, rather than show it in the browser of whoever runs the test (#5995).
func TestTargetAnswersTheURLsTheAppOpens(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.View{} })
	tg := &target{a: a}
	a.target = tg
	defer func() { a.target = nil }()
	var got []driver.Event
	open := func(id uint32, url string) {
		t.Helper()
		it := driver.MountItem{Kind: driver.ItemOpenURL, Count: id, Value: url}
		if !tg.take(0, &it, func(ev driver.Event) { got = append(got, ev) }) {
			t.Fatalf("the platform was left to open %s", url)
		}
		tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{it}})
		tg.drain()
	}
	open(3, "https://example.com/a")
	a.OpenURL = func(string) bool { return false }
	open(4, "https://example.com/b")
	want := []driver.Event{{Kind: driver.EventOpenURL, Count: 3, Finished: true}, {Kind: driver.EventOpenURL, Count: 4}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
	if !slices.Equal(a.OpenedURLs, []string{"https://example.com/a", "https://example.com/b"}) {
		t.Errorf("opened = %q", a.OpenedURLs)
	}
}

// A target answers the files the app opens, reveals and trashes as the test says, rather than hand them to the apps, the file manager and the Trash of whoever runs the test.
func TestTargetAnswersTheFilesTheAppOpens(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.View{} })
	tg := &target{a: a}
	a.target = tg
	defer func() { a.target = nil }()
	var got []driver.Event
	ask := func(kind driver.ItemKind, id uint32, path string) {
		t.Helper()
		it := driver.MountItem{Kind: kind, Count: id, Payload: &driver.SharedFile{Path: path}}
		if !tg.take(0, &it, func(ev driver.Event) { got = append(got, ev) }) {
			t.Fatalf("the platform was left to answer %v of %s", kind, path)
		}
		tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{it}})
		tg.drain()
	}
	ask(driver.ItemOpenFile, 3, "/a")
	ask(driver.ItemRevealFile, 4, "/a")
	ask(driver.ItemTrashFile, 5, "/a")
	a.OpenFile = func(driver.SharedFile) bool { return false }
	a.RevealFile = func(string) bool { return false }
	a.TrashFile = func(string) (string, error) { return "", core.ErrNoTrash }
	ask(driver.ItemOpenFile, 6, "/b")
	ask(driver.ItemRevealFile, 7, "/b")
	ask(driver.ItemTrashFile, 8, "/b")
	want := []driver.Event{
		{Kind: driver.EventFiles, Count: 3, Finished: true},
		{Kind: driver.EventFiles, Count: 4, Finished: true},
		{Kind: driver.EventFiles, Count: 5, Finished: true},
		{Kind: driver.EventFiles, Count: 6},
		{Kind: driver.EventFiles, Count: 7},
		{Kind: driver.EventFiles, Count: 8, Text: driver.NoTrash},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
	both := []string{"/a", "/b"}
	if len(a.OpenedFiles) != 2 || !slices.Equal(a.RevealedFiles, both) || !slices.Equal(a.TrashedFiles, both) {
		t.Errorf("opened %+v, revealed %q, trashed %q", a.OpenedFiles, a.RevealedFiles, a.TrashedFiles)
	}
}

// A target answers whether the app starts at login from the model, rather than register the test as a login item of whoever runs it.
func TestTargetAnswersLaunchAtLogin(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node { return core.View{} })
	tg := &target{a: a}
	a.target = tg
	defer func() { a.target = nil }()
	var got []driver.Event
	do := func(it driver.MountItem) {
		t.Helper()
		if !tg.take(0, &it, func(ev driver.Event) { got = append(got, ev) }) {
			t.Fatalf("the platform was left to do %v", it.Kind)
		}
		tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{it}})
		tg.drain()
	}
	do(driver.MountItem{Kind: driver.ItemLaunchAtLogin, Count: 3})
	do(driver.MountItem{Kind: driver.ItemSetLaunchAtLogin, On: true})
	do(driver.MountItem{Kind: driver.ItemLaunchAtLogin, Count: 4})
	want := []driver.Event{
		{Kind: driver.EventLaunchAtLogin, Count: 3},
		{Kind: driver.EventLaunchAtLogin, Count: 4, Finished: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers = %+v, want %+v", got, want)
	}
	if len(tg.taken) != 0 {
		t.Errorf("%d requests taken and never answered", len(tg.taken))
	}
}

func TestAdvanceDeterministicFramesMatchHeadlessAndTarget(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	spring := core.LayoutTransition{Curve: core.LayoutSpring, Response: 250 * time.Millisecond, DampingRatio: 0.7}

	type result struct {
		rafTimes    []time.Time
		tweenValues []float64
		shownX      core.Points
	}

	buildView := func(out *result, moveOut **core.Signal[bool], box *core.Ref) func(*core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			moved := core.NewSignal(cx, false)
			*moveOut = moved

			var raf func(time.Time)
			raf = func(at time.Time) {
				out.rafTimes = append(out.rafTimes, at)
				cx.RequestAnimationFrame(raf)
			}
			cx.RequestAnimationFrame(raf)

			cx.Tween(0, 100, core.TimingConfig{Duration: 400 * time.Millisecond}, func(v float64) {
				out.tweenValues = append(out.tweenValues, v)
			}, nil)

			return core.View{
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(200)},
				Children: []core.Node{
					core.View{
						Ref:    box,
						TestID: "box",
						StyleFunc: func() core.Style {
							left := core.Pt(0)
							if moved.Get() {
								left = core.Pt(200)
							}
							return core.Style{
								Position: core.Absolute,
								Left:     left,
								Top:      core.Pt(0),
								Width:    core.Pt(40),
								Height:   core.Pt(40),
							}
						},
					},
				},
			}
		}
	}

	// 1. Run headless baseline.
	var headless result
	var hMove *core.Signal[bool]
	hBox := &core.Ref{}
	hApp := Start(t, buildView(&headless, &hMove, hBox), Clock(core.NewManualClock(t0)), Size(400, 200), ManualFrames())
	hBox.AnimateLayout(core.LayoutAnimation{Update: &spring})
	hMove.Set(true)
	hApp.Settle()
	hApp.Advance(300 * time.Millisecond)
	headless.shownX = hApp.Find("id:box").ShownFrame.Origin.X

	// 2. Run target-advance path driven by a separate engine goroutine with
	// ManualClock + StepFrame + Observe (matching engine.Start + testhost).
	var targeted result
	var tMove *core.Signal[bool]
	tBox := &core.Ref{}
	tClock := core.NewManualClock(t0)

	tApp := &App{
		t:     t,
		Clock: tClock,
		start: tClock.Now(),
		size:  driver.Size{Width: 400, Height: 200},
		views: map[driver.NodeID]*View{},
		edits: map[driver.NodeID]uint32{},
		anim:  driver.NewAnimator(func(driver.Event) {}),
	}
	tg := &target{a: tApp}
	tApp.target = tg

	type engineCmd struct {
		fn        func()
		stepFrame chan bool
		syncDone  chan struct{}
	}
	queue := make(chan engineCmd, 128)
	stop := make(chan struct{})
	mounted := make(chan struct{})
	go func() {
		var frameWanted bool
		root := core.NewRoot(core.RootOptions{
			CheckCommits: true,
			Clock:        tClock,
			Post:         func(fn func()) { queue <- engineCmd{fn: fn} },
			RequestFrame: func() { frameWanted = true },
		})
		defer root.Dispose()
		tree := core.NewTree(root, core.ApproxTextEngine{})
		tree.SetViewPacing(false)
		tree.Resize(driver.Size{Width: 400, Height: 200}, driver.Geometry{})
		tree.Mount(buildView(&targeted, &tMove, tBox))
		if b := tree.Commit(); b != nil {
			tg.observe(0, b)
		}
		close(mounted)
		for {
			select {
			case cmd := <-queue:
				switch {
				case cmd.fn != nil:
					cmd.fn()
					if b := tree.Commit(); b != nil {
						tg.observe(0, b)
					}
				case cmd.stepFrame != nil:
					ran := false
					if frameWanted {
						frameWanted = false
						root.RunFrame()
						ran = true
					}
					if b := tree.Commit(); b != nil {
						tg.observe(0, b)
					}
					cmd.stepFrame <- ran
				case cmd.syncDone != nil:
					if b := tree.Commit(); b != nil {
						tg.observe(0, b)
					}
					close(cmd.syncDone)
				}
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() { close(stop) })
	<-mounted

	syncEngine := func() {
		done := make(chan struct{})
		queue <- engineCmd{syncDone: done}
		<-done
	}
	tg.surface = settlingSurface{sync: syncEngine}
	tg.source = tg.surface
	tg.stepFrames = func() bool {
		done := make(chan bool, 1)
		queue <- engineCmd{stepFrame: done}
		return <-done
	}
	tg.drain()

	queue <- engineCmd{fn: func() {
		tBox.AnimateLayout(core.LayoutAnimation{Update: &spring})
		tMove.Set(true)
	}}
	syncEngine()
	tg.drain()

	tApp.Advance(300 * time.Millisecond)
	targeted.shownX = tApp.Find("id:box").ShownFrame.Origin.X

	if len(headless.rafTimes) != 18 {
		t.Fatalf("headless RAF frame count = %d, want 18 for 300ms at 60Hz", len(headless.rafTimes))
	}
	if !slices.Equal(targeted.rafTimes, headless.rafTimes) {
		t.Fatalf("target RAF timestamps (%d) != headless (%d):\ntarget:   %v\nheadless: %v",
			len(targeted.rafTimes), len(headless.rafTimes), targeted.rafTimes, headless.rafTimes)
	}
	if !slices.Equal(targeted.tweenValues, headless.tweenValues) {
		t.Fatalf("target tween values != headless:\ntarget:   %v\nheadless: %v",
			targeted.tweenValues, headless.tweenValues)
	}
	if last := targeted.tweenValues[len(targeted.tweenValues)-1]; last != 75 {
		t.Fatalf("tween after 300ms of 400ms = %v, want 75", last)
	}
	if targeted.shownX != headless.shownX {
		t.Fatalf("target AnimateLayout ShownFrame.X = %v, want headless %v", targeted.shownX, headless.shownX)
	}
}

func TestHeadlessWaitUntilDecouplesVirtualTimeFromCPULoad(t *testing.T) {
	if onTarget() {
		t.Skip("checks headless WaitUntil virtual-time budgeting")
	}

	runScenario := func(t *testing.T, name string, frameDelay time.Duration) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			startApp := func(t *testing.T) (*App, *atomic.Bool, *atomic.Bool, *atomic.Int32) {
				t.Helper()
				var timerDone, animDone atomic.Bool
				var frames atomic.Int32
				app := Start(t, func(cx *core.Scope) core.Node {
					cx.AfterFunc(200*time.Millisecond, func() { timerDone.Store(true) })
					var tick func(time.Time)
					tick = func(at time.Time) {
						frames.Add(1)
						if frameDelay > 0 {
							time.Sleep(frameDelay)
						}
						if !animDone.Load() {
							cx.RequestAnimationFrame(tick)
						}
					}
					cx.RequestAnimationFrame(tick)
					cx.Animate(200*time.Millisecond, core.Linear, func(p float64) {
						if p >= 1 {
							animDone.Store(true)
						}
					})
					return core.View{}
				})
				return app, &timerDone, &animDone, &frames
			}

			// 100ms timeout waiting on a 200ms virtual timer/animation must fail
			// after advancing exactly 100ms of virtual time, even under 25ms/frame load.
			app100, timerDone100, animDone100, _ := startApp(t)
			t0 := app100.Clock.Now()
			if app100.waitUntil(100*time.Millisecond, func() bool { return timerDone100.Load() && animDone100.Load() }) {
				t.Fatalf("waitUntil(100ms) succeeded for a 200ms timer/animation (virtual elapsed %v)", app100.Clock.Now().Sub(t0))
			}
			if got := app100.Clock.Now().Sub(t0); got != 100*time.Millisecond {
				t.Fatalf("waitUntil(100ms) advanced virtual clock by %v, want 100ms", got)
			}

			// 250ms timeout waiting on the same 200ms virtual timer/animation must
			// succeed at 200ms virtual time even when 12 * 25ms = 300ms > 250ms wall time.
			app250, timerDone250, animDone250, frames250 := startApp(t)
			t1 := app250.Clock.Now()
			if !app250.waitUntil(250*time.Millisecond, func() bool { return timerDone250.Load() && animDone250.Load() }) {
				t.Fatalf("waitUntil(250ms) timed out for a 200ms timer/animation (virtual elapsed %v, frames=%d)", app250.Clock.Now().Sub(t1), frames250.Load())
			}
			if elapsed := app250.Clock.Now().Sub(t1); elapsed < 200*time.Millisecond || elapsed > 200*time.Millisecond+driver.FrameInterval {
				t.Fatalf("waitUntil(250ms) virtual elapsed = %v, want ~200ms", elapsed)
			}
		})
	}

	runScenario(t, "fast_cpu", 0)
	runScenario(t, "injected_25ms_per_frame_delay", 25*time.Millisecond)

	// A background goroutine that completes after real time and then schedules a
	// virtual timer must still retain virtual budget to finish that timer.
	t.Run("async_goroutine_then_virtual_timer", func(t *testing.T) {
		var done atomic.Bool
		var scope *core.Scope
		app := Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			return core.View{}
		})
		go func() {
			time.Sleep(60 * time.Millisecond)
			scope.Post(func() {
				scope.AfterFunc(200*time.Millisecond, func() { done.Store(true) })
			})
		}()
		app.WaitUntil(time.Second, done.Load)
	})
}

func TestHeadlessWaitUntilPacesEndlessAnimation(t *testing.T) {
	if onTarget() {
		t.Skip("checks headless wait pacing")
	}
	var scope *core.Scope
	var done atomic.Bool
	app := Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		phase := core.NewAnimatedValue(cx, 0)
		cx.StartAnimation(core.Loop(core.Timing(phase, 1, core.TimingConfig{Duration: time.Second}), 0), nil)
		return core.View{}
	})
	go func() {
		time.Sleep(60 * time.Millisecond)
		scope.Post(func() {
			scope.AfterFunc(100*time.Millisecond, func() { done.Store(true) })
		})
	}()
	app.WaitUntil(time.Second, done.Load)
}

func TestHeadlessWaitForPacesPendingTimers(t *testing.T) {
	if onTarget() {
		t.Skip("checks headless WaitFor/WaitUntil timer pacing")
	}

	t.Run("polled_result", func(t *testing.T) {
		var ready atomic.Bool
		go func() {
			time.Sleep(300 * time.Millisecond)
			ready.Store(true)
		}()
		app := Start(t, func(cx *core.Scope) core.Node {
			done := core.NewSignal(cx, false)
			var poll func()
			poll = func() {
				if ready.Load() {
					done.Set(true)
					return
				}
				cx.AfterFunc(500*time.Millisecond, poll)
			}
			cx.AfterFunc(500*time.Millisecond, poll)
			return core.Text{ContentFunc: func() string {
				if done.Get() {
					return "done"
				}
				return "loading"
			}}
		})
		t0 := app.Clock.Now()
		app.WaitFor("text:done", 2*time.Second)
		if got := app.Clock.Now().Sub(t0); got < 500*time.Millisecond || got > 750*time.Millisecond {
			t.Fatalf("virtual elapsed = %v, want ~500ms", got)
		}
	})

	t.Run("unrelated_periodic_timer_and_async_followup", func(t *testing.T) {
		var scope *core.Scope
		var done *core.Signal[bool]
		app := Start(t, func(cx *core.Scope) core.Node {
			scope = cx
			done = core.NewSignal(cx, false)
			var refresh func()
			refresh = func() {
				cx.AfterFunc(10*time.Second, refresh)
			}
			cx.AfterFunc(10*time.Second, refresh)
			return core.Text{ContentFunc: func() string {
				if done.Get() {
					return "done"
				}
				return "loading"
			}}
		})
		go func() {
			time.Sleep(200 * time.Millisecond)
			scope.Post(func() {
				scope.AfterFunc(100*time.Millisecond, func() { done.Set(true) })
			})
		}()
		app.WaitFor("text:done", time.Second)
	})

	t.Run("timer_only_virtual_budget_under_slow_condition", func(t *testing.T) {
		startTimerOnly := func(t *testing.T) (*App, *atomic.Bool) {
			t.Helper()
			var done atomic.Bool
			app := Start(t, func(cx *core.Scope) core.Node {
				cx.AfterFunc(200*time.Millisecond, func() { done.Store(true) })
				return core.View{}
			})
			return app, &done
		}

		app100, done100 := startTimerOnly(t)
		t0 := app100.Clock.Now()
		if app100.waitUntil(100*time.Millisecond, func() bool {
			time.Sleep(25 * time.Millisecond)
			return done100.Load()
		}) {
			t.Fatalf("waitUntil(100ms) succeeded for a 200ms timer (virtual elapsed %v)", app100.Clock.Now().Sub(t0))
		}
		if got := app100.Clock.Now().Sub(t0); got != 100*time.Millisecond {
			t.Fatalf("waitUntil(100ms) advanced virtual clock by %v, want 100ms", got)
		}

		app250, done250 := startTimerOnly(t)
		t1 := app250.Clock.Now()
		if !app250.waitUntil(250*time.Millisecond, func() bool {
			time.Sleep(25 * time.Millisecond)
			return done250.Load()
		}) {
			t.Fatalf("waitUntil(250ms) timed out for a 200ms timer (virtual elapsed %v)", app250.Clock.Now().Sub(t1))
		}
		if elapsed := app250.Clock.Now().Sub(t1); elapsed < 200*time.Millisecond || elapsed > 200*time.Millisecond+driver.FrameInterval {
			t.Fatalf("waitUntil(250ms) virtual elapsed = %v, want ~200ms", elapsed)
		}
	})
}

type pressHoldRecordingSurface struct {
	noSurface
	order []string
}

func (s *pressHoldRecordingSurface) Sync() {
	s.order = append(s.order, "sync")
}

func (s *pressHoldRecordingSurface) PressWhile(_ driver.Point, _ time.Duration, _ driver.Modifiers, during func()) error {
	s.order = append(s.order, "down")
	s.Sync()
	if during != nil {
		during()
	}
	s.order = append(s.order, "up")
	return nil
}

type delayedPressSurface struct {
	noSurface
	press func(at driver.Point, hold time.Duration, mods driver.Modifiers) error
	sync  func()
}

func (s *delayedPressSurface) Press(at driver.Point, hold time.Duration, mods driver.Modifiers) error {
	return s.press(at, hold, mods)
}

func (s *delayedPressSurface) Sync() {
	if s.sync != nil {
		s.sync()
	}
}

func TestTargetPressWhileSynchronizesOnPressDownWithoutSleeping(t *testing.T) {
	t.Run("PressHoldSurface", func(t *testing.T) {
		a := Start(t, func(*core.Scope) core.Node { return core.View{} })
		surf := &pressHoldRecordingSurface{}
		tg := &target{a: a, surface: surf}

		start := time.Now()
		tg.pressWhile(driver.Point{X: 10, Y: 10}, 2*time.Second, func(bool) {
			surf.order = append(surf.order, "during")
		})
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("PressHoldSurface pressWhile slept for %v, want immediate sync", elapsed)
		}
		want := []string{"down", "sync", "during", "up"}
		if !slices.Equal(surf.order, want) {
			t.Fatalf("order = %v, want %v", surf.order, want)
		}
	})

	t.Run("fallback_waits_for_press_down_event_past_half_hold", func(t *testing.T) {
		a := Start(t, func(*core.Scope) core.Node { return core.View{} })
		tg := &target{a: a}
		var mu sync.Mutex
		var order []string
		record := func(step string) {
			mu.Lock()
			order = append(order, step)
			mu.Unlock()
		}
		duringRan := make(chan struct{})
		tg.surface = &delayedPressSurface{
			press: func(_ driver.Point, hold time.Duration, _ driver.Modifiers) error {
				// Delay press-down past hold/2 to prove pressWhile waits on the
				// readiness signal rather than a wall-clock sleep(hold/2).
				time.Sleep(hold/2 + 40*time.Millisecond)
				record("down")
				tg.surfaceEvent(0, driver.Event{Kind: driver.EventPressDown})
				<-duringRan
				record("up")
				return nil
			},
			sync: func() { record("sync") },
		}

		tg.pressWhile(driver.Point{X: 10, Y: 10}, 60*time.Millisecond, func(bool) {
			record("during")
			close(duringRan)
		})
		want := []string{"down", "sync", "during", "up"}
		if !slices.Equal(order, want) {
			t.Fatalf("order = %v, want %v", order, want)
		}
	})

	t.Run("fallback_immediate_press_does_not_sleep", func(t *testing.T) {
		a := Start(t, func(*core.Scope) core.Node { return core.View{} })
		surf := &recordingSurface{}
		tg := &target{a: a, surface: surf}

		ran := false
		start := time.Now()
		tg.pressWhile(driver.Point{X: 5, Y: 5}, 2*time.Second, func(bool) { ran = true })
		if !ran {
			t.Fatal("during did not run")
		}
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("fallback pressWhile slept for %v on immediate Press", elapsed)
		}
	})
}

// TestTargetTakeFramesDoesNotFreezeWallClockItemAnimations guards against
// stepping a.anim on ManualClock during target takeFrames/advance: real targets
// run driver.ItemAnimation on the platform's own wall-clock animator, so
// copying partial ManualClock values into v.Animated shifts View.center() away
// from where the platform already settled the view.
func TestTargetTakeFramesDoesNotFreezeWallClockItemAnimations(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := core.NewManualClock(t0)
	app := &App{
		t:     t,
		Clock: clk,
		start: clk.Now(),
		size:  driver.Size{Width: 400, Height: 200},
		views: map[driver.NodeID]*View{},
		edits: map[driver.NodeID]uint32{},
		anim:  driver.NewAnimator(func(driver.Event) {}),
	}
	tg := &target{
		a:       app,
		surface: settlingSurface{sync: func() {}},
	}
	tg.source = tg.surface
	app.target = tg

	// Mount a card with an ItemAnimation (TranslateY: 14 -> 0 over 220ms) and a
	// child control inside it.
	tg.observe(0, &driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 200}}},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 100, Height: 24}}},
			{Kind: driver.ItemAnimation, Payload: []driver.AnimationOp{
				{Kind: driver.AnimCreateValue, Node: 1, Value: 14},
				{Kind: driver.AnimBind, Node: 1, View: 1, Prop: driver.PropTranslateY},
				{Kind: driver.AnimStart, ID: 1, Animation: &driver.Animation{
					Kind:   driver.AnimationTiming,
					Value:  1,
					To:     0,
					Timing: driver.TimingConfig{Duration: 220 * time.Millisecond},
				}},
			}},
		},
	})
	tg.drain()

	// Simulate a short style transition ending after one frame, as happens on
	// page navigation alongside an Appear enter animation.
	frames := 0
	tg.transitionsEnding = func() bool {
		frames++
		return frames <= 2
	}
	tg.takeFrames()

	child := app.views[2]
	if got := app.views[1].Animated.TranslateY; got != 0 {
		t.Fatalf("card Animated.TranslateY = %v after takeFrames, want 0 (unmodified on target)", got)
	}
	_, center := child.center()
	want := driver.Point{X: 60, Y: 32}
	if center != want {
		t.Fatalf("child center = %v, want %v", center, want)
	}
}

// A step on a target takes the frames of a transition that waits as it starts, unless ManualFrames was set or the step before could not see the end of it.
func TestTargetStepEndsPendingTransitionsFirst(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	start := func() (*App, *target) {
		clk := core.NewManualClock(t0)
		app := &App{t: t, Clock: clk, start: t0, views: map[driver.NodeID]*View{}, edits: map[driver.NodeID]uint32{}, anim: driver.NewAnimator(func(driver.Event) {})}
		tg := &target{a: app, surface: settlingSurface{sync: func() {}}}
		tg.source, app.target = tg.surface, tg
		return app, tg
	}
	app, tg := start()
	tg.transitionsEnding = func() bool { return app.Clock.Now().Sub(t0) < 200*time.Millisecond }
	app.step("press")
	if took := app.Clock.Now().Sub(t0); took < 200*time.Millisecond || took > 200*time.Millisecond+driver.FrameInterval {
		t.Fatalf("the step acts after %v of the clock, want the transition's 200ms", took)
	}

	app, tg = start()
	app.manualFrames = true
	tg.transitionsEnding = func() bool { return true }
	app.step("press")
	if took := app.Clock.Now().Sub(t0); took != 0 {
		t.Fatalf("with ManualFrames the step moved the clock by %v", took)
	}

	app, tg = start()
	tg.transitionsEnding = func() bool { return true }
	tg.takeFrames()
	began := app.Clock.Now()
	app.step("press")
	if took := app.Clock.Now().Sub(began); took != 0 {
		t.Fatalf("the step waited %v of the clock for transitions that never end", took)
	}
}

func TestTargetTakeFramesStepsZeroOpacityStartingTransition(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := core.NewManualClock(t0)
	app := &App{
		t:     t,
		Clock: clk,
		start: clk.Now(),
		size:  driver.Size{Width: 400, Height: 200},
		views: map[driver.NodeID]*View{},
		edits: map[driver.NodeID]uint32{},
		anim:  driver.NewAnimator(func(driver.Event) {}),
	}
	tg := &target{
		a:       app,
		surface: settlingSurface{sync: func() {}},
	}
	tg.source = tg.surface
	app.target = tg

	// Mount a toast in its frame-0 StartingStyle (Opacity: 0 with a style
	// Transition) and no OnTransitionEnd (transitionsEnding returns false).
	entering := &driver.ViewStyle{Opacity: 0, Transition: driver.Transition{Duration: 300 * time.Millisecond}}
	shown := &driver.ViewStyle{Opacity: 1, Transition: driver.Transition{Duration: 300 * time.Millisecond}}
	tg.observe(0, &driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 200}}},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: entering},
		},
	})
	tg.drain()

	// At the rate the app asks for, a frame less than a thirtieth of a second after the last one is not due.
	tg.observeFrameRate(0, core.FrameRateRange{Preferred: 30})
	steps := 0
	tg.transitionsEnding = func() bool { return false }
	tg.stepFrames = func() bool {
		steps++
		if gap := clk.Now().Sub(t0); gap < time.Second/30 {
			t.Fatalf("the frame comes %v after the last one, want at least %v", gap, time.Second/30)
		}
		tg.observe(0, &driver.MountBatch{
			Items: []driver.MountItem{
				{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: shown},
			},
		})
		return true
	}

	tg.takeFrames()
	if steps != 1 {
		t.Fatalf("stepFrames calls = %d, want 1", steps)
	}
	if got := app.views[2].Style.Opacity; got != 1 {
		t.Fatalf("toast opacity after takeFrames = %v, want 1", got)
	}

	// Once entered (Opacity == 1), a subsequent takeFrames does not step again.
	tg.takeFrames()
	if steps != 1 {
		t.Fatalf("stepFrames calls after entered = %d, want 1", steps)
	}

	// A view shown between two steps enters as the next one starts, for there was no step to take its frame.
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: entering}}})
	tg.settle()
	app.step("press(%s)", "id:toast")
	if got := app.views[2].Style.Opacity; steps != 2 || got != 1 {
		t.Fatalf("as a step starts: %d frames and opacity %v, want 2 and 1", steps, got)
	}
}

func TestTargetDispatchSkipNamesCurrentStep(t *testing.T) {
	runSkip := func(t *testing.T, root func(*core.Scope) core.Node, act func(*App)) string {
		t.Helper()
		a := Start(t, root, Size(240, 200))
		capTB := &skipCaptureTB{TB: t}
		a.t = capTB
		a.target = &target{a: a, surface: &recordingSurface{}}
		defer func() {
			a.target = nil
			a.t = t
		}()
		done := make(chan struct{})
		go func() {
			defer close(done)
			act(a)
		}()
		<-done
		return capTB.skipped
	}

	root := func(*core.Scope) core.Node {
		return core.View{
			TestID:                "box",
			Style:                 core.Style{Width: core.Pt(100), Height: core.Pt(40)},
			AccessibilityActions:  []core.AccessibilityAction{{Name: "delete", Label: "Delete"}},
			OnPress:               func(core.PressEvent) {},
			OnAccessibilityAction: func(string) {},
			OnRotation:            func(core.GestureEvent) {},
		}
	}

	cases := []struct {
		name string
		act  func(*App)
		want string
	}{
		{
			name: "accessibilityAction_activate_as_first_step",
			act:  func(a *App) { a.AccessibilityAction("id:box", driver.ActionActivate) },
			want: `accessibilityAction(id:box, "activate")`,
		},
		{
			name: "accessibilityAction_custom_as_first_step",
			act:  func(a *App) { a.AccessibilityAction("id:box", "delete") },
			want: `accessibilityAction(id:box, "delete")`,
		},
		{
			name: "rotate_as_first_step",
			act:  func(a *App) { a.Rotate("id:box", 0.5) },
			want: `rotate(id:box, [0.5])`,
		},
		{
			name: "headerBack_as_first_step",
			act:  func(a *App) { a.HeaderBack("id:box") },
			want: `headerBack(id:box)`,
		},
		{
			name: "simulateMemoryPressure_as_first_step",
			act:  func(a *App) { a.SimulateMemoryPressure(core.MemoryPressureWarning) },
			want: `simulateMemoryPressure(warning)`,
		},
		{
			name: "simulateSystemWake_as_first_step",
			act:  func(a *App) { a.SimulateSystemWake() },
			want: `simulateSystemWake()`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runSkip(t, root, tc.act)
			if !strings.Contains(got, "("+tc.want+")") {
				t.Fatalf("skip message = %q, want it to contain %q", got, "("+tc.want+")")
			}
			if strings.Contains(got, "(start)") {
				t.Fatalf("skip message = %q still named the previous step (start)", got)
			}
		})
	}
}

type wheelRecordingSurface struct {
	noSurface
	err  error
	at   driver.Point
	d    driver.Point
	mods driver.Modifiers
	n    int
}

func (s *wheelRecordingSurface) Wheel(at, delta driver.Point, mods driver.Modifiers) error {
	s.at, s.d, s.mods = at, delta, mods
	s.n++
	return s.err
}

func TestTargetWheelRoutesToSurfaceAndSkipsWithoutMouse(t *testing.T) {
	var headlessEvents []core.WheelEvent
	root := func(*core.Scope) core.Node {
		return core.View{
			TestID: "stage",
			Style:  core.Style{Width: core.Pt(100), Height: core.Pt(60)},
			OnWheel: func(e core.WheelEvent) bool {
				headlessEvents = append(headlessEvents, e)
				return true
			},
		}
	}

	t.Run("headless_unchanged", func(t *testing.T) {
		headlessEvents = nil
		a := Start(t, root, Size(240, 200))
		wantMods := driver.Modifiers{Control: true}
		a.Wheel("id:stage", driver.Point{X: 15, Y: -120}, wantMods)
		if len(headlessEvents) != 1 {
			t.Fatalf("headless events = %d, want 1", len(headlessEvents))
		}
		ev := headlessEvents[0]
		if ev.Touchpad || ev.Phase != core.GestureChanged || ev.Delta != (core.Point{X: 15, Y: -120}) || ev.Modifiers != wantMods {
			t.Fatalf("headless wheel = %+v", ev)
		}
	})

	t.Run("routes_to_surface", func(t *testing.T) {
		a := Start(t, root, Size(240, 200))
		surf := &wheelRecordingSurface{}
		a.target = &target{a: a, surface: surf}
		defer func() { a.target = nil }()
		wantMods := driver.Modifiers{Shift: true}
		a.Wheel("id:stage", driver.Point{X: 40, Y: -120}, wantMods)
		if surf.n != 1 {
			t.Fatalf("Wheel calls = %d, want 1", surf.n)
		}
		if surf.at != (driver.Point{X: 50, Y: 30}) {
			t.Fatalf("Wheel at = %v, want {50 30}", surf.at)
		}
		if surf.d != (driver.Point{X: -40, Y: 120}) {
			t.Fatalf("Wheel delta = %v, want {-40 120}", surf.d)
		}
		if surf.mods != wantMods {
			t.Fatalf("Wheel mods = %+v, want %+v", surf.mods, wantMods)
		}
	})

	t.Run("skips_without_mouse", func(t *testing.T) {
		a := Start(t, root, Size(240, 200))
		capTB := &skipCaptureTB{TB: t}
		a.t = capTB
		a.target = &target{a: a, surface: &wheelRecordingSurface{err: testhost.ErrNoMouse}}
		defer func() {
			a.target = nil
			a.t = t
		}()
		continued := false
		done := make(chan struct{})
		go func() {
			defer close(done)
			a.Wheel("id:stage", driver.Point{Y: -120}, driver.Modifiers{})
			continued = true
		}()
		<-done
		if continued {
			t.Fatal("Wheel continued after ErrNoMouse")
		}
		if !strings.Contains(capTB.skipped, "wheel(id:stage, {0 -120})") || !strings.Contains(capTB.skipped, "mouse") {
			t.Fatalf("skip message = %q, want step name and missing mouse device", capTB.skipped)
		}
	})
}

type diagnosticSurface struct {
	noSurface
	pressErr error
	diag     string
	calls    atomic.Int32
}

func (s *diagnosticSurface) Press(driver.Point, time.Duration, driver.Modifiers) error {
	return s.pressErr
}

func (s *diagnosticSurface) Sync() {}

func (s *diagnosticSurface) SessionDiagnostic() string {
	s.calls.Add(1)
	return s.diag
}

type failLogTB struct {
	testing.TB
	failed   bool
	failure  string
	logs     []string
	cleanups []func()
}

func (f *failLogTB) Helper()           {}
func (f *failLogTB) Failed() bool      { return f.failed }
func (f *failLogTB) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }
func (f *failLogTB) Logf(format string, args ...any) {
	f.logs = append(f.logs, fmt.Sprintf(format, args...))
}
func (f *failLogTB) Fatalf(format string, args ...any) {
	f.failed = true
	f.failure = fmt.Sprintf(format, args...)
	runtime.Goexit()
}
func (f *failLogTB) Fatal(args ...any) {
	f.Fatalf("%s", fmt.Sprint(args...))
}

func TestTargetFailureIncludesSessionDiagnostic(t *testing.T) {
	root := func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
			Children: []core.Node{
				core.View{
					TestID:  "btn",
					Style:   core.Style{Width: core.Pt(80), Height: core.Pt(32)},
					OnPress: func(core.PressEvent) {},
					Children: []core.Node{
						core.Text{Content: "Click"},
					},
				},
			},
		}
	}

	states := []struct {
		name string
		diag string
	}{
		{"locked", "macos GUI session: locked (WindowServer may not deliver native input while locked)"},
		{"unlocked", "macos GUI session: unlocked"},
		{"unknown", "macos GUI session: unknown"},
	}

	actions := []struct {
		name     string
		wantText string
		hasDump  bool
		run      func(*App)
	}{
		{
			name:     "native_press_error",
			wantText: "simulated press failure",
			run:      func(a *App) { a.Press("id:btn") },
		},
		{
			name:     "wait_for_timeout",
			wantText: `no view matches "id:missing" after`,
			hasDump:  true,
			run:      func(a *App) { a.WaitFor("id:missing", 5*time.Millisecond) },
		},
		{
			name:     "wait_until_timeout",
			wantText: "the condition did not hold after",
			hasDump:  true,
			run:      func(a *App) { a.WaitUntil(5*time.Millisecond, func() bool { return false }) },
		},
		{
			name:     "find_missing_view",
			wantText: `no view matches "id:clip-section"`,
			hasDump:  true,
			run:      func(a *App) { a.Find("id:clip-section") },
		},
		{
			name:     "press_missing_selector",
			wantText: `no pressable view matches "id:use-0"`,
			hasDump:  true,
			run:      func(a *App) { a.Press("id:use-0") },
		},
	}

	for _, st := range states {
		for _, act := range actions {
			t.Run(st.name+"/"+act.name, func(t *testing.T) {
				surf := &diagnosticSurface{
					pressErr: errors.New("simulated press failure"),
					diag:     st.diag,
				}
				msg := fails(t, func(tb testing.TB) {
					a := Start(tb, root, Size(240, 200))
					a.target = &target{a: a, surface: surf, source: surf}
					act.run(a)
				})
				if !strings.Contains(msg, act.wantText) {
					t.Fatalf("failure = %q, want %q", msg, act.wantText)
				}
				if !strings.Contains(msg, st.diag) {
					t.Fatalf("failure = %q, want session diagnostic %q", msg, st.diag)
				}
				if act.hasDump {
					diagAt := strings.Index(msg, st.diag)
					dumpAt := strings.Index(msg, "view 0,0")
					if dumpAt < 0 || diagAt > dumpAt {
						t.Fatalf("expected session diagnostic before view dump:\n%s", msg)
					}
				}
				if surf.calls.Load() != 1 {
					t.Fatalf("SessionDiagnostic called %d times, want 1", surf.calls.Load())
				}
			})
		}
	}

	t.Run("secondary_surface_failure_marks_root_reported", func(t *testing.T) {
		surf := &diagnosticSurface{diag: "macos GUI session: locked (WindowServer may not deliver native input while locked)"}
		a := Start(t, root, Size(240, 200))
		rootTarget := &target{a: a, surface: surf, source: surf}
		a.target = rootTarget
		secondary := a.openSurface(SurfaceConfig{ID: 7, Title: "Inspector", Width: 200, Height: 120}, nil, false)
		secondary.model.target = &target{a: secondary.model, owner: rootTarget, surfaceID: 7, surface: noSurface{}}
		capTB := &failLogTB{TB: t}
		secondary.model.t = capTB
		defer func() {
			a.target = nil
			secondary.model.target = nil
		}()
		done := make(chan struct{})
		go func() {
			defer close(done)
			secondary.model.Find("id:source")
		}()
		<-done
		if !strings.Contains(capTB.failure, surf.diag) {
			t.Fatalf("secondary failure = %q, want diagnostic %q", capTB.failure, surf.diag)
		}
		if !rootTarget.diagnosticReported.Load() {
			t.Fatal("rootTarget.diagnosticReported = false, want true")
		}
	})
}

func TestTargetSessionDiagnosticSkippedWhenPassingHeadlessOrUnsupported(t *testing.T) {
	root := func(*core.Scope) core.Node {
		return core.View{
			TestID:   "btn",
			Style:    core.Style{Width: core.Pt(80), Height: core.Pt(32)},
			OnPress:  func(core.PressEvent) {},
			Children: []core.Node{core.Text{Content: "OK"}},
		}
	}

	t.Run("passing_target_never_queries_diagnostic", func(t *testing.T) {
		surf := &diagnosticSurface{diag: "macos GUI session: locked (WindowServer may not deliver native input while locked)"}
		a := Start(t, root, Size(240, 200))
		a.target = &target{a: a, surface: surf, source: surf}
		defer func() { a.target = nil }()
		a.Press("id:btn")
		a.Find("text:OK")
		if got := surf.calls.Load(); got != 0 {
			t.Fatalf("SessionDiagnostic called %d times on passing test, want 0", got)
		}
	})

	t.Run("headless_failure_has_no_session_diagnostic", func(t *testing.T) {
		msg := fails(t, func(tb testing.TB) {
			a := Start(tb, root, Size(240, 200))
			a.Find("id:missing")
		})
		if strings.Contains(msg, "macos GUI session") {
			t.Fatalf("headless failure unexpectedly included session diagnostic:\n%s", msg)
		}
	})

	t.Run("non_diagnostic_surface_has_no_session_diagnostic", func(t *testing.T) {
		msg := fails(t, func(tb testing.TB) {
			a := Start(tb, root, Size(240, 200))
			a.target = &target{a: a, surface: noSurface{}, source: noSurface{}}
			a.Find("id:missing")
		})
		if strings.Contains(msg, "macos GUI session") {
			t.Fatalf("non-diagnostic target failure unexpectedly included session diagnostic:\n%s", msg)
		}
	})
}

func TestTargetCleanupLogsSessionDiagnosticOnce(t *testing.T) {
	t.Run("logs_on_external_test_failure", func(t *testing.T) {
		surf := &diagnosticSurface{diag: "macos GUI session: locked (WindowServer may not deliver native input while locked)"}
		tb := &failLogTB{TB: t, failed: true}
		tg := &target{a: &App{t: tb}, surface: surf, source: surf}
		tg.logFailureSessionDiagnostic()
		tg.logFailureSessionDiagnostic()
		if len(tb.logs) != 1 || tb.logs[0] != "nsgotest: "+surf.diag {
			t.Fatalf("cleanup logs = %q, want one diagnostic line", tb.logs)
		}
	})

	t.Run("silent_when_test_passes", func(t *testing.T) {
		surf := &diagnosticSurface{diag: "macos GUI session: locked (WindowServer may not deliver native input while locked)"}
		tb := &failLogTB{TB: t, failed: false}
		tg := &target{a: &App{t: tb}, surface: surf, source: surf}
		tg.logFailureSessionDiagnostic()
		if len(tb.logs) != 0 || surf.calls.Load() != 0 {
			t.Fatalf("passing cleanup logged %q (calls=%d), want none", tb.logs, surf.calls.Load())
		}
	})

	t.Run("no_duplicate_after_step_failure", func(t *testing.T) {
		surf := &diagnosticSurface{diag: "macos GUI session: unlocked"}
		tb := &failLogTB{TB: t, failed: true}
		tg := &target{a: &App{t: tb}, surface: surf, source: surf}
		tg.markSessionDiagnosticReported()
		tg.logFailureSessionDiagnostic()
		if len(tb.logs) != 0 || surf.calls.Load() != 0 {
			t.Fatalf("duplicate cleanup logged %q (calls=%d), want none", tb.logs, surf.calls.Load())
		}
	})
}

func TestAppMarkDelegatesToTargetPerfMark(t *testing.T) {
	var marked []string
	tg := &target{}
	a := &App{t: t, target: tg}
	opts := a.targetOptions(tg)
	if opts.PerfMark == nil {
		t.Fatal("targetOptions did not wire PerfMark")
	}
	opts.PerfMark(func(name string) {
		marked = append(marked, name)
	})

	a.Mark("DataTable ticking")
	// Secondary window surface delegates through its owning root target.
	child := &App{t: t, target: &target{owner: tg}}
	child.Mark("DataTable scrolling")
	a.Mark("-")

	if got, want := strings.Join(marked, ","), "DataTable ticking,DataTable scrolling,-"; got != want {
		t.Fatalf("target PerfMark calls = %q, want %q", got, want)
	}

	// Headless apps without a target still log the perf mark line.
	var logged []string
	var mu sync.Mutex
	remove := logging.AddObserver(func(_ logging.Level, msg string) {
		if strings.HasPrefix(msg, "nsgo: perf mark ") {
			mu.Lock()
			logged = append(logged, msg)
			mu.Unlock()
		}
	})
	defer remove()
	headless := &App{t: t}
	headless.Mark("headless-phase")
	mu.Lock()
	gotLogged := append([]string(nil), logged...)
	mu.Unlock()
	if len(gotLogged) != 1 || gotLogged[0] != "nsgo: perf mark headless-phase" {
		t.Fatalf("headless Mark logs = %q, want one perf mark line", gotLogged)
	}
}

type alertWindowSurface struct {
	noSurface
	id       uint32
	onAnswer func(surface, id uint32, index int) error
}

func (s *alertWindowSurface) Sync() {}

func (s *alertWindowSurface) Answer(id uint32, index int) error {
	if s.onAnswer != nil {
		return s.onAnswer(s.id, id, index)
	}
	return nil
}

type alertWindowRoot struct {
	noSurface
	surfaces map[uint32]testhost.Surface
	onAnswer func(surface, id uint32, index int) error
}

func (r *alertWindowRoot) Sync() {}

func (r *alertWindowRoot) Answer(id uint32, index int) error {
	if r.onAnswer != nil {
		return r.onAnswer(0, id, index)
	}
	return nil
}

func (r *alertWindowRoot) WindowSurface(id uint32) testhost.Surface {
	return r.surfaces[id]
}

func TestTargetAlertRoutingAndLifecycle(t *testing.T) {
	type call struct {
		surface uint32
		id      uint32
		index   int
	}
	var calls []call
	record := func(surface, id uint32, index int) error {
		calls = append(calls, call{surface: surface, id: id, index: index})
		return nil
	}

	root := &alertWindowRoot{
		surfaces: map[uint32]testhost.Surface{
			0: &alertWindowSurface{id: 0, onAnswer: record},
			1: &alertWindowSurface{id: 1, onAnswer: record},
			2: &alertWindowSurface{id: 2, onAnswer: record},
		},
		onAnswer: record,
	}

	a := &App{
		t:             t,
		views:         map[driver.NodeID]*View{},
		edits:         map[driver.NodeID]uint32{},
		Clock:         core.NewManualClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
		pendingAlerts: true,
	}
	a.anim = driver.NewAnimator(func(driver.Event) {})
	tg := &target{a: a, windowed: true, source: root, surface: root}
	a.target = tg

	// Open main window (surface 1) and secondary window (surface 2).
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewOpenSurfaceItem(&driver.SurfaceConfig{ID: 1, Kind: driver.SurfaceWindow, Main: true, Title: "Main"}),
		driver.NewOpenSurfaceItem(&driver.SurfaceConfig{ID: 2, Kind: driver.SurfaceWindow, Title: "Second"}),
	}})
	tg.observe(1, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}}})
	tg.observe(2, &driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemCreate, ID: 1, View: driver.KindView}}})
	tg.drain()

	// Secondary (surface 2), app-own (surface 0), and main (surface 1) all reuse numeric alert ID 1.
	tg.observe(2, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 1, Title: "Second", Actions: []driver.AlertAction{{Label: "Cancel"}, {Label: "OK"}}}),
	}})
	tg.observe(0, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 1, Title: "Own", Actions: []driver.AlertAction{{Label: "Dismiss"}}}),
	}})
	tg.observe(1, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 1, Title: "Main", Actions: []driver.AlertAction{{Label: "Cancel"}, {Label: "OK"}}}),
	}})
	tg.drain()

	if len(a.Alerts()) != 3 {
		t.Fatalf("alerts = %+v, want 3", a.Alerts())
	}

	// Answering oldest routes to surface 2, then surface 0, then surface 1.
	a.answerAt(0, 0)
	// Platform echoing EventAlert for surface 2 must not remove surface 0 or surface 1's alert ID 1.
	tg.surfaceEvent(2, driver.Event{Kind: driver.EventAlert, Count: 1, Index: 0})
	tg.drain()
	if len(a.Alerts()) != 2 || a.Alerts()[0].Title != "Own" || a.Alerts()[1].Title != "Main" {
		t.Fatalf("alerts after surface 2 answer+event = %+v, want [Own Main]", a.Alerts())
	}

	a.answerAt(0, 0)
	a.answerAt(0, 1)
	wantCalls := []call{
		{surface: 2, id: 1, index: 0},
		{surface: 0, id: 1, index: 0},
		{surface: 1, id: 1, index: 1},
	}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("answer calls = %+v, want %+v", calls, wantCalls)
	}

	// Native dismissal on surface 2 removes only surface 2's alert ID 2 and preserves surface 1's alert ID 2.
	tg.observe(2, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 2, Title: "Second 2", Actions: []driver.AlertAction{{Label: "OK"}}}),
	}})
	tg.observe(1, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 2, Title: "Main 2", Actions: []driver.AlertAction{{Label: "OK"}}}),
	}})
	tg.drain()
	tg.surfaceEvent(2, driver.Event{Kind: driver.EventAlert, Count: 2, Index: -1})
	tg.drain()
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "Main 2" {
		t.Fatalf("alerts after surface 2 native dismiss = %+v, want [Main 2]", a.Alerts())
	}

	// Closing surface 2 removes only surface 2's pending alert ID 3 without touching surface 1's alert ID 2.
	tg.observe(2, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewAlertItem(&driver.AlertConfig{ID: 3, Title: "Second 3", Actions: []driver.AlertAction{{Label: "OK"}}}),
	}})
	tg.drain()
	tg.observe(2, &driver.MountBatch{Items: []driver.MountItem{
		driver.NewWindowItem(&driver.WindowCommand{Action: driver.WindowDestroy}),
	}})
	tg.drain()
	if len(a.Alerts()) != 1 || a.Alerts()[0].Title != "Main 2" {
		t.Fatalf("alerts after closing surface 2 = %+v, want [Main 2]", a.Alerts())
	}

	// Answering a surface whose native WindowSurface is gone fails cleanly rather than falling back to another window.
	delete(root.surfaces, 2)
	tb := &liveTB{}
	a.t = tb
	err := tb.try(func() {
		tg.answer(2, driver.AlertConfig{ID: 2, Title: "Gone"}, 0, nil)
	})
	if len(calls) != 3 {
		t.Fatalf("closed surface answer dispatched to another surface: %+v", calls)
	}
	if err == nil || !strings.Contains(err.Message, "surface 2 is closed") {
		t.Fatalf("closed surface failure = %+v, want surface 2 closed error", err)
	}
}

func TestTargetSettleIgnoresOngoingProgressOnlyCommits(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Text{TestID: "progress", Content: "0ms"},
			core.Text{TestID: "presses", Content: "presses=0"},
		}}
	})
	progView := a.Find("id:progress")
	pressView := a.Find("id:presses")
	tg := &target{a: a}
	a.target = tg
	defer func() { a.target = nil }()

	var animating atomic.Bool
	tg.surface = settlingSurface{
		sync:      func() {},
		animating: animating.Load,
	}

	// Stream ProgressOnly batches every 25 ms (well under quietFor = 100 ms),
	// matching a playing core.Video with ProgressInterval <= 100 ms whose
	// OnProgress updates a Text signal.
	stop := make(chan struct{})
	var ticks atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		tk := time.NewTicker(25 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				n := ticks.Add(1)
				tg.observe(0, &driver.MountBatch{
					ProgressOnly: true,
					Items: []driver.MountItem{{
						Kind: driver.ItemText,
						ID:   progView.ID,
						Text: &driver.TextContent{Text: fmt.Sprintf("%dms", n*25)},
					}},
				})
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })

	// Three consecutive button-press commits must each settle in ~quietFor
	// rather than waiting the full 5 s settleWait, while applying both the
	// press commit and the latest progress text to the model.
	for i := 1; i <= 3; i++ {
		tg.observe(0, &driver.MountBatch{
			Items: []driver.MountItem{{
				Kind: driver.ItemText,
				ID:   pressView.ID,
				Text: &driver.TextContent{Text: fmt.Sprintf("presses=%d", i)},
			}},
		})
		start := time.Now()
		tg.settle()
		took := time.Since(start)
		if !tg.quiet {
			t.Fatalf("press %d: quiet=false after %v, want quiet=true", i, took)
		}
		if took >= time.Second {
			t.Fatalf("press %d: settle took %v under 25ms ProgressOnly ticks, want << settleWait (%v)", i, took, settleWait)
		}
		if got, want := pressView.Text, fmt.Sprintf("presses=%d", i); got != want {
			t.Fatalf("press %d: presses text = %q, want %q", i, got, want)
		}
	}
	if progView.Text == "0ms" {
		t.Fatal("ProgressOnly batches were not applied to the model during settle")
	}

	// Finite animations still hold settle even while ProgressOnly batches stream.
	animating.Store(true)
	time.AfterFunc(220*time.Millisecond, func() { animating.Store(false) })
	start := time.Now()
	tg.settle()
	took := time.Since(start)
	if !tg.quiet {
		t.Fatalf("animated step: quiet=false after %v, want quiet=true", took)
	}
	if took < 220*time.Millisecond || took >= time.Second {
		t.Fatalf("animated step: settle took %v, want >=220ms and <1s", took)
	}

	// A delayed non-progress commit arriving during the quiet window still resets quiet.
	time.AfterFunc(50*time.Millisecond, func() {
		tg.observe(0, &driver.MountBatch{
			Items: []driver.MountItem{{
				Kind: driver.ItemText,
				ID:   pressView.ID,
				Text: &driver.TextContent{Text: "delayed"},
			}},
		})
	})
	start = time.Now()
	tg.settle()
	took = time.Since(start)
	if !tg.quiet || pressView.Text != "delayed" {
		t.Fatalf("delayed commit: quiet=%v text=%q after %v", tg.quiet, pressView.Text, took)
	}
	if took < 140*time.Millisecond || took >= time.Second {
		t.Fatalf("delayed commit: settle took %v, want ~150ms (50ms delay + quietFor)", took)
	}
}

// A styled text inside the view that takes the press, such as a line of an editor, is pressed at its middle.
func TestTargetPressesTheMiddleOfATextInAPressable(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "line", OnPress: func(core.PressEvent) {}, Children: []core.Node{
			core.Text{Style: core.Style{Width: core.Pt(300)}, Spans: []core.Span{{Content: "Some "}, {Content: "bold", Style: core.Style{FontWeight: 700}}, {Content: " text"}}},
		}}
	}, Size(400, 200))
	surf := &recordingSurface{}
	a.target = &target{a: a, surface: surf}
	defer func() { a.target = nil }()

	a.Press("text:Some bold text")
	if _, middle := a.Find("text:Some bold text").center(); len(surf.presses) != 1 || surf.presses[0] != middle {
		t.Errorf("presses at %v, want one at the middle %v", surf.presses, middle)
	}
}

// restingSurface reports the platform's long press once a finger has rested for delay of real time.
type restingSurface struct {
	noSurface
	delay time.Duration
	long  func()
}

func (s *restingSurface) Sync() {}

func (s *restingSurface) PressWhile(_ driver.Point, _ time.Duration, _ driver.Modifiers, during func()) error {
	timer := time.AfterFunc(s.delay, s.long)
	defer timer.Stop()
	during()
	return nil
}

// TestTargetLongPressKeepsTheClockWithTheFinger has the platform time a long press that comes well before a timer of the app's, such as a context menu's hold: the app's must not run first.
func TestTargetLongPressKeepsTheClockWithTheFinger(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "pad", OnLongPress: func(core.PressEvent) {},
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	})
	began := a.Clock.Now()
	var moved atomic.Int64
	moved.Store(-1)
	a.target = &target{a: a, surface: &restingSurface{delay: 50 * time.Millisecond, long: func() {
		moved.Store(int64(a.Clock.Now().Sub(began)))
	}}}
	defer func() { a.target = nil }()
	a.LongPress("id:pad")
	if at := time.Duration(moved.Load()); at < 0 || at > 300*time.Millisecond {
		t.Errorf("the app's clock had moved %v as the platform's long press came after 50ms", at)
	}
	if rested := a.Clock.Now().Sub(began); rested < defaultLongPress {
		t.Errorf("the app's clock moved %v over the whole press, want at least %v", rested, defaultLongPress)
	}
}

// quietSurface presses a view that hears no press-down, as a phone does: the target learns of the press as it ends.
type quietSurface struct{ noSurface }

func (quietSurface) Sync() {}

func (quietSurface) Press(_ driver.Point, hold time.Duration, _ driver.Modifiers) error {
	time.Sleep(hold)
	return nil
}

// TestTargetLongPressHoldsOnce has the app's clock catch up at once with a finger that has already lifted, rather than rest as long again.
func TestTargetLongPressHoldsOnce(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "pad", DelayLongPress: 2 * time.Second, OnLongPress: func(core.PressEvent) {},
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	})
	a.target = &target{a: a, surface: quietSurface{}}
	defer func() { a.target = nil }()
	began, start := a.Clock.Now(), time.Now()
	a.LongPress("id:pad")
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("a hold of 2.2s took %v", took)
	}
	if moved := a.Clock.Now().Sub(began); moved < 2*time.Second {
		t.Errorf("the app's clock moved %v over the press, want its whole hold", moved)
	}
}

// refusedTB keeps apart what a host's refusal reports, which leaves the test running, and what ends it.
type refusedTB struct {
	testing.TB
	reported, ended string
}

func (r *refusedTB) Helper() {}
func (r *refusedTB) Errorf(format string, args ...any) {
	r.reported = fmt.Sprintf(format, args...)
}
func (r *refusedTB) Fatalf(format string, args ...any) {
	r.ended = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// capturingSurface counts the captures and presses the platform was asked for.
type capturingSurface struct {
	noSurface
	asked atomic.Int64
}

func (*capturingSurface) Sync() {}
func (s *capturingSurface) Screenshot() ([]byte, error) {
	s.asked.Add(1)
	return []byte("blank"), nil
}
func (s *capturingSurface) Press(driver.Point, time.Duration, driver.Modifiers) error {
	s.asked.Add(1)
	return nil
}

// TestTargetRefusalEndsTheNextStep has the host refuse an operation on its own thread: the test fails there, and ends where its goroutine next asks for something, with the first operation refused (#6767).
func TestTargetRefusalEndsTheNextStep(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	for _, c := range []struct {
		name string
		next func(*App)
	}{
		{"screenshot", func(a *App) { a.Screenshot("input") }},
		{"capture", func(a *App) { a.CapturePNG() }},
		{"press", func(a *App) { a.Press("id:button") }},
		{"find", func(a *App) { a.Find("id:button") }},
		{"exists", func(a *App) { a.Exists("id:button") }},
		{"find mounted", func(a *App) { a.FindMounted("id:button") }},
		{"advance", func(a *App) { a.Advance(time.Millisecond) }},
		{"fast forward", func(a *App) { a.FastForward(time.Millisecond) }},
		{"wait", func(a *App) { a.WaitUntil(time.Minute, func() bool { return false }) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := Start(t, func(*core.Scope) core.Node {
				return core.View{TestID: "button", OnPress: func(core.PressEvent) {},
					Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}}
			}, Size(240, 200))
			surf := &capturingSurface{}
			tg := &target{a: a, surface: surf, source: surf}
			tb := &refusedTB{TB: t}
			a.t, a.target = tb, tg
			defer func() { a.t, a.target = t, nil }()

			run := func(fn func()) {
				done := make(chan struct{})
				go func() {
					defer close(done)
					fn()
				}()
				<-done
			}
			run(func() {
				tg.refuse("nsgotest: %s is unavailable with -offscreen", "ItemCreate input")
				tg.refuse("nsgotest: %s is unavailable with -offscreen", "ItemMenu")
			})
			if tb.reported == "" || tb.ended != "" {
				t.Fatalf("the refusal reported %q and ended the test with %q, want only a report", tb.reported, tb.ended)
			}
			run(func() { c.next(a) })
			if !strings.Contains(tb.ended, "ItemCreate input is unavailable with -offscreen") {
				t.Errorf("the next step ended the test with %q, want the first operation refused", tb.ended)
			}
			if n := surf.asked.Load(); n != 0 {
				t.Errorf("the platform was asked for %d captures or presses after the refusal, want none", n)
			}
		})
	}
}

// TestTargetRefusalReachesEverySurface has a step on a second window's model end the test for what the host refused, as the root target keeps it.
func TestTargetRefusalReachesEverySurface(t *testing.T) {
	if onTarget() {
		t.Skip("stands in for the platform")
	}
	root := &target{}
	tb := &refusedTB{TB: t}
	second := &App{t: tb}
	second.target = &target{a: second, owner: root, surfaceID: 7, surface: noSurface{}}
	if err := second.target.refusal(); err != nil {
		t.Fatalf("refusal before any = %v", err)
	}
	root.a = &App{t: tb}
	root.refuse("nsgotest: %s is unavailable with -offscreen", "ItemCreate input")
	if err := second.target.refusal(); err == nil || !strings.Contains(err.Error(), "ItemCreate input") {
		t.Errorf("refusal on the second surface = %v, want the operation", err)
	}
}
