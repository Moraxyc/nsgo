//go:build android || nsgoandroidhost

package android

import (
	"fmt"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestPopupMenuEncodesItsEntries checks that ItemPopupMenu writes its Count, point, the size it opens from for a runtime that reads it, and entries, submenus included, in the order NsgoView.popupMenu reads them.
func TestPopupMenuEncodesItsEntries(t *testing.T) {
	for _, anchor := range []bool{false, true} {
		for _, icons := range []bool{false, true} {
			t.Run(fmt.Sprintf("featPopupAnchor=%v,featMenuIcons=%v", anchor, icons), func(t *testing.T) { checkPopupMenuEntries(t, anchor, icons) })
		}
	}
}

func checkPopupMenuEntries(t *testing.T, anchor, icons bool) {
	entries := []driver.MenuEntry{
		{ID: 3, Label: "Name", Checkable: true, Checked: true, Icon: driver.MenuIcon{Data: []byte("tinted"), Template: true}},
		{ID: 5, Label: "Date", Checkable: true, Radio: true},
		{Separator: true},
		{Label: "More", Items: []driver.MenuEntry{{ID: 4, Label: "Size", Disabled: true, Icon: driver.MenuIcon{Data: []byte("colored")}}}},
	}
	batch := &driver.MountBatch{Root: 1, Items: []driver.MountItem{driver.NewPopupMenuItem(9, driver.Bounds{Origin: driver.Point{X: 12.5, Y: 10}, Size: driver.Size{Width: 80, Height: 30}}, entries)}}
	w := writer{popupAnchor: anchor}
	if icons {
		w.menuIcon = func(icon driver.MenuIcon) []byte { return icon.Data }
	}
	encode(&w, batch, false, nil, nil, nil, nil)
	r := reader{w.buf}
	r.u32()  // root
	r.byte() // layout animation
	r.byte() // first
	if count := r.u32(); count != 1 {
		t.Fatalf("item count = %d, want 1", count)
	}
	if kind, _ := driver.ItemKind(r.byte()), r.u32(); kind != driver.ItemPopupMenu {
		t.Fatalf("kind = %v, want ItemPopupMenu", kind)
	}
	if id, x, y := r.u32(), r.float(), r.float(); id != 9 || x != 12.5 || y != 40 {
		t.Fatalf("menu %d at (%v, %v), want 9 at (12.5, 40)", id, x, y)
	}
	if anchor {
		if width, height := r.float(), r.float(); width != 80 || height != 30 {
			t.Fatalf("opens from %v by %v, want 80 by 30", width, height)
		}
	}
	type entry struct {
		id    uint32
		label string
		flags byte
		icon  string
		items int
	}
	read := func() entry {
		e := entry{id: r.u32(), label: r.str(), flags: r.byte()}
		if icons {
			template := r.byte()
			if e.icon = r.str(); e.icon != "" {
				e.icon = fmt.Sprint(template, " ", e.icon)
			}
		}
		e.items = int(r.u32())
		return e
	}
	if n := r.u32(); n != 4 {
		t.Fatalf("entries = %d, want 4", n)
	}
	for i, want := range []entry{{3, "Name", 1<<1 | 1<<2, "1 tinted", 0}, {5, "Date", 1<<1 | 1<<3, "", 0}, {0, "", 1 << 4, "", 0}, {0, "More", 0, "", 1}, {4, "Size", 1 << 0, "0 colored", 0}} {
		if !icons {
			want.icon = ""
		}
		if got := read(); got != want {
			t.Errorf("entry %d = %+v, want %+v", i, got, want)
		}
	}
	if len(r.buf) != 0 {
		t.Errorf("%d bytes left after the menu", len(r.buf))
	}
}
