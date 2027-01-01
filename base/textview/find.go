package textview

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// maxMatches caps the matches a view keeps, and finds in each of its texts, so an untrusted document cannot allocate without bound.
const maxMatches = 1000

// FindOptions say how a search matches: by default case-insensitively, with Unicode's simple case folding, and anywhere in a word.
type FindOptions struct {
	CaseSensitive bool
	// WholeWord matches only where no letter, digit, mark or underscore adjoins a match's ends that are word characters themselves.
	WholeWord bool
}

// TextRef names a text a view shows.
type TextRef struct {
	// Footnote is the footnote's index in the document's Footnotes, -1 outside footnotes.
	Footnote int
	// Path is the text's place in the blocks, outermost first: a block's index among its siblings; inside a list the item's index, then the block's in it; inside a table the row's (0 the head, the body's rows from 1), then the cell's; inside a details -1 for its summary, else a child block's index.
	Path []int
}

// child is the place of the i'th block or part inside the block at ref.
func (ref TextRef) child(i ...int) TextRef {
	path := make([]int, len(ref.Path), len(ref.Path)+len(i))
	copy(path, ref.Path)
	return TextRef{Footnote: ref.Footnote, Path: append(path, i...)}
}

// key orders texts as their places do, a footnote's after the blocks, as a string compared bytewise: each number is eight hexadecimal digits, one more than itself so that -1 comes first.
func (ref TextRef) key() string {
	const hex = "0123456789abcdef"
	b := make([]byte, 0, 8*(len(ref.Path)+1))
	put := func(n int) {
		u := uint32(n + 1)
		for shift := 28; shift >= 0; shift -= 4 {
			b = append(b, hex[u>>uint(shift)&0xf])
		}
	}
	put(ref.Footnote)
	for _, n := range ref.Path {
		put(n)
	}
	return string(b)
}

// Match is a match in a text a view shows, From to To in UTF-16 offsets of that text, as core's text ranges take them.
type Match struct {
	Text     TextRef
	From, To int
}

// textRange is a match in one text, in UTF-16 offsets.
type textRange struct{ from, to int }

// finder finds one query in texts: KMP over its characters, folded unless the search is case-sensitive.
type finder struct {
	query       []rune
	queryStr    string
	foldedASCII []byte
	asciiQuery  bool
	fail        []int
	opts        FindOptions
	first, last bool // whether the query starts and ends with word characters
}

// newFinder returns the finder of query, nil for an empty one, which matches nothing.
func newFinder(query string, opts FindOptions) *finder {
	if query == "" {
		return nil
	}
	f := &finder{opts: opts, queryStr: query, asciiQuery: isASCIIString(query)}
	if f.asciiQuery {
		f.query = make([]rune, len(query))
		f.foldedASCII = make([]byte, len(query))
		for i := range len(query) {
			b := query[i]
			if !opts.CaseSensitive && b >= 'a' && b <= 'z' {
				b -= 'a' - 'A'
			}
			f.foldedASCII[i] = b
			f.query[i] = rune(b)
		}
	} else {
		for _, c := range query {
			f.query = append(f.query, f.fold(c))
		}
	}
	f.first, f.last = isWord(f.query[0]), isWord(f.query[len(f.query)-1])
	f.fail = make([]int, len(f.query))
	for i, k := 1, 0; i < len(f.query); i++ {
		for k > 0 && f.query[i] != f.query[k] {
			k = f.fail[k-1]
		}
		if f.query[i] == f.query[k] {
			k++
		}
		f.fail[i] = k
	}
	return f
}

