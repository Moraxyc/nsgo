package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// systemListHost mounts build on a phone with iOS.
func systemListHost(t *testing.T, build func(cx *Scope) Node) *host {
	t.Helper()
	h := newHost(t, Size{Width: 400, Height: 800}, nil)
	h.tree.SetEnvironment(Environment{OS: OSIOS, Idiom: IdiomPhone})
	h.tree.Mount(build)
	return h
}

// sentTable is the last table b gives view id, or nil.
func sentTable(b *driver.MountBatch, id NodeID) *driver.Table {
	var out *driver.Table
	for _, it := range b.Items {
		if it.Kind == driver.ItemNative && it.ID == id && it.Native().Component == driver.TableComponent {
			out, _ = it.Native().Props["table"].(*driver.Table)
		}
	}
	return out
}

func rowNames(s *driver.TableSection) []string {
	var out []string
	for _, r := range s.Rows {
		out = append(out, r.Title)
	}
	return out
}

func titled(title string) func() SystemListCell {
	return func() SystemListCell { return SystemListCell{Title: title} }
}

// TestSystemListTable sends the platform the sections and rows the regions of a SystemList show, those that did not change as the pointers it has.
func TestSystemListTable(t *testing.T) {
	var items *Signal[[]int]
	var name *Signal[string]
	h := systemListHost(t, func(cx *Scope) Node {
		items = NewSignalFunc(cx, []int{1, 2, 3}, nil)
		name = NewSignal(cx, "Wi-Fi")
		return SystemList{TestID: "list", Children: []Node{
			SystemListSection{Header: func() string { return "Network" }, Footer: func() string { return "All of them" }, Children: []Node{
				SystemListRow{Cell: func() SystemListCell { return SystemListCell{Title: name.Get(), Value: "Home"} }, OnPress: func() {}},
				View{Style: Style{Height: Pt(120), Margin: Edges{Top: 8}}},
			}},
			SystemListSection{Children: []Node{Each(items.Get, func(i int) int { return i }, func(_ *Scope, i func() int, _ func() int) Node {
				return SystemListRow{Cell: titled(fmt.Sprint(i()))}
			})}},
			View{Style: Style{Height: Pt(40)}},
			SystemListRow{Cell: titled("Loose")},
		}}
	})
	b := h.commit()
	n := h.find("list")
	first := sentTable(b, n.id)
	if first == nil || len(first.Sections) != 4 {
		t.Fatalf("table %+v", first)
	}
	for _, it := range b.Items {
		if it.Kind == driver.ItemCreate && it.ID == n.id && it.Value != driver.TableComponent {
			t.Errorf("created as %q", it.Value)
		}
	}
	net, days, bare, loose := first.Sections[0], first.Sections[1], first.Sections[2], first.Sections[3]
	if net.Header != "Network" || net.Footer != "All of them" || len(net.Rows) != 2 || net.Rows[0].Value != "Home" || !net.Rows[0].Pressable {
		t.Errorf("section %+v", net)
	}
	if own := net.Rows[1]; own.Content == 0 || own.ContentSize != (Size{Width: 368, Height: 120}) || own.ContentInset.Top != 8 {
		t.Errorf("a view's row %+v", own)
	}
	if got := rowNames(days); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Errorf("rows %v", got)
	}
	if !bare.Bare || bare.Rows[0].ContentSize.Height != 40 || loose.Bare || loose.Rows[0].Title != "Loose" {
		t.Errorf("outside sections: %+v, %+v", bare, loose)
	}

	items.Set([]int{4, 3, 1})
	second := sentTable(h.commit(), n.id)
	if got := rowNames(second.Sections[1]); !slices.Equal(got, []string{"4", "3", "1"}) {
		t.Errorf("rows %v", got)
	}
	if second.Sections[1].Rows[2] != days.Rows[0] || second.Sections[1].ID != days.ID || second.Sections[0] != net {
		t.Error("what stayed was sent anew")
	}

	name.Set("Bluetooth")
	third := sentTable(h.commit(), n.id)
	if r := third.Sections[0].Rows[0]; r.Title != "Bluetooth" || r.ID != net.Rows[0].ID || net.Rows[0].Title != "Wi-Fi" {
		t.Errorf("changed row %+v", r)
	}
	if third.Sections[1] != second.Sections[1] {
		t.Error("the other section was sent anew")
	}
	items.Set([]int{4, 3, 1})
	if again := sentTable(h.commit(), n.id); again != nil {
		t.Error("the same table was sent again")
	}
}

