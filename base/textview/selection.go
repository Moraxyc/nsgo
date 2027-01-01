package textview

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

var selectionIgnore = &core.SelectionBlock{Kind: core.SelectionBlockIgnore}

func selectionAlertName(a Alert) string {
	switch a {
	case AlertNote:
		return "NOTE"
	case AlertTip:
		return "TIP"
	case AlertImportant:
		return "IMPORTANT"
	case AlertWarning:
		return "WARNING"
	case AlertCaution:
		return "CAUTION"
	}
	return ""
}

func selectionAligns(align []ColumnAlign) []core.SelectionAlign {
	if len(align) == 0 {
		return nil
	}
	out := make([]core.SelectionAlign, len(align))
	for i, a := range align {
		switch a {
		case AlignLeft:
			out[i] = core.SelectionAlignLeft
		case AlignCenter:
			out[i] = core.SelectionAlignCenter
		case AlignRight:
			out[i] = core.SelectionAlignRight
		}
	}
	return out
}

func utf16StringLen(s string) int {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			n := i
			for _, r := range s[i:] {
				if r > 0xFFFF {
					n += 2
				} else {
					n++
				}
			}
			return n
		}
	}
	return len(s)
}

// selectionInlines converts content into core.SelectionInlines aligned with the UTF-16 offsets of the spans r.spans emits for content (and the trailing StreamingCaret attachment when caret is true).
func (r *renderer) selectionInlines(content []Inline, caret bool) []core.SelectionInline {
	out := r.selectionInlinesOf(content)
	if caret {
		out = append(out, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
	}
	return out
}

func (r *renderer) selectionInlinesOf(content []Inline) []core.SelectionInline {
	if len(content) == 0 {
		return nil
	}
	out := make([]core.SelectionInline, 0, len(content))
	for _, in := range content {
		switch in := in.(type) {
		case Text:
			if in.Text != "" {
				out = append(out, core.SelectionInline{Kind: core.SelectionInlineText, Text: in.Text})
			}
		case Strong:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineStrong, Children: r.selectionInlinesOf(in.Content)})
		case Emphasis:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineEmphasis, Children: r.selectionInlinesOf(in.Content)})
		case Strikethrough:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineStrikethrough, Children: r.selectionInlinesOf(in.Content)})
		case Underline:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineUnderline, Children: r.selectionInlinesOf(in.Content)})
		case Mark:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineMark, Color: in.Color, Children: r.selectionInlinesOf(in.Content)})
		case Span:
			out = append(out, r.selectionInlinesOf(in.Content)...)
		case Spoiler:
			out = append(out, r.selectionInlinesOf(in.Content)...)
		case Superscript:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineSuperscript, Children: r.selectionInlinesOf(in.Content)})
		case Subscript:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineSubscript, Children: r.selectionInlinesOf(in.Content)})
		case Small:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineSmall, Children: r.selectionInlinesOf(in.Content)})
		case Code:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineCode, Text: in.Code})
		case Keyboard:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineKeyboard, Text: in.Text})
		case Math:
			si := core.SelectionInline{Kind: core.SelectionInlineMath, Text: in.TeX}
			if r.math() != nil {
				si.UTF16Len = 1
			}
			out = append(out, si)
		case Link:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineLink, URL: in.URL, Title: in.Title, Children: r.selectionInlinesOf(in.Content)})
		case Image:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineImage, URL: in.Src, Text: in.Alt, Title: in.Title, UTF16Len: 1})
		case Break:
			out = append(out, core.SelectionInline{Kind: core.SelectionInlineBreak, UTF16Len: 1})
		case FootnoteReference:
			out = append(out, core.SelectionInline{
				Kind:     core.SelectionInlineFootnoteRef,
				Label:    in.Label,
				Index:    in.Index,
				UTF16Len: utf16StringLen("[" + strconv.Itoa(in.Index) + "]"),
			})
		case Custom:
			if r.tv.CustomSpan != nil {
				s := r.tv.CustomSpan(in)
				if s.Attachment != nil {
					if s.Content != "" {
						out = append(out, core.SelectionInline{Kind: core.SelectionInlineText, Text: s.Content, UTF16Len: 1})
					} else {
						out = append(out, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
					}
				} else if s.Content != "" {
					out = append(out, core.SelectionInline{Kind: core.SelectionInlineText, Text: s.Content})
				}
			} else if r.tv.RenderCustom != nil || r.renders(in.Name) {
				out = append(out, core.SelectionInline{Kind: core.SelectionInlineSkip, UTF16Len: 1})
			} else {
				var b strings.Builder
				in.write(&b)
				if b.Len() > 0 {
					out = append(out, core.SelectionInline{Kind: core.SelectionInlineText, Text: b.String()})
				}
			}
		}
	}
	return out
}

