package base

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestFilterCommandsRanks(t *testing.T) {
	items := []CommandItem{
		{ID: "keyword", Label: "Preferences", Keywords: []string{"open"}},
		{ID: "holds", Label: "Reopen"},
		{ID: "prefix", Label: "Open file"},
		{ID: "exact", Label: "Open"},
		{ID: "both", Label: "Open recent file"},
	}
	ids := func(items []CommandItem) []string {
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.ID
		}
		return out
	}
	if got := ids(FilterCommands(items, "OPEN")); !slices.Equal(got, []string{"exact", "prefix", "both", "holds", "keyword"}) {
		t.Fatalf("ranked %v", got)
	}
	if got := ids(FilterCommands(items, "  file open ")); !slices.Equal(got, []string{"prefix", "both"}) {
		t.Fatalf("every word must match: %v", got)
	}
	if got := ids(FilterCommands(items, " ")); !slices.Equal(got, []string{"keyword", "holds", "prefix", "exact", "both"}) {
		t.Fatalf("no words reorder: %v", got)
	}
}

func TestCommandGathersGroupsAsTheyRank(t *testing.T) {
	x := newCommandIndex([]CommandItem{
		{ID: "a", Label: "Alpha", Group: "One"},
		{ID: "b", Label: "Open", Group: "Two"},
		{ID: "c", Label: "Reopen", Group: "One"},
		{ID: "d", Label: "Open door", Group: "Two"},
	})
	shown := newCommandShown(x, x.matching("open", nil), true)
	var rows []string
	for _, r := range shown.rows {
		switch r.kind {
		case commandHeaderRow:
			rows = append(rows, "# "+r.heading)
		case commandSeparatorRow:
			rows = append(rows, "-")
		default:
			rows = append(rows, x.items[r.item].ID)
		}
	}
	if !slices.Equal(rows, []string{"# Two", "b", "d", "-", "# One", "c"}) {
		t.Fatalf("rows %v", rows)
	}
	if next := stepAmong(shown.enabled, shown.rowOf(3), listMove{kind: moveNext}); next != 2 {
		t.Fatalf("a move past the section went to %d", next)
	}
}

func TestCommandNewCommandShownEdgeCases(t *testing.T) {
	// Empty matches produce an empty shown table with safe lookups.
	xSmall := newCommandIndex([]CommandItem{
		{ID: "a", Label: "Alpha", Group: "G1"},
	})
	empty := newCommandShown(xSmall, nil, true)
	if len(empty.rows) != 0 || len(empty.keys) != 0 || len(empty.items) != 0 || len(empty.enabled) != 0 {
		t.Fatalf("empty shown not empty: %+v", empty)
	}
	if empty.rowOf(0) != -1 || empty.rowOf(-1) != -1 || empty.isEnabled(xSmall, 0) {
		t.Fatalf("empty shown lookups failed")
	}

	// Exercise > 32 groups (heap slab fallback), ungrouped items, disabled items,
	// and both separators=true and separators=false.
	const numGroups = 40
	var items []CommandItem
	for g := range numGroups {
		groupName := fmt.Sprintf("Group %02d", g)
		if g == 0 {
			groupName = "" // ungrouped section
		}
		items = append(items,
			CommandItem{ID: fmt.Sprintf("g%02d-0", g), Label: "First", Group: groupName, Disabled: g%3 == 0},
			CommandItem{ID: fmt.Sprintf("g%02d-1", g), Label: "Second", Group: groupName},
		)
	}
	x := newCommandIndex(items)
	// Match items in reverse group order so section ordering follows first-match rank.
	var matches []int
	for g := numGroups - 1; g >= 0; g-- {
		matches = append(matches, g*2+1, g*2)
	}
	for _, seps := range []bool{true, false} {
		shown := newCommandShown(x, matches, seps)
		wantHeaders := numGroups - 1 // g == 0 has empty Group
		wantSeps := 0
		if seps {
			wantSeps = numGroups - 1
		}
		wantRows := len(matches) + wantHeaders + wantSeps
		if len(shown.rows) != wantRows || len(shown.keys) != wantRows {
			t.Fatalf("seps=%v: rows=%d keys=%d, want %d", seps, len(shown.rows), len(shown.keys), wantRows)
		}
		if len(shown.items) != len(matches) {
			t.Fatalf("seps=%v: items=%d, want %d", seps, len(shown.items), len(matches))
		}
		for _, it := range shown.items {
			if got := shown.rowOf(it.item); got != it.row {
				t.Fatalf("seps=%v: rowOf(%d) = %d, want %d", seps, it.item, got, it.row)
			}
			if shown.keys[it.row] != items[it.item].ID {
				t.Fatalf("seps=%v: keys[%d] = %v, want %q", seps, it.row, shown.keys[it.row], items[it.item].ID)
			}
			wantEnabled := !items[it.item].Disabled
			if got := shown.isEnabled(x, it.item); got != wantEnabled {
				t.Fatalf("seps=%v: isEnabled(%d) = %v, want %v", seps, it.item, got, wantEnabled)
			}
		}
		// Check first item in each section matches reverse group order.
		if shown.rows[0].kind != commandHeaderRow || shown.rows[0].heading != "Group 39" {
			t.Fatalf("seps=%v: first row = %+v, want Group 39 header", seps, shown.rows[0])
		}
	}
}

