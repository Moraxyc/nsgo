package chat

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// chatEffortTransition is how long the motion takes to settle on a level.
const chatEffortTransition = 900 * time.Millisecond

// chatEffortFrame is how far the trigger's clock steps: its icon is always
// shown, and its halo breathes and its blocks drift slowly.
const chatEffortFrame = 0.033

// The bar's geometry.
const (
	chatEffortBar     core.Points = 18
	chatEffortNameGap core.Points = 8
	chatEffortName    core.Points = 16
	chatEffortPadding core.Points = 14
	chatEffortMinGap  core.Points = 12
)

// The motion's programs, decoded from precompiled IR when an effort picker first shows.
// Builds tagged nsgo_noshader omit shader support; loadEffortShader returns nil
// on errors.ErrUnsupported so EffortPicker degrades cleanly.
var (
	chatEffortPanel = sync.OnceValue(func() *core.ShaderProgram { return loadEffortShader(chatEffortPanelIR) })
	chatEffortIcon  = sync.OnceValue(func() *core.ShaderProgram { return loadEffortShader(chatEffortIconIR) })
)

func loadEffortShader(ir []byte) *core.ShaderProgram {
	p, err := core.LoadShaderIR(ir)
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return nil
		}
		panic(err)
	}
	return p
}

// EffortPicker is a chip with an icon, the selected level's name and a
// caret, for the composer's Accessory, that opens a panel with the name
// and a bar above the levels' names, spread from edge to edge; each level
// fills the bar to the end of its name. Pressing or dragging across the
// bar or the names, or the arrows, Home and End, choose a level and keep
// the panel open. The panel widens to fit the names.
//
// The stronger the level, the livelier all three: the icon turns violet
// and gains a breathing halo, then streams blocks of data outward; the
// bar's violet fill gains a glint, then streaming blocks, a glow, flowing
// colors, sparkles and rising sparks; the panel gains a violet wash, then
// drifting aurora, floating motes and a turning border. They are shaders
// on the platform's clock, each fading in or out as the level changes.
// Reduced motion keeps them still.
type EffortPicker struct {
	// Label names the trigger and the bar, and heads the panel; Tooltip is
	// the trigger's hover text, Label when nil.
	Label   string
	Tooltip func() string
	Icon    func() *core.SVG
	// Levels run from the weakest to the strongest; only their ID and
	// Label are used.
	Levels   []Option
	Selected func() string
	OnChange func(id string)
	// Off makes the first level turn reasoning off: the bar empties and
	// the icon dims.
	Off bool
	// Width is the panel's, 260 when 0.
	Width  core.Points
	TestID string
}

// Render implements core.Node.
func (p EffortPicker) Render(cx *core.Scope) core.Node {
	n := len(p.Levels)
	if n == 0 {
		return nil
	}
	open := core.NewSignal(cx, false)
	selected := func() int {
		if p.Selected != nil {
			v := p.Selected()
			for i, o := range p.Levels {
				if o.ID == v {
					return i
				}
			}
		}
		return 0
	}
	off := func() bool { return p.Off && selected() == 0 }
	level := func() string { return p.Levels[selected()].Label }
	iconProg := chatEffortIcon()
	var motion *chatEffortMotion
	if iconProg != nil {
		motion = newChatEffortMotion(cx, func() float64 { return chatEffortStrength(selected(), n, p.Off) }, off, selected, open.Get)
	}
	ink := func() core.Color {
		s := float32(chatEffortStrength(selected(), n, p.Off))
		c := ui.Mix(core.ColorTextMuted, chatEffortInk(cx, s), min(1, s*1.5))
		if off() {
			c = ui.Alpha(c, 0.5)
		}
		return c
	}
	chip := Chip{TextFunc: level, Caret: true, Active: open.Get, Leading: func(cx *core.Scope, size core.Points) core.Node {
		children := []core.Node{core.Icon{
			SVGFunc:   p.Icon,
			Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12)},
			StyleFunc: func() core.Style { return core.Style{Color: ink()} },
		}}
		if iconProg != nil {
			children = []core.Node{
				core.Shader{Program: iconProg, Style: core.Style{Position: core.Absolute, Top: core.Pt(-8), Left: core.Pt(-8), Width: core.Pt(30), Height: core.Pt(30)},
					Uniforms: core.Uniforms{"Strength": motion.strength, "Clock": core.Sub(motion.clock, core.Mod(motion.clock, core.Constant(chatEffortFrame))), "Lively": motion.lively()}},
				children[0],
			}
		}
		return core.View{Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: children}
	}}
	style, states := chip.shape()
	trigger := base.Popover{Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) }, Placement: core.PlaceTop, Align: core.AlignStart, Offset: 4, Margin: 8,
		Style: style, StyleFunc: states, Trigger: core.Group(chip.face(cx)), Label: p.Label, PopupLabel: p.Label, TestID: p.TestID, PopupStyleFunc: chatPopup(cx),
		PopupStyle: core.Style{Padding: core.All(0), MaxWidth: core.Pt(480)},
		Children:   []core.Node{core.Func(func(cx *core.Scope) core.Node { return p.panel(cx, motion, selected) })}}
	tooltip := p.Tooltip
	if tooltip == nil {
		tooltip = constant(p.Label)
	}
	trigger.Tooltip = chatTooltip(cx, tooltip)
	return trigger
}

