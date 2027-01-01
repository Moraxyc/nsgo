package diff

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// referenceSpans is the original O((T+M)^2) cut-sort-scan implementation used
// as an oracle to verify buildSpans produces identical spans.
func referenceSpans(text string, toks []syntax.Tok, marks [][2]int, palette *[syntax.Kinds]core.Style, word core.Style, from, to int) []core.Span {
	to = min(to, len(text))
	cuts := []int{from, to}
	for _, t := range toks {
		cuts = append(cuts, t.Start, t.End)
	}
	for _, m := range marks {
		cuts = append(cuts, m[0], m[1])
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	var out []core.Span
	for i := 0; i+1 < len(cuts); i++ {
		a, b := cuts[i], cuts[i+1]
		if a < from || b > to || a >= b {
			continue
		}
		var st core.Style
		for _, t := range toks {
			if t.Start <= a && b <= t.End {
				st = palette[t.Kind]
			}
		}
		for _, m := range marks {
			if m[0] <= a && b <= m[1] {
				st = merge(st, word)
			}
		}
		out = append(out, core.Span{Content: strings.ReplaceAll(text[a:b], "\t", "    "), Style: st})
	}
	if len(out) == 0 {
		out = []core.Span{{Content: ""}}
	}
	return out
}

func TestUnifiedHunkRowsMatchesPairs(t *testing.T) {
	refPair := func(pairs [][2]int, side, line int) int {
		for _, pr := range pairs {
			if pr[side] == line {
				return pr[1-side]
			}
		}
		return -1
	}

	cases := []struct {
		name      string
		old, new  []string
		oldAt     int
		newAt     int
		hunkIndex int
	}{
		{
			name:      "small-with-gaps",
			old:       []string{"alpha\n", "beta one\n", "only old\n", "gamma two\n"},
			new:       []string{"only new\n", "beta two\n", "gamma three\n", "delta\n", "epsilon\n"},
			oldAt:     10,
			newAt:     20,
			hunkIndex: 2,
		},
		{
			name:      "delete-only",
			old:       []string{"a\n", "b\n"},
			new:       nil,
			oldAt:     5,
			newAt:     7,
			hunkIndex: 0,
		},
		{
			name:      "insert-only",
			old:       nil,
			new:       []string{"x\n", "y\n", "z\n"},
			oldAt:     3,
			newAt:     4,
			hunkIndex: 1,
		},
		{
			name: "fallback-asymmetric",
			old: func() []string {
				s := make([]string, 150)
				for i := range s {
					s[i] = fmt.Sprintf("old %d\n", i)
				}
				return s
			}(),
			new: func() []string {
				s := make([]string, 100)
				for i := range s {
					s[i] = fmt.Sprintf("new %d\n", i)
				}
				return s
			}(),
			oldAt:     100,
			newAt:     200,
			hunkIndex: 3,
		},
	}

	v := &dv{unified: true}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := hunk{
				oldStart: tc.oldAt,
				oldEnd:   tc.oldAt + len(tc.old),
				newStart: tc.newAt,
				newEnd:   tc.newAt + len(tc.new),
				pairs:    pair(tc.old, tc.new, tc.oldAt, tc.newAt),
			}
			// Verify strict monotonicity invariant of h.pairs.
			for i := 1; i < len(h.pairs); i++ {
				if h.pairs[i][0] <= h.pairs[i-1][0] || h.pairs[i][1] <= h.pairs[i-1][1] {
					t.Fatalf("pairs not strictly increasing at %d: %v", i, h.pairs)
				}
			}
			rows := v.hunkRows(nil, h, tc.hunkIndex)
			if len(rows) != len(tc.old)+len(tc.new) {
				t.Fatalf("rows = %d, want %d", len(rows), len(tc.old)+len(tc.new))
			}
			for i := range len(tc.old) {
				r := rows[i]
				wantPair := refPair(h.pairs, 0, tc.oldAt+i)
				if r.kind != rowDeleted || r.old != tc.oldAt+i || r.new != -1 || r.hunk != tc.hunkIndex || r.pair != wantPair {
					t.Fatalf("deleted row %d = %+v, want pair %d", i, r, wantPair)
				}
			}
			for j := range len(tc.new) {
				r := rows[len(tc.old)+j]
				wantPair := refPair(h.pairs, 1, tc.newAt+j)
				if r.kind != rowAdded || r.old != -1 || r.new != tc.newAt+j || r.hunk != tc.hunkIndex || r.pair != wantPair {
					t.Fatalf("added row %d = %+v, want pair %d", j, r, wantPair)
				}
			}
		})
	}
}

