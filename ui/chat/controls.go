package chat

import (
	"cmp"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

var (
	chatAttachRemoveHoverStyle = core.Style{Background: core.ColorSurface, BorderWidth: 1, BorderColor: core.ColorAccent}
	chatRemoveHoverStyle       = core.Style{Background: core.ColorText.Faded(0.09)}
	chatChipDisabledStyle      = core.Style{Opacity: core.Alpha(0.7)}
	chatOverlayHoverStyle      = core.Style{Background: chatOverlay}
	chatOverlayStrongHover     = core.Style{Background: chatOverlayStrong}
	chatTriggerClosedStyle     = core.Style{FocusVisible: ui.FocusRing(2), Hover: &chatOverlayHoverStyle}
	chatTriggerOpenStyle       = core.Style{FocusVisible: ui.FocusRing(2), Background: chatOverlayStrong, Hover: &chatOverlayStrongHover}
	chatTooltipTextStyle       = core.Style{
		FontSize:   ui.TypeCaption.FontSize,
		LineHeight: ui.TypeCaption.LineHeight,
		Color:      core.ColorBackground,
	}
)

// AttachmentPreview is a 64-point image tile with an optional remove
// action, for rows of images alone; Attachment keeps mixed rows at one
// height. Label names the image for assistive technology and its tooltip,
// and an empty RemoveLabel makes it read-only. Without Image it shows a
// placeholder: loading and decoding are the app's. List removable previews
// with core.Each, or wrap each in a core.View with a per-item TestID, so
// removing one with the keyboard does not hand focus on to the next.
type AttachmentPreview struct {
	Label, RemoveLabel string
	Image              core.ImageSource
	OnRemove           func()
}

// Render implements core.Node.
func (a AttachmentPreview) Render(_ *core.Scope) core.Node {
	var inner core.Node
	if hasImage(a.Image) {
		inner = core.Image{Source: a.Image, ResizeMode: core.Cover, Label: a.Label, Style: core.Style{Width: core.Pt(62), Height: core.Pt(62)}}
	} else {
		inner = core.View{Label: a.Label, Style: core.Style{Width: core.Pt(62), Height: core.Pt(62), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{core.Icon{SVGFunc: lucide.Image, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: core.ColorTextMuted}}}}
	}
	children := []core.Node{inner}
	if a.RemoveLabel != "" {
		children = append(children, base.Button{Label: a.RemoveLabel, OnPress: chatPress(a.OnRemove),
			Style: core.Style{Position: core.Absolute, Top: core.Pt(3), Right: core.Pt(3), Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 5, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Background: ui.Alpha(core.ColorBackground, 0.9), Hover: &chatAttachRemoveHoverStyle},
			Children: []core.Node{core.Icon{SVGFunc: lucide.X, Style: core.Style{Width: core.Pt(11), Height: core.Pt(11), Color: core.ColorText}}}})
	}
	return ui.Tooltip{Text: a.Label, Trigger: core.View{Style: core.Style{Width: core.Pt(64), Height: core.Pt(64), FlexShrink: core.NoShrink, CornerRadius: 8, Overflow: core.Hidden, BorderWidth: 1,
		BorderColor: chatStrongBorder, Background: core.ColorSurface}, Children: children}}
}

// Attachment is a compact file chip with an optional remove action, for
// the composer's Attachments or a prompt. Detail is short trailing text,
// such as a size. Image is a thumbnail the app prepared; without one, Icon
// replaces the file icon, such as lucide.Image for an image still on its way.
// An empty RemoveLabel makes it read-only. It reads no files. List removable
// attachments with core.Each, or wrap each in a core.View with a per-item
// TestID, so removing one with the keyboard does not hand focus on to the
// next.
type Attachment struct {
	Label, Detail, RemoveLabel string
	Image                      core.ImageSource
	Icon                       func() *core.SVG
	OnRemove                   func()
}

// Render implements core.Node.
func (a Attachment) Render(_ *core.Scope) core.Node {
	var children []core.Node
	if hasImage(a.Image) {
		children = append(children, core.Image{Source: a.Image, ResizeMode: core.Cover, Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), CornerRadius: 4, FlexShrink: core.NoShrink}})
	} else {
		name := a.Icon
		if name == nil {
			name = lucide.FileText
		}
		children = append(children, core.View{Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{core.Icon{SVGFunc: name, Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: core.ColorTextMuted}}}})
	}
	label := core.Text{
		Content:  a.Label,
		MaxLines: 1,
		Style:    core.Style{FontSize: 12.5, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1), Color: chatSecondary},
	}
	children = append(children, label)
	if a.Detail != "" {
		children = append(children, core.Text{Content: a.Detail, Style: core.Style{FontSize: 11.5, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}})
	}
	if a.RemoveLabel == "" {
		children = append(children, core.View{Style: core.Style{Width: core.Pt(2)}})
	} else {
		children = append(children, base.Button{Label: a.RemoveLabel, OnPress: chatPress(a.OnRemove),
			Style: core.Style{Group: "chat-remove", Width: core.Pt(18), Height: core.Pt(18), FlexShrink: core.NoShrink, CornerRadius: 4, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Hover: &chatRemoveHoverStyle, FocusVisible: ui.FocusRing(2)},
			Children: []core.Node{core.Icon{SVGFunc: lucide.X, Style: core.Style{Width: core.Pt(11), Height: core.Pt(11), Color: core.ColorTextMuted}}}})
	}
	return core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), MaxWidth: core.Pt(220), Height: core.Pt(30), AlignItems: core.AlignCenter, Gap: 6, Padding: core.Symmetric(0, 4), CornerRadius: 7, BorderWidth: 1,
		BorderColor: chatStrongBorder, Background: ui.Mix(core.ColorBackground, core.ColorText, 0.035)}, Children: children}
}

