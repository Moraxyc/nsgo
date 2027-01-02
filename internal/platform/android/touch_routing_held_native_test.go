//go:build android && nsgotest

package android

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestTouchRoutingHoldsFingersBetweenSteps holds two fingers of nsgotest's down across steps: the platform reports both under the numbers Finger.ID gives, and the one left goes on as the other lifts.
func TestTouchRoutingHoldsFingersBetweenSteps(t *testing.T) {
	type report struct {
		phase   core.TouchPhase
		changed []int
		all     []int
	}
	reports := make(chan report, 64)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "pad", Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}, OnTouch: func(e core.TouchEvent) {
			r := report{phase: e.Phase}
			for _, touch := range e.Touches {
				r.all = append(r.all, touch.ID)
				if touch.Changed {
					r.changed = append(r.changed, touch.ID)
				}
			}
			reports <- r
		}}
	})
	next := func(phase core.TouchPhase, changed, all []int) {
		t.Helper()
		for {
			select {
			case r := <-reports:
				if r.phase != phase {
					t.Fatalf("heard %+v, want phase %v", r, phase)
				}
				if !slices.Equal(r.changed, changed) && phase != core.TouchMove || !slices.Equal(r.all, all) {
					t.Fatalf("heard %+v, want %v changed of %v", r, changed, all)
				}
				return
			case <-time.After(5 * time.Second):
				t.Fatalf("no report of phase %v", phase)
			}
		}
	}
	first := app.Touch("id:pad", core.Point{X: 50, Y: 50})
	next(core.TouchStart, []int{first.ID()}, []int{first.ID()})
	second := app.Touch("id:pad", core.Point{X: 200, Y: 200})
	both := []int{first.ID(), second.ID()}
	next(core.TouchStart, []int{second.ID()}, both)
	second.Move(core.Point{X: 220, Y: 220})
	next(core.TouchMove, []int{second.ID()}, both)
	first.Lift()
	next(core.TouchEnd, []int{first.ID()}, both)
	second.Move(core.Point{X: 240, Y: 240})
	next(core.TouchMove, []int{second.ID()}, []int{second.ID()})
	second.Lift()
	next(core.TouchEnd, []int{second.ID()}, []int{second.ID()})
}

// TestTouchRoutingChoosesInTheEditMenu chooses in the floating ActionMode an input opened, which closes: Copy, which the input hears, and Paste, which reads the system's clipboard.
func TestTouchRoutingChoosesInTheEditMenu(t *testing.T) {
	var ref core.Ref
	heard := make(chan string, 8)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(80)}, Children: []core.Node{
			core.Input{Ref: &ref, TestID: "field", PasteBehavior: core.PasteReport, Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)},
				OnEditAction: func(a core.EditAction) {
					if a == core.EditCopy {
						heard <- "copy"
					}
				},
				OnPaste: func(p core.PasteEvent) { heard <- p.Text + "|" + p.HTML }},
		}}
	})
	app.Clipboard = "two"
	for _, tc := range []struct {
		action core.EditAction
		want   string
	}{{core.EditCopy, "copy"}, {core.EditPaste, "two|"}} {
		app.Post(func() {
			ref.Focus()
			ref.OpenEditMenu(core.Bounds{Origin: core.Point{X: 80, Y: 80}, Size: core.Size{Width: 40, Height: 20}}, core.EditCopy|core.EditPaste)
		})
		app.Settle()
		app.ChooseEditAction(tc.action)
		select {
		case got := <-heard:
			if got != tc.want {
				t.Fatalf("the input heard %q, want %q", got, tc.want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the input heard nothing of %q", tc.want)
		}
		if app.EditMenu != nil {
			t.Fatal("the menu stayed open")
		}
		if items, err := testhost.Current().(*host).live.ask(map[string]any{"op": "edit-menu"}); err != nil || items != "[]" {
			t.Fatalf("the platform still shows %s, %v", items, err)
		}
	}
}
