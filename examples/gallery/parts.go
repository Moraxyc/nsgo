package main

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"

	"github.com/nsgo-dev/nsgo/examples/gallery/locales"
	"github.com/nsgo-dev/nsgo/ui"
)

// The parts the gallery's demos share, in ui's look.

// Note is a quiet line of explanation under a demo: Text, or what
// TextFunc returns.
type Note struct {
	Text     string
	TextFunc func() string
}

// Render implements core.Node.
func (n Note) Render(*core.Scope) core.Node {
	return core.Text{Content: n.Text, ContentFunc: n.TextFunc, Style: core.Style{FontSize: 12, LineHeight: 17, Color: core.ColorTextMuted}}
}

// Code is a monospaced line, for API names and values.
type Code struct{ Text string }

// Render implements core.Node.
func (c Code) Render(*core.Scope) core.Node {
	return core.Text{Content: c.Text, Style: core.Style{FontSize: 12, FontFamily: ui.Mono, Color: ui.ColorCode}}
}

// Inset is the recessed surface inside a card.
type Inset struct {
	Gap      core.Points
	Children []core.Node
}

// Render implements core.Node.
func (in Inset) Render(*core.Scope) core.Node {
	return core.VStack(
		core.Style{CornerRadius: ui.RadiusInset, BorderCurve: core.BorderCurveContinuous, Padding: core.All(12), Gap: in.Gap, Background: ui.ColorInset},
		in.Children...,
	)
}

// panelMotion eases a pressable panel between its states.
var panelMotion = core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut,
	Properties: core.TransitionBackground | core.TransitionBorder}

// Panel is a card: Head on the page, then the
// surface with the Children and the Footer after a hairline. Flush lays
// the children edge to edge, clipped to the surface's inner corners. OnPress
// makes the surface a button named Label.
type Panel struct {
	Head     core.Node
	Flush    bool
	Children []core.Node
	Footer   []core.Node
	OnPress  func()
	Label    string
	TestID   string
	// Style merges over the surface's.
	Style core.Style
}

// Render implements core.Node.
func (p Panel) Render(cx *core.Scope) core.Node {
	surface := core.View{Style: core.Style{CornerRadius: ui.RadiusCard, BorderCurve: core.BorderCurveContinuous, Background: core.ColorSurface, BorderWidth: 1, BorderColor: core.ColorBorder}}
	if cx.Env().Idiom() == core.IdiomPhone {
		surface.Style.CornerRadius, surface.Style.BorderColor = 18, ui.ColorLine
	}
	inner := surface.Style.CornerRadius - 1
	if len(p.Children) > 0 {
		var body core.Style
		if p.Flush {
			r := core.Corners{TopLeft: inner, TopRight: inner}
			if len(p.Footer) == 0 {
				r.BottomLeft, r.BottomRight = inner, inner
			}
			body = core.Style{Overflow: core.Hidden, CornerRadii: r, BorderCurve: core.BorderCurveContinuous}
		} else {
			body = core.Style{Gap: 12, Padding: core.All(14)}
		}
		surface.Children = append(surface.Children, core.VStack(body, p.Children...))
	}
	if len(p.Footer) > 0 {
		footerStyle := core.Style{Gap: 6, Padding: core.Symmetric(10, 14)}
		if len(p.Children) > 0 {
			footerStyle.Borders.Top, footerStyle.BorderColors.Top = 1, ui.ColorLine
		}
		surface.Children = append(surface.Children, core.VStack(footerStyle, p.Footer...))
	}
	if p.OnPress != nil {
		surface.Role = core.RoleButton
		surface.Label = p.Label
		surface.OnPress = func(core.PressEvent) { p.OnPress() }
		surface.Style = surface.Style.Merge(core.Style{
			Hover:        &core.Style{BorderColor: ui.ColorFieldBorder},
			Active:       &core.Style{Background: ui.ColorRaised},
			FocusVisible: &core.Style{OutlineWidth: 2, OutlineOffset: 2, OutlineColor: ui.ColorInfo},
			Transition:   panelMotion,
		})
	}
	surface.Style = surface.Style.Merge(p.Style)
	if p.Head == nil {
		surface.TestID = p.TestID
		return surface
	}
	return core.View{TestID: p.TestID, Style: core.Style{Gap: 8}, Children: []core.Node{p.Head, surface}}
}

