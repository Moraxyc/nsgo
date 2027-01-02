package terminal

import (
	"errors"
	"fmt"
	"image"
	imagecolor "image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// allTerminalCanvases returns all canvas views under id:term in mount order:
// the screen, the row past the viewport and, last, the selection overlay.
func allTerminalCanvases(t *testing.T, app *nsgotest.App) []*nsgotest.View {
	t.Helper()
	var out []*nsgotest.View
	var walk func(*nsgotest.View)
	walk = func(v *nsgotest.View) {
		if v.Kind == nsgotest.KindCanvas {
			out = append(out, v)
		}
		for _, c := range v.Children {
			walk(c)
		}
	}
	walk(app.Find("id:term"))
	if len(out) < 3 {
		t.Fatalf("found %d terminal canvases, want at least 3 (screen, next row, selection overlay)", len(out))
	}
	return out
}

func selectionOverlayCanvas(t *testing.T, app *nsgotest.App) *nsgotest.View {
	t.Helper()
	canvases := allTerminalCanvases(t, app)
	return canvases[len(canvases)-1]
}

// compositeTerminalPixels renders what the terminal shows: its views' colors
// and canvases where their frames, transforms and clips put them. Any live
// animation slots are detached on a shallow copy so blinking cursors render at
// their current alpha snapshot.
func compositeTerminalPixels(t *testing.T, app *nsgotest.App, size core.Size, scale float64) (*image.RGBA, bool) {
	t.Helper()
	px := func(p core.Points) int { return int(math.Round(float64(p) * scale)) }
	out := image.NewRGBA(image.Rect(0, 0, px(size.Width), px(size.Height)))
	var paint func(v *nsgotest.View, x, y core.Points, clip image.Rectangle) error
	paint = func(v *nsgotest.View, x, y core.Points, clip image.Rectangle) error {
		if v.Style.Hidden || v.Kind == nsgotest.KindScroll || v.Kind == nsgotest.KindInput {
			return nil
		}
		x += v.Frame.Origin.X + v.Style.Transform.TranslateX
		y += v.Frame.Origin.Y + v.Style.Transform.TranslateY
		box := image.Rect(px(x), px(y), px(x+v.Frame.Size.Width), px(y+v.Frame.Size.Height))
		if c := v.Style.Background; c != 0 {
			fill := image.NewUniform(imagecolor.NRGBA{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8), A: uint8(c)})
			draw.Draw(out, box.Intersect(clip), fill, image.Point{}, draw.Over)
		}
		if v.Drawing != nil && len(v.Drawing.Ops) > 0 {
			d := *v.Drawing
			d.Slots = nil
			img, err := nsgotest.Render(&d, v.Frame.Size, scale)
			if err != nil {
				return err
			}
			at := box.Intersect(clip)
			draw.Draw(out, at, img, at.Min.Sub(box.Min), draw.Over)
		}
		if v.Style.Clip {
			clip = clip.Intersect(box)
		}
		for _, c := range v.Children {
			if err := paint(c, x, y, clip); err != nil {
				return err
			}
		}
		return nil
	}
	root := app.Find("id:term")
	err := paint(root, -root.Frame.Origin.X, -root.Frame.Origin.Y, out.Bounds())
	if errors.Is(err, nsgotest.ErrNoPlayer) {
		return nil, false
	}
	if err != nil {
		t.Fatalf("render the terminal: %v", err)
	}
	return out, true
}

// hostRendersDrawings reports whether the app's platform plays drawings into pixels off the screen, which the selection's cached offscreen image needs.
func hostRendersDrawings(app *nsgotest.App, ref *Ref) bool {
	var renders bool
	app.Post(func() { renders = ref.v.cx.Env().CanRenderDrawings() })
	app.Settle()
	return renders
}

func TestCoalesceSelectionSpans(t *testing.T) {
	// Normal multi-row selection: top partial, 42 full-width middle rows, bottom partial -> 3 rects.
	var spans []selSpan
	spans = append(spans, selSpan{y: 2, x0: 10, x1: 161})
	for y := 3; y <= 44; y++ {
		spans = append(spans, selSpan{y: y, x0: 0, x1: 161})
	}
	spans = append(spans, selSpan{y: 45, x0: 0, x1: 30})
	rects := coalesceSelectionSpans(spans, nil)
	want := []selRect{
		{x0: 10, x1: 161, y0: 2, y1: 2},
		{x0: 0, x1: 161, y0: 3, y1: 44},
		{x0: 0, x1: 30, y0: 45, y1: 45},
	}
	if !slices.Equal(rects, want) {
		t.Fatalf("normal multi-row coalesced = %+v, want %+v", rects, want)
	}

	// Full-width multi-row selection (e.g., SelectAll) -> 1 rect.
	spans = spans[:0]
	for y := range 49 {
		spans = append(spans, selSpan{y: y, x0: 0, x1: 161})
	}
	rects = coalesceSelectionSpans(spans, rects)
	if len(rects) != 1 || rects[0] != (selRect{x0: 0, x1: 161, y0: 0, y1: 48}) {
		t.Fatalf("full-width coalesced = %+v, want single rect", rects)
	}

	// Rectangular selection -> 1 rect.
	spans = spans[:0]
	for y := 4; y <= 20; y++ {
		spans = append(spans, selSpan{y: y, x0: 12, x1: 48})
	}
	rects = coalesceSelectionSpans(spans, rects)
	if len(rects) != 1 || rects[0] != (selRect{x0: 12, x1: 48, y0: 4, y1: 20}) {
		t.Fatalf("rectangular coalesced = %+v, want single rect", rects)
	}
}

