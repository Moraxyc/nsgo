package richeditor_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// lines is a document of n one-line paragraphs, "Row 00" on.
func lines(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("Row %02d", i)
	}
	return strings.Join(out, "\n\n") + "\n"
}

func setLines(t *testing.T, s *richeditor.Session, n int) {
	t.Helper()
	doc, err := richeditor.ParseMarkdown(s.State().Doc.Type.Schema, lines(n))
	if err != nil {
		t.Fatal(err)
	}
	s.SetContent(doc)
}

// lineHeight styles paragraphs 20 points tall.
func lineHeight(v *richeditor.View) {
	v.Styles.Nodes = map[string]core.Style{"paragraph": {FontSize: 14, LineHeight: 20}}
}

func column(w, h core.Points, kids ...core.Node) core.Node {
	st := core.Style{Width: core.Pt(w), FlexShrink: core.NoShrink}
	if h > 0 {
		st.Height = core.Pt(h)
	}
	return core.View{Style: st, Children: kids}
}

func sized(s *richeditor.Session, id string, style core.Style, more ...func(*richeditor.View)) core.Node {
	v := richeditor.View{Editor: s, TestID: id, Style: style}
	lineHeight(&v)
	for _, f := range more {
		f(&v)
	}
	return v
}

func pageBox(app *nsgotest.App, selector string) core.Bounds {
	app.Settle()
	return app.FindMounted(selector).Bounds()
}

func near(a, b core.Points) bool { return math.Abs(float64(a-b)) < 1 }

// caretTo puts the caret at pos and asks to see it, as a key does.
func caretTo(app *nsgotest.App, s *richeditor.Session, pos int) {
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, pos, pos)).ScrollIntoView())
	})
	app.Settle()
}

func docEnd(s *richeditor.Session) int { return s.State().Doc.Content.Size - 1 }

func insert(app *nsgotest.App, s *richeditor.Session, text string) {
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().InsertText(text, st.Selection.From(), st.Selection.To()).ScrollIntoView())
	})
	app.Settle()
}

func TestSizeFollowsTheDocument(t *testing.T) {
	auto, capped, held, fixed := session(t, lines(1)), session(t, lines(1)), session(t, lines(1)), session(t, lines(1))
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return column(300, 700,
			sized(auto, "auto", core.Style{}),
			sized(capped, "capped", core.Style{MaxHeight: core.Pt(60)}),
			sized(held, "held", core.Style{MinHeight: core.Pt(50)}),
			sized(fixed, "fixed", core.Style{Height: core.Pt(120)}))
	}, desktop())
	check := func(when string, want map[string]core.Points) {
		t.Helper()
		for id, h := range want {
			b := pageBox(app, "id:"+id)
			if !near(b.Size.Height, h) || b.Size.Width != 300 {
				t.Errorf("%s: %s is %v, want 300 by %v", when, id, b.Size, h)
			}
		}
	}
	check("one line", map[string]core.Points{"auto": 20, "capped": 20, "held": 50, "fixed": 120})
	set := func(n int) {
		for _, s := range []*richeditor.Session{auto, capped, held, fixed} {
			app.Post(func() { setLines(t, s, n) })
		}
		app.Settle()
	}
	set(8)
	check("eight lines", map[string]core.Points{"auto": 160, "capped": 60, "held": 160, "fixed": 120})
	caretTo(app, capped, docEnd(capped))
	last := app.QueryMounted("text:Row 07")[1].Bounds()
	if box := pageBox(app, "id:capped"); last.Origin.Y < box.Origin.Y || last.Origin.Y+last.Size.Height > box.Origin.Y+box.Size.Height+0.5 {
		t.Errorf("the last line %v is outside the full editor %v", last, box)
	}
	set(2)
	check("two lines", map[string]core.Points{"auto": 40, "capped": 40, "held": 50, "fixed": 120})
	if off := app.FindMounted("id:capped >> id:rich-editor-scroll").Offset.Y; off != 0 {
		t.Errorf("all of it shows, scrolled to %v", off)
	}
}