// Card is a demo's titled card: a bold Title with a Description, then
// Actions, above a panel of the Children and an optional Footer. UIOnly
// marks a component package base has no form of.
type Card struct {
	Title       string
	Description string
	UIOnly      bool
	Actions     []core.Node
	Children    []core.Node
	Footer      []core.Node
	// Flush lays the children edge to edge.
	Flush bool
	// OnPress makes the panel a button named Label, else Title.
	OnPress func()
	Label   string
	TestID  string
	// Style merges over the panel's.
	Style core.Style
}

// Render implements core.Node.
func (c Card) Render(cx *core.Scope) core.Node {
	var head core.Node
	if c.Title != "" {
		title := core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: core.ColorText}
		detail := core.Style{FontSize: 13, LineHeight: 18, Color: core.ColorTextMuted}
		if cx.Env().Idiom() == core.IdiomPhone {
			title.FontSize, title.FontWeight, title.LetterSpacing = 20, core.FontWeightBold, -0.4
			detail.FontSize, detail.LineHeight, detail.Color = 15, 21, catalogSecondary
		}
		titles := core.VStack(
			core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 4},
			core.Text{Content: c.Title, Role: core.RoleHeader, Style: title},
		)
		if c.Description != "" {
			titles.Children = append(titles.Children, core.Text{Content: c.Description, MaxLines: 3, Style: detail})
		}
		row := core.HStack(core.Style{AlignItems: core.AlignEnd, Gap: 10, Padding: core.Symmetric(0, 2)}, titles)
		if c.UIOnly {
			row.Children = append(row.Children, core.View{
				TestID:   "ui-only-" + c.Title,
				Style:    core.Style{FlexShrink: core.NoShrink},
				Children: []core.Node{ui.Badge{Text: locales.For(cx).UiOnly(), Variant: ui.BadgeNeutral}},
			})
		}
		row.Children = append(row.Children, c.Actions...)
		head = row
	}
	label := c.Label
	if label == "" {
		label = c.Title
	}
	return Panel{TestID: c.TestID, Head: head, Flush: c.Flush, Children: c.Children, Footer: c.Footer, Style: c.Style, OnPress: c.OnPress, Label: label}
}

// Appear fades and lifts its content in once mounted; Index staggers
// siblings, 40 ms apart, and Flex lets it grow and shrink.
type Appear struct {
	Index    int
	Flex     bool
	Children []core.Node
}

// Render implements core.Node.
func (a Appear) Render(cx *core.Scope) core.Node {
	t := core.NewAnimatedValue(cx, 0)
	c := ui.EnterTiming
	c.Delay = time.Duration(min(8, a.Index)) * 40 * time.Millisecond
	ui.Timing(cx, t, 1, c)
	s := core.Style{Animated: &core.AnimatedStyle{Opacity: t, TranslateY: ui.Lerp(t, 14, 0)}}
	if a.Flex {
		s.FlexGrow, s.MinWidth, s.MinHeight = 1, core.Pt(0), core.Pt(0)
	}
	return core.VStack(s, a.Children...)
}

// IconTile is a rounded tile Size points square around an icon.
type IconTile struct {
	Icon func() *core.SVG
	Size core.Points
}

// Render implements core.Node.
func (t IconTile) Render(*core.Scope) core.Node {
	return core.VStack(
		core.Style{Width: core.Pt(t.Size), Height: core.Pt(t.Size), CornerRadius: t.Size * 0.25, BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, BorderWidth: 1, BorderColor: core.ColorBorder, Background: ui.ColorRaised},
		core.Icon{SVGFunc: t.Icon, Style: core.Style{Width: core.Pt(t.Size * 0.5), Height: core.Pt(t.Size * 0.5), Color: core.ColorAccent}},
	)
}

// Section is a titled card of controls, the demos' sections: a bold
// heading with a quieter Note, or what NoteFunc returns, after it.
type Section struct {
	Title    string
	Note     string
	NoteFunc func() string
	Children []core.Node
}

