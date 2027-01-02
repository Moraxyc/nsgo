//go:build darwin && !ios

package macos

import (
	"strings"
	"testing"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestInputCommandsRevealCaret covers #5940's 60-line, 300 by 60 input:
// selecting its end, and inserting there after scrolling back to the top.
func TestInputCommandsRevealCaret(t *testing.T) {
	for _, focused := range []bool{false, true} {
		name := "unfocused"
		if focused {
			name = "focused"
		}
		t.Run(name, func(t *testing.T) {
			onMain(func() {
				loadAppKit()
				window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
					apple.Rect(0, 0, 300, 60), uint(0), uint(2), false)
				window.Send(sel("setReleasedWhenClosed:"), false)
				defer window.Send(selRelease)
				root := window.Send(sel("contentView"))
				s := &surface{window: window, native: root, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
				v := s.create(driver.KindInput, 1)
				s.views[v.id] = v
				defer func() {
					window.Send(selMakeFirstResponer, objc.ID(0))
					s.delete(v, false)
				}()
				root.Send(selAddSubview, v.native)
				v.native.Send(selSetFrame, apple.Rect(0, 0, 300, 60))
				v.configure(&driver.InputConfig{
					Multiline: true,
					Style:     driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
					Content:   driver.Bounds{Size: driver.Size{Width: 300, Height: 60}},
				})
				in := v.input
				in.fs.Dispatch = func(driver.Event) {}
				in.value(strings.Repeat("line\n", 60), 0)
				v.native.Send(sel("layoutSubtreeIfNeeded"))
				if focused {
					in.focus()
					if !in.focused {
						t.Fatal("input did not take the focus")
					}
				}
				clip := in.host.Send(sel("contentView"))
				offset := func() float64 {
					return objc.Send[apple.CGRect](clip, sel("bounds")).Origin.Y
				}
				checkScroll := func(command string) {
					t.Helper()
					if got := offset(); focused && got <= 0 || !focused && got != 0 {
						t.Errorf("%s: scroll offset = %v, focused = %v", command, got, focused)
					}
				}
				v.scrollInputTo(driver.Point{}, false)
				in.setSelection(driver.TextRange{Start: 300, End: 300})
				checkScroll("SetSelection")
				// Repeating a selection already in view should leave the viewport still.
				before := offset()
				in.setSelection(driver.TextRange{Start: 300, End: 300})
				if got := offset(); got != before {
					t.Errorf("repeated SetSelection scrolled from %v to %v", before, got)
				}
				v.scrollInputTo(driver.Point{}, false)
				in.insertText("X")
				checkScroll("InsertText")
				if got := in.text(); got != strings.Repeat("line\n", 60)+"X" {
					t.Errorf("InsertText left %q", got)
				}
				if got, ok := in.selection(); !ok || got != (driver.TextRange{Start: 301, End: 301}) {
					t.Errorf("InsertText selection = %v, %v; want 301..301", got, ok)
				}
				v.scrollInputTo(driver.Point{}, false)
				in.fs.Config.Readonly = true
				in.insertText("ignored")
				if got := offset(); got != 0 {
					t.Errorf("rejected InsertText scrolled to %v", got)
				}
				in.fs.Config.Readonly = false
				// A range wider than the viewport reveals its clamped range end.
				in.setSelection(driver.TextRange{Start: 0, End: 10000})
				checkScroll("SetSelection range")
				// Selecting the beginning must reveal the caret in the other direction.
				in.setSelection(driver.TextRange{})
				if got := offset(); got != 0 {
					t.Errorf("SetSelection at start: scroll offset = %v, want 0", got)
				}
			})
		})
	}
}
