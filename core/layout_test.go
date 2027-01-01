package core

import (
	"bytes"
	"fmt"
	"log"
	"math"
	"math/rand"
	goruntime "runtime"
	"strings"
	"testing"
	"weak"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func wantFrames(t *testing.T, h *host, cases map[string]Bounds) {
	t.Helper()
	for id, want := range cases {
		if got := h.find(id).frame; got != want {
			t.Errorf("%s = %v, want %v", id, got, want)
		}
	}
}

func TestGridTracksAndPlacement(t *testing.T) {
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		return View{Style: Style{
			Display:             DisplayGrid,
			GridTemplateColumns: "100px 1fr 2fr",
			GridAutoRows:        "50px",
			RowGap:              10,
		}, TestID: "grid", Children: []Node{
			View{Style: Style{GridColumn: GridLines{Start: GridSpan(2)}}, TestID: "wide"},
			View{TestID: "auto"},
			View{Style: Style{GridColumn: GridLines{Start: GridLine(-2), End: GridLine(-1)}}, TestID: "last"},
			View{Style: Style{GridRow: GridLines{Start: GridLine(3)}, GridColumn: GridLines{Start: GridLine(1)},
				JustifySelf: AlignCenter, Width: Pt(40)}, TestID: "placed"},
		}}
	})
	h.commit()
	wantFrames(t, h, map[string]Bounds{
		"grid":   {Size: Size{Width: 400, Height: 170}},
		"wide":   {Origin: Point{X: 0, Y: 0}, Size: Size{Width: 200, Height: 50}},
		"auto":   {Origin: Point{X: 200, Y: 0}, Size: Size{Width: 200, Height: 50}},
		"last":   {Origin: Point{X: 200, Y: 60}, Size: Size{Width: 200, Height: 50}},
		"placed": {Origin: Point{X: 30, Y: 120}, Size: Size{Width: 40, Height: 50}},
	})
}

func TestGridRepeatAndNamedLines(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 100}, func(cx *Scope) Node {
		return View{Style: Style{
			Display:             DisplayGrid,
			GridTemplateColumns: "[start] repeat(auto-fill, 100px) [end]",
			GridTemplateRows:    "40px",
		}, Children: []Node{
			View{Style: Style{GridColumn: GridLines{Start: GridNamed("start", 0), End: GridNamed("end", 0)}},
				TestID: "span"},
		}}
	})
	h.commit()
	wantFrames(t, h, map[string]Bounds{"span": {Origin: Point{X: 0, Y: 0}, Size: Size{Width: 300, Height: 40}}})
}

func TestBlockAutoMarginsAndCollapsing(t *testing.T) {
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		return View{Style: Style{Display: DisplayBlock, Width: Pt(300)}, Children: []Node{
			View{Style: Style{Display: DisplayBlock, Width: Pt(100), Height: Pt(20), AutoMargin: SidesHorizontal},
				TestID: "centered"},
			View{Style: Style{Display: DisplayBlock, Height: Pt(10), Margin: Edges{Bottom: 20}}, TestID: "first"},
			// Adjoining vertical margins collapse to the larger.
			View{Style: Style{Display: DisplayBlock, Height: Pt(10), Margin: Edges{Top: 30}}, TestID: "second"},
		}}
	})
	h.commit()
	wantFrames(t, h, map[string]Bounds{
		"centered": {Origin: Point{X: 100, Y: 0}, Size: Size{Width: 100, Height: 20}},
		"first":    {Origin: Point{X: 0, Y: 20}, Size: Size{Width: 300, Height: 10}},
		"second":   {Origin: Point{X: 0, Y: 60}, Size: Size{Width: 300, Height: 10}},
	})
}

func TestFlexAutoMarginCenters(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		return View{Style: Style{Direction: Row, Height: Pt(100)}, Children: []Node{
			View{Style: Style{Width: Pt(50), Height: Pt(20), AutoMargin: SidesAll}, TestID: "box"},
		}}
	})
	h.commit()
	wantFrames(t, h, map[string]Bounds{"box": {Origin: Point{X: 75, Y: 40}, Size: Size{Width: 50, Height: 20}}})
}

func TestRightToLeft(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		return View{Style: Style{Direction: Row, Padding: Edges{Left: 10}}, Children: []Node{
			View{Style: Style{Width: Pt(50), Height: Pt(10)}, TestID: "first"},
			View{Style: Style{Width: Pt(50), Height: Pt(10), Margin: Edges{Left: 5}}, TestID: "second"},
		}}
	})
	h.commit()
	wantFrames(t, h, map[string]Bounds{
		"first":  {Origin: Point{X: 10, Y: 0}, Size: Size{Width: 50, Height: 10}},
		"second": {Origin: Point{X: 65, Y: 0}, Size: Size{Width: 50, Height: 10}},
	})
	// Right to left, a row starts at the right and left and right swap.
	h.tree.SetEnvironment(Environment{RTL: true})
	h.commit()
	wantFrames(t, h, map[string]Bounds{
		"first":  {Origin: Point{X: 140, Y: 0}, Size: Size{Width: 50, Height: 10}},
		"second": {Origin: Point{X: 85, Y: 0}, Size: Size{Width: 50, Height: 10}},
	})
}

func TestOverflowHiddenKeepsScrollContent(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return Scroll{Style: Style{Height: Pt(100)}, TestID: "scroll", Children: []Node{
			View{Style: Style{Height: Pt(50), Overflow: Hidden}, Children: []Node{
				View{Style: Style{Height: Pt(500)}},
			}},
			View{Style: Style{Height: Pt(80), BoxSizing: ContentBox, Padding: Edges{Top: 10}}},
		}}
	})
	h.commit()
	// The clipped child's overflow does not count; content-box sizing adds
	// the padding to the second child's height.
	if got := h.find("scroll").scroll.content; got != (Size{Width: 100, Height: 140}) {
		t.Errorf("content = %v, want 100x140", got)
	}
}

// Insets scroll with the content, so what fits between them does not fill the
// view, while what does not fit keeps its size.
func TestScrollContentStopsAtItsInsets(t *testing.T) {
	var height *Signal[Points]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		height = NewSignal(cx, Points(40))
		return Scroll{Style: Style{Height: Pt(100)}, TestID: "scroll",
			Behavior: ScrollBehavior{ContentInset: Edges{Top: 30}}, Children: []Node{
				View{StyleFunc: func() Style { return Style{Height: Pt(height.Get())} }},
			}}
	})
	content := func(b *driver.MountBatch) driver.Size {
		t.Helper()
		for _, it := range b.Items {
			if it.Kind == driver.ItemScrollContent {
				return it.Size
			}
		}
		t.Fatal("no content size sent")
		return driver.Size{}
	}
	if got, want := content(h.commit()), (driver.Size{Width: 100, Height: 70}); got != want {
		t.Fatalf("fitting content = %v, want %v", got, want)
	}
	height.Set(90)
	if got, want := content(h.commit()), (driver.Size{Width: 100, Height: 90}); got != want {
		t.Fatalf("taller content = %v, want %v", got, want)
	}
}

func TestGridTracksValid(t *testing.T) {
	for _, g := range []GridTracks{"", "1fr", "repeat(3, minmax(0, 1fr))", "[a] 10px [b] fit-content(20%)"} {
		if !g.Valid() {
			t.Errorf("%q is not valid", g)
		}
	}
	if GridTracks("1 fr banana").Valid() {
		t.Error(`"1 fr banana" is valid`)
	}
}