func TestViewportSelectionSpansMatchesRenderState(t *testing.T) {
	if err := Load(); err != nil {
		t.Skip(err)
	}
	term, err := vt.NewTerminal(20, 6, vt.Effects{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Free()
	rs, err := vt.NewRenderState()
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Free()

	// Fill scrollback + viewport with mixed ASCII and CJK wide characters,
	// including a CJK character that triggers a soft-wrap SpacerHead at col 19.
	for i := range 12 {
		fmt.Fprintf(&vtWriter{term}, "L%02d 中文测试abc漢字123\r\n", i)
	}
	// Row with odd ASCII prefix + wide char wrapping across col 19.
	term.Write([]byte("1234567890123456789中after"))

	g, err := vt.NewGesture(500e6, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Free(term)
	geo := vt.Geometry{Columns: 20, CellWidth: 10, Height: 60}

	assertParity := func(label string) {
		t.Helper()
		if err := rs.Update(term); err != nil {
			t.Fatal(err)
		}
		var want []selSpan
		rs.Rows()
		for y := 0; rs.NextRow(); y++ {
			if a, b, ok := rs.RowSelection(); ok {
				want = append(want, selSpan{y: y, x0: a, x1: b})
			}
		}
		sel, hasSel := term.Selection()
		cols, rows := term.Size()
		got, ok := viewportSelectionSpans(term, sel, hasSel, cols, rows, nil)
		if !ok {
			t.Fatalf("%s: viewportSelectionSpans returned ok=false", label)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: viewportSelectionSpans = %+v, RenderState.RowSelection = %+v", label, got, want)
		}
	}

	drag := func(label string, x0, y0, x1, y1 int, rect bool) {
		t.Helper()
		a, ok := term.CellAt(x0, y0)
		if !ok {
			t.Fatalf("%s: CellAt(%d,%d) failed", label, x0, y0)
		}
		b, ok := term.CellAt(x1, y1)
		if !ok {
			t.Fatalf("%s: CellAt(%d,%d) failed", label, x1, y1)
		}
		g.Reset(term)
		g.Press(term, a, float64(x0*10+2), float64(y0*10+5), 1)
		if s, ok := g.Drag(term, b, float64(x1*10+8), float64(y1*10+5), geo, rect); ok {
			term.SetSelection(&s)
		}
		g.Release(term, &b)
		assertParity(label)
	}

	assertParity("empty")
	drag("single-row-ascii", 0, 0, 3, 0, false)
	drag("multi-row-forward", 2, 0, 12, 3, false)
	drag("multi-row-reversed", 12, 3, 2, 0, false)
	// Start on WideChar head (col 4 = '中') and end on WideChar head (col 8 = '测').
	drag("cjk-head-to-head", 4, 1, 8, 1, false)
	// Start on SpacerTail (col 5) and end on SpacerTail (col 9).
	drag("cjk-tail-to-tail", 5, 1, 9, 2, false)
	// Reversed across CJK characters.
	drag("cjk-reversed", 9, 2, 5, 1, false)
	// Rectangular selection across mixed ASCII + CJK.
	drag("rectangular-cjk", 3, 0, 9, 3, true)

	// SelectAll across scrollback, checked at bottom, middle, and top scroll offsets.
	all, ok := term.SelectAll()
	if !ok {
		t.Fatal("SelectAll failed")
	}
	term.SetSelection(&all)
	assertParity("select-all-bottom")
	term.ScrollToRow(3)
	assertParity("select-all-middle")
	term.ScrollToTop()
	assertParity("select-all-top")

	// Selection scrolled completely off screen.
	term.ScrollToBottom()
	drag("bottom-only", 1, 4, 8, 5, false)
	term.ScrollToTop()
	assertParity("scrolled-off-below")

	term.SetSelection(nil)
	assertParity("cleared")
}

type vtWriter struct{ term *vt.Terminal }

func (w *vtWriter) Write(p []byte) (int, error) {
	w.term.Write(p)
	return len(p), nil
}

// selectionTreeHarness mounts a terminal View directly on a core.Tree so tests
// can inspect exact Commit batches, ItemCanvas counts, and Post counts.
type selectionTreeHarness struct {
	t         *testing.T
	term      *Terminal
	ref       *Ref
	tree      *core.Tree
	postMu    sync.Mutex
	postQueue []func()
	postCount int
}

func newSelectionTreeHarness(t *testing.T, viewCfg func(*View), size core.Size) *selectionTreeHarness {
	t.Helper()
	term := protocolTerminal(t, Options{Conn: newRecordingConn()})
	h := &selectionTreeHarness{t: t, term: term, ref: &Ref{}}
	root := core.NewRoot(core.RootOptions{
		CheckCommits: true,
		Post: func(fn func()) {
			h.postMu.Lock()
			h.postQueue = append(h.postQueue, fn)
			h.postCount++
			h.postMu.Unlock()
		},
	})
	t.Cleanup(root.Dispose)
	h.tree = core.NewTree(root, core.ApproxTextEngine{})
	h.tree.Mount(func(*core.Scope) core.Node {
		v := View{
			Terminal: term, Ref: h.ref, TestID: "term", NoKeyBar: true,
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
		if viewCfg != nil {
			viewCfg(&v)
		}
		return v
	})
	h.tree.Resize(size, core.Geometry{})
	h.drain()
	if h.ref.v == nil || h.ref.v.cols <= 0 || h.ref.v.rows <= 0 {
		t.Fatal("terminal view did not lay out")
	}
	return h
}

func (h *selectionTreeHarness) drain() (commits []*driver.MountBatch, posts int) {
	h.postMu.Lock()
	h.postCount = 0
	h.postMu.Unlock()
	if b := h.tree.Commit(); b != nil {
		commits = append(commits, b)
	}
	for {
		h.postMu.Lock()
		if len(h.postQueue) == 0 {
			posts = h.postCount
			h.postMu.Unlock()
			return commits, posts
		}
		fn := h.postQueue[0]
		h.postQueue = h.postQueue[1:]
		h.postMu.Unlock()
		fn()
		if b := h.tree.Commit(); b != nil {
			commits = append(commits, b)
		}
	}
}

func (h *selectionTreeHarness) cellPoint(col, row int, fracX, fracY float32) core.Point {
	v := h.ref.v
	return core.Point{
		X: core.Points(v.padX + (float32(col)+fracX)*v.cellW),
		Y: core.Points(float64(v.padY+(float32(row)+fracY)*v.cellH) + v.scrollY),
	}
}

func countCanvasItems(commits []*driver.MountBatch) (total int, byID map[driver.NodeID]*driver.Drawing) {
	byID = map[driver.NodeID]*driver.Drawing{}
	for _, b := range commits {
		for _, it := range b.Items {
			if it.Kind == driver.ItemCanvas {
				total++
				byID[it.ID] = it.Drawing
			}
		}
	}
	return total, byID
}

func populateDenseCJK(term *Terminal, rows int) {
	var sb strings.Builder
	sb.WriteString("\x1b[?25l\x1b[2J\x1b[H")
	for r := range rows {
		fmt.Fprintf(&sb, "\x1b[38;5;%dmRow%02d 中文文本选择性能测试数据 0123456789 漢字かなカナ ABCDEFGHIJKLMNOPQRSTUVWXYZ\x1b[0m", 16+(r%200), r)
		if r+1 < rows {
			sb.WriteString("\r\n")
		}
	}
	term.Feed([]byte(sb.String()))
}

// TestSelectionDragSubCellJitterZeroCommits verifies that sub-cell mouse
// movements that do not change the effective selection emit zero commits,
// zero ItemCanvas batches, and zero redraws.
func TestSelectionDragSubCellJitterZeroCommits(t *testing.T) {
	h := newSelectionTreeHarness(t, nil, core.Size{Width: 1280, Height: 800})
	populateDenseCJK(h.term, h.ref.v.rows)
	h.drain()

	v := h.ref.v
	// Start selection at (2, 2) and drag to an interior point of (15, 5).
	basePt := h.cellPoint(15, 5, 0.7, 0.5)
	v.pressDown(core.PressEvent{Position: h.cellPoint(2, 2, 0.2, 0.5), Clicks: 1})
	v.mouseMove(core.MouseEvent{Position: basePt})
	h.drain()

	mainBefore, selBefore := v.mainDraws, v.selDraws
	for i := range 20 {
		// Sub-cell jitter (±0.25 pt, 0.5 pt peak-to-peak) staying inside the same cell half.
		dx := core.Points(float32(i%5-2) * 0.1)
		dy := core.Points(float32((i+2)%5-2) * 0.1)
		v.mouseMove(core.MouseEvent{Position: core.Point{X: basePt.X + dx, Y: basePt.Y + dy}})
		commits, posts := h.drain()
		if len(commits) != 0 || posts != 0 {
			t.Fatalf("sub-cell jitter step %d emitted %d commits and %d posts, want 0", i, len(commits), posts)
		}
	}
	if v.mainDraws != mainBefore || v.selDraws != selBefore {
		t.Fatalf("sub-cell jitter redrew canvases: main=%d->%d sel=%d->%d", mainBefore, v.mainDraws, selBefore, v.selDraws)
	}
	v.pressUp(core.PressEvent{Position: h.cellPoint(15, 5, 0.7, 0.5)})
	h.drain()
}

// TestSelectionDragDefaultThemeZeroTextCanvasRedraws verifies P0 + P1 + P2 for
// the default translucent theme: dragging across a full 1280×800 CJK screen
// triggers zero main-canvas redraws, zero rowCache rebuilds, and emits at most
// 3 coalesced rectangles with zero DrawFillText ops.
func TestSelectionDragDefaultThemeZeroTextCanvasRedraws(t *testing.T) {
	h := newSelectionTreeHarness(t, nil, core.Size{Width: 1280, Height: 800})
	v := h.ref.v
	populateDenseCJK(h.term, v.rows)
	initCommits, _ := h.drain()

	// Capture the main text canvas NodeID from the content feed commit.
	_, initCanvases := countCanvasItems(initCommits)
	if len(initCanvases) != 1 {
		t.Fatalf("content feed emitted %d distinct canvases, want 1 (main text canvas only)", len(initCanvases))
	}
	var mainID driver.NodeID
	for id := range initCanvases {
		mainID = id
	}

	if v.selMode != selOverlayRect {
		t.Fatalf("default DarkTheme selMode = %v, want selOverlayRect", v.selMode)
	}

	mainDrawsBefore := v.mainDraws
	v.pressDown(core.PressEvent{Position: h.cellPoint(4, 1, 0.2, 0.5), Clicks: 1})
	h.drain()

	// Drag across 40 rows: in selOverlayRect, selection uses the 3 pooled native
	// overlay views, so dragging emits ZERO ItemCanvas items (neither main nor
	// selection canvas redraws!) and updates at most 3 coalesced rectangles.
	for row := 1; row <= min(40, v.rows-2); row++ {
		v.mouseMove(core.MouseEvent{Position: h.cellPoint(25+(row%20), row, 0.8, 0.5)})
		commits, _ := h.drain()
		total, byID := countCanvasItems(commits)
		if _, touchedMain := byID[mainID]; touchedMain {
			t.Fatalf("drag row %d emitted ItemCanvas on main text canvas (id=%d)", row, mainID)
		}
		if total != 0 {
			t.Fatalf("drag row %d emitted %d ItemCanvas items, want 0 (native rect overlay only)", row, total)
		}
		if len(v.selRects) == 0 || len(v.selRects) > 3 {
			t.Fatalf("drag row %d coalesced %d selection rects, want 1..3", row, len(v.selRects))
		}
		// Verify native rect views received frame/style updates for the selection.
		frameItems := 0
		for _, b := range commits {
			for _, it := range b.Items {
				if it.Kind == driver.ItemFrame {
					frameItems++
				}
			}
		}
		if frameItems == 0 {
			t.Fatalf("drag row %d emitted 0 ItemFrame updates for native selection rects", row)
		}
	}
	if v.mainDraws != mainDrawsBefore {
		t.Fatalf("main text canvas redrew %d times during drag, want 0", v.mainDraws-mainDrawsBefore)
	}
	if v.selDraws != 0 {
		t.Fatalf("selection canvas drew %d times for default translucent theme, want 0", v.selDraws)
	}
	if !h.ref.Selected() {
		t.Fatal("Ref.Selected() = false during active selection")
	}

	v.pressUp(core.PressEvent{Position: h.cellPoint(30, min(40, v.rows-2), 0.8, 0.5)})
	h.drain()

	// ClearSelection hides the native overlay views without emitting any ItemCanvas.
	h.ref.ClearSelection()
	commits, _ := h.drain()
	total, _ := countCanvasItems(commits)
	if total != 0 {
		t.Fatalf("ClearSelection emitted %d ItemCanvas items, want 0", total)
	}
	if h.ref.Selected() {
		t.Fatal("Ref.Selected() = true after ClearSelection")
	}
}

// TestSelectionDragGhosttyThemeAndMinimumContrastZeroTextCanvasRedraws checks
// that opaque Ghostty themes (Selection + SelectionText) and MinimumContrast > 1
// render selection via the cached OffscreenImage overlay with 0 main-canvas
// redraws and 0 re-recordings of the offscreen image across drag frames.
func TestSelectionDragGhosttyThemeAndMinimumContrastZeroTextCanvasRedraws(t *testing.T) {
	catppuccin, err := GhosttyTheme("Catppuccin Mocha")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		theme       *Theme
		minContrast float64
	}{
		{"ghostty-opaque-selection-text", catppuccin, 0},
		{"default-translucent-min-contrast", DarkTheme(), 4.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := protocolTerminal(t, Options{Conn: newRecordingConn()})
			ref := &Ref{}
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return View{
					Terminal:        term,
					Ref:             ref,
					TestID:          "term",
					AutoFocus:       true,
					NoKeyBar:        true,
					Theme:           tc.theme,
					DarkTheme:       tc.theme,
					MinimumContrast: tc.minContrast,
					Style:           core.Style{Width: core.Pct(100), Height: core.Pct(100)},
				}
			}, nsgotest.Size(640, 320))
			app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.rows > 6 })
			if !hostRendersDrawings(app, ref) {
				t.Skip("this host renders no drawings off the screen, so the selection has no offscreen image; TestSelectionOverlayFallbackWithoutOffscreen covers that path")
			}
			populateDenseCJK(term, ref.v.rows)
			app.Settle()

			v := ref.v
			if v.selMode != selOverlayOffscreen {
				t.Fatalf("selMode = %v, want selOverlayOffscreen", v.selMode)
			}
			mainDrawingBefore := terminalCanvas(t, app).Drawing
			mainDrawsBefore := v.mainDraws

			pt := func(col, row int, fx float32) core.Point {
				return core.Point{
					X: core.Points(v.padX + (float32(col)+fx)*v.cellW),
					Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
				}
			}

			app.Post(func() {
				v.pressDown(core.PressEvent{Position: pt(2, 1, 0.2), Clicks: 1})
				v.mouseMove(core.MouseEvent{Position: pt(18, 2, 0.8)})
			})
			app.Settle()

			if v.selOffscreen == nil || v.selOffscreen.Version() != 1 {
				t.Fatalf("offscreen version after first drag = %d, want 1", v.selOffscreen.Version())
			}
			firstVersion := v.selOffscreen.Version()

			// Drag across 10 more rows: offscreen image must NOT re-record, main canvas must NOT redraw.
			for row := 3; row <= min(12, v.rows-1); row++ {
				r := row
				app.Post(func() {
					v.mouseMove(core.MouseEvent{Position: pt(22, r, 0.8)})
				})
				app.Settle()
				if v.selOffscreen.Version() != firstVersion {
					t.Fatalf("drag row %d re-recorded offscreen image: version %d -> %d", r, firstVersion, v.selOffscreen.Version())
				}
				selCanvas := selectionOverlayCanvas(t, app)
				imgOps, textOps, clipOps := 0, 0, 0
				for _, op := range selCanvas.Drawing.Ops {
					switch op.Kind {
					case driver.DrawImage:
						imgOps++
					case driver.DrawFillText:
						textOps++
					case driver.DrawClip:
						clipOps++
					}
				}
				if imgOps != 1 || clipOps != 1 || textOps != 0 {
					t.Fatalf("drag row %d overlay ops: img=%d clip=%d text=%d, want 1, 1, 0", r, imgOps, clipOps, textOps)
				}
			}
			if v.mainDraws != mainDrawsBefore || terminalCanvas(t, app).Drawing != mainDrawingBefore {
				t.Fatalf("main canvas redrew during %s drag: draws %d -> %d", tc.name, mainDrawsBefore, v.mainDraws)
			}

			// Verify pixel output when a windowless renderer is available on this host.
			if img, ok := compositeTerminalPixels(t, app, core.Size{Width: 640, Height: 320}, 1); ok {
				// Sample a blank cell inside the selection (far right of a selected middle row).
				sx := int(v.padX + float32(v.cols-2)*v.cellW + v.cellW/2)
				sy := int(v.padY + 4*v.cellH + v.cellH/2)
				got := imagecolor.NRGBAModel.Convert(img.At(sx, sy)).(imagecolor.NRGBA)
				wantSel := v.selectionColor(tc.theme, v.lastColors)
				wantBG := compositeColor(wantSel, tc.theme.Background)
				wr, wg, wb := uint8(wantBG>>24), uint8(wantBG>>16), uint8(wantBG>>8)
				diff := func(a, b uint8) int {
					if a > b {
						return int(a - b)
					}
					return int(b - a)
				}
				if diff(got.R, wr) > 4 || diff(got.G, wg) > 4 || diff(got.B, wb) > 4 {
					t.Fatalf("selected cell pixel at (%d,%d) = %+v, want approx RGB(%d,%d,%d)", sx, sy, got, wr, wg, wb)
				}
			}

			// Verify MinimumContrast was applied inside the offscreen selected recording.
			if tc.minContrast > 1 {
				selSrc := v.selOffscreen.Source()
				if selSrc.Offscreen == nil || selSrc.Offscreen.Drawing == nil {
					t.Fatal("missing offscreen drawing")
				}
				selCol := v.selectionColor(tc.theme, v.lastColors)
				expectedBg := compositeColor(selCol, tc.theme.Background)
				var fill core.Color
				checked := 0
				selDrawing := selSrc.Offscreen.Drawing
				for i := range selDrawing.Ops {
					op := &selDrawing.Ops[i]
					if op.Kind == driver.DrawFillColor {
						fill = op.Color
					}
					if op.Kind == driver.DrawFillText && strings.Contains(selDrawing.OpText(op), "Row") {
						checked++
						if contrastRatio(fill, expectedBg)+1e-3 < tc.minContrast {
							t.Fatalf("selected text %q color %#x contrast %.2f against %#x, want >= %g",
								selDrawing.OpText(op), fill, contrastRatio(fill, expectedBg), expectedBg, tc.minContrast)
						}
					}
				}
				if checked == 0 {
					t.Fatal("offscreen selected recording contained no text ops")
				}
			}
		})
	}
}