func TestBuildUnifiedFallback20k(t *testing.T) {
	const n = 20_000
	oldLines := make([]string, n)
	newLines := make([]string, n)
	for i := range n {
		oldLines[i] = fmt.Sprintf("old line %d\n", i)
		newLines[i] = fmt.Sprintf("new line %d\n", i)
	}
	h := hunk{
		oldStart: 0, oldEnd: n,
		newStart: 0, newEnd: n,
		pairs: pair(oldLines, newLines, 0, 0),
	}
	cx := core.NewRoot(core.RootOptions{})
	defer cx.Dispose()
	v := &dv{
		cx:        cx,
		unified:   true,
		lh:        20,
		sepH:      20,
		m:         &model{old: oldLines, new: newLines, hunks: []hunk{h}},
		segs:      []segment{{oldAt: 0, newAt: 0, oldLen: n, newLen: n, hunk0: 0, hunk1: 1}},
		expand:    map[int][2]int{},
		collapsed: map[string]bool{},
		rev:       core.NewSignal(cx, 0),
		geo:       core.NewSignal(cx, 0),
		rowSel:    core.NewSignal(cx, noRows),
	}
	v.build()
	if len(v.rows) != 2*n {
		t.Fatalf("rows = %d, want %d", len(v.rows), 2*n)
	}
	if v.rows[0].pair != 0 || v.rows[n-1].pair != n-1 || v.rows[n].pair != 0 || v.rows[2*n-1].pair != n-1 {
		t.Fatalf("boundary pairs = (%d, %d, %d, %d)", v.rows[0].pair, v.rows[n-1].pair, v.rows[n].pair, v.rows[2*n-1].pair)
	}
	if len(v.hunkRow) != 1 || v.hunkRow[0] != 0 {
		t.Fatalf("hunkRow = %v, want [0]", v.hunkRow)
	}
}

func TestActionsUsesIndexedHunkRow(t *testing.T) {
	var multi strings.Builder
	for f := range 4 {
		fmt.Fprintf(&multi, "diff --git a/f%d.go b/f%d.go\n--- a/f%d.go\n+++ b/f%d.go\n", f, f, f, f)
		fmt.Fprintf(&multi, "@@ -1,3 +1,3 @@\n a\n-old%d_0\n+new%d_0\n b\n", f, f)
		fmt.Fprintf(&multi, "@@ -20,3 +20,3 @@\n c\n-old%d_1\n+new%d_1\n d\n", f, f)
	}
	patchText := multi.String()

	for _, unified := range []bool{false, true} {
		name := "split"
		if unified {
			name = "unified"
		}
		t.Run(name, func(t *testing.T) {
			ref := &Ref{}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return DiffView{
					Ref:        ref,
					Patch:      func() string { return patchText },
					Unified:    unified,
					LineHeight: 20,
					RenderHunkActions: func(cx *core.Scope, h Hunk) core.Node {
						return core.Text{TestID: fmt.Sprintf("act-%d", h.Index), Content: fmt.Sprintf("H%d", h.Index)}
					},
					Style: core.Style{Width: core.Pt(600), Height: core.Pt(1200)},
				}
			}, nsgotest.Size(600, 1200))
			app.Settle()

			assertHunkRowsMatchScan := func() {
				t.Helper()
				v := ref.v
				if len(v.hunkRow) != len(v.m.hunks) {
					t.Fatalf("len(hunkRow) = %d, want %d", len(v.hunkRow), len(v.m.hunks))
				}
				for hi := range v.m.hunks {
					want := -1
					for i, r := range v.rows {
						if r.hunk == hi {
							want = i
							break
						}
					}
					if v.hunkRow[hi] != want {
						t.Fatalf("hunkRow[%d] = %d, want %d", hi, v.hunkRow[hi], want)
					}
					if want >= 0 {
						act := app.Find(fmt.Sprintf("id:act-%d", hi))
						if gotTop, wantTop := float32(act.Parent.Frame.Origin.Y), v.rowTop(want); gotTop != wantTop {
							t.Fatalf("hunk %d action top = %v, want %v", hi, gotTop, wantTop)
						}
					}
				}
			}

			assertHunkRowsMatchScan()

			// Collapse f1.go (hunks 2 and 3 hidden), verify hunkRow updates to -1 and later hunks shift.
			ref.CollapseFile("f1.go")
			app.Settle()
			assertHunkRowsMatchScan()
			if ref.v.hunkRow[2] != -1 || ref.v.hunkRow[3] != -1 {
				t.Fatalf("collapsed file hunks = (%d, %d), want (-1, -1)", ref.v.hunkRow[2], ref.v.hunkRow[3])
			}

			// GoToHunk on a collapsed file expands it and uses the updated hunkRow index.
			ref.GoToHunk(2)
			app.Settle()
			assertHunkRowsMatchScan()
			if ref.v.hunkRow[2] < 0 {
				t.Fatalf("hunk 2 stayed hidden after GoToHunk")
			}
		})
	}
}