func TestCommandIndexLazyFolding(t *testing.T) {
	items := []CommandItem{
		{ID: "a", Label: "Alpha", Keywords: []string{"First"}},
		{ID: "b", Label: "Beta"},
		{ID: "c", Label: "Gamma", Keywords: []string{"Third", "Open"}},
	}
	x := newCommandIndex(items)
	if x.folded != nil || x.labels != nil {
		t.Fatal("newCommandIndex eagerly populated folded/labels before filtering")
	}
	// Empty query (NoFilter / initial state) and custom Filter picked path must not trigger folding.
	if got := x.matching("", nil); !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("empty query matches = %v, want [0 1 2]", got)
	}
	if got := x.picked([]CommandItem{items[2], items[0]}); !slices.Equal(got, []int{2, 0}) {
		t.Fatalf("picked = %v, want [2 0]", got)
	}
	if x.folded != nil || x.labels != nil {
		t.Fatal("empty query or picked() unexpectedly triggered folding")
	}

	// Non-empty query triggers lazy folding and matches both label-only and keyword items.
	if got := x.matching("beta", nil); !slices.Equal(got, []int{1}) {
		t.Fatalf("label match = %v, want [1]", got)
	}
	if x.folded == nil || x.labels == nil {
		t.Fatal("non-empty query did not populate folded/labels")
	}
	if got := x.matching("open", nil); !slices.Equal(got, []int{2}) {
		t.Fatalf("keyword match = %v, want [2]", got)
	}
}

func TestCommandIndexCacheReusesAlternatingSlices(t *testing.T) {
	triage := makeBenchCommandItems(20)
	full := makeBenchCommandItems(1200)

	var cache commandIndexCache
	xTriage := cache.get(triage)
	xFull := cache.get(full)
	if xTriage == xFull {
		t.Fatal("distinct item lists shared the same commandIndex")
	}
	// Populate lazy folded strings and keys on xFull.
	m := xFull.matching("open", nil)
	_ = newCommandShown(xFull, m, false)
	if xFull.folded == nil || xFull.idKeys == nil {
		t.Fatal("expected folded and idKeys to be populated on xFull")
	}

	// Alternating back to triage and then full must reuse both cached indices.
	if got := cache.get(triage); got != xTriage {
		t.Fatal("cache missed on returning to triage slice")
	}
	if got := cache.get(full); got != xFull {
		t.Fatal("cache missed on returning to full slice")
	}
	// A freshly allocated slice with identical items must also reuse xFull.
	fullCopy := cloneCommandItems(full)
	if got := cache.get(fullCopy); got != xFull {
		t.Fatal("cache missed on freshly copied slice with identical items")
	}

	// Bounded eviction: adding more than commandIndexCacheSize distinct lists
	// evicts the least recently used entry without panicking.
	extra := make([]*commandIndex, commandIndexCacheSize+1)
	for i := range extra {
		extra[i] = cache.get([]CommandItem{{ID: fmt.Sprintf("extra-%d", i), Label: "Extra"}})
	}
	if cache.n != commandIndexCacheSize {
		t.Fatalf("cache.n = %d, want %d", cache.n, commandIndexCacheSize)
	}
	if got := cache.get([]CommandItem{{ID: "extra-0", Label: "Extra"}}); got == extra[0] {
		t.Fatal("oldest evicted entry was unexpectedly retained")
	}
	if got := cache.get([]CommandItem{{ID: fmt.Sprintf("extra-%d", commandIndexCacheSize), Label: "Extra"}}); got != extra[commandIndexCacheSize] {
		t.Fatal("most recently used entry was not retained")
	}
}