// chatPress is an optional action as a press handler.
func chatPress(fn func()) func(core.PressEvent) {
	return func(core.PressEvent) {
		if fn != nil {
			fn()
		}
	}
}

// Chip is a compact composer or footer control for a setting such as a
// model, reasoning level, project or branch. Its label shortens as the row
// tightens. A chip with OnPress is a button; without one it is a fixed
// value, a label rather than a disabled action.
type Chip struct {
	Text string
	// TextFunc replaces Text and may change.
	TextFunc func() string
	Icon     func() *core.SVG
	Image    core.ImageSource
	// Leading replaces Image, which replaces Icon: content at the size
	// it is given, such as a product mark in its own colors.
	Leading func(cx *core.Scope, size core.Points) core.Node
	// Caret marks a chip that opens a choice.
	Caret bool
	// Yield gives up the row's room before the chips beside it, cutting the
	// start of its label, for a name its end tells apart, such as a model's.
	Yield bool
	// Active keeps the chip lit while what it opens shows.
	Active  func() bool
	OnPress func()
	TestID  string
}

func (p Chip) text() func() string {
	if p.TextFunc != nil {
		return p.TextFunc
	}
	return constant(p.Text)
}

// face is the chip's look and content, for a button or a popup's trigger.
func (p Chip) face(cx *core.Scope) []core.Node {
	var children []core.Node
	switch {
	case p.Leading != nil:
		children = append(children, p.Leading(cx, 14))
	case hasImage(p.Image):
		children = append(children, core.Image{Source: p.Image, ResizeMode: core.Contain, Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), CornerRadius: 3, FlexShrink: core.NoShrink}})
	case p.Icon != nil:
		children = append(children, core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{core.Icon{SVGFunc: p.Icon, Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.ColorTextMuted}}}})
	}
	label := core.Text{
		ContentFunc: p.text(),
		MaxLines:    1,
		Style:       core.Style{FontSize: 12.5, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1), Color: chatSecondary},
	}
	if p.Yield {
		label.EllipsizeMode = core.EllipsizeHead
	}
	children = append(children, label)
	if p.Caret {
		children = append(children, core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{
			core.Icon{SVGFunc: lucide.ChevronDown, Style: core.Style{Width: core.Pt(10.5), Height: core.Pt(10.5), Color: core.ColorTextMuted.Faded(0.7)}}}})
	}
	return children
}

// chipYieldShrink leaves a row's other chips whole until a yielding one has
// nothing left to give.
const chipYieldShrink = 1000

// shape is the chip's size and how it fills.
func (p Chip) shape() (core.Style, func() core.Style) {
	shrink := float32(1)
	if p.Yield {
		shrink = chipYieldShrink
	}
	s := core.Style{Direction: core.Row, Height: core.Pt(26), MinWidth: core.Pt(0), FlexShrink: core.Shrink(shrink), Padding: core.Symmetric(0, 7), CornerRadius: 6, AlignItems: core.AlignCenter, Gap: 6,
		Disabled: &chatChipDisabledStyle}
	if p.Active == nil {
		s.FocusVisible = ui.FocusRing(2)
		s.Hover = &chatOverlayHoverStyle
		return s, nil
	}
	return s, func() core.Style { return chatTriggerStates(p.Active()) }
}

// Render implements core.Node.
func (p Chip) Render(cx *core.Scope) core.Node {
	if p.OnPress == nil {
		return core.View{TestID: p.TestID, Label: p.Text, Style: core.Style{Direction: core.Row, Height: core.Pt(26), FlexShrink: core.NoShrink, Padding: core.Symmetric(0, 7), AlignItems: core.AlignCenter, Gap: 6},
			Children: p.face(cx)}
	}
	style, states := p.shape()
	return base.Button{TestID: p.TestID, Label: p.Text, OnPress: chatPress(p.OnPress), Style: style, StyleFunc: states, Children: p.face(cx)}
}

