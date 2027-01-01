package richeditor_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type trailingHardBreakEngine struct {
	name string
	opt  nsgotest.Option
}

func trailingHardBreakEngines() []trailingHardBreakEngine {
	out := []trailingHardBreakEngine{{name: "approx", opt: nsgotest.TextEngine(core.ApproxTextEngine{})}}
	if engine := nsgotest.PlatformTextEngine(); engine != nil {
		out = append(out, trailingHardBreakEngine{name: "platform", opt: nsgotest.TextEngine(engine)})
	}
	return out
}

func startTrailingHardBreakApp(t *testing.T, s *richeditor.Session, engine trailingHardBreakEngine) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, view(s, func(v *richeditor.View) {
		v.AutoFocus = true
		v.Styles.Nodes = map[string]core.Style{
			"paragraph": {FontSize: 20, LineHeight: 24},
			"heading":   {FontSize: 20, LineHeight: 24},
		}
	}), desktop(), engine.opt)
	app.Settle()
	app.Press("id:rich-editor-content")
	app.Settle()
	return app
}

func setTrailingHardBreakSelection(t *testing.T, app *nsgotest.App, s *richeditor.Session, anchor, head int) {
	t.Helper()
	s.Dispatch(s.State().Tr().SetSelection(richeditor.TextSelectionAt(s.State().Doc, anchor, head)))
	app.Settle()
}

func trailingHardBreakHeight(t *testing.T, app *nsgotest.App, selector string) float64 {
	t.Helper()
	return float64(app.Find(selector).Frame.Size.Height)
}

func wantTrailingHardBreakHeight(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.5 {
		t.Fatalf("%s height = %.2f, want %.2f", what, got, want)
	}
}

func TestTrailingHardBreakCreatesEmptyLine(t *testing.T) {
	for _, engine := range trailingHardBreakEngines() {
		t.Run(engine.name, func(t *testing.T) {
			s := session(t, "hello")
			app := startTrailingHardBreakApp(t, s, engine)
			oneLine := trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello")
			setTrailingHardBreakSelection(t, app, s, 6, 6)

			before, ok := richeditor.CoordsIn(app, s, 6, 1)
			if !ok {
				t.Fatal("no caret coordinates before the hard break")
			}
			start, ok := richeditor.CoordsIn(app, s, 1, 1)
			if !ok {
				t.Fatal("no caret coordinates at the block start")
			}

			app.Key("shift+enter")
			app.Settle()

			if got := s.Text(); got != "hello\n" {
				t.Fatalf("document text = %q, want %q", got, "hello\n")
			}
			wantTrailingHardBreakHeight(t, "two-line block", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), 2*oneLine)
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != 7 {
				t.Fatalf("selection = %+v, want empty caret at 7", sel)
			}
			after, ok := richeditor.CoordsIn(app, s, 7, 1)
			if !ok {
				t.Fatal("no caret coordinates after the hard break")
			}
			if after.Y <= before.Y {
				t.Fatalf("caret Y = %.2f, want below line 0 Y %.2f", after.Y, before.Y)
			}
			if math.Abs(after.X-start.X) > 0.5 {
				t.Fatalf("caret X = %.2f, want line start %.2f", after.X, start.X)
			}

			setTrailingHardBreakSelection(t, app, s, 3, 3)
			firstLine, ok := richeditor.PageCoordsIn(app, s, 1, 1)
			if !ok {
				t.Fatal("no page coordinates at the block start")
			}
			origin := pageOrigin(app.Find("id:rich-editor-content"))
			click := core.Point{
				X: core.Points(firstLine.X + 30 - float64(origin.X)),
				Y: core.Points(firstLine.Y + before.Height + before.Height/2 - float64(origin.Y)),
			}
			app.Advance(time.Second)
			app.PressAt("id:rich-editor-content", click)
			app.Settle()
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != 7 {
				t.Fatalf("selection after clicking line 1 = %+v, want empty caret at 7", sel)
			}
		})
	}
}