type selectionArena struct {
	blocks  []core.SelectionBlock
	inlines []core.SelectionInline
}

func (a *selectionArena) countBlocks(blocks []Block) (nBlocks, nInlines int) {
	nBlocks += len(blocks)
	for _, bl := range blocks {
		switch bl := bl.(type) {
		case Paragraph:
			nInlines += a.countInlines(bl.Content)
		case Heading:
			nInlines += a.countInlines(bl.Content)
		case Blockquote:
			nb, ni := a.countBlocks(bl.Children)
			nBlocks += nb
			nInlines += ni
		case List:
			nBlocks += len(bl.Items)
			for _, it := range bl.Items {
				nb, ni := a.countBlocks(it.Children)
				nBlocks += nb
				nInlines += ni
			}
		case CodeBlock:
			nInlines++
		case Table:
			nBlocks += len(bl.Head)
			for _, c := range bl.Head {
				nInlines += a.countInlines(c.Content)
			}
			for _, row := range bl.Rows {
				nBlocks += len(row)
				for _, c := range row {
					nInlines += a.countInlines(c.Content)
				}
			}
		case Details:
			if len(bl.Summary) > 0 {
				nBlocks++
				nInlines += a.countInlines(bl.Summary)
			}
			nb, ni := a.countBlocks(bl.Children)
			nBlocks += nb
			nInlines += ni
		case Math:
			nInlines++
		case Custom:
			switch {
			case len(bl.Children) > 0:
				nb, ni := a.countBlocks(bl.Children)
				nBlocks += nb - 1
				nInlines += ni
			case len(bl.Content) > 0:
				nInlines += a.countInlines(bl.Content)
			case bl.Text != "":
				nInlines++
			default:
				nBlocks--
			}
		}
	}
	return nBlocks, nInlines
}

func (a *selectionArena) countInlines(content []Inline) int {
	n := 0
	for _, in := range content {
		switch in := in.(type) {
		case Text:
			if in.Text != "" {
				n++
			}
		case Strong:
			n += 1 + a.countInlines(in.Content)
		case Emphasis:
			n += 1 + a.countInlines(in.Content)
		case Strikethrough:
			n += 1 + a.countInlines(in.Content)
		case Underline:
			n += 1 + a.countInlines(in.Content)
		case Mark:
			n += 1 + a.countInlines(in.Content)
		case Span:
			n += a.countInlines(in.Content)
		case Spoiler:
			n += a.countInlines(in.Content)
		case Superscript:
			n += 1 + a.countInlines(in.Content)
		case Subscript:
			n += 1 + a.countInlines(in.Content)
		case Small:
			n += 1 + a.countInlines(in.Content)
		case Code, Keyboard, Math, Image, Break, FootnoteReference:
			n++
		case Link:
			n += 1 + a.countInlines(in.Content)
		case Custom:
			n++
		}
	}
	return n
}

func (a *selectionArena) allocBlocks(n int) []core.SelectionBlock {
	if n == 0 {
		return nil
	}
	if len(a.blocks)+n <= cap(a.blocks) {
		start := len(a.blocks)
		a.blocks = a.blocks[:start+n]
		return a.blocks[start : start+n : start+n]
	}
	return make([]core.SelectionBlock, n)
}

func (a *selectionArena) allocInlines(n int) []core.SelectionInline {
	if n == 0 {
		return nil
	}
	if len(a.inlines)+n <= cap(a.inlines) {
		start := len(a.inlines)
		a.inlines = a.inlines[:start+n]
		return a.inlines[start : start+n : start+n]
	}
	return make([]core.SelectionInline, n)
}

func (a *selectionArena) singleInline(v core.SelectionInline) []core.SelectionInline {
	s := a.allocInlines(1)
	s[0] = v
	return s
}