// Render implements core.Node.
func (s Section) Render(*core.Scope) core.Node {
	note := core.Text{Content: s.Note, ContentFunc: s.NoteFunc, Style: core.Style{FontSize: 12, Color: ui.ColorFaint}}
	head := core.HStack(
		core.Style{AlignItems: core.AlignBaseline, Gap: 8, Padding: core.Symmetric(0, 2)},
		core.Text{Content: s.Title, Role: core.RoleHeader, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightBold, FlexGrow: 1, Color: core.ColorText}},
		note,
	)
	return Panel{TestID: "section-" + s.Title, Head: head, Children: s.Children}
}

// Caption is a Label, or what LabelFunc returns, on the left and a
// quieter Note on the right.
type Caption struct {
	Label     string
	LabelFunc func() string
	Note      func() string
}

// Render implements core.Node.
func (c Caption) Render(*core.Scope) core.Node {
	l := core.Text{Content: c.Label, ContentFunc: c.LabelFunc, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}}
	if c.Note == nil && c.LabelFunc != nil {
		return l
	}
	l.Style.FlexGrow = 1
	row := core.HStack(core.Style{AlignItems: core.AlignBaseline, Gap: 8}, l)
	if c.Note != nil {
		row.Children = append(row.Children, core.Text{ContentFunc: c.Note, Style: core.Style{FontSize: 12, Color: ui.ColorFaint}})
	}
	return row
}

// Figure is a large figure with a Unit and a Note in its Tone after it.
type Figure struct {
	Value func() string
	Unit  string
	Note  func() string
	Tone  Tone
}

// Render implements core.Node.
func (f Figure) Render(cx *core.Scope) core.Node {
	spans := []core.Span{{ContentFunc: f.Value}}
	if f.Unit != "" {
		spans = append(spans, core.Span{Content: " " + f.Unit, Style: core.Style{FontSize: 17, FontWeight: ui.Regular, Color: core.ColorTextMuted}})
	}
	if f.Note != nil {
		spans = append(spans, core.Span{ContentFunc: func() string { return " " + f.Note() }, Style: core.Style{FontSize: 15, FontWeight: ui.Medium, Color: f.Tone.Role()}})
	}
	return core.Text{Spans: spans, Style: core.Style{FontSize: 32, FontWeight: ui.Semibold, LetterSpacing: -0.5, Color: core.ColorText}}
}

// Stat is a label above a value in its Tone, for grids of figures.
type Stat struct {
	Label string
	Value func() string
	Tone  Tone
	Width core.Length
}

// Render implements core.Node.
func (s Stat) Render(cx *core.Scope) core.Node {
	return core.VStack(
		core.Style{Gap: 3, Padding: core.Symmetric(4, 0), Width: s.Width},
		core.Text{Content: s.Label, Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}},
		core.Text{ContentFunc: s.Value, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, Color: s.Tone.TextRole()}},
	)
}

// Legend is a colored square and a label with an optional value, for
// chart legends.
type Legend struct {
	Color func() core.Color
	Label string
	Value func() string
}

// Render implements core.Node.
func (l Legend) Render(*core.Scope) core.Node {
	spans := []core.Span{{Content: l.Label}}
	if l.Value != nil {
		spans = append(spans, core.Span{ContentFunc: func() string { return " " + l.Value() }, Style: core.Style{Color: core.ColorText}})
	}
	return core.HStack(
		core.Style{Gap: 6},
		core.View{Style: core.Style{Width: core.Pt(9), Height: core.Pt(9), CornerRadius: 2.5}, StyleFunc: func() core.Style { return core.Style{Background: l.Color()} }},
		core.Text{Spans: spans, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}},
	)
}

// Row is a row inside an inset, with a hairline above all but the First.
type Row struct {
	First    bool
	OnPress  func()
	Children []core.Node
}