func TestTrailingHardBreakLineCounts(t *testing.T) {
	for _, engine := range trailingHardBreakEngines() {
		t.Run(engine.name+"/consecutive", func(t *testing.T) {
			s := session(t, "hello")
			app := startTrailingHardBreakApp(t, s, engine)
			oneLine := trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello")
			setTrailingHardBreakSelection(t, app, s, 6, 6)

			app.Key("shift+enter")
			app.Settle()
			app.Key("shift+enter")
			app.Settle()

			if got := s.Text(); got != "hello\n\n" {
				t.Fatalf("document text = %q, want %q", got, "hello\n\n")
			}
			wantTrailingHardBreakHeight(t, "three-line block", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), 3*oneLine)
			start, ok := richeditor.CoordsIn(app, s, 1, 1)
			if !ok {
				t.Fatal("no caret coordinates at the block start")
			}
			var previousY richeditor.Rect2
			for _, pos := range []int{6, 7, 8} {
				coords, ok := richeditor.CoordsIn(app, s, pos, 1)
				if !ok {
					t.Fatalf("no caret coordinates at %d", pos)
				}
				if pos > 6 {
					if coords.Y <= previousY.Y {
						t.Fatalf("caret %d Y = %.2f, want below %.2f", pos, coords.Y, previousY.Y)
					}
					if math.Abs(coords.X-start.X) > 0.5 {
						t.Fatalf("caret %d X = %.2f, want line start %.2f", pos, coords.X, start.X)
					}
				}
				previousY = coords
			}
		})

		t.Run(engine.name+"/only-break", func(t *testing.T) {
			s := session(t, "")
			app := startTrailingHardBreakApp(t, s, engine)
			setTrailingHardBreakSelection(t, app, s, 1, 1)
			firstLine, ok := richeditor.CoordsIn(app, s, 1, 1)
			if !ok {
				t.Fatal("no caret coordinates in the empty block")
			}

			app.Key("shift+enter")
			app.Settle()

			if got := s.Text(); got != "\n" {
				t.Fatalf("document text = %q, want %q", got, "\n")
			}
			wantTrailingHardBreakHeight(t, "block with only a hard break", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:/./s"), 2*firstLine.Height)
			after, ok := richeditor.CoordsIn(app, s, 2, 1)
			if !ok {
				t.Fatal("no caret coordinates after the only hard break")
			}
			if after.Y <= firstLine.Y {
				t.Fatalf("caret Y = %.2f, want below line 0 Y %.2f", after.Y, firstLine.Y)
			}
			if math.Abs(after.X-firstLine.X) > 0.5 {
				t.Fatalf("caret X = %.2f, want line start %.2f", after.X, firstLine.X)
			}
		})
	}
}

func TestTrailingHardBreakTypingAndBackspace(t *testing.T) {
	for _, engine := range trailingHardBreakEngines() {
		t.Run(engine.name, func(t *testing.T) {
			s := session(t, "hello")
			app := startTrailingHardBreakApp(t, s, engine)
			oneLine := trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello")
			setTrailingHardBreakSelection(t, app, s, 6, 6)
			app.Key("shift+enter")
			app.Settle()

			app.Type("role:textbox", "x")
			app.Settle()
			if got := s.Text(); got != "hello\nx" {
				t.Fatalf("after typing = %q, want %q", got, "hello\nx")
			}
			wantTrailingHardBreakHeight(t, "block after typing", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), 2*oneLine)
			xCaret, ok := richeditor.CoordsIn(app, s, 8, 1)
			if !ok {
				t.Fatal("no caret coordinates after x")
			}
			lineStart, ok := richeditor.CoordsIn(app, s, 1, 1)
			if !ok {
				t.Fatal("no caret coordinates at the block start")
			}
			if xCaret.Y <= lineStart.Y || xCaret.X <= lineStart.X {
				t.Fatalf("x caret = %+v, want on line 1 after the line start", xCaret)
			}

			app.Key("backspace")
			app.Settle()
			if got := s.Text(); got != "hello\n" {
				t.Fatalf("after backspacing x = %q, want %q", got, "hello\n")
			}
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != 7 {
				t.Fatalf("selection after backspacing x = %+v, want empty caret at 7", sel)
			}
			wantTrailingHardBreakHeight(t, "block after backspacing x", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), 2*oneLine)
			afterBreak, ok := richeditor.CoordsIn(app, s, 7, 1)
			if !ok {
				t.Fatal("no caret coordinates after removing x")
			}
			if afterBreak.Y <= lineStart.Y {
				t.Fatalf("caret after removing x = %+v, want on line 1", afterBreak)
			}

			app.Key("backspace")
			app.Settle()
			if got := s.Text(); got != "hello" {
				t.Fatalf("after backspacing the hard break = %q, want %q", got, "hello")
			}
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != 6 {
				t.Fatalf("selection after backspacing the hard break = %+v, want empty caret at 6", sel)
			}
			wantTrailingHardBreakHeight(t, "block after removing the hard break", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), oneLine)
			atEnd, ok := richeditor.CoordsIn(app, s, 6, 1)
			if !ok {
				t.Fatal("no caret coordinates at the end of hello")
			}
			if atEnd.Y != lineStart.Y {
				t.Fatalf("caret at 6 Y = %.2f, want line 0 Y %.2f", atEnd.Y, lineStart.Y)
			}
		})
	}
}

