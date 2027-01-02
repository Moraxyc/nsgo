package android

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	selectionWord byte = iota
	selectionStart
	selectionEnd
	selectionAll
	selectionClear
	selectionOuterScroll
	selectionInnerShift
	selectionDetach
	selectionScale
)

type selectionReport struct {
	text string
	box  driver.Bounds
	// ranges are a text's place from 1, start and end, a space between the texts.
	ranges       string
	lines, focus driver.Bounds
}

type selectionStep struct {
	name string
	op   byte
	x, y driver.Points
}

func readSelectionReports(r *reader) []selectionReport {
	n := int(r.u32())
	out := make([]selectionReport, n)
	for i := range n {
		out[i] = selectionReport{
			text: r.str(),
			box: driver.Bounds{
				Origin: driver.Point{X: driver.Points(int32(r.u32())), Y: driver.Points(int32(r.u32()))},
				Size:   driver.Size{Width: driver.Points(int32(r.u32())), Height: driver.Points(int32(r.u32()))},
			},
		}
		var ev driver.Event
		readSelection(&ev, r.str())
		out[i].ranges = selectedRanges(ev.Ranges)
		if g := ev.SelectionGeometry; g != nil {
			out[i].lines, out[i].focus = g.Range, g.Focus
		}
	}
	return out
}

func selectedRanges(ranges []driver.SelectedRange) string {
	var out []string
	for _, r := range ranges {
		out = append(out, fmt.Sprintf("%d:%d-%d", r.ID, r.Start, r.End))
	}
	return strings.Join(out, " ")
}

// measure is the report of what model has selected of f, whose texts are of one line each.
func (f selectionFixtures) measure(model *driver.SelectionModel) selectionReport {
	out := selectionReport{box: model.Extent(f)}
	if out.box.Size.Height > 0 {
		out.text = model.Text(f)
	}
	var ranges []driver.SelectedRange
	for i, r := range model.Ranges(f) {
		ranges = append(ranges, driver.SelectedRange{ID: driver.NodeID(f.Key(r.Text)), Start: r.Start, End: r.End})
		b := f.RangeRects(r.Text, r.Start, r.End, nil)[0]
		b.Origin.X += f[r.Text].frame.Origin.X
		b.Origin.Y += f[r.Text].frame.Origin.Y
		if i > 0 {
			b = union(out.lines, b)
		}
		out.lines = b
	}
	out.ranges = selectedRanges(ranges)
	if at := model.Focus(f); at.ID != 0 {
		text := f[at.ID-1].frame
		out.focus = driver.Bounds{Origin: driver.Point{X: text.Origin.X + driver.Points(at.Caret.Offset*10), Y: text.Origin.Y}, Size: driver.Size{Height: text.Size.Height}}
	}
	return out
}

func selectionBox(x, y, width, height driver.Points) driver.Bounds {
	return driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{Width: width, Height: height}}
}

func union(a, b driver.Bounds) driver.Bounds {
	x, y := min(a.Origin.X, b.Origin.X), min(a.Origin.Y, b.Origin.Y)
	return driver.Bounds{Origin: driver.Point{X: x, Y: y}, Size: driver.Size{
		Width:  max(a.Origin.X+a.Size.Width, b.Origin.X+b.Size.Width) - x,
		Height: max(a.Origin.Y+a.Size.Height, b.Origin.Y+b.Size.Height) - y}}
}

func runSelectionFixture(t *testing.T, host, area driver.Point, nodes selectionFixtures, steps []selectionStep) []byte {
	t.Helper()
	var input writer
	input.floats(float32(host.X), float32(host.Y), float32(area.X), float32(area.Y))
	input.u32(uint32(nodes.Len()))
	for _, node := range nodes {
		input.str(node.content)
		input.floats(float32(node.frame.Origin.X), float32(node.frame.Origin.Y),
			float32(node.frame.Size.Width), float32(node.frame.Size.Height))
	}
	input.u32(uint32(len(steps)))
	for _, step := range steps {
		input.byte(step.op)
		input.floats(float32(step.x), float32(step.y))
	}
	return runJavaAlgorithm(t, "selection", "SelectionCheck", input.buf, "Selection", "LineBoxes", "WordBreak", "Protocol", "TextCopy", "SelectionColors", "TextMagnifier")
}

type selectionFixture struct {
	content string
	frame   driver.Bounds
}

type selectionFixtures []selectionFixture

func (f selectionFixtures) Len() int                  { return len(f) }
func (f selectionFixtures) Content(i int) string      { return f[i].content }
func (f selectionFixtures) Frame(i int) driver.Bounds { return f[i].frame }
func (f selectionFixtures) Key(i int) uint64          { return uint64(i + 1) }

