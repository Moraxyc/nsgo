//go:build js && wasm && nsgotest

package web

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"syscall/js"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

// fieldTest mounts one input, driven with the browser's trusted input, and records what the app hears.
type fieldTest struct {
	t   *testing.T
	s   *surface
	el  js.Value
	mu  sync.Mutex
	log []string
}

func openField(t *testing.T, build func(cx *core.Scope, f *fieldTest, in *core.Input)) *fieldTest {
	t.Helper()
	g := js.Global()
	doc := g.Get("document")
	if !doc.Truthy() || g.Get("nsgoTest").Type() != js.TypeFunction {
		t.Skip("requires the browser test host: run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-field-test")
	setStyle(mount, map[string]string{"width": "320px", "height": "240px"})
	doc.Get("body").Call("prepend", mount)
	f := &fieldTest{t: t}
	f.s = open(func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			in := core.Input{TestID: "field", Style: core.Style{Width: core.Pt(300), Height: core.Pt(30), FontSize: 16}}
			build(cx, f, &in)
			return in
		})}}
	}, Options{Mount: "#nsgo-field-test"}, nil)
	t.Cleanup(func() { f.s.engine.Close(); mount.Call("remove") })
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if f.el = mount.Call("querySelector", `[data-testid="field"]`); f.el.Truthy() {
			break
		}
	}
	if !f.el.Truthy() {
		t.Fatal("the input did not mount")
	}
	f.el.Call("focus")
	f.heard()
	return f
}

func (f *fieldTest) add(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, fmt.Sprintf(format, args...))
}

// heard is what the app heard since the last call, once the browser's events have come.
func (f *fieldTest) heard() []string {
	for range 2 {
		time.Sleep(60 * time.Millisecond)
		f.s.engine.Sync()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	log := f.log
	f.log = nil
	return log
}

func (f *fieldTest) do(op map[string]any) {
	f.t.Helper()
	if err := new(testSurface).do(op); err != nil {
		f.t.Fatalf("%v: %v", op["op"], err)
	}
	f.s.engine.Sync()
}

func (f *fieldTest) value() string { return f.el.Get("value").String() }

func (f *fieldTest) selection() [2]int {
	return [2]int{f.el.Get("selectionStart").Int(), f.el.Get("selectionEnd").Int()}
}

// An app that rewrites or rejects what the user types keeps the caret at the edit.
func TestFieldRewrittenValueKeepsTheCaret(t *testing.T) {
	f := openField(t, func(cx *core.Scope, f *fieldTest, in *core.Input) {
		v := core.NewSignal(cx, "ABCD")
		in.Value = v.Get
		in.OnChange = func(s string) { v.Set(strings.ReplaceAll(strings.ToUpper(s), "-", "")) }
	})
	f.el.Call("setSelectionRange", 1, 1)
	for _, step := range []struct {
		typed, value string
		caret        int
	}{{"x", "AXBCD", 2}, {"y", "AXYBCD", 3}, {"-", "AXYBCD", 3}} {
		f.do(map[string]any{"op": "type", "text": step.typed})
		f.heard()
		if got := f.selection(); f.value() != step.value || got != [2]int{step.caret, step.caret} {
			t.Errorf("typing %q left %q with the caret at %v, want %q at %d", step.typed, f.value(), got, step.value, step.caret)
		}
	}
}

func hearSelection(f *fieldTest, in *core.Input) {
	in.OnSelectionChange = func(r core.TextRange) { f.add("%d-%d", r.Start, r.End) }
}

// OnSelectionChange follows the caret however it moves: a click, a tap, a key held down.
func TestFieldReportsItsCaret(t *testing.T) {
	open := func(t *testing.T, start, end int) *fieldTest {
		f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
			in.DefaultValue = "hello world"
			hearSelection(f, in)
		})
		f.el.Call("setSelectionRange", start, end)
		f.heard()
		return f
	}
	last := func(t *testing.T, f *fieldTest, was [2]int) {
		t.Helper()
		got, sel := f.heard(), f.selection()
		if sel == was {
			t.Fatalf("the selection stayed at %v", was)
		}
		if want := fmt.Sprintf("%d-%d", sel[0], sel[1]); len(got) == 0 || got[len(got)-1] != want {
			t.Errorf("the app heard %v, the selection is %v", got, sel)
		}
	}
	t.Run("a click in the selection", func(t *testing.T) {
		f := open(t, 0, 11)
		r := f.el.Call("getBoundingClientRect")
		f.do(map[string]any{"op": "press", "x": r.Get("left").Float() + 30, "y": r.Get("top").Float() + 15})
		last(t, f, [2]int{0, 11})
	})
	t.Run("a tap", func(t *testing.T) {
		f := open(t, 11, 11)
		r := f.el.Call("getBoundingClientRect")
		at := map[string]any{"x": r.Get("left").Float() + 1, "y": r.Get("top").Float() + 15}
		f.do(map[string]any{"op": "touchDrag", "path": []map[string]any{at, at}})
		time.Sleep(500 * time.Millisecond)
		last(t, f, [2]int{11, 11})
	})
	t.Run("a held arrow", func(t *testing.T) {
		f := open(t, 5, 5)
		f.do(map[string]any{"op": "keyDown", "key": "left"})
		last(t, f, [2]int{5, 5})
		f.do(map[string]any{"op": "keyUp", "key": "left"})
		if got := f.heard(); len(got) > 0 {
			t.Errorf("the key's release reported %v again", got)
		}
	})
}

