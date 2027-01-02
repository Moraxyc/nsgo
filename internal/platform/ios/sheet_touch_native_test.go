//go:build ios && !tvos && nsgotest

package ios_test

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/editor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSheetResponderReceivesTouchesAndBlocksDismiss(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var (
		mu              sync.Mutex
		opened          atomic.Bool
		starts          int
		moves           int
		releases        int
		dismissed       bool
		dismissReason   base.Reason
		lastLocal       core.Point
		lastPage        core.Point
		modalBlockedMid bool
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{
				base.Dialog{
					DefaultOpen:  true,
					Presentation: core.ModalPageSheet,
					PopupStyle:   core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(24)},
					OnOpen:       func() { opened.Store(true) },
					OnOpenChange: func(open bool, reason base.Reason) {
						if !open {
							mu.Lock()
							dismissed = true
							dismissReason = reason
							mu.Unlock()
						}
					},
					Children: []core.Node{
						core.View{
							TestID: "sheet-header",
							Style:  core.Style{Height: core.Pt(80), Background: core.RGB(0xeeeeee)},
						},
						core.Scroll{
							Style: core.Style{FlexGrow: 1},
							Children: []core.Node{
								core.View{
									TestID: "pad",
									Style:  core.Style{Height: core.Pt(260), Background: core.RGB(0x2266cc)},
									Responder: &core.Responder{
										Claims: []core.TouchClaim{{}},
										Keep:   true,
										OnStart: func(ev core.ResponderEvent) {
											mu.Lock()
											starts++
											lastLocal = ev.Position
											lastPage = ev.PagePosition
											mu.Unlock()
										},
										OnMove: func(ev core.ResponderEvent) {
											mu.Lock()
											moves++
											lastLocal = ev.Position
											lastPage = ev.PagePosition
											mu.Unlock()
										},
										OnRelease: func(core.ResponderEvent) {
											mu.Lock()
											releases++
											mu.Unlock()
										},
									},
								},
								core.View{Style: core.Style{Height: core.Pt(1200)}},
							},
						},
					},
				},
			},
		}
	})

	app.WaitUntil(wait, func() bool {
		return opened.Load() && ios.SheetStateForTest().Presented
	})
	app.WaitFor("id:pad", wait)
	app.Settle()

	pad := app.Find("id:pad")
	padBounds := pad.Bounds()
	startLocal := driver.Point{X: padBounds.Size.Width / 2, Y: 40}
	startWin, ok := ios.WindowPointForTest(pad.ID, startLocal)
	if !ok {
		t.Fatal("pad has no window coordinates")
	}

	initialOriginY := ios.SheetStateForTest().OriginY
	var maxShiftY float64

	stopPoll := make(chan struct{})
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		for {
			select {
			case <-stopPoll:
				return
			default:
				cur := ios.SheetStateForTest()
				mu.Lock()
				if cur.ModalInPresentation {
					modalBlockedMid = true
				}
				if cur.Presented && cur.OriginY-initialOriginY > maxShiftY {
					maxShiftY = cur.OriginY - initialOriginY
				}
				mu.Unlock()
				time.Sleep(8 * time.Millisecond)
			}
		}
	}()

	endWin := driver.Point{X: startWin.X + 20, Y: startWin.Y + 420}
	if err := ios.NativeSwipeWindowForTest(startWin, endWin); err != nil {
		close(stopPoll)
		<-pollDone
		t.Fatal(err)
	}
	close(stopPoll)
	<-pollDone
	app.Settle()
	time.Sleep(250 * time.Millisecond)
	app.Settle()

	mu.Lock()
	gotStarts, gotMoves, gotReleases := starts, moves, releases
	gotLocal, gotPage := lastLocal, lastPage
	gotDismissed := dismissed
	gotBlockedMid := modalBlockedMid
	gotShiftY := maxShiftY
	mu.Unlock()
	t.Logf("responder drag: starts=%d moves=%d releases=%d blockedMid=%v maxSheetShiftY=%.1f page=%v local=%v",
		gotStarts, gotMoves, gotReleases, gotBlockedMid, gotShiftY, gotPage, gotLocal)

	st := ios.SheetStateForTest()
	if gotStarts == 0 || gotMoves == 0 || gotReleases == 0 {
		t.Fatalf("sheet responder did not receive full touch drag: starts=%d moves=%d releases=%d (sheet presented=%v dismissed=%v)",
			gotStarts, gotMoves, gotReleases, st.Presented, gotDismissed)
	}
	if !gotBlockedMid {
		t.Errorf("isModalInPresentation was never true during responder drag inside pageSheet")
	}
	if gotShiftY > 1 {
		t.Errorf("pageSheet shifted %.1fpt during blocked responder drag, want <= 1pt", gotShiftY)
	}
	if !st.Presented || gotDismissed {
		t.Fatalf("downward responder drag dismissed the pageSheet: presented=%v dismissed=%v", st.Presented, gotDismissed)
	}
	if st.ModalInPresentation {
		t.Errorf("isModalInPresentation remained true after responder released")
	}
	dx := float64(gotPage.X - (padBounds.Origin.X + gotLocal.X))
	dy := float64(gotPage.Y - (padBounds.Origin.Y + gotLocal.Y))
	if dx < -4 || dx > 4 || dy < -4 || dy > 4 {
		t.Errorf("modal PagePosition mismatch: page=%v local=%v padOrigin=%v (delta=%.1f,%.1f)",
			gotPage, gotLocal, padBounds.Origin, dx, dy)
	}

	// After the responder releases, swiping downward on a non-responder area of
	// the sheet must still allow UIKit pull-to-dismiss cleanly.
	header := app.Find("id:sheet-header")
	hb := header.Bounds()
	headerStart, ok := ios.WindowPointForTest(header.ID, driver.Point{X: hb.Size.Width / 2, Y: hb.Size.Height / 2})
	if !ok {
		t.Fatal("sheet-header has no window coordinates")
	}
	if err := ios.NativeSwipeWindowForTest(headerStart, driver.Point{X: headerStart.X, Y: headerStart.Y + 420}); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(wait, func() bool {
		mu.Lock()
		d, r := dismissed, dismissReason
		mu.Unlock()
		return d && r == base.ReasonSwipe && !ios.SheetStateForTest().Presented
	})
}