func TestSizeWithFlexIgnoresTheDocument(t *testing.T) {
	long, short := session(t, lines(60)), session(t, strings.Repeat("a long line of words ", 40)+"\n")
	for name, grow := range map[string]func(*richeditor.View){
		"Style":     func(v *richeditor.View) { v.Style.FlexGrow = 1 },
		"StyleFunc": func(v *richeditor.View) { v.StyleFunc = func() core.Style { return core.Style{FlexGrow: 1} } },
		"Class":     func(v *richeditor.View) { v.Class = "flex-1" },
	} {
		t.Run(name, func(t *testing.T) {
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.Group{
					column(300, 340, core.View{TestID: "bar", Style: core.Style{Height: core.Pt(40)}},
						sized(long, "tall", core.Style{}, grow), sized(short, "beside", core.Style{}, grow)),
					core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(300), Height: core.Pt(60)}, Children: []core.Node{
						core.View{TestID: "side", Style: core.Style{Width: core.Pt(100)}}, sized(short, "wide", core.Style{}, grow)}},
				}
			}, desktop())
			for id, want := range map[string]core.Size{"bar": {Width: 300, Height: 40}, "tall": {Width: 300, Height: 150}, "beside": {Width: 300, Height: 150},
				"side": {Width: 100, Height: 60}, "wide": {Width: 200, Height: 60}} {
				if got := pageBox(app, "id:"+id).Size; got != want {
					t.Errorf("%s is %v, want %v", id, got, want)
				}
			}
		})
	}
}

func TestSizeCountsThePaddingAndKeepsTheSinkAtTheCaret(t *testing.T) {
	s := session(t, lines(2))
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return column(300, 0, sized(s, "rich", core.Style{Padding: core.Symmetric(8, 12)}))
	}, desktop())
	app.Press("text:Row 01")
	if h := pageBox(app, "id:rich").Size.Height; !near(h, 56) {
		t.Fatalf("two lines and the padding are %v tall, want 56", h)
	}
	caret, sink := pageBox(app, "id:rich-editor-caret"), pageBox(app, "role:textbox")
	if !near(caret.Origin.X, sink.Origin.X) || !near(caret.Origin.Y, sink.Origin.Y) {
		t.Fatalf("the sink is at %v, the caret at %v", sink.Origin, caret.Origin)
	}
}

// inPage is an editor as tall as its document in a page 120 points tall,
// with room above and below it.
func inPage(kids ...core.Node) func(*core.Scope) core.Node {
	return func(*core.Scope) core.Node {
		pad := core.View{Style: core.Style{Height: core.Pt(60)}}
		return core.Scroll{TestID: "page", Style: core.Style{Width: core.Pt(300), Height: core.Pt(120)},
			Children: append(append([]core.Node{pad}, kids...), pad)}
	}
}

func TestCaretStaysInViewInThePageAround(t *testing.T) {
	s := session(t, lines(20))
	app := nsgotest.Start(t, inPage(sized(s, "rich", core.Style{})), desktop())
	app.Focus("role:textbox")
	page := pageBox(app, "id:page")
	inView := func(when string) {
		t.Helper()
		c := pageBox(app, "id:rich-editor-caret")
		if c.Origin.Y < page.Origin.Y || c.Origin.Y+c.Size.Height > page.Origin.Y+page.Size.Height {
			t.Fatalf("%s: the caret %v is outside the page %v", when, c, page)
		}
	}
	offset := func() core.Points { return app.Find("id:page").Offset.Y }

	caretTo(app, s, docEnd(s))
	inView("at the end")
	app.Post(func() { s.HandleKey("Enter") })
	inView("on a new line")
	insert(app, s, "Last")
	inView("typing there")

	// Typing in view leaves the page where the user put it.
	app.ScrollTo("id:page", core.Point{Y: 380})
	app.Settle()
	inView("scrolled")
	for range 5 {
		insert(app, s, "x")
	}
	if got := offset(); got != 380 {
		t.Fatalf("typing in view moved the page to %v", got)
	}

	// What is not typed at the caret leaves a page scrolled elsewhere.
	app.ScrollTo("id:page", core.Point{})
	app.Post(func() { s.Dispatch(s.State().Tr().Delete(0, 8)) })
	app.Settle()
	if got := offset(); got != 0 {
		t.Fatalf("an edit elsewhere moved the page to %v", got)
	}
	insert(app, s, "y")
	inView("typing again")
}