// Option is one choice of a Picker. ID is stable and nonempty.
// Group gathers consecutive options under a heading; Detail is trailing
// text such as a context size, and Description a muted second line. Leading
// replaces Image, which replaces Icon, and when any option has one the
// others keep its room.
type Option struct {
	ID, Label, Detail, Description, Group string
	Icon                                  func() *core.SVG
	Image                                 core.ImageSource
	Leading                               func(cx *core.Scope, size core.Points) core.Node
}

// Picker is a chip that opens a popover of grouped, optionally
// searchable options, with a check on the selection. Choosing closes it
// and calls OnChange, for the app to apply.
type Picker struct {
	// Label is the chip's text and name.
	Label func() string
	Icon  func() *core.SVG
	Image core.ImageSource
	// Leading leads the chip as Chip's does.
	Leading  func(cx *core.Scope, size core.Points) core.Node
	Options  []Option
	Selected func() string
	OnChange func(id string)
	// SearchLabel lets the user filter once there are more than Searchable
	// options, 8 when 0; EmptyText shows when nothing matches.
	SearchLabel, EmptyText string
	Searchable             int
	// Width is the popover's, 260 when 0.
	Width  core.Points
	TestID string
}

// Render implements core.Node.
func (p Picker) Render(cx *core.Scope) core.Node {
	open, query := core.NewSignal(cx, false), core.NewSignal(cx, "")
	width := p.Width
	if width <= 0 {
		width = 260
	}
	threshold := p.Searchable
	if threshold <= 0 {
		threshold = 8
	}
	leading := false
	for _, o := range p.Options {
		leading = leading || o.Leading != nil || hasImage(o.Image) || o.Icon != nil
	}
	chip := Chip{TextFunc: p.Label, Icon: p.Icon, Image: p.Image, Leading: p.Leading, Caret: true, Active: open.Get}
	style, states := chip.shape()
	visible := func() []Option {
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		if q == "" {
			return p.Options
		}
		hasSpace := strings.IndexByte(q, ' ') >= 0
		var out []Option
		for _, o := range p.Options {
			if hasSpace {
				if strings.Contains(strings.ToLower(o.Label+" "+o.Group+" "+o.Detail+" "+o.ID), q) {
					out = append(out, o)
				}
				continue
			}
			if strings.Contains(strings.ToLower(o.Label), q) ||
				strings.Contains(strings.ToLower(o.Group), q) ||
				strings.Contains(strings.ToLower(o.Detail), q) ||
				strings.Contains(strings.ToLower(o.ID), q) {
				out = append(out, o)
			}
		}
		return out
	}
	var body []core.Node
	if p.SearchLabel != "" && len(p.Options) > threshold {
		body = append(body, core.View{Style: core.Style{Padding: core.Edges{Top: 8, Right: 8, Left: 8}}, Children: []core.Node{
			ui.Input{Value: query.Get, OnChange: query.Set, Placeholder: p.SearchLabel, Label: p.SearchLabel, AutoFocus: true},
		}})
	}
	body = append(body, core.Dynamic(func(cx *core.Scope) core.Node {
		options := visible()
		if len(options) == 0 {
			return core.Text{Content: p.EmptyText, Style: core.Style{FontSize: 12.5, Padding: core.All(12), Color: core.ColorTextMuted}}
		}
		var rows []core.Node
		group := ""
		for i, o := range options {
			if o.Group != "" && (i == 0 || o.Group != group) {
				rows = append(rows, core.Text{Content: o.Group, Style: core.Style{FontSize: 11.5, FontWeight: ui.Medium, Padding: core.Edges{Top: 8, Right: 8, Bottom: 3, Left: 8}, Color: core.ColorTextMuted}})
			}
			group = o.Group
			rows = append(rows, chatPickerRow(cx, o, leading, func() bool { return p.Selected != nil && p.Selected() == o.ID }, func() {
				open.Set(false)
				if p.OnChange != nil {
					p.OnChange(o.ID)
				}
			}))
		}
		return core.Scroll{Style: core.Style{MaxHeight: core.Pt(348), FlexShrink: core.Shrink(1)}, Children: []core.Node{core.View{Style: core.Style{Padding: core.All(4), Gap: 1}, Children: rows}}}
	}))
	return base.Popover{Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v); query.Set("") }, Placement: core.PlaceTop, Align: core.AlignStart, Offset: 4, Margin: 8,
		Style: style, StyleFunc: states, Trigger: core.Group(chip.face(cx)), Label: core.Untracked(cx, p.Label), PopupLabelFunc: p.Label, TestID: p.TestID,
		PopupStyle:     core.Style{Width: core.Pt(width), MaxWidth: core.Pct(100)},
		PopupStyleFunc: chatPopup(cx), Children: body}
}