// panel is the open panel: the wash, the heading and the bar over a shader
// that fills it.
func (p EffortPicker) panel(cx *core.Scope, motion *chatEffortMotion, selected func() int) core.Node {
	n := len(p.Levels)
	// Names keep their selected weight's room, so selecting one does not
	// move the others.
	slots := make([]core.Points, n)
	total := core.Points(0)
	nameFont := core.Font{Size: 11.5 * core.Points(cx.Env().FontScale()), Weight: ui.Semibold}
	for i, o := range p.Levels {
		slots[i] = core.Points(math.Ceil(float64(cx.MeasureText(o.Label, nameFont).Width))) + 1
		total += slots[i]
	}
	width := p.Width
	if width <= 0 {
		width = 260
	}
	width = max(width, total+core.Points(n-1)*chatEffortMinGap+2*chatEffortPadding)
	inner := width - 2*chatEffortPadding
	// Each level's fill ends where its name does; Off fills nothing.
	ends := make([]float64, n)
	stops := make([]float64, n)
	gap := core.Points(0)
	if n > 1 {
		gap = (inner - total) / core.Points(n-1)
	}
	u := core.Points(0)
	for i := range n {
		stops[i], ends[i] = float64(i), float64((u+slots[i])/inner)
		u += slots[i] + gap
	}
	ends[n-1] = 1
	if p.Off {
		ends[0] = 0
	}
	panelProg := chatEffortPanel()
	var fill core.AnimatedNode
	var bar *core.Signal[core.Bounds]
	if panelProg != nil && motion != nil {
		index := core.NewAnimatedValue(cx, float64(core.Untracked(cx, selected)))
		cx.Effect(func() {
			to := selected()
			cx.StartAnimation(core.Timing(index, float64(to), core.TimingConfig{Duration: chatEffortTransition * 2 / 3, Easing: ui.EaseOutCubic}), nil)
		})
		fill = core.Interpolate(index, core.Interpolation{Input: stops, Output: ends})
		bar = core.NewSignal(cx, core.Bounds{})
	}
	hovered := core.NewSignal(cx, false)
	choose := func(i int) {
		if i >= 0 && i < n && i != core.Untracked(cx, selected) && p.OnChange != nil {
			p.OnChange(p.Levels[i].ID)
		}
	}
	names := make([]core.Node, n)
	for i, o := range p.Levels {
		align := core.TextAlignCenter
		switch i {
		case 0:
			align = core.TextAlignStart
		case n - 1:
			align = core.TextAlignEnd
		}
		names[i] = core.Text{Content: o.Label, MaxLines: 1, Style: core.Style{Width: core.Pt(slots[i]), FontSize: 11.5, LineHeight: chatEffortName, TextAlign: align},
			StyleFunc: func() core.Style {
				if selected() == i {
					return core.Style{Color: core.ColorText, FontWeight: ui.Semibold}
				}
				return core.Style{Color: core.ColorTextMuted}
			}}
	}
	focus := &core.Ref{}
	if !ui.Touch(cx) {
		cx.Post(focus.Focus)
	}
	number := func(v float64) func() float64 { return func() float64 { return v } }
	full := core.Style{Width: core.Pct(100), Height: core.Pct(100)}
	// The bar is the panel's shader: of the slider it takes the behavior,
	// over the whole of the bar and the names, and the names as a mark.
	slider := base.Slider{TestID: p.testID("-bar"), ThumbRef: focus, Label: p.Label, Min: number(0), Max: number(float64(n - 1)), Step: number(1),
		Value:     func() base.SliderValue { return base.SingleValue(float64(selected())) },
		OnChange:  func(v base.SliderValue) { choose(int(v.End)) },
		ValueText: func(v float64) string { return p.Levels[int(v)].Label },
		Style:     full, TrackStyle: full, IndicatorStyle: full,
		ThumbStyle: core.Style{Width: core.Pt(1), Height: core.Pt(chatEffortBar)},
		Marks: []core.Node{core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Direction: core.Row, JustifyContent: core.JustifySpaceBetween},
			Children: names}}}
	control := core.View{
		OnMouseEnter: func(core.MouseEvent) { hovered.Set(true) },
		OnMouseLeave: func(core.MouseEvent) { hovered.Set(false) },
		Style:        core.Style{Width: core.Pt(inner), Height: core.Pt(chatEffortBar + chatEffortNameGap + chatEffortName), CornerRadius: chatEffortBar / 2},
		Children:     []core.Node{slider}}
	if bar != nil {
		control.OnLayout = bar.Set
	} else {
		// Without shaders (nsgo_noshader), draw a static pill track and fill
		// behind the slider so the bar stays visible and interactive.
		fallback := core.View{
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Height: core.Pt(chatEffortBar), Direction: core.Row, CornerRadius: chatEffortBar / 2, Overflow: core.Hidden},
			StyleFunc: func() core.Style {
				alpha := float32(0.08)
				if hovered.Get() {
					alpha = 0.12
				}
				return core.Style{Background: ui.Alpha(core.ColorText, alpha)}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Height: core.Pct(100), CornerRadius: chatEffortBar / 2},
					StyleFunc: func() core.Style {
						i := selected()
						s := float32(chatEffortStrength(i, n, p.Off))
						return core.Style{Width: core.Pct(float32(ends[i] * 100)), Background: chatEffortInk(cx, s)}
					},
				},
			},
		}
		control.Children = []core.Node{fallback, slider}
	}
	label := core.Text{
		Content:  p.Label,
		MaxLines: 1,
		Style:    core.Style{FontSize: 12.5, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorText},
	}
	value := core.Text{
		ContentFunc: func() string { return p.Levels[selected()].Label },
		Style:       core.Style{FontSize: 12.5, FontWeight: ui.Semibold, FlexShrink: core.NoShrink},
		StyleFunc: func() core.Style {
			s := float32(chatEffortStrength(selected(), n, p.Off))
			if p.Off && selected() == 0 {
				return core.Style{Color: core.ColorTextMuted}
			}
			return core.Style{Color: chatEffortInk(cx, s)}
		},
	}
	header := core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{label, value}}
	children := []core.Node{header, control}
	if panelProg != nil && motion != nil {
		rtl := core.Untracked(cx, cx.Env().RTL)
		children = []core.Node{
			core.Shader{Program: panelProg, Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0)},
				Uniforms: core.Uniforms{"Fill": fill, "Strength": motion.strength, "Clock": motion.clock, "Lively": motion.lively(), "Rtl": chatFlag(rtl), "Radius": float64(ui.RadiusCard)},
				UniformsFunc: func() core.Uniforms {
					b := bar.Get()
					text := cx.ResolveColor(core.ColorText)
					rest := ui.Alpha(text, 0.08)
					if hovered.Get() {
						rest = ui.Alpha(text, 0.12)
					}
					return core.Uniforms{"Bar": []any{float64(b.Origin.X), float64(b.Origin.Y), float64(inner), float64(chatEffortBar)},
						"Rest": rest, "Dark": chatFlag(cx.Dark())}
				}},
			header,
			control,
		}
	}
	// The panel covers the popup's border, so the turning border meets the
	// glass's edge.
	return core.View{Style: core.Style{Width: core.Pt(width), Margin: core.All(-1), Padding: core.All(chatEffortPadding), Gap: 10, CornerRadius: ui.RadiusCard, Overflow: core.Hidden}, Children: children}
}