func TestSpansMatchesReference(t *testing.T) {
	word := core.Style{FontWeight: core.FontWeightBold, Color: core.RGB(0x112233)}

	// Deterministic edge cases.
	edgeCases := []struct {
		name     string
		text     string
		toks     []syntax.Tok
		marks    [][2]int
		from, to int
	}{
		{
			name: "empty-line",
			text: "",
			from: 0, to: 0,
		},
		{
			name: "plain-no-toks-or-marks",
			text: "hello\tworld",
			from: 0,
			to:   11,
		},
		{
			name:  "wrapped-mid-token-and-mark",
			text:  "0123456789abcdefghij",
			toks:  []syntax.Tok{{Start: 2, End: 18, Kind: syntax.String}},
			marks: [][2]int{{4, 15}},
			from:  6,
			to:    12,
		},
		{
			name:  "tabs-and-adjacent-toks",
			text:  "\tfunc\tmain()\t{ return 1 }",
			toks:  []syntax.Tok{{Start: 1, End: 5, Kind: syntax.Keyword}, {Start: 6, End: 10, Kind: syntax.Title}, {Start: 15, End: 21, Kind: syntax.Keyword}, {Start: 22, End: 23, Kind: syntax.Number}},
			marks: [][2]int{{0, 7}, {14, 24}},
			from:  0,
			to:    25,
		},
		{
			name:  "to-past-len",
			text:  "short",
			toks:  []syntax.Tok{{Start: 0, End: 5, Kind: syntax.Comment}},
			marks: [][2]int{{1, 4}},
			from:  0,
			to:    99,
		},
		{
			name:  "slice-after-all-tokens",
			text:  "abcdef123456",
			toks:  []syntax.Tok{{Start: 0, End: 3, Kind: syntax.Keyword}},
			marks: [][2]int{{1, 2}},
			from:  6,
			to:    12,
		},
	}

	for _, tc := range edgeCases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildSpans(tc.text, tc.toks, tc.marks, &syntax.Light, word, tc.from, tc.to)
			want := referenceSpans(tc.text, tc.toks, tc.marks, &syntax.Light, word, tc.from, tc.to)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v\nwant %+v", got, want)
			}
		})
	}

	// Overlapping tokens flattened with later-wins precedence match reference.
	t.Run("overlapping-custom-tokens", func(t *testing.T) {
		text := "0123456789abcdef"
		raw := []syntax.Tok{
			{Start: 0, End: 12, Kind: syntax.Comment},
			{Start: 2, End: 6, Kind: syntax.Keyword},
			{Start: 4, End: 10, Kind: syntax.String},
		}
		marks := [][2]int{{3, 8}, {11, 14}}
		flat := flattenToks(raw)
		for _, rng := range [][2]int{{0, len(text)}, {0, 5}, {3, 11}, {5, 16}} {
			got := buildSpans(text, flat, marks, &syntax.Dark, word, rng[0], rng[1])
			want := referenceSpans(text, raw, marks, &syntax.Dark, word, rng[0], rng[1])
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("[%d,%d):\ngot  %+v\nwant %+v", rng[0], rng[1], got, want)
			}
		}
	})

	// Randomized equivalence testing across wrapped and full slices.
	t.Run("randomized", func(t *testing.T) {
		rng := rand.New(rand.NewSource(42))
		for range 200 {
			n := rng.Intn(120)
			buf := make([]byte, n)
			for i := range buf {
				if rng.Intn(8) == 0 {
					buf[i] = '\t'
				} else {
					buf[i] = byte('a' + rng.Intn(26))
				}
			}
			text := string(buf)
			var toks []syntax.Tok
			for pos := 0; pos < n; {
				pos += rng.Intn(4)
				if pos >= n {
					break
				}
				end := min(pos+1+rng.Intn(8), n)
				toks = append(toks, syntax.Tok{Start: pos, End: end, Kind: syntax.Kind(1 + rng.Intn(int(syntax.Kinds-1)))})
				pos = end
			}
			var marks [][2]int
			for pos := 0; pos < n; {
				pos += rng.Intn(6) + 1
				if pos >= n {
					break
				}
				end := min(pos+1+rng.Intn(10), n)
				marks = append(marks, [2]int{pos, end})
				pos = end
			}
			from := 0
			to := n
			if n > 0 && rng.Intn(2) == 0 {
				from = rng.Intn(n)
				to = from + rng.Intn(n-from+1)
			}
			got := buildSpans(text, toks, marks, &syntax.Light, word, from, to)
			want := referenceSpans(text, toks, marks, &syntax.Light, word, from, to)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("text=%q toks=%v marks=%v [%d,%d)\ngot  %+v\nwant %+v", text, toks, marks, from, to, got, want)
			}
		}
	})
}

