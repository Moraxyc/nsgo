//go:build darwin && !ios && nsgotest

package macos

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	alphaclips "github.com/nsgo-dev/nsgo/internal/platform/videoalpha/clips"
)

type livePointerCounts struct{ press, wheel, enter, context atomic.Int32 }

func (c *livePointerCounts) String() string {
	return fmt.Sprintf("press %d wheel %d enter %d context %d", c.press.Load(), c.wheel.Load(), c.enter.Load(), c.context.Load())
}

// TestWindowPointerModesRouteTheSystemPointer lays a 600 by 400 window over another and posts mouse events to the system's event tap, so the window server routes each one by where the pointer is, never NSGo's hit test (#1380, #5660). With WindowPointerNone all of it reaches the window below; with WindowPointerPainted a 200 by 200 island takes its own, its context menu and a WindowDrag of its strip, as do the opaque halves of a picture and of a turned video, while the rest reaches the window below; Auto takes it all again, without the window being replaced. It moves the pointer of a login session, whose user must let the process post events (Accessibility), so it runs only with NSGO_LIVE_POINTER=1.
func TestWindowPointerModesRouteTheSystemPointer(t *testing.T) {
	if os.Getenv("NSGO_LIVE_POINTER") != "1" {
		t.Skip("set NSGO_LIVE_POINTER=1 in a login session that may post events")
	}
	if os.Getenv("NSGO_TEST_POINTER_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_POINTER_PROCESS="+t.Name(), "HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return
	}
	clip := filepath.Join(t.TempDir(), "turned.mov")
	if err := os.WriteFile(clip, alphaclips.HEVCAlphaTurned, 0o600); err != nil {
		t.Fatal(err)
	}
	const lowerTitle, upperTitle = "nsgo-pointer-lower", "nsgo-pointer-upper"
	var lower, upper livePointerCounts
	at := func(x, y, w, h driver.Points, background driver.Color) core.Style {
		return core.Style{Position: core.Absolute, Left: core.Pt(x), Top: core.Pt(y), Width: core.Pt(w), Height: core.Pt(h), Background: background}
	}
	half := image.NewRGBA(image.Rect(0, 0, 2, 1))
	half.SetRGBA(1, 0, color.RGBA{R: 255, A: 255})
	press := func(core.PressEvent) { upper.press.Add(1) }
	shown := make(chan struct{})
	ready := make(chan *core.Scope, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.OpenWindow(core.WindowOptions{Title: lowerTitle, Width: 600, Height: 400}, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1, Background: core.RGB(0x44aa44)},
				OnPress: func(core.PressEvent) { lower.press.Add(1) }, OnWheel: func(core.WheelEvent) bool { lower.wheel.Add(1); return true },
				OnMouseEnter: func(core.MouseEvent) { lower.enter.Add(1) }}
		})
		cx.OpenWindow(core.WindowOptions{Title: upperTitle, Width: 600, Height: 400}, func(cx *core.Scope) core.Node {
			ready <- cx
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{Style: at(100, 100, 200, 200, core.RGB(0x2244aa)), OnPress: press,
					OnWheel:      func(core.WheelEvent) bool { upper.wheel.Add(1); return true },
					OnMouseEnter: func(core.MouseEvent) { upper.enter.Add(1) }, OnContextMenu: func(core.ContextMenuEvent) { upper.context.Add(1) },
					Children: []core.Node{core.View{Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
						Style: at(0, 0, 200, 40, 0), OnPress: press, Children: []core.Node{
							core.View{Style: at(0, 0, 50, 40, 0), OnPress: press},
						}}}},
				// The right half of the picture and the top half of the video are opaque.
				core.Image{Source: core.ImageSource{Pixels: half}, ResizeMode: core.Stretch, HitTestAlpha: 0.5, Style: at(400, 50, 100, 100, 0), OnPress: press},
				core.Video{Source: clip, Muted: true, Paused: true, ResizeMode: core.Stretch, HitTestAlpha: 0.5, Style: at(400, 200, 100, 100, 0), OnPress: press,
					OnFirstFrame: func() { close(shown) }},
			}}
		})
	})
	done := make(chan error, 1)
	go func() {
		defer apple.OnMain(finish)
		done <- livePointerModes(ready, shown, lowerTitle, upperTitle, &lower, &upper)
	}()
	onMain(func() { Run(app, Options{Title: "nsgo-pointer-host", Width: 200, Height: 100, Hidden: true}) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func livePointerModes(ready <-chan *core.Scope, shown <-chan struct{}, lowerTitle, upperTitle string, lower, upper *livePointerCounts) (err error) {
	// The steps read in order, so the first that fails ends them all.
	type failure struct{ error }
	defer func() {
		if f, ok := recover().(failure); ok {
			err = f.error
		}
	}()
	fail := func(format string, args ...any) { panic(failure{fmt.Errorf(format, args...)}) }
	main := func(fn func()) {
		ran := make(chan struct{})
		apple.OnMain(func() { defer close(ran); fn() })
		<-ran
	}
	state := func() string { return "" }
	wait := func(what string, ok func() bool) {
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				fail("timed out waiting for %s: lower %v; upper %v; %s", what, lower, upper, state())
			}
		}
	}
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW)
	if err != nil {
		return err
	}
	var mouseEvent func(source uintptr, kind uint32, at apple.CGPoint, button uint32) uintptr
	var wheelEvent func(source uintptr, units, count uint32, y, x, z int32) uintptr
	var post func(tap uint32, event uintptr)
	var mayPost func() bool
	purego.RegisterLibFunc(&mouseEvent, cg, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&wheelEvent, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&post, cg, "CGEventPost")
	purego.RegisterLibFunc(&mayPost, cg, "CGPreflightPostEventAccess")
	if !mayPost() {
		return fmt.Errorf("this process may not post events: allow it under Accessibility in System Settings")
	}
	const (
		leftDown, leftUp, rightDown, rightUp, moved, leftDragged = 1, 2, 3, 4, 5, 6
		left, right                                              = 0, 1
	)
	send := func(event uintptr) {
		post(0, event) // kCGHIDEventTap
		apple.Release(event)
		time.Sleep(40 * time.Millisecond)
	}

	cx := <-ready
	<-shown
	var bottom, top *surface
	wait("both windows", func() bool {
		main(func() {
			for s := range surfaces {
				if s.window == 0 || int(s.root) >= len(s.views) || s.views[s.root] == nil || !s.views[s.root].framed {
					continue
				}
				switch apple.GoString(s.window.Send(sel("title"))) {
				case lowerTitle:
					bottom = s
				case upperTitle:
					top = s
				}
			}
		})
		return bottom != nil && top != nil
	})
	main(func() {
		const floating = 3 // NSFloatingWindowLevel
		for _, s := range []*surface{bottom, top} {
			s.window.Send(sel("setFrameOrigin:"), apple.CGPoint{X: 200, Y: 200})
			s.window.Send(sel("orderFrontRegardless"))
		}
		// Presses on the lower window must not raise it over the other.
		top.window.Send(sel("setLevel:"), floating)
	})
	native := top.window
	state = func() (said string) {
		main(func() { said = fmt.Sprintf("ignoring %v, %d views hovered", top.pointer.ignoring, len(top.inside)) })
		return said
	}
	screen := func(x, y float64) (p apple.CGPoint) {
		main(func() {
			p = windowPointOnScreen(top.window, objc.Send[apple.CGPoint](top.native, sel("convertPoint:toView:"), apple.CGPoint{X: x, Y: y}, objc.ID(0)))
		})
		return p
	}
	var cursor apple.CGPoint
	moveTo := func(kind uint32, p apple.CGPoint) { cursor = p; send(mouseEvent(0, kind, p, left)) }
	// Each route starts outside both windows, so it enters one.
	move := func(x, y float64) {
		moveTo(moved, screen(-60, -60))
		p := screen(x, y)
		moveTo(moved, apple.CGPoint{X: p.X - 1, Y: p.Y})
		moveTo(moved, p)
	}
	click := func(x, y float64, to, other *livePointerCounts) {
		before, otherBefore := to.press.Load(), other.press.Load()
		move(x, y)
		send(mouseEvent(0, leftDown, cursor, left))
		send(mouseEvent(0, leftUp, cursor, left))
		wait(fmt.Sprintf("the press at %v, %v", x, y), func() bool { return to.press.Load() > before })
		if other.press.Load() != otherBefore {
			fail("the press at %v, %v also reached the other window", x, y)
		}
		// Two presses on one spot must not count as a double click.
		time.Sleep(50 * time.Millisecond)
	}
	hoverAndWheel := func(x, y float64, to, other *livePointerCounts) {
		entered, scrolled, otherScrolled := to.enter.Load(), to.wheel.Load(), other.wheel.Load()
		move(x, y)
		send(wheelEvent(0, 1, 1, -3, 0, 0))
		wait(fmt.Sprintf("hover and wheel at %v, %v", x, y), func() bool { return to.enter.Load() > entered && to.wheel.Load() > scrolled })
		if other.wheel.Load() != otherScrolled {
			fail("the wheel at %v, %v also reached the other window", x, y)
		}
	}
	taken := func(x, y float64) {
		before := lower.press.Load()
		move(x, y)
		send(mouseEvent(0, leftDown, cursor, left))
		send(mouseEvent(0, leftUp, cursor, left))
		time.Sleep(200 * time.Millisecond)
		if lower.press.Load() != before {
			fail("the press at %v, %v went through the window", x, y)
		}
	}
	setMode := func(mode core.WindowPointerEvents) {
		cx.Post(func() { desktop.SetWindowPointerEvents(cx, mode) })
		wait(fmt.Sprintf("pointer mode %v", mode), func() (applied bool) {
			main(func() { applied = top.pointer.mode == mode })
			return applied
		})
	}

	taken(500, 350)
	setMode(core.WindowPointerNone)
	click(200, 220, lower, upper)
	click(500, 350, lower, upper)
	hoverAndWheel(200, 220, lower, upper)

	setMode(core.WindowPointerPainted)
	click(200, 220, upper, lower)
	hoverAndWheel(200, 220, upper, lower)
	click(500, 350, lower, upper)
	hoverAndWheel(500, 350, lower, upper)
	click(475, 100, upper, lower)
	click(425, 100, lower, upper)
	click(450, 225, upper, lower)
	click(450, 275, lower, upper)
	context := upper.context.Load()
	move(200, 220)
	send(mouseEvent(0, rightDown, cursor, right))
	send(mouseEvent(0, rightUp, cursor, right))
	wait("the island's context menu", func() bool { return upper.context.Load() > context })
	// A control in the drag strip takes its own press, and the strip drags the window.
	before := screen(0, 0)
	click(120, 120, upper, lower)
	if screen(0, 0) != before {
		fail("a press on a control in the drag strip moved the window")
	}
	move(200, 120)
	from := cursor
	send(mouseEvent(0, leftDown, from, left))
	for i := 1.0; i <= 8; i++ {
		moveTo(leftDragged, apple.CGPoint{X: from.X + 5*i, Y: from.Y + 5*i})
	}
	send(mouseEvent(0, leftUp, cursor, left))
	wait("a drag of the strip to move the window", func() bool { p := screen(0, 0); return p.X > before.X && p.Y > before.Y })
	main(func() { top.window.Send(sel("setFrameOrigin:"), apple.CGPoint{X: 200, Y: 200}) })

	setMode(core.WindowPointerAuto)
	taken(500, 350)
	click(200, 220, upper, lower)
	setMode(core.WindowPointerNone)
	click(200, 220, lower, upper)
	setMode(core.WindowPointerAuto)
	click(200, 220, upper, lower)
	if top.window != native || top.closed {
		fail("changing pointer modes replaced the window")
	}
	return nil
}
