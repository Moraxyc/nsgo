package core

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// rowsIn is a view of 1000 rows of 20 points that makes those the scroll view around it shows, from what ParentViewport says.
func rowsIn(ref *Ref, laid *Signal[bool], name string) Node {
	return View{Ref: ref, Style: Style{Height: Pt(20_000), FlexShrink: NoShrink}, OnLayout: func(Bounds) { laid.Set(true) },
		Children: []Node{Each(func() []int {
			if !laid.Get() {
				return nil
			}
			top, height, ok := ref.ParentViewport()
			var rows []int
			for i := range 1000 {
				if y := Points(20 * i); !ok || y < top+height && y+20 > top {
					rows = append(rows, i)
				}
			}
			return rows
		}, func(i int) int { return i }, func(_ *Scope, i func() int, _ func() int) Node {
			return View{TestID: fmt.Sprint(name, i()), StyleFunc: func() Style {
				return Style{Position: Absolute, Top: Pt(Points(20 * i())), Height: Pt(20), Width: Pt(100)}
			}}
		})}}
}

// rowSpanOf is the first and last row of name in the tree, -1 for none, and how many there are.
func rowSpanOf(h *host, name string) (first, last, n int) {
	first, last = -1, -1
	for i := range 1000 {
		if h.has(fmt.Sprint(name, i)) {
			if first < 0 {
				first = i
			}
			last = i
			n++
		}
	}
	return first, last, n
}

func wantRows(t *testing.T, h *host, name string, first, last int) {
	t.Helper()
	n := last - first + 1
	if first < 0 {
		n = 0
	}
	if a, b, got := rowSpanOf(h, name); a != first || b != last || got != n {
		t.Fatalf("%s has %d rows, %d to %d, want %d to %d", name, got, a, b, first, last)
	}
}

// Two views in one scroll view make the rows in view as it scrolls, as what is above them grows, and as the app scrolls it, in the commit that scrolls it.
func TestParentViewportFollowsTheScrollViewAround(t *testing.T) {
	var a, b, scroll Ref
	var above *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
		above = NewSignal(cx, Points(50))
		return Scroll{Ref: &scroll, TestID: "page", Style: Style{Height: Pt(200)}, Children: []Node{
			View{StyleFunc: func() Style { return Style{Height: Pt(above.Get()), FlexShrink: NoShrink} }},
			rowsIn(&a, NewSignal(cx, false), "a"), rowsIn(&b, NewSignal(cx, false), "b")}}
	})
	h.commit()
	wantRows(t, h, "a", 0, 7)
	wantRows(t, h, "b", -1, -1)
	if top, height, ok := b.ParentViewport(); top != -20_050 || height != 200 || !ok {
		t.Fatalf("below, the viewport is %v, %v tall, %v", top, height, ok)
	}

	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("page").id, Point: Point{Y: 10_050}})
	h.drain()
	h.commit()
	wantRows(t, h, "a", 500, 509)

	above.Set(250)
	h.drain()
	h.commit()
	wantRows(t, h, "a", 490, 499)

	// The rows come with the scroll the app asks for, not after the platform reports it.
	scroll.ScrollTo(Point{Y: 20_250}, false)
	created, scrolled := 0, false
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemCreate {
			created++
		}
		scrolled = scrolled || it.Kind == driver.ItemScrollTo
	}
	if !scrolled || created < 10 {
		t.Fatalf("the scroll's commit has %d views, scrolls %v", created, scrolled)
	}
	wantRows(t, h, "a", -1, -1)
	wantRows(t, h, "b", 0, 9)

	a.RevealBox(Bounds{Origin: Point{Y: 4000}, Size: Size{Width: 1, Height: 20}}, RevealOptions{})
	h.commit()
	wantRows(t, h, "a", 200, 209)
	wantRows(t, h, "b", -1, -1)

	// Past the end, the platform stops at it.
	scroll.ScrollTo(Point{Y: 1_000_000}, false)
	h.commit()
	wantRows(t, h, "b", 990, 999)
}