func TestTrailingHardBreakNavigationAndDeletion(t *testing.T) {
	for _, engine := range trailingHardBreakEngines() {
		t.Run(engine.name, func(t *testing.T) {
			s := session(t, "hello")
			app := startTrailingHardBreakApp(t, s, engine)
			oneLine := trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello")
			setTrailingHardBreakSelection(t, app, s, 6, 6)
			app.Key("shift+enter")
			app.Settle()

			line0, ok := richeditor.CoordsIn(app, s, 6, 1)
			if !ok {
				t.Fatal("no caret coordinates before the hard break")
			}
			line1, ok := richeditor.CoordsIn(app, s, 7, 1)
			if !ok {
				t.Fatal("no caret coordinates after the hard break")
			}

			app.Key("left")
			if got := s.State().Selection.Head(); got != 6 {
				t.Fatalf("left from after the hard break = %d, want 6", got)
			}
			app.Key("right")
			if got := s.State().Selection.Head(); got != 7 {
				t.Fatalf("right from before the hard break = %d, want 7", got)
			}

			setTrailingHardBreakSelection(t, app, s, 6, 6)
			app.Key("down")
			app.Settle()
			if got := s.State().Selection.Head(); got != 7 {
				t.Fatalf("down from the end of line 0 = %d, want 7", got)
			}
			app.Key("up")
			app.Settle()
			up := s.State().Selection.Head()
			upCoords, ok := richeditor.CoordsIn(app, s, up, 1)
			if !ok {
				t.Fatalf("no caret coordinates after moving up to %d", up)
			}
			if up >= 7 || upCoords.Y >= line1.Y {
				t.Fatalf("up from line 1 = %d at %+v, want line 0 before line 1 at Y %.2f", up, upCoords, line1.Y)
			}
			if line0.Y >= line1.Y {
				t.Fatalf("line 0 Y = %.2f, want above line 1 Y %.2f", line0.Y, line1.Y)
			}

			setTrailingHardBreakSelection(t, app, s, 7, 7)
			app.Key("shift+left")
			sel := s.State().Selection
			if sel.From() != 6 || sel.To() != 7 {
				t.Fatalf("selected range = %d..%d, want the hard break 6..7", sel.From(), sel.To())
			}
			app.Key("backspace")
			app.Settle()
			if got := s.Text(); got != "hello" {
				t.Fatalf("document text after deleting the hard break = %q, want %q", got, "hello")
			}
			wantTrailingHardBreakHeight(t, "block after deleting the hard break", trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:hello"), oneLine)
			if sel := s.State().Selection; !sel.Empty() || sel.Head() != 6 {
				t.Fatalf("selection after deleting the hard break = %+v, want empty caret at 6", sel)
			}
		})
	}
}

func TestTrailingHardBreakCopyOmitsFiller(t *testing.T) {
	for _, engine := range trailingHardBreakEngines() {
		t.Run(engine.name, func(t *testing.T) {
			s := session(t, "hello")
			app := startTrailingHardBreakApp(t, s, engine)
			setTrailingHardBreakSelection(t, app, s, 6, 6)
			app.Key("shift+enter")
			app.Settle()

			if got := app.Find("id:rich-editor-content >> text:hello").Text; got != "hello\n\u200b" {
				t.Fatalf("rendered text = %q, want the trailing line filler", got)
			}
			setTrailingHardBreakSelection(t, app, s, 1, 7)
			text, html := s.Copy()
			if text != "hello\n" || strings.ContainsRune(text, '\u200b') {
				t.Fatalf("copied text = %q, want %q without a filler", text, "hello\n")
			}
			if strings.ContainsRune(html, '\u200b') {
				t.Fatalf("copied HTML contains a filler: %q", html)
			}

			app.Key("mod+a")
			app.Key("mod+c")
			app.Settle()
			if app.Clipboard != "hello\n" || strings.ContainsRune(app.Clipboard, '\u200b') {
				t.Fatalf("clipboard = %q, want %q without a filler", app.Clipboard, "hello\n")
			}
			if got := s.Text(); got != "hello\n" || strings.ContainsRune(got, '\u200b') {
				t.Fatalf("document text = %q, want %q without a filler", got, "hello\n")
			}
		})
	}
}

func TestTrailingHardBreakInBlocks(t *testing.T) {
	for _, tc := range []struct {
		name, markdown, block, mark string
	}{
		{name: "mark", markdown: "**Hello**", block: "paragraph", mark: "bold"},
		{name: "heading", markdown: "# Hello", block: "heading"},
		{name: "blockquote", markdown: "> Hello", block: "blockquote"},
		{name: "list item", markdown: "- Hello", block: "bulletList"},
	} {
		for _, engine := range trailingHardBreakEngines() {
			t.Run(tc.name+"/"+engine.name, func(t *testing.T) {
				exts := richeditor.StarterKit(richeditor.StarterOptions{NoTrailingNode: true})
				s, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: exts, Markdown: tc.markdown})
				if err != nil {
					t.Fatal(err)
				}
				app := startTrailingHardBreakApp(t, s, engine)
				oneLine := trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:Hello")
				s.Dispatch(s.State().Tr().SetSelection(richeditor.SelectionAtEnd(s.State().Doc)))
				app.Settle()
				if tc.mark != "" {
					found := false
					for _, mark := range s.State().Selection.HeadPos().MarksHere() {
						if mark.Type.Name == tc.mark {
							found = true
							break
						}
					}
					if !found {
						t.Fatalf("caret at the end is not marked %s", tc.mark)
					}
				}

				app.Key("shift+enter")
				app.Settle()

				if got := s.Text(); got != "Hello\n" {
					t.Fatalf("document text = %q, want %q", got, "Hello\n")
				}
				if got := s.State().Doc.Child(0).Type.Name; got != tc.block {
					t.Fatalf("first block = %q, want %q", got, tc.block)
				}
				wantTrailingHardBreakHeight(t, tc.name, trailingHardBreakHeight(t, app, "id:rich-editor-content >> text:Hello"), 2*oneLine)
				headPos := s.State().Selection.HeadPos()
				head := headPos.Pos
				before, ok := richeditor.CoordsIn(app, s, head-1, 1)
				if !ok {
					t.Fatal("no caret coordinates before the hard break")
				}
				after, ok := richeditor.CoordsIn(app, s, head, 1)
				if !ok {
					t.Fatal("no caret coordinates after the hard break")
				}
				start, ok := richeditor.CoordsIn(app, s, headPos.Start(headPos.Depth), 1)
				if !ok {
					t.Fatal("no caret coordinates at the textblock start")
				}
				if after.Y <= before.Y {
					t.Fatalf("caret Y = %.2f, want below line 0 Y %.2f", after.Y, before.Y)
				}
				if math.Abs(after.X-start.X) > 0.5 {
					t.Fatalf("caret X = %.2f, want textblock start %.2f", after.X, start.X)
				}
				if tc.mark != "" {
					hardBreak := headPos.Parent().LastChild()
					if hardBreak.Type.Name != "hardBreak" {
						t.Fatalf("last inline node = %q, want hardBreak", hardBreak.Type.Name)
					}
					found := false
					for _, mark := range hardBreak.Marks {
						if mark.Type.Name == tc.mark {
							found = true
							break
						}
					}
					if !found {
						t.Fatalf("trailing hard break lacks the %s mark", tc.mark)
					}
				}
			})
		}
	}
}

func TestApproxLayoutTrailingHardBreakFiller(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  string
		lines int
	}{
		{name: "trailing break", text: "hello\n", lines: 2},
		{name: "trailing filler", text: "hello\n\u200b", lines: 2},
		{name: "consecutive trailing breaks", text: "hello\n\n\u200b", lines: 3},
		{name: "only trailing break", text: "\n\u200b", lines: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared := core.ApproxTextEngine{}.Prepare(&driver.AttributedText{
				Text:  tc.text,
				Style: driver.TextStyle{Font: driver.Font{Size: 20}},
			})
			layout := prepared.Layout(driver.Size{Width: 500, Height: 300})
			approx, ok := layout.(*core.ApproxLayout)
			if !ok {
				layout.Release()
				prepared.Release()
				t.Fatalf("layout type = %T, want *core.ApproxLayout", layout)
			}
			if len(approx.Lines) != tc.lines {
				t.Fatalf("lines = %d (%q), want %d", len(approx.Lines), approx.Lines, tc.lines)
			}
			layout.Release()
			prepared.Release()
		})
	}
}