// TestSystemListEvents runs what the platform reports of a SystemList: presses, menus and swipe actions, which keep the IDs they had while they read the same.
func TestSystemListEvents(t *testing.T) {
	var log []string
	var on, star *Signal[bool]
	h := systemListHost(t, func(cx *Scope) Node {
		on, star = NewSignal(cx, true), NewSignal(cx, false)
		return SystemList{TestID: "list", Children: []Node{SystemListRow{
			Cell:    func() SystemListCell { return SystemListCell{Title: "Build", Disabled: !on.Get()} },
			OnPress: func() { log = append(log, "press") },
			Menu: func() []MenuItem {
				return []MenuItem{{Label: "Copy", OnSelect: func() { log = append(log, "copy") }}}
			},
			Trailing: func() []SystemListAction {
				return []SystemListAction{{Label: "Delete", Destructive: true, OnSelect: func() { log = append(log, "delete") }, TestID: "delete"}}
			},
			Leading: func() []SystemListAction {
				a := SystemListAction{Label: "Star", OnSelect: func() { log = append(log, "star") }, Tint: RGB(0xff9900)}
				if star.Get() {
					a.Label = "Unstar"
				}
				return []SystemListAction{a}
			},
		}}}
	})
	n := func() *node { return h.find("list") }
	row := sentTable(h.commit(), n().id).Sections[0].Rows[0]
	press := func() {
		h.tree.Dispatch(driver.Event{Kind: driver.EventNative, ID: n().id, Text: "press", Data: row.ID})
	}
	press()
	for _, id := range []uint32{row.Menu[0].ID, row.Trailing[0].ID, row.Leading[0].ID} {
		h.tree.Dispatch(driver.Event{Kind: driver.EventMenu, Count: id})
	}
	if want := []string{"press", "copy", "delete", "star"}; !slices.Equal(log, want) {
		t.Fatalf("ran %v, want %v", log, want)
	}
	if !row.Trailing[0].Destructive || row.Trailing[0].TestID != "delete" || row.Leading[0].Tint != RGB(0xff9900) {
		t.Errorf("actions %+v, %+v", row.Leading, row.Trailing)
	}

	star.Set(true)
	next := sentTable(h.commit(), n().id).Sections[0].Rows[0]
	if next.Leading[0].Label != "Unstar" || next.Menu[0].ID != row.Menu[0].ID || next.Trailing[0].ID != row.Trailing[0].ID {
		t.Errorf("row %+v after %+v", next, row)
	}
	on.Set(false)
	h.commit()
	log = nil
	if press(); len(log) != 0 {
		t.Error("a disabled row ran its press")
	}
}

