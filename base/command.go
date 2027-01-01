package base

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// CommandItem is a command of a Command.
type CommandItem struct {
	ID, Label string
	// Description says more of it, for the app's row to draw and a screen reader to read after the Label. Queries do not match it.
	Description string
	// Keywords are found as its Label is, without showing.
	Keywords []string
	// Group is the section it is in: the items of one group show together
	// under one header, wherever they are among the items.
	Group string
	// Shortcut shows as what it is pressed with: "mod+n", and is the row's KeyShortcuts for assistive technology. The app binds it.
	Shortcut string
	// Icon is the glyph for the app's row to draw, and Leading content to
	// draw in its place. Trailing is content for the row's end. Queries
	// match none of them.
	Icon              *core.SVG
	Leading, Trailing core.Node
	Disabled, Checked bool
}

// CommandEntry is what RenderItem draws: what the item is, with its
// shortcut as this platform shows it.
type CommandEntry struct {
	ID, Label         string
	Description       string
	Keywords          []string
	Group             string
	Shortcut          string
	ShortcutLabel     string
	Icon              *core.SVG
	Leading, Trailing core.Node
	Disabled, Checked bool
}

// CommandGroup is what RenderGroup draws.
type CommandGroup struct{ Heading string }

// CommandRow is the item a cell of a Command shows, as signals.
type CommandRow struct {
	Row core.ListRow
	// Entry is what the item is, with its shortcut as this platform shows it.
	Entry func() CommandEntry
}

// CommandRef is a Command's ref.
type CommandRef struct {
	focus     func()
	highlight func(id string) bool
	count     func() int
}

// Focus puts the keyboard on the search field, or the command without one.
func (r *CommandRef) Focus() {
	if r.focus != nil {
		r.focus()
	}
}

// Highlight highlights the item of id, reporting whether it is shown and
// enabled.
func (r *CommandRef) Highlight(id string) bool { return r.highlight != nil && r.highlight(id) }

// MatchedCount is how many items show.
func (r *CommandRef) MatchedCount() int {
	if r.count == nil {
		return 0
	}
	return r.count()
}

// Command is a command palette: a search field over the app's commands
// matched natively by FilterCommands, or the app's Filter, in a virtualized
// list under their sections' headers, a section showing where its best
// match ranks. The first enabled match is highlighted while
// the field keeps the keyboard focus, so Up, Down, Page Up and Down move
// it, Return chooses and Escape clears the query, then reports OnCancel, or
// without one goes on to what is around it, such as a dialog.
// Without a search field, Home, End, Space and letters by typeahead work
// too. The rows' Focused and Checked styles are the app's: it has no look.
type Command struct {
	Items func() []CommandItem
	// Query makes the query the app's, nil for the field's own, from
	// DefaultQuery.
	Query        func() *string
	DefaultQuery string
	// NoSearch shows no field, and every item.
	NoSearch bool
	// NoFilter leaves the items to the app, as a search it answers itself.
	NoFilter bool
	// Filter replaces FilterCommands for a search of the items at hand: it
	// gets them and the query, and must not change them.
	Filter      func(items []CommandItem, query string) []CommandItem
	Placeholder string
	// PlaceholderFunc replaces Placeholder and may change.
	PlaceholderFunc func() string
	AutoFocus       bool
	// ExpandOnSearch shows no rows, nor Empty, Pending or the error, until
	// the query holds more than spaces, and ExpandedClass and ExpandedStyle
	// join the command's from then on, for a height the rows fill.
	ExpandOnSearch bool
	ExpandedClass  string
	ExpandedStyle  core.Style
	// Loading says a search is under way: the list is busy and Empty waits.
	Loading func() bool
	// Pending takes the rows' place while Loading, and nothing can be
	// chosen. Without it the rows stay as they were.
	Pending core.Node
	// Error says why there are no rows, empty while there is nothing to
	// say: they go and nothing can be chosen, and RenderError draws it.
	Error       func() string
	RenderError func(message string) core.Node
	// InputSource and KeepInputSource are the search field's, as
	// core.Input's: "com.apple.keylayout.ABC" selects Latin commands on
	// macOS each time the field takes the focus.
	InputSource     string
	KeepInputSource bool
	// NoSeparator leaves the separators between sections out.
	NoSeparator bool
	// SearchLabel names the field for assistive technology, over Label.
	// SearchLabelFunc replaces SearchLabel and may change.
	SearchLabel     string
	SearchLabelFunc func() string
	Ref             *CommandRef

	Class          string
	Style          core.Style
	StyleFunc      func() core.Style
	SearchBarClass string
	SearchBarStyle core.Style
	// SearchBarStyleFunc is the bar's style following what it reads.
	SearchBarStyleFunc func() core.Style
	SearchClass        string
	SearchStyle        core.Style
	// SearchField draws the search field, as a styled form does.
	SearchField func(core.Input) core.Node
	ListClass   string
	ListStyle   core.Style
	ItemClass   string
	ItemStyle   core.Style
	// ItemStyleFunc is each row's style following what it reads, and so
	// are GroupStyleFunc and SeparatorStyleFunc.
	ItemStyleFunc      func() core.Style
	GroupClass         string
	GroupStyle         core.Style
	GroupStyleFunc     func() core.Style
	SeparatorClass     string
	SeparatorStyle     core.Style
	SeparatorStyleFunc func() core.Style

	Header, Footer, Empty      core.Node
	SearchPrefix, SearchSuffix core.Node
	// RenderItem draws an item's row, for the rows in view; Row does with
	// what the row follows, so its views stay as the cell shows other
	// items.
	RenderItem  func(CommandEntry) core.Node
	Row         func(cx *core.Scope, row CommandRow) core.Node
	RenderGroup func(CommandGroup) core.Node

	OnSelect          func(id string)
	OnHighlightChange func(highlighted *string)
	OnQueryChange     func(query string)
	OnCancel          func()
	Label             string
	LabelFunc         func() string
	TestID            string
	// OnLayout, OnFocusIn, OnFocusOut and Tooltip are its view's, as a core.View's.
	OnLayout              func(core.Bounds)
	OnFocusIn, OnFocusOut func()
	Tooltip               core.Node
}

