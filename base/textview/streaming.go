package textview

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wordRune reports whether r is a letter or a digit of a script that
// spaces its words, where a star inside a word is no emphasis.
func wordRune(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsDigit(r)) &&
		!unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// RepairStreaming closes the syntax that the last block of Markdown still
// arriving (a reply streamed token by token) leaves open, so it shows as
// it will once the rest arrives: `**bold` as bold, a backtick and code as
// code, `$x^2` and `\(x^2` as formulas, `[text](htt` as its text and a
// table's header as a table, instead of markers as text. A last line not
// yet ended whose meaning the next characters decide is held back: a
// list marker or task box alone, digits that may become one, a heading's
// # markers alone, a line of - or = (an underline now, a rule, an item or
// text later), a fence's opening line and the start of its closer. The
// blocks before the last are complete and kept.
func RepairStreaming(markdown string) string {
	out, _ := repairStreaming(markdown, false, false, nil)
	return out
}

// repairTail repairs tail, the end of a source starting at a line after a
// blank line outside fenced blocks (as reported by onBlank). It reports
// every line start after a blank line outside fenced blocks in tail via
// onBlank, and returns ok=false when holding back a line would reach
// before tail.
func repairTail(tail string, onBlank func(int)) (string, bool) {
	return repairStreaming(tail, true, false, onBlank)
}

// scanBlanks reports every line start after a blank line outside fenced
// code and $$ math blocks, matching repairStreaming's line scan.
func scanBlanks(src string, onBlank func(int)) {
	scanLastBlock(src, onBlank)
}

// repairStreaming repairs src. With isTail, it returns ok=false when holding
// back a line would reach before src. With lastLineEnded, the last line of src
// had already ended (a held line followed it), so no marker on it is held.
func repairStreaming(src string, isTail, lastLineEnded bool, onBlank func(int)) (string, bool) {
	kind, at := scanLastBlock(src, onBlank)
	switch kind {
	case lastFenced:
		return src, true
	case lastHold:
		kept := strings.TrimRightFunc(src[:at], unicode.IsSpace)
		if isTail && kept == "" {
			return "", false
		}
		return repairStreaming(kept, isTail, true, nil)
	}
	tail := src[at:]
	if strings.TrimSpace(tail) == "" {
		return src, true
	}
	var repaired string
	if tbl, ok := repairTable(tail); ok {
		repaired = tbl
	} else {
		var text string
		if !lastLineEnded {
			if h, ok := heldLine(tail); ok {
				// The line before a held one had ended: it is not held.
				text = repairInline(strings.TrimRightFunc(tail[:h], unicode.IsSpace))
				goto doneInline
			}
		}
		text = repairInline(tail)
		if !lastLineEnded {
			// Checked again after the repair, which may leave the last line's
			// marker alone (`- **` without its `**`, `### **` without its `**`),
			// but not on a line before it that had ended.
			lines := strings.Count(tail, "\n")
			if h, ok := heldLine(text); ok && strings.Count(text[:h], "\n") == lines {
				text = repairInline(strings.TrimRightFunc(text[:h], unicode.IsSpace))
			}
		}
	doneInline:
		repaired = text
	}
	if isTail && at == 0 && strings.TrimSpace(repaired) == "" {
		return "", false
	}
	if repaired == tail {
		return src, true
	}
	return src[:at] + repaired, true
}

type lastKind uint8

const (
	lastBlockAt lastKind = iota
	lastFenced
	lastHold
)