// TestGridMeasuresTextAtItsContentWidth is a table cell's case: a padded
// text in an auto-sized grid track. The track's width is its border box;
// measuring the text at that width lets it fit one line, while drawing it
// in the content box wraps it to two, overflowing the row.
func TestGridMeasuresTextAtItsContentWidth(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		return View{Style: Style{Display: DisplayGrid, GridTemplateColumns: "1fr 100px"}, Children: []Node{
			Text{Content: "aaaa bbbb", Style: Style{Padding: All(10), FontSize: 17}, TestID: "cell"},
			View{Style: Style{GridColumn: GridLines{Start: GridLine(2)}, Height: Pt(10)}},
		}}
	})
	h.commit()
	// Two 40.8 pt lines of the approximate 17 pt font, in 20 pt of padding.
	if got := h.find("cell").frame.Size.Height; got != 61 {
		t.Errorf("cell height = %v, want 61: the text wraps to two lines at its content width", got)
	}
}

// TestGridBaselineRowsOfWrappingTexts is a history list's case (#280): rows of a title, a smaller status and a message in a baseline-aligned grid. A row aligns its texts by their first baselines; a text that wraps at its min-content width must not push its row's other cells down by its wrapped height.
func TestGridBaselineRowsOfWrappingTexts(t *testing.T) {
	for name, rows := range map[string][][3]string{
		"latin":    {{"Optimize app data", "skipped", "Safari is running"}, {"Flush DNS cache", "done", "Flushed"}, {"Reset QuickLook", "done", "Reset"}},
		"cjk":      {{"优化应用数据库", "已跳过", "Safari 仍在运行"}, {"刷新 DNS 缓存", "完成", "已刷新"}, {"重置快速查看", "完成", "已重置"}},
		"one word": {{"Alpha", "ok", "Beta"}, {"Gamma", "ok", "Delta"}, {"Epsilon", "ok", "Zeta"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t, Size{Width: 600, Height: 300}, func(cx *Scope) Node {
				var cells []Node
				for r, row := range rows {
					for c, content := range row {
						size := Points(15)
						if c == 1 {
							size = 12
						}
						cells = append(cells, Text{TestID: fmt.Sprintf("r%dc%d", r, c), Content: content, Style: Style{FontSize: size}})
					}
				}
				return View{Style: Style{Display: DisplayGrid, GridTemplateColumns: "max-content max-content 1fr",
					ColumnGap: 12, RowGap: 8, AlignItems: AlignBaseline}, Children: cells}
			})
			drawn := drawnBaselines{}
			drawn.take(h.commit())
			var prevBottom Points
			for r := range rows {
				top, bottom := Points(math.MaxFloat32), Points(0)
				for c := range 3 {
					f := h.find(fmt.Sprintf("r%dc%d", r, c)).frame
					top, bottom = min(top, f.Origin.Y), max(bottom, f.Origin.Y+f.Size.Height)
					if c > 0 {
						if a, b := drawn.of(h, fmt.Sprintf("r%dc0", r)), drawn.of(h, fmt.Sprintf("r%dc%d", r, c)); math.Abs(float64(a-b)) > 1.01 {
							t.Errorf("row %d: the baseline of cell %d is at %v, that of cell 0 at %v", r, c, b, a)
						}
					}
				}
				if r > 0 && top != prevBottom+8 {
					t.Errorf("row %d starts at %v, want %v: the row before ends at %v plus the gap", r, top, prevBottom+8, prevBottom)
				}
				prevBottom = bottom
			}
		})
	}
}

// A row of cells, the first a fixed size or its content's, holding a
// text that the signal it returns sets.
func cellRow(t *testing.T, fixed bool) (*host, *Signal[string]) {
	var value *Signal[string]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		value = NewSignal(cx, "9.07")
		cell := Style{Padding: All(4)}
		if fixed {
			cell.Width, cell.Height = Pt(56), Pt(24)
		}
		return View{TestID: "row", Style: Style{Direction: Row, Gap: 8}, Children: []Node{
			View{TestID: "cell", Style: cell, Children: []Node{Text{TestID: "value", ContentFunc: value.Get}}},
			View{TestID: "next", Style: Style{Width: Pt(40), Height: Pt(20)}},
		}}
	})
	h.commit()
	return h, value
}

// resolved resolves what changed, as a commit does first, so the test
// can see what that marked for layout.
func (h *host) resolved() { h.tree.resolve(h.tree.view, textFields{}, false) }

func TestAChangeInAFixedCellLaysOutTheCellAlone(t *testing.T) {
	var value *Signal[string]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		value = NewSignal(cx, "9.07")
		return View{TestID: "row", Style: Style{Direction: Row, Gap: 8}, Children: []Node{
			// AlignStart lets the text take its own width so changing it relayouts the cell.
			View{TestID: "cell", Style: Style{Width: Pt(56), Height: Pt(24), Padding: All(4), AlignItems: AlignStart},
				Children: []Node{Text{TestID: "value", ContentFunc: value.Get}}},
			View{TestID: "next", Style: Style{Width: Pt(40), Height: Pt(20)}},
		}}
	})
	h.commit()
	w0 := h.find("value").frame.Size.Width
	value.Set("10.14") // wider, and still inside the cell
	h.resolved()
	if h.tree.view.layoutDirty || h.find("row").layoutDirty {
		t.Fatal("a change inside a fixed cell marked the views around it")
	}
	if !h.find("cell").queued {
		t.Fatal("the cell is not laid out on its own")
	}
	got := kinds(h.commit())
	if got[driver.ItemText] != 1 || got[driver.ItemFrame] != 1 || len(got) != 2 {
		t.Errorf("items %v, want the text and its frame alone", got)
	}
	if h.find("value").frame.Size.Width <= w0 {
		t.Error("the text did not grow inside the fixed cell")
	}
}

func TestAStretchedTextInAFixedCellLaysNothingOut(t *testing.T) {
	h, value := cellRow(t, true)
	value.Set("10.14") // wider, still within the stretched width
	h.resolved()
	if h.tree.view.layoutDirty || h.find("row").layoutDirty || h.find("cell").queued || h.find("value").layoutDirty {
		t.Fatal("a stretched text that stays inside its fixed cell marked layout")
	}
	if got := kinds(h.commit()); got[driver.ItemText] != 1 || len(got) != 1 {
		t.Errorf("items %v, want the text's alone", got)
	}
}

func TestATextThatMeasuresAsBeforeLaysNothingOut(t *testing.T) {
	h, value := cellRow(t, false)
	value.Set("9.14") // as wide: the approximate engine's characters are
	h.resolved()
	if h.tree.view.layoutDirty || h.find("cell").layoutDirty || h.find("value").layoutDirty {
		t.Fatal("a text that measures as before marked layout")
	}
	if got := kinds(h.commit()); got[driver.ItemText] != 1 || len(got) != 1 {
		t.Errorf("items %v, want the text's alone", got)
	}
	value.Set("+9.14")
	h.resolved()
	if !h.tree.view.layoutDirty {
		t.Fatal("a wider text in a cell of its size laid nothing out")
	}
	if w := h.find("cell").frame.Size.Width; h.commit() != nil && h.find("cell").frame.Size.Width <= w {
		t.Error("the cell did not grow with its text")
	}
}