func TestCommandIndexCacheDetectsInPlaceMutation(t *testing.T) {
	svgA, svgB := new(core.SVG), new(core.SVG)
	makeBase := func() []CommandItem {
		return []CommandItem{
			{
				ID:          "cmd-1",
				Label:       "Open Document",
				Description: "Opens a file",
				Keywords:    []string{"file", "open"},
				Group:       "File",
				Shortcut:    "mod+o",
				Icon:        svgA,
				Leading:     core.View{Children: []core.Node{core.Text{Content: "L1"}}},
				Trailing:    core.View{Children: []core.Node{core.Text{Content: "T1"}}},
				Disabled:    false,
				Checked:     false,
			},
		}
	}

	cases := []struct {
		name   string
		mutate func(items []CommandItem)
		verify func(t *testing.T, x *commandIndex)
	}{
		{
			name:   "ID",
			mutate: func(items []CommandItem) { items[0].ID = "cmd-2" },
			verify: func(t *testing.T, x *commandIndex) {
				if idx, ok := x.lookupID("cmd-2"); !ok || idx != 0 {
					t.Fatalf("lookupID(cmd-2) = %d, %v; want 0, true", idx, ok)
				}
				if _, ok := x.lookupID("cmd-1"); ok {
					t.Fatal("stale ID cmd-1 still present")
				}
			},
		},
		{
			name:   "Label",
			mutate: func(items []CommandItem) { items[0].Label = "Close Window" },
			verify: func(t *testing.T, x *commandIndex) {
				if got := x.matching("close", nil); !slices.Equal(got, []int{0}) {
					t.Fatalf("matching(close) = %v, want [0]", got)
				}
				if got := x.matching("document", nil); len(got) != 0 {
					t.Fatalf("stale label still matched: %v", got)
				}
			},
		},
		{
			name:   "Description",
			mutate: func(items []CommandItem) { items[0].Description = "Updated" },
			verify: func(t *testing.T, x *commandIndex) {
				if x.items[0].Description != "Updated" {
					t.Fatalf("Description = %q, want Updated", x.items[0].Description)
				}
			},
		},
		{
			name:   "Group",
			mutate: func(items []CommandItem) { items[0].Group = "Window" },
			verify: func(t *testing.T, x *commandIndex) {
				if x.items[x.groupFirst[x.section[0]]].Group != "Window" {
					t.Fatalf("Group = %q, want Window", x.items[x.groupFirst[x.section[0]]].Group)
				}
			},
		},
		{
			name:   "Shortcut",
			mutate: func(items []CommandItem) { items[0].Shortcut = "mod+w" },
		},
		{
			name:   "Icon",
			mutate: func(items []CommandItem) { items[0].Icon = svgB },
		},
		{
			name:   "Disabled",
			mutate: func(items []CommandItem) { items[0].Disabled = true },
		},
		{
			name:   "Checked",
			mutate: func(items []CommandItem) { items[0].Checked = true },
		},
		{
			name:   "KeywordsInPlace",
			mutate: func(items []CommandItem) { items[0].Keywords[0] = "workspace" },
			verify: func(t *testing.T, x *commandIndex) {
				if got := x.matching("workspace", nil); !slices.Equal(got, []int{0}) {
					t.Fatalf("matching(workspace) = %v, want [0]", got)
				}
			},
		},
		{
			name: "Leading",
			mutate: func(items []CommandItem) {
				items[0].Leading = core.View{Children: []core.Node{core.Text{Content: "L2"}}}
			},
		},
		{
			name:   "Trailing",
			mutate: func(items []CommandItem) { items[0].Trailing = nil },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items := makeBase()
			var cache commandIndexCache
			before := cache.get(items)
			// Prime folded strings and keys before mutating in place.
			_ = newCommandShown(before, before.matching("open", nil), true)
			// Calling again with unmodified slice hits the cache.
			if again := cache.get(items); again != before {
				t.Fatal("cache missed on unchanged slice with non-nil Leading/Trailing")
			}

			tc.mutate(items)
			after := cache.get(items)
			if after == before {
				t.Fatalf("cache returned stale commandIndex after in-place %s mutation", tc.name)
			}
			if tc.verify != nil {
				tc.verify(t, after)
			}
		})
	}
}