func hearKeys(f *fieldTest, in *core.Input) {
	in.OnKeyPress = func(k string) { f.add("key %q", k) }
	in.OnChange = func(s string) { f.add("change %q", s) }
	in.OnPaste = func(p core.PasteEvent) { f.add("paste %q", p.Text) }
}

func (f *fieldTest) want(step string, want ...string) {
	f.t.Helper()
	if got := f.heard(); !slices.Equal(got, want) {
		f.t.Errorf("%s reported %q, want %q", step, got, want)
	}
}

// OnKeyPress hears what the user types, once, and nothing a shortcut does.
func TestFieldReportsKeys(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) { hearKeys(f, in) })
	f.do(map[string]any{"op": "type", "text": "ab"})
	f.want("typing", `key "a"`, `change "a"`, `key "b"`, `change "ab"`)
	f.do(map[string]any{"op": "key", "key": "backspace"})
	f.want("Backspace", `key "Backspace"`, `change "a"`)
	f.do(map[string]any{"op": "key", "key": "ctrl+a"})
	f.do(map[string]any{"op": "key", "key": "ctrl+c"})
	f.want("Ctrl+A and Ctrl+C")
	f.do(map[string]any{"op": "key", "key": "backspace"})
	f.want("Backspace over the selection", `key "Backspace"`, `change ""`)
	f.do(map[string]any{"op": "key", "key": "backspace"})
	f.want("Backspace in an empty field", `key "Backspace"`)
	f.do(map[string]any{"op": "compose", "text": "ni"})
	f.do(map[string]any{"op": "commit", "text": "你"})
	if got := f.heard(); slices.Contains(got, `key "ni"`) || !slices.Contains(got, `key "你"`) {
		t.Errorf("an input method's word reported %q, want one key as it commits", got)
	}
}

// The input method's own caret or selection comes with what it composes, also as it moves alone.
func TestFieldReportsTheCompositionsSelection(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprint("multiline=", multiline), func(t *testing.T) {
			f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
				in.Multiline = multiline
				in.OnCompositionChange = func(c core.Composition) {
					if !c.Composing {
						f.add("end")
					} else if c.HasSelection {
						f.add("%q %d-%d", c.Text, c.Selection.Start, c.Selection.End)
					}
				}
			})
			f.do(map[string]any{"op": "type", "text": "xx"})
			f.do(map[string]any{"op": "key", "key": "left"})
			f.heard()
			compose := func(text string, start, end int) {
				f.do(map[string]any{"op": "compose", "text": text, "selection": []any{start, end}})
			}
			compose("日😀本", 3, 3)
			f.want("composing", `"日😀本" 3-3`)
			compose("日😀本", 1, 1)
			f.want("the caret alone", `"日😀本" 1-1`)
			compose("日😀本", 1, 3)
			f.want("a clause selected", `"日😀本" 1-3`)
			compose("日", 0, 0)
			f.want("a shorter text", `"日" 0-0`)
			f.do(map[string]any{"op": "commit", "text": "日"})
			if got := f.heard(); len(got) == 0 || got[len(got)-1] != "end" {
				t.Errorf("the commit reported %q, want the end", got)
			}
		})
	}
}

