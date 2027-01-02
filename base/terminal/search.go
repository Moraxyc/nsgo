package terminal

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
)

// SearchOptions configures how Terminal.SearchWith matches text in the screen
// and scrollback. The zero value matches ASCII case-insensitively as a literal
// substring, the same as Terminal.Search.
type SearchOptions struct {
	// CaseSensitive requires exact letter case when matching.
	CaseSensitive bool
	// Regex interprets the query as a regular expression (RE2 syntax).
	Regex bool
	// WholeWord requires matches to begin and end on word boundaries.
	WholeWord bool
}

func (o SearchOptions) custom() bool {
	return o.CaseSensitive || o.Regex || o.WholeWord
}

// SearchStatus is how a search of the terminal goes (Terminal.Search,
// Terminal.SearchWith, Options.OnSearch).
type SearchStatus struct {
	// Text is what the search looks for: "" when none goes.
	Text string
	// Total counts the matches found so far, on the screen that shows: a
	// full-screen program's, or the main screen's with its scrollback.
	// Selected is the selected match's place among them, 1 the newest, as
	// a find bar's "1 of 3"; 0 when none is.
	Total, Selected int
	// Searching tells that the search has more of the scrollback to go
	// through: Total may grow.
	Searching bool
}

// searchMatch is a custom-search match in screen+scrollback coordinates,
// both ends inclusive.
type searchMatch struct {
	start, end gridCell
}

// search is the terminal's search, while one goes; t.mu guards it.
type search struct {
	active bool
	opts   SearchOptions
	// s is libghostty-vt's native incremental search, used when !opts.custom().
	s *vt.Search
	// Custom search state, used when opts.custom().
	re         *regexp.Regexp
	matches    []searchMatch // newest-first (index 0 is bottom-rightmost)
	selected   int           // index into matches, or -1 when none
	scannedGen uint64
	scanned    bool
	// pick selects the newest match once one is found, as a search
	// starts.
	pick   bool
	status SearchStatus
	// align asks the view to show the viewport's first row whole, for the
	// selected match in it.
	align bool
}

// searchBudget bounds what a frame spends going through the scrollback; a
// search of more goes on in the frames after it.
const searchBudget = 4 * time.Millisecond

// Search searches the screen and the scrollback for text, as Ghostty's
// find does, and highlights the matches (Theme.Search) as they are found,
// following the output that comes; the newest match is selected and
// shown, scrolling to it. Matching is exact but for the case of ASCII
// letters, which it ignores. Searching for the text searched already keeps
// the selected match; "" ends the search, as EndSearch. A view drives the
// search, which goes on in the frames that show the terminal.
func (t *Terminal) Search(text string) {
	_ = t.SearchWith(text, SearchOptions{})
}

// SearchWith searches the screen and the scrollback for query using opts,
// highlighting matches and selecting the newest one. With zero SearchOptions
// it matches identically to Search. When opts.Regex is true and query is not a
// valid regular expression, SearchWith returns the compile error without
// modifying any active search or terminal state. Searching for the same query
// and options keeps the selected match; an empty query ends the search.
func (t *Terminal) SearchWith(query string, opts SearchOptions) error {
	if query == "" {
		t.EndSearch()
		return nil
	}
	if opts.custom() {
		var re *regexp.Regexp
		if opts.Regex || !opts.CaseSensitive {
			var err error
			re, err = compileSearchRegexp(query, opts)
			if err != nil {
				return err
			}
		}
		t.mu.Lock()
		if t.term == nil {
			t.mu.Unlock()
			return nil
		}
		f := &t.find
		if f.active && f.opts == opts && f.status.Text == query {
			if !f.scanned || f.scannedGen != t.contentGen {
				f.driveCustom(t.term, t.contentGen)
			}
			t.mu.Unlock()
			t.redraw()
			return nil
		}
		if f.s != nil {
			f.s.Free()
			f.s = nil
		}
		*f = search{
			active:   true,
			opts:     opts,
			re:       re,
			selected: -1,
			pick:     true,
			status:   SearchStatus{Text: query, Searching: true},
		}
		f.driveCustom(t.term, t.contentGen)
		t.mu.Unlock()
		t.redraw()
		return nil
	}

	t.mu.Lock()
	if t.term == nil {
		t.mu.Unlock()
		return nil
	}
	f := &t.find
	if f.active && !f.opts.custom() && f.status.Text == query {
		if t.draw.Load() == nil && f.s != nil {
			f.driveNative(t.term, 0)
		}
		t.mu.Unlock()
		t.redraw()
		return nil
	}
	f.re = nil
	f.matches = nil
	f.selected = -1
	f.scanned = false
	if f.s == nil {
		s, err := vt.NewSearch(t.term)
		if err != nil {
			t.mu.Unlock()
			return err
		}
		f.s = s
	}
	f.s.SetText(query)
	f.active = true
	f.opts = opts
	f.status, f.pick = SearchStatus{Text: query, Searching: true}, true
	if t.draw.Load() == nil {
		f.driveNative(t.term, 0)
	}
	t.mu.Unlock()
	t.redraw()
	return nil
}