func (f selectionFixtures) OffsetAt(i int, p driver.Point) int {
	// The JVM fixture lays one UTF-16 code unit in ten points.
	return int(math.Round(float64(p.X-f[i].frame.Origin.X) / 10))
}

// RangeRects implements driver.SelectionCharacters matching the ten-point grid.
func (f selectionFixtures) RangeRects(i, start, end int, out []driver.Bounds) []driver.Bounds {
	if end <= start {
		return out
	}
	return append(out, driver.Bounds{
		Origin: driver.Point{X: driver.Points(start * 10), Y: 0},
		Size:   driver.Size{Width: driver.Points((end - start) * 10), Height: f[i].frame.Size.Height},
	})
}

func TestSelectionMatchesJava(t *testing.T) {
	fixture := func(content string, x, y driver.Points) selectionFixture {
		return selectionFixture{content, driver.Bounds{
			Origin: driver.Point{X: x, Y: y},
			Size:   driver.Size{Width: driver.Points(len(utf16.Encode([]rune(content))) * 10), Height: 20},
		}}
	}
	nodes := selectionFixtures{fixture("alpha beta", 0, 0), fixture("pi 🚀", 150, 0), fixture("next\uFFFC row", 0, 40)}
	steps := []selectionStep{
		{"empty", selectionClear, 0, 0},
		{"word", selectionWord, 16, 5},
		{"unchanged handle", selectionEnd, 50, 5},
		{"grow within one text", selectionEnd, 80, 5},
		{"extend into a surrogate pair", selectionEnd, 185, 5},
		{"extend across an emoji", selectionEnd, 200, 5},
		{"between rows", selectionEnd, 15, 30},
		{"extend over an attachment", selectionEnd, 85, 45},
		{"collapse at the end", selectionStart, 200, 80},
		{"word after an attachment", selectionWord, 69, 45},
		{"nearest text on a row", selectionStart, 145, 5},
		{"second word", selectionWord, 75, 5},
		{"cross the handles", selectionEnd, 13, 5},
		{"select all", selectionAll, 0, 0},
		{"select all again", selectionAll, 0, 0},
		{"clear", selectionClear, 0, 0},
		{"clear again", selectionClear, 0, 0},
		{"moving a cleared handle", selectionEnd, 50, 5},
	}
	// Place host and area at non-zero offsets so the test checks area-relative boxes.
	out := runSelectionFixture(t, driver.Point{X: 12, Y: 34}, driver.Point{X: 40, Y: 60}, nodes, steps)
	r := reader{out}
	var model driver.SelectionModel
	var told selectionReport
	for _, step := range steps {
		point := driver.Point{X: step.x, Y: step.y}
		switch step.op {
		case selectionWord:
			model.SelectWordAt(nodes, point)
		case selectionStart:
			model.MoveHandle(nodes, driver.HandleStart, point)
		case selectionEnd:
			model.MoveHandle(nodes, driver.HandleEnd, point)
		case selectionAll:
			model.SelectAll(nodes)
		case selectionClear:
			model.Clear()
		}
		empty, copied := r.byte() != 0, r.str()
		var ranges []driver.SelectionRange
		for i := range nodes {
			from, to := int(r.u32()), int(r.u32())
			if from < to {
				ranges = append(ranges, driver.SelectionRange{Text: i, Start: from, End: to})
			}
		}
		reports := readSelectionReports(&r)
		if want := model.IsEmpty(); empty != want {
			t.Errorf("%s: Java empty %t, Go %t", step.name, empty, want)
		}
		if want := model.Text(nodes); copied != want {
			t.Errorf("%s: Java copied %q, Go %q", step.name, copied, want)
		}
		if want := model.Ranges(nodes); !slices.Equal(ranges, want) {
			t.Errorf("%s: Java ranges %v, Go %v", step.name, ranges, want)
		}
		var wantReports []selectionReport
		if want := nodes.measure(&model); want != told {
			told, wantReports = want, []selectionReport{want}
		}
		if !slices.Equal(reports, wantReports) {
			t.Errorf("%s: Java reports %+v, Go %+v", step.name, reports, wantReports)
		}
	}
	if len(r.buf) != 0 {
		t.Errorf("Java wrote %d unexpected bytes", len(r.buf))
	}
}