// Without a vertical scroll view around it, up to the surface, a view hears of none, whatever scrolls sideways.
func TestParentViewportWithoutAScrollView(t *testing.T) {
	var a, b Ref
	h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{rowsIn(&a, NewSignal(cx, false), "a"),
			Scroll{Horizontal: true, Children: []Node{View{Ref: &b, Style: Style{Width: Pt(900), Height: Pt(20)}}}}}}
	})
	h.commit()
	wantRows(t, h, "a", 0, 999)
	if _, _, ok := b.ParentViewport(); ok {
		t.Fatal("a horizontal scroll view gives a vertical viewport")
	}
	if _, _, ok := new(Ref).ParentViewport(); ok {
		t.Fatal("a ref of nothing has a viewport")
	}
}

// The nearest vertical scroll view counts, through a horizontal one between, and its zoom divides.
func TestParentViewportOfNestedAndZoomedScrollViews(t *testing.T) {
	var inner, zoomed Ref
	h := newHost(t, Size{Width: 400, Height: 600}, func(*Scope) Node {
		return Scroll{TestID: "outer", Children: []Node{
			Scroll{TestID: "inner", Style: Style{Height: Pt(300), FlexShrink: NoShrink}, Children: []Node{
				Scroll{Horizontal: true, Style: Style{FlexShrink: NoShrink}, Children: []Node{View{Ref: &inner, Style: Style{Width: Pt(900), Height: Pt(5000)}}}}}},
			Scroll{TestID: "zoomed", MaxZoomScale: 4, Style: Style{Height: Pt(200), FlexShrink: NoShrink}, Children: []Node{
				View{Style: Style{Height: Pt(100), FlexShrink: NoShrink}}, View{Ref: &zoomed, Style: Style{Height: Pt(1000), FlexShrink: NoShrink}}}},
		}}
	})
	h.commit()
	at := func(r *Ref, top, height Points) {
		t.Helper()
		if gotTop, gotHeight, ok := r.ParentViewport(); gotTop != top || gotHeight != height || !ok {
			t.Fatalf("the viewport is %v, %v tall, %v, want %v, %v", gotTop, gotHeight, ok, top, height)
		}
	}
	at(&inner, 0, 300)
	at(&zoomed, -100, 200)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("outer").id, Point: Point{Y: 50}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("inner").id, Point: Point{Y: 700}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("zoomed").id, Point: Point{Y: 400}, Value: 2})
	h.drain()
	h.commit()
	at(&inner, 700, 300)
	at(&zoomed, 100, 100)
}

// A list above moves the views after it as its rows are measured: those out of view make none on the way.
func TestParentViewportUnderAListInTheSameScrollView(t *testing.T) {
	var a Ref
	h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
		laid := NewSignal(cx, false)
		return Scroll{TestID: "page", Style: Style{Height: Pt(200)}, Children: []Node{
			List{Viewport: ListViewportParent, Count: func() int { return 100 }, EstimatedSize: 1,
				Row: func(_ *Scope, r ListRow) Node { return View{Style: Style{Height: Pt(40)}} }},
			rowsIn(&a, laid, "a")}}
	})
	for range 5 {
		h.commit()
		h.drain()
	}
	content := h.find("page").scroll.content.Height
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: h.find("page").id, Point: Point{Y: content - 200}})
	for range 5 {
		h.drain()
		h.commit()
	}
	wantRows(t, h, "a", 990, 999)
}

// A view that goes takes its viewport with it: the scroll view reports to no one.
func TestParentViewportGoesWithItsView(t *testing.T) {
	var a Ref
	var on *Signal[bool]
	h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
		on = NewSignal(cx, true)
		return Scroll{TestID: "page", Style: Style{Height: Pt(200)}, Children: []Node{
			Show{When: on.Get, Then: func(cx *Scope) Node { return rowsIn(&a, NewSignal(cx, false), "a") }}}}
	})
	h.commit()
	on.Set(false)
	h.drain()
	h.commit()
	h.tree.updateViewports()
	if len(h.tree.viewportReaders) != 0 || h.tree.viewportRead(h.find("page")) {
		t.Fatalf("%d views still read the viewport", len(h.tree.viewportReaders))
	}
}
