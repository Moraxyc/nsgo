package editor

import (
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

const (
	// maxMatches is the most matches a search finds. Replacing all takes the rest too.
	maxMatches = 10_000
	// syncSearchLines is the largest line count searched synchronously on the
	// engine goroutine; larger files search incrementally or off-engine.
	syncSearchLines = 2000
)

// span is a range of the text.
type span struct{ from, to pos }

// compile is the expression of q: a plain query escaped, whole words
// bounded, case folded unless it matters.
func compile(q Search) (*regexp.Regexp, error) {
	expr := q.Query
	if !q.Regex {
		expr = regexp.QuoteMeta(expr)
	}
	if q.WholeWord {
		expr = `\b(?:` + expr + `)\b`
	}
	if !q.CaseSensitive {
		expr = `(?i)` + expr
	}
	return regexp.Compile(expr)
}

// findAll is the matches of re line by line, within scope when it is set.
func findAll(r *rope, re *regexp.Regexp, scope []span) []span {
	out, _ := findAllCancelable(r, re, scope, nil)
	return out
}

func findAllAppend(dst []span, r *rope, re *regexp.Regexp, scope []span) []span {
	out, _ := findAllCancelableAppend(dst, r, re, scope, nil)
	return out
}

// findAllCancelable runs findAll while periodically checking cancel. It returns
// ok=false when canceled before completing.
func findAllCancelable(r *rope, re *regexp.Regexp, scope []span, cancel *atomic.Bool) ([]span, bool) {
	return findUpToAppend(nil, r, re, scope, maxMatches, cancel)
}

func findAllCancelableAppend(dst []span, r *rope, re *regexp.Regexp, scope []span, cancel *atomic.Bool) ([]span, bool) {
	return findUpToAppend(dst, r, re, scope, maxMatches, cancel)
}

type matchMode uint8

const (
	matchRegexp matchMode = iota
	matchLiteralCS
	matchLiteralFast
)

// lineMatcher accelerates common literal, case-insensitive, whole-word, and
// literal-prefix regex searches without allocating regexp [][]int slices per
// line, falling back to re only when a line contains a non-ASCII rune that
// folds into ASCII (U+017F ſ or U+212A K) for exact RE2 parity.
type lineMatcher struct {
	re          *regexp.Regexp
	mode        matchMode
	literal     string
	foldedHeap  []byte
	foldedBuf   [64]byte
	foldedLen   int
	firstUp     byte
	firstLo     byte
	ci          bool
	whole       bool
	hasKS       bool
	prefixCS    string
	prefixCIBuf [32]byte
	prefixCILen int
	prefUp      byte
	prefLo      byte
	prefHasKS   bool
}

func initMatcherForRegexp(m *lineMatcher, re *regexp.Regexp) {
	m.re = re
	if prefix, complete := re.LiteralPrefix(); complete && prefix != "" {
		m.mode = matchLiteralCS
		m.literal = prefix
		return
	} else if prefix != "" {
		m.prefixCS = prefix
	}
	s := re.String()
	ci := false
	if rest, ok := strings.CutPrefix(s, "(?i)"); ok {
		ci = true
		s = rest
	}
	whole := false
	inner := s
	if strings.HasPrefix(inner, `\b(?:`) && strings.HasSuffix(inner, `)\b`) {
		whole = true
		inner = inner[5 : len(inner)-3]
	}
	if ci {
		if n, ok := parseEscapedASCIILiteralFolded(&m.foldedBuf, inner); ok {
			m.mode = matchLiteralFast
			m.ci = true
			m.whole = whole
			if n <= len(m.foldedBuf) {
				m.foldedLen = n
				m.firstUp = m.foldedBuf[0]
				m.hasKS = hasASCIIKS(m.foldedBuf[:n])
			} else {
				m.foldedHeap = parseEscapedASCIILiteralFoldedHeap(inner)
				m.firstUp = m.foldedHeap[0]
				m.hasKS = hasASCIIKS(m.foldedHeap)
			}
			m.firstLo = lowerASCIIByte(m.firstUp)
			return
		}
	} else if lit, ok := parseEscapedASCIILiteral(inner); ok {
		m.mode = matchLiteralFast
		m.literal = lit
		m.whole = whole
		return
	}
	// Extract a required case-insensitive ASCII literal prefix for simple
	// regexes without alternation or groups (e.g. `(?i)needle_\d+`).
	if ci && m.prefixCS == "" && !strings.ContainsAny(s, "|(") {
		if n := extractLeadingFoldedASCIILiteral(&m.prefixCIBuf, s); n >= 2 {
			m.prefixCILen = n
			m.prefUp = m.prefixCIBuf[0]
			m.prefLo = lowerASCIIByte(m.prefUp)
			m.prefHasKS = hasASCIIKS(m.prefixCIBuf[:n])
		}
	}
}

func isRegexMeta(c byte) bool {
	switch c {
	case '\\', '.', '+', '*', '?', '(', ')', '|', '[', ']', '{', '}', '^', '$':
		return true
	}
	return false
}

func parseEscapedASCIILiteral(expr string) (string, bool) {
	if expr == "" {
		return "", false
	}
	var buf []byte
	for i := 0; i < len(expr); {
		c := expr[i]
		if c >= utf8.RuneSelf {
			return "", false
		}
		if c == '\\' {
			if i+1 >= len(expr) || !isRegexMeta(expr[i+1]) {
				return "", false
			}
			if buf == nil {
				buf = make([]byte, 0, len(expr))
				buf = append(buf, expr[:i]...)
			}
			buf = append(buf, expr[i+1])
			i += 2
			continue
		}
		if isRegexMeta(c) {
			return "", false
		}
		if buf != nil {
			buf = append(buf, c)
		}
		i++
	}
	if buf == nil {
		return expr, true
	}
	return string(buf), len(buf) > 0
}

func parseEscapedASCIILiteralFolded(dst *[64]byte, expr string) (int, bool) {
	if expr == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(expr); {
		c := expr[i]
		if c >= utf8.RuneSelf {
			return 0, false
		}
		if c == '\\' {
			if i+1 >= len(expr) || !isRegexMeta(expr[i+1]) {
				return 0, false
			}
			c = expr[i+1]
			i += 2
		} else {
			if isRegexMeta(c) {
				return 0, false
			}
			i++
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if n < len(dst) {
			dst[n] = c
		}
		n++
	}
	return n, n > 0
}

func parseEscapedASCIILiteralFoldedHeap(expr string) []byte {
	out := make([]byte, 0, len(expr))
	for i := 0; i < len(expr); {
		c := expr[i]
		if c == '\\' {
			c = expr[i+1]
			i += 2
		} else {
			i++
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		out = append(out, c)
	}
	return out
}

func extractLeadingFoldedASCIILiteral(buf *[32]byte, expr string) int {
	n := 0
	for i := 0; i < len(expr) && n < len(buf); {
		c := expr[i]
		if c >= utf8.RuneSelf {
			break
		}
		if c == '\\' {
			if i+1 >= len(expr) || !isRegexMeta(expr[i+1]) {
				break
			}
			c = expr[i+1]
			i += 2
		} else if isRegexMeta(c) {
			if (c == '*' || c == '?' || c == '{') && n > 0 {
				n--
			}
			break
		} else {
			i++
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		buf[n] = c
		n++
	}
	return n
}

func hasASCIIKS(folded []byte) bool {
	for _, b := range folded {
		if b == 'K' || b == 'S' {
			return true
		}
	}
	return false
}

// containsFoldableKS reports whether s contains U+017F (ſ, folds to 's'/'S')
// or U+212A (K, folds to 'k'/'K'), the only non-ASCII Unicode code points
// whose RE2 (?i) SimpleFold orbit intersects ASCII.
func containsFoldableKS(s string) bool {
	return (strings.IndexByte(s, 0xc5) >= 0 && strings.Contains(s, "\u017f")) ||
		(strings.IndexByte(s, 0xe2) >= 0 && strings.Contains(s, "\u212a"))
}

func lowerASCIIByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func isASCIIWord(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func isASCIIWordBoundary(l string, p int) bool {
	left := p > 0 && isASCIIWord(l[p-1])
	right := p < len(l) && isASCIIWord(l[p])
	return left != right
}

// indexCaseInsensitiveByte returns the first index in s of firstUp or firstLo,
// or -1 if neither occurs, using stdlib strings.IndexByte.
func indexCaseInsensitiveByte(s string, firstUp, firstLo byte) int {
	if firstUp == firstLo {
		return strings.IndexByte(s, firstUp)
	}
	lo := strings.IndexByte(s, firstLo)
	if lo == 0 {
		return 0
	}
	if lo > 0 {
		if up := strings.IndexByte(s[:lo], firstUp); up >= 0 {
			return up
		}
		return lo
	}
	return strings.IndexByte(s, firstUp)
}

func hasFoldedASCIIPrefix(l string, folded []byte, firstUp, firstLo byte) bool {
	mlen := len(folded)
	for at := 0; at+mlen <= len(l); {
		off := indexCaseInsensitiveByte(l[at:len(l)-mlen+1], firstUp, firstLo)
		if off < 0 {
			return false
		}
		i := at + off
		ok := true
		for j := 1; j < mlen; j++ {
			c := l[i+j]
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			if c != folded[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
		at = i + 1
	}
	return false
}

func appendSpan(out []span, sp span, limit int) []span {
	if cap(out) == 0 {
		out = make([]span, 0, min(limit, 64))
	}
	return append(out, sp)
}

func (m *lineMatcher) appendLine(out []span, line int, l string, scope []span, limit int) []span {
	switch m.mode {
	case matchLiteralCS:
		lit := m.literal
		mlen := len(lit)
		for at := 0; at+mlen <= len(l); {
			idx := strings.Index(l[at:], lit)
			if idx < 0 {
				return out
			}
			start := at + idx
			end := start + mlen
			sp := span{pos{line, start}, pos{line, end}}
			if len(scope) == 0 || inScope(sp, scope) {
				out = appendSpan(out, sp, limit)
				if len(out) >= limit {
					return out
				}
			}
			at = end
		}
		return out
	case matchLiteralFast:
		if !m.ci {
			lit := m.literal
			mlen := len(lit)
			for at := 0; at+mlen <= len(l); {
				idx := strings.Index(l[at:], lit)
				if idx < 0 {
					return out
				}
				start := at + idx
				end := start + mlen
				if !m.whole || (isASCIIWordBoundary(l, start) && isASCIIWordBoundary(l, end)) {
					sp := span{pos{line, start}, pos{line, end}}
					if len(scope) == 0 || inScope(sp, scope) {
						out = appendSpan(out, sp, limit)
						if len(out) >= limit {
							return out
						}
					}
					at = end
				} else {
					at = start + 1
				}
			}
			return out
		}
		if !m.hasKS || !containsFoldableKS(l) {
			folded := m.foldedHeap
			if folded == nil {
				folded = m.foldedBuf[:m.foldedLen]
			}
			mlen := len(folded)
			firstUp, firstLo := m.firstUp, m.firstLo
			for at := 0; at+mlen <= len(l); {
				off := indexCaseInsensitiveByte(l[at:len(l)-mlen+1], firstUp, firstLo)
				if off < 0 {
					return out
				}
				i := at + off
				matched := true
				for j := 1; j < mlen; j++ {
					c := l[i+j]
					if c >= 'a' && c <= 'z' {
						c -= 'a' - 'A'
					}
					if c != folded[j] {
						matched = false
						break
					}
				}
				if !matched {
					at = i + 1
					continue
				}
				end := i + mlen
				if !m.whole || (isASCIIWordBoundary(l, i) && isASCIIWordBoundary(l, end)) {
					sp := span{pos{line, i}, pos{line, end}}
					if len(scope) == 0 || inScope(sp, scope) {
						out = appendSpan(out, sp, limit)
						if len(out) >= limit {
							return out
						}
					}
					at = end
				} else {
					at = i + 1
				}
			}
			return out
		}
	case matchRegexp:
		if m.prefixCS != "" && strings.Index(l, m.prefixCS) < 0 {
			return out
		}
		if m.prefixCILen > 0 && (!m.prefHasKS || !containsFoldableKS(l)) && !hasFoldedASCIIPrefix(l, m.prefixCIBuf[:m.prefixCILen], m.prefUp, m.prefLo) {
			return out
		}
	}
	for _, idx := range m.re.FindAllStringIndex(l, -1) {
		if idx[0] == idx[1] {
			continue
		}
		sp := span{pos{line, idx[0]}, pos{line, idx[1]}}
		if len(scope) > 0 && !inScope(sp, scope) {
			continue
		}
		out = appendSpan(out, sp, limit)
		if len(out) >= limit {
			return out
		}
	}
	return out
}

func findUpTo(r *rope, re *regexp.Regexp, scope []span, limit int, cancel *atomic.Bool) ([]span, bool) {
	return findUpToAppend(nil, r, re, scope, limit, cancel)
}

func findUpToAppend(dst []span, r *rope, re *regexp.Regexp, scope []span, limit int, cancel *atomic.Bool) ([]span, bool) {
	var m lineMatcher
	initMatcherForRegexp(&m, re)
	out := dst[:0]
	line := 0
	for _, ch := range r.chunks {
		for _, l := range ch {
			if cancel != nil && line&255 == 0 && cancel.Load() {
				return nil, false
			}
			out = m.appendLine(out, line, l, scope, limit)
			if len(out) >= limit {
				return out, true
			}
			line++
		}
	}
	return out, true
}

// findLineMatchesAppend appends matches of re on line to out.
func findLineMatchesAppend(out []span, line int, text string, re *regexp.Regexp) []span {
	var m lineMatcher
	initMatcherForRegexp(&m, re)
	return m.appendLine(out, line, text, nil, int(^uint(0)>>1))
}

func inScope(sp span, scope []span) bool {
	for _, s := range scope {
		if !sp.from.less(s.from) && !s.to.less(sp.to) {
			return true
		}
	}
	return false
}

// matchAfter is the index of the first match at or after p, wrapping to 0.
func matchAfter(matches []span, p pos) int {
	i := sort.Search(len(matches), func(i int) bool { return !matches[i].from.less(p) })
	if i == len(matches) {
		return 0
	}
	return i
}

// matchBefore is the index of the last match before p, wrapping to the
// last.
func matchBefore(matches []span, p pos) int {
	i := sort.Search(len(matches), func(i int) bool { return !matches[i].from.less(p) }) - 1
	if i < 0 {
		return len(matches) - 1
	}
	return i
}

// expand is a replacement for match m of re in its line: $1 and ${name}
// expanded for expressions against the full line so zero-width assertions
// such as \b, \B and ^ see the same context as the original search.
func expand(re *regexp.Regexp, regex bool, line string, m span, with string) string {
	if !regex {
		return with
	}
	for _, idx := range re.FindAllStringSubmatchIndex(line, -1) {
		if idx[0] == m.from.col && idx[1] == m.to.col {
			return string(re.ExpandString(nil, with, line, idx))
		}
		if idx[0] > m.from.col {
			break
		}
	}
	return with
}
