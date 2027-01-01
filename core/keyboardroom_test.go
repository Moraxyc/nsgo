package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// keyboardOver focuses testID in h's 400 by 800 surface with a 300 high keyboard over it, on a platform that gives the scroll view around it the room.
func keyboardOver(h *host, os OS, testID string) {
	h.t.Helper()
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: h.find(testID).id})
	h.tree.SetEnvironment(Environment{OS: os, KeyboardHeight: 300, KeyboardScrollRoom: true})
	for range 3 {
		h.commit()
		h.drain()
	}
}

// scrolls are the scrolls to an offset sent to testID in the next commits, each reported back as the platform does.
func (h *host) scrolls(testID string) []Point {
	h.t.Helper()
	n := h.find(testID)
	var to []Point
	for range 3 {
		for _, it := range h.commit().Items {
			if it.ID == n.id && it.Kind == driver.ItemScrollTo {
				to = append(to, it.Point)
			}
		}
		h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: n.id, Point: n.scroll.Offset, Count: n.scroll.Issued()})
		h.drain()
	}
	return to
}

// ScrollToEnd ends where a drag does with the keyboard up: past the content by what the keyboard covers of the scroll view around the focused input (#7517).
func TestScrollToEndAboveKeyboard(t *testing.T) {
	for _, c := range []struct {
		name   string
		os     OS
		focus  string
		env    Environment
		height Length
		want   Points
	}{
		{name: "Android", os: OSAndroid, focus: "field", want: 1500},
		{name: "iOS", os: OSIOS, focus: "field", want: 1500},
		{name: "Android with an accessory bar", os: OSAndroid, focus: "barred", want: 1540},
		{name: "iOS with an accessory bar", os: OSIOS, focus: "barred", want: 1500},
		{name: "a field outside", os: OSAndroid, focus: "outside", want: 1200},
		{name: "partly covered", os: OSAndroid, focus: "field", height: Pt(700), want: 1500},
		{name: "above the keyboard", os: OSAndroid, focus: "field", height: Pt(500), want: 1500},
	} {
		t.Run(c.name, func(t *testing.T) {
			var ref Ref
			height := c.height
			if height == (Length{}) {
				height = Pt(800)
			}
			h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
				return View{Style: Style{Height: Pt(800)}, Children: []Node{
					Scroll{Ref: &ref, TestID: "scroll", Style: Style{Height: height}, Children: []Node{
						Input{TestID: "field", Style: Style{Height: Pt(50)}},
						Input{TestID: "barred", InputAccessoryViewID: "bar", Style: Style{Height: Pt(50)}},
						View{Style: Style{Height: Pt(1900)}},
					}},
					Input{TestID: "outside", Style: Style{Position: Absolute, Top: Pt(0), Height: Pt(20)}},
					InputAccessoryView{ID: "bar", Children: []Node{View{Style: Style{Height: Pt(40)}}}},
				}}
			})
			keyboardOver(h, c.os, c.focus)
			ref.ScrollToEnd(false)
			if to := h.scrolls("scroll"); len(to) != 1 || to[0].Y != c.want {
				t.Errorf("ScrollToEnd went to %v, want %v", to, c.want)
			}
			h.tree.SetEnvironment(Environment{OS: c.os, KeyboardScrollRoom: true})
			ref.ScrollToEnd(false)
			if to := h.scrolls("scroll"); len(to) != 1 || to[0].Y != 2000-h.find("scroll").frame.Size.Height {
				t.Errorf("without the keyboard ScrollToEnd went to %v", to)
			}
		})
	}
}

// A platform that leaves the scroll view as it is keeps the end where it was.
func TestScrollToEndWithoutKeyboardRoom(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
		return Scroll{Ref: &ref, TestID: "scroll", Style: Style{Height: Pt(800)}, Children: []Node{
			Input{TestID: "field", Style: Style{Height: Pt(50)}},
			View{Style: Style{Height: Pt(1950)}},
		}}
	})
	keyboardOver(h, OSWeb, "field")
	h.tree.SetEnvironment(Environment{OS: OSWeb, KeyboardHeight: 300})
	ref.ScrollToEnd(false)
	if to := h.scrolls("scroll"); len(to) != 1 || to[0].Y != 1200 {
		t.Errorf("ScrollToEnd went to %v, want 1200", to)
	}
}

