// Command a11ycanvas is the fixture for the release-gate screen-reader checklist in docs/architecture/accessibility.md: one Canvas draws the checklist's CanvasNode controls (an adjustable slider, a tri-state checkbox, a disclosure button, a disabled button, polite and assertive live regions, a busy status and a scroll/dismiss group), and the buttons under it change them the way the checklist asks: update the live regions, toggle busy, move a node, add or remove one, and move screen-reader focus to the slider. On macOS, enter the canvas with VO+Shift+Down to reach its nodes. A second canvas has no OnAccessibilityAction, for the center-press fallback.
package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func main() { nsgo.Run(Root, nsgo.WindowSize(420, 640)) }

func Root(cx *core.Scope) core.Node {
	var hud core.Ref
	volume := core.NewSignal(cx, float32(50))
	checked := core.NewSignal(cx, core.CheckedMixed)
	expanded := core.NewSignal(cx, core.ExpandedFalse)
	score := core.NewSignal(cx, 100)
	alert := core.NewSignal(cx, "")
	feedX := core.NewSignal(cx, core.Points(10))
	extra := core.NewSignal(cx, false)
	last := core.NewSignal(cx, "none")
	pressed := core.NewSignal(cx, 0)
	busy := core.NewSignal(cx, true)

	font := core.Font{Size: 13}
	box := func(d *core.Drawing, b core.Bounds, fill core.Color, text string) {
		d.SetFillColor(fill).FillRect(float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height))
		d.SetFillColor(core.ColorText).SetTextBaseline(core.BaselineMiddle).
			FillText(text, float32(b.Origin.X)+8, float32(b.Origin.Y+b.Size.Height/2), font)
	}
	at := func(x, y, w core.Points) core.Bounds {
		return core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: w, Height: 28}}
	}

	canvas := core.Canvas{
		TestID: "hud",
		Ref:    &hud,
		Label:  "Mixer",
		Style:  core.Style{Width: core.Pt(360), Height: core.Pt(324)},
		Draw: func(d *core.Drawing, _ core.Size) {
			fill := ui.Alpha(core.ColorAccent, 0.15)
			v := volume.Get()
			b := at(10, 10, 220)
			box(d, b, fill, fmt.Sprintf("Master volume %.0f%%", v))
			d.Node(core.CanvasNode{ID: "volume", Bounds: b, Role: core.RoleAdjustable, Label: "Master volume",
				Hint: "Swipe up or down to change volume", Value: v, Min: 0, Max: 100, Step: 10, ValueText: fmt.Sprintf("%.0f%%", v), Orientation: core.AccessibilityHorizontal})

			b = at(10, 44, 220)
			box(d, b, fill, "Audio channels "+map[core.CheckedState]string{core.CheckedMixed: "(mixed)", core.CheckedTrue: "(on)", core.CheckedFalse: "(off)"}[checked.Get()])
			d.Node(core.CanvasNode{ID: "mute", Bounds: b, Role: core.RoleCheckbox, Label: "Audio channels", Checked: checked.Get()})

			b = at(10, 78, 220)
			box(d, b, fill, "Graphics "+map[bool]string{true: "▾", false: "▸"}[expanded.Get() == core.ExpandedTrue])
			d.Node(core.CanvasNode{ID: "menu", Bounds: b, Role: core.RoleButton, Label: "Graphics", Expanded: expanded.Get()})

			b = at(10, 112, 220)
			box(d, b, ui.Alpha(core.ColorTextMuted, 0.15), "Continue (disabled)")
			d.Node(core.CanvasNode{ID: "locked", Bounds: b, Role: core.RoleButton, Label: "Continue", Disabled: true})

			b = at(10, 146, 220)
			box(d, b, fill, fmt.Sprintf("Score %d", score.Get()))
			d.Node(core.CanvasNode{ID: "score", Bounds: b, Role: core.RoleStatus, Label: "Score",
				ValueText: fmt.Sprint(score.Get()), Live: core.LiveRegionPolite})

			b = at(10, 180, 220)
			box(d, b, ui.Alpha(core.ColorDanger, 0.15), "Alert: "+alert.Get())
			d.Node(core.CanvasNode{ID: "alert", Bounds: b, Role: core.RoleAlert, Label: alert.Get(), Live: core.LiveRegionAssertive})

			b = at(feedX.Get(), 214, 160)
			box(d, b, fill, "Combat log")
			d.Node(core.CanvasNode{ID: "feed", Bounds: b, Role: core.RoleGroup, Label: "Combat log",
				Actions: core.CanvasActionScroll | core.CanvasActionDismiss})

			b = at(10, 282, 220)
			box(d, b, fill, "Sync "+map[bool]string{true: "(saving…)", false: "(saved)"}[busy.Get()])
			d.Node(core.CanvasNode{ID: "sync", Bounds: b, Role: core.RoleStatus, Label: "Sync", Busy: busy.Get()})

			if extra.Get() {
				b = at(10, 248, 160)
				box(d, b, fill, "Bonus round")
				d.Node(core.CanvasNode{ID: "bonus", Bounds: b, Role: core.RoleButton, Label: "Bonus round"})
			}
		},
		OnAccessibilityAction: func(ev core.CanvasActionEvent) {
			last.Set(ev.NodeID + " " + string(ev.Action))
			switch ev.NodeID {
			case "volume":
				switch ev.Action {
				case core.ActionIncrement:
					volume.Set(min(volume.Get()+10, 100))
				case core.ActionDecrement:
					volume.Set(max(volume.Get()-10, 0))
				}
			case "mute":
				if ev.Action == core.ActionActivate {
					next := core.CheckedTrue
					if checked.Get() == core.CheckedTrue {
						next = core.CheckedFalse
					}
					checked.Set(next)
				}
			case "menu":
				if ev.Action == core.ActionActivate {
					next := core.ExpandedTrue
					if expanded.Get() == core.ExpandedTrue {
						next = core.ExpandedFalse
					}
					expanded.Set(next)
				}
			}
		},
	}

	fallback := core.Canvas{
		TestID:  "plain",
		Style:   core.Style{Width: core.Pt(360), Height: core.Pt(44)},
		OnPress: func(core.PressEvent) { pressed.Update(func(n int) int { return n + 1 }); last.Set("plain press") },
		Draw: func(d *core.Drawing, _ core.Size) {
			b := at(10, 8, 220)
			box(d, b, ui.Alpha(core.ColorAccent, 0.15), fmt.Sprintf("Plain button (%d)", pressed.Get()))
			d.Node(core.CanvasNode{ID: "plain", Bounds: b, Role: core.RoleButton, Label: "Plain button"})
		},
	}

	button := func(id, text string, press func()) core.Node {
		return ui.Button{Text: text, TestID: id, OnPress: press}
	}
	return core.VStack(
		core.Style{Width: core.Pct(100), Height: core.Pct(100), Gap: 10, Padding: core.All(16),
			Background: core.ColorBackground, Color: core.ColorText},
		canvas,
		fallback,
		core.HStack(core.Style{Wrap: core.Wrap, Gap: 8, AlignItems: core.AlignStretch},
			button("bump", "Score +10", func() { score.Update(func(n int) int { return n + 10 }) }),
			button("warn", "Raise alert", func() { alert.Set(fmt.Sprintf("Low health %d", score.Get())) }),
			button("move", "Move log", func() { feedX.Update(func(x core.Points) core.Points { return 200 - x + 10 }) }),
			button("toggle", "Add/remove bonus", func() { extra.Update(func(b bool) bool { return !b }) }),
			button("busy", "Toggle busy", func() { busy.Update(func(b bool) bool { return !b }) }),
			button("focus", "Focus volume", func() { hud.SetAccessibilityFocusNode("volume") }),
		),
		core.Text{TestID: "last", ContentFunc: core.Format("Last action: %s", last)},
	)
}
