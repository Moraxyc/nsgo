package main

import (
	"slices"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

// What sets a component's props beside it: knobs, each named after the
// prop it sets, in a Playground's card or the panel of a stagePage.

// knobSliderWidth is how wide a numberKnob's slider is.
const knobSliderWidth core.Points = 180

// formWidth is the most a Fill form takes of its stage, centered in it.
const formWidth core.Points = 360

// stageWidth is the narrowest pane that fits a stagePage's panel beside
// its stage.
const stageWidth core.Points = 760

// Knob is a control under Name, the API it sets. The control fills what
// the name leaves, unless Tight.
type Knob struct {
	Name    string
	Tight   bool
	Control core.Node
}

// Render implements core.Node.
func (k Knob) Render(cx *core.Scope) core.Node {
	if cx.Env().Idiom() == core.IdiomPhone {
		return ui.FormRow{Title: k.Name, Control: k.Control, MinHeight: 48, TestID: "control-" + k.Name}
	}
	align := core.AlignStretch
	if k.Tight {
		align = core.AlignEnd
	}
	ctrl := core.VStack(core.Style{FlexGrow: 1, MinWidth: core.Pt(0), AlignItems: align}, k.Control)
	return core.HStack(
		core.Style{Gap: 12, MinHeight: core.Pt(28)},
		core.VStack(core.Style{FlexShrink: core.NoShrink, MinWidth: core.Pt(88)}, API{Text: k.Name}),
		ctrl,
	)
}

// boolKnob sets a boolean prop.
func boolKnob(name string, s *core.Signal[bool]) core.Node {
	return Knob{Name: name, Tight: true, Control: ui.Switch{Checked: s.Get, OnChange: s.Set, Label: name, TestID: "switch-" + name, Size: ui.SizeSmall}}
}

// choiceKnob sets a prop to one of options: small tabs at the row's end
// while they fit one, else a select.
func choiceKnob[T comparable](name string, s *core.Signal[T], options ...ui.Option[T]) core.Node {
	if len(options) > 4 {
		return Knob{Name: name, Control: ui.Select[T]{Label: name, TestID: "knob-" + name, Options: options, Value: s.Get, OnChange: s.Set, Style: core.Style{Width: core.Pct(100)}}}
	}
	return Knob{Name: name, Tight: true, Control: ui.Tabs[T]{Size: ui.SizeSmall, Label: name, TestID: "knob-" + name, Options: options, Value: s.Get, OnChange: s.Set,
		Style: core.Style{AlignSelf: core.AlignEnd}}}
}

// numberKnob sets a number from lo to hi, step by step: its value, then a
// slider at the row's end.
func numberKnob(name string, s *core.Signal[float64], lo, hi, step float64) core.Node {
	return Knob{Name: name, Tight: true, Control: core.Func(func(cx *core.Scope) core.Node {
		return core.HStack(
			core.Style{Gap: 8, MaxWidth: core.Pct(100)},
			core.Text{ContentFunc: core.Format("%.4g", s), Style: core.Style{FontSize: 12, TextAlign: core.TextAlignEnd, FontVariant: core.FontTabularNums, MinWidth: core.Pt(32), Color: core.ColorTextMuted}},
			ui.Slider{Label: name, Min: lo, Max: hi, Step: step, Value: s.Get, OnChange: s.Set, Style: core.Style{Width: core.Pt(knobSliderWidth), FlexShrink: core.Shrink(1)}},
		)
	})}
}

// stageRow lays a stage's variants side by side, on more rows where they do
// not fit.
// axisKnob picks a track's direction.
func axisKnob(axis *core.Signal[base.Axis]) core.Node {
	return choiceKnob("Axis", axis, options([]base.Axis{base.Horizontal, base.Vertical}, "Horizontal", "Vertical")...)
}

// alongAxis is a track's style for a stage: a vertical one 160 pt high,
// centered as stageRow centers.
func alongAxis(axis base.Axis, track func(core.Style) core.Node) core.Node {
	if axis != base.Vertical {
		return track(core.Style{})
	}
	return stageRow(track(core.Style{Height: core.Pt(160)}))
}

func stageRow(variants ...core.Node) core.Node {
	return core.HStack(core.Style{Wrap: core.Wrap, JustifyContent: core.JustifyCenter, Gap: 12}, variants...)
}

// stageRows stacks what is a row wide itself, such as a group of tabs, each
// centered on a row of its own.
func stageRows(forms ...core.Node) core.Node {
	rows := make([]core.Node, len(forms))
	for i, f := range forms {
		rows[i] = stageRow(f)
	}
	return core.VStack(core.Style{Gap: 12}, rows...)
}

// sizes are a component's sizes, small to large, each labeled by its name.
var sizes = options([]ui.Size{ui.SizeSmall, ui.SizeDefault, ui.SizeLarge}, "Small", "Default", "Large")

// options are a choiceKnob's options, each labeled by the value's name.
func options[T comparable](values []T, names ...string) []ui.Option[T] {
	out := make([]ui.Option[T], len(values))
	for i, v := range values {
		out[i] = ui.Option[T]{Value: v, Label: names[i]}
	}
	return out
}

// Form is a form of a component on a Playground's stage. Stage builds it,
// again whenever a signal it reads changes, and Sizes, when set, a row of
// its sizes under it. It centers on the stage; Fill gives what has no width
// of its own formWidth to stretch across, and Start stretches it across the
// whole stage from the top instead, for what lists its results downward.
type Form struct {
	Name  string
	Fill  bool
	Start bool
	Stage func() core.Node
	Sizes func() core.Node
}

// Playground is a card of a component, edge to edge, above the knobs that
// set its props. Stage is its ui form, Title, Fill and Start being that
// form's, and Base, when set, its form in package base, on a tab of its own
// beside ui's, which comes first. BaseKnobs set the props base has on both
// forms, and a hairline keeps Knobs, ui's own, under them. Stage shows every
// variant at the default size; Sizes, a row under it, shows every size of
// the default variant. Event, when set, is the last thing the forms
// reported, under them, for what shows no change of its own.
type Playground struct {
	Title     string
	Note      string
	UIOnly    bool
	Fill      bool
	Start     bool
	Base      Form
	Stage     func() core.Node
	Sizes     func() core.Node
	BaseKnobs []core.Node
	Knobs     []core.Node
	Event     func() string
	// Adapt names the ways of ui.Adapt the component follows: each gets a
	// knob after Knobs, and the styled stage is built as they say.
	Adapt adaptWays
}

// adaptWays are ways of ui.Adapt, as bits.
type adaptWays uint8

const (
	adaptTouch adaptWays = 1 << iota
	adaptCompact
	adaptSystem
)

// adaptModes are a way's modes, as its knob offers them.
func adaptModes[M ~uint8]() []ui.Option[M] {
	return []ui.Option[M]{{Value: 0, Label: "Off"}, {Value: 1, Label: "Auto"}, {Value: 2, Label: "On"}}
}

// adapt gives p's knobs those of the ways p.Adapt names, and p's stage and
// sizes the ui.Adapt they set, built again as one changes.
func (p *Playground) adapt(cx *core.Scope) {
	if p.Adapt == 0 {
		return
	}
	defaults := ui.AdaptOf(cx)
	touch, compact, system := core.NewSignal(cx, defaults.Touch), core.NewSignal(cx, defaults.Compact), core.NewSignal(cx, defaults.System)
	knobs := slices.Clone(p.Knobs)
	if p.Adapt&adaptTouch != 0 {
		knobs = append(knobs, choiceKnob("Touch", touch, adaptModes[ui.TouchMode]()...))
	}
	if p.Adapt&adaptCompact != 0 {
		knobs = append(knobs, choiceKnob("Compact", compact, adaptModes[ui.CompactMode]()...))
	}
	if p.Adapt&adaptSystem != 0 {
		knobs = append(knobs, choiceKnob("System", system, adaptModes[ui.SystemMode]()...))
	}
	p.Knobs = knobs
	adapted := func(build func() core.Node) func() core.Node {
		if build == nil {
			return nil
		}
		return func() core.Node {
			a := ui.Adapt{Touch: touch.Get(), Compact: compact.Get(), System: system.Get()}
			// Built here, where the knobs it reads are tracked, and shown under a.
			node := build()
			return core.Func(func(cx *core.Scope) core.Node {
				ui.SetAdapt(cx, a)
				return node
			})
		}
	}
	p.Stage, p.Sizes = adapted(p.Stage), adapted(p.Sizes)
}

// Render implements core.Node.
func (p Playground) Render(cx *core.Scope) core.Node {
	phone := cx.Env().Idiom() == core.IdiomPhone
	if phone {
		ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	}
	p.adapt(cx)
	hairline := core.View{Style: core.Style{Height: core.Pt(1), Background: ui.ColorLine}}
	form := Form{Name: p.Title, Fill: p.Fill, Start: p.Start, Stage: p.Stage, Sizes: p.Sizes}
	stages := []core.Node{form.stage("")}
	var actions []core.Node
	if p.Base.Stage != nil {
		base := core.NewSignal(cx, false)
		actions = []core.Node{
			ui.Tabs[bool]{Size: ui.SizeSmall, Label: p.Title + " package", TestID: "package-" + p.Title,
				Options: []ui.Option[bool]{{Value: false, Label: locales.For(cx).Styled()}, {Value: true, Label: "Base"}}, Value: base.Get, OnChange: base.Set},
		}
		stages = []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				if base.Get() {
					return p.Base.stage("")
				}
				return form.stage("")
			}),
		}
	}
	if p.Event != nil {
		stages = append(stages, hairline, eventLine(cx, p.Event))
	}
	knobs := slices.Clone(p.BaseKnobs)
	card := Card{Title: p.Title, Description: p.Note, UIOnly: p.UIOnly, Actions: actions, Flush: true, Children: stages}
	if phone && len(knobs)+len(p.Knobs) > 0 {
		return core.VStack(core.Style{Gap: 10}, card, ui.FormSection{TestID: "controls-" + p.Title, Children: append(knobs, p.Knobs...)})
	}
	if len(knobs) > 0 && len(p.Knobs) > 0 {
		knobs = append(knobs, core.View{Style: core.Style{Height: core.Pt(1), Margin: core.Symmetric(4, 0), Background: ui.ColorLine}})
	}
	knobs = append(knobs, p.Knobs...)
	if len(knobs) > 0 {
		card.Footer = []core.Node{core.VStack(core.Style{Gap: 2}, knobs...)}
	}
	return card
}