// SearchNext selects the next match of the search toward older output, up
// the screen and into the scrollback, wrapping around past the oldest, and
// unless it shows scrolls it to the middle of the view, clear of a find bar
// over an edge; SearchPrevious goes the other way.
func (t *Terminal) SearchNext()     { t.selectMatch(false) }
func (t *Terminal) SearchPrevious() { t.selectMatch(true) }

func (t *Terminal) selectMatch(back bool) {
	t.mu.Lock()
	if f := &t.find; f.active && t.term != nil {
		// A match picked by hand is the one to keep.
		f.pick = false
		if f.opts.custom() {
			if !f.scanned || f.scannedGen != t.contentGen {
				f.scanCustom(t.term, t.contentGen)
			}
			f.selectCustom(back)
			f.showCustom(t.term)
			f.updateCustom()
		} else if f.s != nil {
			if t.draw.Load() == nil {
				f.driveNative(t.term, 0)
			}
			f.s.Select(back)
			f.show(t.term)
			f.update()
		}
	}
	t.mu.Unlock()
	t.redraw()
}

// EndSearch ends the search, and its highlights.
func (t *Terminal) EndSearch() {
	t.mu.Lock()
	ended := t.find.active
	t.endSearch()
	t.mu.Unlock()
	if ended {
		t.redraw()
	}
}

// endSearch frees the search; t.mu is held.
func (t *Terminal) endSearch() {
	if t.find.s != nil {
		t.find.s.Free()
	}
	t.find = search{}
}

// SearchStatus returns how the search goes.
func (t *Terminal) SearchStatus() SearchStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := &t.find; f.active && t.term != nil {
		if f.opts.custom() {
			if !f.scanned || f.scannedGen != t.contentGen {
				f.driveCustom(t.term, t.contentGen)
			}
		} else if f.s != nil && t.draw.Load() == nil {
			f.driveNative(t.term, 0)
		}
	}
	return t.find.status
}

// driveSearch advances the active search for a frame and reports whether more
// work remains; t.mu is held.
func (t *Terminal) driveSearch() bool {
	if !t.find.active || t.term == nil {
		return false
	}
	if t.find.opts.custom() {
		t.find.driveCustom(t.term, t.contentGen)
		return false
	}
	return t.find.driveNative(t.term, searchBudget)
}

// show scrolls the selected match to the middle of the viewport unless
// all of it shows, as browsers do, rather than to an edge, where an app's
// find bar may cover it; t.mu is held.
func (f *search) show(term *vt.Terminal) {
	m, ok := f.s.SelectedMatch()
	if !ok {
		return
	}
	a, b := m.Ends()
	_, rows := term.Size()
	_, y0, ok0 := term.ViewportPoint(a)
	_, y1, ok1 := term.ViewportPoint(b)
	if ok0 && ok1 && y0 < rows && y1 < rows {
		f.align = y0 == 0 // the first row may show in part
		return
	}
	if y, ok := term.ScreenRow(a); ok {
		term.ScrollToRow(y - rows/2)
	}
}