func TestSheetEditorTouchSelectionHandleDragsWithoutDismiss(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var (
		ref       editor.Ref
		opened    atomic.Bool
		mu        sync.Mutex
		dismissed bool
	)
	text := "alpha beta gamma delta\nsecond line of code here\nthird line of code here\nfourth line of code here\nfifth line of code here\n"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{
				base.Dialog{
					DefaultOpen:  true,
					Presentation: core.ModalPageSheet,
					PopupStyle:   core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(20)},
					OnOpen:       func() { opened.Store(true) },
					OnOpenChange: func(open bool, _ base.Reason) {
						if !open {
							mu.Lock()
							dismissed = true
							mu.Unlock()
						}
					},
					Children: []core.Node{
						editor.Editor{
							Ref:           &ref,
							DefaultValue:  text,
							ReadOnly:      true,
							NoLineNumbers: true,
							Style:         core.Style{FlexGrow: 1, FontSize: 20},
						},
					},
				},
			},
		}
	})

	onGraph := func(fn func()) {
		t.Helper()
		done := make(chan struct{})
		app.Post(func() {
			defer close(done)
			fn()
		})
		app.Settle()
		select {
		case <-done:
		case <-time.After(wait):
			t.Fatal("app goroutine did not run")
		}
	}
	primarySelection := func() editor.Selection {
		var s editor.Selection
		onGraph(func() {
			if sels := ref.Selections(); len(sels) > 0 {
				s = sels[len(sels)-1]
			}
		})
		return s
	}

	app.WaitUntil(wait, func() bool {
		return opened.Load() && ios.SheetStateForTest().Presented
	})
	app.WaitFor("id:editor-text", wait)
	app.Settle()

	edView := app.Find("id:editor-text")
	wordWin, ok := ios.WindowPointForTest(edView.ID, driver.Point{X: 90, Y: 14})
	if !ok {
		t.Fatal("editor-text has no window coordinates")
	}
	if err := ios.NativePressWindowForTest(wordWin, 750*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("id:selection-handle-start", wait)
	app.WaitFor("id:selection-handle-end", wait)
	app.Settle()

	initial := primarySelection()
	if initial.Anchor == initial.Head {
		t.Fatalf("long press inside pageSheet editor produced empty selection: %+v", initial)
	}

	handle := app.Find("id:selection-handle-end")
	hb := handle.Bounds()
	handleWin, ok := ios.WindowPointForTest(handle.ID, driver.Point{X: hb.Size.Width / 2, Y: hb.Size.Height - 6})
	if !ok {
		t.Fatal("selection-handle-end has no window coordinates")
	}

	initialOriginY := ios.SheetStateForTest().OriginY
	var maxShiftY float64
	stopPoll := make(chan struct{})
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		for {
			select {
			case <-stopPoll:
				return
			default:
				cur := ios.SheetStateForTest()
				mu.Lock()
				if cur.Presented && cur.OriginY-initialOriginY > maxShiftY {
					maxShiftY = cur.OriginY - initialOriginY
				}
				mu.Unlock()
				time.Sleep(8 * time.Millisecond)
			}
		}
	}()

	// Drag the end handle downward across multiple lines.
	targetWin := driver.Point{X: handleWin.X + 40, Y: handleWin.Y + 140}
	if err := ios.NativeDragWindowForTest([]driver.Point{handleWin, targetWin}, 0); err != nil {
		close(stopPoll)
		<-pollDone
		t.Fatal(err)
	}
	close(stopPoll)
	<-pollDone
	app.Settle()
	time.Sleep(250 * time.Millisecond)
	app.Settle()

	after := primarySelection()
	st := ios.SheetStateForTest()
	mu.Lock()
	gotDismissed := dismissed
	gotShiftY := maxShiftY
	mu.Unlock()

	if !st.Presented || gotDismissed {
		t.Fatalf("dragging editor selection handle dismissed the pageSheet: presented=%v dismissed=%v", st.Presented, gotDismissed)
	}
	if gotShiftY > 1 {
		t.Errorf("pageSheet shifted %.1fpt while dragging editor selection handle, want <= 1pt", gotShiftY)
	}
	if after.Head.Line <= initial.Head.Line {
		t.Fatalf("dragging selection-handle-end downward did not extend selection across lines: initial=%+v after=%+v", initial, after)
	}
	if st.ModalInPresentation {
		t.Errorf("isModalInPresentation remained true after selection handle drag ended")
	}
}