// FilterCommands is the items the query's words all match, ignoring case,
// without changing items: exact labels first, then labels they start,
// labels holding them and last keywords holding them, ties in the items'
// order. No words match every item.
func FilterCommands(items []CommandItem, query string) []CommandItem {
	x := newCommandIndex(items)
	matches := x.matching(strings.ToLower(query), nil)
	out := make([]CommandItem, len(matches))
	for i, m := range matches {
		out[i] = items[m]
	}
	return out
}

type commandMatch struct{ item, score int }

// commandIndex is what the palette keeps of its items for every query.
type commandIndex struct {
	items []CommandItem
	// folded is what queries match, its first labels[i] bytes the label,
	// section each item's dense group index into groupFirst, groupFirst each
	// group's first item index, and ids each ID's first item.
	folded     []string
	labels     []int
	section    []int32
	groupFirst []int
	ids        map[string]int
	// idKeys, headerKeys and sepKeys cache boxed List.Key values lazily on
	// first newCommandShown call so keystrokes do not re-box item IDs or
	// section keys into interfaces.
	idKeys     []any
	headerKeys []any
	sepKeys    []any
	// all caches [0, 1, ..., len(items)-1] lazily for empty queries.
	all []int
	// matchesBuf double-buffers matching() results so Command.Render can pass
	// the previous matches slice back as among without aliasing the new output.
	matchesBuf   [2][]int
	matchesSlot  int
	matchScratch []commandMatch
	// pickedBuf reuses the index buffer for custom Filter results.
	pickedBuf []int
	// shownBuf double-buffers commandShown snapshots so repeated keystrokes
	// reuse the 5 backing slices while preserving distinct *commandShown
	// pointers for reactive memo invalidation and previous-snapshot safety.
	shownBuf  [2]commandShown
	shownSlot int
}

func newCommandIndex(items []CommandItem) *commandIndex {
	x := &commandIndex{
		items: items,
	}
	if len(items) == 0 {
		return x
	}
	x.section = make([]int32, len(items))
	const linearGroupCap = 8
	var groups map[string]int32
	var lastGroup string
	var lastG int32
	for i := range items {
		group := items[i].Group
		if i > 0 && group == lastGroup {
			x.section[i] = lastG
			continue
		}
		var g int32
		found := false
		if groups != nil {
			g, found = groups[group]
		} else {
			for j, start := range x.groupFirst {
				if items[start].Group == group {
					g = int32(j)
					found = true
					break
				}
			}
		}
		if !found {
			g = int32(len(x.groupFirst))
			x.groupFirst = append(x.groupFirst, i)
			if groups != nil {
				groups[group] = g
			} else if len(x.groupFirst) > linearGroupCap {
				groups = make(map[string]int32, linearGroupCap*2)
				for j, start := range x.groupFirst {
					groups[items[start].Group] = int32(j)
				}
			}
		}
		lastGroup, lastG = group, g
		x.section[i] = g
	}
	return x
}

func (x *commandIndex) lookupID(id string) (int, bool) {
	if x.ids == nil && len(x.items) > 0 {
		x.ids = make(map[string]int, len(x.items))
		for i := range x.items {
			if _, ok := x.ids[x.items[i].ID]; !ok {
				x.ids[x.items[i].ID] = i
			}
		}
	}
	i, ok := x.ids[id]
	return i, ok
}

const commandIndexCacheSize = 4

// commandIndexCache retains a small MRU set of recent commandIndex instances
// keyed by immutable snapshots of their items, so alternating between item
// lists (e.g. empty-query triage vs. full command list) reuses the built
// index, folded strings, and boxed keys without returning stale entries if
// the caller mutates a slice in place.
type commandIndexCache struct {
	entries [commandIndexCacheSize]*commandIndex
	n       int
}

func (c *commandIndexCache) get(items []CommandItem) *commandIndex {
	for i := range c.n {
		x := c.entries[i]
		if sameCommandItems(x.items, items) {
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = x
			}
			return x
		}
	}
	x := newCommandIndex(cloneCommandItems(items))
	if c.n < len(c.entries) {
		copy(c.entries[1:c.n+1], c.entries[0:c.n])
		c.n++
	} else {
		copy(c.entries[1:], c.entries[0:len(c.entries)-1])
	}
	c.entries[0] = x
	return x
}

func cloneCommandItems(items []CommandItem) []CommandItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]CommandItem, len(items))
	copy(out, items)
	totalKW := 0
	for i := range items {
		totalKW += len(items[i].Keywords)
	}
	if totalKW > 0 {
		kw := make([]string, totalKW)
		off := 0
		for i := range out {
			if n := len(out[i].Keywords); n > 0 {
				copy(kw[off:off+n], out[i].Keywords)
				out[i].Keywords = kw[off : off+n : off+n]
				off += n
			}
		}
	}
	return out
}

func sameCommandItems(a, b []CommandItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ai, bi := &a[i], &b[i]
		if ai.ID != bi.ID ||
			ai.Label != bi.Label ||
			ai.Description != bi.Description ||
			ai.Group != bi.Group ||
			ai.Shortcut != bi.Shortcut ||
			ai.Icon != bi.Icon ||
			ai.Disabled != bi.Disabled ||
			ai.Checked != bi.Checked ||
			!slices.Equal(ai.Keywords, bi.Keywords) ||
			!sameCommandNode(ai.Leading, bi.Leading) ||
			!sameCommandNode(ai.Trailing, bi.Trailing) {
			return false
		}
	}
	return true
}

