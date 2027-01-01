package nsgotest

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTouchAssignsDistinctIDsAndReportsActiveFingers(t *testing.T) {
	type touchLog struct {
		phase   core.TouchPhase
		touches []core.Touch
	}
	var events []touchLog
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID: "pad",
			Style:  core.Style{Width: core.Pt(200), Height: core.Pt(120)},
			OnTouch: func(e core.TouchEvent) {
				touches := make([]core.Touch, len(e.Touches))
				copy(touches, e.Touches)
				events = append(events, touchLog{phase: e.Phase, touches: touches})
			},
		}
	})

	check := func(wantPhase core.TouchPhase, want []core.Touch) {
		t.Helper()
		if len(events) == 0 {
			t.Fatalf("no touch event recorded; want phase %v", wantPhase)
		}
		got := events[len(events)-1]
		if got.phase != wantPhase {
			t.Fatalf("phase = %v, want %v", got.phase, wantPhase)
		}
		if len(got.touches) != len(want) {
			t.Fatalf("len(Touches) = %d (%+v), want %d (%+v)", len(got.touches), got.touches, len(want), want)
		}
		for i := range want {
			if got.touches[i].ID != want[i].ID ||
				got.touches[i].Position != want[i].Position ||
				got.touches[i].Changed != want[i].Changed {
				t.Fatalf("Touches[%d] = %+v, want %+v (all: %+v)", i, got.touches[i], want[i], got.touches)
			}
		}
	}

	p1 := core.Point{X: 20, Y: 30}
	p2 := core.Point{X: 120, Y: 40}
	f1 := app.Touch("id:pad", p1)
	if f1.ID() != 1 {
		t.Fatalf("f1.ID() = %d, want 1", f1.ID())
	}
	check(core.TouchStart, []core.Touch{
		{ID: 1, Position: p1, Changed: true},
	})

	f2 := app.Touch("id:pad", p2)
	if f2.ID() != 2 {
		t.Fatalf("f2.ID() = %d, want 2", f2.ID())
	}
	check(core.TouchStart, []core.Touch{
		{ID: 1, Position: p1, Changed: false},
		{ID: 2, Position: p2, Changed: true},
	})

	p1b := core.Point{X: 25, Y: 35}
	f1.Move(p1b)
	check(core.TouchMove, []core.Touch{
		{ID: 1, Position: p1b, Changed: true},
		{ID: 2, Position: p2, Changed: false},
	})

	p2b := core.Point{X: 130, Y: 50}
	f2.Move(p2b)
	check(core.TouchMove, []core.Touch{
		{ID: 1, Position: p1b, Changed: false},
		{ID: 2, Position: p2b, Changed: true},
	})

	// Lifting f1 reports both fingers with only f1 changed, and leaves f2 down.
	f1.Lift()
	check(core.TouchEnd, []core.Touch{
		{ID: 1, Position: p1b, Changed: true},
		{ID: 2, Position: p2b, Changed: false},
	})

	p2c := core.Point{X: 140, Y: 60}
	f2.Move(p2c)
	check(core.TouchMove, []core.Touch{
		{ID: 2, Position: p2c, Changed: true},
	})

	f2.Lift()
	check(core.TouchEnd, []core.Touch{
		{ID: 2, Position: p2c, Changed: true},
	})

	// Subsequent touches continue incrementing rather than reusing lifted IDs.
	p3 := core.Point{X: 10, Y: 10}
	f3 := app.Touch("id:pad", p3)
	if f3.ID() != 3 {
		t.Fatalf("f3.ID() = %d, want 3", f3.ID())
	}
	check(core.TouchStart, []core.Touch{
		{ID: 3, Position: p3, Changed: true},
	})
	f3.Cancel()
	check(core.TouchCancel, []core.Touch{
		{ID: 3, Position: p3, Changed: true},
	})
}

