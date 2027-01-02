package editor

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestBlockDragSelectsColumns(t *testing.T) {
	ref := &Ref{}
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{Ref: ref, DefaultValue: "abcdef\nab\nabcdef", Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	})
	e := ref.e
	x := func(col int) core.Points { return core.Points(pad + float32(col)*e.charW) }
	e.pressDown(core.Point{X: x(1), Y: 10}, 1, core.Modifiers{Alt: true, Shift: true})
	e.dragMove(core.Point{X: x(4), Y: 50})
	e.dragEnd()
	got := e.st.sels
	if len(got) != 3 || got[0].span() != (span{pos{0, 1}, pos{0, 4}}) || got[1].span() != (span{pos{1, 1}, pos{1, 2}}) ||
		e.st.primary().head != (pos{2, 4}) {
		t.Fatalf("block: %+v", got)
	}
}

func TestSelectionCoversWrappedRows(t *testing.T) {
	ref := &Ref{}
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{Ref: ref, DefaultValue: "aaaa bbbb cccc\nx", SoftWrap: true, Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	})
	e := ref.e
	e.st.wrap = 10
	e.st.relayout()
	e.st.setSels([]selection{{anchor: pos{0, 0}, head: pos{1, 1}, goal: -1}})
	got := e.selectionRects()
	if len(got) != 3 || got[0].y != 0 || got[0].w != 10*e.charW {
		t.Fatalf("rects %+v", got)
	}
}

func TestEditorScrollPersistsKeyboardTaps(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{DefaultValue: "alpha beta\n", Style: core.Style{Width: core.Pt(400), Height: core.Pt(300)}}
	})
	if taps := app.Find("id:editor-scroll").Scroll.Behavior.KeyboardShouldPersistTaps; taps != core.KeyboardTapsAlways {
		t.Fatalf("editor-scroll KeyboardShouldPersistTaps = %v, want KeyboardTapsAlways", taps)
	}
}

func TestEditorSinkPointerEventsNoneAndSamePointClicks(t *testing.T) {
	var ref Ref
	var presses []TextPressEvent
	var defReqs []DefinitionRequest
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:           &ref,
			TestID:        "editor",
			Label:         "Code",
			DefaultValue:  "alpha beta gamma\n",
			NoLineNumbers: true,
			NoFolding:     true,
			Style:         core.Style{Width: core.Pt(400), Height: core.Pt(200), FontSize: 16},
			OnTextPress: func(ev TextPressEvent) {
				presses = append(presses, ev)
			},
			OnDefinitionRequest: func(req DefinitionRequest) {
				defReqs = append(defReqs, req)
			},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}), nsgotest.Size(400, 200))
	app.Settle()

	sink := app.Find("label:Code")
	if sink.Props.PointerEvents != core.PointerEventsNone {
		t.Fatalf("sinkView PointerEvents = %v, want PointerEventsNone", sink.Props.PointerEvents)
	}

	e := ref.e
	// Click 1 inside "beta": moves the primary caret and relocates the 1pt sinkView onto it.
	betaPt := core.Point{X: core.Points(e.xOf(pos{0, 8})), Y: core.Points(e.rowTop(0) + e.rowHeight(0)/2)}
	app.PressAt("id:editor-text", betaPt)
	app.Settle()

	if !e.sinkRef.HoldsFocus() {
		t.Fatal("expected click on editor-text to focus sinkRef")
	}
	if len(presses) != 1 || presses[0].Clicks != 1 {
		t.Fatalf("after click 1 presses = %+v, want 1 click with Clicks=1", presses)
	}

	// Compute a point right inside the 1pt sinkView box in editor-text coordinates.
	sinkBounds, ok := e.sinkRef.Bounds()
	if !ok || sinkBounds.Size.Width <= 0 || sinkBounds.Size.Height <= 0 {
		t.Fatalf("unexpected sink bounds: %+v ok=%v", sinkBounds, ok)
	}
	boxBounds, ok := e.box.Bounds()
	if !ok {
		t.Fatal("editor-text bounds not ready")
	}
	sinkCenter := core.Point{
		X: sinkBounds.Origin.X + sinkBounds.Size.Width/2,
		Y: sinkBounds.Origin.Y + sinkBounds.Size.Height/2,
	}
	if _, hit := e.sinkRef.HitTest(sinkCenter); hit {
		t.Fatal("sinkRef unexpectedly took pointer hit test at its caret rect")
	}
	atSink := core.Point{
		X: sinkCenter.X - boxBounds.Origin.X,
		Y: sinkCenter.Y - boxBounds.Origin.Y,
	}

	// Click 2 at the exact same caret/sink point must reach editor-text as a double click.
	app.PressAt("id:editor-text", atSink)
	app.Settle()

	if len(presses) != 2 || presses[1].Clicks != 2 {
		t.Fatalf("after click 2 at sink presses = %+v, want Clicks=2", presses)
	}
	if got := ref.SelectedText(); got != "beta" {
		t.Fatalf("double-click at sink selected %q, want %q", got, "beta")
	}

	// Let the multi-click window expire, then Ctrl+Left-Click at the caret/sink point:
	// it must reach editor-text as a single modified click and trigger a definition request.
	app.Advance(time.Second)
	app.PressAtWith("id:editor-text", atSink, core.Modifiers{Control: true})
	app.Settle()

	if len(presses) != 3 || presses[2].Clicks != 1 || !presses[2].Modifiers.Control {
		t.Fatalf("after Ctrl+Click at sink presses = %+v, want Clicks=1 with Control modifier", presses)
	}
	if len(defReqs) != 1 || defReqs[0].Trigger != DefinitionPress {
		t.Fatalf("after Ctrl+Click at sink defReqs = %+v, want 1 DefinitionPress", defReqs)
	}

	// Keyboard typing and IME composition through the pointer-transparent sink must still work.
	app.Compose("label:Code", "ni")
	app.Settle()
	if got := e.composing.GetUntracked(); got != "ni" {
		t.Fatalf("composing = %q, want %q", got, "ni")
	}
	sink = app.Find("label:Code")
	if sink.Input.CompositionBox.Size.Width <= 0 || sink.Input.CompositionBox.Size.Height <= 0 {
		t.Fatalf("sink CompositionBox = %+v, want non-empty box", sink.Input.CompositionBox)
	}
	app.Commit("label:Code", "你")
	app.Settle()
	app.Type("label:Code", "!")
	app.Settle()
	if !e.sinkRef.HoldsFocus() {
		t.Fatal("expected sinkRef to stay focused after IME commit and typing")
	}
	if got := ref.Value(); got != "alpha be你!ta gamma\n" && got != "alpha b你!eta gamma\n" && got != "alpha bet你!a gamma\n" {
		t.Fatalf("value after IME commit and typing = %q, want inserted %q inside beta", got, "你!")
	}
}