func TestARestyledFixedCellLaysOutItsParent(t *testing.T) {
	var wide *Signal[bool]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		wide = NewSignal(cx, false)
		return View{TestID: "row", Style: Style{Direction: Row}, Children: []Node{
			View{TestID: "cell", StyleFunc: func() Style {
				w := Points(56)
				if wide.Get() {
					w = 100
				}
				return Style{Width: Pt(w), Height: Pt(24)}
			}},
			View{TestID: "next", Style: Style{Width: Pt(40), Height: Pt(20)}},
		}}
	})
	h.commit()
	wide.Set(true)
	h.commit()
	if x := h.find("next").frame.Origin.X; x != 100 {
		t.Errorf("the cell after a resized fixed cell is at %v, want 100", x)
	}
}

func TestAFixedCellWhoseOverflowChangesLaysOutItsParent(t *testing.T) {
	var tall *Signal[bool]
	h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
		tall = NewSignal(cx, false)
		return Scroll{TestID: "scroll", Children: []Node{
			View{TestID: "cell", Style: Style{Width: Pt(100), Height: Pt(50)}, Children: []Node{
				View{StyleFunc: func() Style {
					h := Points(20)
					if tall.Get() {
						h = 900
					}
					return Style{Height: Pt(h)}
				}},
			}},
		}}
	})
	h.commit()
	tall.Set(true)
	h.commit()
	if c := h.find("scroll").scroll.content.Height; c != 900 {
		t.Errorf("the scroll view's content is %v tall, want the overflow's 900", c)
	}
}

func TestAModalInsideAFixedViewShows(t *testing.T) {
	var open *Signal[bool]
	h := newHost(t, Size{Width: 320, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, false)
		// The view is a relayout boundary; the root places the modal.
		return View{Style: Style{Width: Pt(320), Height: Pt(200), Padding: All(10)}, Children: []Node{
			Input{Style: Style{Width: Pt(300), Height: Pt(40)}},
			Show{When: open.Get, Then: func(*Scope) Node {
				return Modal{TestID: "modal", Style: Style{Background: RGB(0xff0000)}}
			}},
		}}
	})
	h.commit()
	open.Set(true)
	h.commit()
	if f := h.find("modal").frame; f.Size != (Size{Width: 320, Height: 200}) {
		t.Errorf("the modal is laid out at %v, want the surface's size", f)
	}
}

func TestNestedRelayoutBoundariesBothLayOut(t *testing.T) {
	var a, x *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node {
		a, x = NewSignal(cx, Points(10)), NewSignal(cx, Points(0))
		inner := View{Style: Style{Width: Pt(100), Height: Pt(100)}, Children: []Node{
			View{TestID: "dot", StyleFunc: func() Style {
				return Style{Position: Absolute, Left: Pt(x.Get()), Width: Pt(1), Height: Pt(1)}
			}},
		}}
		return View{Style: Style{Width: Pt(300), Height: Pt(300)}, Children: []Node{
			View{Style: Style{Width: Pt(200), Height: Pt(200)}, Children: []Node{inner}},
			View{StyleFunc: func() Style { return Style{Width: Pt(a.Get()), Height: Pt(10)} }},
		}}
	})
	h.commit()
	h.root.Batch(func() {
		x.Set(50)
		a.Set(20)
	})
	// The commit checks itself against a full layout (CheckCommits).
	h.commit()
}

// Relayout boundaries laid out on their own are freed once removed: the queue of boundaries keeps none it has laid out, so views shown and hidden again and again do not each stay behind in its unused slots.
func TestRemovedRelayoutBoundariesAreFreed(t *testing.T) {
	var shown *Signal[bool]
	var x *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node {
		shown, x = NewSignal(cx, true), NewSignal(cx, Points(0))
		boundary := func(id string) Node {
			return View{TestID: id, Style: Style{Width: Pt(100), Height: Pt(100)}, Children: []Node{
				View{StyleFunc: func() Style {
					return Style{Position: Absolute, Left: Pt(x.Get()), Width: Pt(1), Height: Pt(1)}
				}},
			}}
		}
		return View{Children: []Node{
			Show{When: shown.Get, Then: func(*Scope) Node {
				return Group{boundary("a"), boundary("b")}
			}},
		}}
	})
	h.commit()
	x.Set(50) // lays a and b out on their own
	h.commit()
	a, b := weak.Make(h.find("a")), weak.Make(h.find("b"))
	for _, on := range []bool{false, true, false} {
		shown.Set(on)
		h.commit()
	}
	goruntime.GC()
	if a.Value() != nil || b.Value() != nil {
		t.Fatal("a boundary removed two showings ago stays in memory")
	}
	goruntime.KeepAlive(h.tree)
}

func TestLayoutRoundsToDevicePixels(t *testing.T) {
	const ratio = 2.625
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Style: Style{AlignItems: AlignStart}, Children: []Node{
			View{Style: Style{Margin: Edges{Top: 4}, Height: Pt(30)}, TestID: "scroll", Children: []Node{
				View{Style: Style{Height: Pt(30), Width: Pt(30), BorderWidth: 1}, TestID: "chip"},
			}},
			View{Style: Style{Height: Pt(28.2)}, TestID: "row"},
		}}
	})
	h.tree.SetEnvironment(Environment{PixelRatio: ratio})
	h.commit()
	onPixels := func(v Points) bool {
		p := float64(v) * ratio
		return p-float64(int(p+0.5)) < 1e-3 && float64(int(p+0.5))-p < 1e-3
	}
	for _, id := range []string{"scroll", "chip", "row"} {
		f := h.find(id).frame
		for _, v := range []Points{f.Origin.X, f.Origin.Y, f.Size.Width, f.Size.Height} {
			if !onPixels(v) {
				t.Errorf("%s = %v, off the device pixels", id, f)
			}
		}
	}
	// 4 points down is 10.5 pixels: the scroll view and the chip as tall
	// as it are one height, not a pixel apart.
	if s, c := h.find("scroll").frame.Size.Height, h.find("chip").frame.Size.Height; s != c {
		t.Errorf("scroll view %v tall, chip %v", s, c)
	}
}

func TestTextRoundsUpToADevicePixel(t *testing.T) {
	for _, c := range []struct {
		p     Points
		ratio float32
		want  Points
	}{
		{56 / 2.625, 2.625, 56 / 2.625},
		{21.4, 2.625, 57 / 2.625},
		{20.5, 1, 21},
		{20, 1, 20},
		{20.25, 2, 20.5},
	} {
		if got := ceil(c.p, c.ratio); float64(got)*float64(c.ratio)-float64(c.want)*float64(c.ratio) > 1e-3 ||
			float64(c.want)*float64(c.ratio)-float64(got)*float64(c.ratio) > 1e-3 {
			t.Errorf("ceil(%v, %v) = %v, want %v", c.p, c.ratio, got, c.want)
		}
	}
}

// fixedEngine measures every text at one size, as a platform's engine reports what its layout measured, fractions kept.
type fixedEngine struct{ size Size }

func (e fixedEngine) Prepare(t *driver.AttributedText) driver.PreparedText {
	return fixedText{ApproxTextEngine{}.Prepare(t), e.size}
}

