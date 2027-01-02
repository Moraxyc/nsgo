package ui

import (
	"cmp"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	listRowLeadingWidth core.Points = 18
	listRowSubIconSize  core.Points = 12
)

// ListRow is a compact one- or two-line row for a list or sidebar. Line 1
// places Leading or Icon in a fixed-width slot, a single-line truncated Title
// filling the remaining width, and optional Trailing content. When any subtitle
// field is set, line 2 places SubtitleLeading or SubtitleIcon centered in a
// slot of the same width directly under line 1's slot, a single-line truncated
// Subtitle, and optional SubtitleTrailing content.
//
// When Selected or OnPress is set, ListRow draws the list selection look
// (default and selected, with no hover or press fill) and takes presses;
// otherwise it renders its row content alone so ui.List or ui.Sidebar can
// supply the row's padding, selection and focus.
type ListRow struct {
	// Icon draws a leading glyph on line 1, read reactively. Leading replaces
	// Icon with a custom node.
	Icon    func() *core.SVG
	Leading core.Node
	// LeadingWidth is the width of the leading icon column shared by both
	// lines, 18 points when zero.
	LeadingWidth core.Points
	// IconTint colors Icon, the accent color when nil.
	IconTint func() core.Color
	// Title is line 1's single-line truncated label. TitleFunc replaces Title
	// and updates in place.
	Title     string
	TitleFunc func() string
	// Trailing ends line 1 without shrinking.
	Trailing core.Node
	// SubtitleIcon draws a small glyph centered under line 1's leading slot,
	// read reactively. SubtitleLeading replaces SubtitleIcon with a custom node.
	SubtitleIcon    func() *core.SVG
	SubtitleLeading core.Node
	// SubtitleIconTint colors SubtitleIcon, the muted color when nil.
	SubtitleIconTint func() core.Color
	// Subtitle is line 2's single-line truncated secondary text. SubtitleFunc
	// replaces Subtitle and updates in place.
	Subtitle     string
	SubtitleFunc func() string
	// SubtitleTrailing ends line 2 without shrinking.
	SubtitleTrailing core.Node
	// Selected marks the row chosen, drawing a faint fill of the text's color
	// with no hover or press fill.
	Selected func() bool
	// Dimmed fades the row's content while it returns true, for a done or muted
	// item; it stays selectable.
	Dimmed func() bool
	// OnPress runs when the row is pressed.
	OnPress  func()
	Disabled func() bool
	// Label names a pressable row for assistive technology, Title by default.
	// LabelFunc replaces Label and updates in place.
	Label     string
	LabelFunc func() string
	TestID    string
	// TestIDFunc replaces TestID and follows the signals it reads.
	TestIDFunc func() string
	Style      core.Style
	StyleFunc  func() core.Style
	// inheritsColor leaves the title's color to the row around it, a Sidebar's.
	inheritsColor bool
}

var (
	listRowTitleStyle = core.Style{
		FontSize:   TypeBody.FontSize,
		LineHeight: TypeBody.LineHeight,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		MinWidth:   core.Pt(0),
		Color:      core.ColorText,
	}
	listRowSubtitleStyle = core.Style{
		FontSize:   11.5,
		FontWeight: Regular,
		LineHeight: 15,
		FlexGrow:   1,
		FlexShrink: core.Shrink(1),
		MinWidth:   core.Pt(0),
		Color:      core.ColorTextMuted,
	}
	listRowInteractiveBaseStyle = core.Style{
		Width:        core.Pct(100),
		Gap:          2,
		MinWidth:     core.Pt(0),
		Padding:      core.Symmetric(6, 8),
		CornerRadius: RadiusControl,
		Cursor:       core.CursorDefault,
		Selected:     &listSelectedStyle,
		FocusVisible: FocusRing(-2),
	}
	listRowStaticBaseStyle = core.Style{
		Width:      core.Pct(100),
		Gap:        2,
		FlexShrink: core.Shrink(1),
		MinWidth:   core.Pt(0),
	}
	listRowLineStyle = core.Style{
		Direction:  core.Row,
		AlignItems: core.AlignCenter,
		Gap:        8,
		MinWidth:   core.Pt(0),
	}
	listRowDefaultSlotStyle = core.Style{
		Width:          core.Pt(listRowLeadingWidth),
		FlexShrink:     core.NoShrink,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}
	listRowSubIconSlotStyle = core.Style{
		Width:          core.Pt(listRowSubIconSize),
		FlexShrink:     core.NoShrink,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}
	listRowTrailingStyle = core.Style{
		FlexShrink:     core.NoShrink,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}
	listRowDimmedWrapStyle = core.Style{
		Gap:      2,
		MinWidth: core.Pt(0),
	}
)