func TestPageFollowsTheFocusedViewOfASession(t *testing.T) {
	s := session(t, lines(20))
	app := nsgotest.Start(t, inPage(sized(s, "one", core.Style{}), sized(s, "two", core.Style{})), desktop())
	app.Focus("id:one >> role:textbox")
	caretTo(app, s, 1)
	insert(app, s, "x")
	if got := app.Find("id:page").Offset.Y; got > 60 {
		t.Fatalf("typing in the first view took the page to %v, at the second", got)
	}
}

func TestCaretStaysInViewAsTheBoxGetsShorter(t *testing.T) {
	s := session(t, lines(40))
	var height *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		height = core.NewSignal(cx, core.Points(300))
		return sized(s, "rich", core.Style{Width: core.Pt(300)}, func(v *richeditor.View) {
			v.StyleFunc = func() core.Style { return core.Style{Height: core.Pt(height.Get())} }
		})
	}, desktop())
	app.Focus("role:textbox")
	resize := func(h core.Points) {
		app.Post(func() { height.Set(h) })
		app.Settle()
	}
	offset := func() core.Points { return app.Find("id:rich-editor-scroll").Offset.Y }
	// The very end, where no more room is left below the caret.
	caretTo(app, s, docEnd(s))
	resize(120)
	if got := offset(); got != 800-120 {
		t.Fatalf("scrolled to %v, want the end at %v", got, 800-120)
	}
	resize(300)
	app.ScrollTo("id:rich-editor-scroll", core.Point{Y: 100})
	resize(120)
	if got := offset(); got != 100 {
		t.Fatalf("a caret out of view was brought back, to %v", got)
	}
}

func TestContentGapSpacesTheBlocks(t *testing.T) {
	for name, set := range map[string]func(*richeditor.View){
		"Style": func(v *richeditor.View) { v.Styles.Content = core.Style{Gap: 24} },
		"Class": func(v *richeditor.View) { v.Classes.Content = "gap-6" },
	} {
		t.Run(name, func(t *testing.T) {
			s := session(t, lines(3))
			app := nsgotest.Start(t, func(*core.Scope) core.Node { return column(300, 0, sized(s, "rich", core.Style{}, set)) }, desktop())
			app.Focus("role:textbox")
			app.Post(func() { s.Run(richeditor.SelectAll) })
			for i, want := range []core.Points{0, 44, 88} {
				if got := pageBox(app, fmt.Sprintf("text:Row %02d", i)).Origin.Y; !near(got, want) {
					t.Errorf("line %d is at %v, want %v", i, got, want)
				}
			}
			if h := pageBox(app, "id:rich").Size.Height; !near(h, 108) {
				t.Errorf("the editor is %v tall, want 108", h)
			}
		})
	}
}

