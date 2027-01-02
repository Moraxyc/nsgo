//go:build ios && nsgotest

package ios_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	styled "github.com/nsgo-dev/nsgo/ui/richeditor"
)

func TestRichEditorNativeTouchEditMenu(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no touch edit menu")
	}
	const wait = 10 * time.Second
	s, err := richeditor.NewSession(richeditor.SessionConfig{
		Extensions: richeditor.StarterKit(richeditor.StarterOptions{}), Markdown: "one two three\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(60)}, Children: []core.Node{
			styled.View{Editor: s, Label: "Native touch editor", Style: core.Style{Height: core.Pt(220), FontSize: 20}},
		}}
	})
	t.Cleanup(func() {
		t.Logf("UIKit visible menu labels %q; test clipboard %q", ios.NativeEditMenuLabelsForTest(), app.Clipboard)
	})
	// onGraph runs fn on the app's goroutine, which owns the session's signals once the view mounts it, and waits for it.
	onGraph := func(fn func()) {
		t.Helper()
		ran := make(chan struct{})
		app.Post(func() {
			defer close(ran)
			fn()
		})
		app.Settle()
		select {
		case <-ran:
		case <-time.After(wait):
			t.Fatal("the app's goroutine did not run the read")
		}
	}
	// selected returns the selection's bounds and text.
	selected := func() (from, to int, text string) {
		onGraph(func() {
			sel := s.State().Selection
			from, to = sel.From(), sel.To()
			text = s.State().Doc.TextBetween(from, to, "", "")
		})
		return from, to, text
	}
	var word richeditor.Rect2
	app.WaitUntil(wait, func() bool {
		var ok bool
		onGraph(func() { word, ok = s.PageCoordsAtPos(6, 1) })
		return ok
	})
	content := app.Find("id:rich-editor-content").Bounds()
	app.LongPressAt("id:rich-editor-content", core.Point{
		X: core.Points(word.X) - content.Origin.X,
		Y: core.Points(word.Y+word.Height/2) - content.Origin.Y,
	})
	app.WaitUntil(wait, func() bool {
		_, _, text := selected()
		return text == "two"
	})
	app.WaitFor("id:rich-editor-selection-handle-start", wait)
	app.WaitFor("id:rich-editor-selection-handle-end", wait)
	app.WaitUntil(wait, func() bool {
		labels := ios.NativeEditMenuLabelsForTest()
		return slices.Contains(labels, "Copy") && slices.Contains(labels, "Cut")
	})
	t.Logf("UIKit visible menu after native long press: %q", ios.NativeEditMenuLabelsForTest())
	var end, target richeditor.Rect2
	var endOK, targetOK bool
	onGraph(func() {
		end, endOK = s.PageCoordsAtPos(8, 1)
		target, targetOK = s.PageCoordsAtPos(14, 1)
	})
	if !endOK || !targetOK {
		t.Fatal("native selection endpoints have no geometry")
	}
	handle := app.Find("id:rich-editor-selection-handle-end").Bounds()
	app.DragAt("id:rich-editor-selection-handle-end",
		core.Point{X: handle.Size.Width / 2, Y: handle.Size.Height - 8},
		core.Point{X: core.Points(target.X - end.X), Y: core.Points(target.Y - end.Y)})
	app.WaitUntil(wait, func() bool {
		from, to, _ := selected()
		return from == 5 && to == 14
	})

	app.Post(func() { s.SetEditable(false) })
	app.WaitUntil(wait, func() bool {
		labels := ios.NativeEditMenuLabelsForTest()
		return slices.Contains(labels, "Copy") && !slices.Contains(labels, "Cut") && !slices.Contains(labels, "Paste")
	})
	if !ios.ChooseNativeEditActionForTest(core.EditCopy) {
		t.Fatal("native input did not retain the offered Copy action")
	}
	app.WaitUntil(wait, func() bool { return app.Clipboard == "two three" })
	var text string
	onGraph(func() { text = s.Text() })
	if text != "one two three" {
		t.Fatalf("Copy changed the document: %q", text)
	}
}