// A line break alone is as wide as nothing: its lines have no size, and core then takes the box of the texts, which the report keeps.
func TestSelectionOfALineBreak(t *testing.T) {
	nodes := selectionFixtures{{content: "alpha\n", frame: selectionBox(10, 20, 60, 20)}}
	steps := []selectionStep{
		{"select the word", selectionWord, 15, 25},
		{"move its start past its end, over the line break", selectionStart, 69, 25},
	}
	want := []selectionReport{
		{text: "alpha", box: nodes[0].frame, ranges: "1:0-5", lines: selectionBox(10, 20, 50, 20), focus: selectionBox(60, 20, 0, 20)},
		{text: "\n", box: nodes[0].frame, ranges: "1:5-6", focus: selectionBox(60, 20, 0, 20)},
	}
	r := reader{runSelectionFixture(t, driver.Point{X: 8, Y: 16}, driver.Point{X: 20, Y: 40}, nodes, steps)}
	for i, step := range steps {
		_, _ = r.byte(), r.str()
		_, _ = r.u32(), r.u32()
		if got := readSelectionReports(&r); !slices.Equal(got, want[i:i+1]) {
			t.Errorf("%s: Java reports %+v, want %+v", step.name, got, want[i])
		}
	}
}

// An area shown scaled selects what is under the finger, and reports its selection in its own coordinates.
func TestSelectionInAScaledArea(t *testing.T) {
	nodes := selectionFixtures{
		{content: "first line", frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 100, Height: 20}}},
		{content: "second line", frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 50}, Size: driver.Size{Width: 110, Height: 20}}},
	}
	// Shown from the host's corner at twice its size, the area's 85, 25 and 70, 55 are at 210, 130 and 180, 190 in the host.
	steps := []selectionStep{
		{"scale", selectionScale, 2, 0},
		{"select a word", selectionWord, 210 - 20, 130 - 40},
		{"extend to the second line", selectionEnd, 180 - 20, 190 - 40},
	}
	want := []string{"", "line", "line\nsecond"}
	out := runSelectionFixture(t, driver.Point{X: 8, Y: 16}, driver.Point{X: 20, Y: 40}, nodes, steps)
	r := reader{out}
	for i, step := range steps {
		_ = r.byte()
		if got := r.str(); got != want[i] {
			t.Errorf("%s: selected %q, want %q", step.name, got, want[i])
		}
		for range nodes {
			_, _ = r.u32(), r.u32()
		}
		reports := readSelectionReports(&r)
		if i == 0 {
			continue
		}
		report := selectionReport{text: want[i], box: nodes[0].frame, ranges: "1:6-10", lines: selectionBox(70, 20, 40, 20), focus: selectionBox(110, 20, 0, 20)}
		if i == 2 {
			report.box.Size = driver.Size{Width: 110, Height: 50}
			report.ranges, report.lines, report.focus = "1:6-10 2:0-6", selectionBox(10, 20, 100, 50), selectionBox(70, 50, 0, 20)
		}
		if wantReports := []selectionReport{report}; !slices.Equal(reports, wantReports) {
			t.Errorf("%s: reports %+v, want %+v", step.name, reports, wantReports)
		}
	}
}

func TestSelectionRefreshReportsChanges(t *testing.T) {
	nodes := selectionFixtures{
		{content: "first line", frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 100, Height: 20}}},
		{content: "second line", frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 50}, Size: driver.Size{Width: 110, Height: 20}}},
	}
	steps := []selectionStep{
		{"select first word", selectionWord, 25, 25},
		{"outer scroll keeps area-relative extent", selectionOuterScroll, 0, -30},
		{"inner shift moves extent in area", selectionInnerShift, 5, 15},
		{"detach clears and reports empty", selectionDetach, 0, 0},
	}
	wantReports := [][]selectionReport{
		{{text: "first", box: selectionBox(10, 20, 100, 20), ranges: "1:0-5", lines: selectionBox(10, 20, 50, 20), focus: selectionBox(60, 20, 0, 20)}},
		nil,
		{{text: "first", box: selectionBox(15, 35, 100, 20), ranges: "1:0-5", lines: selectionBox(15, 35, 50, 20), focus: selectionBox(65, 35, 0, 20)}},
		{{text: "", box: driver.Bounds{}}},
	}
	out := runSelectionFixture(t, driver.Point{X: 8, Y: 16}, driver.Point{X: 20, Y: 40}, nodes, steps)
	r := reader{out}
	for i, step := range steps {
		_ = r.byte()
		_ = r.str()
		for range nodes {
			_, _ = r.u32(), r.u32()
		}
		got := readSelectionReports(&r)
		if !slices.Equal(got, wantReports[i]) {
			t.Errorf("%s: Java reports %+v, want %+v", step.name, got, wantReports[i])
		}
	}
	if len(r.buf) != 0 {
		t.Errorf("Java wrote %d unexpected bytes", len(r.buf))
	}
}