func TestScrollAndContentSizeReachTheApp(t *testing.T) {
	s := session(t, lines(20))
	var ref richeditor.Ref
	var events []core.ScrollEvent
	var sizes []core.Size
	var app *nsgotest.App
	offset := func() (at core.Points) {
		app.Post(func() { at = ref.ScrollOffset().Y })
		app.Settle()
		return at
	}
	app = nsgotest.Start(t, func(*core.Scope) core.Node {
		return sized(s, "rich", core.Style{Width: core.Pt(300), Height: core.Pt(100)}, func(v *richeditor.View) {
			v.Ref = &ref
			v.Styles.Content = core.Style{Padding: core.Symmetric(10, 15)}
			v.OnScroll = func(e core.ScrollEvent) { events = append(events, e) }
			v.OnContentSizeChange = func(size core.Size) { sizes = append(sizes, size) }
		})
	}, desktop())
	app.Settle()
	if want := []core.Size{{Width: 270, Height: 400}}; !slices.Equal(sizes, want) {
		t.Fatalf("sizes %v, want %v", sizes, want)
	}
	app.ScrollTo("id:rich-editor-scroll", core.Point{Y: 50})
	app.Settle()
	if len(events) == 0 || events[len(events)-1].Offset.Y != 50 || events[len(events)-1].ContentSize.Height != 420 || offset() != 50 {
		t.Fatalf("events %+v, offset %v", events, offset())
	}
	if len(sizes) != 1 {
		t.Fatalf("scrolling reported sizes %v", sizes)
	}

	// Set in the turn the document changes, to where it goes by then.
	app.Post(func() {
		setLines(t, s, 30)
		ref.ScrollTo(core.Point{Y: 450}, false)
	})
	app.Settle()
	if got := app.Find("id:rich-editor-scroll").Offset.Y; got != 450 || offset() != 450 {
		t.Fatalf("scrolled to %v (%v), want 450", got, offset())
	}
	app.Post(func() { ref.ScrollTo(core.Point{Y: 1e6}, false) })
	app.Settle()
	if got := app.Find("id:rich-editor-scroll").Offset.Y; got != 620-100 {
		t.Fatalf("scrolled to %v, want the end at 520", got)
	}

	// One line is shorter than the editor: its own size all the same.
	app.Post(func() { setLines(t, s, 1) })
	app.Settle()
	if want := []core.Size{{Width: 270, Height: 400}, {Width: 270, Height: 600}, {Width: 270, Height: 20}}; !slices.Equal(sizes, want) {
		t.Fatalf("sizes %v, want %v", sizes, want)
	}
	app.Post(func() {
		setLines(t, s, 2)
	})
	app.Settle()
	app.Post(func() { s.Dispatch(s.State().Tr().Delete(8, 16)) })
	app.Settle()
	if want := []core.Size{{Width: 270, Height: 40}, {Width: 270, Height: 20}}; !slices.Equal(sizes[3:], want) {
		t.Fatalf("sizes %v after a line came and went, want %v", sizes[3:], want)
	}
	var none *richeditor.Ref
	none.ScrollTo(core.Point{}, false)
	if none.ScrollOffset() != (core.Point{}) || (&richeditor.Ref{}).ScrollOffset() != (core.Point{}) {
		t.Fatal("an unmounted editor has an offset")
	}
}

func TestRevealPositionAlignsInTheEditorAndThePage(t *testing.T) {
	for _, c := range []struct {
		name     string
		align    core.ScrollAlignment
		animated bool
		top      core.Points
	}{
		{"default", core.ScrollAlignDefault, false, 4},
		{"start", core.ScrollAlignStart, false, 4},
		{"center", core.ScrollAlignCenter, false, 50},
		{"end", core.ScrollAlignEnd, false, 96},
		{"animated", core.ScrollAlignEnd, true, 96},
	} {
		t.Run(c.name, func(t *testing.T) {
			for name, root := range map[string]func(*richeditor.Session, *richeditor.Ref) func(*core.Scope) core.Node{
				"editor": func(s *richeditor.Session, ref *richeditor.Ref) func(*core.Scope) core.Node {
					return func(*core.Scope) core.Node {
						return sized(s, "rich", core.Style{Width: core.Pt(300), Height: core.Pt(120)}, func(v *richeditor.View) { v.Ref = ref })
					}
				},
				"page": func(s *richeditor.Session, ref *richeditor.Ref) func(*core.Scope) core.Node {
					return inPage(sized(s, "rich", core.Style{}, func(v *richeditor.View) { v.Ref = ref }))
				},
			} {
				s := session(t, lines(40))
				var ref richeditor.Ref
				app := nsgotest.Start(t, root(s, &ref), desktop())
				app.Settle()
				_, inside := blockPositions(s.State().Doc, 20)
				app.Post(func() { ref.RevealPosition(inside, c.align, c.animated) })
				if got := pageBox(app, "text:Row 20").Origin.Y; !near(got, c.top) {
					t.Errorf("in the %s the line is at %v, want %v", name, got, c.top)
				}
			}
		})
	}
}