// TestSelectionOverlayFallbackWithoutOffscreen verifies that platforms without
// OffscreenImage rasterization (CanRenderDrawings == false, e.g. Android,
// HarmonyOS, mini programs) still decouple opaque Ghostty selections into the
// selection overlay without redrawing the main canvas or emitting offscreen ops.
func TestSelectionOverlayFallbackWithoutOffscreen(t *testing.T) {
	dracula, err := GhosttyTheme("Dracula")
	if err != nil {
		t.Fatal(err)
	}
	term := protocolTerminal(t, Options{Conn: newRecordingConn()})
	ref := &Ref{}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{
			Terminal:  term,
			Ref:       ref,
			TestID:    "term",
			AutoFocus: true,
			NoKeyBar:  true,
			Theme:     dracula,
			DarkTheme: dracula,
			Style:     core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(480, 240))
	app.SetEnvironment(core.Environment{OS: core.OSAndroid, CanRenderDrawings: false})
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.rows > 4 })
	if nsgotest.Target() != "" && hostRendersDrawings(app, ref) {
		t.Skip("this platform renders drawings off the screen, whatever the environment says")
	}
	term.Feed([]byte("\x1b[?25l\x1b[2J\x1b[Hhello world\r\nsecond line\r\nthird line"))
	app.Settle()

	v := ref.v
	mainDrawsBefore := v.mainDraws
	pt := func(col, row int, fx float32) core.Point {
		return core.Point{
			X: core.Points(v.padX + (float32(col)+fx)*v.cellW),
			Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
		}
	}
	app.Post(func() {
		v.pressDown(core.PressEvent{Position: pt(0, 0, 0.2), Clicks: 1})
		v.mouseMove(core.MouseEvent{Position: pt(6, 1, 0.8)})
	})
	app.Settle()

	if v.mainDraws != mainDrawsBefore {
		t.Fatalf("main canvas redrew %d times on non-offscreen fallback, want 0", v.mainDraws-mainDrawsBefore)
	}
	selCanvas := selectionOverlayCanvas(t, app)
	hasSelBg, hasSelText, hasOffscreen := false, false, false
	var fill core.Color
	for i := range selCanvas.Drawing.Ops {
		op := &selCanvas.Drawing.Ops[i]
		switch op.Kind {
		case driver.DrawFillColor:
			fill = op.Color
		case driver.DrawRect:
			if fill == dracula.Selection {
				hasSelBg = true
			}
		case driver.DrawFillText:
			if fill == dracula.SelectionText && strings.Contains(selCanvas.Drawing.OpText(op), "hello") {
				hasSelText = true
			}
		case driver.DrawImage:
			if img := selCanvas.Drawing.Image(op); img != nil && img.Offscreen != nil {
				hasOffscreen = true
			}
		}
	}
	if hasOffscreen {
		t.Fatal("emitted Offscreen image op when CanRenderDrawings is false")
	}
	if !hasSelBg || !hasSelText {
		t.Fatalf("direct fallback missing selection paint: bg=%v text=%v", hasSelBg, hasSelText)
	}
}