// scanLastBlock returns where the last block of src starts (after its last
// blank line or fenced block), lastFenced when src ends inside an open
// code fence or $$ math block, or lastHold with the start of a fence's
// opening line or partial closer still being typed on the last line.
// onBlank, when non-nil, receives the byte offset of each line following a
// blank line outside fenced code and $$ math blocks.
func scanLastBlock(src string, onBlank func(int)) (lastKind, int) {
	var fence byte
	var fenceLen, tail int
	math := false
	for start := 0; start < len(src); {
		end := strings.IndexByte(src[start:], '\n')
		openEnd := end < 0
		if openEnd {
			end = len(src)
		} else {
			end += start
		}
		next := end + 1
		line := stripContainers(src[start:end])
		if fence != 0 {
			if fenceCloses(line, fence, fenceLen) {
				fence, tail = 0, next
			} else if openEnd && closerTyped(line, fence, fenceLen) {
				// `` of a closing ```: not code.
				return lastHold, start
			}
		} else if math {
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), "$$") {
				math, tail = false, next
			}
		} else if ch, n, ok := fenceOpens(line); ok {
			if openEnd {
				// The info string is still arriving (```pyth): no empty
				// code block before its first line.
				return lastHold, start
			}
			fence, fenceLen = ch, n
		} else if rest, ok := strings.CutPrefix(strings.TrimLeft(line, " \t"), "$$"); ok && !strings.Contains(rest, "$") {
			math = true
		} else if isBlankLine(line) && !openEnd {
			// Markers alone on the last line (`- `) are no blank line yet.
			tail = next
			if onBlank != nil {
				onBlank(next)
			}
		}
		start = next
	}
	if fence != 0 || math {
		return lastFenced, 0
	}
	return lastBlockAt, min(tail, len(src))
}

// closerTyped reports whether line is the start of a closing fence of n
// characters ch, fewer of them so far.
func closerTyped(line string, ch byte, n int) bool {
	rest, ok := stripIndent(line)
	if !ok {
		return false
	}
	rest = strings.TrimRight(rest, " \t")
	m := runByte(rest, 0, ch)
	return m > 0 && m < n && m == len(rest)
}

// heldLine returns the start offset of tail's last line when its end has
// not arrived and what it holds so far is undecided: a list marker alone
// (`-`, `2.`), digits that may become one, a list item's task box alone
// (`- [`, `- [x`, `- [x]`), a heading's `#` markers alone (an empty heading
// now; its text later), or a line of `-` or `=` (a heading's underline now;
// a rule, an item or text later).
func heldLine(tail string) (int, bool) {
	if tail == "" || strings.HasSuffix(tail, "\n") {
		return 0, false
	}
	start := strings.LastIndexByte(tail, '\n') + 1
	line := tail[start:]
	if strings.TrimSpace(line) == "" {
		return 0, false
	}
	content := stripContainers(line)
	trimmed := strings.TrimRightFunc(content, unicode.IsSpace)
	// Digits start an item only where the line's content starts (`2.`),
	// not as an item's content (`+ 2`).
	unquoted := strings.TrimRightFunc(strings.TrimLeft(line, "> \t"), unicode.IsSpace)
	digits := unquoted
	if strings.HasSuffix(digits, ".") || strings.HasSuffix(digits, ")") {
		digits = digits[:len(digits)-1]
	}
	isDigits := len(digits) > 0 && len(digits) < 10 && runDigits(digits, 0) == len(digits)
	marker := trimmed == "" || trimmed == "-" || trimmed == "*" || trimmed == "+" || isDigits
	// An item's task box alone (`- [`, `- [x`, `- [x]`): an item showing
	// `[x` now, a box once its content arrives.
	taskBox := len(trimmed) < len(unquoted) &&
		(trimmed == "[" || trimmed == "[x" || trimmed == "[X" ||
			trimmed == "[ ]" || trimmed == "[x]" || trimmed == "[X]")
	underline := trimmed != "" && (strings.Trim(trimmed, "- \t") == "" || strings.Trim(trimmed, "=") == "")
	// A heading's markers start within 3 columns: more is indented code.
	indent := 0
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' {
			indent++
		} else if line[i] == '\t' {
			indent = indent/4*4 + 4
		} else {
			break
		}
	}
	opener := strings.TrimRight(content, " \t")
	heading := indent < 4 && len(opener) >= 1 && len(opener) <= 6 && strings.Trim(opener, "#") == ""
	if marker || taskBox || underline || heading {
		return start, true
	}
	return 0, false
}

