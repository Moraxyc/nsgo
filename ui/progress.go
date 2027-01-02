package ui

import (
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Progress is a bar of how far a task is, Value from 0 to 100, or with
// Indeterminate one under way, a segment sweeping across it. Axis and
// Inverted are base.Progress's: a vertical bar fills from the bottom, or
// inverted from the top, and takes its height from Style. As Adapt.System
// says, on iOS it is the system's (core.SystemProgress), unless it is vertical,
// inverted or sets Indeterminate.
type Progress struct {
	Value         func() float32
	Indeterminate func() bool
	Axis          base.Axis
	Inverted      bool
	// Label names the task for assistive technology.
	Label     string
	LabelFunc func() string
	TestID    string
	Style     core.Style
}

// Render implements core.Node.
func (p Progress) Render(cx *core.Scope) core.Node {
	if p.Indeterminate != nil || p.Axis == base.Vertical || p.Inverted {
		return p.own(cx)
	}
	return systemForm(cx, core.SystemProgressAvailable, p.own, func(*core.Scope) core.Node {
		return core.SystemProgress{Label: p.Label, LabelFunc: p.LabelFunc, TestID: p.TestID, Style: p.Style, Value: func() float64 {
			if p.Value == nil {
				return 0
			}
			return float64(p.Value()) / 100
		}}
	})
}

// own is the bar in ui's look.
func (p Progress) own(cx *core.Scope) core.Node {
	const height core.Points = 6
	vertical := p.Axis == base.Vertical
	thick := core.Style{Height: core.Pt(height)}
	if vertical {
		thick = core.Style{Width: core.Pt(height), FlexGrow: 1}
	}
	bar := core.Style{CornerRadius: RadiusFull, Background: ColorAccentFill}
	if vertical {
		bar.Width = core.Pt(height)
	} else {
		bar.Height = core.Pt(height)
	}
	env := cx.Env()
	// sweep moves the segment from the end the bar fills from to the other.
	sweepTo := func(s *core.Style) {
		switch {
		case vertical && p.Inverted:
			s.Transform.TranslateYPercent = 200
		case vertical:
			s.Transform.TranslateYPercent = -200
		case env.RTL() != p.Inverted:
			s.Transform.TranslateXPercent = -200
		default:
			s.Transform.TranslateXPercent = 200
		}
	}
	still := ReduceMotion(cx)
	var sweep *core.Signal[bool]
	if p.Indeterminate != nil && !still {
		sweep = core.NewSignal(cx, false)
		const period = 900 * time.Millisecond
		var tick func()
		tick = func() {
			if is(p.Indeterminate) {
				sweep.Set(!sweep.GetUntracked())
			}
			cx.AfterFunc(period, tick)
		}
		cx.AfterFunc(0, tick)
	}
	detStyle := bar
	detStyle.Transition = core.Transition{Duration: 200 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionLayout}
	var indicatorStyle core.Style
	var indicatorStyleFunc func() core.Style
	if p.Indeterminate == nil {
		indicatorStyle = detStyle
	} else {
		indicatorStyle = bar
		indicatorStyleFunc = func() core.Style {
			if !p.Indeterminate() {
				return core.Style{Transition: core.Transition{Duration: 200 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionLayout}}
			}
			if still {
				full := core.Style{Width: core.Pct(100), Animation: core.KeyframeAnimation{Keyframes: core.KeyframesPulse}}
				if vertical {
					full = core.Style{Height: core.Pct(100), Animation: core.KeyframeAnimation{Keyframes: core.KeyframesPulse}}
				}
				return full
			}
			s := core.Style{
				Width:      core.Pct(100.0 / 3),
				Transition: core.Transition{Duration: 900 * time.Millisecond, Easing: core.EaseInOut, Properties: core.TransitionTransform},
			}
			if vertical {
				s.Width = core.Length{}
				s.Height = core.Pct(100.0 / 3)
			}
			if sweep.Get() {
				sweepTo(&s)
			}
			return s
		}
	}
	track := thick
	track.CornerRadius, track.BorderWidth, track.Overflow, track.Background = RadiusFull, 0, core.Hidden, Alpha(core.ColorText, 0.12)
	return base.Progress{Value: p.Value, Indeterminate: p.Indeterminate, Axis: p.Axis, Inverted: p.Inverted, Label: p.Label, LabelFunc: p.LabelFunc, TestID: p.TestID, Style: p.Style,
		TrackStyle:         track,
		IndicatorStyle:     indicatorStyle,
		IndicatorStyleFunc: indicatorStyleFunc}
}
