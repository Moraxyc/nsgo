//go:build !nsgo_steam

package updater

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
)

// promptNotesText renders release notes from textview's Markdown parser alone.
// It deliberately does not mount the textview package's view component: that
// widget draws images and link menus, which would link image decoding and
// menu-icon services into every app that carries the update window.
func promptNotesText(cx *core.Scope, markdown string) core.Node {
	doc := textview.Parse(markdown)
	children := noteBlocks(cx, doc.Blocks)
	if footnotes := noteFootnotes(cx, doc.Footnotes); footnotes != nil {
		children = append(children, footnotes)
	}
	return core.View{
		TestID:   "updater.notes.text",
		Style:    core.Style{Direction: core.Column, Gap: 12},
		Children: children,
	}
}

func noteText(cx *core.Scope, content []textview.Inline, style core.Style) core.Node {
	spans := noteSpans(cx, content, core.Style{})
	if len(spans) == 0 {
		return nil
	}
	return core.Text{Spans: spans, Style: style, Selectable: core.SelectableOn}
}

func noteBlocks(cx *core.Scope, blocks []textview.Block) []core.Node {
	var out []core.Node
	for _, block := range blocks {
		if node := noteBlock(cx, block); node != nil {
			out = append(out, node)
		}
	}
	return out
}

func noteBlock(cx *core.Scope, block textview.Block) core.Node {
	base := promptTypeBody.Merge(core.Style{Color: core.ColorText})
	switch b := block.(type) {
	case textview.Paragraph:
		return noteText(cx, b.Content, base)
	case textview.Heading:
		return noteText(cx, b.Content, promptNoteHeadingStyle(b.Level))
	case textview.Blockquote:
		return noteBlockquote(cx, b)
	case textview.List:
		return noteList(cx, b)
	case textview.CodeBlock:
		return core.View{
			Style: core.Style{
				Direction:    core.Column,
				Padding:      core.All(12),
				Background:   core.ColorSurfaceHover,
				BorderWidth:  1,
				BorderColor:  core.ColorBorder,
				CornerRadius: promptRadiusControl,
			},
			Children: []core.Node{core.Text{
				Content:    b.Code,
				Style:      promptTypeCode.Merge(core.Style{Color: core.ColorText}),
				Selectable: core.SelectableOn,
			}},
		}
	case textview.Table:
		return noteTable(cx, b)
	case textview.Rule:
		return core.View{Style: core.Style{Height: core.Pt(1), Background: core.ColorBorder, Margin: core.Symmetric(8, 0)}}
	case textview.Details:
		children := []core.Node{noteText(cx, b.Summary, promptTypeLabel.Merge(core.Style{Color: core.ColorText, FontWeight: core.FontWeightSemibold}))}
		children = append(children, noteBlocks(cx, b.Children)...)
		if len(children) == 0 {
			return nil
		}
		return core.View{
			Style:    core.Style{Direction: core.Column, Gap: 8, Padding: core.Symmetric(8, 12), BorderWidth: 1, BorderColor: core.ColorBorder, CornerRadius: promptRadiusControl},
			Children: children,
		}
	case textview.Math:
		return core.Text{
			Content:    b.TeX,
			Style:      promptTypeCode.Merge(core.Style{Color: core.ColorText, Padding: core.All(12), Background: core.ColorSurfaceHover, CornerRadius: promptRadiusControl}),
			Selectable: core.SelectableOn,
		}
	case textview.Custom:
		if len(b.Children) > 0 {
			return core.View{Style: core.Style{Direction: core.Column, Gap: 8}, Children: noteBlocks(cx, b.Children)}
		}
		if len(b.Content) > 0 {
			return noteText(cx, b.Content, base)
		}
		if b.Text != "" {
			return core.Text{Content: b.Text, Style: base, Selectable: core.SelectableOn}
		}
	}
	return nil
}