func (p EffortPicker) testID(suffix string) string {
	if p.TestID == "" {
		return ""
	}
	return p.TestID + suffix
}

func chatFlag(on bool) float64 {
	if on {
		return 1
	}
	return 0
}

// chatEffortMotion is the animated level the icon and the panel draw:
// values the platform moves, so changing the level blends the effects.
type chatEffortMotion struct {
	strength, clock *core.AnimatedValue
	still           bool
}

func (m *chatEffortMotion) lively() float64 { return chatFlag(!m.still) }

// newChatEffortMotion moves strength to its level's and keeps the clock
// running while something shows it: the panel, or the icon's halo. The
// clock's pace rises a little with the level, without moving what it drives.
func newChatEffortMotion(cx *core.Scope, strength func() float64, off func() bool, level func() int, open func() bool) *chatEffortMotion {
	m := &chatEffortMotion{strength: core.NewAnimatedValue(cx, core.Untracked(cx, strength)), clock: core.NewAnimatedValue(cx, 0), still: ui.ReduceMotion(cx)}
	cx.Effect(func() {
		to := strength()
		level()
		cx.StartAnimation(core.Timing(m.strength, to, core.TimingConfig{Duration: chatEffortTransition, Easing: ui.EaseOutCubic}), nil)
	})
	if m.still {
		return m
	}
	const hour = 3600
	var run *core.AnimationRun
	var seconds, pace float64
	var since time.Time
	stop := func() {
		if run != nil {
			run.Stop()
			run = nil
			seconds = math.Mod(seconds+cx.Now().Sub(since).Seconds()*pace, hour)
		}
	}
	cx.Effect(func() {
		s := float32(strength())
		show := open() && s > 0.001 || s > 0.4
		core.Untracked(cx, func() struct{} {
			stop()
			if show {
				pace, since = 1+0.8*float64(chatSmoothstep(0.6, 1, s)), cx.Now()
				m.clock.Set(seconds)
				run = cx.StartAnimation(core.Timing(m.clock, seconds+hour, core.TimingConfig{Duration: time.Duration(hour / pace * float64(time.Second)), Easing: linearEasing}), nil)
			}
			return struct{}{}
		})
	})
	return m
}

// chatEffortStrength places a level from 0, the weakest, or Off and the
// weakest after it, to 1, the strongest.
func chatEffortStrength(selected, n int, off bool) float64 {
	if off {
		selected, n = max(selected-1, 0), n-1
	}
	if n <= 1 {
		return 1
	}
	return float64(selected) / float64(n-1)
}

// chatEffortInk is readable violet text, warming toward fuchsia with
// strength.
func chatEffortInk(cx *core.Scope, strength float32) core.Color {
	if cx.Dark() {
		return ui.Mix(core.RGB(0xa78bfa), core.RGB(0xe879f9), 0.5*strength)
	}
	return ui.Mix(core.RGB(0x7c3aed), core.RGB(0xc026d3), 0.5*strength)
}

func chatSmoothstep(lo, hi, v float32) float32 {
	x := min(max((v-lo)/(hi-lo), 0), 1)
	return x * x * (3 - 2*x)
}
