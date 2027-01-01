package ui

import "github.com/nsgo-dev/nsgo/core"

// BadgeVariant is a Badge's look.
type BadgeVariant uint8

const (
	// BadgeNeutral is the bordered surface. It is the default.
	BadgeNeutral BadgeVariant = iota
	// BadgeAccent tints the capsule with the accent.
	BadgeAccent
	// BadgeSuccess tints the capsule with the success color.
	BadgeSuccess
	// BadgeWarn tints the capsule with the warning color.
	BadgeWarn
	// BadgeDanger tints the capsule with the danger color.
	BadgeDanger
)

// tint is the color a variant tints the capsule with, and false for a
// variant with none.
func (v BadgeVariant) tint() (core.Color, bool) {
	switch v {
	case BadgeAccent:
		return core.ColorAccent, true
	case BadgeSuccess:
		return core.ColorSuccess, true
	case BadgeWarn:
		return core.ColorWarning, true
	case BadgeDanger:
		return core.ColorDanger, true
	}
	return 0, false
}

var (
	badgeBaseBoxStyle  = core.Style{Padding: core.Symmetric(2, 8), AlignSelf: core.AlignStart, CornerRadius: 12, JustifyContent: core.JustifyCenter, BorderWidth: 1}
	badgeBaseTextStyle = core.Style{FontSize: 11, FontWeight: Medium}

	badgeBoxColorStyles  [5]core.Style
	badgeFullBoxStyles   [5]core.Style
	badgeTextColors      [5]core.Color
	badgeTextColorStyles [5]core.Style
	badgeFullTextStyles  [5]core.Style
)

func init() {
	for i := range badgeBoxColorStyles {
		v := BadgeVariant(i)
		var box core.Style
		var tc core.Color
		if tint, ok := v.tint(); ok {
			box = core.Style{Background: Mix(core.ColorBackground, tint, 0.12), BorderColor: Mix(core.ColorBackground, tint, 0.3)}
			tc = Mix(tint, core.ColorText, 0.3)
		} else {
			box = core.Style{Background: core.ColorSurface, BorderColor: core.ColorBorder}
			tc = core.ColorText
		}
		badgeBoxColorStyles[i] = box
		fullBox := badgeBaseBoxStyle
		fullBox.Background, fullBox.BorderColor = box.Background, box.BorderColor
		badgeFullBoxStyles[i] = fullBox
		badgeTextColors[i] = tc
		badgeTextColorStyles[i] = core.Style{Color: tc}
		fullText := badgeBaseTextStyle
		fullText.Color = tc
		badgeFullTextStyles[i] = fullText
	}
}

func (v BadgeVariant) idx() int {
	if int(v) < len(badgeBoxColorStyles) {
		return int(v)
	}
	return int(BadgeNeutral)
}

// A tinted badge's text leans to the text's color, and its rim to the page's.
func (v BadgeVariant) boxStyle() core.Style { return badgeBoxColorStyles[v.idx()] }

func (v BadgeVariant) textColor() core.Color { return badgeTextColors[v.idx()] }

// Badge is a small label in a capsule: Text, or what TextFunc returns, in Variant, or the one VariantFunc returns. Style is merged over the capsule's, its colors included, and TestID names the capsule for tests.
type Badge struct {
	Text        string
	TextFunc    func() string
	Variant     BadgeVariant
	VariantFunc func() BadgeVariant
	Style       core.Style
	TestID      string
}

// Render implements core.Node.
func (b Badge) Render(_ *core.Scope) core.Node {
	txt, txtFn := textPair(b.Text, b.TextFunc)
	hasStyle := !b.Style.IsZero()
	if b.VariantFunc == nil {
		idx := b.Variant.idx()
		box := badgeFullBoxStyles[idx]
		if hasStyle {
			box = box.Merge(b.Style)
		}
		return core.View{
			TestID: b.TestID,
			Style:  box,
			Children: []core.Node{core.Text{
				Content:     txt,
				ContentFunc: txtFn,
				Style:       badgeFullTextStyles[idx],
			}},
		}
	}
	variantFn := b.VariantFunc
	base := badgeBaseBoxStyle
	var boxStyleFunc func() core.Style
	if hasStyle {
		style := b.Style
		base = base.Merge(style)
		boxStyleFunc = func() core.Style {
			return badgeBoxColorStyles[variantFn().idx()].Merge(style)
		}
	} else {
		boxStyleFunc = func() core.Style {
			return badgeBoxColorStyles[variantFn().idx()]
		}
	}
	return core.View{
		TestID:    b.TestID,
		Style:     base,
		StyleFunc: boxStyleFunc,
		Children: []core.Node{core.Text{
			Content:     txt,
			ContentFunc: txtFn,
			Style:       badgeBaseTextStyle,
			StyleFunc:   func() core.Style { return badgeTextColorStyles[variantFn().idx()] },
		}},
	}
}