func isASCIIString(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func isASCIIWordByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// fold is c as the finder compares it: the least character of its simple case folding's orbit unless the search is case-sensitive.
func (f *finder) fold(c rune) rune {
	if f.opts.CaseSensitive {
		return c
	}
	if c < utf8.RuneSelf {
		if c >= 'a' && c <= 'z' {
			return c - ('a' - 'A')
		}
		return c
	}
	least := c
	for o := unicode.SimpleFold(c); o != c; o = unicode.SimpleFold(o) {
		least = min(least, o)
	}
	return least
}

func isWord(c rune) bool {
	if c < utf8.RuneSelf {
		return isASCIIWordByte(byte(c))
	}
	return unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.IsMark(c)
}

// find returns up to maxMatches matches of the query in text, apart and in order, in UTF-16 offsets.
func (f *finder) find(text string) []textRange {
	if f == nil || text == "" {
		return nil
	}
	if f.opts.CaseSensitive && strings.Index(text, f.queryStr) < 0 {
		return nil
	}
	if f.asciiQuery && isASCIIString(text) {
		return f.findASCII(text)
	}
	var out []textRange
	runes := []rune(text)
	// units[i] is the UTF-16 offset of runes[i].
	units := make([]int, len(runes)+1)
	for i, c := range runes {
		units[i+1] = units[i] + runeUnits(c)
	}
	m := len(f.query)
	for i, k := 0, 0; i < len(runes); i++ {
		c := f.fold(runes[i])
		for k > 0 && c != f.query[k] {
			k = f.fail[k-1]
		}
		if c == f.query[k] {
			k++
		}
		if k < m {
			continue
		}
		start, end := i+1-m, i+1
		if !f.opts.WholeWord || f.wholeWord(runes, start, end) {
			out = append(out, textRange{units[start], units[end]})
			if len(out) == maxMatches {
				return out
			}
			k = 0
			continue
		}
		k = f.fail[k-1]
	}
	return out
}

func (f *finder) findASCII(text string) []textRange {
	m := len(f.foldedASCII)
	if len(text) < m {
		return nil
	}
	var out []textRange
	if f.opts.CaseSensitive {
		for pos := 0; pos+m <= len(text); {
			idx := strings.Index(text[pos:], f.queryStr)
			if idx < 0 {
				return out
			}
			start := pos + idx
			end := start + m
			if !f.opts.WholeWord || ((!f.first || start == 0 || !isASCIIWordByte(text[start-1])) && (!f.last || end == len(text) || !isASCIIWordByte(text[end]))) {
				out = append(out, textRange{start, end})
				if len(out) == maxMatches {
					return out
				}
				pos = end
			} else {
				pos = start + 1
			}
		}
		return out
	}
	q := f.foldedASCII
	firstUp := q[0]
	firstLo := firstUp
	if firstUp >= 'A' && firstUp <= 'Z' {
		firstLo = firstUp + ('a' - 'A')
	}
	limit := len(text) - m
	for i := 0; i <= limit; {
		b := text[i]
		if b != firstUp && b != firstLo {
			i++
			continue
		}
		matched := true
		for j := 1; j < m; j++ {
			c := text[i+j]
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			if c != q[j] {
				matched = false
				break
			}
		}
		if !matched {
			i++
			continue
		}
		end := i + m
		if !f.opts.WholeWord || ((!f.first || i == 0 || !isASCIIWordByte(text[i-1])) && (!f.last || end == len(text) || !isASCIIWordByte(text[end]))) {
			out = append(out, textRange{i, end})
			if len(out) == maxMatches {
				return out
			}
			i = end
		} else {
			i++
		}
	}
	return out
}

// wholeWord reports whether no word character adjoins the match from start to end where the query's own end is one.
func (f *finder) wholeWord(runes []rune, start, end int) bool {
	return (!f.first || start == 0 || !isWord(runes[start-1])) && (!f.last || end == len(runes) || !isWord(runes[end]))
}

// spansText is the text spans make, as core lays it out: an attachment is one U+FFFC.
func spansText(spans []core.Span) string {
	var b strings.Builder
	for _, sp := range spans {
		if sp.Attachment != nil {
			b.WriteRune('\ufffc')
			continue
		}
		b.WriteString(sp.Content)
	}
	return b.String()
}

// unitLen is s's length in UTF-16 units.
func unitLen(s string) int {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			n := i
			for _, c := range s[i:] {
				n += runeUnits(c)
			}
			return n
		}
	}
	return len(s)
}

// runeUnits is c's length in UTF-16 units; one for a character UTF-16 cannot hold, which core writes as U+FFFD.
func runeUnits(c rune) int { return max(utf16.RuneLen(c), 1) }