type fixedText struct {
	driver.PreparedText
	size Size
}

func (f fixedText) Measure(Points) Size { return f.size }

// TestAMeasuredTextRoundsUpToADevicePixel is the text engines' contract: they return the fractional size they measured, and the core alone rounds it up, to a device pixel rather than a whole point.
func TestAMeasuredTextRoundsUpToADevicePixel(t *testing.T) {
	for _, c := range []struct {
		ratio  float32
		pixels Size // the frame's size in device pixels
	}{
		{1, Size{Width: 101, Height: 21}},
		{1.5, Size{Width: 151, Height: 31}},
		{2, Size{Width: 201, Height: 41}},
		{3, Size{Width: 301, Height: 61}},
	} {
		h := newHost(t, Size{Width: 400, Height: 400}, nil)
		h.tree = NewTree(h.root, fixedEngine{Size{Width: 100.2, Height: 20.3}})
		h.tree.Resize(Size{Width: 400, Height: 400}, Geometry{})
		h.tree.Mount(func(cx *Scope) Node {
			return View{Style: Style{AlignItems: AlignStart}, Children: []Node{Text{TestID: "text", Content: "measured"}}}
		})
		h.tree.SetEnvironment(Environment{PixelRatio: c.ratio})
		h.commit()
		f := h.find("text").frame.Size
		if w, ht := float64(f.Width*Points(c.ratio)), float64(f.Height*Points(c.ratio)); math.Abs(w-float64(c.pixels.Width)) > 1e-3 || math.Abs(ht-float64(c.pixels.Height)) > 1e-3 {
			t.Errorf("at %v pixels a point, a text measured 100.2 by 20.3 is laid out %v, %v by %v pixels; want %v", c.ratio, f, w, ht, c.pixels)
		}
	}
}

func TestFramesMovedByWholePixelsAreNotSentAgain(t *testing.T) {
	const ratio = 2.625
	var top *Signal[Points]
	h := newHost(t, Size{Width: 200, Height: 2000}, func(cx *Scope) Node {
		top = NewSignal(cx, Points(0))
		rows := make([]Node, 40)
		for i := range rows {
			rows[i] = View{Style: Style{Height: Pt(28)}, Children: []Node{View{Style: Style{Height: Pt(10)}}}}
		}
		return View{Children: []Node{
			View{StyleFunc: func() Style { return Style{Margin: Edges{Top: top.Get()}} }, TestID: "box", Children: rows},
		}}
	})
	h.tree.SetEnvironment(Environment{PixelRatio: ratio})
	h.commit()
	box := h.find("box")
	for px := 1; px < 400; px++ {
		top.Set(Points(float32(px) / ratio))
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemFrame && it.ID != box.id && it.ID != box.parent.id {
				t.Fatalf("pixel %d: view %d's frame %v sent again", px, it.ID, it.Frame)
			}
		}
	}
}

// A parent moved by less than a 64th of a pixel must still re-round a
// child whose own fractional offset lands on another pixel.
func TestFractionalChildOffsetRoundsAgainWhenParentMoves(t *testing.T) {
	var gap *Signal[Points]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		gap = NewSignal(cx, Points(0.001))
		return View{Style: Style{Direction: Row, Width: Pt(100)}, Children: []Node{
			View{StyleFunc: func() Style { return Style{Width: Pt(gap.Get())} }},
			View{Children: []Node{
				View{Style: Style{Margin: Edges{Left: 0.487}, Width: Pt(10), Height: Pt(10)}},
			}},
		}}
	})
	h.commit()
	gap.Set(Points(0.007))
	h.commit()
}

// Incremental rounding must match a full layout for fractional moves of
// a parent and fractional offsets of its child.
func TestIncrementalRoundingMatchesFullOverFractionalOffsets(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for range 100 {
		inset := 0.48 + rng.Float32()*0.03
		var gap *Signal[Points]
		h := newHost(t, Size{Width: 100, Height: 20}, func(cx *Scope) Node {
			gap = NewSignal(cx, Points(0))
			return View{Style: Style{Direction: Row, Width: Pt(100)}, Children: []Node{
				View{StyleFunc: func() Style { return Style{Width: Pt(gap.Get())} }},
				View{Children: []Node{
					View{Style: Style{Margin: Edges{Left: Points(inset)}, Width: Pt(10), Height: Pt(10)}},
				}},
			}}
		})
		for range 10 {
			gap.Set(Points(rng.Float32() * 0.007))
			h.commit()
		}
	}
}

// TestFarEdgesRoundAgainWhenMovedByWholePixels is #809: a box 3,000,000 points tall, a DataTable's scroll extent, keeps its far edge on float32's quarter points, so moved by whole pixels from a half pixel at 3.5 pixels a point it rounds to another pixel count, and its frame must follow, as a full layout (CheckCommits) finds it.
func TestFarEdgesRoundAgainWhenMovedByWholePixels(t *testing.T) {
	const ratio = 3.5
	var top *Signal[Points]
	h := newHost(t, Size{Width: 200, Height: 800}, func(cx *Scope) Node {
		top = NewSignal(cx, Points(157.5/ratio))
		return View{Children: []Node{
			View{StyleFunc: func() Style { return Style{Height: Pt(top.Get())} }},
			View{Style: Style{AlignItems: AlignStart}, Children: []Node{
				View{Style: Style{Width: Pt(100), Height: Pt(3_000_000)}, Children: []Node{View{Style: Style{Height: Pt(3_000_000)}, TestID: "far"}}},
			}},
		}}
	})
	h.tree.SetEnvironment(Environment{PixelRatio: ratio})
	h.commit()
	for px := 1; px < 20; px++ {
		top.Set(Points((157.5 + float32(px)) / ratio))
		h.commit() // panics where the commit kept a frame a full layout rounds otherwise
	}
	if f := h.find("far").frame; f.Size.Height < 2_999_999 {
		t.Errorf("far = %v", f)
	}
}

func TestColumnFitsHeightAtItsItemsUsedWidth(t *testing.T) {
	h := newHost(t, Size{Width: 240, Height: 200}, func(*Scope) Node {
		return View{Style: Style{AlignItems: AlignEnd}, Children: []Node{
			View{Children: []Node{
				View{Style: Style{Width: Pt(80), Height: Pt(1)}},
				Text{TestID: "text", Content: "one two three", Style: Style{Width: Pct(50), FontSize: 10}},
			}},
			View{TestID: "next", Style: Style{Height: Pt(10)}},
		}}
	})
	h.commit()
	text, next := h.find("text").frame, h.find("next").frame
	if bottom := text.Origin.Y + text.Size.Height; bottom > next.Origin.Y {
		t.Fatalf("text ends at %v, next item starts at %v", bottom, next.Origin.Y)
	}
}