func (a *selectionArena) inlinesToSelection(content []Inline) []core.SelectionInline {
	if len(content) == 0 {
		return nil
	}
	// Pre-count direct items (Span/Spoiler flatten into this slice).
	direct := 0
	var countDirect func([]Inline)
	countDirect = func(list []Inline) {
		for _, in := range list {
			switch in := in.(type) {
			case Text:
				if in.Text != "" {
					direct++
				}
			case Span:
				countDirect(in.Content)
			case Spoiler:
				countDirect(in.Content)
			case Custom:
				var b strings.Builder
				in.write(&b)
				if b.Len() > 0 {
					direct++
				}
			default:
				direct++
			}
		}
	}
	countDirect(content)
	if direct == 0 {
		return nil
	}
	out := a.allocInlines(direct)
	pos := 0
	var fill func([]Inline)
	fill = func(list []Inline) {
		for _, in := range list {
			switch in := in.(type) {
			case Text:
				if in.Text != "" {
					out[pos] = core.SelectionInline{Kind: core.SelectionInlineText, Text: in.Text}
					pos++
				}
			case Strong:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineStrong, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Emphasis:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineEmphasis, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Strikethrough:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineStrikethrough, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Underline:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineUnderline, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Mark:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineMark, Color: in.Color, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Span:
				fill(in.Content)
			case Spoiler:
				fill(in.Content)
			case Superscript:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineSuperscript, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Subscript:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineSubscript, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Small:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineSmall, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Code:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineCode, Text: in.Code}
				pos++
			case Keyboard:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineKeyboard, Text: in.Text}
				pos++
			case Math:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineMath, Text: in.TeX}
				pos++
			case Link:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineLink, URL: in.URL, Title: in.Title, Children: a.inlinesToSelection(in.Content)}
				pos++
			case Image:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineImage, URL: in.Src, Text: in.Alt, Title: in.Title, UTF16Len: 1}
				pos++
			case Break:
				out[pos] = core.SelectionInline{Kind: core.SelectionInlineBreak, UTF16Len: 1}
				pos++
			case FootnoteReference:
				var buf [16]byte
				b := append(buf[:0], '[')
				b = strconv.AppendInt(b, int64(in.Index), 10)
				b = append(b, ']')
				out[pos] = core.SelectionInline{
					Kind:     core.SelectionInlineFootnoteRef,
					Label:    in.Label,
					Index:    in.Index,
					UTF16Len: len(b),
				}
				pos++
			case Custom:
				var b strings.Builder
				in.write(&b)
				if b.Len() > 0 {
					out[pos] = core.SelectionInline{Kind: core.SelectionInlineText, Text: b.String()}
					pos++
				}
			}
		}
	}
	fill(content)
	return out[:pos:pos]
}

func documentSelectionBlocks(d Document) []core.SelectionBlock {
	var a selectionArena
	nb, ni := a.countBlocks(d.Blocks)
	nb += len(d.Footnotes)
	for _, f := range d.Footnotes {
		fb, fi := a.countBlocks(f.Children)
		nb += fb
		ni += fi
	}
	if nb > 0 {
		a.blocks = make([]core.SelectionBlock, 0, nb)
	}
	if ni > 0 {
		a.inlines = make([]core.SelectionInline, 0, ni)
	}
	if len(d.Footnotes) == 0 {
		return a.blocksToSelection(d.Blocks)
	}
	topBlocks := a.blocksToSelection(d.Blocks)
	out := make([]core.SelectionBlock, len(topBlocks)+len(d.Footnotes))
	copy(out, topBlocks)
	for i, f := range d.Footnotes {
		out[len(topBlocks)+i] = core.SelectionBlock{
			Kind:     core.SelectionBlockFootnote,
			Label:    f.Label,
			Index:    f.Index,
			Children: a.blocksToSelection(f.Children),
		}
	}
	return out
}