func TestHighlightSkipsOversizedLines(t *testing.T) {
	minified := strings.Repeat("var x=1;", 2500) // 20,000 bytes > maxLineHighlightBytes (10,000)
	if len(minified) <= maxLineHighlightBytes {
		t.Fatalf("test line too short: %d", len(minified))
	}
	oldText := "const a = 1;\n" + minified + "\nconst b = 2;\n"
	newText := "const a = 2;\n" + minified + "\nconst b = 3;\n"

	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return DiffView{
			Ref:      ref,
			OldValue: func() string { return oldText },
			NewValue: func() string { return newText },
			Language: "js",
			Style:    core.Style{Width: core.Pt(600), Height: core.Pt(300)},
		}
	}, nsgotest.Size(600, 300))

	app.WaitUntil(5*time.Second, func() bool {
		return ref.v != nil && len(ref.v.hlNew) == 3 && len(ref.v.hlNew[0]) > 0 && len(ref.v.hlNew[2]) > 0
	})
	if len(ref.v.hlOld[1]) != 0 || len(ref.v.hlNew[1]) != 0 {
		t.Fatalf("oversized line was lexed: old=%d new=%d tokens", len(ref.v.hlOld[1]), len(ref.v.hlNew[1]))
	}
}

func makeMultiFilePatch(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "diff --git a/f%03d.go b/f%03d.go\n--- a/f%03d.go\n+++ b/f%03d.go\n@@ -1,2 +1,2 @@\n package p\n-var v = %d\n+var v = %d\n", i, i, i, i, i, i+1)
	}
	return b.String()
}

type trackingHighlighter struct {
	inFlight    *atomic.Int32
	maxInFlight *atomic.Int32
	calls       *atomic.Int32
	delay       time.Duration
	onEnter     func()
	release     <-chan struct{}
}

func (h trackingHighlighter) Highlight(lines []string, from, to int) [][]Token {
	cur := h.inFlight.Add(1)
	defer h.inFlight.Add(-1)
	for {
		prev := h.maxInFlight.Load()
		if cur <= prev || h.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	h.calls.Add(1)
	if h.onEnter != nil {
		h.onEnter()
	}
	if h.release != nil {
		<-h.release
	}
	if h.delay > 0 {
		time.Sleep(h.delay)
	}
	out := make([][]Token, to-from)
	for i := range out {
		if len(lines[from+i]) >= 3 {
			out[i] = []Token{{Start: 0, End: 3, Kind: "keyword"}}
		}
	}
	return out
}

func TestHighlightCapsWorkersAndCoalescesUpdates(t *testing.T) {
	const numFiles = 200
	patchText := makeMultiFilePatch(numFiles)

	var inFlight, maxInFlight, calls atomic.Int32
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return DiffView{
			Ref:        ref,
			Patch:      func() string { return patchText },
			FitContent: true, // renders all rows so all 200 files schedule together
			Highlighter: func(lang string) Highlighter {
				return trackingHighlighter{
					inFlight:    &inFlight,
					maxInFlight: &maxInFlight,
					calls:       &calls,
					delay:       100 * time.Microsecond,
				}
			},
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(400)},
		}
	}, nsgotest.Size(600, 400))

	// Wait until the last file's lines are highlighted.
	app.WaitUntil(10*time.Second, func() bool {
		if ref.v == nil || len(ref.v.hlNew) == 0 {
			return false
		}
		for i := range ref.v.hlNew {
			if len(ref.v.hlNew[i]) == 0 {
				return false
			}
		}
		return true
	})

	capWorkers := int32(highlightWorkers(numFiles))
	if got := maxInFlight.Load(); got > capWorkers {
		t.Fatalf("max concurrent lexing workers = %d, exceeds cap %d", got, capWorkers)
	}
	if got := ref.v.hlRev.GetUntracked(); got >= numFiles {
		t.Fatalf("hlRev bumped %d times for %d files; expected coalesced updates", got, numFiles)
	}
	if got := calls.Load(); got != numFiles*2 {
		t.Fatalf("highlight calls = %d, want %d (old+new per file)", got, numFiles*2)
	}
}