// Only the innermost scroll view gets the room, and a sheet the platform sized is at the bottom of the surface.
func TestScrollToEndAboveKeyboardInSheet(t *testing.T) {
	var outer, inner Ref
	h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
		return View{Children: []Node{Modal{TestID: "sheet", Presentation: ModalPageSheet, Children: []Node{
			Scroll{Ref: &outer, TestID: "outer", Style: Style{Height: Pt(740)}, Children: []Node{
				Scroll{Ref: &inner, TestID: "inner", Style: Style{Height: Pt(740)}, Children: []Node{
					Input{TestID: "field", Style: Style{Height: Pt(50)}},
					View{Style: Style{Height: Pt(1950)}},
				}},
				View{Style: Style{Height: Pt(260)}},
			}},
		}}}}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventModalSize, ID: h.find("sheet").id, Size: Size{Width: 400, Height: 740}})
	keyboardOver(h, OSIOS, "field")
	inner.ScrollToEnd(false)
	if to := h.scrolls("inner"); len(to) != 1 || to[0].Y != 2000-740+300 {
		t.Errorf("the inner view went to %v, want 1560", to)
	}
	outer.ScrollToEnd(false)
	if to := h.scrolls("outer"); len(to) != 1 || to[0].Y != 1000-740 {
		t.Errorf("the outer view went to %v, want 260", to)
	}
	// The outer view took the inner one up from the keyboard, all but 40 of it.
	inner.ScrollToEnd(false)
	if to := h.scrolls("inner"); len(to) != 1 || to[0].Y != 2000-740+40 {
		t.Errorf("scrolled up, the inner view went to %v, want 1300", to)
	}
}

// A list ends above the keyboard, with rows measured on the way there, and the keyboard alone does not move it: the platform scrolls the focused input clear.
func TestListEndAboveKeyboard(t *testing.T) {
	const estimated = 20
	field := Input{TestID: "field", Style: Style{Height: Pt(50)}}
	for _, c := range []struct {
		name string
		list List
		// open is the list's offset as it opens, behind where a row more takes it from there once the keyboard is up, and grown where one takes it from its end above the keyboard.
		open, behind, grown Points
	}{
		{"from its start", List{Header: field}, 0, 0, 1550},
		{"following its end", List{Alignment: ListAlignEnd, Footer: field}, 1250, 1600, 1600},
		// A chat keeps its distance from its end. Its new row, the furthest from there, is not measured yet.
		{"inverted", List{Inverted: true, Header: field}, 1250, 1250 + estimated, 1550 + estimated},
	} {
		t.Run(c.name, func(t *testing.T) {
			var ref Ref
			var rows *Signal[int]
			h := newHost(t, Size{Width: 400, Height: 800}, func(cx *Scope) Node {
				rows = NewSignal(cx, 40)
				l := c.list
				l.Ref, l.TestID, l.Style, l.Count, l.EstimatedSize = &ref, "list", Style{Height: Pt(800)}, rows.Get, estimated
				l.Row = func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(50)}} }
				return l
			})
			at := func(what string, want Points) {
				t.Helper()
				h.scrolls("list")
				if got := h.find("list").scroll.Offset.Y; got != want {
					t.Fatalf("%s, the list is at %v, want %v", what, got, want)
				}
			}
			at("opened", c.open)
			keyboardOver(h, OSAndroid, "field")
			at("with the keyboard up", c.open)
			rows.Set(41)
			at("with a row more at its end behind the keyboard", c.behind)
			end := func() {
				rows.Set(40)
				h.scrolls("list")
				if ref.ScrollToEnd(false); c.list.Inverted {
					// The end of a chat's rows is its start, so the user drags it here.
					h.scrolls("list")
					h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("list").id, Point: Point{Y: 1550}, Count: h.find("list").scroll.Issued()})
				}
			}
			end()
			at("scrolled to its end", 1550)
			rows.Set(41)
			at("with a row more at its end", c.grown)
			end()
			at("scrolled to its end again", 1550)
			// The keyboard goes, and the platform holds the list to its end.
			n := h.find("list")
			h.tree.SetEnvironment(Environment{OS: OSAndroid, KeyboardScrollRoom: true})
			h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: n.id, Point: Point{Y: 1250}, Count: n.scroll.Issued()})
			at("without the keyboard", 1250)
		})
	}
}

func TestParentViewportListEndAboveKeyboard(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
		return Scroll{TestID: "scroll", Style: Style{Height: Pt(800)}, Children: []Node{
			Input{TestID: "field", Style: Style{Height: Pt(50)}},
			List{Ref: &ref, Viewport: ListViewportParent, Count: func() int { return 40 }, EstimatedSize: 20,
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(50)}} }},
			View{Style: Style{Height: Pt(100)}},
		}}
	})
	keyboardOver(h, OSAndroid, "field")
	ref.ScrollToEnd(false)
	h.scrolls("scroll")
	if got := h.find("scroll").scroll.Offset.Y; got != 2050-800+300 {
		t.Errorf("the scroll view is at %v, want the list's end above the keyboard at 1550", got)
	}
}