func TestTouchMultiViewAndCancelPreservesOtherFinger(t *testing.T) {
	var dpadEvents, jumpEvents []core.TouchEvent
	var jumpPresses []core.PressEvent
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, Width: core.Pt(300), Height: core.Pt(100)},
			Children: []core.Node{
				core.View{
					TestID: "dpad",
					Style:  core.Style{Width: core.Pt(150), Height: core.Pt(100)},
					OnTouch: func(e core.TouchEvent) {
						dpadEvents = append(dpadEvents, e)
					},
				},
				core.View{
					TestID: "jump",
					Style:  core.Style{Width: core.Pt(150), Height: core.Pt(100)},
					OnTouch: func(e core.TouchEvent) {
						jumpEvents = append(jumpEvents, e)
					},
					OnPress: func(e core.PressEvent) {
						jumpPresses = append(jumpPresses, e)
					},
				},
			},
		}
	})

	// Hold left thumb on d-pad while right thumb taps jump.
	left := app.Touch("id:dpad", core.Point{X: 30, Y: 50})
	right := app.Touch("id:jump", core.Point{X: 40, Y: 50})
	if left.ID() == right.ID() {
		t.Fatalf("expected distinct IDs, both were %d", left.ID())
	}
	if len(jumpEvents) != 1 || len(jumpEvents[0].Touches) != 2 {
		t.Fatalf("jump start events = %+v, want 1 event with 2 touches", jumpEvents)
	}
	if jumpEvents[0].Touches[0].Changed || !jumpEvents[0].Touches[1].Changed {
		t.Fatalf("jump start Changed flags = [%v, %v], want [false, true]",
			jumpEvents[0].Touches[0].Changed, jumpEvents[0].Touches[1].Changed)
	}

	right.Lift()
	if len(jumpPresses) != 1 || jumpPresses[0].Keyboard {
		t.Fatalf("jump presses = %+v, want 1 pointer press", jumpPresses)
	}

	// Moving left thumb still delivers to d-pad with only left remaining.
	left.Move(core.Point{X: 60, Y: 50})
	last := dpadEvents[len(dpadEvents)-1]
	if last.Phase != core.TouchMove || len(last.Touches) != 1 || last.Touches[0].ID != left.ID() || !last.Touches[0].Changed {
		t.Fatalf("dpad move after jump lift = %+v, want single changed touch ID %d", last, left.ID())
	}

	// Cancelling a second finger also leaves the first finger active.
	second := app.Touch("id:jump", core.Point{X: 20, Y: 20})
	second.Cancel()
	left.Move(core.Point{X: 70, Y: 50})
	last = dpadEvents[len(dpadEvents)-1]
	if last.Phase != core.TouchMove || len(last.Touches) != 1 || last.Touches[0].ID != left.ID() {
		t.Fatalf("dpad move after second cancel = %+v, want single touch ID %d", last, left.ID())
	}
	left.Lift()
}

func TestTouchReportsPointerModalityAfterKey(t *testing.T) {
	var downEvents, upEvents, pressEvents []core.PressEvent
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID:      "btn",
			Style:       core.Style{Width: core.Pt(120), Height: core.Pt(44)},
			OnPressDown: func(e core.PressEvent) { downEvents = append(downEvents, e) },
			OnPressUp:   func(e core.PressEvent) { upEvents = append(upEvents, e) },
			OnPress:     func(e core.PressEvent) { pressEvents = append(pressEvents, e) },
		}
	}, Environment(driver.Environment{OS: driver.OSMacOS, Idiom: driver.IdiomDesktop}))

	// Keyboard activation delivers Keyboard == true.
	app.Focus("id:btn")
	app.Key("Return")
	if len(pressEvents) != 1 || !pressEvents[0].Keyboard {
		t.Fatalf("keyboard press = %+v, want Keyboard == true", pressEvents)
	}

	// A subsequent key followed by a Touch tap must deliver Keyboard == false.
	app.Key("a")
	f := app.Touch("id:btn", core.Point{X: 20, Y: 20})
	f.Lift()
	if len(downEvents) < 2 || downEvents[len(downEvents)-1].Keyboard {
		t.Fatalf("touch OnPressDown Keyboard = true, want false (%+v)", downEvents)
	}
	if len(upEvents) < 2 || upEvents[len(upEvents)-1].Keyboard {
		t.Fatalf("touch OnPressUp Keyboard = true, want false (%+v)", upEvents)
	}
	if len(pressEvents) != 2 || pressEvents[1].Keyboard {
		t.Fatalf("touch OnPress = %+v, want Keyboard == false", pressEvents)
	}

	// Drag after a key also switches back to pointer modality.
	app.Key("a")
	app.Drag("id:btn")
	if len(pressEvents) != 3 || pressEvents[2].Keyboard {
		t.Fatalf("drag OnPress = %+v, want Keyboard == false", pressEvents)
	}
}