// Render implements core.Node.
func (r ListRow) Render(_ *core.Scope) core.Node {
	hasLeading := r.Leading != nil || r.Icon != nil
	hasSubLeading := r.SubtitleLeading != nil || r.SubtitleIcon != nil
	slotW := cmp.Or(r.LeadingWidth, listRowLeadingWidth)

	line1Cap := 1
	if hasLeading {
		line1Cap++
	}
	if r.Trailing != nil {
		line1Cap++
	}
	line1Children := make([]core.Node, 0, line1Cap)
	if hasLeading {
		lead := r.Leading
		if lead == nil {
			sz := min(iconSize, slotW)
			if tint := r.IconTint; tint != nil {
				lead = core.Icon{SVGFunc: r.Icon, Style: core.Style{Width: core.Pt(sz), Height: core.Pt(sz)}, StyleFunc: func() core.Style { return core.Style{Color: tint()} }}
			} else {
				lead = core.Icon{SVGFunc: r.Icon, Style: core.Style{Width: core.Pt(sz), Height: core.Pt(sz), Color: core.ColorAccent}}
			}
		}
		slotStyle := listRowDefaultSlotStyle
		if slotW != listRowLeadingWidth {
			slotStyle.Width = core.Pt(slotW)
		}
		line1Children = append(line1Children, core.View{
			Style:    slotStyle,
			Children: []core.Node{lead},
		})
	}
	titleText, titleFunc := textPair(r.Title, r.TitleFunc)
	titleStyle := listRowTitleStyle
	if r.inheritsColor {
		titleStyle.Color = 0
	}
	line1Children = append(line1Children, core.Text{
		Content:     titleText,
		ContentFunc: titleFunc,
		MaxLines:    1,
		Style:       titleStyle,
	})
	if r.Trailing != nil {
		line1Children = append(line1Children, core.View{
			Style:    listRowTrailingStyle,
			Children: []core.Node{r.Trailing},
		})
	}
	line1 := core.View{
		Style:    listRowLineStyle,
		Children: line1Children,
	}

	var lines []core.Node
	hasSubStatic := r.Subtitle != "" || r.SubtitleIcon != nil || r.SubtitleLeading != nil || r.SubtitleTrailing != nil
	if hasSubStatic {
		lines = []core.Node{line1, buildListRowLine2(hasLeading, hasSubLeading, slotW, r.LeadingWidth, r.SubtitleLeading, r.SubtitleIcon, r.SubtitleIconTint, r.Subtitle, r.SubtitleFunc, r.SubtitleTrailing)}
	} else if r.SubtitleFunc != nil {
		subLeading, subIcon, subIconTint := r.SubtitleLeading, r.SubtitleIcon, r.SubtitleIconTint
		subTitle, subTitleFunc, subTrailing := r.Subtitle, r.SubtitleFunc, r.SubtitleTrailing
		leadingWidth := r.LeadingWidth
		lines = []core.Node{line1, core.Show{
			When: func() bool { return subTitleFunc() != "" },
			Then: func(*core.Scope) core.Node {
				return buildListRowLine2(hasLeading, hasSubLeading, slotW, leadingWidth, subLeading, subIcon, subIconTint, subTitle, subTitleFunc, subTrailing)
			},
		}}
	} else {
		lines = []core.Node{line1}
	}

	dimmed := r.Dimmed
	interactive := r.Selected != nil || r.OnPress != nil
	if !interactive {
		var styleFunc func() core.Style
		if dimmed != nil || r.StyleFunc != nil {
			rowStyleFunc := r.StyleFunc
			styleFunc = func() core.Style {
				var s core.Style
				if dimmed != nil && dimmed() {
					s.Opacity = core.Alpha(dimmedOpacity)
				}
				if rowStyleFunc != nil {
					s = s.Merge(rowStyleFunc())
				}
				return s
			}
		}
		return core.View{
			TestID:     r.TestID,
			TestIDFunc: r.TestIDFunc,
			Style:      mergeStyle(listRowStaticBaseStyle, r.Style),
			StyleFunc:  styleFunc,
			Children:   lines,
		}
	}

	content := lines
	if dimmed != nil {
		content = []core.Node{core.View{
			Style: listRowDimmedWrapStyle,
			StyleFunc: func() core.Style {
				if dimmed() {
					return core.Style{Opacity: core.Alpha(dimmedOpacity)}
				}
				return core.Style{}
			},
			Children: lines,
		}}
	}

	rootStyle := mergeStyle(listRowInteractiveBaseStyle, r.Style)
	rootStyleFunc := r.StyleFunc
	if r.OnPress == nil {
		return core.View{
			TestID:     r.TestID,
			TestIDFunc: r.TestIDFunc,
			Selected:   r.Selected,
			Style:      rootStyle,
			StyleFunc:  rootStyleFunc,
			Children:   content,
		}
	}
	if rootStyle.Disabled == nil {
		rootStyle.Disabled = Dimmed()
	}
	if sel, dis := r.Selected, r.Disabled; sel != nil && dis != nil {
		rowStyleFunc := r.StyleFunc
		selStyle := *rootStyle.Selected
		rootStyleFunc = func() core.Style {
			var s core.Style
			if rowStyleFunc != nil {
				s = rowStyleFunc()
			}
			if dis() && sel() {
				// A disabled view leaves its Selected style out.
				if s.Selected != nil {
					s = s.Merge(*s.Selected)
				} else {
					s = s.Merge(selStyle)
				}
			}
			return s
		}
	}
	onPress := r.OnPress
	label, labelFunc := textBinding(r.Label, r.LabelFunc, r.Title, r.TitleFunc)
	return base.Button{
		Label:      label,
		LabelFunc:  labelFunc,
		Selected:   r.Selected,
		Disabled:   r.Disabled,
		TestID:     r.TestID,
		TestIDFunc: r.TestIDFunc,
		OnPress:    func(core.PressEvent) { onPress() },
		Style:      rootStyle,
		StyleFunc:  rootStyleFunc,
		Children:   content,
	}
}