// Escape goes back, not into the field: OnKeyPress does not hear it.
func TestFieldEscapeReportsNoKey(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) { hearKeys(f, in) })
	f.do(map[string]any{"op": "type", "text": "a"})
	f.want("typing", `key "a"`, `change "a"`)
	f.do(map[string]any{"op": "key", "key": "escape"})
	f.want("Escape")
}

// softKey is the key down Chrome sends on Android before a software keyboard's edit.
func (f *fieldTest) softKey() {
	f.el.Call("dispatchEvent", js.Global().Get("KeyboardEvent").New("keydown", map[string]any{"key": "Unidentified", "keyCode": 229, "bubbles": true, "cancelable": true}))
}

// A software keyboard's keydowns name no key, so its edits are the keys.
func TestFieldReportsSoftwareKeys(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) { hearKeys(f, in) })
	f.softKey()
	f.do(map[string]any{"op": "commit", "text": "a"})
	f.want("a letter", `key "a"`, `change "a"`)
	f.softKey()
	// Chromium says beforeinput only for the user's edits, not for a command's.
	f.el.Call("dispatchEvent", js.Global().Get("InputEvent").New("beforeinput", map[string]any{"inputType": "deleteContentBackward", "bubbles": true}))
	js.Global().Get("document").Call("execCommand", "delete", false, nil)
	f.want("a deletion", `key "Backspace"`, `change ""`)
	f.softKey()
	f.do(map[string]any{"op": "compose", "text": "h"})
	f.want("a word's first letter", `key "h"`, `change "h"`)
	f.softKey()
	f.do(map[string]any{"op": "compose", "text": "hi"})
	f.want("its second", `key "i"`, `change "hi"`)
	f.softKey()
	f.do(map[string]any{"op": "compose", "text": "h"})
	f.want("its deletion", `key "Backspace"`, `change "h"`)
	f.do(map[string]any{"op": "commit", "text": "h"})
	f.want("the word's end")
}

// Undo takes back the text an app set while the user types, then what was typed before it.
func TestFieldValueKeepsUndo(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprint("multiline=", multiline), func(t *testing.T) {
			f := openField(t, func(cx *core.Scope, f *fieldTest, in *core.Input) {
				v := core.NewSignal(cx, "")
				in.Value, in.Multiline = v.Get, multiline
				in.OnChange = func(s string) {
					f.add("%s", s)
					if s == "a->" {
						s = "a→ "
					}
					v.Set(s)
				}
			})
			f.do(map[string]any{"op": "type", "text": "a->"})
			f.want("typing", "a", "a-", "a->")
			if got := f.selection(); f.value() != "a→ " || got != [2]int{3, 3} {
				t.Fatalf("the app's text left %q with the caret at %v, want %q at 3", f.value(), got, "a→ ")
			}
			f.do(map[string]any{"op": "type", "text": "b"})
			f.want("typing on", "a→ b")
			// Browsers group what is typed in steps of their own, so undo runs until the app's text is gone.
			for range 5 {
				js.Global().Get("document").Call("execCommand", "undo", false, nil)
				if log := f.heard(); slices.Contains(log, "a->") {
					return
				}
			}
			t.Errorf("undo does not bring back what was typed before the app's text; it left %q", f.value())
		})
	}
}

// paste dispatches a paste of text to the field and reports whether the browser would insert it.
func (f *fieldTest) paste(text string) bool {
	g := js.Global()
	data := g.Get("DataTransfer").New()
	data.Call("setData", "text/plain", text)
	e := g.Get("ClipboardEvent").New("paste", map[string]any{"clipboardData": data, "bubbles": true, "cancelable": true})
	return f.el.Call("dispatchEvent", e).Bool()
}