func TestTouchWithAPenReportsItsDevice(t *testing.T) {
	var states []core.PointerState
	var pans []core.PointerKind
	app := Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID: "canvas",
			Style:  core.Style{Width: core.Pt(200), Height: core.Pt(120)},
			OnTouch: func(e core.TouchEvent) {
				for _, p := range e.Touches {
					if p.Changed {
						states = append(states, p.PointerState)
					}
				}
			},
			OnPan: func(e core.PanEvent) { pans = append(pans, e.Pointer) },
		}
	})
	pen := core.PointerState{Pointer: core.PointerPen, Pressure: 0.3, TiltX: 20, TiltY: -10}
	f := app.TouchWith("id:canvas", core.Point{X: 20, Y: 20}, pen)
	f.Move(core.Point{X: 40, Y: 20})
	eraser := core.PointerState{Pointer: core.PointerPen, Pressure: 0.8, Eraser: true, Barrel: true}
	f.SetDevice(eraser)
	f.Move(core.Point{X: 60, Y: 20})
	f.Lift()
	lifted := eraser
	lifted.Pressure = 0
	want := []core.PointerState{pen, pen, eraser, lifted}
	if len(states) != len(want) {
		t.Fatalf("states = %+v, want %+v", states, want)
	}
	for i := range want {
		if states[i] != want[i] {
			t.Fatalf("states = %+v, want %+v", states, want)
		}
	}
	if len(pans) == 0 || pans[0] != core.PointerPen {
		t.Fatalf("pans named %v, want the pen", pans)
	}
	// A finger Touch puts down is a finger at the DOM's pressure.
	states = nil
	app.Touch("id:canvas", core.Point{X: 10, Y: 10}).Lift()
	if len(states) != 2 || states[0] != (core.PointerState{Pointer: core.PointerTouch, Pressure: 0.5}) ||
		states[1] != (core.PointerState{Pointer: core.PointerTouch}) {
		t.Fatalf("a finger = %+v", states)
	}
}

