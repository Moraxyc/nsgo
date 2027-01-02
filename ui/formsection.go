package ui

import (
	"cmp"

	"github.com/nsgo-dev/nsgo/core"
)

// FormSection is related rows on a rounded card, divided by hairlines from the start of the titles above them, as an inset grouped list of iOS Settings: Title above the card and Footer below it, in the muted color. Its rows are FormRow and FormField, or the app's own nodes, which pad themselves; the rows a core.Group, core.Each, core.Show, core.Dynamic, core.Catch, core.Presence, core.PresenceOf or core.Suspense among them renders each get a hairline of their own, and one that renders nothing gets none. As Adapt.System says, on iOS it has the measures and type of the system's inset grouped lists, on the theme's Surface where that differs from its Background, and in a FormList it is a section of the system's table, which draws its card, hairlines, Title and Footer and takes only the Background of CardStyle.
type FormSection struct {
	Title, Footer string
	// TitleFunc and FooterFunc update the optional text around the card.
	TitleFunc, FooterFunc func() string
	Children              []core.Node
	TestID                string
	Style                 core.Style
	// CardStyle styles the rows' surface. CardStyleFunc merges over it and follows the signals it reads.
	CardStyle     core.Style
	CardStyleFunc func() core.Style
	// DividerInset overrides a row's hairline inset when it returns true. Zero is full width; false keeps the title alignment or 12-point default. It receives the actual row for each row a core.Group or one of those regions renders.
	DividerInset func(row core.Node) (inset core.Points, override bool)
}

// Render implements core.Node.
func (s FormSection) Render(cx *core.Scope) core.Node {
	m := formMeasuresOf(cx)
	if !m.system {
		return s.own(cx, m)
	}
	out := core.SystemListSection{Children: s.Children, TestID: s.TestID, Else: func(cx *core.Scope) core.Node { return s.own(cx, m) },
		Header: func() string { return textValue(s.Title, s.TitleFunc) }, Footer: func() string { return textValue(s.Footer, s.FooterFunc) }}
	if s.CardStyle.Background != 0 || s.CardStyleFunc != nil {
		out.Fill = func() core.Color {
			if s.CardStyleFunc != nil {
				if fill := s.CardStyleFunc().Background; fill != 0 {
					return fill
				}
			}
			return s.CardStyle.Background
		}
	}
	return out
}

// own is the section in ui's look, with m's measures.
func (s FormSection) own(cx *core.Scope, m *formMeasures) core.Node {
	cardFillKey.Provide(cx, s.fill(cx, m))
	rows := make([]core.Node, len(s.Children))
	for i, child := range s.Children {
		rows[i] = s.divided(child, m)
	}
	var nodes []core.Node
	if s.Title != "" || s.TitleFunc != nil {
		nodes = append(nodes, core.Show{When: func() bool { return textValue(s.Title, s.TitleFunc) != "" }, Then: func(*core.Scope) core.Node {
			title := textNode(s.Title, s.TitleFunc, m.header, m.headerWeight, core.ColorTextMuted)
			title.Role = core.RoleHeader
			title.Style.Padding = core.Symmetric(0, m.pad)
			return title
		}})
	}

	card, cardFunc := core.Style{CornerRadius: m.radius, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden, Background: Alpha(core.ColorText, formCardTint)}.Merge(s.CardStyle), s.CardStyleFunc
	if m.system && s.CardStyle.Background == 0 {
		// The system's cards are the theme's Surface on its Background, where a theme tells the two apart.
		colors, own := ColorsOf(cx), cardFunc
		cardFunc = func() core.Style {
			var style core.Style
			if surface := colors.Surface(); surface != colors.Background() {
				style.Background = surface
			}
			if own != nil {
				style = style.Merge(own())
			}
			return style
		}
	}
	nodes = append(nodes, core.View{Style: card, StyleFunc: cardFunc, Children: rows})
	if s.Footer != "" || s.FooterFunc != nil {
		nodes = append(nodes, core.Show{When: func() bool { return textValue(s.Footer, s.FooterFunc) != "" }, Then: func(*core.Scope) core.Node {
			footer := textNode(s.Footer, s.FooterFunc, m.footer, Regular, core.ColorTextMuted)
			footer.Style.LineHeight, footer.Style.Padding = m.footerLine, core.Symmetric(0, m.pad)
			return footer
		}})
	}

	return core.View{TestID: s.TestID, Style: core.Style{Gap: 6}.Merge(s.Style), Children: nodes}
}

// cardFillKey is the opaque color of the card around a row, which keeps the row's swipe actions hidden under it.
var cardFillKey = core.NewKey[func() core.Color]("ui.formCardFill", nil)

// formCardTint is how much of the text's color fills ui's card.
const formCardTint = 0.045