// TestSelectionInlineTransparentRecolorIncrementalRowCache verifies P1: even in
// the selInline fallback mode (Transparent + translucent Selection + recolored
// text), changing selection on 1 row rebuilds only the changed row(s) in
// rowCache rather than wiping all viewport rows via vt.Full.
func TestSelectionInlineTransparentRecolorIncrementalRowCache(t *testing.T) {
	th := *DarkTheme()
	th.Selection = core.RGBA(0x3366cc, 0.4)
	th.SelectionText = core.RGB(0xffffff)

	term := protocolTerminal(t, Options{Conn: newRecordingConn()})
	ref := &Ref{}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{
			Terminal:    term,
			Ref:         ref,
			TestID:      "term",
			NoKeyBar:    true,
			Transparent: true,
			Theme:       &th,
			DarkTheme:   &th,
			Style:       core.Style{Width: core.Pct(100), Height: core.Pct(100)},
		}
	}, nsgotest.Size(640, 480))
	app.WaitUntil(5*time.Second, func() bool { return ref.v != nil && ref.v.rows >= 20 })
	populateDenseCJK(term, ref.v.rows)
	app.Settle()

	v := ref.v
	if v.selMode != selInline {
		t.Fatalf("Transparent + translucent Selection + SelectionText selMode = %v, want selInline", v.selMode)
	}
	pt := func(col, row int, fx float32) core.Point {
		return core.Point{
			X: core.Points(v.padX + (float32(col)+fx)*v.cellW),
			Y: core.Points(float64(v.padY+(float32(row)+0.5)*v.cellH) + v.scrollY),
		}
	}

	// Start and drag horizontally within row 3 only.
	app.Post(func() {
		v.pressDown(core.PressEvent{Position: pt(2, 3, 0.2), Clicks: 1})
		v.mouseMove(core.MouseEvent{Position: pt(10, 3, 0.8)})
	})
	app.Settle()
	if v.rowsRebuilt > 2 {
		t.Fatalf("1-row inline selection rebuilt %d of %d rows, want <= 2", v.rowsRebuilt, v.rows)
	}

	// Extend selection horizontally on the same row 3.
	app.Post(func() {
		v.mouseMove(core.MouseEvent{Position: pt(20, 3, 0.8)})
	})
	app.Settle()
	if v.rowsRebuilt != 1 {
		t.Fatalf("horizontal extension on row 3 rebuilt %d of %d rows, want 1", v.rowsRebuilt, v.rows)
	}

	// Extend down 10 rows and verify inline selection rects are coalesced to <= 3.
	app.Post(func() {
		v.mouseMove(core.MouseEvent{Position: pt(15, 13, 0.8)})
	})
	app.Settle()
	selFillRects := 0
	var fill core.Color
	ops := terminalCanvas(t, app).Drawing.Ops
	for i, op := range ops {
		if op.Kind == driver.DrawFillColor {
			fill = op.Color
		}
		if op.Kind == driver.DrawFill && fill == th.Selection {
			// Count preceding DrawRect ops in this path.
			for j := i - 1; j >= 0 && ops[j].Kind != driver.DrawBeginPath; j-- {
				if ops[j].Kind == driver.DrawRect {
					selFillRects++
				}
			}
		}
	}
	if selFillRects == 0 || selFillRects > 3 {
		t.Fatalf("inline 11-row selection emitted %d rects, want 1..3 coalesced rects", selFillRects)
	}
}