func TestFingerCancelCancelsItsPanAndScrollDrag(t *testing.T) {
	t.Run("pan", func(t *testing.T) {
		var phases []core.GesturePhase
		var last core.PanEvent
		app := Start(t, func(*core.Scope) core.Node {
			return core.View{
				TestID: "grip",
				Style:  core.Style{Width: core.Pt(200), Height: core.Pt(120)},
				OnPan: func(e core.PanEvent) {
					phases = append(phases, e.Phase)
					last = e
				},
			}
		}, Size(200, 120))
		count := func(p core.GesturePhase) (n int) {
			for _, got := range phases {
				if got == p {
					n++
				}
			}
			return n
		}

		f := app.Touch("id:grip", core.Point{X: 20, Y: 20})
		f.Move(core.Point{X: 60, Y: 30})
		if count(core.GestureBegan) != 1 {
			t.Fatalf("pan phases after the move = %v, want it to have begun", phases)
		}
		f.Cancel()
		if count(core.GestureCancelled) != 1 || count(core.GestureEnded) != 0 || phases[len(phases)-1] != core.GestureCancelled {
			t.Fatalf("pan phases after Cancel = %v, want one GestureCancelled last and no GestureEnded", phases)
		}
		if last.Translation != (core.Point{X: 40, Y: 10}) {
			t.Fatalf("cancelled pan translation = %+v, want {40 10}", last.Translation)
		}
		// The cancelled finger drives nothing more.
		f.Move(core.Point{X: 90, Y: 40})
		f.Lift()
		if phases[len(phases)-1] != core.GestureCancelled || count(core.GestureEnded) != 0 {
			t.Fatalf("pan phases after a move and lift of the cancelled finger = %v", phases)
		}

		// A finger that lifts ends its pan instead.
		phases = nil
		g := app.Touch("id:grip", core.Point{X: 20, Y: 20})
		g.Move(core.Point{X: 60, Y: 30})
		g.Lift()
		if count(core.GestureEnded) != 1 || count(core.GestureCancelled) != 0 {
			t.Fatalf("pan phases after Lift = %v, want one GestureEnded and no GestureCancelled", phases)
		}
	})

	t.Run("scroll drag", func(t *testing.T) {
		var dragStarts, dragEnds, scrollEnds, refreshes int
		app := Start(t, func(*core.Scope) core.Node {
			return core.Scroll{
				TestID:            "page",
				Style:             core.Style{Width: core.Pt(300), Height: core.Pt(400)},
				Behavior:          core.ScrollBehavior{RefreshIndicator: 72},
				OnRefresh:         func() { refreshes++ },
				OnScrollDragStart: func(core.ScrollEvent) { dragStarts++ },
				OnScrollDragEnd:   func(core.ScrollEvent) { dragEnds++ },
				OnScrollEnd:       func(core.ScrollEvent) { scrollEnds++ },
				Children:          []core.Node{core.View{Style: core.Style{Height: core.Pt(2000)}}},
			}
		}, Size(300, 400))

		// Pulled well past its refresh threshold, then cancelled: the drag ends and springs back, and nothing refreshes.
		f := app.Touch("id:page", core.Point{X: 150, Y: 50})
		f.Move(core.Point{X: 150, Y: 80})
		f.Move(core.Point{X: 150, Y: 280})
		if dragStarts != 1 {
			t.Fatalf("scroll drag starts = %d, want 1", dragStarts)
		}
		if got := app.Find("id:page").Offset.Y; got >= 0 {
			t.Fatalf("offset after the pull = %v, want it past the top", got)
		}
		f.Cancel()
		if dragEnds != 1 || scrollEnds != 1 {
			t.Fatalf("after Cancel drag ends = %d, scroll ends = %d, want 1 and 1", dragEnds, scrollEnds)
		}
		if refreshes != 0 {
			t.Fatalf("a cancelled pull refreshed %d times", refreshes)
		}
		if got := app.Find("id:page").Offset.Y; got != 0 {
			t.Fatalf("offset after Cancel = %v, want it back at 0", got)
		}
	})
}

