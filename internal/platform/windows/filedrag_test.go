//go:build windows

package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The DROPEFFECT a destination took, or the shell's Performed DropEffect after an optimized move, maps to the view's DragOperation.
func TestDropOperationMapsTheDragsEnd(t *testing.T) {
	for effect, want := range map[uint32]int{
		dropEffectNone:                  driver.DragOperationNone,
		dropEffectCopy:                  driver.DragOperationCopy,
		dropEffectMove:                  driver.DragOperationMove,
		dropEffectLink:                  driver.DragOperationLink,
		dropEffectCopy | dropEffectMove: driver.DragOperationMove,
		dropEffectCopy | dropEffectLink: driver.DragOperationCopy,
	} {
		if got := dropOperation(effect); got != want {
			t.Errorf("dropOperation(%b) = %d, want %d", effect, got, want)
		}
	}
}

// The dragged files lie under the first, whose center the pointer holds, and a file without a picture leaves no gap of its own.
func TestStackDragPictures(t *testing.T) {
	plain := func(width, height int, b, a byte) dragPicture {
		p := dragPicture{width: width, height: height}
		for range width * height {
			p.pix = append(p.pix, b, 0, 0, a)
		}
		return p
	}
	img := stackDragPictures([]dragPicture{plain(4, 2, 100, 128), {}, plain(4, 4, 200, 255)}, 1)
	if img == nil || img.width != 6 || img.height != 6 || img.hotX != 2 || img.hotY != 1 {
		t.Fatalf("stacked to %+v", img)
	}
	at := func(x, y int) [2]byte { i := (y*img.width + x) * 4; return [2]byte{img.pix[i], img.pix[i+3]} }
	for _, tc := range []struct {
		x, y int
		want [2]byte
	}{{0, 0, [2]byte{100, 128}}, {5, 5, [2]byte{200, 255}}, {5, 0, [2]byte{}}, {0, 5, [2]byte{}}} {
		if got := at(tc.x, tc.y); got != tc.want {
			t.Errorf("at %d,%d: %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
	// A translucent top lets what is under it through.
	img = stackDragPictures([]dragPicture{plain(2, 2, 100, 128), plain(2, 2, 200, 255)}, 0)
	if got := at(0, 0); got != [2]byte{200, 255} {
		t.Errorf("translucent over opaque: %v", got)
	}
	if stackDragPictures([]dragPicture{{}, plain(2, 2, 1, 255)}, 1) != nil || stackDragPictures(nil, 1) != nil {
		t.Error("a drag without its first file's picture has one")
	}
}