func TestSheetEditorLongPressSweepAndHandleInversion(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var (
		ref       editor.Ref
		opened    atomic.Bool
		mu        sync.Mutex
		dismissed bool
	)
	lines := []string{
		"line 01 alpha beta gamma delta",
		"line 02 alpha beta gamma delta",
		"line 03 alpha beta gamma delta",
		"line 04 alpha beta gamma delta",
		"line 05 alpha beta gamma delta",
		"line 06 alpha beta gamma delta",
		"line 07 alpha beta gamma delta",
		"line 08 alpha beta gamma delta",
		"line 09 alpha beta gamma delta",
		"line 10 alpha beta gamma delta",
		"line 11 alpha beta gamma delta",
		"line 12 alpha beta gamma delta",
		"line 13 alpha beta gamma delta",
		"line 14 alpha beta gamma delta",
		"line 15 alpha beta gamma delta",
		"line 16 alpha beta gamma delta",
		"line 17 alpha beta gamma delta",
		"line 18 alpha beta gamma delta",
		"line 19 alpha beta gamma delta",
		"line 20 alpha beta gamma delta",
		"line 21 alpha beta gamma delta",
		"line 22 alpha beta gamma delta",
		"line 23 alpha beta gamma delta",
		"line 24 alpha beta gamma delta",
		"line 25 alpha beta gamma delta",
		"line 26 alpha beta gamma delta",
		"line 27 alpha beta gamma delta",
		"line 28 alpha beta gamma delta",
		"line 29 alpha beta gamma delta",
		"line 30 alpha beta gamma delta",
	}
	text := ""
	for _, l := range lines {
		text += l + "\n"
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{
				base.Dialog{
					DefaultOpen:  true,
					Presentation: core.ModalPageSheet,
					PopupStyle:   core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(20)},
					OnOpen:       func() { opened.Store(true) },
					OnOpenChange: func(open bool, _ base.Reason) {
						if !open {
							mu.Lock()
							dismissed = true
							mu.Unlock()
						}
					},
					Children: []core.Node{
						editor.Editor{
							Ref:           &ref,
							DefaultValue:  text,
							ReadOnly:      true,
							NoLineNumbers: true,
							Style:         core.Style{FlexGrow: 1, FontSize: 20},
						},
					},
				},
			},
		}
	})

	onGraph := func(fn func()) {
		t.Helper()
		done := make(chan struct{})
		app.Post(func() {
			defer close(done)
			fn()
		})
		app.Settle()
		select {
		case <-done:
		case <-time.After(wait):
			t.Fatal("app goroutine did not run")
		}
	}
	orderedSelection := func() (editor.Position, editor.Position) {
		var s editor.Selection
		onGraph(func() {
			if sels := ref.Selections(); len(sels) > 0 {
				s = sels[len(sels)-1]
			}
		})
		a, b := s.Anchor, s.Head
		if b.Line < a.Line || (b.Line == a.Line && b.Column < a.Column) {
			return b, a
		}
		return a, b
	}

	app.WaitUntil(wait, func() bool {
		return opened.Load() && ios.SheetStateForTest().Presented
	})
	app.WaitFor("id:editor-text", wait)
	app.Settle()

	// 1. Long-press on line 06 (~Y=150) WITHOUT lifting, then drag downward +140pt.
	// Must sweep across multiple lines without UIScrollView stealing the drag or pageSheet shifting.
	edView := app.Find("id:editor-text")
	sweepStartWin, ok := ios.WindowPointForTest(edView.ID, driver.Point{X: 110, Y: 150})
	if !ok {
		t.Fatal("editor-text has no window coordinates")
	}

	initialOriginY := ios.SheetStateForTest().OriginY
	var maxShiftY float64
	stopPoll := make(chan struct{})
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		for {
			select {
			case <-stopPoll:
				return
			default:
				cur := ios.SheetStateForTest()
				mu.Lock()
				if cur.Presented && cur.OriginY-initialOriginY > maxShiftY {
					maxShiftY = cur.OriginY - initialOriginY
				}
				mu.Unlock()
				time.Sleep(8 * time.Millisecond)
			}
		}
	}()

	sweepEndWin := driver.Point{X: sweepStartWin.X + 20, Y: sweepStartWin.Y + 140}
	if err := ios.NativeDragWindowForTest([]driver.Point{sweepStartWin, sweepEndWin}, 750*time.Millisecond); err != nil {
		close(stopPoll)
		<-pollDone
		t.Fatal(err)
	}
	close(stopPoll)
	<-pollDone
	app.WaitFor("id:selection-handle-start", wait)
	app.WaitFor("id:selection-handle-end", wait)
	app.Settle()

	sweepFrom, sweepTo := orderedSelection()
	st := ios.SheetStateForTest()
	mu.Lock()
	gotDismissed := dismissed
	gotShiftY := maxShiftY
	mu.Unlock()
	t.Logf("long-press sweep: from=%+v to=%+v maxSheetShiftY=%.1f presented=%v modalInPres=%v",
		sweepFrom, sweepTo, gotShiftY, st.Presented, st.ModalInPresentation)
	if !st.Presented || gotDismissed {
		t.Fatalf("long-press sweep dismissed pageSheet: presented=%v dismissed=%v", st.Presented, gotDismissed)
	}
	if gotShiftY > 1 {
		t.Errorf("pageSheet shifted %.1fpt during long-press sweep, want <= 1pt", gotShiftY)
	}
	if sweepTo.Line-sweepFrom.Line < 3 {
		t.Fatalf("long-press without lifting + downward drag did not sweep across multiple lines: from=%+v to=%+v", sweepFrom, sweepTo)
	}
	if st.ModalInPresentation {
		t.Errorf("isModalInPresentation remained true after long-press sweep ended")
	}

	// 2. Drag selection-handle-end UPWARD past sweepFrom -> selection must invert
	// with sweepFrom pinned as the new end (not pushing sweepFrom upward).
	endHandle := app.Find("id:selection-handle-end")
	eb := endHandle.Bounds()
	endWin, ok := ios.WindowPointForTest(endHandle.ID, driver.Point{X: eb.Size.Width / 2, Y: eb.Size.Height - 6})
	if !ok {
		t.Fatal("selection-handle-end has no window coordinates")
	}
	upTargetWin := driver.Point{X: sweepStartWin.X, Y: sweepStartWin.Y - 100}
	if err := ios.NativeDragWindowForTest([]driver.Point{endWin, upTargetWin}, 0); err != nil {
		t.Fatal(err)
	}
	app.Settle()

	invFrom, invTo := orderedSelection()
	t.Logf("upward handle inversion: origStart=%+v gotFrom=%+v gotTo=%+v", sweepFrom, invFrom, invTo)
	if invTo != sweepFrom {
		t.Fatalf("dragging end handle above start pushed the anchor: want newEnd=%+v, got from=%+v to=%+v",
			sweepFrom, invFrom, invTo)
	}
	if invFrom.Line >= sweepFrom.Line-1 {
		t.Fatalf("dragging end handle above start did not extend inverted selection upward: from=%+v to=%+v", invFrom, invTo)
	}

	// 3. Drag selection-handle-start DOWNWARD past invTo -> selection must invert
	// back downward with invTo pinned as the new start.
	startHandle := app.Find("id:selection-handle-start")
	sb := startHandle.Bounds()
	startWin, ok := ios.WindowPointForTest(startHandle.ID, driver.Point{X: sb.Size.Width / 2, Y: 6})
	if !ok {
		t.Fatal("selection-handle-start has no window coordinates")
	}
	downTargetWin := driver.Point{X: sweepStartWin.X, Y: sweepStartWin.Y + 130}
	if err := ios.NativeDragWindowForTest([]driver.Point{startWin, downTargetWin}, 0); err != nil {
		t.Fatal(err)
	}
	app.Settle()

	downFrom, downTo := orderedSelection()
	t.Logf("downward handle inversion: origEnd=%+v gotFrom=%+v gotTo=%+v", invTo, downFrom, downTo)
	if downFrom != invTo {
		t.Fatalf("dragging start handle below end pushed the anchor: want newStart=%+v, got from=%+v to=%+v",
			invTo, downFrom, downTo)
	}
	if downTo.Line <= invTo.Line+1 {
		t.Fatalf("dragging start handle below end did not extend inverted selection downward: from=%+v to=%+v", downFrom, downTo)
	}
	if ios.SheetStateForTest().ModalInPresentation {
		t.Errorf("isModalInPresentation remained true after handle inversion drag ended")
	}
}