// driveNative goes on with libghostty-vt's search for up to budget (or until
// complete when budget <= 0), and reports whether more remains; t.mu is held.
func (f *search) driveNative(term *vt.Terminal, budget time.Duration) bool {
	if f.s == nil {
		return false
	}
	f.s.Feed()
	var deadline time.Time
	if budget > 0 {
		deadline = time.Now().Add(budget)
	}
	for st := f.s.Tick(); st != vt.SearchComplete; st = f.s.Tick() {
		if st == vt.SearchFeedRequired {
			f.s.Feed()
		}
		if budget > 0 && time.Now().After(deadline) {
			break
		}
	}
	if f.pick && f.s.Total() > 0 {
		f.pick = false
		f.s.Select(false)
		f.show(term)
	}
	f.update()
	return f.status.Searching
}

// update reads the status of the native search; t.mu is held.
func (f *search) update() {
	st := SearchStatus{Text: f.status.Text, Total: f.s.Total(), Searching: f.s.Status() != vt.SearchComplete}
	if i, ok := f.s.Selected(); ok {
		st.Selected = i + 1
	}
	f.status = st
}

// driveCustom refreshes custom search matches if needed, picks the initial
// match when one appears, and updates SearchStatus; t.mu is held.
func (f *search) driveCustom(term *vt.Terminal, contentGen uint64) {
	if !f.scanned || f.scannedGen != contentGen {
		f.scanCustom(term, contentGen)
	}
	if f.pick && len(f.matches) > 0 {
		f.pick = false
		f.selected = 0
		f.showCustom(term)
	}
	f.updateCustom()
}

// scanCustom rebuilds the custom search matches from the active screen and its
// scrollback; t.mu is held.
func (f *search) scanCustom(term *vt.Terminal, contentGen uint64) {
	var prev searchMatch
	hadPrev := f.selected >= 0 && f.selected < len(f.matches)
	if hadPrev {
		prev = f.matches[f.selected]
	}

	text, cells := buildSearchBuffer(term)
	var ranges [][2]int
	switch {
	case f.opts.Regex:
		ranges = findRegexpMatches(text, f.re, f.opts.WholeWord)
	case f.opts.CaseSensitive:
		ranges = findLiteralMatches(text, f.status.Text, f.opts.WholeWord)
	default:
		ranges = findFoldedLiteralMatches(text, f.re, f.opts.WholeWord)
	}

	cols, _ := term.Size()
	matches := make([]searchMatch, 0, len(ranges))
	for _, r := range ranges {
		a, b := r[0], r[1]
		for a < b && cells[a].y < 0 {
			a++
		}
		for b > a && cells[b-1].y < 0 {
			b--
		}
		if a >= b {
			continue
		}
		start, end := cells[a], cells[b-1]
		if end.x+1 < cols {
			if ref, ok := term.ScreenCellAt(end.x, end.y); ok && term.CellWide(ref) == vt.WideChar {
				end.x++
			}
		}
		matches = append(matches, searchMatch{start: start, end: end})
	}
	// Store newest-first so index 0 (Selected == 1) is the bottom-rightmost match,
	// matching libghostty-vt's Search ordering.
	slices.Reverse(matches)

	f.matches = matches
	f.scannedGen = contentGen
	f.scanned = true

	switch {
	case len(matches) == 0:
		f.selected = -1
	case hadPrev:
		if idx := slices.Index(matches, prev); idx >= 0 {
			f.selected = idx
		} else if f.selected >= len(matches) {
			f.selected = len(matches) - 1
		}
	case f.selected >= len(matches):
		f.selected = len(matches) - 1
	}
}

func (f *search) selectCustom(back bool) {
	n := len(f.matches)
	if n == 0 {
		f.selected = -1
		return
	}
	if f.selected < 0 || f.selected >= n {
		if back {
			f.selected = n - 1
		} else {
			f.selected = 0
		}
		return
	}
	if back {
		f.selected = (f.selected - 1 + n) % n
	} else {
		f.selected = (f.selected + 1) % n
	}
}

func (f *search) showCustom(term *vt.Terminal) {
	if f.selected < 0 || f.selected >= len(f.matches) {
		return
	}
	m := f.matches[f.selected]
	_, rows := term.Size()
	top := int(term.Scrollbar().Offset)
	y0, y1 := m.start.y-top, m.end.y-top
	if y0 >= 0 && y0 < rows && y1 >= 0 && y1 < rows {
		f.align = y0 == 0
		return
	}
	term.ScrollToRow(m.start.y - rows/2)
}