// fill is the card's color as it shows on the page's Background.
func (s FormSection) fill(cx *core.Scope, m *formMeasures) func() core.Color {
	colors := ColorsOf(cx)
	return func() core.Color {
		if s.CardStyleFunc != nil {
			if fill := s.CardStyleFunc().Background; fill != 0 {
				return fill
			}
		}
		if s.CardStyle.Background != 0 {
			return s.CardStyle.Background
		}
		if surface := colors.Surface(); m.system && surface != colors.Background() {
			return surface
		}
		return Mix(core.ColorBackground, core.ColorText, formCardTint)
	}
}

// divided is node with a hairline below each row it renders, so a row takes and keeps its own as it comes, goes and moves: each node of a core.Group, and each node a region (core.Each, core.Show, core.Dynamic, core.Catch, core.Presence, core.PresenceOf or core.Suspense) builds, divided again under the scope it was built in, so a branch or row that renders nothing leaves no hairline. The card's last view hides its hairline.
func (s FormSection) divided(node core.Node, m *formMeasures) core.Node {
	if node == nil {
		return nil
	}
	if group, ok := node.(core.Group); ok {
		out := make(core.Group, len(group))
		for i, child := range group {
			out[i] = s.divided(child, m)
		}
		return out
	}
	if region, ok := core.WrapRegion(node, func(_ *core.Scope, built core.Node) core.Node { return s.divided(built, m) }); ok {
		return region
	}
	return core.Group{node, s.formDivider(node, m)}
}

// formDivider is the hairline below row, which hides as the card's last view.
func (s FormSection) formDivider(row core.Node, m *formMeasures) core.Node {
	inset := formRowLead(row, m)
	if s.DividerInset != nil {
		if value, override := s.DividerInset(row); override {
			inset = value
		}
	}
	return core.View{Class: "last:hidden", Style: core.Style{Height: core.Pt(1), Margin: core.Edges{Left: inset}, Background: ColorLine}}
}

// The rows' metrics in ui's look: their least height, their padding at the sides and
// the tile an icon sits on.
const (
	formRowHeight core.Points = 40
	formRowPad    core.Points = 12
	formRowGap    core.Points = 10
	formIconTile  core.Points = 24
)

// formMeasures are a section's measures and type.
type formMeasures struct {
	system                               bool // iOS's, not ui's
	height, padY, pad, gap, tile, radius core.Points
	// textPad is the room above and below a row's text beside its padding, which leaves a control the row's height.
	textPad                                              core.Points
	title, titleLine, detail, detailLine, value, chevron core.Points
	header, footer, footerLine                           core.Points
	headerWeight                                         core.FontWeight
}

var (
	formOwn = formMeasures{height: formRowHeight, padY: 6, pad: formRowPad, gap: formRowGap, tile: formIconTile, radius: RadiusCard,
		title: TypeBody.FontSize, titleLine: TypeBody.LineHeight, detail: 11.5, detailLine: 15, value: 13, chevron: 13,
		header: 12, headerWeight: Medium, footer: 11.5, footerLine: 16}
	formOwnTouch = func() formMeasures { m := formOwn; m.height = 48; return m }()
	// formIOS are iOS 26's inset grouped lists, and formIOS18 those before it.
	formIOS = formMeasures{system: true, height: 52, padY: 4, pad: 16, gap: 12, tile: 30, radius: 26, textPad: 6,
		title: 17, titleLine: 22, detail: 15, detailLine: 20, value: 17, chevron: 14,
		header: 17, headerWeight: Semibold, footer: 13, footerLine: 18}
	formIOS18 = func() formMeasures {
		m := formIOS
		m.height, m.padY, m.radius, m.header, m.headerWeight = 44, 2, 10, 13, Regular
		return m
	}()
)

// formMeasuresOf are the measures of the sections in cx: ui's, taller in the touch form (SetAdapt), or iOS's under Adapt.System.
func formMeasuresOf(cx *core.Scope) *formMeasures {
	switch {
	case systemControls(cx) && core.Untracked(cx, func() bool { return core.SystemButtonAvailable(cx) }):
		if v := core.Untracked(cx, cx.Env().OSVersion); v.Major != 0 && v.Major < 26 {
			return &formIOS18
		}
		return &formIOS
	case touchForm(cx):
		return &formOwnTouch
	}
	return &formOwn
}

// FormRowMargin returns the room the rows of the FormSection around cx leave at their sides, for a row of the app's own to start and end where a FormRow's texts do: ui's, or in iOS's own list its cells', which differs by iPhone.
func FormRowMargin(cx *core.Scope) func() core.Points {
	pad, margin := formMeasuresOf(cx).pad, core.SystemListMargin(cx)
	return func() core.Points { return cmp.Or(margin(), pad) }
}

// formRowLead is where the hairline below row starts, aligned with the
// title after the row's leading slot.
func formRowLead(row core.Node, m *formMeasures) core.Points {
	var width core.Points
	switch r := row.(type) {
	case FormRow:
		width = r.leadingWidth(m)
	case *FormRow:
		if r != nil {
			width = r.leadingWidth(m)
		}
	}
	if width != 0 {
		return m.pad + width + m.gap
	}
	return m.pad
}