func TestSheetResponderPreservesNoCloseOnSwipe(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var opened atomic.Bool
	var moves atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{
				base.Dialog{
					DefaultOpen:    true,
					Presentation:   core.ModalPageSheet,
					NoCloseOnSwipe: true,
					PopupStyle:     core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(24)},
					OnOpen:         func() { opened.Store(true) },
					Children: []core.Node{
						core.View{
							TestID: "locked-pad",
							Style:  core.Style{Height: core.Pt(200), Background: core.RGB(0x2266cc)},
							Responder: &core.Responder{
								Claims: []core.TouchClaim{{}},
								Keep:   true,
								OnMove: func(core.ResponderEvent) { moves.Add(1) },
							},
						},
					},
				},
			},
		}
	})
	app.WaitUntil(wait, func() bool { return opened.Load() && ios.SheetStateForTest().Presented })
	app.WaitFor("id:locked-pad", wait)
	app.Settle()

	pad := app.Find("id:locked-pad")
	pb := pad.Bounds()
	startWin, ok := ios.WindowPointForTest(pad.ID, driver.Point{X: pb.Size.Width / 2, Y: pb.Size.Height / 2})
	if !ok {
		t.Fatal("locked-pad has no window coordinates")
	}
	if err := ios.NativeDragWindowForTest([]driver.Point{startWin, {X: startWin.X, Y: startWin.Y + 120}}, 0); err != nil {
		t.Fatal(err)
	}
	app.Settle()

	if moves.Load() == 0 {
		t.Fatal("responder inside NoCloseOnSwipe sheet received no moves")
	}
	st := ios.SheetStateForTest()
	if !st.Presented {
		t.Fatal("NoCloseOnSwipe sheet unexpectedly dismissed")
	}
	if !st.ModalInPresentation {
		t.Fatal("NoCloseOnSwipe sheet lost isModalInPresentation=true after responder release")
	}
}