func (f *search) updateCustom() {
	st := SearchStatus{Text: f.status.Text, Total: len(f.matches), Searching: false}
	if f.selected >= 0 && f.selected < len(f.matches) {
		st.Selected = f.selected + 1
	}
	f.status = st
}

// compileSearchRegexp compiles query according to opts. When opts.Regex is true,
// the raw pattern is compiled first so syntax errors are reported faithfully
// and cannot be masked by flag wrapping.
func compileSearchRegexp(query string, opts SearchOptions) (*regexp.Regexp, error) {
	if opts.Regex {
		if _, err := regexp.Compile(query); err != nil {
			return nil, err
		}
		flags := "m"
		if !opts.CaseSensitive {
			flags = "im"
		}
		return regexp.Compile("(?" + flags + ":" + query + ")")
	}
	return regexp.Compile("(?i)" + regexp.QuoteMeta(query))
}

// buildSearchBuffer builds the searchable text of the active screen and its
// scrollback along with a per-byte gridCell mapping. Soft-wrapped rows are
// joined directly; hard-broken rows are separated by '\n' with a sentinel cell
// (-1, -1). Trailing spaces on non-wrapped rows and trailing empty rows are
// trimmed to match Terminal.Text.
func buildSearchBuffer(term *vt.Terminal) (string, []gridCell) {
	total := int(term.Scrollbar().Total)
	if total <= 0 {
		return "", nil
	}
	var b strings.Builder
	var cells []gridCell
	for y := range total {
		_, wrap := term.ScreenRowInfo(y)
		runes, rowCols := term.ScreenRowText(y)
		end := len(runes)
		if !wrap {
			for end > 0 && runes[end-1] == ' ' {
				end--
			}
		}
		for i := range end {
			n, _ := b.WriteRune(runes[i])
			c := gridCell{x: rowCols[i], y: y}
			for range n {
				cells = append(cells, c)
			}
		}
		if !wrap && y+1 < total {
			b.WriteByte('\n')
			cells = append(cells, gridCell{x: -1, y: -1})
		}
	}
	text := b.String()
	trim := len(text)
	for trim > 0 && text[trim-1] == '\n' {
		trim--
	}
	return text[:trim], cells[:trim]
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func isWordBoundary(text string, start, end int) bool {
	if start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWordRune(prev) {
			return false
		}
	}
	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if isWordRune(next) {
			return false
		}
	}
	return true
}