func TestCommandLazyKeysOnlyBoxesMatchedItems(t *testing.T) {
	items := makeBenchCommandItems(200)
	items[0].ID = "" // empty string ID must still cache as non-nil any("")
	x := newCommandIndex(items)
	shown := newCommandShown(x, []int{0, 5, 10}, false)
	if x.sepKeys != nil {
		t.Fatal("sepKeys allocated when separators=false")
	}
	if shown.keys[shown.rowOf(0)] != "" || shown.keys[shown.rowOf(5)] != items[5].ID || shown.keys[shown.rowOf(10)] != items[10].ID {
		t.Fatalf("unexpected keys for matched items: %v", shown.keys)
	}
	boxed := 0
	for _, k := range x.idKeys {
		if k != nil {
			boxed++
		}
	}
	if boxed != 3 {
		t.Fatalf("boxed %d idKeys for 3 matches, want 3", boxed)
	}
}

func TestCommandPaletteInPlaceMutationUpdatesMatches(t *testing.T) {
	items := []CommandItem{
		{ID: "a", Label: "Alpha", Group: "One"},
		{ID: "b", Label: "Beta", Group: "One"},
	}
	root := core.NewRoot(core.RootOptions{
		Post:         func(func()) {},
		Clock:        core.NewManualClock(time.Unix(0, 0)),
		RequestFrame: func() {},
	})
	defer root.Dispose()

	rev := core.NewSignal(root, 0)
	query := core.NewSignal(root, "alpha")
	var ref CommandRef
	tree := core.NewTree(root, core.ApproxTextEngine{})
	tree.SetViewPacing(false)
	tree.Resize(core.Size{Width: 400, Height: 300}, core.Geometry{})
	tree.Mount(func(cx *core.Scope) core.Node {
		return Command{
			Ref: &ref,
			Items: func() []CommandItem {
				_ = rev.Get()
				return items
			},
			Query: func() *string {
				q := query.Get()
				return &q
			},
			Style: core.Style{Height: core.Pt(300)},
		}
	})
	_ = tree.Commit()
	if got := ref.MatchedCount(); got != 1 {
		t.Fatalf("initial matched = %d, want 1", got)
	}

	// Mutate backing slice in place and bump revision.
	items[0].Label = "Zeta"
	items[1].Label = "Alpha Two"
	rev.Set(1)
	_ = tree.Commit()
	if got := ref.MatchedCount(); got != 1 {
		t.Fatalf("post-mutation matched = %d, want 1", got)
	}
	if !ref.Highlight("b") {
		t.Fatal("expected mutated item b (now Alpha Two) to be highlightable")
	}
	if ref.Highlight("a") {
		t.Fatal("stale item a (now Zeta) should not match query alpha")
	}
}