// stripContainers drops the quote and list markers before a line's
// content, so fences inside quotes and list items are seen.
func stripContainers(line string) string {
	for {
		trimmed := strings.TrimLeft(line, " \t")
		if rest, ok := strings.CutPrefix(trimmed, ">"); ok {
			line = rest
			continue
		}
		rest := ""
		if trimmed != "" && strings.IndexByte("-*+", trimmed[0]) >= 0 {
			rest = trimmed[1:]
		} else if d := runDigits(trimmed, 0); d > 0 && d < 10 && d < len(trimmed) &&
			(trimmed[d] == '.' || trimmed[d] == ')') {
			rest = trimmed[d+1:]
		}
		if !strings.HasPrefix(rest, " ") && !strings.HasPrefix(rest, "\t") {
			return trimmed
		}
		line = rest
	}
}

// fenceOpens returns the character and length of the code fence line
// opens (``` or ~~~).
func fenceOpens(line string) (byte, int, bool) {
	rest, ok := stripIndent(line)
	if !ok || rest == "" || rest[0] != '`' && rest[0] != '~' {
		return 0, 0, false
	}
	ch := rest[0]
	n := runByte(rest, 0, ch)
	// A backtick fence's info string has no backticks, else it is code in
	// a paragraph.
	if n < 3 || ch == '`' && strings.Contains(rest[n:], "`") {
		return 0, 0, false
	}
	return ch, n, true
}

// fenceCloses reports whether line closes a fence of n characters ch.
// CommonMark allows at most 3 leading spaces and only ASCII spaces or
// tabs after the closing run.
func fenceCloses(line string, ch byte, n int) bool {
	rest, ok := stripIndent(line)
	if !ok {
		return false
	}
	rest = strings.TrimRight(rest, " \t")
	m := runByte(rest, 0, ch)
	return m >= n && m == len(rest)
}

func stripIndent(line string) (string, bool) {
	n := runByte(line, 0, ' ')
	return line[n:], n < 4
}

// runByte counts the consecutive bytes equal to b starting at at.
func runByte(s string, at int, b byte) int {
	n := 0
	for at+n < len(s) && s[at+n] == b {
		n++
	}
	return n
}

