package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Switch is an on and off switch in ui's look: base.Switch, the knob
// sliding across and the track changing color on the platform. As
// Adapt.System says, it is the platform's own switch where it has one:
// macOS's NSSwitch, iOS's UISwitch and, with SystemOn, Android's Material 3
// switch (core.SystemSwitch), sized as the system's; elsewhere, a watch
// included, it keeps ui's look. Label is what assistive technology reads.
type Switch struct {
	// Ref and LabelledBy are the control view's, as a core.View's.
	Ref        *core.Ref
	LabelledBy []*core.Ref
	Invalid    func() bool
	Disabled   func() bool
	Checked    func() bool
	OnChange   func(bool)
	Label      string
	LabelFunc  func() string
	Size       Size
	TestID     string
	// OnFocusIn and OnFocusOut are base.Switch's.
	OnFocusIn, OnFocusOut func()
}

// Render implements core.Node.
func (s Switch) Render(cx *core.Scope) core.Node {
	return systemForm(cx, core.SystemSwitchAvailable, s.own, func(*core.Scope) core.Node {
		return core.SystemSwitch{Checked: s.Checked, OnChange: s.OnChange, Label: s.Label, LabelFunc: s.LabelFunc, TestID: s.TestID,
			Ref: s.Ref, LabelledBy: s.LabelledBy, Disabled: s.Disabled, Invalid: s.Invalid,
			Size: sized(s.Size, "", "small", "large")}
	})
}

// switchPressPad is the room the switch takes to press around its track,
// balanced by an equal negative margin.
const switchPressPad core.Points = 8

// switchFocusRing sits 2 points outside the track, inside the press padding.
var switchFocusRing = FocusRing(-(switchPressPad - 2))

// own is the switch in ui's look.
func (s Switch) own(cx *core.Scope) core.Node {
	look := NewSwitchLook(cx, s.Checked, s.Size)
	_, height := switchSize(s.Size)
	// More to press on every side, without taking more room. The corner
	// radius keeps the focus ring concentric with the track's capsule.
	return base.Switch{OnFocusIn: s.OnFocusIn, OnFocusOut: s.OnFocusOut, Ref: s.Ref, LabelledBy: s.LabelledBy, Invalid: s.Invalid, Disabled: s.Disabled, Checked: s.Checked, OnChange: s.OnChange, Label: s.Label, LabelFunc: s.LabelFunc, TestID: s.TestID,
		Style: core.Style{Margin: core.All(-switchPressPad), Padding: core.All(switchPressPad),
			CornerRadius: height/2 + switchPressPad, FocusVisible: switchFocusRing},
		// The track has no border, which would move its knob.
		TrackStyle:     core.Style{AriaInvalid: &core.Style{OutlineWidth: 1, OutlineColor: core.ColorDanger}},
		TrackStyleFunc: look.Track, ThumbStyleFunc: look.Thumb}
}

// SwitchLook is ui's switch as the styles of base.Switch's parts: a
// track that turns to the accent and a capsule knob that slides across,
// both on the platform. The track fades, its knob with it, while the
// switch is disabled.
type SwitchLook struct {
	Track, Thumb func() core.Style
}

// NewSwitchLook makes a switch's look: 40 × 20, 30 × 16 small and 48 × 24
// large. on is the value the app owns; the knob follows it.
func NewSwitchLook(cx *core.Scope, on func() bool, size Size) SwitchLook {
	colors := ColorsOf(cx)
	width, height := switchSize(size)
	const pad core.Points = 2
	knobH := height - 2*pad
	knobW := knobH * 1.3
	start := 0.0
	shown := core.Untracked(cx, on)
	if shown {
		start = 1
	}
	t := core.NewAnimatedValue(cx, start)
	x := Lerp(t, 0, float64(width-2*pad-knobW))
	env := cx.Env()
	// A memo, since the effect's next run stops the slide it started and on
	// may read what changes without changing its value, as an app's revision.
	value := core.NewMemo(cx, on)
	cx.Effect(func() {
		next := value.Get()
		if next == shown {
			return
		}
		shown = next
		to := 0.0
		if next {
			to = 1
		}
		// Reduced motion: the knob and the track change in place.
		if env.ReduceMotion() {
			t.Set(to)
		} else {
			Timing(cx, t, to, switchTiming)
		}
	})
	track := func() core.Style {
		return core.Style{Width: core.Pt(width), Height: core.Pt(height), CornerRadius: height / 2, Padding: core.All(pad), Background: colors.Track(), Disabled: Dimmed(),
			Animated: &core.AnimatedStyle{Background: core.Interpolate(t, core.Interpolation{Input: []float64{0, 1}, Colors: []core.Color{colors.Track(), colors.AccentFill()}})}}
	}
	return SwitchLook{Track: track, Thumb: func() core.Style {
		return core.Style{Width: core.Pt(knobW), Height: core.Pt(knobH), CornerRadius: knobH / 2, Background: colors.Knob(),
			Shadows: FinOf(cx).Knob().Shadows, Animated: &core.AnimatedStyle{TranslateX: x}}
	}}
}

// switchSize is a switch track's width and height at size.
func switchSize(size Size) (width, height core.Points) {
	return sized[core.Points](size, 40, 30, 48), sized[core.Points](size, 20, 16, 24)
}