func TestCommandShownDoubleBufferAndReuseParity(t *testing.T) {
	items := makeBenchCommandItems(120)
	x := newCommandIndex(items)

	// 1. Consecutive newCommandShown calls return distinct pointers (for core.Memo
	//    pointer-equality invalidation) and do not clobber the immediately prior snapshot.
	all := x.matching("", nil)
	s1 := newCommandShown(x, all, true)
	snap1Rows := slices.Clone(s1.rows)
	snap1Keys := slices.Clone(s1.keys)
	snap1Items := slices.Clone(s1.items)
	snap1Enabled := slices.Clone(s1.enabled)
	lastRowBefore := s1.rowOf(len(items) - 1)
	if lastRowBefore < 0 {
		t.Fatalf("expected last item %d to be shown in s1", len(items)-1)
	}

	narrow := x.matching("open file", all)
	s2 := newCommandShown(x, narrow, true)
	if s2 == s1 {
		t.Fatal("consecutive newCommandShown calls returned identical pointer; would break memo invalidation")
	}
	if !slices.Equal(s1.rows, snap1Rows) || !slices.Equal(s1.keys, snap1Keys) ||
		!slices.Equal(s1.items, snap1Items) || !slices.Equal(s1.enabled, snap1Enabled) ||
		s1.rowOf(len(items)-1) != lastRowBefore {
		t.Fatal("second newCommandShown call mutated previous snapshot")
	}

	// 2. Third call reuses slot 0 and clears stale sparse at[] entries from call 1.
	onlyFirst := []int{0, 1}
	s3 := newCommandShown(x, onlyFirst, true)
	if s3 != s1 {
		t.Fatal("third newCommandShown call did not reuse slot 0")
	}
	if s3.rowOf(0) < 0 || s3.rowOf(1) < 0 {
		t.Fatalf("expected items 0 and 1 in s3, got %d and %d", s3.rowOf(0), s3.rowOf(1))
	}
	if got := s3.rowOf(len(items) - 1); got != -1 {
		t.Fatalf("stale at[] entry survived slot reuse: rowOf(%d) = %d, want -1", len(items)-1, got)
	}
	if s3.isEnabled(x, len(items)-2) {
		t.Fatalf("stale enabled lookup survived slot reuse for item %d", len(items)-2)
	}

	// 3. Empty matches alternate slots cleanly and clear previous sparse at[] entries.
	e1 := newCommandShown(x, nil, true)
	e2 := newCommandShown(x, nil, false)
	if e1 == e2 {
		t.Fatal("consecutive empty newCommandShown calls returned identical pointer")
	}
	if len(e1.rows) != 0 || len(e2.rows) != 0 || e1.rowOf(0) != -1 || e2.rowOf(0) != -1 {
		t.Fatalf("empty shown snapshots not clean: e1=%+v e2=%+v", e1, e2)
	}

	// 4. picked() reuses buffer accurately across growing, shrinking, unknown IDs, and empty slices.
	p1 := x.picked([]CommandItem{items[5], {ID: "missing"}, items[0], items[99]})
	if !slices.Equal(p1, []int{5, 0, 99}) {
		t.Fatalf("picked 1 = %v, want [5 0 99]", p1)
	}
	p2 := x.picked([]CommandItem{items[12]})
	if !slices.Equal(p2, []int{12}) {
		t.Fatalf("picked 2 = %v, want [12]", p2)
	}
	if p3 := x.picked(nil); len(p3) != 0 {
		t.Fatalf("picked nil = %v, want empty", p3)
	}

	// 5. matching() single-word 4-bucket path, narrowing among reuse, and >8-word query parity.
	for _, q := range []string{"", "open", "file", "open file", "open file 0", "a b c d e f g h i j"} {
		want := FilterCommands(items, q)
		gotIdx := x.matching(q, nil)
		if len(gotIdx) != len(want) {
			t.Fatalf("matching(%q) len = %d, want %d", q, len(gotIdx), len(want))
		}
		for i, idx := range gotIdx {
			if items[idx].ID != want[i].ID {
				t.Fatalf("matching(%q)[%d] = %q, want %q", q, i, items[idx].ID, want[i].ID)
			}
		}
	}
	// Narrowing sequence passing previous output back as among must match full scan.
	m1 := x.matching("o", nil)
	m2 := x.matching("op", m1)
	m3 := x.matching("open", m2)
	m4 := x.matching("open file", m3)
	wantFinal := FilterCommands(items, "open file")
	if len(m4) != len(wantFinal) {
		t.Fatalf("narrowed matching len = %d, want %d", len(m4), len(wantFinal))
	}
	for i, idx := range m4 {
		if items[idx].ID != wantFinal[i].ID {
			t.Fatalf("narrowed matching[%d] = %q, want %q", i, items[idx].ID, wantFinal[i].ID)
		}
	}
}

func BenchmarkCommandIndexNoFilter(b *testing.B) {
	items := make([]CommandItem, 200)
	for i := range items {
		items[i] = CommandItem{
			ID:       "item-" + string(rune('a'+i%26)) + string(rune('0'+i%10)),
			Label:    "Open Workspace Document Settings Panel",
			Keywords: []string{"File", "Project", "Configuration", "Editor", "Preferences"},
			Group:    "Workspace",
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		x := newCommandIndex(items)
		_ = x.matching("", nil)
	}
}

var benchCommandShownSink *commandShown

func makeBenchCommandItems(n int) []CommandItem {
	groups := []string{"Navigation", "Files", "Editor", "Git", "View", "Preferences"}
	verbs := []string{"Open", "Close", "Toggle", "Switch", "Search", "Format"}
	nouns := []string{"File", "Panel", "Branch", "Terminal", "Setting", "Symbol"}
	items := make([]CommandItem, n)
	for i := range items {
		g := groups[i%len(groups)]
		v := verbs[(i/len(groups))%len(verbs)]
		noun := nouns[(i/36)%len(nouns)]
		items[i] = CommandItem{
			ID:       fmt.Sprintf("cmd-%04d", i),
			Label:    fmt.Sprintf("%s %s %d", v, noun, i),
			Keywords: []string{g, v, noun},
			Group:    g,
			Disabled: i%20 == 19,
		}
	}
	return items
}

func BenchmarkCommandNewCommandShown1200(b *testing.B) {
	items := makeBenchCommandItems(1200)
	x := newCommandIndex(items)
	all := x.matching("", nil)
	q1 := x.matching("open", nil)
	q2 := x.matching("file", nil)
	q3 := x.matching("open file", nil)
	stages := [][]int{all, q1, q2, q3, all}

	b.Run("Full1200", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchCommandShownSink = newCommandShown(x, all, true)
		}
	})

	b.Run("TypingCycle", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, matches := range stages {
				benchCommandShownSink = newCommandShown(x, matches, true)
			}
		}
	})
}

