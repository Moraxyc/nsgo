package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

// exits is a card in a Presence: hidden, it stays until its motion's exit
// ends, which the card plays itself.
func exits(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	shown := core.NewSignal(cx, true)
	tone := motionTones[1]
	return Card{Title: tr.AnimExits(), Description: tr.AnimWhatARegionHeldLeaves(), Children: []core.Node{
		core.VStack(
			core.Style{Height: core.Pt(96), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			core.Presence{When: shown.Get, Then: func(cx *core.Scope) core.Node {
				enter := core.FadeInUp.Spec()
				m := core.NewMotion(cx, &enter)
				m.Exit(core.FadeOutDown.Spec())
				return core.View{
					TestID: "exit-card",
					Style:  core.Style{Height: core.Pt(56), Padding: core.Symmetric(0, 20), CornerRadius: 14, BorderCurve: core.BorderCurveContinuous, JustifyContent: core.JustifyCenter, Position: core.Absolute, Background: tone, Animated: m.Style()},
					StyleFunc: func() core.Style {
						return core.Style{Shadows: fin.Knob().Shadows}
					},
					Children: []core.Node{
						core.Text{Content: tr.AnimChangesSaved(), Style: core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold}, StyleFunc: func() core.Style { return core.Style{Color: onTone(cx)()} }},
					},
				}
			}},
		),
		APILine{Label: tr.AnimLeavesWithItsOwnMotion(), Names: "Presence · Scope.OnExit · Motion.Exit"},
		ui.Cell{Child: core.Dynamic(func(*core.Scope) core.Node {
			l := tr.AnimHide()
			if !shown.Get() {
				l = tr.AnimShow()
			}
			return ui.Button{Text: l, TestID: "exit-toggle", Variant: ui.ButtonSecondary, OnPress: func() { toggled(shown) }}
		})},
	}}
}

// sharedElements are tiles that open into a panel: the panel and its tile
// share a MatchID, so the tile grows into it.
func sharedElements(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	open := core.NewSignal(cx, -1)
	shared := new(core.Ref)
	choose := func(i int) {
		shared.AnimateLayout(core.LayoutSpringPreset)
		open.Set(i)
	}
	const tiles = 4
	tile := func(i int, style core.Style, onPress func()) core.Node {
		v := core.View{
			TestID:  "tile-" + itoa(i),
			OnPress: func(core.PressEvent) { onPress() },
			Style:   core.Style{CornerRadius: 12, BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Background: motionTones[i%len(motionTones)]}.Merge(style),
			StyleFunc: func() core.Style {
				return core.Style{Shadows: fin.Knob().Shadows}
			},
			Children: []core.Node{
				core.Text{Content: itoa(i + 1), Style: core.Style{FontSize: 15, FontWeight: core.FontWeightSemibold}, StyleFunc: func() core.Style { return core.Style{Color: onTone(cx)()} }},
			},
		}
		v.MatchID = "tile-" + itoa(i)
		return v
	}
	return Card{Title: tr.AnimSharedElements(), Description: tr.AnimViewsOfOneMatchIDAreOne(), Children: []core.Node{
		core.View{Ref: shared, Style: core.Style{Gap: 10}, Children: []core.Node{
			core.VStack(
				core.Style{},
				core.Dynamic(func(*core.Scope) core.Node {
					i := open.Get()
					if i < 0 {
						return nil
					}
					return tile(i, core.Style{Height: core.Pt(120)}, func() { choose(-1) })
				}),
			),
			core.HStack(
				core.Style{AlignItems: core.AlignStretch, Gap: 10},
				core.Dynamic(func(*core.Scope) core.Node {
					shown := open.Get()
					var row []core.Node
					for i := range tiles {
						if i != shown {
							row = append(row, tile(i, core.Style{Width: core.Pt(48), Height: core.Pt(48)}, func() { choose(i) }))
						}
					}
					return core.Group(row)
				}),
			),
		}},
		APILine{Label: tr.AnimATileOpensIntoItsPanel(), Names: "View.MatchID · Ref.AnimateLayout"},
	}}
}

// resistingDrags is a knob a drag moves along a track, resisted past its
// ends by a node on the frame clock, and sprung back into it on release.
func resistingDrags(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	fin := ui.FinOf(cx)
	const reach, knob = 80, 44
	x := core.NewAnimatedValue(cx, 0)
	shown := core.Resist(x, -reach, reach, 160)
	knobView := core.View{
		TestID:    "resist-knob",
		Style:     core.Style{Width: core.Pt(knob), Height: core.Pt(knob), CornerRadius: knob / 2, Position: core.Absolute, Animated: &core.AnimatedStyle{TranslateX: shown}, Background: core.ColorAccent},
		StyleFunc: func() core.Style { return fin.Knob().Style() },
	}
	knobView.PanValues = core.AnimatedXY{X: x}
	knobView.OnPan = func(e core.PanEvent) {
		if e.Phase == core.GestureEnded || e.Phase == core.GestureCancelled {
			to := min(max(float64(e.Values.X), -reach), reach)
			ui.Spring(cx, x, to, core.SpringConfig{Stiffness: 320, Damping: 26, Velocity: float64(e.Velocity.X)})
		}
	}
	return Card{Title: tr.AnimResistingDrags(), Description: tr.AnimADragSlowsPastItsEnds(), Children: []core.Node{
		core.VStack(
			core.Style{Height: core.Pt(72), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			core.View{Style: core.Style{Width: core.Pt(2*reach + knob), Height: core.Pt(knob), CornerRadius: knob / 2, Background: ui.ColorRaised, BorderWidth: 1, BorderColor: core.ColorBorder}},
			knobView,
		),
		APILine{Label: tr.AnimOnTheFrameClockNoCommits(), Names: "Resist · PanValues"},
	}}
}