func TestHighlightCancelsOnReload(t *testing.T) {
	const numFiles = 200
	bigPatch := makeMultiFilePatch(numFiles)
	smallPatch := "diff --git a/done.go b/done.go\n--- a/done.go\n+++ b/done.go\n@@ -1,1 +1,1 @@\n-old\n+new\n"

	var inFlight1, maxInFlight1, calls1 atomic.Int32
	var inFlight2, maxInFlight2, calls2 atomic.Int32
	entered := make(chan struct{})
	var enteredOnce sync.Once
	release := make(chan struct{})

	var patchSig *core.Signal[string]
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		patchSig = core.NewSignal(cx, bigPatch)
		return DiffView{
			Ref:   ref,
			Patch: patchSig.Get,
			Highlighter: func(lang string) Highlighter {
				if lang == "done.go" {
					return trackingHighlighter{
						inFlight:    &inFlight2,
						maxInFlight: &maxInFlight2,
						calls:       &calls2,
					}
				}
				return trackingHighlighter{
					inFlight:    &inFlight1,
					maxInFlight: &maxInFlight1,
					calls:       &calls1,
					onEnter:     func() { enteredOnce.Do(func() { close(entered) }) },
					release:     release,
				}
			},
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(400)},
		}
	}, nsgotest.Size(600, 400))

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for highlight worker to start")
	}

	// Reload before releasing blocked workers; job 1 must be cancelled.
	app.Post(func() { patchSig.Set(smallPatch) })
	app.Settle()
	close(release)

	// Wait for reloaded diff highlighting and all job 1 workers to exit.
	app.WaitUntil(5*time.Second, func() bool {
		return inFlight1.Load() == 0 && ref.v != nil && len(ref.v.hlNew) == 1 && len(ref.v.hlNew[0]) == 1
	})

	capWorkers := int32(highlightWorkers(numFiles))
	if got := calls1.Load(); got > capWorkers {
		t.Fatalf("cancelled job ran %d Highlight calls, want <= worker cap %d", got, capWorkers)
	}
	if got := maxInFlight1.Load(); got > capWorkers {
		t.Fatalf("job 1 max concurrent workers = %d, want <= %d", got, capWorkers)
	}
}

func TestHighlightCancelsOnDispose(t *testing.T) {
	const numFiles = 200
	bigPatch := makeMultiFilePatch(numFiles)

	var inFlight, maxInFlight, calls atomic.Int32
	entered := make(chan struct{})
	var enteredOnce sync.Once
	release := make(chan struct{})

	var show *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		show = core.NewSignal(cx, true)
		return core.Show{
			When: show.Get,
			Then: func(*core.Scope) core.Node {
				return DiffView{
					Patch: func() string { return bigPatch },
					Highlighter: func(lang string) Highlighter {
						return trackingHighlighter{
							inFlight:    &inFlight,
							maxInFlight: &maxInFlight,
							calls:       &calls,
							onEnter:     func() { enteredOnce.Do(func() { close(entered) }) },
							release:     release,
						}
					},
					Style: core.Style{Width: core.Pt(600), Height: core.Pt(400)},
				}
			},
		}
	}, nsgotest.Size(600, 400))

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for highlight worker to start")
	}

	// Dispose the DiffView's scope while workers are blocked.
	app.Post(func() { show.Set(false) })
	app.Settle()
	close(release)

	deadline := time.Now().Add(5 * time.Second)
	for inFlight.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := inFlight.Load(); got != 0 {
		t.Fatalf("workers still running after dispose: %d", got)
	}
	capWorkers := int32(highlightWorkers(numFiles))
	if got := calls.Load(); got > capWorkers {
		t.Fatalf("disposed job ran %d Highlight calls, want <= worker cap %d", got, capWorkers)
	}
}

