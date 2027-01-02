package base_test

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// near reports whether a is b within half a point.
func near(a, b core.Points) bool { return math.Abs(float64(a-b)) < 0.5 }

func detentSheet(t *testing.T, s base.Sheet, opts ...nsgotest.Option) *nsgotest.App {
	t.Helper()
	s.Open = func() bool { return true }
	s.TestID = "sheet"
	s.BackdropStyle = core.Style{Background: core.RGBA(0, 0.3)}
	s.Children = []core.Node{core.Text{Content: "inside"}}
	opts = append([]nsgotest.Option{nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone,
		SafeArea: core.Edges{Top: 44}}), nsgotest.Size(390, 844)}, opts...)
	app := nsgotest.Start(t, func(*core.Scope) core.Node { return s }, opts...)
	app.Advance(2 * time.Second)
	return app
}

func TestSheetRestsAtItsDetents(t *testing.T) {
	var changes []base.SheetDetent
	app := detentSheet(t, base.Sheet{Detents: []base.SheetDetent{base.DetentHeight(300), base.DetentLarge},
		OnDetentChange: func(d base.SheetDetent) { changes = append(changes, d) }})
	panel := app.Find("id:sheet")
	// As tall as the room below the top safe area, standing at 300.
	if got := panel.Frame.Size.Height; got != 800 {
		t.Fatalf("panel height %v, want the largest detent's 800", got)
	}
	if got := panel.Animated.TranslateY; !near(got, 500) {
		t.Fatalf("the panel stands %v below its top, want 500 at the smallest detent", got)
	}
	// A slow drag up most of the way settles at the largest.
	app.Pan("id:sheet", core.Point{Y: -100}, core.Point{Y: -400})
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Errorf("after a drag up the panel stands %v below its top", got)
	}
	if !slices.Equal(changes, []base.SheetDetent{base.DetentLarge}) {
		t.Errorf("OnDetentChange heard %v", changes)
	}
	// A short drag down comes back to where it rests.
	app.Pan("id:sheet", core.Point{Y: 40}, core.Point{Y: 80})
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) || len(changes) != 1 {
		t.Errorf("a short drag: at %v, changes %v", got, changes)
	}
	// Without CloseOnSwipe a long drag down stops at the smallest.
	app.Pan("id:sheet", core.Point{Y: 300}, core.Point{Y: 790})
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 500) || !app.Exists("text:inside") {
		t.Errorf("a long drag down: at %v, shown %v", got, app.Exists("text:inside"))
	}
}

func TestSheetFollowsAPullPastItsTallestWithResistance(t *testing.T) {
	app := detentSheet(t, base.Sheet{Detents: []base.SheetDetent{base.DetentMedium, base.DetentLarge},
		DefaultDetent: base.DetentLarge})
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Fatalf("at the largest detent the panel stands %v below its top", got)
	}
	// Pulled 400 points up, the panel moves less than 48, and springs
	// back down once let go.
	app.Pan("id:sheet", core.Point{Y: -200}, core.Point{Y: -400})
	if got := app.Find("id:sheet").Animated.TranslateY; got > -30 || got < -48 {
		t.Errorf("pulled 400 points up the panel moved %v", got)
	}
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Errorf("let go, the panel stands %v below its top", got)
	}
}

func TestSheetFollowsItsControlledDetent(t *testing.T) {
	var detent *core.Signal[base.SheetDetent]
	keep := false
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		detent = core.NewSignal(cx, base.DetentLarge)
		return base.Sheet{Open: func() bool { return true }, TestID: "sheet",
			Detents: []base.SheetDetent{base.DetentHeight(200), base.DetentHeight(600)}, Detent: detent.Get,
			OnDetentChange: func(d base.SheetDetent) {
				if !keep {
					detent.Set(d)
				}
			}}
	}, nsgotest.Size(390, 844))
	app.Advance(time.Second)
	// A detent not among Detents is the smallest.
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 400) {
		t.Fatalf("at an unknown detent the panel stands %v below its top, want 400", got)
	}
	app.Post(func() { detent.Set(base.DetentHeight(600)) })
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Fatalf("the app's detent: the panel stands %v below its top", got)
	}
	// An app that keeps its detent brings the panel back to it.
	keep = true
	app.Pan("id:sheet", core.Point{Y: 200}, core.Point{Y: 380})
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) || detent.GetUntracked() != base.DetentHeight(600) {
		t.Errorf("a declined change: the panel stands %v below its top", got)
	}
}

