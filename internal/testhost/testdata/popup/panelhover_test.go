package popup_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A docked panel sized by its content that grows while a view in it is hovered moves its window's origin, not the pointer: the view hears one enter, its press, and no leave until the pointer goes (#5175).
func TestDockedPanelGrowsUnderThePointer(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("checks the pointer of macOS's test host")
	}
	for _, tc := range []struct {
		name  string
		align core.Align  // where the chip is in the wide panel
		grown core.Points // the chip's width once hovered
	}{
		{"the hovered view grows", core.AlignStart, 312},
		{"the panel grows around the hovered view", core.AlignCenter, 46},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan string, 32)
			report := func(event string) {
				select {
				case events <- event:
				default: // entering and leaving without end
				}
			}
			app := nsgotest.StartApp(t, func(cx *core.Scope) {
				desktop.SetShutdownMode(cx, desktop.ShutdownOnExplicit)
				desktop.OpenPanel(cx, desktop.PanelOptions{Width: 400, Height: 60, FitContent: true,
					Dock: desktop.PanelDock{Edge: core.PlaceBottom}}, func(cx *core.Scope) core.Node {
					wide := core.NewSignal(cx, false)
					return core.View{TestID: "bar",
						StyleFunc: func() core.Style {
							width := core.Points(46)
							if wide.Get() {
								width = 312
							}
							return core.Style{Width: core.Pt(width), Height: core.Pt(46), AlignItems: tc.align}
						},
						Children: []core.Node{core.View{TestID: "chip",
							StyleFunc: func() core.Style {
								width := core.Points(46)
								if wide.Get() {
									width = tc.grown
								}
								return core.Style{Width: core.Pt(width), Height: core.Pt(46), Background: core.RGB(0x335588)}
							},
							OnMouseEnter: func(core.MouseEvent) { report("enter"); wide.Set(true) },
							OnMouseLeave: func(core.MouseEvent) { report("leave"); wide.Set(false) },
							OnPress:      func(core.PressEvent) { report("press") },
						}},
					}
				}).Show()
			})
			surface := app.Surface("id:bar")
			surface.Press("id:chip")
			time.Sleep(500 * time.Millisecond) // past the pick that follows the panel's last frame
			var got []string
			for len(events) > 0 {
				got = append(got, <-events)
			}
			if want := []string{"enter", "press"}; !slices.Equal(got, want) {
				t.Fatalf("a press that never left the chip reported %q, want %q", got, want)
			}
		})
	}
}