func TestLexLinesContextStopsOnCancel(t *testing.T) {
	lexer := syntax.Lexer("go")
	if lexer == nil {
		t.Fatal("go lexer missing")
	}
	lines := make([]string, 500)
	for i := range lines {
		lines[i] = "func f" + strconv.Itoa(i) + "() int { return " + strconv.Itoa(i) + " }"
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if toks, ok := syntax.LexLinesContext(ctx, lexer, lines, maxLineHighlightBytes); ok || toks != nil {
		t.Fatalf("cancelled LexLinesContext = (%v, %v), want (nil, false)", toks, ok)
	}
}

func TestSyntaxPaletteOnlySetsTextFields(t *testing.T) {
	for name, palette := range map[string]*[syntax.Kinds]core.Style{
		"Light": &syntax.Light,
		"Dark":  &syntax.Dark,
	} {
		for k := range syntax.Kinds {
			got := palette[k]
			want := core.Style{
				Color:      got.Color,
				FontStyle:  got.FontStyle,
				FontWeight: got.FontWeight,
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s[%d] sets fields outside Color/FontStyle/FontWeight: %+v", name, k, got)
			}
		}
	}
}

func TestHighlightDefersOffscreenFilesUntilScrolled(t *testing.T) {
	const numFiles = 120
	patchText := makeMultiFilePatch(numFiles)

	t.Run("custom-highlighter", func(t *testing.T) {
		hl := newCountingHighlighter()
		ref := &Ref{}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return DiffView{
				Ref:         ref,
				Patch:       func() string { return patchText },
				LineHeight:  20,
				Highlighter: hl.forLang,
				Style:       core.Style{Width: core.Pt(600), Height: core.Pt(400)},
			}
		}, nsgotest.Size(600, 400))

		app.WaitUntil(5*time.Second, func() bool {
			return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew[ref.v.segs[0].newAt]) > 0
		})

		v := ref.v
		if v.segs[0].hlState != hlDone {
			t.Fatalf("visible file 0 hlState = %v, want hlDone", v.segs[0].hlState)
		}
		scheduled := 0
		for i := range v.segs {
			if v.segs[i].hlState != hlIdle {
				scheduled++
			}
		}
		if scheduled >= numFiles/4 {
			t.Fatalf("eagerly scheduled %d/%d files on mount; expected far-offscreen files to be deferred", scheduled, numFiles)
		}
		if v.segs[60].hlState != hlIdle || len(v.hlNew[v.segs[60].newAt]) != 0 {
			t.Fatalf("offscreen file 60 was highlighted eagerly on mount (state=%v)", v.segs[60].hlState)
		}
		if v.segs[119].hlState != hlIdle || len(v.hlNew[v.segs[119].newAt]) != 0 {
			t.Fatalf("offscreen file 119 was highlighted eagerly on mount (state=%v)", v.segs[119].hlState)
		}
		f0CallsBefore, _ := hl.count("f000.go")
		if f0CallsBefore == 0 {
			t.Fatal("visible f000.go had 0 highlighter calls")
		}
		if f60Calls, _ := hl.count("f060.go"); f60Calls != 0 {
			t.Fatalf("offscreen f060.go highlighted %d times before scroll", f60Calls)
		}

		// Scroll to file 60: f060.go highlights on demand, f119.go stays deferred,
		// and f000.go is not re-highlighted.
		ref.ScrollToFile("f060.go")
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !v.highlightActive() && v.segs[60].hlState == hlDone && len(v.hlNew[v.segs[60].newAt]) > 0
		})
		if v.segs[119].hlState != hlIdle {
			t.Fatalf("offscreen file 119 highlighted while viewing file 60 (state=%v)", v.segs[119].hlState)
		}
		if f0CallsAfter, _ := hl.count("f000.go"); f0CallsAfter != f0CallsBefore {
			t.Fatalf("f000.go re-highlighted on scroll: %d -> %d", f0CallsBefore, f0CallsAfter)
		}

		// Scroll to the last file: f119.go highlights on demand.
		ref.ScrollToFile("f119.go")
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !v.highlightActive() && v.segs[119].hlState == hlDone && len(v.hlNew[v.segs[119].newAt]) > 0
		})
	})

	t.Run("chroma-builtin", func(t *testing.T) {
		ref := &Ref{}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return DiffView{
				Ref:        ref,
				Patch:      func() string { return patchText },
				LineHeight: 20,
				Style:      core.Style{Width: core.Pt(600), Height: core.Pt(400)},
			}
		}, nsgotest.Size(600, 400))

		app.WaitUntil(5*time.Second, func() bool {
			return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew[ref.v.segs[0].newAt]) > 0
		})
		v := ref.v
		if v.segs[119].hlState != hlIdle || len(v.hlNew[v.segs[119].newAt]) != 0 {
			t.Fatalf("chroma eagerly highlighted offscreen file 119 (state=%v)", v.segs[119].hlState)
		}
		ref.ScrollToFile("f119.go")
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !v.highlightActive() && v.segs[119].hlState == hlDone && len(v.hlNew[v.segs[119].newAt]) > 0
		})
		toks := v.hlNew[v.segs[119].newAt]
		if len(toks) == 0 || toks[0].Kind != syntax.Keyword {
			t.Fatalf("file 119 line 0 tokens = %+v, want leading Go keyword token", toks)
		}
	})
}

func TestHighlightCancelsOnCollapse(t *testing.T) {
	patchText := makeMultiFilePatch(4)

	var inFlight0, maxInFlight0, calls0 atomic.Int32
	var inFlightOther, maxInFlightOther, callsOther atomic.Int32
	entered0 := make(chan struct{})
	var enteredOnce sync.Once
	release0 := make(chan struct{})

	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return DiffView{
			Ref:        ref,
			Patch:      func() string { return patchText },
			LineHeight: 20,
			Highlighter: func(lang string) Highlighter {
				if lang == "f000.go" {
					return trackingHighlighter{
						inFlight:    &inFlight0,
						maxInFlight: &maxInFlight0,
						calls:       &calls0,
						onEnter:     func() { enteredOnce.Do(func() { close(entered0) }) },
						release:     release0,
					}
				}
				return trackingHighlighter{
					inFlight:    &inFlightOther,
					maxInFlight: &maxInFlightOther,
					calls:       &callsOther,
				}
			},
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(400)},
		}
	}, nsgotest.Size(600, 400))

	select {
	case <-entered0:
	case <-time.After(5 * time.Second):
		close(release0)
		t.Fatal("timed out waiting for f000.go highlight worker to start")
	}

	// Collapse f000.go while it is blocked in Highlight.
	ref.CollapseFile("f000.go")
	app.Settle()
	close(release0)

	v := ref.v
	app.WaitUntil(5*time.Second, func() bool {
		return !v.highlightActive() && inFlight0.Load() == 0 && v.segs[1].hlState == hlDone
	})

	if v.segs[0].hlState != hlIdle {
		t.Fatalf("collapsed f000.go hlState = %v, want hlIdle", v.segs[0].hlState)
	}
	if len(v.hlNew[v.segs[0].newAt]) != 0 {
		t.Fatalf("collapsed f000.go applied tokens after cancellation: %+v", v.hlNew[v.segs[0].newAt])
	}
	if calls0.Load() != 1 {
		t.Fatalf("collapsed f000.go ran %d Highlight calls (old+new), want 1 (aborted before new side)", calls0.Load())
	}
	if len(v.hlNew[v.segs[1].newAt]) == 0 {
		t.Fatal("sibling visible file f001.go did not finish highlighting")
	}

	// Expanding f000.go later highlights it on demand.
	ref.ExpandFile("f000.go")
	app.Settle()
	app.WaitUntil(5*time.Second, func() bool {
		return !v.highlightActive() && v.segs[0].hlState == hlDone && len(v.hlNew[v.segs[0].newAt]) > 0
	})
}