// chatPopup is what a chat control's popover is drawn on: ui's menu
// surface. It clips nothing, as a clip would take its shadow.
func chatPopup(cx *core.Scope) func() core.Style {
	return func() core.Style {
		return ui.FinOf(cx).Menu().Over(core.Style{CornerRadius: ui.RadiusCard, BorderWidth: 1, Color: core.ColorText})
	}
}

func chatPickerRow(cx *core.Scope, o Option, leading bool, selected func() bool, choose func()) core.Node {
	var children []core.Node
	switch {
	case o.Leading != nil:
		children = append(children, o.Leading(cx, 16))
	case hasImage(o.Image):
		children = append(children, core.Image{Source: o.Image, ResizeMode: core.Contain, Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), CornerRadius: 3, FlexShrink: core.NoShrink}})
	case o.Icon != nil:
		children = append(children, core.View{Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{core.Icon{SVGFunc: o.Icon, Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: chatSecondary}}}})
	case leading:
		children = append(children, core.View{Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), FlexShrink: core.NoShrink}})
	}
	text := []core.Node{core.Text{Content: o.Label, MaxLines: 1, Style: core.Style{FontSize: 13, Color: core.ColorText}}}
	if o.Description != "" {
		text = append(text, core.Text{Content: o.Description, Style: core.Style{FontSize: 11.5, Color: core.ColorTextMuted}})
	}
	children = append(children, core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 1}, Children: text})
	if o.Detail != "" {
		children = append(children, core.Text{Content: o.Detail, Style: core.Style{FontSize: 11.5, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}})
	}
	children = append(children, core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), FlexShrink: core.NoShrink}, Children: []core.Node{
		core.Show{When: selected, Then: func(*core.Scope) core.Node {
			return core.Icon{SVGFunc: lucide.Check, Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.ColorAccent}}
		}},
	}})
	return base.Button{Label: o.Label, Selected: selected, OnPress: chatPress(choose),
		Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), Padding: core.Symmetric(6, 8), CornerRadius: 6, AlignItems: core.AlignCenter, Gap: 8,
			Hover: &chatOverlayHoverStyle, Focus: &chatOverlayHoverStyle},
		Children: children}
}

// ContextMeter is a small ring gauge for the composer's Trailing, that
// opens a panel with the value and a bar. It fills with the accent, warns
// from 80% and alerts from 95%; the app measures use. Fraction is 0 to 1,
// or negative with nothing measured. Label is its name and Tooltip its
// hover text; Title and Value head the panel, such as "Context window" and
// "61k / 272k (22%)".
type ContextMeter struct {
	Label, Title   string
	Tooltip, Value func() string
	Fraction       func() float64
	TestID         string
}

// Render implements core.Node.
func (m ContextMeter) Render(cx *core.Scope) core.Node {
	open := core.NewSignal(cx, false)
	fill := func() core.Color { return chatMeterColor(m.Fraction()) }
	head := core.Text{Content: m.Title, MaxLines: 1, Style: core.Style{FontSize: 12.5, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorText}}
	value := core.Text{ContentFunc: m.Value, Style: core.Style{FontSize: 12.5, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}}
	trigger := base.Popover{Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) }, Placement: core.PlaceTop, Align: core.AlignEnd, Offset: 4, Margin: 8,
		Style:     core.Style{Height: core.Pt(20), Padding: core.Symmetric(0, 5), CornerRadius: 5, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
		StyleFunc: chatMeterStates(open.Get), Label: m.Label, PopupLabel: cmp.Or(m.Title, m.Label), TestID: m.TestID, PopupStyleFunc: chatPopup(cx),
		PopupStyle: core.Style{Width: core.Pt(320), MaxWidth: core.Pct(100), Padding: core.All(14), Gap: 7},
		Trigger:    chatGauge(cx, m.Fraction, fill),
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{head, value}},
			chatBar(cx, m.Fraction, fill, core.Style{Height: core.Pt(6)}),
		}}
	if m.Tooltip != nil {
		trigger.Tooltip = chatTooltip(cx, m.Tooltip)
	}
	return trigger
}

// chatTooltip is a popup trigger's tooltip, whose text may change. It is
// the trigger's own, so the trigger stays as it opens.
func chatTooltip(cx *core.Scope, text func() string) core.Node {
	return core.View{Style: core.Style{CornerRadius: ui.RadiusSmall, Padding: core.Symmetric(4, 8), MaxWidth: core.Pt(280), Background: core.ColorText},
		StyleFunc: func() core.Style {
			return core.Style{Shadows: ui.FinOf(cx).Raised().Shadows}
		},
		Children: []core.Node{core.Text{ContentFunc: text, Style: chatTooltipTextStyle}}}
}

// chatMeterStates fills a meter's trigger as it opens and under the pointer.
func chatMeterStates(open func() bool) func() core.Style {
	return func() core.Style { return chatTriggerStates(open()) }
}

