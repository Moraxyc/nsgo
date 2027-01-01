package base

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// repeatedRunePrefix reports whether s consists of a single rune repeated one
// or more times, returning that first rune's slice when so (else s) without
// allocating.
func repeatedRunePrefix(s string) (string, bool) {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return "", false
	}
	for _, r := range s[size:] {
		if r != first {
			return s, false
		}
	}
	return s[:size], true
}

// hasFoldPrefix reports whether strings.HasPrefix(strings.ToLower(s), lowerPrefix)
// without allocating on ASCII inputs.
func hasFoldPrefix(s, lowerPrefix string) bool {
	if len(lowerPrefix) == 0 {
		return true
	}
	if len(s) < len(lowerPrefix) {
		for i := 0; i < len(s); i++ {
			if s[i] >= utf8.RuneSelf {
				return strings.HasPrefix(strings.ToLower(s), lowerPrefix)
			}
		}
		return false
	}
	for i := 0; i < len(lowerPrefix); i++ {
		b := s[i]
		p := lowerPrefix[i]
		if b >= utf8.RuneSelf || p >= utf8.RuneSelf {
			return strings.HasPrefix(strings.ToLower(s), lowerPrefix)
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != p {
			return false
		}
	}
	return true
}

// The list Select and Combobox open and SuggestList shows at a caret, its state machine and how it presents itself, with no look, as NSH's listbox.rs:
//
//   - listShown is the rows the items show for a query: a case-insensitive
//     substring of the titles, in their order, adjacent items of one Group
//     under a header, a section with no match dropped. What every query
//     needs of the items is made once per change of them (listIndex), and
//     a query holding the last one searches only its matches.
//   - listbox holds that in signals with the highlight, whose moves wake
//     the two rows they leave and reach.
//   - listbox.present lays it out in a dropdown: rows of a virtualized list
//     in the popup's scroll view, so the popup is as tall as its rows up to
//     the room it has. The app's RenderItem gets what an item is, never its
//     state: the row's Selected and Focused states are its classes.

const (
	// typeaheadReset is how long typeahead keeps what was typed.
	typeaheadReset = time.Second
	// listPage is the rows a page moves by before the list says how many
	// show.
	listPage = 10
	// listLit is how many signals the highlight is spread over: more than
	// the rows a popup shows.
	listLit = 32
	// listInView is the percent of a row that shows when it is in view.
	listInView = 99.5
	// listAnnounceDelay is how long typing pauses before screen readers
	// hear how many items match.
	listAnnounceDelay = 500 * time.Millisecond
)

// SelectItem is an item of a Select or a Combobox.
type SelectItem struct {
	Value, Title string
	Disabled     bool
	// Group is the section it is in: adjacent items of one group show
	// under one header.
	Group string
}

// SelectEntry is what RenderItem draws: what the item is, and its Index
// among the items.
type SelectEntry struct {
	Value, Title string
	Disabled     bool
	Group        string
	Index        int
}

// SelectGroup is what RenderGroup draws.
type SelectGroup struct{ Title string }

// listRowKind distinguishes pooled cell shapes in core.List so filtering or
// scrolling a grouped listbox does not tear down item cells for header rows.
type listRowKind uint8

const (
	listItemRow listRowKind = iota
	listHeaderRow
)

// listRow is a row of a list: the header of the section of items titled
// Title, the first of which is first, or item, which is -1 for a header.
type listRow struct {
	header bool
	title  string
	first  int
	item   int
}

// listIndex is what the list keeps of its items for every query.
type listIndex struct {
	items []SelectItem
	// folded are the titles in lower case (nil when built without filtering),
	// and section each item's section's first item (nil when no item has a Group).
	folded       []string
	section      []int
	groupCount   int
	hasDisabled  bool
	byValue      map[string]int
	hasDupValues bool
	itemKeys     []any
	headerKeys   map[int]any
}

func newListIndex(items []SelectItem) *listIndex {
	return buildListIndex(items, true)
}

func buildListIndex(items []SelectItem, fold bool) *listIndex {
	x := &listIndex{items: items}
	if len(items) == 0 {
		return x
	}
	needBytes := 0
	for i := range items {
		it := &items[i]
		if it.Disabled {
			x.hasDisabled = true
		}
		if it.Group != "" && (i == 0 || items[i-1].Group != it.Group) {
			x.groupCount++
		}
		if fold && len(it.Title) > 0 {
			hasUpper, nonASCII := false, false
			for j := 0; j < len(it.Title); j++ {
				b := it.Title[j]
				if b >= utf8.RuneSelf {
					nonASCII = true
					break
				}
				if b >= 'A' && b <= 'Z' {
					hasUpper = true
				}
			}
			if !nonASCII && hasUpper {
				needBytes += len(it.Title)
			}
		}
	}
	if x.groupCount > 0 {
		x.section = make([]int, len(items))
		start := 0
		for i := range items {
			if i > 0 && items[i-1].Group != items[i].Group {
				start = i
			}
			x.section[i] = start
		}
	}
	if fold {
		x.folded = make([]string, len(items))
		var sb strings.Builder
		if needBytes > 0 {
			sb.Grow(needBytes)
		}
		for i := range items {
			t := items[i].Title
			if len(t) == 0 {
				continue
			}
			hasUpper, nonASCII := false, false
			for j := 0; j < len(t); j++ {
				b := t[j]
				if b >= utf8.RuneSelf {
					nonASCII = true
					break
				}
				if b >= 'A' && b <= 'Z' {
					hasUpper = true
				}
			}
			switch {
			case nonASCII:
				x.folded[i] = strings.ToLower(t)
			case !hasUpper:
				x.folded[i] = t
			default:
				for j := 0; j < len(t); j++ {
					b := t[j]
					if b >= 'A' && b <= 'Z' {
						b += 'a' - 'A'
					}
					sb.WriteByte(b)
				}
			}
		}
		if needBytes > 0 {
			arena := sb.String()
			pos := 0
			for i := range items {
				if x.folded[i] == "" && len(items[i].Title) > 0 {
					n := len(items[i].Title)
					x.folded[i] = arena[pos : pos+n]
					pos += n
				}
			}
		}
	}
	return x
}

func (x *listIndex) ensureByValue() {
	if x.byValue != nil || len(x.items) == 0 {
		return
	}
	m := make(map[string]int, len(x.items))
	for i := range x.items {
		v := x.items[i].Value
		if _, exists := m[v]; !exists {
			m[v] = i
		} else {
			x.hasDupValues = true
		}
	}
	x.byValue = m
}

// findValue returns the first index whose Value equals v, or -1.
func (x *listIndex) findValue(v string) int {
	if len(x.items) <= 16 {
		for i := range x.items {
			if x.items[i].Value == v {
				return i
			}
		}
		return -1
	}
	x.ensureByValue()
	if i, ok := x.byValue[v]; ok {
		return i
	}
	return -1
}

// findEnabledValue returns the first enabled index whose Value equals v, or -1.
func (x *listIndex) findEnabledValue(v string) int {
	i := x.findValue(v)
	if i < 0 {
		return -1
	}
	if !x.items[i].Disabled {
		return i
	}
	if x.byValue != nil && !x.hasDupValues {
		return -1
	}
	for j := i + 1; j < len(x.items); j++ {
		if x.items[j].Value == v && !x.items[j].Disabled {
			return j
		}
	}
	return -1
}

// titleOf returns the first item's Title for Value v, or "".
func (x *listIndex) titleOf(v string) string {
	if i := x.findValue(v); i >= 0 {
		return x.items[i].Title
	}
	return ""
}

// selectedTitles returns the trigger's accessibility value for values using
// the cached value index, avoiding per-call O(N) scans and map builds.
func (x *listIndex) selectedTitles(values []string) core.AccessibilityValue {
	if len(values) == 0 {
		return core.AccessibilityValue{}
	}
	if len(values) == 1 {
		return core.AccessibilityValue{Text: x.titleOf(values[0])}
	}
	var sb strings.Builder
	first := true
	for _, v := range values {
		if i := x.findValue(v); i >= 0 {
			if !first {
				sb.WriteString(", ")
			}
			sb.WriteString(x.items[i].Title)
			first = false
		}
	}
	return core.AccessibilityValue{Text: sb.String()}
}

func (x *listIndex) itemKey(i int) any {
	if x.itemKeys == nil {
		x.itemKeys = make([]any, len(x.items))
	}
	if k := x.itemKeys[i]; k != nil {
		return k
	}
	k := any(x.items[i].Value)
	x.itemKeys[i] = k
	return k
}

func (x *listIndex) headerKey(title string, first int) any {
	if x.headerKeys == nil {
		x.headerKeys = make(map[int]any, max(x.groupCount, 1))
	}
	if k, ok := x.headerKeys[first]; ok {
		return k
	}
	k := any(listHeaderKey{title, first})
	x.headerKeys[first] = k
	return k
}

// matching are the items whose folded title holds query, among among
// when given: the matches of a query this one holds.
func (x *listIndex) matching(query string, among []int) []int {
	if among != nil {
		if query == "" {
			return slices.Clone(among)
		}
		out := make([]int, 0, len(among))
		folded := x.folded
		for _, i := range among {
			if strings.Contains(folded[i], query) {
				out = append(out, i)
			}
		}
		return out
	}
	if query == "" {
		out := make([]int, len(x.items))
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, 0, min(len(x.items), 64))
	folded := x.folded
	for i := range folded {
		if strings.Contains(folded[i], query) {
			out = append(out, i)
		}
	}
	return out
}

// rowItem is an item shown and its row.
type rowItem struct{ row, item int }

// listHeaderKey keeps a header's key whatever the query hides.
type listHeaderKey struct {
	title string
	first int
}

// listShown is the rows the items show for a query.
type listShown struct {
	rows []listRow
	// items are the items shown, in order, and enabled the enabled ones.
	items, enabled []rowItem
}

func newListShownAll(x *listIndex) *listShown {
	n := len(x.items)
	if n == 0 {
		return &listShown{}
	}
	if x.groupCount == 0 {
		rows := make([]listRow, n)
		items := make([]rowItem, n)
		if !x.hasDisabled {
			for i := range n {
				rows[i] = listRow{item: i}
				items[i] = rowItem{row: i, item: i}
			}
			return &listShown{rows: rows, items: items, enabled: items}
		}
		enabled := make([]rowItem, 0, n)
		for i := range n {
			rows[i] = listRow{item: i}
			at := rowItem{row: i, item: i}
			items[i] = at
			if !x.items[i].Disabled {
				enabled = append(enabled, at)
			}
		}
		return &listShown{rows: rows, items: items, enabled: enabled}
	}
	rows := make([]listRow, 0, n+x.groupCount)
	items := make([]rowItem, n)
	var enabled []rowItem
	if x.hasDisabled {
		enabled = make([]rowItem, 0, n)
	}
	section := -1
	for i := range n {
		item := &x.items[i]
		if start := x.section[i]; start != section {
			section = start
			if item.Group != "" {
				rows = append(rows, listRow{header: true, title: item.Group, first: start, item: -1})
			}
		}
		at := rowItem{len(rows), i}
		rows = append(rows, listRow{item: i})
		items[i] = at
		if x.hasDisabled && !item.Disabled {
			enabled = append(enabled, at)
		}
	}
	if !x.hasDisabled {
		enabled = items
	}
	return &listShown{rows: rows, items: items, enabled: enabled}
}

func newListShown(x *listIndex, matches []int) *listShown {
	n := len(matches)
	if n == 0 {
		return &listShown{}
	}
	if x.groupCount == 0 {
		rows := make([]listRow, n)
		items := make([]rowItem, n)
		if !x.hasDisabled {
			for k, i := range matches {
				rows[k] = listRow{item: i}
				items[k] = rowItem{row: k, item: i}
			}
			return &listShown{rows: rows, items: items, enabled: items}
		}
		enabled := make([]rowItem, 0, n)
		for k, i := range matches {
			rows[k] = listRow{item: i}
			at := rowItem{row: k, item: i}
			items[k] = at
			if !x.items[i].Disabled {
				enabled = append(enabled, at)
			}
		}
		return &listShown{rows: rows, items: items, enabled: enabled}
	}
	rows := make([]listRow, 0, n+min(n, x.groupCount))
	items := make([]rowItem, n)
	var enabled []rowItem
	if x.hasDisabled {
		enabled = make([]rowItem, 0, n)
	}
	section := -1
	for k, i := range matches {
		item := &x.items[i]
		if start := x.section[i]; start != section {
			section = start
			if item.Group != "" {
				rows = append(rows, listRow{header: true, title: item.Group, first: start, item: -1})
			}
		}
		at := rowItem{len(rows), i}
		rows = append(rows, listRow{item: i})
		items[k] = at
		if x.hasDisabled && !item.Disabled {
			enabled = append(enabled, at)
		}
	}
	if !x.hasDisabled {
		enabled = items
	}
	return &listShown{rows: rows, items: items, enabled: enabled}
}

func (s *listShown) keyAt(x *listIndex, row int) any {
	if row < 0 || row >= len(s.rows) {
		return row
	}
	r := s.rows[row]
	if r.header {
		return x.headerKey(r.title, r.first)
	}
	return x.itemKey(r.item)
}

// rowOf is item's row, -1 when it is not shown.
func (s *listShown) rowOf(item int) int {
	if item < 0 {
		return -1
	}
	if item < len(s.items) && s.items[item].item == item {
		return s.items[item].row
	}
	lo, hi := 0, len(s.items)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if s.items[mid].item < item {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(s.items) && s.items[lo].item == item {
		return s.items[lo].row
	}
	return -1
}

func (s *listShown) isEnabled(item int) bool {
	if item < 0 {
		return false
	}
	if item < len(s.enabled) && s.enabled[item].item == item {
		return true
	}
	lo, hi := 0, len(s.enabled)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if s.enabled[mid].item < item {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo < len(s.enabled) && s.enabled[lo].item == item
}

// step is where the highlight goes from item from by a move among the
// enabled items shown, -1 when none is.
func (s *listShown) step(from int, by listMove) int {
	return stepAmong(s.enabled, s.rowOf(from), by)
}

// follow is where the highlight goes when the items or the rows change: to
// value's item while it is shown and enabled, else to the first enabled
// item.
func (s *listShown) follow(items []SelectItem, value string) int {
	for _, e := range s.enabled {
		if items[e.item].Value == value {
			return e.item
		}
	}
	if len(s.enabled) > 0 {
		return s.enabled[0].item
	}
	return -1
}

func (s *listShown) followIndex(x *listIndex, value string) int {
	if i := x.findEnabledValue(value); i >= 0 && s.isEnabled(i) {
		return i
	}
	if x.byValue != nil && !x.hasDupValues {
		if len(s.enabled) > 0 {
			return s.enabled[0].item
		}
		return -1
	}
	return s.follow(x.items, value)
}

// listMove is a move of the highlight; PageDown and PageUp count n.
type listMove struct {
	kind moveKind
	n    int
}

type moveKind uint8

const (
	moveNext moveKind = iota
	movePrevious
	moveFirst
	moveLast
	movePageDown
	movePageUp
)

// stepAmong is where the highlight goes by among order, the enabled items
// shown, from the row at (-1: none, or a row of no enabled item: from its
// place). Select's and Command's lists share it.
func stepAmong(order []rowItem, at int, by listMove) int {
	last := len(order) - 1
	if last < 0 {
		return -1
	}
	before, on := 0, false
	if at >= 0 {
		lo, hi := 0, len(order)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if order[mid].row < at {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		before = lo
		on = before < len(order) && order[before].row == at
	}
	n := max(by.n, 1)
	var k int
	switch {
	case by.kind == moveFirst:
	case by.kind == moveLast:
		k = last
	case at < 0:
		if by.kind == movePrevious || by.kind == movePageUp {
			k = last
		}
	case by.kind == moveNext:
		k = before
		if on {
			k++
		}
		if k > last {
			k = 0
		}
	case by.kind == movePrevious:
		k = before - 1
		if k < 0 {
			k = last
		}
	case by.kind == movePageDown:
		// Off an item, the one before its place is one move back, so one
		// fewer is left to go (none before the first: before is 0).
		moves := n
		if !on {
			moves = n - 1
		}
		k = min(before+moves, last)
	default:
		k = max(before-n, 0)
	}
	return order[k].item
}

// findTyped is the enabled item of order typed jumps to from the row at:
// the first, going on from it and around, whose folded text starts with
// it. One character typed again moves on to the next starting with it, as
// native lists do; more keep the item while it still matches.
func findTyped(order []rowItem, at int, folded []string, typed string) int {
	if typed == "" || len(order) == 0 {
		return -1
	}
	prefix, repeated := repeatedRunePrefix(typed)
	start := 0
	if at >= 0 {
		lo, hi := 0, len(order)
		if repeated {
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if order[mid].row <= at {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
		} else {
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if order[mid].row < at {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
		}
		start = lo
	}
	for k := range order {
		if i := order[(start+k)%len(order)].item; strings.HasPrefix(folded[i], prefix) {
			return i
		}
	}
	return -1
}

// typeahead is what was typed less than a second apart.
type typeahead struct {
	typed string
	at    time.Time
}

// push adds r typed at at, and is what was typed since the last pause.
func (t *typeahead) push(r rune, at time.Time) string {
	if t.at.IsZero() || at.Sub(t.at) > typeaheadReset {
		t.typed = ""
	}
	t.at = at
	t.typed += string(unicode.ToLower(r))
	return t.typed
}

func (t *typeahead) clear() { *t = typeahead{} }

// listQuery says where the query comes from: the app's Controlled when it
// sets one, else the search field's, which each opening starts at Default.
type listQuery struct {
	controlled func() *string
	def        func() string
}

// listbox is the list's state.
type listbox struct {
	cx         *core.Scope
	items      func() []SelectItem
	searchable func() bool
	query      listQuery
	own        *core.Signal[string]
	index      *core.Memo[*listIndex]
	shown      *core.Memo[*listShown]
	// highlight is the highlighted item, -1 none, and lit the same as each
	// row reads it.
	highlight *core.Signal[int]
	lit       [listLit]*core.Signal[int]
	// highlighted is its value, which it follows when the items change.
	highlighted *string
	open        bool
	openedSig   *core.Signal[bool]
	// first and last are the rows in view whole, known once the list
	// said; placed once it said anything since it opened.
	first, last   int
	known, placed bool
	reveal        int
	list          *core.Ref
	listboxRef    *core.Ref
	rowRefs       map[int]*core.Ref
	rowRefsRev    *core.Signal[int]
	pointer       *core.Point
	ahead         typeahead
	// a11y is the item whose row takes the screen reader's focus.
	a11y *core.Signal[int]
	// announce has screen readers hear how many items match as the query
	// changes, and announced counts the changes.
	announce  bool
	announced int
	// noFilter skips built-in title filtering so the app supplies the shown items.
	noFilter bool
}

func newListbox(cx *core.Scope, items func() []SelectItem, searchable func() bool, query listQuery, noFilter bool) *listbox {
	lb := &listbox{cx: cx, items: items, searchable: searchable, query: query, own: core.NewSignal(cx, ""),
		highlight: core.NewSignal(cx, -1), openedSig: core.NewSignal(cx, false), reveal: -1,
		list: new(core.Ref), listboxRef: new(core.Ref), rowRefs: make(map[int]*core.Ref), rowRefsRev: core.NewSignal(cx, 0),
		a11y: core.NewSignal(cx, -1), noFilter: noFilter}
	for i := range lb.lit {
		lb.lit[i] = core.NewSignal(cx, -1)
	}
	lb.index = core.NewMemoFunc(cx, func() *listIndex { return buildListIndex(items(), !lb.noFilter) }, func(a, b *listIndex) bool { return a == b })
	var lastIndex *listIndex
	var lastQuery string
	var lastMatches []int
	lb.shown = core.NewMemoFunc(cx, func() *listShown {
		x := lb.index.Get()
		if lb.noFilter {
			lastIndex, lastQuery, lastMatches = x, "", nil
			return newListShownAll(x)
		}
		q := strings.ToLower(lb.queryNow())
		if q == "" {
			lastIndex, lastQuery, lastMatches = x, "", nil
			return newListShownAll(x)
		}
		var among []int
		if x == lastIndex && lastQuery != "" && strings.Contains(q, lastQuery) {
			among = lastMatches
		}
		matches := x.matching(q, among)
		lastIndex, lastQuery, lastMatches = x, q, matches
		return newListShown(x, matches)
	}, func(a, b *listShown) bool { return a == b })
	// Other items or rows: the highlight follows its value while it is shown
	// and enabled, else goes to the first enabled item. With no highlight it
	// stays none (a press opened the list, the pointer left its row), unless
	// no item was enabled before: items that come to a list with none (a
	// query that matched nothing until the app's search answered) highlight
	// the first.
	wasEmpty := false
	seen := false
	cx.Effect(func() {
		s, x := lb.shown.Get(), lb.index.Get()
		cx.Untrack(func() {
			empty := len(s.enabled) == 0
			was := seen && wasEmpty
			seen, wasEmpty = true, empty
			if lb.highlighted == nil && !was {
				return
			}
			var next int
			if lb.highlighted == nil {
				next = s.step(-1, listMove{kind: moveFirst})
			} else {
				next = lb.highlight.GetUntracked()
				if !s.isEnabled(next) || x.items[next].Value != *lb.highlighted {
					next = s.followIndex(x, *lb.highlighted)
				}
			}
			if next != lb.highlight.GetUntracked() {
				lb.setHighlight(next, false)
			}
		})
	})
	// The app's query changed while open: as a typed one, the first match.
	if query.controlled != nil {
		var last *string
		cx.Effect(func() {
			now := query.controlled()
			same := now == last || now != nil && last != nil && *now == *last
			last = now
			if !same && now != nil && lb.open {
				cx.Untrack(lb.highlightFirst)
				cx.Untrack(lb.announceMatches)
			}
		})
	}
	return lb
}

// queryNow is the query, tracked: what the field shows and the rows match.
func (lb *listbox) queryNow() string {
	if lb.query.controlled != nil {
		if q := lb.query.controlled(); q != nil {
			return *q
		}
	}
	return lb.own.Get()
}

func (lb *listbox) defaultQuery() string {
	if lb.query.def != nil {
		return core.Untracked(lb.cx, lb.query.def)
	}
	return ""
}

// setHighlight highlights item; by a key it is revealed and screen readers
// hear of it.
func (lb *listbox) setHighlight(item int, keyboard bool) {
	lb.highlighted = nil
	x := lb.index.GetUntracked()
	if item >= 0 && item < len(x.items) {
		lb.highlighted = &x.items[item].Value
	}
	if was := lb.highlight.GetUntracked(); was != item {
		lb.cx.Batch(func() {
			if was >= 0 {
				lb.lit[was%listLit].Set(-1)
			}
			if item >= 0 {
				lb.lit[item%listLit].Set(item)
			}
			lb.highlight.Set(item)
		})
	}
	if keyboard && item >= 0 {
		lb.revealItem(item)
		lb.tellScreenReader(item)
	}
}

// isHighlighted reports it, tracked: a move wakes only its two rows.
func (lb *listbox) isHighlighted(item int) bool { return lb.lit[item%listLit].Get() == item }

// moveBy moves the highlight by a key.
func (lb *listbox) moveBy(by listMove) {
	if next := lb.shown.GetUntracked().step(lb.highlight.GetUntracked(), by); next >= 0 {
		lb.setHighlight(next, true)
	}
}

// typed is the enabled item a key r jumps to from item from.
func (lb *listbox) typed(r rune, from int) int {
	s := lb.shown.GetUntracked()
	return findTyped(s.enabled, s.rowOf(from), lb.index.GetUntracked().folded, lb.ahead.push(r, lb.cx.Now()))
}

// page is how many rows a page is: those in view.
func (lb *listbox) page() int {
	if !lb.known {
		return listPage
	}
	return max(lb.last+1-lb.first, 1)
}

func (lb *listbox) registerRow(item int, ref *core.Ref) {
	if item < 0 || ref == nil {
		return
	}
	lb.rowRefs[item] = ref
	if lb.highlight.GetUntracked() == item {
		lb.rowRefsRev.Set(lb.rowRefsRev.GetUntracked() + 1)
	}
}

func (lb *listbox) unregisterRow(item int, ref *core.Ref) {
	if item < 0 || lb.rowRefs[item] != ref {
		return
	}
	delete(lb.rowRefs, item)
	if lb.highlight.GetUntracked() == item {
		lb.rowRefsRev.Set(lb.rowRefsRev.GetUntracked() + 1)
	}
}

// activeDescendant returns the mounted option ref for the highlighted item, or
// nil when the list is closed, nothing is highlighted, or the row is not mounted.
func (lb *listbox) activeDescendant() *core.Ref {
	if !lb.openedSig.Get() {
		return nil
	}
	i := lb.highlight.Get()
	if i < 0 {
		return nil
	}
	lb.rowRefsRev.Get()
	return lb.rowRefs[i]
}

// opened starts the query, the pointer and typeahead again and highlights
// the item initial picks.
func (lb *listbox) opened(initial func(s *listShown, items []SelectItem) int) {
	lb.open, lb.pointer, lb.known, lb.placed, lb.reveal = true, nil, false, false, -1
	lb.ahead.clear()
	lb.cx.Batch(func() {
		lb.own.Set(lb.defaultQuery())
		lb.openedSig.Set(true)
		lb.a11y.Set(-1)
		lb.setHighlight(initial(lb.shown.GetUntracked(), lb.index.GetUntracked().items), true)
	})
}

// closed leaves the query at its default.
func (lb *listbox) closed() {
	lb.open = false
	lb.ahead.clear()
	lb.cx.Batch(func() {
		lb.openedSig.Set(false)
		lb.own.Set(lb.defaultQuery())
		lb.a11y.Set(-1)
	})
}

// edited is the user typing query in the search field: while the app sets
// no query it is the field's, and the first match is highlighted.
func (lb *listbox) edited(query string) {
	if lb.query.controlled != nil && lb.query.controlled() != nil {
		return
	}
	lb.own.Set(query)
	lb.highlightFirst()
	lb.announceMatches()
}

// announceMatches has screen readers hear how many items match the query,
// once typing pauses.
func (lb *listbox) announceMatches() {
	if !lb.announce || !core.Untracked(lb.cx, lb.cx.Env().ScreenReader) {
		return
	}
	lb.announced++
	at := lb.announced
	lb.cx.AfterFunc(listAnnounceDelay, func() {
		if at == lb.announced && lb.open {
			lb.cx.Announce(locales.ListResults(lb.cx, len(lb.shown.GetUntracked().items)))
		}
	})
}

func (lb *listbox) highlightFirst() {
	lb.setHighlight(lb.shown.GetUntracked().step(-1, listMove{kind: moveFirst}), true)
}

// revealItem brings item into view when it is not wholly there.
func (lb *listbox) revealItem(item int) {
	row := lb.shown.GetUntracked().rowOf(item)
	if row < 0 {
		return
	}
	if !lb.placed {
		// The list may not be placed yet: again once it shows rows.
		lb.reveal = row
	}
	lb.scrollTo(row)
}

// scrollTo scrolls the least that shows row whole, or its start when it
// is taller than the list, with its section's header when it is the
// first of its section.
func (lb *listbox) scrollTo(row int) {
	if lb.known && row >= lb.first && row <= lb.last {
		return
	}
	if rows := lb.shown.GetUntracked().rows; row > 0 && rows[row-1].header {
		lb.list.RevealIndex(row-1, false)
	}
	lb.list.RevealIndex(row, false)
}

// viewable hears which rows are in view.
func (lb *listbox) viewable(v core.ViewableItems) {
	lb.placed = true
	if lb.known = len(v.Viewable) > 0; lb.known {
		lb.first, lb.last = v.Viewable[0].Index, v.Viewable[len(v.Viewable)-1].Index
	}
	if r := lb.reveal; r >= 0 {
		lb.reveal = -1
		lb.scrollTo(r)
	}
}

// tellScreenReader moves its focus to item's row or, while a search field
// edits, announces the title, so the field keeps the focus.
func (lb *listbox) tellScreenReader(item int) {
	if !core.Untracked(lb.cx, lb.cx.Env().ScreenReader) {
		return
	}
	if core.Untracked(lb.cx, lb.searchable) {
		lb.cx.Announce(lb.index.GetUntracked().items[item].Title)
		return
	}
	lb.a11y.Set(item)
}

// hovered is the pointer moving over item's row, to at: it is highlighted
// unless the pointer is where it was, a row scrolled under a still pointer.
func (lb *listbox) hovered(item int, at core.Point) {
	if lb.pointer != nil && *lb.pointer == at {
		return
	}
	lb.pointer = &at
	items := lb.index.GetUntracked().items
	if item < len(items) && !items[item].Disabled && lb.highlight.GetUntracked() != item {
		lb.setHighlight(item, false)
	}
}

// typeAhead jumps the highlight to the item r, with what was typed before
// it, leads to.
func (lb *listbox) typeAhead(r rune) {
	if item := lb.typed(r, lb.highlight.GetUntracked()); item >= 0 {
		lb.setHighlight(item, true)
	}
}

// keys binds the keys of the open list while open holds: Up and Down move
// the highlight around the ends, Home and End to the first and last, Page
// Up and Down by a page, Return chooses and, without a search field, Space.
// With a search field they fire while it edits, Home and End staying its.
func (lb *listbox) keys(open func() bool, choose func(int)) core.Node {
	return core.Show{When: open, Then: func(*core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			searchable := lb.searchable()
			when := core.KeyNotEditing
			if searchable {
				when = core.KeyAlways
			}
			bind := func(key string, when core.KeyWhen, repeat bool, f func()) {
				cx.OnKeyWith(key, core.KeyOptions{When: when, Repeat: repeat}, f)
			}
			move := func(key string, when core.KeyWhen, by func() listMove) {
				bind(key, when, true, func() { lb.moveBy(by()) })
			}
			fixed := func(kind moveKind) func() listMove { return func() listMove { return listMove{kind: kind} } }
			move("up", when, fixed(movePrevious))
			move("down", when, fixed(moveNext))
			move("home", core.KeyNotEditing, fixed(moveFirst))
			move("end", core.KeyNotEditing, fixed(moveLast))
			move("pageup", when, func() listMove { return listMove{movePageUp, lb.page()} })
			move("pagedown", when, func() listMove { return listMove{movePageDown, lb.page()} })
			accept := func() {
				if item := lb.highlight.GetUntracked(); item >= 0 {
					choose(item)
				}
			}
			bind("enter", when, false, accept)
			if !searchable {
				bind("space", core.KeyNotEditing, false, accept)
			}
			return nil
		})
	}}
}

const typeaheadChars = "abcdefghijklmnopqrstuvwxyz0123456789"

// typeaheadKeys binds the keys typeahead takes, letters and digits, while
// active holds and no text input edits, to typed with the character.
func typeaheadKeys(active func() bool, typed func(rune)) core.Node {
	return core.Show{When: active, Then: func(cx *core.Scope) core.Node {
		for i := range len(typeaheadChars) {
			r := rune(typeaheadChars[i])
			cx.OnKeyWith(typeaheadChars[i:i+1], core.KeyOptions{When: core.KeyNotEditing}, func() { typed(r) })
		}
		return nil
	}}
}

// listSearch are the search field's parts.
type listSearch struct {
	class, placeholder, label  string
	placeholderFunc, labelFunc func() string
	style                      core.Style
	// field draws the input, the input itself when nil.
	field func(core.Input) core.Node
}

// listFooter is the part below the rows.
type listFooter struct {
	content core.Node
	class   string
	style   core.Style
}

// listParts are what the list takes of its component.
type listParts struct {
	frame       dropdownFrame
	list, item  part
	group       part
	search      *listSearch
	footer      *listFooter
	cover       *dropdownCover
	renderItem  func(SelectEntry) core.Node
	renderGroup func(SelectGroup) core.Node
	empty       core.Node
	// listLabel names the rows' list for screen readers, and keyboardTaps is what a tap on them does to the software keyboard.
	listLabel     string
	listLabelFunc func() string
	keyboardTaps  core.KeyboardTaps
	// loading marks the listbox busy and hides empty while a search runs.
	loading func() bool
}

// listHooks are what the list asks of its component.
type listHooks struct {
	open     func() bool
	selected func(value string) bool
	choose   func(item int)
	// press takes the place of choose for a row the pointer presses, when set.
	press func(item int, e core.PressEvent)
	// queryChanged hears the user typing in the search field.
	queryChanged func(string)
	dismiss      func(Reason)
	shown        func(bool)
}

// present is the list while it is open.
func (lb *listbox) present(cx *core.Scope, anchor, panel *core.Ref, width *core.Signal[core.Points], onContent, fit bool, p listParts, h listHooks) core.Node {
	return dropdown{anchor: anchor, panel: panel, onContent: onContent, width: width, fit: fit, cover: p.cover, frame: p.frame, open: h.open, dismiss: h.dismiss, shown: h.shown,
		content: func(onSheet bool) []core.Node { return lb.content(onSheet, fit, p, h) }}.node(cx)
}

func (lb *listbox) content(onSheet, fit bool, p listParts, h listHooks) []core.Node {
	var nodes []core.Node
	if f := p.search; f != nil {
		nodes = append(nodes, core.Show{When: lb.searchable, Then: func(*core.Scope) core.Node {
			return drawnField(f.field, core.Input{Value: lb.queryNow, Placeholder: f.placeholder, PlaceholderFunc: f.placeholderFunc, Label: f.label, LabelFunc: f.labelFunc, Class: f.class, Style: f.style,
				ActiveDescendantFunc: lb.activeDescendant, Controls: []*core.Ref{lb.listboxRef},
				// Desktops type into it at once; a touch screen's keyboard
				// comes when the user asks.
				AutoFocus: !onSheet,
				OnChange: func(text string) {
					lb.edited(text)
					if h.queryChanged != nil {
						h.queryChanged(text)
					}
				}})
		}})
	}
	rows := core.List{Ref: lb.list, Viewport: core.ListViewportParent, EstimatedSize: 32, FitCross: fit && !onSheet,
		Count: func() int { return len(lb.shown.Get().rows) },
		Key: func(i int) any {
			return lb.shown.GetUntracked().keyAt(lb.index.GetUntracked(), i)
		},
		RowType: func(i int) any {
			if rows := lb.shown.GetUntracked().rows; i >= 0 && i < len(rows) && rows[i].header {
				return listHeaderRow
			}
			return listItemRow
		},
		Row:                   func(cx *core.Scope, r core.ListRow) core.Node { return lb.row(cx, r, p, h) },
		ViewabilityConfig:     core.ViewabilityConfig{ItemVisiblePercentThreshold: listInView},
		OnViewableItemsChange: lb.viewable}
	listStyle := core.Style{FlexShrink: core.Shrink(1), MinHeight: core.Pt(0)}.Merge(p.list.Style)
	nodes = append(nodes, core.Scroll{Ref: lb.listboxRef, Role: core.RoleListbox, Label: p.listLabel, LabelFunc: p.listLabelFunc, Busy: p.loading, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: p.keyboardTaps},
		Class: p.list.Class, Style: listStyle, StyleFunc: p.list.Fn, Children: []core.Node{rows}})
	if p.empty != nil {
		nodes = append(nodes, core.Show{When: func() bool { return len(lb.shown.Get().rows) == 0 && !is(p.loading) },
			Then: func(*core.Scope) core.Node { return p.empty }})
	}
	if f := p.footer; f != nil && f.content != nil {
		nodes = append(nodes, core.View{Class: f.class, Style: f.style, Children: []core.Node{f.content}})
	}
	return nodes
}

// row is the row at r: a section's header or an item, pooled by RowType so
// filtering or scrolling a grouped list reuses each shape without rebuilding.
func (lb *listbox) row(cx *core.Scope, r core.ListRow, p listParts, h listHooks) core.Node {
	if r.Type() == listHeaderRow {
		entry := core.NewMemo(cx, func() listRow {
			if rows := lb.shown.Get().rows; r.Index() >= 0 && r.Index() < len(rows) && rows[r.Index()].header {
				return rows[r.Index()]
			}
			return listRow{item: -1}
		})
		return lb.headerRow(entry, p)
	}
	entry := core.NewMemo(cx, func() listRow {
		if rows := lb.shown.Get().rows; r.Index() >= 0 && r.Index() < len(rows) && !rows[r.Index()].header {
			return rows[r.Index()]
		}
		return listRow{item: -1}
	})
	return lb.itemRow(cx, entry, p, h)
}

func (lb *listbox) headerRow(entry *core.Memo[listRow], p listParts) core.Node {
	content := core.Node(core.Text{ContentFunc: func() string { return entry.Get().title }})
	if p.renderGroup != nil {
		content = core.Dynamic(func(*core.Scope) core.Node {
			e := entry.Get()
			if !e.header {
				return nil
			}
			return p.renderGroup(SelectGroup{Title: e.title})
		})
	}
	return core.View{Role: core.RoleHeader, NoFocus: true, Class: p.group.Class, Style: p.group.Style, StyleFunc: p.group.Fn,
		Children: []core.Node{content}}
}

func (lb *listbox) itemRow(cx *core.Scope, row *core.Memo[listRow], p listParts, h listHooks) core.Node {
	index := func() int { return row.Get().item }
	item := core.NewMemo(cx, func() SelectEntry {
		i := index()
		if items := lb.index.Get().items; i >= 0 && i < len(items) {
			it := items[i]
			return SelectEntry{Value: it.Value, Title: it.Title, Disabled: it.Disabled, Group: it.Group, Index: i}
		}
		return SelectEntry{Index: -1}
	})
	disabled := func() bool { return item.Get().Disabled }
	highlighted := core.NewMemo(cx, func() bool { i := index(); return i >= 0 && lb.isHighlighted(i) })
	selected := core.NewMemo(cx, func() bool { e := item.Get(); return e.Index >= 0 && h.selected(e.Value) })
	me := new(core.Ref)
	regItem := -1
	var regKey string
	var regHasKey bool
	cx.Effect(func() {
		x := lb.index.Get()
		i := index()
		var key string
		var hasKey bool
		if i >= 0 && i < len(x.items) {
			key = x.items[i].Value
			hasKey = true
		}
		cx.Untrack(func() {
			if regItem != i || regHasKey != hasKey || regKey != key {
				lb.unregisterRow(regItem, me)
				regItem, regKey, regHasKey = i, key, hasKey
				if i >= 0 {
					lb.registerRow(i, me)
				}
			}
		})
	})
	cx.Cleanup(func() { lb.unregisterRow(regItem, me) })
	cx.Effect(func() {
		if a := lb.a11y.Get(); a >= 0 && a == index() {
			cx.Untrack(func() {
				me.SetAccessibilityFocus()
				lb.a11y.Set(-1)
			})
		}
	})
	desktop := core.Untracked(cx, cx.Env().Desktop)
	downed := false
	choose := func(press core.PressEvent) {
		if !core.Untracked(cx, h.open) {
			return
		}
		if e := item.GetUntracked(); e.Index >= 0 && !e.Disabled {
			if h.press != nil {
				h.press(e.Index, press)
				return
			}
			h.choose(e.Index)
		}
	}
	content := core.Node(core.Text{ContentFunc: func() string { return item.Get().Title }})
	if renderItem := p.renderItem; renderItem != nil {
		content = core.Dynamic(func(*core.Scope) core.Node {
			e := item.Get()
			if e.Index < 0 {
				return nil
			}
			return renderItem(e)
		})
	}
	children := []core.Node{content}
	if c := p.cover; c != nil {
		children = append(children, core.Show{When: selected.Get, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				NoFocus: true, PointerEvents: core.PointerEventsNone, Ref: c.view,
				OnLayout: func(core.Bounds) { c.shown.Set(true) }}
		}})
	}
	return core.View{Ref: me, Role: core.RoleOption, NoFocus: true, Disabled: disabled, Selected: selected.Get,
		LabelFunc:  func() string { return item.Get().Title },
		PartStates: func() core.PartStates { return core.PartStates{Focused: highlighted.Get()} },
		Class:      p.item.Class, Style: p.item.Style, StyleFunc: p.item.Fn,
		// The pointer highlights a row, as long as no button is down.
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				if i := row.GetUntracked().item; i >= 0 {
					lb.hovered(i, e.PagePosition)
				}
			}
		},
		// Desktops choose as the button goes down, so a search field keeps
		// the keyboard focus; the press that ends it chooses nothing more.
		OnPressDown: func(e core.PressEvent) {
			if desktop {
				downed = true
				choose(e)
			}
		},
		OnPress: func(e core.PressEvent) {
			if !downed {
				choose(e)
			}
			downed = false
		},
		Children: children}
}

// drawnField is in as field draws it, itself when field is nil.
func drawnField(field func(core.Input) core.Node, in core.Input) core.Node {
	if field != nil {
		return field(in)
	}
	return in
}

// selectedTitles is a trigger's value: the titles of values' items in
// values' order, joined by ", "; none while no item is.
func selectedTitles(items []SelectItem, values []string) core.AccessibilityValue {
	if len(values) == 0 {
		return core.AccessibilityValue{}
	}
	if len(values) == 1 {
		v := values[0]
		if i := slices.IndexFunc(items, func(it SelectItem) bool { return it.Value == v }); i >= 0 {
			return core.AccessibilityValue{Text: items[i].Title}
		}
		return core.AccessibilityValue{}
	}
	byValue := make(map[string]string, len(items))
	for _, it := range items {
		if _, exists := byValue[it.Value]; !exists {
			byValue[it.Value] = it.Title
		}
	}
	titles := make([]string, 0, len(values))
	for _, v := range values {
		if title, ok := byValue[v]; ok {
			titles = append(titles, title)
		}
	}
	return core.AccessibilityValue{Text: strings.Join(titles, ", ")}
}