// A read-only field takes no text, so it reports no keys and no pastes.
func TestReadonlyFieldReportsNoInput(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
		in.DefaultValue, in.Readonly = "hello", true
		in.OnSubmit = func(string) { f.add("submit") }
		hearKeys(f, in)
	})
	f.do(map[string]any{"op": "type", "text": "x"})
	f.do(map[string]any{"op": "key", "key": "backspace"})
	f.do(map[string]any{"op": "key", "key": "escape"})
	f.want("typing")
	f.paste("clip")
	f.want("pasting")
}

// PasteReport keeps a paste's text out whether or not the app listens to OnPaste.
func TestFieldPasteReportKeepsTextOut(t *testing.T) {
	for _, listens := range []bool{true, false} {
		t.Run(fmt.Sprint(listens), func(t *testing.T) {
			f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
				in.PasteBehavior = core.PasteReport
				if listens {
					hearKeys(f, in)
				}
			})
			if f.paste("clip") {
				t.Error("the browser inserts the text")
			}
			if listens {
				f.want("pasting", `paste "clip"`)
			}
		})
	}
}

// Safari sends the Return that commits a composition after its end, with isComposing false and keyCode 229: it is the input method's, not a shortcut or a submit.
func TestCommittingReturnIsNoShortcut(t *testing.T) {
	f := openField(t, func(cx *core.Scope, f *fieldTest, in *core.Input) {
		in.OnSubmit = func(string) { f.add("submit") }
		cx.OnKeyWith("enter", core.KeyOptions{When: core.KeyAlways}, func() { f.add("binding") })
	})
	down := func(code int) {
		f.el.Call("dispatchEvent", js.Global().Get("KeyboardEvent").New("keydown", map[string]any{"key": "Enter", "code": "Enter", "keyCode": code, "bubbles": true, "cancelable": true}))
	}
	down(229)
	f.want("the committing Return")
	down(13)
	f.want("the next Return", "binding")
}

// A focused field that turns multi-line and back keeps the focus and the selection, which the app does not hear.
func TestFieldLineModeKeepsTheFocus(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
		in.DefaultValue = "hello world"
		in.OnFocus = func() { f.add("focus") }
		in.OnBlur = func() { f.add("blur") }
		hearSelection(f, in)
	})
	f.el.Call("setSelectionRange", 2, 5)
	f.heard()
	for _, on := range []bool{true, false} {
		v := f.s.fieldOf(f.el)
		c := *v.input.config
		c.Multiline = on
		f.s.setInput(v, &c)
		f.want("switching")
		doc := js.Global().Get("document")
		f.el = v.inner
		if (f.el.Get("localName").String() == "textarea") != on {
			t.Fatalf("multiline %v shows a %s", on, f.el.Get("localName"))
		}
		if !f.el.Equal(doc.Get("activeElement")) || f.selection() != [2]int{2, 5} {
			t.Errorf("multiline %v left the focus %v with the selection %v, want the field at 2-5", on, doc.Get("activeElement").Get("localName"), f.selection())
		}
	}
}

// OnCaretMove gives the caret where the browser draws it, whatever follows it in the field.
func TestFieldCaretFrame(t *testing.T) {
	for _, c := range []struct {
		name  string
		at    int
		build func(in *core.Input)
	}{
		{"start", 6, func(in *core.Input) { in.DefaultValue = "hello world" }},
		{"center", 6, func(in *core.Input) { in.DefaultValue = "hello world"; in.Style.TextAlign = core.TextAlignCenter }},
		{"end", 6, func(in *core.Input) { in.DefaultValue = "hello world"; in.Style.TextAlign = core.TextAlignEnd }},
		{"hebrew", 1, func(in *core.Input) { in.DefaultValue = "שלום עולם" }},
		{"wrapped word", 34, func(in *core.Input) {
			in.DefaultValue, in.Multiline = "The quick brown fox jumps over a incomprehensibilities", true
			in.Style.Height = core.Pt(80)
		}},
		{"empty line", 2, func(in *core.Input) {
			in.DefaultValue, in.Multiline = "a\n\nb", true
			in.Style.Height = core.Pt(80)
		}},
		{"line's end", 1, func(in *core.Input) {
			in.DefaultValue, in.Multiline = "a\nb", true
			in.Style.Height = core.Pt(80)
		}},
		{"last line", 2, func(in *core.Input) {
			in.DefaultValue, in.Multiline = "a\n", true
			in.Style.Height = core.Pt(80)
		}},
		{"tall", 2, func(in *core.Input) { in.DefaultValue = "hello"; in.Style.Height = core.Pt(80) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var got core.Bounds
			f := openField(t, func(_ *core.Scope, _ *fieldTest, in *core.Input) {
				c.build(in)
				in.OnCaretMove = func(e core.CaretEvent) { mu.Lock(); got = e.Frame; mu.Unlock() }
			})
			f.el.Call("setSelectionRange", c.at, c.at)
			f.heard()
			mu.Lock()
			defer mu.Unlock()
			x, y := f.drawnCaret(c.at)
			if math.Abs(float64(got.Origin.X)-x) > 2 || math.Abs(float64(got.Origin.Y)-y) > 2 {
				t.Errorf("reported %+v, the browser draws it at %.1f, %.1f", got, x, y)
			}
		})
	}
}

