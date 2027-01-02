package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// SystemSegment is a choice of a SystemSegmented: its Label, or its Icon alone, as the system's control shows one of them.
type SystemSegment struct {
	Label    string
	Icon     *SVG
	Disabled bool
}

// SystemSegmented is the platform's own segmented control: a UISegmentedControl on iOS, a native component the backend registers; ui.Tabs shows it there under ui.Adapt.System. Elsewhere it shows nothing, and SystemSegmentedAvailable says whether it shows. It shows the user's choice at once, as the system's does.
type SystemSegmented struct {
	Ref *Ref
	// Segments are the choices, tracked.
	Segments func() []SystemSegment
	// Selected is the chosen one's index, none when negative.
	Selected func() int
	// OnChange receives the index the user chose. When Selected stays another, the control goes back to it.
	OnChange func(index int)
	Disabled func() bool
	// Label is what assistive technology reads for the control.
	Label     string
	LabelFunc func() string
	Style     Style
	TestID    string
}

// SystemSegmentedAvailable reports whether the platform has a SystemSegmented: iOS, not a watch or a TV.
func SystemSegmentedAvailable(cx *Scope) bool { return systemControlsOn(cx) }

// Render implements Node.
func (s SystemSegmented) Render(cx *Scope) Node { return systemOrNothing(cx, s.TestID, s.native) }

func (s SystemSegmented) native(cx *Scope) Node {
	env := cx.Env()
	return Native{Component: driver.SegmentedComponent, Style: s.Style, Label: s.Label, LabelFunc: s.LabelFunc, TestID: s.TestID, Ref: s.Ref, role: RoleTabList, control: true, chosen: "selectedIndex",
		PropsFunc: func() map[string]any {
			var items []driver.SegmentItem
			if s.Segments != nil {
				for _, seg := range s.Segments() {
					items = append(items, driver.SegmentItem{Title: seg.Label, Icon: driver.MenuIcon{SVG: seg.Icon}, Disabled: seg.Disabled})
				}
			}
			selected := -1
			if s.Selected != nil {
				selected = s.Selected()
			}
			return map[string]any{"items": items, "selectedIndex": selected, "disabled": s.Disabled != nil && s.Disabled(), "fontScale": env.FontScale()}
		},
		OnEvent: func(name string, data any) {
			if i, ok := data.(int); ok && name == "change" && s.OnChange != nil {
				s.OnChange(i)
			}
		}}
}

// SystemSpinner is the platform's own mark of work of unknown length: a UIActivityIndicatorView on iOS, a native component the backend registers; ui.Spinner shows it there under ui.Adapt.System. Elsewhere it shows nothing, and SystemSpinnerAvailable says whether it shows. Its size is the system's.
type SystemSpinner struct {
	Large bool
	// Tint colors it, the system's gray when nil.
	Tint      func() Color
	Label     string
	LabelFunc func() string
	Style     Style
	TestID    string
}

// SystemSpinnerAvailable reports whether the platform has a SystemSpinner: iOS, not a watch or a TV.
func SystemSpinnerAvailable(cx *Scope) bool { return systemControlsOn(cx) }

// Render implements Node.
func (s SystemSpinner) Render(cx *Scope) Node { return systemOrNothing(cx, s.TestID, s.native) }

func (s SystemSpinner) native(cx *Scope) Node {
	return Native{Component: driver.SpinnerComponent, Style: s.Style, Label: s.Label, LabelFunc: s.LabelFunc, TestID: s.TestID, role: RoleProgressBar, control: true,
		PropsFunc: func() map[string]any {
			props := map[string]any{}
			if s.Large {
				props["size"] = "large"
			}
			if s.Tint != nil {
				props["tint"] = cx.ResolveColor(s.Tint())
			}
			return props
		}}
}

// SystemProgress is the platform's own bar of how far a task is: a UIProgressView on iOS, a native component the backend registers; ui.Progress and ui.Meter show it there under ui.Adapt.System. Elsewhere it shows nothing, and SystemProgressAvailable says whether it shows.
type SystemProgress struct {
	// Value is from 0 to 1.
	Value func() float64
	// Tint colors what is filled, the accent when nil.
	Tint      func() Color
	Label     string
	LabelFunc func() string
	Style     Style
	TestID    string
}

// SystemProgressAvailable reports whether the platform has a SystemProgress: iOS, not a watch or a TV.
func SystemProgressAvailable(cx *Scope) bool { return systemControlsOn(cx) }

// Render implements Node.
func (p SystemProgress) Render(cx *Scope) Node { return systemOrNothing(cx, p.TestID, p.native) }

func (p SystemProgress) native(cx *Scope) Node {
	return Native{Component: driver.ProgressComponent, Style: p.Style, Label: p.Label, LabelFunc: p.LabelFunc, TestID: p.TestID, role: RoleProgressBar, control: true,
		PropsFunc: func() map[string]any {
			value, tint := 0.0, ColorAccent
			if p.Value != nil {
				value = min(max(p.Value(), 0), 1)
			}
			if p.Tint != nil {
				tint = p.Tint()
			}
			return map[string]any{"value": value, "tint": cx.ResolveColor(tint)}
		}}
}