// TestAspectRatioFollowsTheClampedSize checks that a container measures a child of a definite size, a minimum or maximum on it and a ratio as large as it lays the child out, in every kind of container (#5957).
func TestAspectRatioFollowsTheClampedSize(t *testing.T) {
	containers := []struct {
		name  string
		style Style
	}{
		{"column", Style{AlignItems: AlignStart}},
		{"row", Style{Direction: Row, AlignItems: AlignStart}},
		{"block", Style{Display: DisplayBlock}},
		{"grid", Style{Display: DisplayGrid, AlignItems: AlignStart, JustifyItems: AlignStart}},
	}
	for _, c := range []struct {
		name  string
		outer FlexDirection
		child Style
		want  Size
	}{
		{"MaxWidth", Column, Style{Width: Pct(100), MaxWidth: Pt(420)}, Size{Width: 420, Height: 280}},
		{"MinWidth", Column, Style{Width: Pt(100), MinWidth: Pt(300)}, Size{Width: 300, Height: 200}},
		{"MaxHeight", Row, Style{Height: Pt(300), MaxHeight: Pt(90)}, Size{Width: 135, Height: 90}},
		{"MinHeight", Row, Style{Height: Pt(60), MinHeight: Pt(120)}, Size{Width: 180, Height: 120}},
	} {
		for _, container := range containers {
			t.Run(c.name+"/"+container.name, func(t *testing.T) {
				c.child.AspectRatio = 1.5
				h := newHost(t, Size{Width: 670, Height: 500}, func(*Scope) Node {
					return View{Style: Style{Direction: c.outer, AlignItems: AlignStretch}, Children: []Node{
						View{Style: container.style, Children: []Node{View{TestID: "child", Style: c.child}}},
						View{TestID: "next", Style: Style{Width: Pt(10), Height: Pt(10)}},
					}}
				})
				h.commit()
				next := Bounds{Origin: Point{Y: c.want.Height}, Size: Size{Width: 10, Height: 10}}
				if c.outer == Row {
					next.Origin = Point{X: c.want.Width}
				}
				wantFrames(t, h, map[string]Bounds{"child": {Size: c.want}, "next": next})
			})
		}
	}
}

// TestAspectRatioOnAFlexedItemTransfersMainToCrossSize checks that an item whose main size comes from flexing takes its auto cross size from its aspect ratio (#5827).
func TestAspectRatioOnAFlexedItemTransfersMainToCrossSize(t *testing.T) {
	for _, c := range []struct {
		name  string
		root  Style
		board Style
		want  Bounds
	}{
		{
			"column",
			Style{Width: Pt(500), Height: Pt(400), AlignItems: AlignCenter},
			Style{FlexGrow: 1, FlexShrink: Shrink(1), MinHeight: Pt(0), MaxWidth: Pct(100), AspectRatio: 1},
			Bounds{Origin: Point{X: 50}, Size: Size{Width: 400, Height: 400}},
		},
		{
			"row",
			Style{Width: Pt(500), Height: Pt(400), Direction: Row, AlignItems: AlignCenter},
			Style{FlexGrow: 1, FlexShrink: Shrink(1), MinWidth: Pt(0), MaxHeight: Pct(100), AspectRatio: 1},
			Bounds{Size: Size{Width: 500, Height: 400}},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, Size{Width: 500, Height: 400}, func(*Scope) Node {
				return View{Style: c.root, Children: []Node{View{TestID: "board", Style: c.board}}}
			})
			h.commit()
			wantFrames(t, h, map[string]Bounds{"board": c.want})
		})
	}
}