// chatTriggerStates fills a popup's trigger. Hover stays while it is open,
// as a view without one stops hearing the pointer leave and stays hovered.
func chatTriggerStates(open bool) core.Style {
	if open {
		return chatTriggerOpenStyle
	}
	return chatTriggerClosedStyle
}

func chatMeterColor(fraction float64) core.Color {
	switch {
	case fraction >= 0.95:
		return core.ColorDanger
	case fraction >= 0.8:
		return core.ColorWarning
	}
	return core.ColorAccent
}

// chatBar is a track filled to fraction, negative for the track alone.
func chatBar(_ *core.Scope, fraction func() float64, fill func() core.Color, s core.Style) core.Node {
	return core.View{Style: core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden, CornerRadius: 3, Background: core.ColorBorder}.Merge(s), Children: []core.Node{
		core.View{Style: core.Style{Height: core.Pct(100), CornerRadius: 3}, StyleFunc: func() core.Style {
			return core.Style{Width: core.Pct(float32(100 * min(max(fraction(), 0), 1))), Background: fill()}
		}},
	}}
}

// chatPaced marks pace, 0 to 1, across bar with a line in the text's color
// two points past its edges; zero leaves bar alone.
func chatPaced(cx *core.Scope, pace float64, bar core.Node) core.Node {
	if pace <= 0 {
		return bar
	}
	return core.View{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{bar,
		core.Canvas{Style: core.Style{Position: core.Absolute, Top: core.Pt(-2), Bottom: core.Pt(-2), Left: core.Pt(0), Right: core.Pt(0)}, Draw: func(d *core.Drawing, s core.Size) {
			const width = 2
			w := float32(s.Width)
			x := min(max(float32(min(pace, 1))*w-width/2, 0), w-width)
			d.BeginPath().RoundRect(x, 0, width, float32(s.Height), width/2).SetFillColor(cx.ResolveColor(core.ColorText)).Fill()
		}},
	}}
}

// chatGauge is a ring on the theme's border, clockwise from twelve o'clock.
func chatGauge(cx *core.Scope, fraction func() float64, fill func() core.Color) core.Node {
	return core.Canvas{Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), FlexShrink: core.NoShrink}, Draw: func(d *core.Drawing, s core.Size) {
		const stroke = 2.5
		r := (float32(s.Width) - stroke) / 2
		x, y := float32(s.Width)/2, float32(s.Height)/2
		d.SetLineWidth(stroke)
		d.BeginPath().Arc(x, y, r, 0, 2*math.Pi, false).SetStrokeColor(cx.ResolveColor(core.ColorBorder)).Stroke()
		if f := fraction(); f > 0 {
			start := float32(-math.Pi / 2)
			d.BeginPath().Arc(x, y, r, start, start+float32(min(f, 1))*2*math.Pi, false).SetStrokeColor(cx.ResolveColor(fill())).Stroke()
		}
	}}
}

// QuotaRow is one account limit, such as Label "5-hour limit", Detail
// "Resets in 2h" and Value "63% left". Fraction is the share that remains,
// 0 to 1; a negative one omits the bar, as for a balance. Pace marks on the
// bar the share that would remain had the limit been used evenly so far,
// usually the time left as a share of its window, so a fill short of the
// mark runs out before it resets; zero omits the mark.
type QuotaRow struct {
	Label, Detail, Value string
	Fraction, Pace       float64
}

// Quota lists an account's limits with accent bars of what remains,
// warning from 20% left and alerting from 5%. The header ends in Countdown,
// such as the time to the next read ("04:59"), a refresh action when
// RefreshLabel is set, which Refreshing disables, and an open action when
// OnOpen's OpenLabel is. Note explains missing or stale rows, and Loading
// shows placeholders until rows are read. Reading usage is the app's.
type Quota struct {
	ID, Title, Note         string
	Countdown               func() string
	RefreshLabel, OpenLabel string
	Refreshing, Loading     func() bool
	Leading                 func(cx *core.Scope, size core.Points) core.Node
	Trailing                View
	Rows                    func() []QuotaRow
	OnRefresh, OnOpen       func()
}