// TestSystemListLayout keeps the views in a SystemList's rows where the platform says they are, as wide as its cards, and loads more as its end comes near.
func TestSystemListLayout(t *testing.T) {
	loads := 0
	var loading *Signal[bool]
	h := systemListHost(t, func(cx *Scope) Node {
		loading = NewSignal(cx, false)
		return SystemList{TestID: "list", Style: Style{Height: Pt(800)}, OnLoadMore: func() { loads++ }, LoadingMore: loading.Get, Children: []Node{
			SystemListSection{Children: []Node{
				View{TestID: "field", Style: Style{Height: Pt(60)}},
				SystemListRow{Cell: titled("Alerts"), Control: View{TestID: "switch", Style: Style{Width: Pt(50), Height: Pt(30)}}},
			}},
		}}
	})
	b := h.commit()
	n := h.find("list")
	first := sentTable(b, n.id)
	row := first.Sections[0].Rows[1]
	if row.Control == 0 || row.ControlSize != (Size{Width: 50, Height: 30}) {
		t.Fatalf("control's row %+v", row)
	}
	report := func(l *driver.TableLayout) {
		l.Rev = n.table.rev
		h.tree.Dispatch(driver.Event{Kind: driver.EventNative, ID: n.id, Text: "layout", Data: l})
	}
	report(&driver.TableLayout{Content: Size{Width: 400, Height: 5000}, Left: 20, Right: 20,
		Places: []driver.TablePlace{{View: h.find("field").id, At: Point{X: 20, Y: 35}}, {View: row.Control, At: Point{X: 318, Y: 102}}}})
	sent := sentTable(h.commit(), n.id)
	if sent == nil || sent.Sections[0].Rows[0].ContentSize.Width != 360 {
		t.Fatalf("a view in a row is not as wide as the card: %+v", sent)
	}
	if f := h.find("field").frame; f != (Bounds{Origin: Point{X: 20, Y: 35}, Size: Size{Width: 360, Height: 60}}) {
		t.Errorf("field at %v", f)
	}
	if f := h.find("switch").parent.frame; f.Origin != (Point{X: 318, Y: 102}) {
		t.Errorf("switch at %v", f)
	}
	if n.scroll.content.Height != 5000 || loads != 0 {
		t.Fatalf("content %v after %d loads", n.scroll.content, loads)
	}

	scroll := func(y Points) {
		h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: n.id, Point: Point{Y: y}})
		h.commit()
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventNative, ID: n.id, Text: "layout", Data: &driver.TableLayout{Rev: first.Rev, Content: Size{Width: 400, Height: 900}, Left: -1, Right: -1}})
	h.commit()
	if loads != 0 || n.table.left != 20 {
		t.Errorf("a layout of the rows before loaded more %d times, margin %v", loads, n.table.left)
	}
	report(&driver.TableLayout{Content: Size{Width: 400, Height: 5000}, Left: 20, Right: 20})
	h.commit()
	scroll(3000)
	if loads != 0 {
		t.Error("loaded more far from the end")
	}
	scroll(3500)
	scroll(3600)
	if loads != 1 {
		t.Errorf("loaded %d times near the end", loads)
	}
	loading.Set(true)
	report(&driver.TableLayout{Content: Size{Width: 400, Height: 5044}, Left: 20, Right: 20})
	h.commit()
	if loads != 1 {
		t.Error("loaded more while loading")
	}
	loading.Set(false)
	report(&driver.TableLayout{Content: Size{Width: 400, Height: 5100}, Left: 20, Right: 20})
	h.commit()
	if loads != 2 {
		t.Errorf("loaded %d times after the next page left the end near", loads)
	}
}

// TestSystemListPadding has the padding of a SystemList's style be room its content scrolls through.
func TestSystemListPadding(t *testing.T) {
	var end *Signal[Points]
	h := systemListHost(t, func(cx *Scope) Node {
		end = NewSignal(cx, Points(30))
		return SystemList{TestID: "list", Behavior: ScrollBehavior{ContentInset: Edges{Top: 4, Bottom: 5}}, StyleFunc: func() Style {
			return Style{Height: Pt(800), Padding: Edges{Top: 10, Bottom: end.Get()}}
		}, Children: []Node{View{TestID: "view", Style: Style{Height: Pt(60)}}}}
	})
	inset := func() (in Edges) {
		for _, it := range h.commit().Items {
			if it.Kind == driver.ItemScrollConfig {
				in = it.Payload.(*driver.ScrollConfig).Behavior.ContentInset
			}
		}
		return in
	}
	if in := inset(); in != (Edges{Top: 14, Bottom: 35}) {
		t.Errorf("insets %+v", in)
	}
	end.Set(300)
	if in := inset(); in != (Edges{Top: 14, Bottom: 305}) {
		t.Errorf("insets %+v once more covers the end", in)
	}
}