func TestSelectionHandles(t *testing.T) {
	runJavaAlgorithm(t, "selection", "HandleCheck", nil, "Selection", "LineBoxes", "WordBreak", "Protocol", "TextCopy", "SelectionColors", "TextMagnifier")
}

// TestSelectionMagnifier checks that the system's magnifier follows the caret a finger moves and goes with what ends the drag: a lift, a cancel, a clear, a hidden or removed view and a paused window.
func TestSelectionMagnifier(t *testing.T) {
	runJavaAlgorithm(t, "selection", "MagnifierCheck", nil, "Selection", "LineBoxes", "WordBreak", "Protocol", "TextCopy", "SelectionColors", "TextMagnifier")
}

func TestSelectionProcessTextToolbar(t *testing.T) {
	out := runJavaAlgorithm(t, "selection", "ProcessTextCheck", nil, "Selection", "LineBoxes", "WordBreak", "Protocol", "TextCopy", "SelectionColors", "TextMagnifier")
	r := reader{out}

	if action, mime, flags := r.str(), r.str(), r.u32(); action != "android.intent.action.PROCESS_TEXT" || mime != "text/plain" || flags != 0 {
		t.Fatalf("query intent = (%q, %q, %d), want (PROCESS_TEXT, text/plain, 0)", action, mime, flags)
	}

	const typeFloating = 1
	if modeType := r.u32(); modeType != typeFloating {
		t.Fatalf("ActionMode type = %d, want %d (TYPE_FLOATING)", modeType, typeFloating)
	}

	type menuItem struct {
		group, id, order, showAsAction uint32
		title                          string
	}
	nItems := int(r.u32())
	items := make([]menuItem, nItems)
	for i := range items {
		items[i] = menuItem{r.u32(), r.u32(), r.u32(), r.u32(), r.str()}
	}
	wantItems := []menuItem{
		{0, 1, 0, 0, "res:1"}, // android.R.id.copy
		{0, 2, 1, 0, "res:2"}, // android.R.id.selectAll
		{1, 0, 100, 1, "Translate"},
		{1, 0, 101, 1, "Dictionary"},
		{1, 0, 102, 1, "Own Action"},
	}
	if !slices.Equal(items, wantItems) {
		t.Fatalf("toolbar menu items =\n  %v\nwant\n  %v", items, wantItems)
	}

	handledTranslate := r.byte() != 0
	finishedAfterTranslate := r.byte() != 0
	handledDictionary := r.byte() != 0
	handledOwn := r.byte() != 0
	missingOk := r.byte() != 0
	deniedOk := r.byte() != 0
	if !handledTranslate || !finishedAfterTranslate || !handledDictionary || !handledOwn {
		t.Fatalf("click outcomes = (translate=%t finished=%t dict=%t own=%t), want all true",
			handledTranslate, finishedAfterTranslate, handledDictionary, handledOwn)
	}
	if missingOk || deniedOk {
		t.Fatalf("failed launches returned (missing=%t denied=%t), want false", missingOk, deniedOk)
	}

	type launchedIntent struct {
		action, mime, pkg, cls, text string
		readonly                     bool
		flags                        uint32
	}
	nLaunched := int(r.u32())
	launched := make([]launchedIntent, nLaunched)
	for i := range launched {
		launched[i] = launchedIntent{r.str(), r.str(), r.str(), r.str(), r.str(), r.byte() != 0, r.u32()}
	}
	const flagNewTask = 0x10000000
	wantLaunched := []launchedIntent{
		{
			action:   "android.intent.action.PROCESS_TEXT",
			mime:     "text/plain",
			pkg:      "com.google.android.apps.translate",
			cls:      "com.google.android.apps.translate.TranslateActivity",
			text:     "alpha",
			readonly: true,
			flags:    0,
		},
		{
			action:   "android.intent.action.PROCESS_TEXT",
			mime:     "text/plain",
			pkg:      "com.example.allowed",
			cls:      "com.example.allowed.AllowedActivity",
			text:     "alpha beta",
			readonly: true,
			flags:    0,
		},
		{
			action:   "android.intent.action.PROCESS_TEXT",
			mime:     "text/plain",
			pkg:      "dev.oneo.nsgo.test",
			cls:      "dev.oneo.nsgo.test.InternalActivity",
			text:     "gamma",
			readonly: true,
			flags:    flagNewTask,
		},
	}
	if !slices.Equal(launched, wantLaunched) {
		t.Fatalf("launched intents =\n  %+v\nwant\n  %+v", launched, wantLaunched)
	}
	if len(r.buf) != 0 {
		t.Errorf("Java wrote %d unexpected bytes", len(r.buf))
	}
}

