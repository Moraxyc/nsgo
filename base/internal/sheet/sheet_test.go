package sheet_test

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/parts"
	"github.com/nsgo-dev/nsgo/base/internal/sheet"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func near(a, b core.Points) bool { return math.Abs(float64(a-b)) < 0.5 }

func TestMotionFinishesClosingWhenOpenReadsAnotherSignal(t *testing.T) {
	var open *core.Signal[bool]
	var other *core.Signal[int]
	var motion *sheet.Motion
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open, other = core.NewSignal(cx, true), core.NewSignal(cx, 0)
		motion = sheet.NewMotion(cx, func() bool {
			other.Get()
			return open.Get()
		}, core.PlaceBottom)
		return sheet.Layer{
			Motion:  motion,
			Side:    core.PlaceBottom,
			Panel:   parts.Of("", core.Style{Height: core.Pt(200)}, nil),
			TestID:  "sheet",
			Content: []core.Node{core.Text{Content: "inside"}},
		}.Node()
	}, nsgotest.Size(390, 844))
	app.Advance(time.Second)
	if !app.Exists("id:sheet") {
		t.Fatal("sheet did not mount")
	}

	app.Post(func() { open.Set(false) })
	app.Advance(100 * time.Millisecond) // halfway through 200 ms exit motion
	app.Post(func() { other.Set(1) })   // Open still returns false
	app.Advance(time.Second)

	if app.Exists("id:sheet") {
		t.Fatalf("sheet stayed mounted %v below its place after Open re-ran during close",
			app.Find("id:sheet").Animated.TranslateY)
	}
	if motion.Shown() || motion.There() {
		t.Fatalf("motion still active after close: shown=%v there=%v", motion.Shown(), motion.There())
	}
}

func TestMotionFinishesReopeningWhenOpenReadsAnotherSignal(t *testing.T) {
	var open *core.Signal[bool]
	var other *core.Signal[int]
	var motion *sheet.Motion
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open, other = core.NewSignal(cx, true), core.NewSignal(cx, 0)
		motion = sheet.NewMotion(cx, func() bool {
			other.Get()
			return open.Get()
		}, core.PlaceBottom)
		return sheet.Layer{
			Motion:  motion,
			Side:    core.PlaceBottom,
			Panel:   parts.Of("", core.Style{Height: core.Pt(200)}, nil),
			TestID:  "sheet",
			Content: []core.Node{core.Text{Content: "inside"}},
		}.Node()
	}, nsgotest.Size(390, 844))
	app.Advance(time.Second)

	app.Post(func() { open.Set(false) })
	app.Advance(150 * time.Millisecond) // part way through exit motion
	app.Post(func() { open.Set(true) }) // reopen while closing
	app.Advance(50 * time.Millisecond)  // part way back in
	app.Post(func() { other.Set(1) })   // Open still returns true
	app.Advance(time.Second)

	if !app.Exists("id:sheet") {
		t.Fatal("reopened sheet unmounted")
	}
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Fatalf("reopened sheet stalled %v below its place, want 0", got)
	}
	if !motion.There() {
		t.Fatal("reopened sheet did not settle")
	}
}

func TestMotionRapidTogglesAndDisposal(t *testing.T) {
	var mounted *core.Signal[bool]
	var open *core.Signal[bool]
	var other *core.Signal[int]
	var motion *sheet.Motion
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		mounted = core.NewSignal(cx, true)
		open = core.NewSignal(cx, false)
		other = core.NewSignal(cx, 0)
		return core.Show{When: mounted.Get, Then: func(cx *core.Scope) core.Node {
			motion = sheet.NewMotion(cx, func() bool {
				other.Get()
				return open.Get()
			}, core.PlaceBottom)
			return sheet.Layer{
				Motion:  motion,
				Side:    core.PlaceBottom,
				Panel:   parts.Of("", core.Style{Height: core.Pt(200)}, nil),
				TestID:  "sheet",
				Content: []core.Node{core.Text{Content: "inside"}},
			}.Node()
		}}
	}, nsgotest.Size(390, 844))

	// Rapid open -> close -> open -> close -> open with unrelated signal churn.
	app.Post(func() { open.Set(true) })
	app.Advance(40 * time.Millisecond)
	app.Post(func() { other.Set(1) })
	app.Post(func() { open.Set(false) })
	app.Advance(40 * time.Millisecond)
	app.Post(func() { other.Set(2) })
	app.Post(func() { open.Set(true) })
	app.Advance(40 * time.Millisecond)
	app.Post(func() { other.Set(3) })
	app.Post(func() { open.Set(false) })
	app.Advance(40 * time.Millisecond)
	app.Post(func() { open.Set(true) })
	app.Advance(time.Second)

	if !app.Exists("id:sheet") {
		t.Fatal("sheet missing after rapid toggles ending open")
	}
	if got := app.Find("id:sheet").Animated.TranslateY; !near(got, 0) {
		t.Fatalf("sheet at %v after rapid toggles ending open, want 0", got)
	}
	if !motion.There() {
		t.Fatal("sheet did not settle after rapid toggles ending open")
	}

	// Rapid close -> open -> close ending closed.
	app.Post(func() { open.Set(false) })
	app.Advance(50 * time.Millisecond)
	app.Post(func() { open.Set(true) })
	app.Advance(50 * time.Millisecond)
	app.Post(func() { open.Set(false) })
	app.Advance(50 * time.Millisecond)
	app.Post(func() { other.Set(4) })
	app.Advance(time.Second)

	if app.Exists("id:sheet") || motion.Shown() || motion.There() {
		t.Fatalf("sheet stayed after rapid toggles ending closed: exists=%v shown=%v there=%v",
			app.Exists("id:sheet"), motion.Shown(), motion.There())
	}

	// Dispose the owning scope mid-close: must clean up without panicking or firing callbacks.
	app.Post(func() { open.Set(true) })
	app.Advance(time.Second)
	app.Post(func() { open.Set(false) })
	app.Advance(80 * time.Millisecond)
	app.Post(func() { mounted.Set(false) })
	app.Advance(time.Second)
	if app.Exists("id:sheet") {
		t.Fatal("sheet remained mounted after owning scope disposal")
	}
}