// stage is the form on the pixel grid, with caption in its corner when it
// shares a panel with another form.
func (f Form) stage(caption string) core.Node {
	s := core.Style{MinHeight: core.Pt(96), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8, Padding: core.All(16)}
	// As wide as the form, which then centers even if it starts itself.
	box := core.Style{MaxWidth: core.Pct(100), AlignItems: core.AlignCenter, Gap: 16}
	if f.Fill {
		box = core.Style{Width: core.Pct(100), MaxWidth: core.Pt(formWidth), AlignItems: core.AlignStretch, Gap: 16}
	}
	if f.Start {
		s.AlignItems, s.JustifyContent = core.AlignStretch, core.JustifyStart
		box = core.Style{AlignItems: core.AlignStretch, Gap: 16}
	}
	rows := []core.Node{core.Dynamic(func(*core.Scope) core.Node { return f.Stage() })}
	if f.Sizes != nil {
		rows = append(rows, core.Dynamic(func(*core.Scope) core.Node { return f.Sizes() }))
	}
	children := []core.Node{core.View{TestID: "form-" + f.Name, Style: box, Children: rows}}
	if caption != "" {
		s.Padding.Top = 30
		cap := core.VStack(core.Style{Position: core.Absolute, Top: core.Pt(8), Left: core.Pt(14)}, API{Text: caption})
		cap.PointerEvents = core.PointerEventsNone
		children = append(children, cap)
	}
	return PixelGrid{TestID: "stage-" + f.Name, Style: s, Children: children}
}