// drawnCaret is where the field's caret at offset at belongs: its text laid out in page elements with the caret's neighbor measured on its own.
func (f *fieldTest) drawnCaret(at int) (x, y float64) {
	doc := js.Global().Get("document")
	cs := js.Global().Call("getComputedStyle", f.el)
	m := doc.Call("createElement", "div")
	st := m.Get("style")
	for _, p := range []string{"font", "letter-spacing", "line-height", "padding", "width", "direction", "text-align", "box-sizing"} {
		st.Call("setProperty", p, cs.Call("getPropertyValue", p))
	}
	st.Set("cssText", st.Get("cssText").String()+";position:absolute;left:0;top:0;white-space:pre-wrap;overflow-wrap:break-word")
	units := utf16.Encode([]rune(f.value()))
	if at < len(units) && units[at] != '\n' {
		m.Set("textContent", f.value())
	} else {
		m.Set("textContent", string(utf16.Decode(units[:at]))+"|"+string(utf16.Decode(units[at:])))
	}
	doc.Get("body").Call("appendChild", m)
	defer m.Call("remove")
	r := doc.Call("createRange")
	r.Call("setStart", m.Get("firstChild"), at)
	r.Call("setEnd", m.Get("firstChild"), at+1)
	b, o := r.Call("getBoundingClientRect"), m.Call("getBoundingClientRect")
	x = b.Get("left").Float()
	if at < len(units) && units[at] >= 0x590 && units[at] < 0x700 {
		x = b.Get("right").Float() // the caret before a right-to-left character is on its right
	}
	y = b.Get("top").Float() - o.Get("top").Float()
	if f.el.Get("localName").String() == "input" {
		y += (f.el.Get("offsetHeight").Float() - m.Get("offsetHeight").Float()) / 2
	}
	return x - o.Get("left").Float(), y
}

// OnTextSelection's Text is what a copy gives: attachments as their Content, texts on a row joined by a tab and others by a line break.
func TestTextSelectionIsTheCopiedText(t *testing.T) {
	g := js.Global()
	doc := g.Get("document")
	if !doc.Truthy() || g.Get("nsgoTest").Type() != js.TypeFunction {
		t.Skip("requires the browser test host: run with nsgo test -target web")
	}
	for _, c := range []struct {
		name, want string
		children   []core.Node
	}{
		{"attachment", "E mc² m", []core.Node{core.Text{Spans: []core.Span{{Content: "E "},
			{Content: "mc²", Attachment: core.View{Style: core.Style{Width: core.Pt(20), Height: core.Pt(10)}}}, {Content: " m"}}}}},
		{"row", "left\tright", []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 20},
			Children: []core.Node{core.Text{Content: "left"}, core.Text{Content: "right"}}}}},
		{"lines", "above\nbelow", []core.Node{core.Text{Content: "above"}, core.Text{Content: "below"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mount := doc.Call("createElement", "div")
			mount.Set("id", "nsgo-selection-test")
			setStyle(mount, map[string]string{"width": "320px", "height": "240px"})
			doc.Get("body").Call("prepend", mount)
			heard := make(chan string, 16)
			s := open(func(*core.Scope) core.Node {
				return core.View{TestID: "area", Selectable: true, OnTextSelection: func(e core.TextSelection) { heard <- e.Text }, Children: c.children}
			}, Options{Mount: "#nsgo-selection-test"}, nil)
			defer func() { s.engine.Close(); mount.Call("remove") }()
			time.Sleep(300 * time.Millisecond)
			sel := g.Call("getSelection")
			sel.Call("selectAllChildren", mount.Call("querySelector", `[data-testid="area"]`))
			defer sel.Call("removeAllRanges")
			select {
			case got := <-heard:
				if got != c.want {
					t.Errorf("OnTextSelection reported %q, want %q", got, c.want)
				}
			case <-time.After(3 * time.Second):
				t.Error("OnTextSelection reported nothing")
			}
		})
	}
}

