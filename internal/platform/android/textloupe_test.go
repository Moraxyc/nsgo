//go:build android || nsgoandroidhost

package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestTextLoupeEncodesPointAndCaret checks that ItemTextLoupe encodes the touch and the caret in the order NsgoView.java reads them, and hiding it neither.
func TestTextLoupeEncodesPointAndCaret(t *testing.T) {
	caret := driver.Bounds{Origin: driver.Point{X: 60.5, Y: 100}, Size: driver.Size{Width: 2, Height: 20}}
	var w writer
	encode(&w, &driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemTextLoupe, ID: 7, On: true, Point: driver.Point{X: 63, Y: 130}, Frame: caret},
		{Kind: driver.ItemTextLoupe, ID: 7},
	}}, false, nil, nil, nil, nil)
	r := reader{w.buf}
	r.u32()
	r.byte()
	r.byte()
	if n := r.u32(); n != 2 {
		t.Fatalf("%d items, want 2", n)
	}
	if kind, id, on := driver.ItemKind(r.byte()), r.u32(), r.byte(); kind != driver.ItemTextLoupe || id != 7 || on != 1 {
		t.Fatalf("shown as %v %d %d", kind, id, on)
	}
	if at := (driver.Point{X: r.points(), Y: r.points()}); at != (driver.Point{X: 63, Y: 130}) {
		t.Errorf("touch at %v", at)
	}
	got := driver.Bounds{Origin: driver.Point{X: r.points(), Y: r.points()}, Size: driver.Size{Width: r.points(), Height: r.points()}}
	if got != caret {
		t.Errorf("caret %v, want %v", got, caret)
	}
	if kind, id, on := driver.ItemKind(r.byte()), r.u32(), r.byte(); kind != driver.ItemTextLoupe || id != 7 || on != 0 {
		t.Errorf("hidden as %v %d %d", kind, id, on)
	}
}