// TestRevealKey scrolls to a row by its key: a SystemList's by asking the platform, a Scroll's however far below what was built.
func TestRevealKey(t *testing.T) {
	ref := &Ref{}
	keys := make([]int, 2000)
	for i := range keys {
		keys[i] = i
	}
	h := systemListHost(t, func(cx *Scope) Node {
		return SystemList{Ref: ref, TestID: "list", Children: []Node{SystemListSection{Children: []Node{
			Each(func() []int { return keys }, func(i int) int { return i }, func(_ *Scope, i func() int, _ func() int) Node { return SystemListRow{Cell: titled(fmt.Sprint(i()))} }),
		}}}}
	})
	table := sentTable(h.commit(), h.find("list").id)
	ref.RevealKey(1500, RevealOptions{Vertical: ScrollAlignCenter, Animated: true})
	ref.RevealKey(5000, RevealOptions{})
	var got []driver.TableReveal
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemNativeCommand {
			got = append(got, it.Data().(driver.TableReveal))
		}
	}
	if want := (driver.TableReveal{Row: table.Sections[0].Rows[1500].ID, Align: "center", Animated: true}); len(got) != 1 || got[0] != want {
		t.Errorf("revealed %+v, want %+v", got, want)
	}

	h = newHost(t, Size{Width: 400, Height: 800}, func(cx *Scope) Node {
		return Scroll{Ref: ref, TestID: "scroll", Style: Style{Height: Pt(800)}, Children: []Node{
			Each(func() []int { return keys }, func(i int) int { return i }, func(_ *Scope, i func() int, _ func() int) Node {
				return View{TestID: fmt.Sprint("row", i()), Style: Style{Height: Pt(50)}}
			}),
		}}
	})
	h.commit()
	ref.RevealKey(1500, RevealOptions{Vertical: ScrollAlignStart})
	for range 5 {
		h.commit()
	}
	if y := h.find("scroll").scroll.Offset.Y; y != 75000 {
		t.Errorf("scrolled to %v, want 75000", y)
	}
	if !h.has("row1500") {
		t.Error("the row was not built")
	}
}

// TestSystemListElsewhere shows Else where no SystemList is right around a section or a row, and nothing of a SystemList off iOS.
func TestSystemListElsewhere(t *testing.T) {
	or := func(id string) func(*Scope) Node { return func(*Scope) Node { return View{TestID: id} } }
	page := View{Children: []Node{
		SystemListSection{Else: or("section"), Children: []Node{SystemListRow{Cell: titled("x")}}},
		SystemList{TestID: "list", Children: []Node{View{Children: []Node{SystemListRow{Else: or("row")}}}, SystemListRow{Content: SystemListRow{Else: or("inner")}, Else: or("outer")}}},
	}}
	h := systemListHost(t, func(*Scope) Node { return page })
	h.commit()
	for id, want := range map[string]bool{"section": true, "row": true, "inner": true, "outer": false, "list": true} {
		if h.has(id) != want {
			t.Errorf("%s shows: %v, want %v", id, !want, want)
		}
	}
	h = newHost(t, Size{Width: 400, Height: 800}, func(*Scope) Node { return page })
	h.commit()
	if h.has("list") && h.find("list").table != nil {
		t.Error("a desktop has a SystemList")
	}
}

// TestSystemListMargin has a view in a row pad itself as the platform's cells do.
func TestSystemListMargin(t *testing.T) {
	outside := Points(-1)
	h := systemListHost(t, func(cx *Scope) Node {
		outside = SystemListMargin(cx)()
		return SystemList{TestID: "list", Children: []Node{Func(func(cx *Scope) Node {
			margin := SystemListMargin(cx)
			return View{TestID: "row", StyleFunc: func() Style { return Style{Height: Pt(40), Padding: Symmetric(0, margin())} }, Children: []Node{View{TestID: "in", Style: Style{Height: Pt(10)}}}}
		})}}
	})
	h.commit()
	n := h.find("list")
	for _, c := range []struct{ margin, want Points }{{16, 16}, {20, 20}, {0, 20}} {
		h.tree.Dispatch(driver.Event{Kind: driver.EventNative, ID: n.id, Text: "layout", Data: &driver.TableLayout{Rev: n.table.rev, Content: Size{Width: 400, Height: 100}, Left: 16, Right: 16, Margin: c.margin}})
		h.commit()
		if at := h.find("in").frame.Origin.X; at != c.want {
			t.Errorf("with a margin of %v the content starts at %v, want %v", c.margin, at, c.want)
		}
	}
	if outside != 0 {
		t.Errorf("the margin outside a list is %v", outside)
	}
}