// TestSelectionCorrectnessScenarios verifies rendering and interaction
// invariants across Search+selection, cursor over opaque selection, Transparent
// default selection, scrolling while selecting, SelectAll/Copy/ClearSelection,
// and terminal state resets.
func TestSelectionCorrectnessScenarios(t *testing.T) {
	t.Run("cursor-over-opaque-selection-and-blink", func(t *testing.T) {
		catppuccin, err := GhosttyTheme("Catppuccin Mocha")
		if err != nil {
			t.Fatal(err)
		}
		term := protocolTerminal(t, Options{Conn: newRecordingConn(), Cursor: CursorBlock, CursorBlink: true})
		ref := &Ref{}
		app := nsgotest.Start(t, func(*core.Scope) core.Node {
			return View{
				Terminal:  term,
				Ref:       ref,
				TestID:    "term",
				Label:     "Terminal",
				AutoFocus: true,
				NoKeyBar:  true,
				Theme:     catppuccin,
				DarkTheme: catppuccin,
				Style:     core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			}
		}, nsgotest.Size(320, 160))
		term.Feed([]byte("hello world\x1b[1;3H"))
		app.Settle()

		// Select all so the cursor at (2, 0) is covered by the opaque selection.
		app.Post(func() { ref.SelectAll() })
		app.Settle()

		selCanvas := selectionOverlayCanvas(t, app)
		hasCursorSlot := false
		for _, slot := range selCanvas.Drawing.Slots {
			if slot.Arg == driver.ArgA {
				hasCursorSlot = true
			}
		}
		if !hasCursorSlot {
			t.Fatal("selection overlay did not redraw blinking cursor above opaque selection")
		}
		// Verify cursor pixel at (2, 0) shows cursor color rather than being hidden by opaque selection.
		if img, ok := compositeTerminalPixels(t, app, core.Size{Width: 320, Height: 160}, 1); ok {
			v := ref.v
			cx := int(v.padX + 2*v.cellW + 1)
			cy := int(v.padY + 1)
			got := imagecolor.NRGBAModel.Convert(img.At(cx, cy)).(imagecolor.NRGBA)
			curCol := catppuccin.Cursor
			cr, cg, cb := uint8(curCol>>24), uint8(curCol>>16), uint8(curCol>>8)
			diff := func(a, b uint8) int {
				if a > b {
					return int(a - b)
				}
				return int(b - a)
			}
			if diff(got.R, cr) > 20 || diff(got.G, cg) > 20 || diff(got.B, cb) > 20 {
				t.Fatalf("cursor corner pixel over opaque selection = %+v, want cursor RGB(%d,%d,%d)", got, cr, cg, cb)
			}
		}
	})

	t.Run("search-and-selection-and-clear-on-reset", func(t *testing.T) {
		// Platforms without offscreen rendering, such as Android, paint the selected screen into the overlay instead.
		for _, tc := range []struct {
			name string
			env  *core.Environment
		}{
			{"host", nil},
			{"without-offscreen", &core.Environment{OS: core.OSAndroid, CanRenderDrawings: false}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				catppuccin, err := GhosttyTheme("Catppuccin Mocha")
				if err != nil {
					t.Fatal(err)
				}
				catppuccin.Search = core.RGB(0xffee55)
				catppuccin.SearchText = core.RGB(0x111111)
				catppuccin.SearchSelected = core.RGB(0xff8844)
				catppuccin.SearchSelectedText = core.RGB(0x000000)

				term := protocolTerminal(t, Options{Conn: newRecordingConn()})
				ref := &Ref{}
				app := nsgotest.Start(t, func(*core.Scope) core.Node {
					return View{
						Terminal:  term,
						Ref:       ref,
						TestID:    "term",
						NoKeyBar:  true,
						Theme:     catppuccin,
						DarkTheme: catppuccin,
						Style:     core.Style{Width: core.Pct(100), Height: core.Pct(100)},
					}
				}, nsgotest.Size(320, 160))
				if tc.env != nil {
					app.SetEnvironment(*tc.env)
				}
				term.Feed([]byte("\x1b[?25lalpha target beta\r\nsecond target line"))
				app.Settle()

				term.Search("target")
				app.WaitUntil(time.Second, func() bool { return term.SearchStatus().Total == 2 && !term.SearchStatus().Searching })
				app.Settle()

				app.Post(func() { ref.SelectAll() })
				app.Settle()

				// The selected layer must include search highlights and keep search text colors: the offscreen image where the platform renders drawings, else the overlay that paints the selected screen itself.
				var selDrawing *driver.Drawing
				if hostRendersDrawings(app, ref) {
					src := ref.v.selOffscreen.Source()
					if src.Offscreen == nil || src.Offscreen.Drawing == nil {
						t.Fatal("selection offscreen image has no drawing where the platform renders drawings")
					}
					selDrawing = src.Offscreen.Drawing
				} else {
					overlay := selectionOverlayCanvas(t, app).Drawing
					if overlay == nil {
						t.Fatal("selection overlay has no drawing")
					}
					selDrawing = overlay
				}
				foundSearchRect, foundSearchText := false, false
				var fill core.Color
				for i := range selDrawing.Ops {
					op := &selDrawing.Ops[i]
					if op.Kind == driver.DrawFillColor {
						fill = op.Color
					}
					if op.Kind == driver.DrawRect && (fill == catppuccin.Search || fill == catppuccin.SearchSelected) {
						foundSearchRect = true
					}
					if op.Kind == driver.DrawFillText && strings.Contains(selDrawing.OpText(op), "target") &&
						(fill == catppuccin.SearchText || fill == catppuccin.SearchSelectedText) {
						foundSearchText = true
					}
				}
				if !foundSearchRect || !foundSearchText {
					t.Fatalf("selected layer missing search highlight: rect=%v text=%v", foundSearchRect, foundSearchText)
				}

				// Copy puts the selected text on the clipboard.
				app.Post(func() { ref.Copy() })
				app.Settle()
				if got := app.Clipboard; !strings.Contains(got, "alpha target beta") || !strings.Contains(got, "second target line") {
					t.Fatalf("Copy clipboard = %q", got)
				}

				// Terminal.Reset clears selection and empties the selection overlay canvas.
				term.Reset()
				app.Settle()
				if ref.Selected() {
					t.Fatal("Ref.Selected() = true after Terminal.Reset")
				}
				if selCanvas := selectionOverlayCanvas(t, app); selCanvas.Drawing != nil && len(selCanvas.Drawing.Ops) != 0 {
					t.Fatalf("selection overlay still has %d ops after Terminal.Reset", len(selCanvas.Drawing.Ops))
				}
			})
		}
	})

	t.Run("transparent-default-and-scroll-while-selecting", func(t *testing.T) {
		h := newSelectionTreeHarness(t, func(v *View) {
			v.Transparent = true
		}, core.Size{Width: 480, Height: 240})
		v := h.ref.v
		for i := range 60 {
			h.term.Feed([]byte(fmt.Sprintf("scroll-line-%03d\r\n", i)))
		}
		h.drain()

		if v.selMode != selOverlayRect {
			t.Fatalf("Transparent default selMode = %v, want selOverlayRect", v.selMode)
		}

		// Scroll to mid-scrollback, start selecting at row 2, then scroll down
		// 5 rows while holding the pointer fixed in scroll-content coordinates
		// so the viewport moves past the anchor and extends the selection.
		midRow := 20
		h.term.mu.Lock()
		h.term.term.ScrollToRow(midRow)
		h.term.mu.Unlock()
		h.term.redraw()
		h.drain()

		v.pressDown(core.PressEvent{Position: h.cellPoint(0, 2, 0.2, 0.5), Clicks: 1})
		v.mouseMove(core.MouseEvent{Position: h.cellPoint(10, 2, 0.8, 0.5)})
		h.drain()

		// A scroll that stays on the row moves the rows' layer and draws no
		// canvas again.
		mainBefore := v.mainDraws
		curY := v.scrollY
		v.scrolled(core.ScrollEvent{
			Offset:      core.Point{Y: core.Points(curY + 1.0)},
			Size:        core.Size{Width: 480, Height: 240},
			ContentSize: core.Size{Width: 480, Height: v.content.GetUntracked()},
		})
		commits, _ := h.drain()
		if canvases, _ := countCanvasItems(commits); v.mainDraws != mainBefore || canvases != 0 {
			t.Fatalf("a scroll within a row drew the screen %d times and sent %d canvases, want none", v.mainDraws-mainBefore, canvases)
		}
		if past := v.layer.past.GetUntracked(); past != 1 {
			t.Fatalf("a scroll by a point within a row moved the rows by %v", past)
		}

		// Scrolling up by 5 rows with pointer near the top of the new viewport
		// must extend selection across 5+ rows and update both canvases.
		targetY := max(0.0, curY-5*float64(v.cellH))
		v.lastMouse = core.Point{
			X: core.Points(v.padX + 10*v.cellW),
			Y: core.Points(targetY + float64(v.padY) + 0.5*float64(v.cellH)),
		}
		v.scrolled(core.ScrollEvent{
			Offset:      core.Point{Y: core.Points(targetY)},
			Size:        core.Size{Width: 480, Height: 240},
			ContentSize: core.Size{Width: 480, Height: v.content.GetUntracked()},
		})
		h.drain()
		if v.mainDraws == mainBefore {
			t.Fatal("scrolling 5 rows while selecting did not redraw main canvas")
		}
		if len(v.selSpans) < 5 {
			t.Fatalf("scrolling up 5 rows while selecting left only %d selected rows", len(v.selSpans))
		}
		v.pressUp(core.PressEvent{Position: v.lastMouse})
		h.drain()
	})
}

