package richeditor

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WriteMarkdown writes a document as Markdown that ParseMarkdown reads back
// as the same document: GFM's task items and pipe tables, and a table a pipe
// table cannot hold as its HTML on one line. Text is escaped only where
// CommonMark or GFM would read it as markup.
//
// What Markdown has no syntax for is left out: empty paragraphs, marks and
// attributes of its own, and marks on the white space at their edges, which
// delimiters cannot touch. n may also be a textblock, or hold inline content
// as a copied slice does, which is written as a paragraph's.
type mdWriteState struct {
	inline mdInline
}

func WriteMarkdown(n *Node) string {
	var st mdWriteState
	est := 64
	if n.Content != nil {
		est = n.Content.Size + n.Content.Size/4 + 64
	}
	buf := make([]byte, 0, est)
	if first := n.FirstChild(); n.IsTextblock() || first != nil && first.IsInline() {
		buf = st.inline.appendInline(buf, n, mdParagraph)
	} else {
		buf = st.appendBlocks(buf, n.Content.Content, mdOutside)
	}
	buf = append(buf, '\n')
	return string(buf)
}

// mdNesting is where blocks stand to list items.
type mdNesting int

const (
	mdOutside mdNesting = iota
	// mdWithin is in a block of an item, and mdDirect an item's own.
	mdWithin
	mdDirect
)

func blocksMarkdown(blocks []*Node, in mdNesting) string {
	var st mdWriteState
	return string(st.appendBlocks(nil, blocks, in))
}

// appendBlocks appends blocks a blank line apart, those with nothing to write
// skipped. In an item, a list may follow its paragraph with none.
func (st *mdWriteState) appendBlocks(dst []byte, blocks []*Node, in mdNesting) []byte {
	var prev *Node
	aboveIsBR := false
	alternate := false
	for _, n := range blocks {
		// Only another marker ends a list before one of its own type.
		alternate = prev != nil && prev.Type == n.Type && !alternate
		sepStart := len(dst)
		if prev != nil {
			if in != mdOutside && endsInEmptyItem(prev) {
				// goldmark ends the outer lists too where a blank line
				// follows an empty item, so it holds a comment.
				dst = append(dst, " <!-- -->"...)
			}
			dst = append(dst, '\n')
			// A break alone reads as HTML, up to a blank line.
			if in != mdDirect || prev.Type.Name != "paragraph" || aboveIsBR || !interruptsParagraph(n) {
				dst = append(dst, '\n')
			}
		}
		blockStart := len(dst)
		dst = st.appendBlock(dst, n, alternate, in, prev == nil)
		if len(dst) == blockStart {
			dst = dst[:sepStart]
			continue
		}
		prev = n
		aboveIsBR = len(dst)-blockStart == 4 && string(dst[blockStart:]) == "<br>"
	}
	return dst
}

func endsInEmptyItem(n *Node) bool {
	if n.Type.Name != "bulletList" && n.Type.Name != "orderedList" || n.LastChild() == nil {
		return false
	}
	blocks := n.LastChild().Content.Content
	last := len(blocks) - 1
	for last >= 0 && isEmptyParagraph(blocks[last]) {
		last--
	}
	return last < 0 || endsInEmptyItem(blocks[last])
}

func isEmptyParagraph(n *Node) bool {
	return n.Type.Name == "paragraph" && n.ChildCount() == 0
}

// interruptsParagraph says a list can start on the line after a paragraph: a
// numbered one from 1, its first item not empty.
func interruptsParagraph(n *Node) bool {
	switch n.Type.Name {
	case "taskList":
		return true
	case "orderedList":
		if listStart(n) != 1 {
			return false
		}
	case "bulletList":
	default:
		return false
	}
	item := n.FirstChild()
	return item != nil && item.FirstChild() != nil && item.FirstChild().Type.Name == "paragraph" && !isEmptyParagraph(item.FirstChild())
}

var headingMarkers = [...]string{"", "# ", "## ", "### ", "#### ", "##### ", "###### "}

// appendBlock appends a block's lines to dst, leaving dst unchanged for one
// Markdown has nothing for.
func (st *mdWriteState) appendBlock(dst []byte, n *Node, alternate bool, in mdNesting, first bool) []byte {
	switch n.Type.Name {
	case "heading":
		lvl := min(max(int(n.AttrNum("level")), 1), 6)
		start := len(dst)
		dst = append(dst, headingMarkers[lvl]...)
		dst = st.inline.appendInline(dst, n, mdHeading)
		for len(dst) > start && dst[len(dst)-1] == ' ' {
			dst = dst[:len(dst)-1]
		}
		return dst
	case "blockquote":
		var qBuf [128]byte
		body := st.appendBlocks(qBuf[:0], n.Content.Content, min(in, mdWithin))
		return appendPrefixLines(dst, body, "> ", "> ")
	case "codeBlock":
		body := n.TextContent()
		fence := codeFence(body, 3)
		dst = append(dst, fence...)
		dst = append(dst, infoMarkdown(n.AttrStr("language"))...)
		dst = append(dst, '\n')
		dst = append(dst, body...)
		dst = append(dst, '\n')
		return append(dst, fence...)
	case "horizontalRule":
		return append(dst, "---"...)
	case "image":
		return append(dst, imageMarkdown(n)...)
	case "bulletList", "orderedList", "taskList":
		return st.appendList(dst, n, alternate)
	case "table":
		return st.appendTable(dst, n)
	case "details":
		// Half of one, as a copied slice holds, is its blocks.
		if n.ChildCount() == 2 {
			return append(dst, detailsMarkdownWith(st, n, min(in, mdWithin))...)
		}
	}
	switch {
	case n.IsTextblock() && in == mdDirect && first:
		return st.inline.appendInline(dst, n, mdItem)
	case n.IsTextblock():
		return st.inline.appendInline(dst, n, mdParagraph)
	}
	return st.appendBlocks(dst, n.Content.Content, min(in, mdWithin))
}