// TestATextShrinksInARowWithFlexShrink is the Sizes section of layout.md (#308): a growing text in a row shrinks below its one-line width and wraps by default, an unset minimum being 0 already. With FlexShrink: NoShrink it keeps its one-line width and overflows; AutoMinimum stops it at its widest word, as CSS's automatic minimum does.
func TestATextShrinksInARowWithFlexShrink(t *testing.T) {
	for _, c := range []struct {
		name  string
		style Style
		want  Size
	}{
		{"default", Style{FlexGrow: 1}, Size{Width: 20, Height: 96}},
		{"NoShrink", Style{FlexGrow: 1, FlexShrink: NoShrink}, Size{Width: 114, Height: 12}},
		{"AutoMinimum", Style{FlexGrow: 1, MinWidth: AutoMinimum}, Size{Width: 24, Height: 48}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
				return View{Style: Style{Direction: Row, Gap: 10, AlignItems: AlignStart, FontSize: 10}, Children: []Node{
					View{Style: Style{Width: Pt(70), Height: Pt(10)}},
					Text{Content: "aaaa bbbb cccc dddd", Style: c.style, TestID: "text"},
				}}
			})
			h.commit()
			if got := h.find("text").frame.Size; got != c.want {
				t.Errorf("text = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNestedScrollAndListShrinkInsidePlainAndGrowingViews(t *testing.T) {
	t.Run("scroll inside plain and FlexGrow wrappers leaves sibling headers intact", func(t *testing.T) {
		h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
			return View{Children: []Node{
				// No FlexShrink: NoShrink needed on header or footer.
				View{TestID: "header", Style: Style{Padding: Symmetric(10, 0)}, Children: []Node{
					View{TestID: "tabs", Style: Style{Height: Pt(36)}},
				}},
				View{TestID: "outer", Style: Style{FlexGrow: 1}, Children: []Node{
					View{TestID: "inner", Children: []Node{
						Scroll{TestID: "scroll", Style: Style{FlexGrow: 1}, Children: []Node{
							View{Style: Style{Height: Pt(1200)}},
						}},
					}},
				}},
				View{TestID: "footer", Style: Style{Height: Pt(44)}},
			}}
		})
		h.commit()
		if got := h.find("header").frame.Size.Height; got != 56 {
			t.Fatalf("header height = %v, want 56", got)
		}
		if got := h.find("tabs").frame.Size.Height; got != 36 {
			t.Fatalf("tabs height = %v, want 36", got)
		}
		if got := h.find("footer").frame.Size.Height; got != 44 {
			t.Fatalf("footer height = %v, want 44", got)
		}
		s := h.find("scroll")
		if got := s.frame.Size.Height; got != 300 {
			t.Fatalf("scroll viewport height = %v, want 300", got)
		}
		if got := s.scroll.content.Height; got != 1200 {
			t.Fatalf("scroll content height = %v, want 1200", got)
		}
	})

	t.Run("plain View wrapper without FlexGrow shrinks around Scroll", func(t *testing.T) {
		h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
			return View{Children: []Node{
				View{TestID: "header", Style: Style{Height: Pt(50)}},
				View{TestID: "wrap1", Children: []Node{
					View{TestID: "wrap2", Children: []Node{
						Scroll{TestID: "scroll", Children: []Node{
							View{Style: Style{Height: Pt(1200)}},
						}},
					}},
				}},
			}}
		})
		h.commit()
		if got := h.find("header").frame.Size.Height; got != 50 {
			t.Fatalf("header height = %v, want 50", got)
		}
		s := h.find("scroll")
		if got := s.frame.Size.Height; got != 350 {
			t.Fatalf("scroll viewport height = %v, want 350", got)
		}
		if got := s.scroll.content.Height; got != 1200 {
			t.Fatalf("scroll content height = %v, want 1200", got)
		}
	})

	t.Run("list inside FlexGrow wrapper keeps unshrunk sibling tabs and footer", func(t *testing.T) {
		h := newHost(t, Size{Width: 300, Height: 240}, func(cx *Scope) Node {
			return View{Style: Style{FlexGrow: 1}, Children: []Node{
				View{TestID: "head", Style: Style{Padding: Symmetric(4, 0)}, Children: []Node{
					View{TestID: "bar", Style: Style{Height: Pt(32)}},
				}},
				View{Style: Style{FlexGrow: 1}, Children: []Node{
					List{
						TestID:        "list",
						Count:         func() int { return 100 },
						EstimatedSize: 40,
						Style:         Style{FlexGrow: 1},
						Row: func(cx *Scope, r ListRow) Node {
							return View{Style: Style{Height: Pt(40)}}
						},
					},
				}},
				View{TestID: "footer", Style: Style{Height: Pt(40)}},
			}}
		})
		h.commit()
		if got := h.find("head").frame.Size.Height; got != 40 {
			t.Fatalf("head height = %v, want 40", got)
		}
		if got := h.find("bar").frame.Size.Height; got != 32 {
			t.Fatalf("bar height = %v, want 32", got)
		}
		l := h.find("list")
		if got := l.frame.Size.Height; got != 160 {
			t.Fatalf("list viewport height = %v, want 160", got)
		}
		if got := l.scroll.content.Height; got != 4000 {
			t.Fatalf("list content height = %v, want 4000", got)
		}
		if got := h.find("footer").frame.Origin.Y; got != 200 {
			t.Fatalf("footer y = %v, want 200", got)
		}
	})

	t.Run("scroll axis does not cause cross-axis shrinking in Row or Column", func(t *testing.T) {
		h := newHost(t, Size{Width: 400, Height: 300}, func(cx *Scope) Node {
			return View{Style: Style{Direction: Row}, Children: []Node{
				// Fixed-width sidebar containing a vertical Scroll stays 200pt wide.
				View{TestID: "sidebar", Style: Style{Width: Pt(200)}, Children: []Node{
					Scroll{TestID: "side-scroll", Children: []Node{View{Style: Style{Height: Pt(900)}}}},
				}},
				// Main column with a horizontal Scroll bar above a vertical Scroll.
				View{Style: Style{FlexGrow: 1}, Children: []Node{
					Scroll{TestID: "chips", Horizontal: true, Style: Style{Height: Pt(36)}, Children: []Node{
						View{Style: Style{Width: Pt(800), Height: Pt(36)}},
					}},
					Scroll{TestID: "main-scroll", Children: []Node{View{Style: Style{Width: Pt(800), Height: Pt(900)}}}},
				}},
			}}
		})
		h.commit()
		if got := h.find("sidebar").frame.Size.Width; got != 200 {
			t.Fatalf("sidebar width = %v, want 200", got)
		}
		if got := h.find("side-scroll").frame.Size.Height; got != 300 {
			t.Fatalf("side-scroll height = %v, want 300", got)
		}
		if got := h.find("chips").frame.Size.Height; got != 36 {
			t.Fatalf("chips height = %v, want 36", got)
		}
		if got := h.find("main-scroll").frame.Size.Height; got != 264 {
			t.Fatalf("main-scroll height = %v, want 264", got)
		}
	})

	t.Run("dynamic Scroll mount inside plain wrapper updates ancestor shrink", func(t *testing.T) {
		var show *Signal[bool]
		h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
			show = NewSignal(cx, false)
			return View{Children: []Node{
				View{TestID: "head", Style: Style{Height: Pt(40)}},
				View{TestID: "wrap", Children: []Node{
					Show{When: show.Get, Then: func(*Scope) Node {
						return Scroll{TestID: "scroll", Children: []Node{View{Style: Style{Height: Pt(800)}}}}
					}},
				}},
			}}
		})
		h.commit()
		show.Set(true)
		h.commit()
		if got := h.find("head").frame.Size.Height; got != 40 {
			t.Fatalf("head height = %v, want 40", got)
		}
		if got := h.find("scroll").frame.Size.Height; got != 160 {
			t.Fatalf("scroll height = %v, want 160", got)
		}
		if got := h.find("scroll").scroll.content.Height; got != 800 {
			t.Fatalf("scroll content height = %v, want 800", got)
		}
	})

	t.Run("direct children of Scroll keep natural size unless opting in to shrink", func(t *testing.T) {
		h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(100)}, Children: []Node{
				View{TestID: "a", Style: Style{Height: Pt(80)}},
				View{TestID: "b", Style: Style{Height: Pt(80), FlexGrow: 1}},
			}}
		})
		h.commit()
		if got := h.find("a").frame.Size.Height; got != 80 {
			t.Fatalf("child a height = %v, want 80", got)
		}
		if got := h.find("b").frame.Size.Height; got != 80 {
			t.Fatalf("child b height = %v, want 80", got)
		}
		if got := h.find("scroll").scroll.content.Height; got != 160 {
			t.Fatalf("scroll content height = %v, want 160", got)
		}

		h2 := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(100)}, Children: []Node{
				View{TestID: "a", Style: Style{Height: Pt(80), FlexShrink: Shrink(1)}},
				View{TestID: "b", Style: Style{Height: Pt(80), FlexShrink: Shrink(1)}},
			}}
		})
		h2.commit()
		if got := h2.find("a").frame.Size.Height; got != 50 {
			t.Fatalf("explicitly shrinking child height = %v, want 50", got)
		}
	})

	t.Run("FlexContent shares the container's room as its children would", func(t *testing.T) {
		var grow, tall, empty *Signal[bool]
		h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
			grow, tall, empty = NewSignal(cx, false), NewSignal(cx, false), NewSignal(cx, false)
			return View{Style: Style{Height: Pt(200)}, Children: []Node{
				View{TestID: "head", Style: Style{Height: Pt(20)}},
				Scroll{TestID: "scroll", FlexContent: true, Children: []Node{
					View{TestID: "row", StyleFunc: func() Style {
						if tall.Get() {
							return Style{Height: Pt(300)}
						}
						return Style{Height: Pt(40)}
					}},
					Show{When: func() bool { return !empty.Get() }, Then: func(*Scope) Node {
						return View{TestID: "last", StyleFunc: func() Style {
							if grow.Get() {
								return Style{Height: Pt(10), FlexGrow: 1}
							}
							return Style{Height: Pt(10)}
						}}
					}},
				}},
				View{TestID: "foot", Style: Style{Height: Pt(30)}},
			}}
		})
		check := func(step string, scroll, content, foot Points) {
			t.Helper()
			h.commit()
			if got := h.find("scroll"); got.frame.Size.Height != scroll || got.scroll.content.Height != content {
				t.Fatalf("%s: scroll is %v tall with %v of content, want %v and %v", step, got.frame.Size.Height, got.scroll.content.Height, scroll, content)
			}
			if got := h.find("foot").frame; got.Origin.Y != foot || got.Size.Height != 30 {
				t.Fatalf("%s: foot = %v, want it 30 tall at %v", step, got, foot)
			}
		}
		check("content that fits", 50, 50, 70)
		grow.Set(true)
		check("a child grows", 150, 150, 170)
		if got := h.find("last").frame.Size.Height; got != 110 {
			t.Fatalf("the growing child is %v tall, want 110", got)
		}
		empty.Set(true)
		check("the growing child is gone", 40, 40, 60)
		empty.Set(false)
		grow.Set(false)
		check("nothing grows again", 50, 50, 70)
		if got := h.find("scroll").scroll.sent.Behavior.NoScroll; !got {
			t.Fatal("the user can scroll content that fits")
		}
		tall.Set(true)
		check("content that does not fit", 150, 310, 170)
		if got := h.find("scroll").scroll.sent.Behavior.NoScroll; got {
			t.Fatal("the user cannot scroll content that does not fit")
		}
		grow.Set(true)
		check("a growing child keeps its size there", 150, 310, 170)
	})

	t.Run("a Scroll in a FlexContent Scroll scrolls itself", func(t *testing.T) {
		var scroll *Element
		h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
			scroll = NewElement(cx, Scroll{TestID: "outer", FlexContent: true})
			scroll.Insert(NewElement(cx, View{Style: Style{Height: Pt(40)}}), nil)
			inner := NewElement(cx, Scroll{TestID: "inner"})
			inner.Insert(NewElement(cx, View{Style: Style{Height: Pt(500)}}), nil)
			scroll.Insert(inner, nil)
			return View{Style: Style{Height: Pt(200)}, Children: []Node{scroll}}
		})
		check := func(outer, wantInner Points) {
			t.Helper()
			h.commit()
			if got := h.find("outer").scroll.content.Height; got != outer {
				t.Fatalf("outer content = %v, want %v", got, outer)
			}
			if got := h.find("inner"); got.frame.Size.Height != wantInner || got.scroll.content.Height != 500 {
				t.Fatalf("inner is %v tall with %v of content, want %v and 500", got.frame.Size.Height, got.scroll.content.Height, wantInner)
			}
		}
		check(200, 160)
		scroll.SetProps(PropFlexContent(false))
		check(540, 500)
		scroll.SetProps(PropFlexContent(true))
		check(200, 160)
	})

	t.Run("FlexShrink merge and style NoShrink on Scroll", func(t *testing.T) {
		if (FlexShrink{}).IsSet() || (FlexShrink{}).Value() != 0 || !NoShrink.IsSet() || NoShrink.Value() != 0 || Shrink(-2) != NoShrink || Shrink(2).Value() != 2 {
			t.Fatalf("unexpected FlexShrink values")
		}
		if got := (Style{FlexShrink: NoShrink}).Merge(Style{Width: Pt(10)}).FlexShrink; got != NoShrink {
			t.Fatalf("unset FlexShrink overwrote NoShrink: %+v", got)
		}
		if got := (Style{FlexShrink: Shrink(1)}).Merge(Style{FlexShrink: NoShrink}).FlexShrink; got != NoShrink {
			t.Fatalf("NoShrink did not override Shrink(1): %+v", got)
		}
		if got := (Style{FlexShrink: NoShrink}).Merge(Style{FlexShrink: Shrink(1)}).FlexShrink; got != Shrink(1) {
			t.Fatalf("Shrink(1) did not override NoShrink: %+v", got)
		}
		h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
			return View{Style: Style{Height: Pt(100)}, Children: []Node{
				Scroll{TestID: "by-style", Style: Style{Height: Pt(60), FlexShrink: NoShrink}, Children: []Node{View{Style: Style{Height: Pt(200)}}}},
				View{TestID: "sibling", Style: Style{Height: Pt(80), FlexShrink: Shrink(1)}},
			}}
		})
		h.commit()
		if got := h.find("by-style").frame.Size.Height; got != 60 {
			t.Fatalf("by-style height = %v, want 60", got)
		}
		if got := h.find("sibling").frame.Size.Height; got != 40 {
			t.Fatalf("sibling height = %v, want 40", got)
		}
	})

	t.Run("Holder reparenting between Scroll and View updates default shrink", func(t *testing.T) {
		var inScroll *Signal[bool]
		h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
			inScroll = NewSignal(cx, true)
			held := NewHolder(cx, func(*Scope) Node {
				return View{TestID: "held", Style: Style{Height: Pt(160), FlexGrow: 1}}
			})
			return View{Style: Style{Height: Pt(100)}, Children: []Node{
				Show{
					When: inScroll.Get,
					Then: func(*Scope) Node {
						return Scroll{TestID: "scroll", Style: Style{Height: Pt(100)}, Children: []Node{held.Place()}}
					},
					Else: func(*Scope) Node {
						return View{TestID: "box", Style: Style{Height: Pt(100)}, Children: []Node{held.Place()}}
					},
				},
			}}
		})
		h.commit()
		if got := h.find("held").frame.Size.Height; got != 160 {
			t.Fatalf("in Scroll: held height = %v, want 160", got)
		}
		inScroll.Set(false)
		h.commit()
		if got := h.find("held").frame.Size.Height; got != 100 {
			t.Fatalf("in View: held height = %v, want 100", got)
		}
	})
}