// advanceByteAt advances a monotonic (curUnit, curByte) cursor in s to UTF-16 offset u.
func advanceByteAt(s string, curUnit, curByte, u int) (int, int) {
	for curByte < len(s) && curUnit < u {
		if b := s[curByte]; b < utf8.RuneSelf {
			curByte++
			curUnit++
			continue
		}
		c, sz := utf8.DecodeRuneInString(s[curByte:])
		curByte += sz
		curUnit += runeUnits(c)
	}
	return curUnit, curByte
}

// searchSpans splits spans at the ranges, UTF-16 offsets in their text, in order and apart: each piece inside one takes PartSearch, and PartSearchSelected after it in the range at selected.
func (r *renderer) searchSpans(spans []core.Span, ranges []textRange, selected int) []core.Span {
	// The spans are always new: a text's SpansFunc merges their StyleFunc into them.
	if len(ranges) == 0 {
		return slices.Clone(spans)
	}
	out := make([]core.Span, 0, len(spans)+2*len(ranges))
	at, k := 0, 0
	for _, sp := range spans {
		if sp.Attachment != nil {
			out = append(out, sp)
			at++
			continue
		}
		s := sp.Content
		n := unitLen(s)
		end := at + n
		if k >= len(ranges) || ranges[k].from >= end {
			out = append(out, sp)
			at = end
			continue
		}
		ascii := n == len(s)
		cut := 0 // how far into the span the pieces reach, in units
		curUnit, curByte := 0, 0
		sliceSpan := func(from, to int) core.Span {
			p := sp
			if ascii {
				p.Content = s[from:to]
				return p
			}
			curUnit, curByte = advanceByteAt(s, curUnit, curByte, from)
			bFrom := curByte
			curUnit, curByte = advanceByteAt(s, curUnit, curByte, to)
			p.Content = s[bFrom:curByte]
			return p
		}
		for ; k < len(ranges) && ranges[k].from < end; k++ {
			from, to := max(ranges[k].from-at, 0), min(ranges[k].to, end)-at
			if from > cut {
				out = append(out, sliceSpan(cut, from))
			}
			if to > from {
				out = append(out, r.searchPiece(sliceSpan(from, to), k == selected))
				cut = to
			}
			if ranges[k].to > end {
				break // it goes on in the next span
			}
		}
		if cut == 0 {
			out = append(out, sp)
		} else if cut < n {
			out = append(out, sliceSpan(cut, n))
		}
		at = end
	}
	return out
}

var (
	searchPartsPlain    = []Part{PartSearch}
	searchPartsSelected = []Part{PartSearch, PartSearchSelected}
)

// searchPiece is a piece of a match: the search's parts over the span's own.
func (r *renderer) searchPiece(sp core.Span, selected bool) core.Span {
	parts := searchPartsPlain
	if selected {
		parts = searchPartsSelected
	}
	sp.Class = joinClasses(sp.Class, r.class(parts...))
	own := sp.StyleFunc
	if own == nil {
		if selected {
			sp.StyleFunc = r.searchSelectedStyleFunc()
		} else {
			sp.StyleFunc = r.partStyleFunc(PartSearch)
		}
		return sp
	}
	sp.StyleFunc = func() core.Style {
		return own().Merge(r.style(parts...))
	}
	return sp
}

// pinned is spans with each attachment behind a pointer of its own, made once: core keeps the view of an attachment that a SpansFunc gives again as the same pointer, so a text restyles around its attachments as its matches change.
func pinned(spans []core.Span) []core.Span {
	out := slices.Clone(spans)
	for i, sp := range out {
		if sp.Attachment != nil {
			out[i].Attachment = &pinnedNode{sp.Attachment}
		}
	}
	return out
}

// pinnedNode is a node behind a pointer, which core tells apart by it.
type pinnedNode struct{ node core.Node }

// Render implements core.Node.
func (p *pinnedNode) Render(*core.Scope) core.Node { return p.node }

// resolvedSpans is spans with their ContentFunc read, since a text's SpansFunc reads Content alone.
func resolvedSpans(spans []core.Span) []core.Span {
	var out []core.Span
	for i, sp := range spans {
		if sp.ContentFunc == nil {
			continue
		}
		if out == nil {
			out = append([]core.Span(nil), spans...)
		}
		out[i].Content, out[i].ContentFunc = sp.ContentFunc(), nil
	}
	if out == nil {
		return spans
	}
	return out
}