func TestSelectionWordBoundariesAndCharacterUnderPress(t *testing.T) {
	fixture := func(content string, x, y driver.Points) selectionFixture {
		return selectionFixture{content, driver.Bounds{
			Origin: driver.Point{X: x, Y: y},
			Size:   driver.Size{Width: driver.Points(len(utf16.Encode([]rune(content))) * 10), Height: 20},
		}}
	}
	nodes := selectionFixtures{
		fixture("alpha   beta", 0, 0),
		fixture("https://git.demo.io/org/sample-tool", 0, 30),
		fixture("composer_rich.go pi=3.14 don't", 0, 60),
		fixture("scheme:name a🚀b next\uFFFCrow", 0, 90),
	}
	steps := []selectionStep{
		// Trailing half of final 'a' in "alpha" (index 4: [40,50)); nearest caret is 5 (' '), must still select "alpha".
		{"trailing half of word", selectionWord, 48, 5},
		// Leading half of first space (index 5: [50,60)); must select the whole horizontal space run "   ".
		{"horizontal space run", selectionWord, 51, 5},
		// Trailing half of 'd' in "demo" inside URL (index 12..16).
		{"url domain segment", selectionWord, 128, 35},
		// Trailing half of "https" before ':' (index 4: [40,50)).
		{"url scheme before colon", selectionWord, 48, 35},
		// Colon itself (index 5: [50,60)).
		{"url colon", selectionWord, 54, 35},
		// Filename stem before '.' ("composer_rich", index 0..13).
		{"filename stem", selectionWord, 128, 65},
		// Filename extension after '.' ("go", index 14..16).
		{"filename ext", selectionWord, 148, 65},
		// Decimal stays whole ("3.14", index 20..24; '.' is at index 21: [210,220)).
		{"decimal dot stays whole", selectionWord, 214, 65},
		// Contraction stays whole ("don't", index 25..30).
		{"contraction stays whole", selectionWord, 285, 65},
		// Colon split in "scheme:name" ("scheme" 0..6, ":" 6..7, "name" 7..11).
		{"colon left", selectionWord, 58, 95},
		{"colon right", selectionWord, 78, 95},
		// Trailing half of surrogate-pair emoji 🚀 (UTF-16 13..15, box [130,150)).
		{"trailing half of emoji", selectionWord, 148, 95},
		// Inline attachment rune U+FFFC (UTF-16 21..22, box [210,220)).
		{"inline attachment", selectionWord, 218, 95},
		// Word immediately after attachment ("row", UTF-16 22..25).
		{"word after attachment", selectionWord, 228, 95},
	}
	wantText := []string{
		"alpha",
		"   ",
		"demo",
		"https",
		":",
		"composer_rich",
		"go",
		"3.14",
		"don't",
		"scheme",
		"name",
		"🚀",
		"", // attachment with no Copy text copies as empty string, though range is [21,22)
		"row",
	}
	out := runSelectionFixture(t, driver.Point{X: 4, Y: 8}, driver.Point{X: 10, Y: 20}, nodes, steps)
	r := reader{out}
	var model driver.SelectionModel
	for i, step := range steps {
		model.SelectWordAt(nodes, driver.Point{X: step.x, Y: step.y})
		empty, copied := r.byte() != 0, r.str()
		var ranges []driver.SelectionRange
		for j := range nodes {
			from, to := int(r.u32()), int(r.u32())
			if from < to {
				ranges = append(ranges, driver.SelectionRange{Text: j, Start: from, End: to})
			}
		}
		_ = readSelectionReports(&r)
		if want := model.IsEmpty(); empty != want {
			t.Errorf("%s: Java empty %t, Go %t", step.name, empty, want)
		}
		if want := model.Text(nodes); copied != want {
			t.Errorf("%s: Java copied %q, Go %q", step.name, copied, want)
		}
		if copied != wantText[i] {
			t.Errorf("%s: copied %q, want %q", step.name, copied, wantText[i])
		}
		if want := model.Ranges(nodes); !slices.Equal(ranges, want) {
			t.Errorf("%s: Java ranges %v, Go %v", step.name, ranges, want)
		}
	}
	if len(r.buf) != 0 {
		t.Errorf("Java wrote %d unexpected bytes", len(r.buf))
	}
}
