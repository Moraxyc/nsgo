//go:build linux && !android

package linux

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestDeleteWhileAppearing checks that a view deleted while it still appears leaves from the opacity it shows, not from full.
func TestDeleteWhileAppearing(t *testing.T) {
	const title = "nsgo-delete-while-appearing"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "|ready")
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}}
	}, Options{Title: title, Width: 320, Height: 200})
	waitForTitle(t, w, title+"|ready")
	w.onLoop(t, func() {
		id := driver.NodeID(len(w.views))
		tr := &driver.LayoutTransition{Duration: 10 * time.Second, Property: driver.LayoutOpacity}
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: id, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: id, Frame: driver.Bounds{Size: driver.Size{Width: 50, Height: 50}}},
			{Kind: driver.ItemInsert, ID: id, Parent: w.root, Payload: tr},
		}})
		v := w.view(id)
		w.stepLayout(time.Now().Add(2*time.Second), false)
		before := v.layoutOpacity()
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: id, Payload: tr}}})
		w.stepLayout(time.Now(), false)
		if after := v.layoutOpacity(); before < 0.1 || after > before || after < before-0.05 {
			t.Errorf("a view deleted at opacity %v leaves from %v", before, after)
		}
	})
}

// TestModalResizedWhileEntering checks that a modal laid out again during its slide keeps sliding, to its new frame, and reports that it is shown.
func TestModalResizedWhileEntering(t *testing.T) {
	var shown atomic.Int32
	w := startTestWindow(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}, Children: []core.Node{
			core.Modal{Animation: core.ModalSlide, OnShown: func() { shown.Add(1) },
				Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(50), Height: core.Pt(50)}}}},
		}}
	}, Options{Title: "nsgo-modal-resized", Width: 320, Height: 200})
	resized := false
	for deadline := time.Now().Add(3 * time.Second); !resized && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		w.onLoop(t, func() {
			for _, v := range w.views {
				if v == nil || v.kind != driver.KindModal || v.layout == nil || !v.layout.presenting {
					continue
				}
				resized = true
				f := v.frame
				f.Size.Height += 20
				w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{{Kind: driver.ItemFrame, ID: v.id, Frame: f}}})
				if v.layout == nil || v.layout.move == nil || v.layout.move.Target() != f {
					t.Errorf("the slide does not go on to the new frame %v", f)
				}
				break
			}
		})
	}
	if !resized {
		t.Fatal("the modal did not slide in")
	}
	for deadline := time.Now().Add(3 * time.Second); shown.Load() == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
	}
	if n := shown.Load(); n != 1 {
		t.Errorf("OnShown ran %d times, want 1", n)
	}
}

// TestFrameContinuesLayoutAnimation checks that a frame that continues a view's motion turns it toward the frame, and one that says nothing places the view.
func TestFrameContinuesLayoutAnimation(t *testing.T) {
	const title = "nsgo-frame-continues"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle(title + "|ready")
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}}
	}, Options{Title: title, Width: 320, Height: 200})
	waitForTitle(t, w, title+"|ready")
	w.onLoop(t, func() {
		id := driver.NodeID(len(w.views))
		frame := func(x driver.Points, payload any) driver.MountItem {
			return driver.MountItem{Kind: driver.ItemFrame, ID: id, Payload: payload, Frame: driver.Bounds{Origin: driver.Point{X: x}, Size: driver.Size{Width: 50, Height: 50}}}
		}
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: id, View: driver.KindView}, frame(0, nil), {Kind: driver.ItemInsert, ID: id, Parent: w.root},
		}})
		v := w.view(id)
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{frame(100, &driver.LayoutTransition{Duration: 10 * time.Second})}})
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{frame(200, driver.LayoutContinue{})}})
		if v.layout == nil || v.layout.move == nil || v.layout.move.Target().Origin.X != 200 || v.shownFrame().Origin.X > 50 {
			t.Errorf("the view shows at %v rather than going on to 200", v.shownFrame())
		}
		w.apply(&driver.MountBatch{Root: w.root, Items: []driver.MountItem{frame(300, nil)}})
		if x := v.shownFrame().Origin.X; x != 300 {
			t.Errorf("the view shows at %v after a plain frame to 300", x)
		}
	})
}