// runDigits counts the consecutive ASCII digits starting at at.
func runDigits(s string, at int) int {
	n := 0
	for at+n < len(s) && isDigit(s[at+n]) {
		n++
	}
	return n
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// repairTable completes a delimiter row being typed under a table's
// header (`| a | b |` then `| --`) to the header's width, so the header
// shows as a table and a lone `-` under it is no heading.
func repairTable(tail string) (string, bool) {
	header, delimiter, ok := strings.Cut(strings.TrimRight(tail, "\n"), "\n")
	if !ok || strings.Contains(delimiter, "\n") || !strings.Contains(header, "|") {
		return "", false
	}
	delimiter = strings.TrimSpace(delimiter)
	if delimiter == "" || strings.Trim(delimiter, "|-: \t") != "" {
		return "", false
	}
	if !strings.Contains(delimiter, "-") {
		// Nothing a column could be made of yet: the header alone.
		return header, true
	}
	typed := cells(delimiter)
	var row strings.Builder
	row.WriteString("|")
	for i := range max(len(cells(header)), 1) {
		cell := ""
		if i < len(typed) {
			cell = strings.TrimSpace(typed[i])
		}
		row.WriteString(" ")
		if strings.HasPrefix(cell, ":") {
			row.WriteString(":")
		}
		row.WriteString("---")
		if len(cell) > 1 && strings.HasSuffix(cell, ":") {
			row.WriteString(":")
		}
		row.WriteString(" |")
	}
	return header + "\n" + row.String(), true
}

// cells splits a table row at its unescaped pipes; the outer ones are
// optional.
func cells(row string) []string {
	row = strings.TrimSpace(row)
	var out []string
	start, escaped := 0, false
	for i := range len(row) {
		switch {
		case row[i] == '\\' && !escaped:
			escaped = true
			continue
		case row[i] == '|' && !escaped:
			out = append(out, row[start:i])
			start = i + 1
		}
		escaped = false
	}
	out = append(out, row[start:])
	if strings.HasPrefix(row, "|") {
		out = out[1:]
	}
	// Drop trailing empty cell only when the row ended with an unescaped pipe.
	if start == len(row) && len(row) > 1 && len(out) > 0 {
		out = out[:len(out)-1]
	}
	return out
}

// repairInline closes the inline syntax the last block leaves open.
func repairInline(tail string) string {
	text := closeMarkers(removeTag(removeLinks(closeTeX(tail))))
	if text != tail {
		text = strings.TrimRightFunc(text, unicode.IsSpace)
	}
	return text
}

// codeCursor walks inline code (and optionally TeX) spans monotonically
// from start to end so each repair pass stays O(n) even on blocks with
// thousands of code spans.
type codeCursor struct {
	spans   [][2]int
	open    int
	openLen int
	next    int
}

func newCodeCursor(text string, tex bool) codeCursor {
	spans, open, openLen := inlineCode(text, tex)
	return codeCursor{spans: spans, open: open, openLen: openLen}
}

func (c *codeCursor) spanAt(i int) ([2]int, bool) {
	for c.next < len(c.spans) && c.spans[c.next][1] <= i {
		c.next++
	}
	if c.next < len(c.spans) && c.spans[c.next][0] <= i {
		return c.spans[c.next], true
	}
	return [2]int{}, false
}

func (c *codeCursor) outside(i int) bool {
	_, in := c.spanAt(i)
	return !in && (c.open < 0 || i < c.open)
}

// inlineCode returns the inline code spans of text, from their first
// backtick to after their last, with tex those of TeX formulas (\(…\),
// \[…\]) too, and the start and length of an opening backtick run nothing
// closes, its start -1 when there is none.
func inlineCode(text string, tex bool) (spans [][2]int, open, openLen int) {
	var texCache texEndCache
	if tex {
		texCache = newTexEndCache()
	}
	for i := 0; i < len(text); {
		switch text[i] {
		case '\\':
			if tex {
				if end, ok := texCache.end(text, i); ok {
					spans = append(spans, [2]int{i, end})
					i = end
					continue
				}
			}
			i += 2
			continue
		case '`':
		default:
			i++
			continue
		}
		n := runByte(text, i, '`')
		closed := -1
		for j := i + n; j < len(text); {
			if text[j] != '`' {
				j++
				continue
			}
			m := runByte(text, j, '`')
			if m == n {
				closed = j + m
				break
			}
			j += m
		}
		if closed < 0 {
			return spans, i, n
		}
		spans = append(spans, [2]int{i, closed})
		i = closed
	}
	return spans, -1, 0
}

// closeTeX closes a TeX formula left open (`\(x`, `\[` and lines of
// it), or removes its opener while nothing follows it.
func closeTeX(text string) string {
	if !strings.Contains(text, `\(`) && !strings.Contains(text, `\[`) {
		return text
	}
	code := newCodeCursor(text, false)
	texCache := newTexEndCache()
	for i := 0; i < len(text); {
		if !code.outside(i) || text[i] != '\\' {
			i++
			continue
		}
		if i+1 >= len(text) || text[i+1] != '(' && text[i+1] != '[' {
			i += 2
			continue
		}
		if end, ok := texCache.end(text, i); ok {
			i = end
			continue
		}
		body := strings.TrimRightFunc(text[i+2:], unicode.IsSpace)
		// An odd trailing backslash is the closer arriving (`\[1\`): without
		// it the body reads as it will once closed. An even run is TeX's
		// line break (`\\`).
		bs := 0
		for k := len(body) - 1; k >= 0 && body[k] == '\\'; k-- {
			bs++
		}
		if bs%2 == 1 {
			body = body[:len(body)-1]
		}
		if strings.TrimSpace(body) == "" {
			return strings.TrimRightFunc(text[:i], unicode.IsSpace)
		}
		out := strings.TrimRightFunc(text[:i+2+len(body)], unicode.IsSpace)
		switch {
		case text[i+1] == '(':
			return out + `\)`
		case strings.Contains(body, "\n"):
			// A display formula of lines of its own: its closer on a line
			// of its own.
			return out + "\n" + `\]`
		}
		return out + `\]`
	}
	return text
}

// removeLinks shows links not finished, `[text`, `[text]` at the end and
// `[text](partial`, as their text, and removes images and footnote
// references not finished.
func removeLinks(text string) string {
	if strings.IndexByte(text, '[') < 0 {
		return text
	}
	code := newCodeCursor(text, true)
	var remove [][2]int
	var brackets []int
scan:
	for i := 0; i < len(text); i++ {
		if !code.outside(i) {
			continue
		}
		switch text[i] {
		case '\\':
			i++
		case '[':
			brackets = append(brackets, i)
		case ']':
			if len(brackets) == 0 {
				continue
			}
			start := brackets[len(brackets)-1]
			brackets = brackets[:len(brackets)-1]
			image := start > 0 && text[start-1] == '!'
			if i+1 < len(text) && text[i+1] == '(' && destinationEnd(text, i+2) < 0 {
				// The destination runs to the end: drop it.
				if image {
					remove = append(remove, [2]int{start - 1, len(text)})
				} else {
					remove = append(remove, [2]int{start, start + 1}, [2]int{i, len(text)})
				}
				brackets = nil
				break scan
			}
			if i+1 == len(text) && (start+1 >= len(text) || text[start+1] != '^' && text[start+1] != '!') {
				// Closed at the end, where its destination's `(` may come next:
				// shown as while it was open. A footnote reference and an alert
				// marker (`> [!NOTE]`) are complete.
				if image {
					remove = append(remove, [2]int{start - 1, len(text)})
				} else {
					remove = append(remove, [2]int{start, start + 1}, [2]int{i, i + 1})
				}
			}
		}
	}
	for _, start := range brackets {
		image := start > 0 && text[start-1] == '!'
		switch {
		case image:
			remove = append(remove, [2]int{start - 1, len(text)})
		case start+1 < len(text) && text[start+1] == '^':
			// A footnote's label being typed shows nothing.
			remove = append(remove, [2]int{start, len(text)})
		default:
			remove = append(remove, [2]int{start, start + 1})
		}
	}
	if len(remove) == 0 {
		return text
	}
	slices.SortFunc(remove, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	var out strings.Builder
	at := 0
	for _, r := range remove {
		if r[0] > at {
			out.WriteString(text[at:r[0]])
		}
		at = max(at, r[1])
	}
	if at < len(text) {
		out.WriteString(text[at:])
	}
	return out.String()
}

// destinationEnd returns where a link destination starting at from ends,
// after its `)`, or -1.
func destinationEnd(text string, from int) int {
	depth := 0
	for i := from; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i + 1
			}
			depth--
		}
	}
	return -1
}