func TestSheetGrabberMovesBetweenDetents(t *testing.T) {
	app := detentSheet(t, base.Sheet{Detents: []base.SheetDetent{base.DetentLarge, base.DetentMedium, base.DetentHeight(200)},
		Grabber: true, GrabberLabel: "Sheet size", GrabberStyle: core.Style{Height: core.Pt(20)},
		GrabberContent: []core.Node{core.View{TestID: "handle", Style: core.Style{Width: core.Pt(36), Height: core.Pt(5)}}}})
	grabber := app.Find("role:adjustable Sheet size")
	if grabber.Props.Orientation != core.AccessibilityVertical {
		t.Errorf("the grabber reports orientation %v, want vertical", grabber.Props.Orientation)
	}
	if panel := app.Find("id:sheet"); !app.Exists("id:handle") || grabber.Parent.ID != panel.ID || panel.Children[0].ID != grabber.ID {
		t.Fatal("the grabber is not at the top of the panel with its content")
	}
	at := func() (core.Points, float32) {
		return app.Find("id:sheet").Animated.TranslateY, app.Find("role:adjustable Sheet size").Props.Value.Now
	}
	if y, now := at(); !near(y, 600) || now != 0 {
		t.Fatalf("at first: %v below the top, value %v", y, now)
	}
	app.Press("role:adjustable Sheet size")
	app.Advance(time.Second)
	if y, now := at(); !near(y, 800-422) || now != 1 {
		t.Fatalf("after a press: %v below the top, value %v", y, now)
	}
	app.AccessibilityAction("role:adjustable Sheet size", core.ActionIncrement)
	app.Advance(time.Second)
	if y, now := at(); !near(y, 0) || now != 2 {
		t.Fatalf("after increment: %v below the top, value %v", y, now)
	}
	app.AccessibilityAction("role:adjustable Sheet size", core.ActionIncrement)
	app.Advance(time.Second)
	if y, _ := at(); !near(y, 0) {
		t.Fatalf("increment past the largest moved it to %v", y)
	}
	// After the largest, a press goes to the smallest.
	app.Press("role:adjustable Sheet size")
	app.Advance(time.Second)
	if y, now := at(); !near(y, 600) || now != 0 {
		t.Fatalf("a press at the largest: %v below the top, value %v", y, now)
	}
}

func TestSheetClosesOnASwipePastItsSmallestDetent(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, true)
		return base.Sheet{Open: open.Get, TestID: "sheet", CloseOnSwipe: true,
			Detents:      []base.SheetDetent{base.DetentHeight(300), base.DetentLarge},
			OnOpenChange: func(o bool, r base.Reason) { log = append(log, r.String()); open.Set(o) },
			Children:     []core.Node{core.Text{Content: "inside"}}}
	}, nsgotest.Size(390, 844))
	app.Advance(time.Second)
	app.Pan("id:sheet", core.Point{Y: 60}, core.Point{Y: 200})
	app.Advance(time.Second)
	if len(log) != 1 || log[0] != base.ReasonSwipe.String() || app.Exists("text:inside") {
		t.Fatalf("a swipe past the smallest detent: log %q, shown %v", log, app.Exists("text:inside"))
	}
}

func TestSheetDetentsReportWhatMadeThem(t *testing.T) {
	for _, tc := range []struct {
		name          string
		detent        base.SheetDetent
		height        core.Points
		fraction      float64
		isHeight, isF bool
	}{
		{name: "none"},
		{name: "medium", detent: base.DetentMedium},
		{name: "large", detent: base.DetentLarge},
		{name: "height", detent: base.DetentHeight(320.5), height: 320.5, isHeight: true},
		{name: "zero height", detent: base.DetentHeight(0), isHeight: true},
		{name: "fraction", detent: base.DetentFraction(0.4), fraction: 0.4, isF: true},
		{name: "fraction past the room", detent: base.DetentFraction(1.5), fraction: 1.5, isF: true},
	} {
		h, isHeight := tc.detent.Height()
		f, isF := tc.detent.Fraction()
		if h != tc.height || isHeight != tc.isHeight || f != tc.fraction || isF != tc.isF {
			t.Errorf("%s: Height() = %v, %v and Fraction() = %v, %v", tc.name, h, isHeight, f, isF)
		}
		if isHeight && base.DetentHeight(h) != tc.detent || isF && base.DetentFraction(f) != tc.detent {
			t.Errorf("%s is not the detent its value makes", tc.name)
		}
	}
}

