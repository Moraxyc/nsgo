//go:build (darwin && !ios) || (linux && !android) || windows

package tui

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestRunScreenNativeComponentKeyboardFocus(t *testing.T) {
	scr := newSpyScreen(t, "BoxFocus")
	done := make(chan error, 1)
	var (
		mu      sync.Mutex
		box     *focusTestComponent
		focused string
		focusCh = make(chan string, 16)
		boxCh   = make(chan struct{}, 16)
	)
	setFocused := func(id string) {
		mu.Lock()
		focused = id
		mu.Unlock()
		select {
		case focusCh <- id:
		default:
		}
	}
	getFocused := func() string {
		mu.Lock()
		defer mu.Unlock()
		return focused
	}

	components := driver.NativeComponents{
		"focus.e2e": func(cx *driver.NativeContext) driver.NativeComponent {
			c := &focusTestComponent{cx: cx, accept: true, changed: boxCh}
			mu.Lock()
			box = c
			mu.Unlock()
			return c
		},
	}

	var (
		scope  *core.Scope
		boxRef core.Ref
	)
	go func() {
		done <- runScreenWithComponents(scr, func(cx *core.Scope) core.Node {
			scope = cx
			field := func(id string) core.Node {
				return core.Input{
					TestID:  id,
					Style:   core.Style{Width: core.Pt(80), Height: core.Pt(16)},
					OnFocus: func() { setFocused(id) },
				}
			}
			return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				field("first"),
				core.Native{
					Component: "focus.e2e",
					TestID:    "box",
					Ref:       &boxRef,
					Props:     map[string]any{"label": "BoxFocus"},
					Focusable: func() bool { return true },
					Style:     core.Style{Width: core.Pt(80), Height: core.Pt(16)},
					OnFocus:   func() { setFocused("box") },
					OnBlur:    func() { setFocused("box-blur") },
				},
				field("last"),
			)
		}, "native-focus-test", components, engine.Options{Environment: terminalEnvironment()}, nil)
	}()

	select {
	case <-scr.ready:
	case err := <-done:
		t.Fatalf("runScreen exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for BoxFocus on screen")
	}

	wait := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (focused=%q)", what, getFocused())
			}
			select {
			case <-focusCh:
			case <-boxCh:
			case <-time.After(15 * time.Millisecond):
			}
		}
	}

	mu.Lock()
	c := box
	mu.Unlock()
	if c == nil {
		t.Fatal("box component was not created")
	}
	c.takeLog()

	waitLog := func(what string, want ...string) {
		t.Helper()
		wait(what, func() bool { return slices.Equal(c.peekLog(), want) })
		c.takeLog()
	}

	// Tab to first, then Tab to box (forward).
	scr.EventQ() <- tcell.NewEventKey(tcell.KeyTab, "", 0)
	wait("first focus", func() bool { return getFocused() == "first" })
	scr.EventQ() <- tcell.NewEventKey(tcell.KeyTab, "", 0)
	wait("box forward focus", func() bool { return getFocused() == "box" })
	waitLog("box focus log", "focus forward")

	// FocusNext called from another goroutine moves to last and blurs box.
	go c.cx.FocusNext()
	wait("last focus via FocusNext", func() bool { return getFocused() == "last" })
	waitLog("box blur log", "blur")

	// Shift+Tab comes back to box (backward).
	scr.EventQ() <- tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModShift)
	wait("box backward focus", func() bool { return getFocused() == "box" })
	waitLog("box backward log", "focus backward")

	// FocusPrevious from another goroutine moves to first and blurs box.
	go c.cx.FocusPrevious()
	wait("first focus via FocusPrevious", func() bool { return getFocused() == "first" })
	waitLog("box blur log after FocusPrevious", "blur")

	// Ref.Focus delivers programmatic focus, and Ref.Blur blurs the component.
	scope.Post(boxRef.Focus)
	wait("box programmatic focus", func() bool { return getFocused() == "box" })
	waitLog("box programmatic log", "focus programmatic")
	scope.Post(boxRef.Blur)
	wait("box blur via Ref.Blur", func() bool { return getFocused() == "box-blur" })
	waitLog("box blur log after Ref.Blur", "blur")

	scr.EventQ() <- tcellKeyCtrlC()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runScreen returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runScreen did not exit on Ctrl+C")
	}
}