func TestInputAccessoryAndFileDrops(t *testing.T) {
	s := session(t, lines(1))
	var got []string
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.InputAccessoryViewID = "format"
		v.OnFileDrop = func(uris []string) { got = append(got, uris...) }
		v.OnFileDragEnter = func() { got = append(got, "enter") }
	}), desktop())
	if id := app.Find("role:textbox").Input.AccessoryID; id != "format" {
		t.Fatalf("accessory %q", id)
	}
	before := s.Markdown()
	app.DropFiles("id:rich-editor-content", "file:///tmp/a.png")
	if want := []string{"enter", "file:///tmp/a.png"}; !slices.Equal(got, want) || s.Markdown() != before {
		t.Fatalf("got %v, want %v, document %q", got, want, s.Markdown())
	}
}

func TestTableGripPressReachesTheApp(t *testing.T) {
	for _, name := range []string{"desktop", "phone"} {
		t.Run(name, func(t *testing.T) {
			env := desktop()
			if name == "phone" {
				env = phone(t, core.OSIOS)
			} else {
				richeditor.NeedsDesktop(t)
			}
			s := session(t, "Before\n\n| a | b |\n| --- | --- |\n| c | d |\n")
			var got []richeditor.TableMenu
			app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
				v.OnTableMenu = func(m richeditor.TableMenu) {
					if _, ok := s.State().Selection.(*richeditor.CellSelection); !ok {
						t.Errorf("called before it selected: %T", s.State().Selection)
					}
					got = append(got, m)
				}
			}), env)
			caretTo(app, s, 12)
			box := func(i int) core.Bounds {
				return app.Find(fmt.Sprintf("id:rich-editor-table-grip >> nth=%d", i)).Bounds()
			}
			column, row := box(1), box(2)
			app.Press("id:rich-editor-table-grip >> nth=1")
			app.Press("id:rich-editor-table-grip >> nth=2")
			want := []richeditor.TableMenu{{Table: 8, Row: -1, Column: 1, Bounds: column}, {Table: 8, Row: 0, Column: -1, Bounds: row}}
			if !slices.Equal(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
			if name == "desktop" {
				app.Drag("id:rich-editor-table-grip >> nth=0", core.Point{}, core.Point{X: 250})
				if len(got) != 2 {
					t.Fatalf("a drag opened the menu: %+v", got[2:])
				}
			}
		})
	}
}

func TestFullWidthTableFillsTheEditor(t *testing.T) {
	start := func(o richeditor.TableOptions, widths ...float64) (*nsgotest.App, *richeditor.Session) {
		s, err := richeditor.NewSession(richeditor.SessionConfig{Markdown: "| a | b |\n| --- | --- |\n| c | d |\n| e | f |\n",
			Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.TableKit(o))})
		if err != nil {
			t.Fatal(err)
		}
		for i, w := range widths {
			if !s.Run(richeditor.SetColumnWidth(i, w, 0)) {
				t.Fatal("width")
			}
		}
		app := nsgotest.Start(t, view(s), desktop())
		app.Settle()
		return app, s
	}
	columns := func(app *nsgotest.App) [2]core.Points {
		a, b := pageBox(app, "id:rich-editor-table-band >> nth=0"), pageBox(app, "id:rich-editor-table-band >> nth=1")
		return [2]core.Points{a.Origin.X + 3, b.Origin.X + 3}
	}
	full := richeditor.TableOptions{FullWidth: true}
	app, _ := start(richeditor.TableOptions{}, 100, 100)
	if got := columns(app); got != [2]core.Points{100, 200} {
		t.Fatalf("columns end at %v, want their widths", got)
	}
	app, s := start(full, 100, 100)
	if got := columns(app); got != [2]core.Points{100, 500} {
		t.Fatalf("full-width columns end at %v, want 100 and the editor's 500", got)
	}
	// Narrowing the stretched column shows nothing, so it saves nothing.
	app.Drag("id:rich-editor-table-band >> nth=1", core.Point{}, core.Point{X: -50})
	if got := richeditor.ColumnWidths(s.State().Doc.Child(0)); !slices.Equal(got, []float64{100, 100}) {
		t.Fatalf("widths %v after narrowing the stretched column", got)
	}
	app.Drag("id:rich-editor-table-band >> nth=0", core.Point{}, core.Point{X: 50})
	if got := columns(app); got != [2]core.Points{150, 500} {
		t.Fatalf("columns end at %v after widening the first", got)
	}
	app, s = start(full, 300, 300)
	if got := columns(app); got != [2]core.Points{300, 600} {
		t.Fatalf("wide columns end at %v, want their widths", got)
	}
}