// Render implements core.Node.
func (q Quota) Render(cx *core.Scope) core.Node {
	var head []core.Node
	if q.Leading != nil {
		head = append(head, q.Leading(cx, 13))
	}
	title := core.Text{Content: q.Title, MaxLines: 1, Style: core.Style{FontSize: 12.5, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorTextMuted}}
	head = append(head, title)
	if q.Countdown != nil {
		head = append(head, core.Text{ContentFunc: q.Countdown, MaxLines: 1, Style: core.Style{FontSize: 11.5, FontVariant: core.FontTabularNums, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}})
	}
	if q.RefreshLabel != "" {
		head = append(head, chatQuotaAction(cx, q.RefreshLabel, lucide.RefreshCw, q.Refreshing, q.OnRefresh))
	}
	if q.OpenLabel != "" {
		head = append(head, chatQuotaAction(cx, q.OpenLabel, lucide.ExternalLink, nil, q.OnOpen))
	}
	if q.Trailing != nil {
		head = append(head, core.Func(q.Trailing))
	}
	rows := func() []QuotaRow {
		if q.Rows == nil {
			return nil
		}
		return q.Rows()
	}
	children := []core.Node{
		core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), Height: core.Pt(20), AlignItems: core.AlignCenter, Gap: 6}, Children: head},
		core.Dynamic(func(cx *core.Scope) core.Node {
			var out []core.Node
			for _, row := range rows() {
				out = append(out, chatQuotaRow(cx, row))
			}
			if is(q.Loading) && len(out) == 0 {
				for range 2 {
					out = append(out, core.View{Style: core.Style{Height: core.Pt(6), CornerRadius: 3, Background: chatOverlay}})
				}
			}
			return core.View{Style: core.Style{MinWidth: core.Pt(0), Gap: 7}, Children: out}
		}),
	}
	if q.Note != "" {
		children = append(children, core.Text{Content: q.Note, Style: core.Style{FontSize: 12, Color: core.ColorTextMuted}})
	}
	return core.View{Style: core.Style{MinWidth: core.Pt(0), Gap: 7}, Children: children}
}

func chatQuotaRow(cx *core.Scope, row QuotaRow) core.Node {
	label := core.Text{Content: row.Label, MaxLines: 1, Style: core.Style{FontSize: 12.5, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1), Color: core.ColorText}}
	left := []core.Node{label}
	if row.Detail != "" {
		left = append(left, core.Text{Content: row.Detail, Style: core.Style{FontSize: 11.5, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}})
	}
	value := core.Text{
		Content: row.Value,
		Style:   core.Style{FontSize: 12.5, FlexShrink: core.NoShrink, Color: chatSecondary},
	}
	children := []core.Node{core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 6}, Children: left},
		value,
	}}}
	if row.Fraction >= 0 {
		children = append(children, chatPaced(cx, row.Pace, chatBar(cx, func() float64 { return row.Fraction }, func() core.Color { return chatQuotaColor(row.Fraction) }, core.Style{Height: core.Pt(6)})))
	}
	return core.View{Style: core.Style{MinWidth: core.Pt(0), Gap: 7}, Children: children}
}

// chatQuotaAction is a 20-point icon button with a tooltip in the header.
func chatQuotaAction(_ *core.Scope, label string, icon func() *core.SVG, disabled func() bool, press func()) core.Node {
	return ui.Tooltip{Text: label, Trigger: base.Button{Label: label, Disabled: disabled, OnPress: chatPress(press),
		Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), FlexShrink: core.NoShrink, CornerRadius: 4, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			Hover: &chatActionHoverStyle, FocusVisible: ui.FocusRing(2), Disabled: ui.Dimmed()},
		Children: []core.Node{core.Icon{SVGFunc: icon, Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: core.ColorTextMuted}}}}}
}

func chatQuotaColor(remaining float64) core.Color {
	switch {
	case remaining <= 0.05:
		return core.ColorDanger
	case remaining <= 0.2:
		return core.ColorWarning
	}
	return core.ColorAccent
}

// QuotaSummary is a compact footer control showing Row's Detail, such
// as the time to reset, and a small bar of what remains, or Value for a
// balance. Pressing it opens a panel with every Quota. The app chooses the
// row, usually the limit that applies to the chosen model. Label names it
// and Tooltip is its hover text.
type QuotaSummary struct {
	Label   string
	Tooltip func() string
	Row     func() QuotaRow
	Quotas  []Quota
	TestID  string
}

// Render implements core.Node.
func (q QuotaSummary) Render(cx *core.Scope) core.Node {
	open := core.NewSignal(cx, false)
	face := core.Dynamic(func(cx *core.Scope) core.Node {
		row := q.Row()
		if row.Fraction < 0 {
			return core.Text{Content: row.Value, Style: core.Style{FontSize: 11.5, Color: core.ColorTextMuted}}
		}
		var nodes []core.Node
		if row.Detail != "" {
			nodes = append(nodes, core.Text{Content: row.Detail, Style: core.Style{FontSize: 11.5, Color: core.ColorTextMuted}})
		}
		return append(core.Group(nodes), chatPaced(cx, row.Pace, chatBar(cx, func() float64 { return row.Fraction }, func() core.Color { return core.ColorAccent }, core.Style{Width: core.Pt(48), Height: core.Pt(4), CornerRadius: 2})))
	})
	panel := make([]core.Node, 0, len(q.Quotas))
	for _, quota := range q.Quotas {
		panel = append(panel, quota)
	}
	trigger := base.Popover{Open: open.Get, OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) }, Placement: core.PlaceTop, Align: core.AlignEnd, Offset: 4, Margin: 8,
		Style:     core.Style{Direction: core.Row, Height: core.Pt(20), Padding: core.Symmetric(0, 5), CornerRadius: 5, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, Gap: 6},
		StyleFunc: chatMeterStates(open.Get), Label: q.Label, PopupLabel: q.Label, TestID: q.TestID, Trigger: face, PopupStyleFunc: chatPopup(cx),
		PopupStyle: core.Style{Width: core.Pt(320), MaxWidth: core.Pct(100), Padding: core.All(14), Gap: 14}, Children: panel}
	if q.Tooltip != nil {
		trigger.Tooltip = chatTooltip(cx, q.Tooltip)
	}
	return trigger
}