func sameCommandNode(a, b core.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	return sameReflectValue(reflect.ValueOf(a), reflect.ValueOf(b), 0)
}

func sameReflectValue(a, b reflect.Value, depth int) bool {
	if depth > 16 {
		return false
	}
	if !a.IsValid() || !b.IsValid() {
		return a.IsValid() == b.IsValid()
	}
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.Float32, reflect.Float64:
		return math.Float64bits(a.Float()) == math.Float64bits(b.Float())
	case reflect.Complex64, reflect.Complex128:
		ca, cb := a.Complex(), b.Complex()
		return math.Float64bits(real(ca)) == math.Float64bits(real(cb)) &&
			math.Float64bits(imag(ca)) == math.Float64bits(imag(cb))
	case reflect.String:
		return a.String() == b.String()
	case reflect.Pointer, reflect.Chan, reflect.Map, reflect.Func, reflect.UnsafePointer:
		return a.Pointer() == b.Pointer()
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return sameReflectValue(a.Elem(), b.Elem(), depth+1)
	case reflect.Slice:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !sameReflectValue(a.Index(i), b.Index(i), depth+1) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := range a.Len() {
			if !sameReflectValue(a.Index(i), b.Index(i), depth+1) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			if !sameReflectValue(a.Field(i), b.Field(i), depth+1) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (x *commandIndex) ensureKeys(separators bool) {
	if x.idKeys == nil {
		x.idKeys = make([]any, len(x.items))
		x.headerKeys = make([]any, len(x.groupFirst))
	}
	if separators && x.sepKeys == nil {
		x.sepKeys = make([]any, len(x.groupFirst))
	}
}

// ensureFolded lazily lowercases item labels and keywords on first use so
// commands with NoFilter, a custom Filter, or empty queries do not allocate
// folded strings unnecessarily.
func (x *commandIndex) ensureFolded() {
	if x.folded != nil {
		return
	}
	x.folded = make([]string, len(x.items))
	x.labels = make([]int, len(x.items))
	for i := range x.items {
		item := &x.items[i]
		if len(item.Keywords) == 0 {
			l := strings.ToLower(item.Label)
			x.folded[i] = l
			x.labels[i] = len(l)
			continue
		}
		var text strings.Builder
		text.WriteString(strings.ToLower(item.Label))
		x.labels[i] = text.Len()
		for _, k := range item.Keywords {
			text.WriteByte('\n')
			text.WriteString(strings.ToLower(k))
		}
		x.folded[i] = text.String()
	}
}

// matching are the items query's words all match, best first, among among
// when given: the matches of a query this one holds.
func (x *commandIndex) matching(query string, among []int) []int {
	var termBuf [8]string
	terms := termBuf[:0]
	for term := range strings.FieldsSeq(query) {
		terms = append(terms, term)
	}
	if len(terms) == 0 {
		if among != nil {
			return among
		}
		if x.all == nil && len(x.items) > 0 {
			x.all = make([]int, len(x.items))
			for i := range x.all {
				x.all[i] = i
			}
		}
		return x.all
	}
	x.ensureFolded()
	n := len(x.items)
	if among != nil {
		n = len(among)
	}
	found := x.matchScratch[:0]
	if cap(found) < n {
		found = make([]commandMatch, 0, n)
	}
	if among == nil && len(terms) == 1 {
		// Single-term scan over ascending indices: scores are strictly in 0..3
		// and item order is already ascending, so 4-bucket counting avoids sort.
		var bucketCounts [4]int
		for i := range x.items {
			if score, ok := x.score(i, terms); ok {
				found = append(found, commandMatch{i, score})
				bucketCounts[score]++
			}
		}
		x.matchScratch = found
		slot := x.matchesSlot
		x.matchesSlot ^= 1
		out := x.matchesBuf[slot]
		if cap(out) < len(found) {
			out = make([]int, len(found))
		} else {
			out = out[:len(found)]
		}
		var pos [4]int
		pos[1] = bucketCounts[0]
		pos[2] = pos[1] + bucketCounts[1]
		pos[3] = pos[2] + bucketCounts[2]
		for _, m := range found {
			out[pos[m.score]] = m.item
			pos[m.score]++
		}
		x.matchesBuf[slot] = out
		return out
	}
	if among == nil {
		for i := range x.items {
			if score, ok := x.score(i, terms); ok {
				found = append(found, commandMatch{i, score})
			}
		}
	} else {
		for _, i := range among {
			if score, ok := x.score(i, terms); ok {
				found = append(found, commandMatch{i, score})
			}
		}
	}
	x.matchScratch = found
	slices.SortFunc(found, func(a, b commandMatch) int { return cmp.Or(cmp.Compare(a.score, b.score), cmp.Compare(a.item, b.item)) })
	slot := x.matchesSlot
	x.matchesSlot ^= 1
	out := x.matchesBuf[slot]
	if cap(out) < len(found) {
		out = make([]int, len(found))
	} else {
		out = out[:len(found)]
	}
	for i, m := range found {
		out[i] = m.item
	}
	x.matchesBuf[slot] = out
	return out
}

// score is how far item i is from what terms ask, lower being better, and
// whether they all match it.
func (x *commandIndex) score(i int, terms []string) (int, bool) {
	label, keywords := x.folded[i][:x.labels[i]], x.folded[i][x.labels[i]:]
	score := 0
	for _, term := range terms {
		switch {
		case label == term:
		case strings.HasPrefix(label, term):
			score++
		case strings.Contains(label, term):
			score += 2
		case strings.Contains(keywords, term):
			score += 3
		default:
			return 0, false
		}
	}
	return score, true
}

// picked is the indices of what a Filter gave back, in its order.
func (x *commandIndex) picked(items []CommandItem) []int {
	if cap(x.pickedBuf) < len(items) {
		x.pickedBuf = make([]int, 0, len(items))
	} else {
		x.pickedBuf = x.pickedBuf[:0]
	}
	for i := range items {
		if idx, ok := x.lookupID(items[i].ID); ok {
			x.pickedBuf = append(x.pickedBuf, idx)
		}
	}
	return x.pickedBuf
}

type commandRowKind uint8

const (
	commandItemRow commandRowKind = iota
	commandHeaderRow
	commandSeparatorRow
)

// commandShownRow is a row of the palette.
type commandShownRow struct {
	kind    commandRowKind
	heading string
	first   int
	item    int
}

type commandSeparatorKey struct{ first int }

// commandShown is the rows for a query.
type commandShown struct {
	rows           []commandShownRow
	items, enabled []rowItem
	keys           []any
	// at maps item index to row index + 1 (0 means not shown).
	at []int32
}

func newCommandShown(x *commandIndex, matches []int, separators bool) *commandShown {
	if x == nil {
		return &commandShown{}
	}
	s := &x.shownBuf[x.shownSlot]
	x.shownSlot ^= 1
	// Clear only the sparse at[] entries populated by this slot's previous snapshot.
	for _, it := range s.items {
		s.at[it.item] = 0
	}
	if len(matches) == 0 {
		clear(s.rows)
		clear(s.keys)
		s.rows = s.rows[:0]
		s.keys = s.keys[:0]
		s.items = s.items[:0]
		s.enabled = s.enabled[:0]
		s.at = s.at[:0]
		return s
	}
	x.ensureKeys(separators)
	numGroups := len(x.groupFirst)

	const stackGroups = 32
	var (
		stackCounts        [stackGroups]int
		stackEnabledCounts [stackGroups]int
		stackOrder         [stackGroups]int
		stackRowPos        [stackGroups]int
		stackItemPos       [stackGroups]int
		stackEnabledPos    [stackGroups]int
		counts             []int
		enabledCounts      []int
		order              []int
		rowPos             []int
		itemPos            []int
		enabledPos         []int
	)
	if numGroups <= stackGroups {
		counts = stackCounts[:numGroups]
		enabledCounts = stackEnabledCounts[:numGroups]
		order = stackOrder[:0]
		rowPos = stackRowPos[:numGroups]
		itemPos = stackItemPos[:numGroups]
		enabledPos = stackEnabledPos[:numGroups]
	} else {
		slab := make([]int, numGroups*6)
		counts = slab[0:numGroups]
		enabledCounts = slab[numGroups : numGroups*2]
		order = slab[numGroups*2 : numGroups*2 : numGroups*3]
		rowPos = slab[numGroups*3 : numGroups*4]
		itemPos = slab[numGroups*4 : numGroups*5]
		enabledPos = slab[numGroups*5 : numGroups*6]
	}

	// Pass 1: record section order (by best match) and per-section counts.
	maxItem := 0
	for _, i := range matches {
		if i > maxItem {
			maxItem = i
		}
		g := x.section[i]
		if counts[g] == 0 {
			order = append(order, int(g))
		}
		counts[g]++
		if !x.items[i].Disabled {
			enabledCounts[g]++
		}
	}

	totalRows := len(matches)
	totalEnabled := 0
	for n, g := range order {
		if separators && n > 0 {
			totalRows++
		}
		if x.items[x.groupFirst[g]].Group != "" {
			totalRows++
		}
		totalEnabled += enabledCounts[g]
	}

	oldRows := len(s.rows)
	if cap(s.rows) < totalRows {
		s.rows = make([]commandShownRow, totalRows)
	} else {
		if totalRows < oldRows {
			clear(s.rows[totalRows:oldRows])
		}
		s.rows = s.rows[:totalRows]
	}
	if cap(s.keys) < totalRows {
		s.keys = make([]any, totalRows)
	} else {
		if totalRows < oldRows {
			clear(s.keys[totalRows:oldRows])
		}
		s.keys = s.keys[:totalRows]
	}
	if cap(s.items) < len(matches) {
		s.items = make([]rowItem, len(matches))
	} else {
		s.items = s.items[:len(matches)]
	}
	needAt := maxItem + 1
	if cap(s.at) < needAt {
		s.at = make([]int32, needAt)
	} else {
		s.at = s.at[:needAt]
	}
	if totalEnabled == 0 {
		s.enabled = s.enabled[:0]
	} else if cap(s.enabled) < totalEnabled {
		s.enabled = make([]rowItem, totalEnabled)
	} else {
		s.enabled = s.enabled[:totalEnabled]
	}

	rowCursor, itemCursor, enabledCursor := 0, 0, 0
	for n, g := range order {
		start := x.groupFirst[g]
		// A separator only once a section was shown before this one:
		// never leading, trailing or doubled.
		if separators && n > 0 {
			k := x.sepKeys[g]
			if k == nil {
				k = commandSeparatorKey{start}
				x.sepKeys[g] = k
			}
			s.keys[rowCursor] = k
			s.rows[rowCursor] = commandShownRow{kind: commandSeparatorRow, item: -1}
			rowCursor++
		}
		if group := x.items[start].Group; group != "" {
			k := x.headerKeys[g]
			if k == nil {
				k = listHeaderKey{group, start}
				x.headerKeys[g] = k
			}
			s.keys[rowCursor] = k
			s.rows[rowCursor] = commandShownRow{kind: commandHeaderRow, heading: group, first: start, item: -1}
			rowCursor++
		}
		rowPos[g] = rowCursor
		itemPos[g] = itemCursor
		enabledPos[g] = enabledCursor
		rowCursor += counts[g]
		itemCursor += counts[g]
		enabledCursor += enabledCounts[g]
	}

	// Pass 2: scatter each matched item directly into its section's slots.
	for _, i := range matches {
		g := x.section[i]
		r := rowPos[g]
		rowPos[g] = r + 1
		at := rowItem{r, i}
		s.at[i] = int32(r + 1)
		s.rows[r] = commandShownRow{item: i}
		k := x.idKeys[i]
		if k == nil {
			k = x.items[i].ID
			x.idKeys[i] = k
		}
		s.keys[r] = k
		ic := itemPos[g]
		itemPos[g] = ic + 1
		s.items[ic] = at
		if !x.items[i].Disabled {
			ec := enabledPos[g]
			enabledPos[g] = ec + 1
			s.enabled[ec] = at
		}
	}
	return s
}

func (s *commandShown) rowOf(item int) int {
	if item < 0 || item >= len(s.at) {
		return -1
	}
	return int(s.at[item]) - 1
}

func (s *commandShown) isEnabled(x *commandIndex, item int) bool {
	return s.rowOf(item) >= 0 && item < len(x.items) && !x.items[item].Disabled
}

// palette is a Command's state.
type palette struct {
	cx        *core.Scope
	c         Command
	index     *core.Memo[*commandIndex]
	shown     *core.Memo[*commandShown]
	highlight *core.Signal[int]
	lit       [listLit]*core.Signal[int]
	// highlighted is the highlighted item's ID.
	highlighted *string
	first, last int
	// known: rows show whole, first to last; placed: the list said so.
	known, placed bool
	reveal        int
	list          *core.Ref
	listboxRef    *core.Ref
	rowRefs       map[int]*core.Ref
	rowRefsRev    *core.Signal[int]
	pointer       *core.Point
	ahead         typeahead
	a11y          *core.Signal[int]
}

func (p *palette) registerRow(item int, ref *core.Ref) {
	if item < 0 || ref == nil {
		return
	}
	p.rowRefs[item] = ref
	if p.highlight.GetUntracked() == item {
		p.rowRefsRev.Set(p.rowRefsRev.GetUntracked() + 1)
	}
}

func (p *palette) unregisterRow(item int, ref *core.Ref) {
	if item < 0 || p.rowRefs[item] != ref {
		return
	}
	delete(p.rowRefs, item)
	if p.highlight.GetUntracked() == item {
		p.rowRefsRev.Set(p.rowRefsRev.GetUntracked() + 1)
	}
}

func (p *palette) activeDescendant() *core.Ref {
	i := p.highlight.Get()
	if i < 0 {
		return nil
	}
	p.rowRefsRev.Get()
	return p.rowRefs[i]
}

func (p *palette) setHighlight(item int, keyboard bool) {
	var id *string
	x := p.index.GetUntracked()
	if item >= 0 && item < len(x.items) {
		id = &x.items[item].ID
	}
	changed := !sameValue(p.highlighted, id)
	p.highlighted = id
	if was := p.highlight.GetUntracked(); was != item {
		p.cx.Batch(func() {
			if was >= 0 {
				p.lit[was%listLit].Set(-1)
			}
			if item >= 0 {
				p.lit[item%listLit].Set(item)
			}
			p.highlight.Set(item)
		})
	}
	if changed && p.c.OnHighlightChange != nil {
		p.c.OnHighlightChange(id)
	}
	if keyboard && item >= 0 {
		p.revealItem(item)
		p.tellScreenReader(item)
	}
}

func (p *palette) moveBy(by listMove) {
	s := p.shown.GetUntracked()
	if next := stepAmong(s.enabled, s.rowOf(p.highlight.GetUntracked()), by); next >= 0 {
		p.setHighlight(next, true)
	}
}

// follow moves the highlight as the rows change: reset, for a new query,
// to the first enabled item, else it stays while it can.
func (p *palette) follow(reset, initial bool) {
	s, x := p.shown.GetUntracked(), p.index.GetUntracked()
	next := -1
	if !reset && p.highlighted != nil {
		if i, ok := x.lookupID(*p.highlighted); ok && s.isEnabled(x, i) {
			next = i
		}
	}
	if next < 0 {
		next = stepAmong(s.enabled, -1, listMove{kind: moveFirst})
	}
	p.setHighlight(next, !initial && (reset || next != p.highlight.GetUntracked()))
}

func (p *palette) page() int {
	if !p.known {
		return listPage
	}
	return max(p.last+1-p.first, 1)
}

func (p *palette) revealItem(item int) {
	row := p.shown.GetUntracked().rowOf(item)
	if row < 0 {
		return
	}
	if !p.placed {
		// The list may not be placed yet: again once it shows rows.
		p.reveal = row
	}
	p.scrollTo(row)
}

// scrollTo scrolls the least that shows row whole, or its start when it
// is taller than the list, with its group's heading when it is the
// first of its group.
func (p *palette) scrollTo(row int) {
	if p.known && row >= p.first && row <= p.last {
		return
	}
	if rows := p.shown.GetUntracked().rows; row > 0 && rows[row-1].kind == commandHeaderRow {
		p.list.RevealIndex(row-1, false)
	}
	p.list.RevealIndex(row, false)
}

func (p *palette) viewable(v core.ViewableItems) {
	p.placed = true
	if p.known = len(v.Viewable) > 0; p.known {
		p.first, p.last = v.Viewable[0].Index, v.Viewable[len(v.Viewable)-1].Index
	}
	if r := p.reveal; r >= 0 {
		p.reveal = -1
		p.scrollTo(r)
	}
}

func (p *palette) tellScreenReader(item int) {
	if !core.Untracked(p.cx, p.cx.Env().ScreenReader) {
		return
	}
	if !p.c.NoSearch {
		p.cx.Announce(p.index.GetUntracked().items[item].Label)
		return
	}
	p.a11y.Set(item)
}

func (p *palette) hovered(item int, at core.Point) {
	if p.pointer != nil && *p.pointer == at {
		return
	}
	p.pointer = &at
	items := p.index.GetUntracked().items
	if item < len(items) && !items[item].Disabled && p.highlight.GetUntracked() != item {
		p.setHighlight(item, false)
	}
}

func (p *palette) typeAhead(r rune) {
	s := p.shown.GetUntracked()
	typed := p.ahead.push(r, p.cx.Now())
	x := p.index.GetUntracked()
	x.ensureFolded()
	if next := findTyped(s.enabled, s.rowOf(p.highlight.GetUntracked()), x.folded, typed); next >= 0 {
		p.setHighlight(next, true)
	}
}

func (p *palette) choose(item int) {
	items := p.index.GetUntracked().items
	if item >= 0 && item < len(items) && !items[item].Disabled && p.c.OnSelect != nil {
		p.c.OnSelect(items[item].ID)
	}
}

func (p *palette) accept() {
	if item := p.highlight.GetUntracked(); item >= 0 {
		p.choose(item)
	}
}

// Render implements core.Node.
func (c Command) Render(cx *core.Scope) core.Node {
	own := core.NewSignal(cx, c.DefaultQuery)
	query := func() string {
		if c.Query != nil {
			if q := c.Query(); q != nil {
				return *q
			}
		}
		return own.Get()
	}
	p := &palette{cx: cx, c: c, highlight: core.NewSignal(cx, -1), reveal: -1, list: new(core.Ref), listboxRef: new(core.Ref),
		rowRefs: make(map[int]*core.Ref), rowRefsRev: core.NewSignal(cx, 0), a11y: core.NewSignal(cx, -1)}
	for i := range p.lit {
		p.lit[i] = core.NewSignal(cx, -1)
	}
	expanded := func() bool { return !c.ExpandOnSearch || strings.TrimSpace(query()) != "" }
	failure := func() string {
		if c.Error != nil {
			return c.Error()
		}
		return ""
	}
	pending := func() bool { return c.Pending != nil && is(c.Loading) }
	var indexCache commandIndexCache
	p.index = core.NewMemoFunc(cx, func() *commandIndex { return indexCache.get(c.Items()) }, func(a, b *commandIndex) bool { return a == b })
	var lastIndex *commandIndex
	var lastQuery string
	var lastMatches []int
	p.shown = core.NewMemoFunc(cx, func() *commandShown {
		x := p.index.Get()
		if !expanded() || failure() != "" || pending() {
			return newCommandShown(x, nil, false)
		}
		if c.Filter != nil && !c.NoSearch && !c.NoFilter {
			return newCommandShown(x, x.picked(c.Filter(x.items, query())), !c.NoSeparator)
		}
		q := ""
		if !c.NoSearch && !c.NoFilter {
			q = strings.ToLower(strings.TrimSpace(query()))
		}
		var among []int
		if x == lastIndex && lastQuery != "" && strings.Contains(q, lastQuery) {
			among = lastMatches
		}
		matches := x.matching(q, among)
		lastIndex, lastQuery, lastMatches = x, q, matches
		return newCommandShown(x, matches, !c.NoSeparator)
	}, func(a, b *commandShown) bool { return a == b })
	// Each change of the rows: a new query highlights its first enabled
	// item, new items keep the highlighted one while they can.
	var seen *string
	cx.Effect(func() {
		q := query()
		p.shown.Get()
		cx.Untrack(func() {
			initial := seen == nil
			reset := initial || *seen != q
			seen = &q
			p.follow(reset, initial)
		})
	})
	root, field := new(core.Ref), new(core.Ref)
	fieldFocused, rootFocused, composing := core.NewSignal(cx, false), core.NewSignal(cx, false), core.NewSignal(cx, false)
	focused := func() bool {
		if c.NoSearch {
			return rootFocused.Get()
		}
		// An input method keeps its keys while it composes.
		return fieldFocused.Get() && !composing.Get()
	}
	edited := func(text string) {
		if c.Query == nil || c.Query() == nil {
			own.Set(text)
		}
		if c.OnQueryChange != nil {
			c.OnQueryChange(text)
		}
	}
	keys := core.Show{When: focused, Then: func(cx *core.Scope) core.Node {
		when := core.KeyAlways
		if c.NoSearch {
			when = core.KeyNotEditing
		}
		bind := func(key string, when core.KeyWhen, repeat bool, f func()) {
			cx.OnKeyWith(key, core.KeyOptions{When: when, Repeat: repeat}, f)
		}
		bind("up", when, true, func() { p.moveBy(listMove{kind: movePrevious}) })
		bind("down", when, true, func() { p.moveBy(listMove{kind: moveNext}) })
		// A search field's own while it edits.
		bind("home", core.KeyNotEditing, true, func() { p.moveBy(listMove{kind: moveFirst}) })
		bind("end", core.KeyNotEditing, true, func() { p.moveBy(listMove{kind: moveLast}) })
		bind("pageup", when, true, func() { p.moveBy(listMove{movePageUp, p.page()}) })
		bind("pagedown", when, true, func() { p.moveBy(listMove{movePageDown, p.page()}) })
		bind("enter", when, false, p.accept)
		if c.NoSearch {
			bind("space", core.KeyNotEditing, false, p.accept)
		}
		// Escape clears a query, and with none it is OnCancel's, or without
		// one goes on to what is around the menu, such as a dialog.
		clears := func() bool { return !c.NoSearch && query() != "" }
		return core.Show{When: func() bool { return c.OnCancel != nil || clears() }, Then: func(cx *core.Scope) core.Node {
			cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() {
				if core.Untracked(cx, clears) {
					edited("")
				} else if c.OnCancel != nil {
					c.OnCancel()
				}
			})
			return nil
		}}
	}}
	typed := typeaheadKeys(func() bool { return c.NoSearch && focused() }, p.typeAhead)
	if c.Ref != nil {
		c.Ref.focus = func() {
			if c.NoSearch {
				root.Focus()
			} else {
				field.Focus()
			}
		}
		c.Ref.highlight = func(id string) bool {
			x := p.index.GetUntracked()
			i, ok := x.lookupID(id)
			if !ok || !p.shown.GetUntracked().isEnabled(x, i) {
				return false
			}
			p.setHighlight(i, true)
			return true
		}
		c.Ref.count = func() int { return len(p.shown.GetUntracked().items) }
	}
	var children []core.Node
	if c.Header != nil {
		children = append(children, c.Header)
	}
	if !c.NoSearch {
		var bar []core.Node
		if c.SearchPrefix != nil {
			bar = append(bar, c.SearchPrefix)
		}
		label, labelFunc := c.SearchLabel, c.SearchLabelFunc
		switch {
		case labelFunc != nil:
			read := labelFunc
			label = ""
			labelFunc = func() string {
				if s := read(); s != "" {
					return s
				}
				if c.LabelFunc != nil {
					return c.LabelFunc()
				}
				return c.Label
			}
		case label == "":
			label, labelFunc = c.Label, c.LabelFunc
		}
		bar = append(bar, drawnField(c.SearchField, core.Input{Ref: field, Value: query, Placeholder: c.Placeholder, PlaceholderFunc: c.PlaceholderFunc, AutoFocus: c.AutoFocus, Label: label, LabelFunc: labelFunc,
			ActiveDescendantFunc: p.activeDescendant, Controls: []*core.Ref{p.listboxRef},
			// A touch keyboard's return key chooses and keeps the field.
			SubmitBehavior: core.SubmitBehaviorSubmit, Class: c.SearchClass, Style: c.SearchStyle,
			InputSource: c.InputSource, KeepInputSource: c.KeepInputSource,
			OnFocus: func() { fieldFocused.Set(true) }, OnBlur: func() { fieldFocused.Set(false) },
			OnCompositionChange: func(e core.Composition) { composing.Set(e.Composing) },
			OnChange:            edited, OnSubmit: func(string) { p.accept() }}))
		if c.SearchSuffix != nil {
			bar = append(bar, c.SearchSuffix)
		}
		children = append(children, core.View{Class: c.SearchBarClass, Style: c.SearchBarStyle, StyleFunc: c.SearchBarStyleFunc, Children: bar})
	}
	rows := core.List{Ref: p.list, Viewport: core.ListViewportParent, EstimatedSize: 32,
		Count: func() int { return len(p.shown.Get().rows) },
		Key: func(i int) any {
			if keys := p.shown.GetUntracked().keys; i < len(keys) {
				return keys[i]
			}
			return i
		},
		RowType: func(i int) any {
			if rows := p.shown.GetUntracked().rows; i >= 0 && i < len(rows) {
				return rows[i].kind
			}
			return commandItemRow
		},
		Row:                   p.row,
		ViewabilityConfig:     core.ViewabilityConfig{ItemVisiblePercentThreshold: listInView},
		OnViewableItemsChange: p.viewable}
	children = append(children, core.Scroll{Ref: p.listboxRef, Role: core.RoleListbox, Label: c.Label, LabelFunc: c.LabelFunc, Busy: c.Loading, Class: c.ListClass,
		Style: core.Style{FlexShrink: core.Shrink(1), MinHeight: core.Pt(0)}.Merge(c.ListStyle),
		StyleFunc: func() core.Style {
			if len(p.shown.Get().rows) == 0 {
				return core.Style{Display: core.DisplayNone}
			}
			return core.Style{}
		}, Children: []core.Node{rows}})
	if c.Empty != nil {
		// While a search is under way no item is no answer yet.
		children = append(children, core.Show{When: func() bool {
			return expanded() && len(p.shown.Get().rows) == 0 && !is(c.Loading) && failure() == ""
		}, Then: func(*core.Scope) core.Node { return c.Empty }})
	}
	if c.Pending != nil {
		children = append(children, core.Show{When: func() bool { return expanded() && pending() && failure() == "" },
			Then: func(*core.Scope) core.Node { return c.Pending }})
	}
	if c.RenderError != nil {
		children = append(children, core.Show{When: func() bool { return expanded() && failure() != "" },
			Then: func(*core.Scope) core.Node {
				return core.Dynamic(func(*core.Scope) core.Node { return c.RenderError(failure()) })
			}})
	}
	if c.Footer != nil {
		children = append(children, c.Footer)
	}
	children = append(children, keys, typed)
	style, class := c.StyleFunc, func() string { return c.Class }
	if c.ExpandOnSearch {
		class = func() string {
			if expanded() {
				return c.Class + " " + c.ExpandedClass
			}
			return c.Class
		}
		style = func() core.Style {
			var s core.Style
			if c.StyleFunc != nil {
				s = c.StyleFunc()
			}
			if expanded() {
				s = s.Merge(c.ExpandedStyle)
			}
			return s
		}
	}
	var rootActive func() *core.Ref
	var rootControls []*core.Ref
	if c.NoSearch {
		rootActive = p.activeDescendant
		rootControls = []*core.Ref{p.listboxRef}
	}
	return core.View{Ref: root, ClassFunc: class, Style: c.Style, StyleFunc: style, TestID: c.TestID, OnLayout: c.OnLayout, OnFocusIn: c.OnFocusIn, OnFocusOut: c.OnFocusOut, Tooltip: c.Tooltip,
		ActiveDescendantFunc: rootActive, Controls: rootControls,
		Focusable: func() bool { return c.NoSearch }, OnFocus: func() { rootFocused.Set(true) }, OnBlur: func() { rootFocused.Set(false) },
		Children: children}
}

func (p *palette) row(cx *core.Scope, r core.ListRow) core.Node {
	c := p.c
	switch r.Type() {
	case commandHeaderRow:
		heading := core.NewMemo(cx, func() string {
			if rows := p.shown.Get().rows; r.Index() >= 0 && r.Index() < len(rows) && rows[r.Index()].kind == commandHeaderRow {
				return rows[r.Index()].heading
			}
			return ""
		})
		content := core.Node(core.Text{ContentFunc: heading.Get})
		if c.RenderGroup != nil {
			content = core.Dynamic(func(*core.Scope) core.Node {
				h := heading.Get()
				if h == "" {
					return nil
				}
				return c.RenderGroup(CommandGroup{Heading: h})
			})
		}
		return core.View{Role: core.RoleHeader, NoFocus: true, Class: c.GroupClass, Style: c.GroupStyle, StyleFunc: c.GroupStyleFunc, Children: []core.Node{content}}
	case commandSeparatorRow:
		return core.View{NoFocus: true, AccessibilityElementsHidden: func() bool { return true }, Class: c.SeparatorClass, Style: c.SeparatorStyle, StyleFunc: c.SeparatorStyleFunc}
	default:
		entry := core.NewMemo(cx, func() commandShownRow {
			if rows := p.shown.Get().rows; r.Index() >= 0 && r.Index() < len(rows) && rows[r.Index()].kind == commandItemRow {
				return rows[r.Index()]
			}
			return commandShownRow{item: -1}
		})
		return p.itemRow(cx, r, entry)
	}
}

// commandKeyShortcuts is an item's Shortcut as its row's KeyShortcuts, or "" for a sequence, whose strokes KeyShortcuts would read as alternatives.
func commandKeyShortcuts(shortcut string) string {
	if strings.Contains(core.NormalizeShortcut(shortcut, false), " ") {
		return ""
	}
	return shortcut
}

// commandEntry is item as RenderItem draws it.
func commandEntry(cx *core.Scope, item CommandItem) CommandEntry {
	e := CommandEntry{ID: item.ID, Label: item.Label, Description: item.Description, Keywords: item.Keywords, Group: item.Group, Shortcut: item.Shortcut,
		Icon: item.Icon, Leading: item.Leading, Trailing: item.Trailing, Disabled: item.Disabled, Checked: item.Checked}
	if item.Shortcut != "" {
		e.ShortcutLabel = cx.KeyLabel(item.Shortcut)
	}
	return e
}

func (p *palette) itemRow(cx *core.Scope, r core.ListRow, row *core.Memo[commandShownRow]) core.Node {
	c := p.c
	index := func() int { return row.Get().item }
	item := func() (CommandItem, bool) {
		i := index()
		if items := p.index.Get().items; i >= 0 && i < len(items) {
			return items[i], true
		}
		return CommandItem{}, false
	}
	disabled := core.NewMemo(cx, func() bool { it, _ := item(); return it.Disabled })
	checked := core.NewMemo(cx, func() bool { it, _ := item(); return it.Checked })
	label := core.NewMemo(cx, func() string { it, _ := item(); return it.Label })
	description := core.NewMemo(cx, func() string { it, _ := item(); return it.Description })
	shortcut := core.NewMemo(cx, func() string { it, _ := item(); return commandKeyShortcuts(it.Shortcut) })
	highlighted := core.NewMemo(cx, func() bool { i := index(); return i >= 0 && p.lit[i%listLit].Get() == i })
	me := new(core.Ref)
	regItem := -1
	var regKey any
	cx.Effect(func() {
		s := p.shown.Get()
		i := index()
		var key any
		if r := s.rowOf(i); r >= 0 && r < len(s.keys) {
			key = s.keys[r]
		}
		cx.Untrack(func() {
			if regItem != i || regKey != key {
				p.unregisterRow(regItem, me)
				regItem, regKey = i, key
				if i >= 0 {
					p.registerRow(i, me)
				}
			}
		})
	})
	cx.Cleanup(func() { p.unregisterRow(regItem, me) })
	cx.Effect(func() {
		if i := index(); i >= 0 && p.a11y.Get() == i {
			cx.Untrack(func() {
				me.SetAccessibilityFocus()
				p.a11y.Set(-1)
			})
		}
	})
	desktop := core.Untracked(cx, cx.Env().Desktop)
	downed := false
	choose := func() {
		if i := row.GetUntracked().item; i >= 0 {
			p.choose(i)
		}
	}
	var content core.Node
	switch {
	case c.Row != nil:
		entry := core.NewMemoFunc(cx, func() CommandEntry {
			it, ok := item()
			if !ok {
				return CommandEntry{}
			}
			return commandEntry(cx, it)
		}, func(a, b CommandEntry) bool { return false })
		content = c.Row(cx, CommandRow{Row: r, Entry: entry.Get})
	case c.RenderItem != nil:
		content = core.Dynamic(func(*core.Scope) core.Node {
			it, ok := item()
			if !ok {
				return nil
			}
			return c.RenderItem(commandEntry(cx, it))
		})
	default:
		content = core.Text{ContentFunc: label.Get}
	}
	return core.View{Ref: me, Role: core.RoleOption, NoFocus: true, Disabled: disabled.Get, Checked: checked.Get, LabelFunc: label.Get, AccessibilityDescriptionFunc: description.Get, KeyShortcutsFunc: shortcut.Get,
		PartStates: func() core.PartStates { return core.PartStates{Focused: highlighted.Get()} },
		Class:      c.ItemClass, Style: c.ItemStyle, StyleFunc: c.ItemStyleFunc,
		OnMouseMove: func(e core.MouseEvent) {
			if e.PressedButton == core.MouseButtonNone {
				if i := row.GetUntracked().item; i >= 0 {
					p.hovered(i, e.PagePosition)
				}
			}
		},
		// Desktops choose as the button goes down, so the search field
		// keeps the keyboard focus; the press that ends it chooses no more.
		OnPressDown: func(core.PressEvent) {
			if desktop {
				downed = true
				choose()
			}
		},
		OnPress: func(core.PressEvent) {
			if !downed {
				choose()
			}
			downed = false
		},
		Children: []core.Node{content}}
}