func TestSheetIgnoresCancelsWhileItCloses(t *testing.T) {
	var open *core.Signal[bool]
	cancels := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, true)
		return base.Sheet{Open: open.Get, TestID: "sheet", OnCancel: func() { cancels++ },
			OnOpenChange: func(o bool, _ base.Reason) { open.Set(o) },
			PopupStyle:   core.Style{Height: core.Pt(300)}, Children: []core.Node{core.Text{Content: "inside"}}}
	}, nsgotest.ManualFrames())
	app.Advance(time.Second)
	app.Post(func() { open.Set(false) })
	app.Settle()
	if !app.Exists("text:inside") {
		t.Fatal("the sheet left before its motion out")
	}
	app.Press(fmt.Sprintf("view:%d", app.Find("id:sheet").Parent.Children[0].ID))
	app.Back()
	app.Key("Escape")
	if cancels != 0 || open.GetUntracked() {
		t.Fatalf("while it closes: %d cancels, open %v", cancels, open.GetUntracked())
	}
	app.Advance(time.Second)
	if app.Exists("text:inside") {
		t.Fatal("the sheet stayed")
	}
}

func TestSheetDetentsResolveAgainstItsPresentedLayer(t *testing.T) {
	// In a page sheet the layer the sheet is presented in is shorter than
	// the window, and clear of its safe area.
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Modal{Presentation: core.ModalPageSheet, Children: []core.Node{base.Sheet{Open: func() bool { return true },
			TestID: "sheet", Detents: []base.SheetDetent{base.DetentLarge, base.DetentMedium},
			Children: []core.Node{core.Text{Content: "inside"}}}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}}), nsgotest.Size(390, 844))
	app.PresentModal("text:inside", core.Size{Width: 390, Height: 700}, core.Edges{})
	app.Advance(2 * time.Second)
	if got := app.Find("id:sheet").Frame.Size.Height; got != 700 {
		t.Errorf("the largest detent is %v tall, want the presented layer's 700", got)
	}
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 350) {
		t.Errorf("at the medium detent the panel stands %v below its top, want 350", got)
	}
}

func TestSheetRestsAtItsLargestDetentWhileTheKeyboardIsUp(t *testing.T) {
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, SafeArea: core.Edges{Top: 44}}
	app := detentSheet(t, base.Sheet{Detents: []base.SheetDetent{base.DetentHeight(300), base.DetentLarge}})
	env.KeyboardHeight = 300
	app.SetEnvironment(env)
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Errorf("with the keyboard up the panel stands %v below its top", got)
	}
	env.KeyboardHeight = 0
	app.SetEnvironment(env)
	app.Advance(time.Second)
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 500) {
		t.Errorf("with the keyboard down the panel stands %v below its top", got)
	}
}

func TestSheetDetentsKeepWithinTheRoom(t *testing.T) {
	app := detentSheet(t, base.Sheet{Detents: []base.SheetDetent{base.DetentFraction(0.5), base.DetentHeight(2000)}})
	if got := app.Find("id:sheet").Frame.Size.Height; got != 800 {
		t.Errorf("a detent taller than the room is %v tall, want 800", got)
	}
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 400) {
		t.Errorf("at half the room the panel stands %v below its top, want 400", got)
	}
}

func TestSheetFinishesClosingAndReopeningWhenOpenSignalReRuns(t *testing.T) {
	var open *core.Signal[bool]
	var other *core.Signal[int]
	var events []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open, other = core.NewSignal(cx, true), core.NewSignal(cx, 0)
		return base.Sheet{
			Open:       func() bool { other.Get(); return open.Get() },
			TestID:     "sheet",
			PopupStyle: core.Style{Height: core.Pt(200)},
			OnOpen:     func() { events = append(events, "open") },
			OnClose:    func() { events = append(events, "close") },
			Children:   []core.Node{core.Text{Content: "inside"}},
		}
	}, nsgotest.Size(390, 844))
	app.Advance(time.Second)
	if !slices.Equal(events, []string{"open"}) {
		t.Fatalf("after initial open: events = %v, want [open]", events)
	}

	// Reopen mid-close, then mutate an unrelated signal read by Open.
	app.Post(func() { open.Set(false) })
	app.Advance(150 * time.Millisecond)
	app.Post(func() { open.Set(true) })
	app.Advance(50 * time.Millisecond)
	app.Post(func() { other.Set(1) })
	app.Advance(time.Second)
	if !app.Exists("id:sheet") {
		t.Fatal("reopened sheet unmounted")
	}
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Fatalf("reopened sheet stands %v below its place, want 0", got)
	}

	// Close, then mutate an unrelated signal read by Open mid-close.
	app.Post(func() { open.Set(false) })
	app.Advance(100 * time.Millisecond)
	app.Post(func() { other.Set(2) })
	app.Advance(time.Second)
	if app.Exists("id:sheet") {
		t.Fatalf("sheet stayed mounted %v below its place", app.Find("id:sheet").Animated.TranslateY)
	}
	if len(events) == 0 || events[len(events)-1] != "close" {
		t.Fatalf("OnClose did not fire after closing motion: events = %v", events)
	}
}