func TestTouchesNameTheEnvironmentsPointer(t *testing.T) {
	desktop := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	phone := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}
	for _, c := range []struct {
		name  string
		env   core.Environment
		steps func(*App)
		want  core.PointerKind
	}{
		{"desktop Press", desktop, func(a *App) { a.Press("id:b") }, core.PointerMouse},
		{"desktop LongPress", desktop, func(a *App) { a.LongPress("id:b") }, core.PointerMouse},
		{"desktop LongPressAt", desktop, func(a *App) { a.LongPressAt("id:b", core.Point{X: 5, Y: 5}) }, core.PointerMouse},
		{"desktop Drag", desktop, func(a *App) { a.Drag("id:b", core.Point{X: 40}) }, core.PointerMouse},
		{"desktop Touch", desktop, func(a *App) { a.Touch("id:b", core.Point{X: 5, Y: 5}).Lift() }, core.PointerTouch},
		{"phone Press", phone, func(a *App) { a.Press("id:b") }, core.PointerTouch},
		{"phone LongPress", phone, func(a *App) { a.LongPress("id:b") }, core.PointerTouch},
		{"phone Drag", phone, func(a *App) { a.Drag("id:b", core.Point{X: 40}) }, core.PointerTouch},
		{"phone Touch", phone, func(a *App) { a.Touch("id:b", core.Point{X: 5, Y: 5}).Lift() }, core.PointerTouch},
	} {
		t.Run(c.name, func(t *testing.T) {
			var phases []core.TouchPhase
			var states []core.PointerState
			app := Start(t, func(*core.Scope) core.Node {
				return core.View{
					Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)},
					OnTouch: func(e core.TouchEvent) {
						phases = append(phases, e.Phase)
						states = append(states, e.Touches[0].PointerState)
					},
					Children: []core.Node{core.View{
						TestID:  "b",
						Style:   core.Style{Width: core.Pt(40), Height: core.Pt(40)},
						OnPress: func(core.PressEvent) {},
					}},
				}
			}, Environment(c.env))
			c.steps(app)
			if len(phases) < 2 || phases[0] != core.TouchStart || phases[len(phases)-1] != core.TouchEnd {
				t.Fatalf("phases = %v, want a start through an end", phases)
			}
			for i, got := range states {
				want := core.PointerState{Pointer: c.want}
				if phases[i] != core.TouchEnd {
					want.Pressure = 0.5
				}
				if got != want {
					t.Fatalf("touch %d (%v) = %+v, want %+v", i, phases[i], got, want)
				}
			}
		})
	}
}

// A game view claims the finger on its on-screen stick (x < 100), so a page
// around it does not scroll. KeepPress leaves presses working while it holds.
func startClaimedGame(t *testing.T, keep bool) (app *App, game, menu *int) {
	t.Helper()
	game, menu = new(int), new(int)
	app = Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID:  "game",
			Style:   core.Style{Width: core.Pt(400), Height: core.Pt(300)},
			OnPress: func(core.PressEvent) { *game++ },
			Responder: &core.Responder{Claims: []core.TouchClaim{
				{KeepPress: keep, Ask: func(ev core.ResponderEvent) bool { return ev.Position.X < 100 }},
			}},
			Children: []core.Node{core.View{
				TestID:  "menu",
				Style:   core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Width: core.Pt(50), Height: core.Pt(50)},
				OnPress: func(core.PressEvent) { *menu++ },
			}},
		}
	}, Size(400, 300))
	return app, game, menu
}

func TestTapUnderClaim(t *testing.T) {
	app, game, _ := startClaimedGame(t, true)
	app.Touch("id:game", core.Point{X: 50, Y: 200}).Lift()
	if *game != 1 {
		t.Errorf("a tap on the claimed area pressed the view %d times, want 1", *game)
	}
}

func TestSecondFingerWhileClaimed(t *testing.T) {
	app, _, menu := startClaimedGame(t, true)
	stick := app.Touch("id:game", core.Point{X: 50, Y: 200})
	app.Touch("id:menu", core.Point{X: 25, Y: 25}).Lift()
	stick.Lift()
	if *menu != 1 {
		t.Errorf("a second finger pressed the menu button %d times, want 1", *menu)
	}
}

func TestClaimWithoutKeepPressCancelsThePress(t *testing.T) {
	app, game, menu := startClaimedGame(t, false)
	stick := app.Touch("id:game", core.Point{X: 50, Y: 200})
	app.Touch("id:menu", core.Point{X: 25, Y: 25}).Lift()
	stick.Lift()
	if *game != 0 || *menu != 0 {
		t.Errorf("a claim cancelled the game press %d times and the menu press %d times, want both 0", *game, *menu)
	}
	// A fresh press after the cancelled gesture runs normally.
	app.Touch("id:menu", core.Point{X: 25, Y: 25}).Lift()
	if *menu != 1 {
		t.Errorf("fresh press after cancelled claim pressed menu %d times, want 1", *menu)
	}
}