// TestWideTableBordersReachItsLastColumn has a table wider than its editor
// hold all its columns, so its own borders go as far as its cells'.
func TestWideTableBordersReachItsLastColumn(t *testing.T) {
	for name, tc := range map[string]struct {
		o      richeditor.TableOptions
		widths []float64
		want   core.Points
	}{
		"full width":       {richeditor.TableOptions{FullWidth: true}, []float64{300, 300}, 601},
		"a column unsized": {richeditor.TableOptions{}, []float64{600}, 626},
		"within":           {richeditor.TableOptions{FullWidth: true}, []float64{100, 100}, 500},
		"all sized":        {richeditor.TableOptions{}, []float64{100, 100}, 201},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := richeditor.NewSession(richeditor.SessionConfig{Markdown: "| a | b |\n| --- | --- |\n| c | d |\n",
				Extensions: append(richeditor.StarterKit(richeditor.StarterOptions{}), richeditor.TableKit(tc.o))})
			if err != nil {
				t.Fatal(err)
			}
			for i, w := range tc.widths {
				if !s.Run(richeditor.SetColumnWidth(i, w, 0)) {
					t.Fatal("width")
				}
			}
			app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
				v.Styles.Nodes = map[string]core.Style{"table": {Borders: core.Edges{Top: 1, Left: 1}, BorderColor: core.RGB(0)}}
			}), desktop())
			app.Settle()
			cell := app.Find("text:b").Parent
			table := cell.Parent
			if got := table.Frame.Size.Width; got != tc.want || cell.Frame.Origin.X+cell.Frame.Size.Width != got {
				t.Fatalf("the table is %v wide, its last cell ends at %v, want %v", got, cell.Frame.Origin.X+cell.Frame.Size.Width, tc.want)
			}
		})
	}
}

func TestTouchHandleFollowsTheFingerAsThePageScrolls(t *testing.T) {
	s := session(t, lines(20))
	app := nsgotest.Start(t, inPage(sized(s, "rich", core.Style{})), phone(t, core.OSAndroid))
	app.Settle()
	app.LongPressAt("id:rich-editor-content", core.Point{X: 5, Y: 10})
	caret, _ := richeditor.PageCoordsIn(app, s, s.State().Selection.To(), 1)
	handle := pageBox(app, "id:rich-editor-selection-handle-end")
	down := core.Point{X: handle.Size.Width / 2, Y: handle.Size.Height / 2}
	finger := app.Touch("id:rich-editor-selection-handle-end", down)
	// Past the page's bottom edge, where each move scrolls it on.
	to := func(y float64) core.Point {
		return core.Point{X: down.X, Y: down.Y + core.Points(y-caret.Y-caret.Height/2)}
	}
	for i := range 6 {
		finger.Move(to(140 + float64(i)))
	}
	app.Settle()
	scrolled := app.Find("id:page").Offset.Y
	if scrolled < 40 {
		t.Fatalf("the page followed the handle to %v only", scrolled)
	}
	want, _ := richeditor.PagePosIn(app, s, caret.X, 70)
	finger.Move(to(70))
	if got := s.State().Selection.To(); got != want {
		t.Fatalf("the selection ends at %d, want %d under the finger, the page at %v", got, want, scrolled)
	}
	finger.Lift()
}