// appendPrefixLines appends text to dst with first before the first line and
// rest before the others, without trailing spaces on empty ones.
func appendPrefixLines(dst, text []byte, first, rest string) []byte {
	dst = slices.Grow(dst, len(text)+len(first)+16)
	prefix := first
	firstLine := true
	for {
		if !firstLine {
			dst = append(dst, '\n')
		}
		firstLine = false
		nl := bytes.IndexByte(text, '\n')
		var line []byte
		if nl < 0 {
			line = text
		} else {
			line = text[:nl]
		}
		if len(line) == 0 {
			prefix = strings.TrimRight(prefix, " ")
		}
		dst = append(dst, prefix...)
		dst = append(dst, line...)
		prefix = rest
		if nl < 0 {
			break
		}
		text = text[nl+1:]
	}
	return dst
}

// maxListNumber is the largest number CommonMark reads as an item's.
const maxListNumber = 999999999

func listStart(n *Node) int {
	if _, ok := n.Attrs["start"]; !ok {
		return 1
	}
	return min(max(int(n.AttrNum("start")), 0), maxListNumber)
}

// listMarker is what ends the markers of a list not next to another.
func listMarker(n *Node) string {
	if n.Type.Name == "orderedList" {
		return "."
	}
	return "-"
}

const mdSpaces = "                "

func mdIndent(n int) string {
	if n <= len(mdSpaces) {
		return mdSpaces[:n]
	}
	return strings.Repeat(" ", n)
}

func (st *mdWriteState) appendList(dst []byte, n *Node, alternate bool) []byte {
	end := listMarker(n)
	if alternate {
		if end == "-" {
			end = "+"
		} else {
			end = ")"
		}
	}
	isOrdered := n.Type.Name == "orderedList"
	isTask := n.Type.Name == "taskList"
	startNum := 1
	if isOrdered {
		startNum = listStart(n)
	}
	var itemBody []byte
	var numBuf [24]byte
	for i, item := range n.Content.Content {
		if i > 0 {
			dst = append(dst, '\n')
		}
		marker := end
		if isOrdered {
			b := strconv.AppendInt(numBuf[:0], int64(min(startNum+i, maxListNumber)), 10)
			b = append(b, end...)
			marker = string(b)
		}
		indent := mdIndent(len(marker) + 1)
		itemBody = st.appendBlocks(itemBody[:0], item.Content.Content, mdDirect)
		var first *Node
		if k := slices.IndexFunc(item.Content.Content, func(c *Node) bool { return !isEmptyParagraph(c) }); k >= 0 {
			first = item.Child(k)
		}
		inline := first != nil && first.Type.Name == "paragraph"
		leadNewlines := 0
		switch {
		case isTask:
			if c, _ := item.Attrs["checked"].(bool); c {
				marker += " [x]"
			} else {
				marker += " [ ]"
			}
			if len(itemBody) > 0 && !inline {
				// A box's own line, as the text after it is a paragraph's.
				leadNewlines = 2
			}
		case len(itemBody) > 0 && !inline && (!isListType(first.Type) || strings.HasSuffix(marker, listMarker(first))):
			// A block starts on the line below its marker, where a rule or
			// a list of the same marker cannot run into it. goldmark ends
			// an empty item at another marker, so such a list stays on it.
			leadNewlines = 1
		}
		if leadNewlines > 0 {
			origLen := len(itemBody)
			for range leadNewlines {
				itemBody = append(itemBody, '\n')
			}
			copy(itemBody[leadNewlines:], itemBody[:origLen])
			for j := range leadNewlines {
				itemBody[j] = '\n'
			}
		}
		firstPrefix := marker
		if len(itemBody) > 0 && itemBody[0] != '\n' {
			firstPrefix = marker + " "
		}
		dst = appendPrefixLines(dst, itemBody, firstPrefix, indent)
	}
	return dst
}