// placedAboveKeyboard are the ways to scroll row 20 of 40, 50 points high from 1050 on, into a view 800 points high with 300 of them behind the keyboard: from where, and to where.
var placedAboveKeyboard = []struct {
	name     string
	align    ScrollAlignment
	from, to Points
	// without is where it goes without a keyboard.
	without Points
}{
	{"start", ScrollAlignStart, 0, 1050, 1050},
	{"center", ScrollAlignCenter, 0, 1075 - 250, 1075 - 400},
	{"end", ScrollAlignEnd, 0, 1100 - 500, 1100 - 800},
	{"nearest, behind the keyboard", ScrollAlignNearest, 400, 1100 - 500, 400},
	{"nearest, above the keyboard", ScrollAlignNearest, 700, 700, 700},
	{"nearest, before the viewport", ScrollAlignNearest, 1200, 1050, 1050},
}

// A view or a row scrolled to a place in the viewport goes there in what the keyboard leaves of it (#7574).
func TestPlacedAboveKeyboard(t *testing.T) {
	const rows = 40
	field := Input{TestID: "field", Style: Style{Height: Pt(50)}}
	row := View{Style: Style{Height: Pt(50), FlexShrink: NoShrink}}
	index := func(ref *Ref, align ScrollAlignment) {
		switch align {
		case ScrollAlignNearest:
			ref.RevealIndex(20, false)
		case ScrollAlignStart:
			ref.ScrollToIndex(20, false)
		case ScrollAlignCenter:
			ref.ScrollToIndexAt(20, 0.5, 0, false)
		default:
			ref.ScrollToIndexAt(20, 1, 0, false)
		}
	}
	reveal := func(ref *Ref, align ScrollAlignment) { ref.Reveal(RevealOptions{Vertical: align}) }
	list := func(ref *Ref) List {
		return List{Ref: ref, Count: func() int { return rows }, EstimatedSize: 50, Row: func(*Scope, ListRow) Node { return row }}
	}
	for _, page := range []struct {
		name  string
		view  func(ref *Ref) Node
		place func(ref *Ref, align ScrollAlignment)
	}{
		{"scroll", func(ref *Ref) Node {
			children := []Node{field}
			for i := range rows {
				r := row
				if i == 20 {
					r.Ref = ref
				}
				children = append(children, r)
			}
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(800)}, Children: children}
		}, reveal},
		{"list", func(ref *Ref) Node {
			l := list(ref)
			l.TestID, l.Style, l.Header = "scroll", Style{Height: Pt(800)}, field
			return l
		}, index},
		{"list in its parent's viewport", func(ref *Ref) Node {
			l := list(ref)
			l.Viewport = ListViewportParent
			return Scroll{TestID: "scroll", Style: Style{Height: Pt(800)}, Children: []Node{field, l}}
		}, index},
	} {
		for _, c := range placedAboveKeyboard {
			t.Run(page.name+"/"+c.name, func(t *testing.T) {
				var ref Ref
				h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node { return page.view(&ref) })
				keyboardOver(h, OSIOS, "field")
				at := func(what string, want Points) {
					t.Helper()
					n := h.find("scroll")
					(&Ref{t: h.tree, n: n}).ScrollTo(Point{Y: c.from}, false)
					h.scrolls("scroll")
					page.place(&ref, c.align)
					h.scrolls("scroll")
					if got := n.scroll.Offset.Y; got != want {
						t.Errorf("%s, the view went from %v to %v, want %v", what, c.from, got, want)
					}
				}
				at("with the keyboard", c.to)
				h.tree.SetEnvironment(Environment{OS: OSIOS, KeyboardScrollRoom: true})
				at("without the keyboard", c.without)
			})
		}
	}
}

// The row nearest an inverted list's start is at the bottom of the viewport, which is above the keyboard.
func TestInvertedListPlacedAboveKeyboard(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node {
		return List{Ref: &ref, TestID: "list", Inverted: true, Style: Style{Height: Pt(800)}, Header: Input{TestID: "field", Style: Style{Height: Pt(50)}},
			Count: func() int { return 40 }, EstimatedSize: 50, Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(50)}} }}
	})
	keyboardOver(h, OSAndroid, "field")
	// Row 20 is 1050 to 1100 from the content's bottom at 2050, so from 950 to 1000.
	for _, c := range []struct {
		position float32
		want     Points
	}{{0, 1000 - 500}, {0.5, 975 - 250}, {1, 950}} {
		ref.ScrollToIndexAt(20, c.position, 0, false)
		h.scrolls("list")
		if got := h.find("list").scroll.Offset.Y; got != c.want {
			t.Errorf("row 20 at %v of the viewport puts the list at %v, want %v", c.position, got, c.want)
		}
	}
}
