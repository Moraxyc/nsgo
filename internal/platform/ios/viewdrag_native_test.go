//go:build ios && !tvos && nsgotest

package ios_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestViewDragDropProposal checks that dropInteraction:sessionDidUpdate:
// proposes Move (or Copy when the view also drags files) only over an accepting
// target, Forbidden over a refusing view, and Cancel over empty space, so UIKit
// cancels rather than drops when released over nothing accepting the value.
func TestViewDragDropProposal(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no drag-and-drop interactions")
	}
	filePath := filepath.Join(t.TempDir(), "clip.txt")
	if err := os.WriteFile(filePath, []byte("clip"), 0o600); err != nil {
		t.Fatal(err)
	}
	drops, refused := 0, 0
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.View{TestID: "source", Style: core.Style{Width: core.Pt(120), Height: core.Pt(50)},
				DragValue: "film", DragPreview: core.Text{TestID: "preview", Content: "Film"}},
			core.View{TestID: "fileSource", Style: core.Style{Width: core.Pt(120), Height: core.Pt(50)},
				DragValue: "film",
				Desktop:   core.DesktopViewProps{DragFiles: func() []string { return []string{filePath} }}},
			core.View{TestID: "accept", Style: core.Style{Width: core.Pt(200), Height: core.Pt(60)},
				CanDrop: func(v any) bool { return v == "film" },
				OnDrop:  func(core.DragEvent) { drops++ }},
			core.View{TestID: "refuse", Style: core.Style{Width: core.Pt(200), Height: core.Pt(60)},
				CanDrop: func(any) bool { return false },
				OnDrop:  func(core.DragEvent) { refused++ }},
			core.View{TestID: "blank", Style: core.Style{Width: core.Pt(200), Height: core.Pt(80)}},
		}}
	}, nsgotest.Size(320, 400))

	center := func(id string) driver.Point {
		b := app.Find("id:" + id).Bounds()
		return driver.Point{X: driver.Points(b.Origin.X + b.Size.Width/2), Y: driver.Points(b.Origin.Y + b.Size.Height/2)}
	}
	srcID := app.Find("id:source").ID
	srcPt, acceptPt, refusePt, blankPt := center("source"), center("accept"), center("refuse"), center("blank")

	// Drag over accepting -> refusing -> blank, and release over blank: must cancel.
	drag, ok := ios.BeginViewDragForTest(srcID, srcPt)
	if !ok || !drag.CanHandle || drag.Items != 1 {
		t.Fatalf("begin drag: ok=%t canHandle=%t items=%d", ok, drag.CanHandle, drag.Items)
	}
	if op := drag.Update(acceptPt); op != ios.DropOperationMove {
		drag.Close()
		t.Fatalf("over accepting view: op = %d, want Move (%d)", op, ios.DropOperationMove)
	}
	if op := drag.Update(refusePt); op != ios.DropOperationForbidden {
		drag.Close()
		t.Fatalf("over refusing view: op = %d, want Forbidden (%d)", op, ios.DropOperationForbidden)
	}
	if op := drag.Update(blankPt); op != ios.DropOperationCancel {
		drag.Close()
		t.Fatalf("over blank space: op = %d, want Cancel (%d)", op, ios.DropOperationCancel)
	}
	drag.Exit()
	if op := drag.Update(acceptPt); op != ios.DropOperationMove {
		drag.Close()
		t.Fatalf("reentered over accepting view: op = %d, want Move (%d)", op, ios.DropOperationMove)
	}
	if op := drag.Release(blankPt); op != ios.DropOperationCancel {
		t.Fatalf("release over blank space: op = %d, want Cancel (%d)", op, ios.DropOperationCancel)
	}
	app.Settle()
	if drops != 0 || refused != 0 || app.Exists("preview") {
		t.Fatalf("after cancel over blank: drops=%d refused=%d preview=%t", drops, refused, app.Exists("preview"))
	}

	// Release over refusing view: must propose Forbidden and cancel without dropping.
	drag, ok = ios.BeginViewDragForTest(srcID, srcPt)
	if !ok {
		t.Fatal("second begin drag failed")
	}
	if op := drag.Release(refusePt); op != ios.DropOperationForbidden {
		t.Fatalf("release over refusing view: op = %d, want Forbidden (%d)", op, ios.DropOperationForbidden)
	}
	app.Settle()
	if drops != 0 || refused != 0 || app.Exists("preview") {
		t.Fatalf("after cancel over refusing view: drops=%d refused=%d preview=%t", drops, refused, app.Exists("preview"))
	}

	// Release over accepting view: must propose Move and deliver OnDrop once.
	drag, ok = ios.BeginViewDragForTest(srcID, srcPt)
	if !ok {
		t.Fatal("third begin drag failed")
	}
	if op := drag.Release(acceptPt); op != ios.DropOperationMove {
		t.Fatalf("release over accepting view: op = %d, want Move (%d)", op, ios.DropOperationMove)
	}
	app.Settle()
	if drops != 1 || refused != 0 || app.Exists("preview") {
		t.Fatalf("after drop over accepting view: drops=%d refused=%d preview=%t", drops, refused, app.Exists("preview"))
	}

	// A source that also drags files proposes Copy when accepted, and Forbidden/Cancel otherwise.
	fileSrcID := app.Find("id:fileSource").ID
	drag, ok = ios.BeginViewDragForTest(fileSrcID, center("fileSource"))
	if !ok {
		t.Fatal("begin file+value drag failed")
	}
	if op := drag.Update(acceptPt); op != ios.DropOperationCopy {
		drag.Close()
		t.Fatalf("file+value over accepting view: op = %d, want Copy (%d)", op, ios.DropOperationCopy)
	}
	if op := drag.Update(refusePt); op != ios.DropOperationForbidden {
		drag.Close()
		t.Fatalf("file+value over refusing view: op = %d, want Forbidden (%d)", op, ios.DropOperationForbidden)
	}
	if op := drag.Release(blankPt); op != ios.DropOperationCancel {
		t.Fatalf("file+value over blank space: op = %d, want Cancel (%d)", op, ios.DropOperationCancel)
	}
	app.Settle()
	if drops != 1 || refused != 0 {
		t.Fatalf("after cancelled file+value drag: drops=%d refused=%d", drops, refused)
	}
}