func TestSheetResponderUnmountMidDragRestoresSwipe(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var (
		opened    atomic.Bool
		dismissed atomic.Bool
		showPad   *core.Signal[bool]
	)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		showPad = core.NewSignal(cx, true)
		return core.View{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{
				base.Dialog{
					DefaultOpen:  true,
					Presentation: core.ModalPageSheet,
					PopupStyle:   core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(24)},
					OnOpen:       func() { opened.Store(true) },
					OnOpenChange: func(open bool, reason base.Reason) {
						if !open && reason == base.ReasonSwipe {
							dismissed.Store(true)
						}
					},
					Children: []core.Node{
						core.View{
							TestID: "unmount-header",
							Style:  core.Style{Height: core.Pt(80), Background: core.RGB(0xeeeeee)},
						},
						core.Show{
							When: showPad.Get,
							Then: func(*core.Scope) core.Node {
								return core.View{
									TestID: "ephemeral-pad",
									Style:  core.Style{Height: core.Pt(200), Background: core.RGB(0xcc4422)},
									Responder: &core.Responder{
										Claims: []core.TouchClaim{{}},
										Keep:   true,
										OnMove: func(core.ResponderEvent) { showPad.Set(false) },
									},
								}
							},
						},
					},
				},
			},
		}
	})
	app.WaitUntil(wait, func() bool { return opened.Load() && ios.SheetStateForTest().Presented })
	app.WaitFor("id:ephemeral-pad", wait)
	app.Settle()

	pad := app.Find("id:ephemeral-pad")
	pb := pad.Bounds()
	startWin, ok := ios.WindowPointForTest(pad.ID, driver.Point{X: pb.Size.Width / 2, Y: pb.Size.Height / 2})
	if !ok {
		t.Fatal("ephemeral-pad has no window coordinates")
	}
	if err := ios.NativeDragWindowForTest([]driver.Point{startWin, {X: startWin.X, Y: startWin.Y + 120}}, 0); err != nil {
		t.Fatal(err)
	}
	app.Settle()

	st := ios.SheetStateForTest()
	if !st.Presented || dismissed.Load() {
		t.Fatalf("sheet dismissed unexpectedly on mid-drag unmount: presented=%v dismissed=%v", st.Presented, dismissed.Load())
	}
	if st.ModalInPresentation {
		t.Fatal("isModalInPresentation remained true after responder unmounted mid-drag")
	}

	// Confirm swipe-to-dismiss works again after mid-drag unmount cleanup.
	header := app.Find("id:unmount-header")
	hb := header.Bounds()
	headerStart, ok := ios.WindowPointForTest(header.ID, driver.Point{X: hb.Size.Width / 2, Y: hb.Size.Height / 2})
	if !ok {
		t.Fatal("unmount-header has no window coordinates")
	}
	if err := ios.NativeSwipeWindowForTest(headerStart, driver.Point{X: headerStart.X, Y: headerStart.Y + 420}); err != nil {
		t.Fatal(err)
	}
	app.WaitUntil(wait, func() bool { return dismissed.Load() && !ios.SheetStateForTest().Presented })
}