// TestSelectionDragPerformance logs engine drag latency and (when a windowless
// renderer is available) 2x RenderDrawing latency for a 1920x1080 CJK screen.
func TestSelectionDragPerformance(t *testing.T) {
	h := newSelectionTreeHarness(t, nil, core.Size{Width: 1920, Height: 1080})
	v := h.ref.v
	populateDenseCJK(h.term, v.rows)
	initCommits, _ := h.drain()
	var mainDrawing *driver.Drawing
	for _, b := range initCommits {
		for _, it := range b.Items {
			if it.Kind == driver.ItemCanvas {
				mainDrawing = it.Drawing
			}
		}
	}

	v.pressDown(core.PressEvent{Position: h.cellPoint(0, 0, 0.2, 0.5), Clicks: 1})
	h.drain()

	var dragDurs []time.Duration
	steps := min(50, v.rows-1)
	canvasItems := 0
	for i := 1; i <= steps; i++ {
		t0 := time.Now()
		v.mouseMove(core.MouseEvent{Position: h.cellPoint(min(v.cols-1, i*4), i, 0.8, 0.5)})
		commits, _ := h.drain()
		dragDurs = append(dragDurs, time.Since(t0))
		n, _ := countCanvasItems(commits)
		canvasItems += n
	}
	v.pressUp(core.PressEvent{Position: h.cellPoint(min(v.cols-1, steps*4), steps, 0.8, 0.5)})
	h.drain()

	if canvasItems != 0 {
		t.Fatalf("1920x1080 default-theme drag emitted %d ItemCanvas items, want 0", canvasItems)
	}

	slices.Sort(dragDurs)
	p50 := dragDurs[len(dragDurs)/2]
	p95 := dragDurs[(len(dragDurs)*95)/100]
	t.Logf("1920x1080 CJK (%dx%d) drag engine latency: p50=%v p95=%v max=%v (ItemCanvas=0)", v.cols, v.rows, p50, p95, dragDurs[len(dragDurs)-1])

	if mainDrawing != nil {
		var mainDurs []time.Duration
		for range 5 {
			t0 := time.Now()
			_, err := nsgotest.Render(mainDrawing, core.Size{Width: 1920, Height: 1080}, 2)
			if errors.Is(err, nsgotest.ErrNoPlayer) {
				return
			}
			if err != nil {
				t.Fatalf("RenderDrawing main canvas: %v", err)
			}
			mainDurs = append(mainDurs, time.Since(t0))
		}
		slices.Sort(mainDurs)
		t.Logf("1920x1080 2x RenderDrawing full CJK text canvas: p50=%v max=%v (ops=%d)",
			mainDurs[len(mainDurs)/2], mainDurs[len(mainDurs)-1], len(mainDrawing.Ops))
	}
}