// SummaryItem is an artifact or result. Its ID is nonempty and unique
// within the summary; Metadata replaces Detail with badges or metrics the
// app builds.
type SummaryItem struct {
	ID, Label, Detail string
	Metadata          View
}

// ResultSummary is a bounded list of artifacts outside the execution
// fold: three, or up to 100 expanded. MoreLabel and LessLabel say the limits
// of the app's collection, and Action opens all of it in a view of the
// app's. Metadata replaces Description. It reads no files.
type ResultSummary struct {
	Title, Description, ActionLabel, MoreLabel, LessLabel string
	Items                                                 []SummaryItem
	Metadata                                              View
	OnAction                                              func()
	OnSelect                                              func(id string)
	Conversation                                          *ConversationState
}

// Render implements core.Node.
func (r ResultSummary) Render(cx *core.Scope) core.Node {
	expanded := core.NewSignal(cx, false)
	title := core.Text{Content: r.Title, Style: core.Style{FontSize: 13, FontWeight: ui.Bold, Color: core.ColorText}}
	titles := []core.Node{title}
	switch {
	case r.Metadata != nil:
		titles = append(titles, core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{core.Func(r.Metadata)}})
	case r.Description != "":
		titles = append(titles, core.Text{Content: r.Description, Style: core.Style{FontSize: 13, Color: core.ColorTextMuted}})
	}
	head := []core.Node{
		core.Icon{SVGFunc: lucide.Files, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: core.ColorTextMuted}},
		core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 4}, Children: titles},
	}
	if r.ActionLabel != "" {
		head = append(head, ui.Button{Text: r.ActionLabel, Variant: ui.ButtonOutline, OnPress: r.OnAction})
	}
	row := func(i SummaryItem) core.Node {
		label := core.Text{Content: i.Label, MaxLines: 1, Style: core.Style{FontSize: 13, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Color: core.ColorText}}
		var trailing core.Node
		if i.Metadata != nil {
			trailing = core.View{Style: core.Style{Direction: core.Row, Gap: 8, FlexShrink: core.NoShrink}, Children: []core.Node{core.Func(i.Metadata)}}
		} else {
			trailing = core.Text{Content: i.Detail, Style: core.Style{FontSize: 13, FlexShrink: core.NoShrink, Color: core.ColorTextMuted}}
		}
		return base.Button{Label: i.Label, OnPress: func(core.PressEvent) {
			if r.OnSelect != nil {
				r.OnSelect(i.ID)
			}
		},
			Style:    core.Style{Direction: core.Row, MinWidth: core.Pt(0), Padding: core.Symmetric(8, 12), AlignItems: core.AlignCenter, Gap: 8},
			Children: []core.Node{label, trailing}}
	}
	children := []core.Node{
		core.View{Style: core.Style{Direction: core.Row, MinWidth: core.Pt(0), AlignItems: core.AlignCenter, Gap: 12, Padding: core.All(12)}, Children: head},
		core.Dynamic(func(*core.Scope) core.Node {
			limit := 3
			if expanded.Get() {
				limit = 100
			}
			rows := make(core.Group, 0, min(len(r.Items), limit))
			for _, i := range r.Items[:min(len(r.Items), limit)] {
				rows = append(rows, row(i))
			}
			return rows
		}),
	}
	if len(r.Items) > 3 {
		children = append(children, base.Button{OnPress: func(core.PressEvent) {
			expanded.Update(func(v bool) bool { return !v })
			r.Conversation.StopFollowing()
		},
			Style: core.Style{Height: core.Pt(ui.ButtonHeight), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Borders: core.Edges{Top: 1},
				BorderColors: core.EdgeColors{Top: core.ColorBorder}, Hover: &chatOverlayHoverStyle},
			Children: []core.Node{core.Text{
				ContentFunc: func() string {
					if expanded.Get() {
						return r.LessLabel
					}
					return r.MoreLabel
				},
				Style: core.Style{FontSize: 13, Color: core.ColorText},
			}}})
	}
	return core.View{Style: core.Style{MinWidth: core.Pt(0), FlexShrink: core.NoShrink, CornerRadius: 12, BorderWidth: 1, Overflow: core.Hidden,
		BorderColor: core.ColorBorder, Background: ui.Alpha(core.ColorText, 0.035)}, Children: children}
}

