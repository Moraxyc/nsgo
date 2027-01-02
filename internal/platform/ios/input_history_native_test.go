//go:build ios && !tvos && nsgotest

package ios

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestRichEditorNativeHistory(t *testing.T) {
	if OnTVForTest() {
		t.Skip("tvOS does not install UIKit document undo proxies")
	}
	s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{})})
	if err != nil {
		t.Fatal(err)
	}
	empty := s.State()
	type snapshot struct {
		text         string
		anchor, head int
	}
	var doc atomic.Value
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		s.Subscribe(func(st *richeditor.State, _ []*richeditor.Transaction) {
			doc.Store(snapshot{s.Text(), st.Selection.Anchor(), st.Selection.Head()})
		})
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(60)}, Children: []core.Node{
			richeditor.View{Editor: s, Label: "Editor", Style: core.Style{Height: core.Pt(200)}},
		}}
	})
	app.Press("id:rich-editor-content")
	field := func(fn func(objc.ID)) {
		t.Helper()
		var first objc.ID
		onMainSync(func() {
			first = runner.window.Send(sel("firstResponder"))
			if first != 0 {
				fn(first)
			}
		})
		if first == 0 {
			t.Fatal("the rich editor lost focus")
		}
	}
	check := func(want snapshot, undo, redo bool) {
		t.Helper()
		var canUndo, canRedo bool
		defer func() {
			t.Logf("document=%+v canUndo=%t canRedo=%t, want %+v %t %t", doc.Load(), canUndo, canRedo, want, undo, redo)
		}()
		app.WaitUntil(3*time.Second, func() bool {
			ready := false
			field(func(f objc.ID) {
				manager := f.Send(sel("undoManager"))
				canUndo = manager != 0 && objc.Send[bool](manager, sel("canUndo"))
				canRedo = manager != 0 && objc.Send[bool](manager, sel("canRedo"))
				ready = manager != 0 && canUndo == undo && canRedo == redo
			})
			return ready && doc.Load() == want
		})
	}
	field(func(f objc.ID) { f.Send(sel("insertText:"), apple.NSString("前🙂新后")) })
	check(snapshot{"前🙂新后", 6, 6}, true, false)
	app.Post(func() {
		st := s.State()
		s.Dispatch(st.Tr().SetSelection(richeditor.TextSelectionAt(st.Doc, 4, 5)))
	})
	original := snapshot{"前🙂新后", 4, 5}
	check(original, true, false)
	app.Compose("role:textbox", "pin")
	app.Commit("role:textbox", "拼")
	committed := snapshot{"前🙂拼后", 5, 5}
	check(committed, true, false)
	for _, step := range []struct {
		command    string
		want       snapshot
		undo, redo bool
	}{
		{"undo", original, true, true},
		{"undo", snapshot{"", 1, 1}, false, true},
		{"redo", original, true, true},
		{"redo", committed, true, false},
	} {
		field(func(f objc.ID) { f.Send(sel("undoManager")).Send(sel(step.command)) })
		check(step.want, step.undo, step.redo)
	}
	app.Post(func() { core.FocusedRef(scope).Undo() })
	check(original, true, true)
	app.Find("id:rich-editor-content >> text:前🙂新后")
	app.Find("id:rich-editor-selection")
	app.Post(func() { core.FocusedRef(scope).Redo() })
	check(committed, true, false)
	app.Find("id:rich-editor-content >> text:前🙂拼后")
	app.Post(func() { s.UpdateState(empty) })
	check(snapshot{"", 1, 1}, false, false)
}