// TestFlexItemIntrinsicMinimum checks that a flex item's minimum of MaxContent or MinContent holds it at the size its text has there, the two wrapping onto lines of their own and following the text as it changes.
func TestFlexItemIntrinsicMinimum(t *testing.T) {
	var content *Signal[string]
	item := func(id string, s Style, text Text) Node {
		text.MaxLines, text.Style.FlexShrink = 1, Shrink(1)
		return View{TestID: id, Style: s, Children: []Node{text}}
	}
	h := newHost(t, Size{Width: 390, Height: 844}, func(cx *Scope) Node {
		content = NewSignal(cx, "WW WW WW")
		words := Text{Content: "WW WW WW WW"}
		grow := Style{FlexGrow: 1, FlexBasis: Pt(0), MinWidth: MaxContent}
		narrow := Style{FlexGrow: 1, FlexBasis: Pt(0), MinWidth: MinContent, Overflow: Hidden}
		fixed := Style{Width: Pt(20), Height: Pt(20), MinWidth: MaxContent}
		return View{Children: []Node{
			View{Style: Style{Direction: Row, Wrap: Wrap, Width: Pt(100)}, Children: []Node{item("a", grow, words), item("b", grow, words)}},
			View{Style: Style{Direction: Row, Width: Pt(20)}, Children: []Node{item("c", narrow, words), item("d", narrow, words)}},
			View{Style: Style{Direction: Row}, Children: []Node{item("e", fixed, Text{ContentFunc: content.Get}), View{TestID: "f", Style: Style{Width: Pt(5)}}}},
		}}
	})
	h.commit()
	frame := func(id string) Bounds { return h.find(id).frame }
	if a, b := frame("a"), frame("b"); a.Size.Width != 100 || b.Size.Width != 100 || b.Origin.X != 0 || b.Origin.Y != a.Size.Height {
		t.Errorf("max-content items = %v and %v, want each 100 wide on a line of its own", a, b)
	}
	// "WW" is two characters of 0.6 of 14 points, rounded up to a pixel.
	if c, d := frame("c"), frame("d"); c.Size.Width != 17 || d.Size.Width != 17 || d.Origin.X != 17 {
		t.Errorf("min-content items = %v and %v, want each 17 wide", c, d)
	}
	if e, f := frame("e"), frame("f"); e.Size.Width != 68 || f.Origin.X != 68 {
		t.Errorf("item of a fixed width = %v before %v, want it 68 wide", e, f)
	}
	content.Set("WW WW WW WW")
	h.commit()
	if e, f := frame("e"), frame("f"); e.Size.Width != 93 || f.Origin.X != 93 {
		t.Errorf("item of a fixed width = %v before %v after its text grew, want it 93 wide", e, f)
	}
}