func BenchmarkCommandAlternatingItems1200(b *testing.B) {
	full := makeBenchCommandItems(1200)
	triage := makeBenchCommandItems(20)
	queries := []string{"", "o", "op", "open", "", "f", "fi", "file"}

	root := core.NewRoot(core.RootOptions{
		Post:         func(func()) {},
		Clock:        core.NewManualClock(time.Unix(0, 0)),
		RequestFrame: func() {},
	})
	defer root.Dispose()

	query := core.NewSignal(root, "")
	tree := core.NewTree(root, core.ApproxTextEngine{})
	tree.SetViewPacing(false)
	tree.Resize(core.Size{Width: 640, Height: 440}, core.Geometry{})
	tree.Mount(func(cx *core.Scope) core.Node {
		return Command{
			Items: func() []CommandItem {
				if query.Get() == "" {
					return triage
				}
				return full
			},
			Query: func() *string {
				q := query.Get()
				return &q
			},
			Style: core.Style{Height: core.Pt(440)},
		}
	})
	_ = tree.Commit()
	// Prime cell pool across the query cycle before timing.
	for _, q := range queries {
		query.Set(q)
		_ = tree.Commit()
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		query.Set(queries[i%len(queries)])
		_ = tree.Commit()
	}
}

func BenchmarkCommandPaletteKeystrokes1200(b *testing.B) {
	items := makeBenchCommandItems(1200)
	queries := []string{"", "o", "op", "ope", "open", "open ", "open f", "open file", ""}

	b.Run("DefaultFilter", func(b *testing.B) {
		root := core.NewRoot(core.RootOptions{
			Post:         func(func()) {},
			Clock:        core.NewManualClock(time.Unix(0, 0)),
			RequestFrame: func() {},
		})
		defer root.Dispose()

		query := core.NewSignal(root, "")
		tree := core.NewTree(root, core.ApproxTextEngine{})
		tree.SetViewPacing(false)
		tree.Resize(core.Size{Width: 640, Height: 440}, core.Geometry{})
		tree.Mount(func(cx *core.Scope) core.Node {
			return Command{
				Items: func() []CommandItem { return items },
				Query: func() *string {
					q := query.Get()
					return &q
				},
				Style: core.Style{Height: core.Pt(440)},
			}
		})
		_ = tree.Commit()
		for _, q := range queries {
			query.Set(q)
			_ = tree.Commit()
		}

		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			query.Set(queries[i%len(queries)])
			_ = tree.Commit()
		}
	})

	b.Run("CustomFilterPicked", func(b *testing.B) {
		x := newCommandIndex(items)
		preFiltered := make([][]CommandItem, len(queries))
		for i, q := range queries {
			ms := x.matching(q, nil)
			out := make([]CommandItem, len(ms))
			for j, m := range ms {
				out[j] = items[m]
			}
			preFiltered[i] = out
		}
		var step int
		root := core.NewRoot(core.RootOptions{
			Post:         func(func()) {},
			Clock:        core.NewManualClock(time.Unix(0, 0)),
			RequestFrame: func() {},
		})
		defer root.Dispose()

		query := core.NewSignal(root, "")
		tree := core.NewTree(root, core.ApproxTextEngine{})
		tree.SetViewPacing(false)
		tree.Resize(core.Size{Width: 640, Height: 440}, core.Geometry{})
		tree.Mount(func(cx *core.Scope) core.Node {
			return Command{
				Items: func() []CommandItem { return items },
				Query: func() *string {
					q := query.Get()
					return &q
				},
				Filter: func(_ []CommandItem, _ string) []CommandItem {
					return preFiltered[step%len(preFiltered)]
				},
				Style: core.Style{Height: core.Pt(440)},
			}
		})
		_ = tree.Commit()
		for i, q := range queries {
			step = i
			query.Set(q)
			_ = tree.Commit()
		}

		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			step = i
			query.Set(queries[i%len(queries)])
			_ = tree.Commit()
		}
	})
}