func TestStripTrailingNewlinesAvoidsCopy(t *testing.T) {
	if got := stripTrailingNewlines(nil); got != nil {
		t.Fatalf("stripTrailingNewlines(nil) = %v, want nil", got)
	}
	noNL := []string{"package main", "func main() {}", "return"}
	got := stripTrailingNewlines(noNL)
	if &got[0] != &noNL[0] {
		t.Fatal("stripTrailingNewlines allocated a new slice when no line ended with '\\n'")
	}
	allocs := testing.AllocsPerRun(100, func() {
		_ = stripTrailingNewlines(noNL)
	})
	if allocs != 0 {
		t.Fatalf("stripTrailingNewlines allocs = %v, want 0 for newline-free lines", allocs)
	}

	withNL := []string{"package main\n", "func main() {}\n", "return"}
	stripped := stripTrailingNewlines(withNL)
	if &stripped[0] == &withNL[0] {
		t.Fatal("stripTrailingNewlines mutated input slice in place")
	}
	want := []string{"package main", "func main() {}", "return"}
	if !reflect.DeepEqual(stripped, want) {
		t.Fatalf("stripped = %q, want %q", stripped, want)
	}
	if withNL[0] != "package main\n" {
		t.Fatalf("input slice mutated: %q", withNL[0])
	}
}

func TestHighlightDefersOffscreenLinesInSingleSegment(t *testing.T) {
	oldText, newText := makeBenchSingleFileGo(1000)

	t.Run("chroma-builtin", func(t *testing.T) {
		ref := &Ref{}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return DiffView{
				Ref:        ref,
				OldValue:   func() string { return oldText },
				NewValue:   func() string { return newText },
				Language:   "go",
				ExpandAll:  true,
				LineHeight: 20,
				Style:      core.Style{Width: core.Pt(600), Height: core.Pt(400)},
			}
		}, nsgotest.Size(600, 400))

		app.WaitUntil(5*time.Second, func() bool {
			return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew) == 1000 && len(ref.v.hlNew[0]) > 0
		})
		v := ref.v
		seg := &v.segs[0]
		if len(seg.hlNewChunks) < 4 {
			t.Fatalf("expected chunked single segment, got %d chunks", len(seg.hlNewChunks))
		}
		if seg.hlNewChunks[0].state != hlDone {
			t.Fatalf("visible chunk 0 state = %v, want hlDone", seg.hlNewChunks[0].state)
		}
		if len(v.hlNew[500]) != 0 || seg.hlNewChunks[500/hlChunkLines].state != hlIdle {
			t.Fatalf("offscreen line 500 highlighted eagerly on mount (state=%v, toks=%d)",
				seg.hlNewChunks[500/hlChunkLines].state, len(v.hlNew[500]))
		}
		if len(v.hlNew[960]) != 0 || seg.hlNewChunks[960/hlChunkLines].state != hlIdle {
			t.Fatalf("offscreen line 960 highlighted eagerly on mount (state=%v, toks=%d)",
				seg.hlNewChunks[960/hlChunkLines].state, len(v.hlNew[960]))
		}

		// Scroll to line 500: highlights on demand while line 960 remains deferred.
		ref.SetScrollOffset(500 * 20)
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !v.highlightActive() && len(v.hlNew[500]) > 0
		})
		if toks := v.hlNew[500]; len(toks) == 0 || toks[0].Kind != syntax.Keyword {
			t.Fatalf("line 500 tokens = %+v, want leading Go keyword token", toks)
		}
		if len(v.hlNew[960]) != 0 || seg.hlNewChunks[960/hlChunkLines].state != hlIdle {
			t.Fatalf("offscreen line 960 highlighted while viewing line 500 (state=%v)", seg.hlNewChunks[960/hlChunkLines].state)
		}

		// Scroll to line 960: highlights on demand.
		ref.SetScrollOffset(960 * 20)
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !v.highlightActive() && len(v.hlNew[960]) > 0
		})
		if toks := v.hlNew[960]; len(toks) == 0 || toks[0].Kind != syntax.Keyword {
			t.Fatalf("line 960 tokens = %+v, want leading Go keyword token", toks)
		}
	})

	t.Run("custom-highlighter", func(t *testing.T) {
		hl := newCountingHighlighter()
		ref := &Ref{}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return DiffView{
				Ref:         ref,
				OldValue:    func() string { return oldText },
				NewValue:    func() string { return newText },
				Language:    "go",
				ExpandAll:   true,
				LineHeight:  20,
				Highlighter: hl.forLang,
				Style:       core.Style{Width: core.Pt(600), Height: core.Pt(400)},
			}
		}, nsgotest.Size(600, 400))

		app.WaitUntil(5*time.Second, func() bool {
			return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew) == 1000 && len(ref.v.hlNew[0]) > 0
		})
		callsMount, linesMount := hl.count("go")
		if linesMount >= 1000 {
			t.Fatalf("custom highlighter eagerly lexed %d lines across %d calls on mount; expected only visible chunks", linesMount, callsMount)
		}
		if len(ref.v.hlNew[960]) != 0 {
			t.Fatal("offscreen line 960 highlighted eagerly with custom highlighter")
		}

		ref.SetScrollOffset(960 * 20)
		app.Settle()
		app.WaitUntil(5*time.Second, func() bool {
			return !ref.v.highlightActive() && len(ref.v.hlNew[960]) > 0
		})
		callsAfter, _ := hl.count("go")
		if callsAfter <= callsMount {
			t.Fatalf("scrolling to line 960 did not invoke custom highlighter: %d -> %d", callsMount, callsAfter)
		}
	})
}