// Render implements core.Node.
func (r Row) Render(*core.Scope) core.Node {
	v := core.HStack(core.Style{MinHeight: core.Pt(ui.RowHeight), Gap: 10}, r.Children...)
	if !r.First {
		v.Style.Borders.Top, v.Style.BorderColors.Top = 1, ui.ColorLine
	}
	if r.OnPress != nil {
		v.OnPress = func(core.PressEvent) { r.OnPress() }
	}
	return v
}

// Hint is instructions for the device's input: touch on phones and
// tablets, pointer on desktops.
func Hint(cx *core.Scope, touch, pointer string) string {
	if cx.Env().Desktop() {
		return pointer
	}
	return touch
}

// BindRefresh is desktops' way to refresh what phones pull down: Ctrl+R /
// Cmd+R calls refresh while the calling component shows. Browsers keep
// the key to reload the page. It returns the key's label, or "" where it
// is not bound.
func BindRefresh(cx *core.Scope, refresh func()) string {
	if !desktop.IsAvailable(cx) {
		return ""
	}
	cx.OnKey("mod+r", refresh)
	return cx.KeyLabel("mod+r")
}

// API is the names of the API a demo shows, in small faint code.
type API struct{ Text string }

// Render implements core.Node.
func (a API) Render(*core.Scope) core.Node {
	return core.Text{Content: a.Text, Style: core.Style{FontSize: 12, FontFamily: ui.Mono, Color: ui.ColorFaint}}
}

// APILine is what a demo shows on the left and the API's Names on the
// right.
type APILine struct{ Label, Names string }

// Render implements core.Node.
func (a APILine) Render(*core.Scope) core.Node {
	return core.HStack(
		core.Style{AlignItems: core.AlignBaseline, Gap: 8},
		core.Text{Content: a.Label, Style: core.Style{FontSize: 13, FlexGrow: 1, Color: core.ColorTextMuted}},
		API{Text: a.Names},
	)
}

// SwitchRow is a setting: a Label with its API's Code and a Note under
// it, and a switch at the end.
type SwitchRow struct {
	Label, Code, Note string
	Checked           func() bool
	OnChange          func(bool)
}

// Render implements core.Node.
func (r SwitchRow) Render(*core.Scope) core.Node {
	titles := core.VStack(
		core.Style{FlexGrow: 1, Gap: 2},
		core.Text{Content: r.Label, Style: core.Style{FontSize: 13, Color: core.ColorText}},
	)
	if r.Code != "" {
		titles.Children = append(titles.Children, API{Text: r.Code})
	}
	if r.Note != "" {
		titles.Children = append(titles.Children, core.Text{Content: r.Note, Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}})
	}
	return core.HStack(
		core.Style{Gap: 12, MinHeight: core.Pt(ui.RowHeight)},
		titles,
		ui.Switch{Checked: r.Checked, OnChange: r.OnChange, Label: r.Label},
	)
}

// LinkRow is a row that opens a page: an icon tile, a Title and the
// API's name as its Note, a chevron. Divided draws a hairline above it.
type LinkRow struct {
	Icon        func() *core.SVG
	Title, Note string
	Divided     bool
	OnPress     func()
}

// Render implements core.Node.
func (r LinkRow) Render(*core.Scope) core.Node {
	row := core.View{
		Role:    core.RoleButton,
		Label:   r.Title,
		OnPress: func(core.PressEvent) { r.OnPress() },
		Children: []core.Node{
			core.HStack(
				core.Style{MinHeight: core.Pt(44), Gap: 10, Padding: core.Symmetric(6, 8), CornerRadius: ui.RadiusControl},
				IconTile{Icon: r.Icon, Size: 28},
				core.VStack(
					core.Style{FlexGrow: 1, Gap: 2},
					core.Text{Content: r.Title, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightMedium, Color: core.ColorText}},
					core.Text{Content: r.Note, MaxLines: 1, Style: core.Style{FontSize: 12, FontFamily: ui.Mono, Color: ui.ColorFaint}},
				),
				core.Icon{SVGFunc: lucide.ChevronRight, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Color: ui.ColorFaint}},
			),
		},
	}
	if !r.Divided {
		return row
	}
	return core.VStack(core.Style{Borders: core.Edges{Top: 1}, BorderColors: core.EdgeColors{Top: ui.ColorLine}}, row)
}