func (a *selectionArena) blocksToSelection(blocks []Block) []core.SelectionBlock {
	if len(blocks) == 0 {
		return nil
	}
	// Check whether any Custom block flattens multiple children or emits nothing.
	direct := 0
	hasFlatCustom := false
	for _, bl := range blocks {
		if c, ok := bl.(Custom); ok {
			if len(c.Children) > 0 {
				hasFlatCustom = true
				break
			}
			if len(c.Content) > 0 || c.Text != "" {
				direct++
			}
			continue
		}
		direct++
	}
	var out []core.SelectionBlock
	if hasFlatCustom {
		out = make([]core.SelectionBlock, 0, len(blocks))
	} else {
		out = a.allocBlocks(direct)[:0]
	}
	for _, bl := range blocks {
		switch bl := bl.(type) {
		case Paragraph:
			out = append(out, core.SelectionBlock{
				Kind:    core.SelectionBlockParagraph,
				Inlines: a.inlinesToSelection(bl.Content),
			})
		case Heading:
			out = append(out, core.SelectionBlock{
				Kind:    core.SelectionBlockHeading,
				Level:   min(max(bl.Level, 1), 6),
				Inlines: a.inlinesToSelection(bl.Content),
			})
		case Blockquote:
			out = append(out, core.SelectionBlock{
				Kind:     core.SelectionBlockQuote,
				Alert:    selectionAlertName(bl.Alert),
				Title:    bl.Alert.String(),
				Children: a.blocksToSelection(bl.Children),
			})
		case List:
			items := a.allocBlocks(len(bl.Items))
			for i, it := range bl.Items {
				items[i] = core.SelectionBlock{
					Kind:     core.SelectionBlockListItem,
					Index:    i,
					Task:     it.Task,
					Done:     it.Done,
					Children: a.blocksToSelection(it.Children),
				}
			}
			out = append(out, core.SelectionBlock{
				Kind:     core.SelectionBlockList,
				Ordered:  bl.Ordered,
				Start:    bl.Start,
				Loose:    bl.Loose,
				Children: items,
			})
		case CodeBlock:
			out = append(out, core.SelectionBlock{
				Kind:     core.SelectionBlockCode,
				Language: bl.Language,
				Meta:     bl.Meta,
				Inlines:  a.singleInline(core.SelectionInline{Kind: core.SelectionInlineText, Text: bl.Code}),
			})
		case Table:
			totalCells := len(bl.Head)
			for _, row := range bl.Rows {
				totalCells += len(row)
			}
			cells := a.allocBlocks(totalCells)[:0]
			appendRow := func(ri int, row []TableCell) {
				col := 0
				for _, c := range row {
					span := c.span()
					cells = append(cells, core.SelectionBlock{
						Kind:    core.SelectionBlockTableCell,
						Header:  ri == 0,
						Row:     ri,
						Col:     col,
						ColSpan: span,
						Inlines: a.inlinesToSelection(c.Content),
					})
					col += span
				}
			}
			appendRow(0, bl.Head)
			for ri, row := range bl.Rows {
				appendRow(ri+1, row)
			}
			out = append(out, core.SelectionBlock{
				Kind:     core.SelectionBlockTable,
				Align:    selectionAligns(bl.Align),
				Children: cells,
			})
		case Rule:
			out = append(out, core.SelectionBlock{Kind: core.SelectionBlockRule})
		case Details:
			kidBlocks := a.blocksToSelection(bl.Children)
			var children []core.SelectionBlock
			if len(bl.Summary) > 0 {
				children = a.allocBlocks(1 + len(kidBlocks))
				children[0] = core.SelectionBlock{
					Kind:    core.SelectionBlockSummary,
					Inlines: a.inlinesToSelection(bl.Summary),
				}
				copy(children[1:], kidBlocks)
			} else {
				children = kidBlocks
			}
			out = append(out, core.SelectionBlock{
				Kind:     core.SelectionBlockDetails,
				Children: children,
			})
		case Math:
			out = append(out, core.SelectionBlock{
				Kind:    core.SelectionBlockMath,
				TeX:     bl.TeX,
				Inlines: a.singleInline(core.SelectionInline{Kind: core.SelectionInlineMath, Text: bl.TeX}),
			})
		case Custom:
			switch {
			case len(bl.Children) > 0:
				out = append(out, a.blocksToSelection(bl.Children)...)
			case len(bl.Content) > 0:
				out = append(out, core.SelectionBlock{
					Kind:    core.SelectionBlockParagraph,
					Inlines: a.inlinesToSelection(bl.Content),
				})
			case bl.Text != "":
				out = append(out, core.SelectionBlock{
					Kind:    core.SelectionBlockParagraph,
					Inlines: a.singleInline(core.SelectionInline{Kind: core.SelectionInlineText, Text: bl.Text}),
				})
			}
		}
	}
	return out
}