func findLiteralMatches(text, query string, wholeWord bool) [][2]int {
	var out [][2]int
	offset := 0
	for offset <= len(text)-len(query) {
		i := strings.Index(text[offset:], query)
		if i < 0 {
			break
		}
		start := offset + i
		end := start + len(query)
		if !wholeWord || isWordBoundary(text, start, end) {
			out = append(out, [2]int{start, end})
			offset = end
			continue
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		if size <= 0 {
			size = 1
		}
		offset = start + size
	}
	return out
}

func findFoldedLiteralMatches(text string, re *regexp.Regexp, wholeWord bool) [][2]int {
	var out [][2]int
	offset := 0
	for offset < len(text) {
		m := re.FindStringIndex(text[offset:])
		if m == nil {
			break
		}
		start, end := offset+m[0], offset+m[1]
		if start == end {
			_, size := utf8.DecodeRuneInString(text[start:])
			if size <= 0 {
				size = 1
			}
			offset = start + size
			continue
		}
		if !wholeWord || isWordBoundary(text, start, end) {
			out = append(out, [2]int{start, end})
			offset = end
			continue
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		if size <= 0 {
			size = 1
		}
		offset = start + size
	}
	return out
}

func findRegexpMatches(text string, re *regexp.Regexp, wholeWord bool) [][2]int {
	if !wholeWord || hasPositionalAnchor(re.String()) {
		all := re.FindAllStringIndex(text, -1)
		if len(all) == 0 {
			return nil
		}
		out := make([][2]int, 0, len(all))
		for _, m := range all {
			if m[0] == m[1] {
				continue
			}
			if wholeWord && !isWordBoundary(text, m[0], m[1]) {
				continue
			}
			out = append(out, [2]int{m[0], m[1]})
		}
		return out
	}
	var out [][2]int
	offset := 0
	for offset < len(text) {
		m := re.FindStringIndex(text[offset:])
		if m == nil {
			break
		}
		start, end := offset+m[0], offset+m[1]
		if start == end {
			_, size := utf8.DecodeRuneInString(text[start:])
			if size <= 0 {
				size = 1
			}
			offset = start + size
			continue
		}
		if isWordBoundary(text, start, end) {
			out = append(out, [2]int{start, end})
			offset = end
			continue
		}
		_, size := utf8.DecodeRuneInString(text[start:])
		if size <= 0 {
			size = 1
		}
		offset = start + size
	}
	return out
}

func hasPositionalAnchor(pat string) bool {
	return strings.Contains(pat, "^") || strings.Contains(pat, `\A`) || strings.Contains(pat, `\b`) || strings.Contains(pat, `\B`)
}

// matchSpan is a match's cells in a row of the viewport, x0 to x1
// inclusive.
type matchSpan struct {
	y, x0, x1 int
	selected  bool
}

// viewportMatches returns the cells of the matches the viewport shows, in
// spans' memory, rows rows tall and cols wide; t.mu is held.
func (t *Terminal) viewportMatches(spans []matchSpan, buf []vt.Selection, cols, rows int) ([]matchSpan, []vt.Selection) {
	spans = spans[:0]
	f := &t.find
	if !f.active {
		return spans, buf
	}
	if f.opts.custom() {
		if len(f.matches) == 0 {
			return spans, buf
		}
		top := int(t.term.Scrollbar().Offset)
		for i, m := range slices.Backward(f.matches) {
			x0, y0 := m.start.x, m.start.y-top
			x1, y1 := m.end.x, m.end.y-top
			if y1 < 0 || y0 >= rows {
				continue
			}
			if y0 < 0 {
				x0, y0 = 0, 0
			}
			if y1 >= rows {
				x1, y1 = cols-1, rows-1
			}
			x0 = max(0, min(x0, cols-1))
			x1 = max(0, min(x1, cols-1))
			selected := i == f.selected
			for y := y0; y <= y1; y++ {
				s := matchSpan{y, 0, cols - 1, selected}
				if y == y0 {
					s.x0 = x0
				}
				if y == y1 {
					s.x1 = x1
				}
				spans = append(spans, s)
			}
		}
		return spans, buf
	}
	if f.s == nil || f.status.Total == 0 {
		return spans, buf
	}
	// The matches as of the terminal now.
	f.s.Feed()
	buf = f.s.ViewportMatches(buf)
	// The cells of a match in the viewport: one that wraps in from above
	// it starts at its top left, and one that wraps on below it ends at
	// its bottom right.
	cells := func(m *vt.Selection) (c [4]int, shows bool) {
		a, b := m.Ends()
		x0, y0, ok0 := t.term.ViewportPoint(a)
		x1, y1, ok1 := t.term.ViewportPoint(b)
		switch {
		case !ok0 && !ok1:
			return c, false
		case !ok0:
			x0, y0 = 0, 0
		case !ok1:
			x1, y1 = cols-1, rows-1
		}
		return [4]int{x0, y0, x1, y1}, y0 < rows
	}
	var sel [4]int
	selOK := false
	if m, ok := f.s.SelectedMatch(); ok {
		sel, selOK = cells(&m)
	}
	for i := range buf {
		c, shows := cells(&buf[i])
		if !shows {
			continue
		}
		x0, y0, x1, y1 := c[0], c[1], c[2], c[3]
		selected := selOK && sel == c
		// A match that wraps takes the rows it goes through.
		for y := y0; y <= min(y1, rows-1); y++ {
			s := matchSpan{y, 0, cols - 1, selected}
			if y == y0 {
				s.x0 = x0
			}
			if y == y1 {
				s.x1 = x1
			}
			spans = append(spans, s)
		}
	}
	return spans, buf
}