// iOS 18 shrinks the app behind a page sheet, which the sheet does not follow: a press lands on the view it names all the same.
func TestPressReachesASheetsButtons(t *testing.T) {
	var pressed []string
	button := func(id string) core.Node {
		return base.Button{TestID: id, Label: id, Style: core.Style{Width: core.Pt(44), Height: core.Pt(44)},
			OnPress: func(core.PressEvent) { pressed = append(pressed, id) }}
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Modal{Presentation: core.ModalPageSheet, Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(40), JustifyContent: core.JustifySpaceBetween}, Children: []core.Node{button("top"), button("bottom")}},
		}}
	})
	app.Press("id:top")
	app.Press("id:bottom")
	var got []string
	app.Post(func() { got = slices.Clone(pressed) })
	app.Settle()
	if want := []string{"top", "bottom"}; !slices.Equal(got, want) {
		t.Errorf("pressed %v, want %v", got, want)
	}
}

// Touching a responder inside a scroll view that owns an NsgoContainer clip
// holder (such as one with a border) must not send UIScrollView selectors to
// NsgoContainer.
func TestTouchInsideScrollWithBorderContainer(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("a TV has no touch")
	}
	const wait = 10 * time.Second
	var starts, moves, releases atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Scroll{
			TestID: "bordered-scroll",
			Style: core.Style{
				FlexGrow:    1,
				Overflow:    core.Hidden,
				Borders:     core.Edges{Top: 1},
				BorderColor: core.RGB(0xcccccc),
			},
			Children: []core.Node{
				core.View{
					TestID: "touch-pad",
					Style:  core.Style{Height: core.Pt(260), Background: core.RGB(0x2266cc)},
					Responder: &core.Responder{
						Claims:    []core.TouchClaim{{}},
						Keep:      true,
						OnStart:   func(core.ResponderEvent) { starts.Add(1) },
						OnMove:    func(core.ResponderEvent) { moves.Add(1) },
						OnRelease: func(core.ResponderEvent) { releases.Add(1) },
					},
				},
				core.View{Style: core.Style{Height: core.Pt(1200)}},
			},
		}
	})
	app.WaitFor("id:bordered-scroll", wait)
	app.WaitFor("id:touch-pad", wait)
	app.Settle()

	scrollNode := app.Find("id:bordered-scroll")
	if !ios.ViewHasContainerForTest(scrollNode.ID) {
		t.Fatal("bordered-scroll did not allocate an NsgoContainer clip holder")
	}

	pad := app.Find("id:touch-pad")
	pb := pad.Bounds()
	startWin, ok := ios.WindowPointForTest(pad.ID, driver.Point{X: pb.Size.Width / 2, Y: pb.Size.Height / 2})
	if !ok {
		t.Fatal("touch-pad has no window coordinates")
	}
	if err := ios.NativeDragWindowForTest([]driver.Point{startWin, {X: startWin.X + 40, Y: startWin.Y + 80}}, 0); err != nil {
		t.Fatal(err)
	}
	app.Settle()

	if starts.Load() == 0 || moves.Load() == 0 || releases.Load() == 0 {
		t.Fatalf("touch-pad inside bordered scroll missed touch lifecycle: starts=%d moves=%d releases=%d",
			starts.Load(), moves.Load(), releases.Load())
	}
}
