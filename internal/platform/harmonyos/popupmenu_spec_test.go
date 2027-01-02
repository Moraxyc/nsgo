package harmonyos

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestMarshalPopupMenu checks the JSON PopupMenu.ets reads: the frame a menu opens from, its separators as sections, and what an item is.
func TestMarshalPopupMenu(t *testing.T) {
	entries := []driver.MenuEntry{
		{Separator: true},
		{ID: 3, Label: "Name", Checkable: true, Checked: true},
		{ID: 4, Label: "Date", Checkable: true, Disabled: true},
		{Separator: true}, {Separator: true},
		{Label: "More", Items: []driver.MenuEntry{{ID: 5, Label: "Copy"}, {Separator: true}, {Label: "Plain"}}},
	}
	button := driver.NewPopupMenuItem(9, driver.Bounds{Origin: driver.Point{X: 12.5, Y: 10}, Size: driver.Size{Width: 80, Height: 30}}, entries)
	const items = `"s":[[{"l":"Name","i":3,"c":true,"k":true},{"l":"Date","i":4,"d":true,"c":true}],[{"l":"More","s":[[{"l":"Copy","i":5}],[{"l":"Plain"}]]}]]}`
	if got, want := marshalPopupMenu(&button, false), `{"id":9,"x":12.5,"y":10,"w":80,"h":30,`+items; got != want {
		t.Errorf("from a button:\n got %s\nwant %s", got, want)
	}
	if got, want := marshalPopupMenu(&button, true), `{"id":9,"x":12.5,"y":10,"w":80,"h":30,"rtl":true,`+items; got != want {
		t.Errorf("right to left:\n got %s\nwant %s", got, want)
	}
	point := driver.NewPopupMenuItem(10, driver.Bounds{Origin: driver.Point{X: 7, Y: 8}}, entries[1:2])
	if got, want := marshalPopupMenu(&point, false), `{"id":10,"x":7,"y":8,"w":0,"h":0,"s":[[{"l":"Name","i":3,"c":true,"k":true}]]}`; got != want {
		t.Errorf("at a point:\n got %s\nwant %s", got, want)
	}
	for _, none := range [][]driver.MenuEntry{nil, {{Separator: true}}} {
		if it := driver.NewPopupMenuItem(11, driver.Bounds{}, none); marshalPopupMenu(&it, false) != "" {
			t.Errorf("a menu of %v has something to show", none)
		}
	}
}
