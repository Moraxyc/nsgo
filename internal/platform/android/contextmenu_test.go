package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The context menu assistive technology asks for tells the engine what it was asked on, a canvas's node with its box, and a secondary click stays one.
func TestReadContextMenuFromAccess(t *testing.T) {
	encode := func(text string) driver.Event {
		var w writer
		w.u32(0)
		w.byte(byte(driver.EventContextMenu))
		w.u32(7)
		w.u32(0)
		w.points(10)
		w.points(20)
		w.str(text)
		w.points(30)
		w.points(40)
		w.u32(0)
		w.byte(0)
		for range 3 {
			w.float(0)
		}
		w.byte(0)
		w.u64(0)
		w.u64(0)
		w.byte(0)
		w.str("")
		w.byte(0)
		for range 4 {
			w.points(0)
		}
		w.byte(0)
		w.byte(0)
		r := reader{w.buf}
		_, ev, _, _ := readEvent(&r, nil)
		if len(r.buf) != 0 {
			t.Fatalf("%d bytes left", len(r.buf))
		}
		return ev
	}
	box := driver.Bounds{Origin: driver.Point{X: 10, Y: 20}, Size: driver.Size{Width: 30, Height: 40}}
	if ev := encode(menuFromAccess); !ev.Keyboard || ev.ID != 7 || ev.Bounds != box || ev.Text != "" || ev.Point != (driver.Point{}) || ev.Size != (driver.Size{}) {
		t.Errorf("assistive technology's request read as %+v", ev)
	}
	if ev := encode(""); ev.Keyboard || ev.Point != box.Origin || ev.Bounds != (driver.Bounds{}) {
		t.Errorf("a secondary click read as %+v", ev)
	}
}