func (st *mdWriteState) appendTable(dst []byte, n *Node) []byte {
	if !isPipeTable(n) {
		// One line, so that it stays one HTML block.
		return append(dst, strings.ReplaceAll(WriteHTML(n), "\n", "&#10;")...)
	}
	for r, row := range n.Content.Content {
		if r > 0 {
			dst = append(dst, '\n')
		}
		dst = append(dst, "| "...)
		for i, cell := range row.Content.Content {
			if i > 0 {
				dst = append(dst, " | "...)
			}
			dst = st.inline.appendInline(dst, cell.FirstChild(), mdCell)
		}
		dst = append(dst, " |"...)
		if r == 0 {
			dst = append(dst, "\n|"...)
			for range row.ChildCount() {
				dst = append(dst, " --- |"...)
			}
		}
	}
	return dst
}

// isPipeTable says GFM can hold a table: a row of header cells over rows as
// long, each cell a paragraph.
func isPipeTable(n *Node) bool {
	if n.ChildCount() == 0 || n.FirstChild().ChildCount() == 0 {
		return false
	}
	for r, row := range n.Content.Content {
		if row.ChildCount() != n.FirstChild().ChildCount() {
			return false
		}
		for _, cell := range row.Content.Content {
			if colspan(cell) != 1 || rowspan(cell) != 1 || cell.ChildCount() != 1 || cell.FirstChild().Type.Name != "paragraph" ||
				(r == 0) != (tableRole(cell.Type) == "header_cell") {
				return false
			}
			for _, c := range cell.FirstChild().Content.Content {
				// A pipe is escaped in code too, where a backslash before
				// it cannot be.
				if c.IsText() && hasMark(c, "code") && strings.Contains(c.Text, `\|`) {
					return false
				}
			}
		}
	}
	return true
}

func hasMark(n *Node, name string) bool {
	return slices.ContainsFunc(n.Marks, func(m *Mark) bool { return m.Type.Name == name })
}

const backtickRun = "````````````````"

// codeFence is a run of backticks longer than any in text, and at least
// width.
func codeFence(text string, width int) string {
	run := 0
	for i := range len(text) {
		if text[i] == '`' {
			run++
			width = max(width, run+1)
		} else {
			run = 0
		}
	}
	if width <= len(backtickRun) {
		return backtickRun[:width]
	}
	return strings.Repeat("`", width)
}

func appendReference(dst []byte, r rune) []byte {
	dst = append(dst, '&', '#')
	dst = strconv.AppendInt(dst, int64(r), 10)
	return append(dst, ';')
}

func reference(r rune) string {
	var buf [16]byte
	return string(appendReference(buf[:0], r))
}

// infoMarkdown is a code block's language as its fence's first word.
func infoMarkdown(lang string) string {
	return escapeAttr(lang, func(r rune) bool { return r == '`' || unicode.IsSpace(r) }, "")
}

// destinationMarkdown is a link's or an image's destination and title, in
// parentheses.
func destinationMarkdown(url, title string) string {
	open, end := "", ""
	depth := 0
	wrap := url == "" || url[0] == '<'
	for _, r := range url {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == '\n' || r == '\r':
			continue
		case unicode.IsSpace(r) || unicode.IsControl(r):
			wrap = true
		}
		// CommonMark lets parsers bound how deep parentheses nest.
		wrap = wrap || depth < 0 || depth > 3
	}
	special := ""
	if wrap || depth != 0 {
		open, end, special = "<", ">", "<>"
	}
	lineEnding := func(r rune) bool { return r == '\n' || r == '\r' }
	out := "(" + open + escapeAttr(url, lineEnding, special) + end
	if title != "" {
		out += ` "` + escapeAttr(title, lineEnding, `"`) + `"`
	}
	return out + ")"
}

// escapeAttr escapes what is read for escapes and references alone: the
// special characters with a backslash, those encode picks as references.
func escapeAttr(s string, encode func(rune) bool, special string) string {
	var b strings.Builder
	started := false
	for i, r := range s {
		esc := byte(0)
		ref := false
		switch {
		case encode(r):
			ref = true
		case r == '\\':
			// One before anything but punctuation is itself, and the end's
			// may stand before a delimiter.
			next, n := utf8.DecodeRuneInString(s[i+1:])
			if n == 0 || isASCIIPunct(next) || encode(next) {
				esc = '\\'
			}
		case special != "" && strings.ContainsRune(special, r), r == '&' && startsReference(s[i:]):
			esc = '\\'
		}
		if ref || esc != 0 {
			if !started {
				b.Grow(len(s) + 8)
				b.WriteString(s[:i])
				started = true
			}
			if ref {
				var rbuf [16]byte
				b.Write(appendReference(rbuf[:0], r))
				continue
			}
			b.WriteByte(esc)
		}
		if started {
			b.WriteRune(r)
		}
	}
	if !started {
		return s
	}
	return b.String()
}

func startsReference(s string) bool {
	_, n := characterReference([]byte(s[:min(len(s), maxReference)]))
	return n > 0
}

func imageMarkdown(n *Node) string {
	alt := newMDInline(mdLabel)
	alt.text(n.AttrStr("alt"))
	return "![" + alt.String() + "]" + destinationMarkdown(n.AttrStr("src"), n.AttrStr("title"))
}

func isASCIIPunct(r rune) bool {
	return r > ' ' && r < unicode.MaxASCII && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}
