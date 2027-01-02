package ui

import "github.com/nsgo-dev/nsgo/core"

// MeterVariant is a Meter's look: the color it fills with.
type MeterVariant uint8

const (
	// MeterNeutral fills with the muted text's color. It is the default.
	MeterNeutral MeterVariant = iota
	// MeterAccent fills with the accent.
	MeterAccent
	// MeterInfo fills with the info color.
	MeterInfo
	// MeterWarn fills with the warning color.
	MeterWarn
	// MeterDanger fills with the danger color.
	MeterDanger
	// MeterUp fills with the color of a rise.
	MeterUp
	// MeterDown fills with the color of a fall.
	MeterDown
)

// fill is the color a variant fills with.
func (v MeterVariant) fill() core.Color {
	switch v {
	case MeterAccent:
		return core.ColorAccent
	case MeterInfo:
		return ColorInfo
	case MeterWarn:
		return core.ColorWarning
	case MeterDanger:
		return core.ColorDanger
	case MeterUp:
		return core.ColorSuccess
	case MeterDown:
		return ColorDown
	}
	return core.ColorTextMuted
}

// Meter is a horizontal meter of Value, from 0 to 1, in its Variant, with a
// Marker at a limit when it is above 0. As Adapt.System says, on iOS one
// without a Marker is the system's bar (core.SystemProgress).
type Meter struct {
	Value   func() float64
	Variant MeterVariant
	Marker  float64
}

// Render implements core.Node.
func (m Meter) Render(cx *core.Scope) core.Node {
	if m.Marker > 0 {
		return m.own(cx)
	}
	return systemForm(cx, core.SystemProgressAvailable, m.own, func(*core.Scope) core.Node {
		return core.SystemProgress{Value: m.Value, Tint: m.Variant.fill}
	})
}

// own is the meter in ui's look.
func (m Meter) own(_ *core.Scope) core.Node {
	children := []core.Node{core.View{
		Style: core.Style{Height: core.Pt(6), CornerRadius: 3, Background: m.Variant.fill()},
		StyleFunc: func() core.Style {
			return core.Style{Width: core.Pct(float32(min(max(m.Value(), 0), 1) * 100))}
		},
	}}
	if m.Marker > 0 {
		children = append(children, core.View{Style: core.Style{Position: core.Absolute, Left: core.Pct(float32(m.Marker * 100)), Top: core.Pt(-3),
			Width: core.Pt(2), Height: core.Pt(12), CornerRadius: 1,
			Background: core.ColorText,
		}})
	}
	return core.View{Style: core.Style{Height: core.Pt(6), CornerRadius: 3, Background: core.ColorBorder}, Children: children}
}