// panelStage is the form's stage in a stagePage's panel, bordered as a
// card's stages are by their card.
func (f Form) panelStage(cx *core.Scope, caption string) core.Node {
	return core.VStack(
		core.Style{CornerRadius: ui.RadiusInset, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden, BorderWidth: 1, BorderColor: core.ColorBorder},
		f.stage(caption),
	)
}

// eventLine is the last event a playground's forms reported, a dash until
// there is one.
func eventLine(cx *core.Scope, last func() string) core.Node {
	tr := locales.For(cx)
	return core.HStack(
		core.Style{Gap: 8, Padding: core.Symmetric(8, 16)},
		core.Text{Content: tr.LastEvent(), Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}},
		core.Text{ContentFunc: func() string {
			if e := last(); e != "" {
				return e
			}
			return "—"
		}, TestID: "last-event", MaxLines: 1, Style: core.Style{FontSize: 12, FontFamily: ui.Mono, FlexShrink: core.Shrink(1), Color: core.ColorText}},
	)
}

// wideStage reports whether the pane fits a stagePage's panel beside its
// stage.
func (g *gallery) wideStage() bool {
	if g.desktop() {
		return g.paneWidth() >= stageWidth
	}
	return g.env.Window().Width >= stageWidth
}

// stagePage is a complex component's page: the component fills it and the
// panel, which scrolls on its own, sets its options, beside it where the
// pane is wide enough and under it where not.
func stagePage(cx *core.Scope, stage core.Node, panel ...core.Node) core.Node {
	return core.View{
		Style: fillPage.Merge(core.Style{Background: core.ColorBackground}),
		StyleFunc: func() core.Style {
			if shell.wideStage() {
				return core.Style{Direction: core.Row}
			}
			return core.Style{Direction: core.Column}
		},
		Children: []core.Node{
			core.View{
				TestID: "stage",
				Style:  core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinHeight: core.Pt(240), MinWidth: core.Pt(0)},
				StyleFunc: func() core.Style {
					// The panel beside it scrolls to the page's edge, so only the
					// stage keeps the page's margin there.
					margin := core.Edges{Top: 16, Right: 16, Left: 16}
					if shell.wideStage() {
						margin = core.Edges{Top: 16, Bottom: 16, Left: 16}
					}
					return core.Style{Margin: margin}
				},
				Children: []core.Node{stage},
			},
			core.Scroll{TestID: "stage-panel", StyleFunc: func() core.Style {
				if shell.wideStage() {
					return core.Style{Width: core.Pt(332), FlexShrink: core.NoShrink}
				}
				return core.Style{MaxHeight: core.Pt(312), FlexShrink: core.NoShrink}
			}, Children: []core.Node{core.VStack(core.Style{Padding: core.All(16), Gap: 12}, panel...)}},
		},
	}
}

// statusLine is a value a page reads back, after its label.
func statusLine(cx *core.Scope, label, id string, value func() string) core.Node {
	return core.HStack(
		core.Style{AlignItems: core.AlignStretch, Gap: 8, Padding: core.Symmetric(4, 0)},
		core.Text{Content: label, Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}},
		core.Text{ContentFunc: value, TestID: id, Style: core.Style{FlexGrow: 1, FontSize: 12, FontFamily: ui.Mono, TextAlign: core.TextAlignEnd, Color: core.ColorText}},
	)
}