// removeTag removes an HTML tag or autolink being typed at the end: `<`,
// `<di`, `<a href="x`, `</`.
func removeTag(text string) string {
	lt := strings.LastIndexByte(text, '<')
	if lt < 0 || strings.Contains(text[lt:], ">") || lt > 0 && text[lt-1] == '\\' {
		return text
	}
	code := newCodeCursor(text, true)
	if !code.outside(lt) {
		return text
	}
	after := text[lt+1:]
	tagged := after == "" || after[0] == '/' || after[0] == '!' ||
		after[0] >= 'a' && after[0] <= 'z' || after[0] >= 'A' && after[0] <= 'Z'
	if tagged && !strings.Contains(after, "\n") {
		return strings.TrimRight(text[:lt], " \t")
	}
	return text
}

// closeMarkers closes inline code, emphasis (`**`, `*`, `__`, `_`, `~~`)
// and formulas (`$$`, `$`) left open, in the reverse order they opened; a
// marker with nothing after it yet is removed instead. `$5` opens
// nothing.
func closeMarkers(text string) string {
	if strings.IndexAny(text, "*_~$`") < 0 {
		return text
	}
	code := newCodeCursor(text, true)
	openCode, openLen := code.open, code.openLen
	// A run of markers at the end after a space opens nothing yet (`a **`):
	// removed iteratively so degenerate inputs (`a * * * …`) never recurse.
	for {
		trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
		runStart := len(strings.TrimRight(trimmed, "*_~"))
		if runStart < len(trimmed) && (openCode < 0 || openCode > runStart) {
			if prev, _ := utf8.DecodeLastRuneInString(trimmed[:runStart]); runStart == 0 || unicode.IsSpace(prev) {
				text = strings.TrimRightFunc(trimmed[:runStart], unicode.IsSpace)
				continue
			}
		}
		break
	}

	type marker struct {
		token string
		at    int
	}
	var stack []marker
	scanEnd := len(text)
	if openCode >= 0 {
		scanEnd = openCode
	}
	// The run of markers ending the text, when it neither opened nor closed
	// anything: its start, length and marker byte.
	idleAt, idleLen := -1, 0
	var idleByte byte
	for i := 0; i < scanEnd; {
		if sp, ok := code.spanAt(i); ok && sp[0] == i {
			// A code or TeX span after an unclosed `$` shows that `$` is prose,
			// not an inline formula; closing `$` past the span would make
			// parseInlineMath swallow the span as raw TeX.
			stack = slices.DeleteFunc(stack, func(m marker) bool { return m.token[0] == '$' })
			i = sp[1]
			continue
		}
		b := text[i]
		if b == '\\' {
			i += 2
			continue
		}
		if b != '*' && b != '_' && b != '~' && b != '$' {
			i++
			continue
		}
		n := min(runByte(text, i, b), scanEnd-i)
		var prev, next rune
		if i > 0 {
			if pb := text[i-1]; pb < utf8.RuneSelf {
				prev = rune(pb)
			} else {
				prev, _ = utf8.DecodeLastRuneInString(text[:i])
			}
		}
		if i+n < len(text) {
			if nb := text[i+n]; nb < utf8.RuneSelf {
				next = rune(nb)
			} else {
				next, _ = utf8.DecodeRuneInString(text[i+n:])
			}
		}
		hasPrev, hasNext := i > 0, i+n < len(text)
		canOpen := hasNext && !unicode.IsSpace(next) && (b != '_' || !hasPrev || !isAlnum(prev)) &&
			(b != '$' || canOpenStreamMath(n, hasPrev, prev, next)) &&
			// A lone star inside a word (a*b) is text until it closes, and
			// is never closed for it; CJK text keeps emphasis there.
			(b != '*' || n != 1 || !hasPrev || !wordRune(prev) || !wordRune(next))
		canClose := hasPrev && !unicode.IsSpace(prev) && (b != '_' || !hasNext || !isAlnum(next))
		var openedBuf [2]string
		opened := openedBuf[:0]
		closed := false
		for _, token := range markerTokens(b, n) {
			at := -1
			for k, m := range slices.Backward(stack) {
				if m.token == token {
					at = k
					break
				}
			}
			switch {
			case at >= 0 && canClose:
				stack = slices.Delete(stack, at, at+1)
				closed = true
			case canOpen:
				opened = append(opened, token)
			}
		}
		if b == '$' && n == 1 && !closed && len(opened) == 0 {
			// A single `$` that does not speculatively open math (such as `${a+b}`
			// or `foo$(a+1)`) may still open an already-closed inline formula;
			// skip the whole span so its closing `$` is not misread as a new opener
			// when followed by punctuation or CJK text.
			if _, end, ok := parseInlineMath(text[:scanEnd], i); ok {
				stack = slices.DeleteFunc(stack, func(m marker) bool { return m.token[0] == '$' })
				i = end
				continue
			}
		}
		if i+n == len(text) && !closed && len(opened) == 0 {
			idleAt, idleLen, idleByte = i, n, b
		}
		// Opening `***`: the strong outside, the emphasis inside.
		for _, token := range slices.Backward(opened) {
			stack = append(stack, marker{token, i})
		}
		i += n
	}

	out := text
	// A closer typed in part (`**bold*`, `~~del~`, `$$x$`): a run at the end
	// that did nothing, shorter than an open run of its marker, is the start
	// of that run's closer. Remove it before appending the full closer.
	if idleAt >= 0 {
		for _, m := range stack {
			if m.token[0] == idleByte && len(m.token) > idleLen {
				out = out[:idleAt]
				break
			}
		}
	}
	// A code span with nothing in it yet: its backticks removed.
	codeCloser := 0
	if openCode >= 0 {
		// Fewer backticks at the end than opened the span (`` ``a`b` ``)
		// are the start of its closer.
		typed := 0
		for k := len(text) - 1; k >= openCode+openLen && text[k] == '`'; k-- {
			typed++
		}
		bodyEnd := len(text)
		if typed < openLen {
			bodyEnd -= typed
		}
		if strings.TrimSpace(text[openCode+openLen:bodyEnd]) == "" {
			out = text[:openCode]
		} else {
			out = text[:bodyEnd]
			codeCloser = openLen
			// An open code span cannot sit inside an unclosed `$` formula;
			// closing `$` after it would make parseInlineMath swallow the span.
			stack = slices.DeleteFunc(stack, func(m marker) bool { return m.token[0] == '$' })
		}
	}
	// Markers with nothing after them yet: removed.
	for codeCloser == 0 && len(stack) > 0 {
		at := stack[len(stack)-1].at
		if strings.TrimSpace(strings.TrimLeft(out[at:], "*_~$")) != "" {
			break
		}
		out = out[:at]
		stack = stack[:len(stack)-1]
	}
	if codeCloser == 0 && len(stack) == 0 {
		if len(out) != len(text) {
			out = strings.TrimRightFunc(out, unicode.IsSpace)
		}
		return out
	}
	trimmedOut := strings.TrimRightFunc(out, unicode.IsSpace)
	if codeCloser == 0 && len(stack) == 1 {
		return trimmedOut + stack[0].token
	}
	var sb strings.Builder
	sb.Grow(len(trimmedOut) + codeCloser + len(stack)*2)
	sb.WriteString(trimmedOut)
	for range codeCloser {
		sb.WriteByte('`')
	}
	for _, m := range slices.Backward(stack) {
		sb.WriteString(m.token)
	}
	return sb.String()
}