// chatShimmerPeriod is how long the highlight takes to cross the text and
// rest.
const chatShimmerPeriod = 1800 * time.Millisecond

// Shimmer is a single line of text of Size in Color with a Highlight
// sweeping across it, marking ongoing work. It keeps its natural width
// unless its parent shrinks it, when it ends in an ellipsis. The sweep is a
// mask the platform moves, so it costs no commits. Reduced motion shows
// plain text.
type Shimmer struct {
	Text func() string
	Size core.Points
	// Color is the text's, the muted text's when nil, and Highlight the
	// band's, the text's when nil.
	Color, Highlight func() core.Color
	Style            core.Style
}

// Render implements core.Node.
func (s Shimmer) Render(cx *core.Scope) core.Node {
	baseText := core.Text{ContentFunc: s.Text, MaxLines: 1, Style: core.Style{FontSize: s.Size, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}}
	if s.Color != nil {
		baseText.StyleFunc = func() core.Style { return core.Style{Color: s.Color()} }
	} else {
		baseText.Style.Color = core.ColorTextMuted
	}
	if ui.ReduceMotion(cx) {
		baseText.Style = baseText.Style.Merge(s.Style)
		return baseText
	}
	width := core.NewSignal(cx, core.Points(0))
	phase := core.NewAnimatedValue(cx, 0)
	cx.StartAnimation(core.Loop(core.Timing(phase, 1, core.TimingConfig{Duration: chatShimmerPeriod, Easing: linearEasing}), 0), nil)
	// A band of the highlight's text slides across, while the text in it
	// slides back just as far, so only the band moves.
	band := func() core.Points { return max(width.Get()*0.25, s.Size*1.25) }
	sweep := core.Dynamic(func(cx *core.Scope) core.Node {
		w, b := width.Get(), band()
		if w <= 0 {
			return nil
		}
		x := ui.Lerp(phase, float64(-2*b), float64(w+b))
		mask := core.LinearGradient(90, core.RGBA(0xffffff, 0), core.RGBA(0xffffff, 1), core.RGBA(0xffffff, 0))
		lit := core.Text{ContentFunc: s.Text, MaxLines: 1, Style: core.Style{FontSize: s.Size, Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pt(w),
			Animated: &core.AnimatedStyle{TranslateX: core.Mul(x, core.Constant(-1))}}}
		if s.Color == nil && s.Highlight == nil {
			lit.Style.Color = ui.Mix(core.ColorTextMuted, core.ColorText, 0.75)
		} else {
			lit.StyleFunc = func() core.Style {
				c, hi := core.ColorTextMuted, core.ColorText
				if s.Color != nil {
					c = s.Color()
				}
				if s.Highlight != nil {
					hi = s.Highlight()
				}
				return core.Style{Color: ui.Mix(c, hi, 0.75)}
			}
		}
		return core.View{PointerEvents: core.PointerEventsNone, Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Bottom: core.Pt(0), Width: core.Pt(2 * b), Overflow: core.Hidden,
			Mask: &mask, Animated: &core.AnimatedStyle{TranslateX: x}}, Children: []core.Node{lit}}
	})
	return core.View{OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) }, Style: core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Overflow: core.Hidden}.Merge(s.Style),
		Children: []core.Node{baseText, sweep}}
}

// ChipPopover is a Chip that opens the app's Children in a popover, for a
// choice a Picker's options cannot say: Open is the app's, as OnOpenChange
// reports it.
type ChipPopover struct {
	Chip         Chip
	Open         func() bool
	OnOpenChange func(open bool)
	Children     []core.Node
	// Width is the popover's, 260 when 0.
	Width  core.Points
	Label  string
	TestID string
}

// Render implements core.Node.
func (p ChipPopover) Render(cx *core.Scope) core.Node {
	width := p.Width
	if width <= 0 {
		width = 260
	}
	chip := p.Chip
	chip.Active = p.Open
	style, states := chip.shape()
	return base.Popover{Open: p.Open, OnOpenChange: func(v bool, _ base.Reason) { p.OnOpenChange(v) }, Placement: core.PlaceTop, Align: core.AlignStart, Offset: 4, Margin: 8,
		Style: style, StyleFunc: states, Trigger: core.Group(chip.face(cx)), Label: p.Label, PopupLabel: p.Label, TestID: p.TestID,
		PopupStyle: core.Style{Width: core.Pt(width), MaxWidth: core.Pct(100)}, PopupStyleFunc: chatPopup(cx), Children: p.Children}
}