func promptNoteHeadingStyle(level int) core.Style {
	semibold := core.Style{Color: core.ColorText, FontWeight: core.FontWeightSemibold}
	margin := core.Style{Margin: core.Edges{Top: 8}}
	switch level {
	case 1:
		return promptTypeBody.Merge(semibold).Merge(margin).Merge(core.Style{FontSize: 24, LineHeight: 31})
	case 2:
		return promptTypeHeading.Merge(semibold).Merge(margin)
	case 3:
		return promptTypeTitle.Merge(semibold).Merge(margin)
	case 4:
		return promptTypeLabel.Merge(semibold).Merge(margin).Merge(core.Style{FontSize: 14, LineHeight: 19})
	case 6:
		return promptTypeLabel.Merge(core.Style{Color: core.ColorTextMuted, FontWeight: core.FontWeightSemibold}).Merge(margin)
	default:
		return promptTypeLabel.Merge(semibold).Merge(margin)
	}
}

func noteBlockquote(cx *core.Scope, b textview.Blockquote) core.Node {
	border := core.ColorBorder
	title := ""
	switch b.Alert {
	case textview.AlertNote, textview.AlertImportant:
		border, title = core.ColorAccent, b.Alert.String()
	case textview.AlertTip:
		border, title = core.ColorSuccess, b.Alert.String()
	case textview.AlertWarning:
		border, title = core.ColorWarning, b.Alert.String()
	case textview.AlertCaution:
		border, title = core.ColorDanger, b.Alert.String()
	}
	children := noteBlocks(cx, b.Children)
	if title != "" {
		heading := core.Text{Content: title, Style: promptTypeLabel.Merge(core.Style{Color: border, FontWeight: core.FontWeightSemibold})}
		children = append([]core.Node{heading}, children...)
	}
	if len(children) == 0 {
		return nil
	}
	style := core.Style{Direction: core.Column, Gap: 8, Padding: core.Edges{Left: 12}, Borders: core.Edges{Left: 3}, BorderColors: core.EdgeColors{Left: border}}
	if b.Alert != textview.AlertNone {
		style.Background = core.ColorSurfaceHover
		style.Padding = core.Symmetric(8, 12)
		style.CornerRadii = core.Corners{TopRight: promptRadiusSmall, BottomRight: promptRadiusSmall}
	}
	return core.View{Style: style, Children: children}
}

func noteList(cx *core.Scope, list textview.List) core.Node {
	rows := make([]core.Node, 0, len(list.Items))
	for i, item := range list.Items {
		var marker core.Node
		if item.Task {
			marker = noteTaskMarker(item.Done)
		} else {
			label := "•"
			if list.Ordered {
				start := max(list.Start, 1)
				label = strconv.Itoa(start+i) + "."
			}
			marker = core.Text{Content: label, Style: promptTypeBody.Merge(core.Style{Color: core.ColorTextMuted, MinWidth: core.Pt(promptIconSize)})}
		}
		content := core.View{
			Style:    core.Style{Direction: core.Column, Gap: 4, FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
			Children: noteBlocks(cx, item.Children),
		}
		rows = append(rows, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 8}, Children: []core.Node{marker, content}})
	}
	if len(rows) == 0 {
		return nil
	}
	return core.View{Style: core.Style{Direction: core.Column, Gap: 4}, Children: rows}
}

func noteTaskMarker(done bool) core.Node {
	box := core.Style{
		Width:          core.Pt(promptIconSize),
		Height:         core.Pt(promptIconSize),
		FlexShrink:     core.NoShrink,
		Margin:         core.Edges{Top: (promptTypeBody.LineHeight - promptIconSize) / 2},
		CornerRadius:   promptRadiusSmall,
		BorderWidth:    1,
		BorderColor:    core.ColorBorder,
		Background:     core.ColorBackground,
		AlignItems:     core.AlignCenter,
		JustifyContent: core.JustifyCenter,
	}
	children := []core.Node{}
	if done {
		box.BorderWidth = 0
		box.Background = core.ColorAccent
		children = append(children, core.Text{Content: "✓", Style: promptTypeCaption.Merge(core.Style{FontWeight: core.FontWeightSemibold, Color: core.ColorAccentText})})
	}
	return core.View{Style: box, Children: children}
}

