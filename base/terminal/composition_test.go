package terminal

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestUTF16Byte(t *testing.T) {
	s := "a你😀b"
	for units, want := range map[int]int{0: 0, 1: 1, 2: 4, 4: 8, 5: 9, 9: 9} {
		if got := utf16Byte(s, units); got != want {
			t.Errorf("utf16Byte(%q, %d) = %d, want %d", s, units, got, want)
		}
	}
}

func TestSinkKeepsPointWidthAndTracksCaretBox(t *testing.T) {
	var ref Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return View{Ref: &ref, Label: "Terminal", Style: core.Style{Width: core.Pt(320), Height: core.Pt(160)}}
	}, nsgotest.Size(320, 160))
	app.Settle()

	sink := app.Find("label:Terminal")
	if sink == nil {
		t.Fatal("missing terminal sink input")
	}
	if sink.Frame.Size.Width != 1 {
		t.Errorf("sink width = %v, want 1 (point-wide sinks are required by other backends)", sink.Frame.Size.Width)
	}
	if !sink.Style.Clip {
		t.Errorf("sink Style.Clip = false, want true (Overflow: core.Hidden)")
	}
	want := core.Bounds{Size: core.Size{Width: 8, Height: 16}}
	if sink.Input.CompositionBox != want {
		t.Errorf("initial CompositionBox = %+v, want %+v", sink.Input.CompositionBox, want)
	}

	app.Post(func() {
		ref.v.caret.Set(core.Bounds{
			Origin: core.Point{X: 24, Y: 36},
			Size:   core.Size{Width: 11, Height: 22},
		})
	})
	app.Settle()

	sink = app.Find("label:Terminal")
	if sink.Frame.Size.Width != 1 || sink.Frame.Size.Height != 22 {
		t.Errorf("updated sink size = %+v, want 1x22", sink.Frame.Size)
	}
	want = core.Bounds{Size: core.Size{Width: 11, Height: 22}}
	if sink.Input.CompositionBox != want {
		t.Errorf("updated CompositionBox = %+v, want %+v", sink.Input.CompositionBox, want)
	}
}

// TestCompositionShowsItsCaret draws the caret, or the selection, that the
// input method has inside what it composes, over its clauses, and one at
// the end when it does not say.
func TestCompositionShowsItsCaret(t *testing.T) {
	const caretColor, selected = core.Color(0x3366ccff), core.Color(0x99aabbff)
	th := *DarkTheme()
	th.Cursor, th.Selection = caretColor, selected
	term := protocolTerminal(t, Options{Conn: newRecordingConn(), Cursor: CursorBlock})
	ref := &Ref{}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return View{Terminal: term, Ref: ref, TestID: "term", AutoFocus: true, Theme: &th, DarkTheme: &th, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	}, nsgotest.Size(320, 160))
	app.Settle()
	clauses := []core.CompositionClause{{Range: core.TextRange{End: 3}, Thick: true}, {Range: core.TextRange{Start: 3, End: 4}}}
	for name, c := range map[string]struct {
		comp  core.Composition
		from  int // cells from the cursor
		width int // cells selected, 0 for a caret
	}{
		"inside":       {core.Composition{Composing: true, Text: "abcd", HasSelection: true, Selection: core.TextRange{Start: 1, End: 1}, Clauses: clauses}, 1, 0},
		"at the start": {core.Composition{Composing: true, Text: "abcd", HasSelection: true}, 0, 0},
		"not said":     {core.Composition{Composing: true, Text: "abcd"}, 4, 0},
		"selected":     {core.Composition{Composing: true, Text: "abcd", HasSelection: true, Selection: core.TextRange{Start: 1, End: 3}}, 1, 2},
	} {
		app.Post(func() { ref.v.sinkView().(core.Input).OnCompositionChange(c.comp) })
		app.Settle()
		cw, ch := ref.v.cellW, ref.v.cellH
		x := ref.v.padX + float32(c.from)*cw
		want, color := max(1, cw/8), caretColor
		if c.width > 0 {
			want, color = float32(c.width)*cw, selected
		}
		found := false
		d := terminalCanvas(t, app).Drawing
		var fill core.Color
		for i := range d.Ops {
			switch op := &d.Ops[i]; op.Kind {
			case driver.DrawFillColor:
				fill = op.Color
			case driver.DrawRect:
				found = found || fill == color && max(op.X-x, x-op.X, op.W-want, want-op.W, op.H-ch, ch-op.H) < 0.01
			}
		}
		if !found {
			t.Errorf("%s: no fill %g wide in %#x at %g", name, want, uint32(color), x)
		}
	}
}