func TestHighlightSingleSegmentPreservesMultilineContextAcrossChunks(t *testing.T) {
	var ob, nb strings.Builder
	ob.WriteString("package ctxtest\n")
	nb.WriteString("package ctxtest\n")
	for i := 1; i < 320; i++ {
		switch {
		case i == hlChunkLines-3:
			ob.WriteString("/* block comment start\n")
			nb.WriteString("/* block comment start\n")
		case i > hlChunkLines-3 && i < hlChunkLines+5:
			fmt.Fprintf(&ob, "   comment line %d\n", i)
			fmt.Fprintf(&nb, "   comment line %d\n", i)
		case i == hlChunkLines+5:
			ob.WriteString("*/\n")
			nb.WriteString("*/\n")
		case i == hlChunkLines+10:
			ob.WriteString("var oldVal = 1\n")
			nb.WriteString("var newVal = 2\n")
		default:
			fmt.Fprintf(&ob, "var x%d = %d\n", i, i)
			fmt.Fprintf(&nb, "var x%d = %d\n", i, i)
		}
	}
	oldText, newText := ob.String(), nb.String()

	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return DiffView{
			Ref:        ref,
			OldValue:   func() string { return oldText },
			NewValue:   func() string { return newText },
			Language:   "go",
			ExpandAll:  true,
			LineHeight: 20,
			Style:      core.Style{Width: core.Pt(600), Height: core.Pt(200)},
		}
	}, nsgotest.Size(600, 200))

	app.WaitUntil(5*time.Second, func() bool {
		return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew[0]) > 0
	})

	// Scroll directly to chunk 1 where the multi-line comment continues.
	ref.SetScrollOffset(core.Points(hlChunkLines * 20))
	app.Settle()
	app.WaitUntil(5*time.Second, func() bool {
		return !ref.v.highlightActive() && len(ref.v.hlNew[hlChunkLines]) > 0
	})

	toks := ref.v.hlNew[hlChunkLines]
	if len(toks) == 0 || toks[0].Kind != syntax.Comment {
		t.Fatalf("chunk boundary line %d tokens = %+v, want syntax.Comment from lookback context", hlChunkLines, toks)
	}
}

func TestHighlightSingleSegmentFitContentHighlightsAllLines(t *testing.T) {
	oldText, newText := makeBenchSingleFileGo(300)
	ref := &Ref{}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		// Without a scroll view around it every row is made.
		return DiffView{
			Ref:        ref,
			OldValue:   func() string { return oldText },
			NewValue:   func() string { return newText },
			Language:   "go",
			ExpandAll:  true,
			FitContent: true,
			LineHeight: 20,
		}
	}, nsgotest.Size(600, 300))

	app.WaitUntil(5*time.Second, func() bool {
		return ref.v != nil && !ref.v.highlightActive() && len(ref.v.hlNew) == 300 && len(ref.v.hlNew[280]) > 0
	})
	if len(ref.v.hlNew[0]) == 0 || len(ref.v.hlNew[280]) == 0 {
		t.Fatalf("FitContent single segment missed highlighting: line 0=%d, line 280=%d", len(ref.v.hlNew[0]), len(ref.v.hlNew[280]))
	}
}