func buildListRowLine2(
	hasLeading, hasSubLeading bool,
	slotW, leadingWidth core.Points,
	subLeading core.Node,
	subIcon func() *core.SVG,
	subIconTint func() core.Color,
	subTitle string,
	subTitleFunc func() string,
	subTrailing core.Node,
) core.Node {
	line2Cap := 1
	if hasLeading || hasSubLeading {
		line2Cap++
	}
	if subTrailing != nil {
		line2Cap++
	}
	line2Children := make([]core.Node, 0, line2Cap)
	if hasLeading || hasSubLeading {
		slotStyle := listRowTrailingStyle
		subSlotW := slotW
		if !hasLeading && leadingWidth == 0 {
			if subLeading == nil {
				subSlotW = listRowSubIconSize
				slotStyle = listRowSubIconSlotStyle
			}
		} else if subSlotW == listRowLeadingWidth {
			slotStyle = listRowDefaultSlotStyle
		} else {
			slotStyle.Width = core.Pt(subSlotW)
		}
		var slotChildren []core.Node
		if subLeading != nil {
			slotChildren = []core.Node{subLeading}
		} else if subIcon != nil {
			sz := min(listRowSubIconSize, subSlotW)
			if subIconTint != nil {
				slotChildren = []core.Node{core.Icon{SVGFunc: subIcon, Style: core.Style{Width: core.Pt(sz), Height: core.Pt(sz)}, StyleFunc: func() core.Style { return core.Style{Color: subIconTint()} }}}
			} else {
				slotChildren = []core.Node{core.Icon{SVGFunc: subIcon, Style: core.Style{Width: core.Pt(sz), Height: core.Pt(sz), Color: core.ColorTextMuted}}}
			}
		}
		line2Children = append(line2Children, core.View{
			Style:    slotStyle,
			Children: slotChildren,
		})
	}
	subText, subFunc := textPair(subTitle, subTitleFunc)
	line2Children = append(line2Children, core.Text{
		Content:     subText,
		ContentFunc: subFunc,
		MaxLines:    1,
		Style:       listRowSubtitleStyle,
	})
	if subTrailing != nil {
		line2Children = append(line2Children, core.View{
			Style:    listRowTrailingStyle,
			Children: []core.Node{subTrailing},
		})
	}
	return core.View{
		Style:    listRowLineStyle,
		Children: line2Children,
	}
}