var (
	tokStar1   = []string{"*"}
	tokStar2   = []string{"**"}
	tokStar3   = []string{"*", "**"}
	tokUnder1  = []string{"_"}
	tokUnder2  = []string{"__"}
	tokUnder3  = []string{"_", "__"}
	tokTilde2  = []string{"~~"}
	tokDollar1 = []string{"$"}
	tokDollar2 = []string{"$$"}
)

func markerTokens(b byte, n int) []string {
	switch b {
	case '*':
		switch n {
		case 1:
			return tokStar1
		case 2:
			return tokStar2
		case 3:
			return tokStar3
		}
	case '_':
		switch n {
		case 1:
			return tokUnder1
		case 2:
			return tokUnder2
		case 3:
			return tokUnder3
		}
	case '~':
		if n == 2 {
			return tokTilde2
		}
	case '$':
		switch n {
		case 1:
			return tokDollar1
		case 2:
			return tokDollar2
		}
	}
	return nil
}

// isTableLineClean reports whether a single complete pipe-table row (without
// trailing newline) leaves all streaming inline-repair state completely clean
// so subsequent rows can be repaired independently without rescanning earlier
// rows.
func isTableLineClean(line string) bool {
	if strings.IndexByte(line, '<') >= 0 || strings.IndexByte(line, '[') >= 0 || strings.IndexByte(line, ']') >= 0 {
		return false
	}
	if strings.IndexByte(line, '\\') >= 0 && (strings.Contains(line, `\(`) || strings.Contains(line, `\[`)) {
		return false
	}
	if strings.IndexAny(line, "*_~$`") < 0 {
		return true
	}
	trimmed := strings.TrimRightFunc(line, unicode.IsSpace)
	if runStart := len(strings.TrimRight(trimmed, "*_~")); runStart < len(trimmed) {
		if prev, _ := utf8.DecodeLastRuneInString(trimmed[:runStart]); runStart == 0 || unicode.IsSpace(prev) {
			return false
		}
	}
	code := newCodeCursor(line, false)
	if code.open >= 0 {
		return false
	}
	type marker struct {
		token string
	}
	var stackBuf [8]marker
	stack := stackBuf[:0]
	for i := 0; i < len(line); {
		if sp, ok := code.spanAt(i); ok && sp[0] == i {
			stack = slices.DeleteFunc(stack, func(m marker) bool { return m.token[0] == '$' })
			i = sp[1]
			continue
		}
		b := line[i]
		if b == '\\' {
			i += 2
			continue
		}
		if b != '*' && b != '_' && b != '~' && b != '$' {
			i++
			continue
		}
		n := runByte(line, i, b)
		var prev, next rune
		if i > 0 {
			if pb := line[i-1]; pb < utf8.RuneSelf {
				prev = rune(pb)
			} else {
				prev, _ = utf8.DecodeLastRuneInString(line[:i])
			}
		}
		if i+n < len(line) {
			if nb := line[i+n]; nb < utf8.RuneSelf {
				next = rune(nb)
			} else {
				next, _ = utf8.DecodeRuneInString(line[i+n:])
			}
		}
		hasPrev, hasNext := i > 0, i+n < len(line)
		canOpen := hasNext && !unicode.IsSpace(next) && (b != '_' || !hasPrev || !isAlnum(prev)) &&
			(b != '$' || canOpenStreamMath(n, hasPrev, prev, next)) &&
			(b != '*' || n != 1 || !hasPrev || !wordRune(prev) || !wordRune(next))
		canClose := hasPrev && !unicode.IsSpace(prev) && (b != '_' || !hasNext || !isAlnum(next))
		var openedBuf [2]string
		opened := openedBuf[:0]
		closed := false
		for _, token := range markerTokens(b, n) {
			at := -1
			for k, m := range slices.Backward(stack) {
				if m.token == token {
					at = k
					break
				}
			}
			switch {
			case at >= 0 && canClose:
				stack = slices.Delete(stack, at, at+1)
				closed = true
			case canOpen:
				opened = append(opened, token)
			}
		}
		if b == '$' && n == 1 && !closed && len(opened) == 0 {
			if _, end, ok := parseInlineMath(line, i); ok {
				stack = slices.DeleteFunc(stack, func(m marker) bool { return m.token[0] == '$' })
				i = end
				continue
			}
		}
		for _, token := range slices.Backward(opened) {
			stack = append(stack, marker{token})
		}
		i += n
	}
	return len(stack) == 0
}

// canOpenStreamMath reports whether a run of n dollars may speculatively open
// an unclosed inline formula during streaming repair. Prices (`$5`),
// single-dollar template/shell interpolations (`${var}`), and single dollars
// attached to an ASCII word (`foo$bar`) stay literal until a closing `$`
// arrives; CJK text before `$` still opens math.
func canOpenStreamMath(n int, hasPrev bool, prev, next rune) bool {
	if next >= '0' && next <= '9' {
		return false
	}
	if n == 1 && (next == '{' || (hasPrev && wordRune(prev))) {
		return false
	}
	return true
}

func isAlnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