func noteTable(cx *core.Scope, table textview.Table) core.Node {
	rows := make([][]textview.TableCell, 0, 1+len(table.Rows))
	if len(table.Head) > 0 {
		rows = append(rows, table.Head)
	}
	rows = append(rows, table.Rows...)
	rowNodes := make([]core.Node, 0, len(rows))
	for r, row := range rows {
		cells := make([]core.Node, 0, len(row))
		for c, cell := range row {
			span := max(cell.ColSpan, 1)
			textStyle := promptTypeBody.Merge(core.Style{Color: core.ColorText})
			viewStyle := core.Style{FlexGrow: float32(span), FlexBasis: core.Pt(0), FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Padding: core.Symmetric(8, 12), Direction: core.Column}
			if r == 0 && len(table.Head) > 0 {
				textStyle = textStyle.Merge(core.Style{FontWeight: core.FontWeightSemibold})
				viewStyle.Background = core.ColorSurfaceHover
			}
			if r > 0 {
				viewStyle.Borders.Top = 1
				viewStyle.BorderColors.Top = core.ColorBorder
			}
			if c < len(table.Align) {
				switch table.Align[c] {
				case textview.AlignCenter:
					textStyle = textStyle.Merge(core.Style{TextAlign: core.TextAlignCenter})
				case textview.AlignRight:
					textStyle = textStyle.Merge(core.Style{TextAlign: core.TextAlignRight})
				}
			}
			var cellChildren []core.Node
			if text := noteText(cx, cell.Content, textStyle); text != nil {
				cellChildren = append(cellChildren, text)
			}
			cells = append(cells, core.View{Style: viewStyle, Children: cellChildren})
		}
		rowNodes = append(rowNodes, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignStretch}, Children: cells})
	}
	if len(rowNodes) == 0 {
		return nil
	}
	return core.View{
		Style: core.Style{
			Direction:    core.Column,
			BorderWidth:  1,
			BorderColor:  core.ColorBorder,
			CornerRadius: promptRadiusControl,
			Overflow:     core.Hidden,
		},
		Children: rowNodes,
	}
}