func TestIgnoredIntrinsicMinimumWarnsOnce(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	const warning = "MinWidth and MinHeight ignore MinContent"
	minimum := Style{MinWidth: MaxContent}
	newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return View{Children: []Node{View{Style: minimum}}}
	}).commit()
	if strings.Contains(output.String(), warning) {
		t.Errorf("a flex item's minimum warned:\n%s", output.String())
	}
	newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return View{Style: Style{Display: DisplayGrid}, Children: []Node{View{Style: minimum}, View{Style: minimum}}}
	}).commit()
	if got := strings.Count(output.String(), warning); got != 1 {
		t.Errorf("a grid's children warned %d times, want once:\n%s", got, output.String())
	}
}

// TestIntrinsicMinimumSizesOnFlexItems is #6335: MinWidth and MinHeight
// accept MinContent and MaxContent on flex items, measured on both axes.
func TestIntrinsicMinimumSizesOnFlexItems(t *testing.T) {
	t.Run("MaxContent wraps a row", func(t *testing.T) {
		h := newHost(t, Size{Width: 100, Height: 200}, func(*Scope) Node {
			item := func(id string) Node {
				return View{TestID: id, Style: Style{FlexGrow: 1, FlexBasis: Pt(0), MinWidth: MaxContent},
					Children: []Node{Text{Content: "WW WW WW WW", MaxLines: 1, Style: Style{FlexShrink: Shrink(1)}}}}
			}
			return View{Style: Style{Direction: Row, Width: Pt(100), Wrap: Wrap, AlignItems: AlignStart},
				Children: []Node{item("first"), item("second")}}
		})
		h.commit()
		first, second := h.find("first").frame, h.find("second").frame
		if first.Size.Width < 93 || second.Size.Width < 93 {
			t.Errorf("items = %v and %v, want at least 93 wide", first.Size.Width, second.Size.Width)
		}
		if second.Origin.Y <= first.Origin.Y {
			t.Errorf("second item at y=%v, want below first at y=%v", second.Origin.Y, first.Origin.Y)
		}
	})
	t.Run("MinContent with hidden overflow", func(t *testing.T) {
		h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
			return View{Style: Style{Direction: Row, Width: Pt(100), AlignItems: AlignStart}, Children: []Node{
				View{TestID: "item", Style: Style{FlexBasis: Pt(0), MinWidth: MinContent, Overflow: Hidden},
					Children: []Node{Text{Content: "aaaa bbbb"}}},
			}}
		})
		h.commit()
		if got := h.find("item").frame.Size.Width; got < 34 {
			t.Errorf("item width = %v, want at least the longest word's 34", got)
		}
	})
	t.Run("MaxContent height in a column", func(t *testing.T) {
		h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
			return View{Style: Style{Direction: Column, Width: Pt(100), Height: Pt(100)}, Children: []Node{
				View{TestID: "item", Style: Style{FlexBasis: Pt(0), MinHeight: MaxContent, Overflow: Hidden, Width: Pt(100)},
					Children: []Node{Text{Content: "WW WW WW WW", MaxLines: 1}}},
			}}
		})
		h.commit()
		if got := h.find("item").frame.Size.Height; got < 17 {
			t.Errorf("item height = %v, want at least the text's 17", got)
		}
	})
	t.Run("MaxContent width in a column", func(t *testing.T) {
		h := newHost(t, Size{Width: 50, Height: 100}, func(*Scope) Node {
			return View{Style: Style{Direction: Column, Width: Pt(50), Height: Pt(100)}, Children: []Node{
				View{TestID: "item", Style: Style{MinWidth: MaxContent, Overflow: Hidden},
					Children: []Node{Text{Content: "WW WW WW WW", MaxLines: 1}}},
			}}
		})
		h.commit()
		if got := h.find("item").frame.Size.Width; got < 93 {
			t.Errorf("item width = %v, want at least 93", got)
		}
	})
	t.Run("MaxContent height in a row", func(t *testing.T) {
		h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
			return View{Style: Style{Direction: Row, Width: Pt(100), Height: Pt(10)}, Children: []Node{
				View{TestID: "item", Style: Style{MinHeight: MaxContent, Overflow: Hidden},
					Children: []Node{Text{Content: "WW WW WW WW", MaxLines: 1}}},
			}}
		})
		h.commit()
		if got := h.find("item").frame.Size.Height; got < 17 {
			t.Errorf("item height = %v, want at least 17", got)
		}
	})
}

// TestContentIsMeasuredAtTheWidthItsLimitsGive is #6752: a box sized by its content between a min and a max took its height from text wrapped in the space around it, not in the width the box ends up with.
func TestContentIsMeasuredAtTheWidthItsLimitsGive(t *testing.T) {
	const lineHeight = 18
	text := strings.Repeat("字", 150)
	limits := map[string]struct {
		style Style
		width Points
	}{
		"max":         {Style{MaxWidth: Pt(320)}, 320},
		"max percent": {Style{MaxWidth: Pct(80)}, 320},
		"min":         {Style{MinWidth: Pt(500)}, 500},
		"min percent": {Style{MinWidth: Pct(125)}, 500},
	}
	insets := map[string]struct {
		style Style
		inset Points
	}{
		"bare":    {Style{}, 0},
		"padding": {Style{Padding: All(12)}, 12},
		"border":  {Style{BorderWidth: 12}, 12},
	}
	places := map[string]func(box Style, content Node) Node{
		"overlay": func(box Style, content Node) Node {
			return Overlay{TestID: "box", Style: box, Children: []Node{content}}
		},
		"absolute": func(box Style, content Node) Node {
			box.Position = Absolute
			return View{TestID: "box", Style: box, Children: []Node{content}}
		},
		"flex item": func(box Style, content Node) Node {
			box.AlignSelf, box.FlexShrink = AlignStart, NoShrink
			return View{TestID: "box", Style: box, Children: []Node{content}}
		},
		"grid item": func(box Style, content Node) Node {
			return View{Style: Style{Display: DisplayGrid, JustifyItems: AlignStart}, Children: []Node{
				View{TestID: "box", Style: box, Children: []Node{content}}}}
		},
	}
	for place, build := range places {
		for limit, l := range limits {
			if place == "grid item" && limit == "min" {
				continue // Its track takes the minimum, so its percentages and space are not the surface's.
			}
			for side, in := range insets {
				t.Run(place+"/"+limit+"/"+side, func(t *testing.T) {
					h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
						return build(l.style.Merge(in.style), View{TestID: "card", Children: []Node{
							Text{TestID: "text", Content: text, Style: Style{LineHeight: lineHeight}}}})
					})
					h.commit()
					width := l.width - 2*in.inset
					wrapped := h.find("text").text.size(width)
					height := wrapped.Height
					if height < 2*lineHeight {
						t.Fatalf("the text takes %v at %v, want it to wrap", height, width)
					}
					if l.style.MinWidth.IsAuto() {
						width = ceil(wrapped.Width, 1) // The box hugs the widest line.
					}
					if got, want := h.find("text").frame.Size, (Size{Width: width, Height: height}); got != want {
						t.Errorf("text = %v, want %v", got, want)
					}
					if got, want := h.find("card").frame.Size, (Size{Width: width, Height: height}); got != want {
						t.Errorf("card = %v, want %v", got, want)
					}
					if got, want := h.find("box").frame.Size, (Size{Width: width + 2*in.inset, Height: height + 2*in.inset}); got != want {
						t.Errorf("box = %v, want %v", got, want)
					}
				})
			}
		}
	}
}