// A field that turns read-only while an input method composes ends the composition, keeping its text, which the browser does not say.
func TestReadonlyEndsTheComposition(t *testing.T) {
	f := openField(t, func(_ *core.Scope, f *fieldTest, in *core.Input) {
		in.OnChange = func(s string) { f.add("change %q", s) }
		in.OnCompositionChange = func(c core.Composition) { f.add("composing %v %q", c.Composing, c.Text) }
	})
	f.do(map[string]any{"op": "compose", "text": "ni"})
	f.heard()
	v := f.s.fieldOf(f.el)
	c := *v.input.config
	c.Readonly = true
	f.s.setInput(v, &c)
	f.want("turning read-only", `composing false ""`)
	if f.value() != "ni" {
		t.Errorf("the field holds %q, want ni", f.value())
	}
}

// Cancelling a composition in a field whose app rewrites its value in OnChange
// drops the composed letters instead of applying the rewritten value, while
// committing unchanged applies the rewritten value and an external value set
// mid-composition still wins on cancel (#7065).
func TestCancelledCompositionInRewritingField(t *testing.T) {
	var (
		value *core.Signal[string]
		post  func(func())
	)
	f := openField(t, func(cx *core.Scope, f *fieldTest, in *core.Input) {
		v := core.NewSignal(cx, "")
		value, post = v, cx.Post
		in.Value = v.Get
		in.OnChange = func(s string) {
			f.add("change %q", s)
			v.Set(strings.ToUpper(s))
		}
		in.OnCompositionChange = func(c core.Composition) {
			if !c.Composing {
				f.add("end")
			}
		}
	})
	f.do(map[string]any{"op": "type", "text": "ab"})
	f.heard()
	if got := f.value(); got != "AB" {
		t.Fatalf("after typing ab, field holds %q, want AB", got)
	}
	f.do(map[string]any{"op": "compose", "text": "n"})
	f.heard()
	f.do(map[string]any{"op": "compose", "text": "ni"})
	f.heard()
	f.do(map[string]any{"op": "compose", "text": ""})
	f.heard()
	if got := f.value(); got != "AB" {
		t.Errorf("after cancelling composition, field holds %q, want AB", got)
	}
	f.do(map[string]any{"op": "type", "text": "c"})
	f.heard()
	if got := f.value(); got != "ABC" {
		t.Errorf("after typing c, field holds %q, want ABC", got)
	}

	// Committing the composed text unchanged applies the app's rewritten value.
	f.do(map[string]any{"op": "compose", "text": "de"})
	f.heard()
	f.do(map[string]any{"op": "commit", "text": "de"})
	f.heard()
	if got := f.value(); got != "ABCDE" {
		t.Errorf("after committing composed text unchanged, field holds %q, want ABCDE", got)
	}

	// Committing converted text keeps it without re-inserting cancelled letters.
	f.do(map[string]any{"op": "compose", "text": "ni"})
	f.heard()
	f.do(map[string]any{"op": "commit", "text": "你"})
	f.heard()
	if got := f.value(); got != "ABCDE你" {
		t.Errorf("after committing converted text, field holds %q, want ABCDE你", got)
	}

	// Setting Value externally mid-composition still overrides the field on cancel.
	f.do(map[string]any{"op": "compose", "text": "fg"})
	f.heard()
	post(func() { value.Set("RESET") })
	f.heard()
	f.do(map[string]any{"op": "compose", "text": ""})
	f.heard()
	if got := f.value(); got != "RESET" {
		t.Errorf("after external value override and cancel, field holds %q, want RESET", got)
	}
}