func noteFootnotes(cx *core.Scope, footnotes []textview.Footnote) core.Node {
	var rows []core.Node
	for _, footnote := range footnotes {
		children := noteBlocks(cx, footnote.Children)
		if len(children) == 0 {
			continue
		}
		label := core.Text{Content: "[" + strconv.Itoa(footnote.Index) + "]", Style: promptTypeCaption.Merge(core.Style{Color: core.ColorTextMuted})}
		rows = append(rows, core.View{
			Style:    core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 8},
			Children: append([]core.Node{label}, core.View{Style: core.Style{Direction: core.Column, Gap: 4, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: children}),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return core.View{
		Style:    core.Style{Direction: core.Column, Gap: 4, Padding: core.Edges{Top: 12}, Borders: core.Edges{Top: 1}, BorderColors: core.EdgeColors{Top: core.ColorBorder}},
		Children: rows,
	}
}

func noteSpans(cx *core.Scope, content []textview.Inline, style core.Style) []core.Span {
	var spans []core.Span
	for _, inline := range content {
		switch in := inline.(type) {
		case textview.Text:
			if in.Text != "" {
				spans = append(spans, core.Span{Content: in.Text, Style: style})
			}
		case textview.Strong:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{FontWeight: core.FontWeightSemibold}))...)
		case textview.Emphasis:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{FontStyle: core.FontStyleItalic}))...)
		case textview.Strikethrough:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{TextDecoration: core.TextDecorationLineThrough}))...)
		case textview.Underline:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{TextDecoration: core.TextDecorationUnderline}))...)
		case textview.Mark:
			background := in.Color
			if background == 0 {
				background = core.ColorSelection
			}
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{Background: background}))...)
		case textview.Span:
			next := style
			if in.Color != 0 {
				next = next.Merge(core.Style{Color: in.Color})
			}
			if in.Background != 0 {
				next = next.Merge(core.Style{Background: in.Background})
			}
			spans = append(spans, noteSpans(cx, in.Content, next)...)
		case textview.Spoiler:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{Background: core.ColorSurfaceHover}))...)
		case textview.Superscript:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{FontSize: promptTypeCaption.FontSize, VerticalAlign: core.VerticalAlignSuper}))...)
		case textview.Subscript:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{FontSize: promptTypeCaption.FontSize, VerticalAlign: core.VerticalAlignSub}))...)
		case textview.Small:
			spans = append(spans, noteSpans(cx, in.Content, style.Merge(core.Style{FontSize: promptTypeCaption.FontSize}))...)
		case textview.Code:
			if in.Code != "" {
				codeStyle := style.Merge(core.Style{FontFamily: core.FontMonospace, Background: core.ColorSurfaceHover, CornerRadius: promptRadiusSmall, Color: core.ColorText})
				spans = append(spans, core.Span{Content: in.Code, Style: codeStyle})
			}
		case textview.Keyboard:
			if in.Text != "" {
				keyStyle := style.Merge(core.Style{FontFamily: core.FontMonospace, Background: core.ColorBackground, CornerRadius: promptRadiusSmall, Color: core.ColorText})
				spans = append(spans, core.Span{Content: in.Text, Style: keyStyle})
			}
		case textview.Math:
			if in.TeX != "" {
				spans = append(spans, core.Span{Content: in.TeX, Style: style.Merge(core.Style{FontFamily: core.FontMonospace, Color: core.ColorText})})
			}
		case textview.Link:
			linkStyle := style.Merge(core.Style{Color: core.ColorAccent, TextDecoration: core.TextDecorationUnderline, TextDecorationColor: core.ColorAccent.Faded(0.4)})
			linkSpans := noteSpans(cx, in.Content, linkStyle)
			if press, tooltip := noteLink(cx, in.URL); press != nil {
				for i := range linkSpans {
					if linkSpans[i].OnPress == nil {
						linkSpans[i].OnPress = press
						linkSpans[i].Tooltip = tooltip
					}
				}
			}
			spans = append(spans, linkSpans...)
		case textview.Image:
			alt := strings.TrimSpace(in.Alt)
			if alt == "" {
				alt = strings.TrimSpace(in.Title)
			}
			if alt == "" {
				alt = "Image"
			}
			spans = append(spans, core.Span{Content: alt, Style: style.Merge(core.Style{FontStyle: core.FontStyleItalic, Color: core.ColorTextMuted})})
		case textview.Break:
			spans = append(spans, core.Span{Content: "\n", Style: style})
		case textview.FootnoteReference:
			label := "[" + strconv.Itoa(in.Index) + "]"
			spans = append(spans, core.Span{Content: label, Style: style.Merge(core.Style{Color: core.ColorAccent, FontSize: promptTypeCaption.FontSize, VerticalAlign: core.VerticalAlignSuper})})
		case textview.Custom:
			if len(in.Content) > 0 {
				spans = append(spans, noteSpans(cx, in.Content, style)...)
			} else if in.Text != "" {
				spans = append(spans, core.Span{Content: in.Text, Style: style})
			}
		}
	}
	return spans
}

func noteLink(cx *core.Scope, url string) (func(core.PressEvent), core.Node) {
	url = strings.TrimSpace(url)
	if url == "" || core.CheckLinkURL(url) != nil {
		return nil, nil
	}
	tooltip := core.View{
		Style: core.Style{CornerRadius: promptRadiusSmall, Padding: core.Symmetric(4, 8), Background: core.ColorText},
		Children: []core.Node{core.Text{
			Content:       url,
			MaxLines:      1,
			EllipsizeMode: core.EllipsizeMiddle,
			Style:         promptTypeCaption.Merge(core.Style{Color: core.ColorBackground}),
		}},
	}
	return func(core.PressEvent) { cx.OpenURL(url, nil) }, tooltip
}
