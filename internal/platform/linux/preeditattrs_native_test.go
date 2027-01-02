//go:build linux && !android

package linux

import (
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scriptedPreedit has every input method context of GTK's editors, a GtkIMMulticontext, compose what the returned function is given until the test ends, by its class's get_preedit_string; attrs makes the attributes of each answer.
func scriptedPreedit(t *testing.T, w *window) func(text string, cursor int32, attrs func() uintptr) {
	var newContext func() uintptr
	var strdup func(string) uintptr
	purego.RegisterLibFunc(&newContext, gtkLib, "gtk_im_multicontext_new")
	purego.RegisterLibFunc(&strdup, glibLib, "g_strdup")
	var text string
	var cursor int32
	attrs := pangoAttrListNew // GTK may ask before the test scripts an answer, as 4.24 does
	answer := purego.NewCallback(func(_ uintptr, str, list *uintptr, at *int32) uintptr {
		if str != nil {
			*str = strdup(text)
		}
		if list != nil {
			*list = attrs()
		}
		if at != nil {
			*at = cursor
		}
		return 0
	})
	// GtkIMContextClass: GObjectClass's 17 words, six signals' and set_client_widget before it.
	const slot = (17 + 6 + 1) * 8
	var method *uintptr
	var original uintptr
	w.onLoop(t, func() {
		im := newContext()
		class := *(*uintptr)(cPointer(im))
		method = (*uintptr)(unsafe.Add(cPointer(class), slot))
		original, *method = *method, answer
		gObjectUnref(im)
	})
	t.Cleanup(func() { w.onLoop(t, func() { *method = original }) })
	return func(s string, at int32, list func() uintptr) { text, cursor, attrs = s, at, list }
}

// TestPreeditReportsTheCaretAndClauses has GTK's own preedit path report what an input method answers, in both editors: the caret in characters becomes UTF-16 units, Pango's attributes clauses, and a caret that moves alone is reported too.
func TestPreeditReportsTheCaretAndClauses(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var underlineColor, background func(r, g, b uint16) uintptr
	var backgroundAlpha func(uint16) uintptr
	purego.RegisterLibFunc(&underlineColor, pangoLib, "pango_attr_underline_color_new")
	purego.RegisterLibFunc(&background, pangoLib, "pango_attr_background_new")
	purego.RegisterLibFunc(&backgroundAlpha, pangoLib, "pango_attr_background_alpha_new")
	on := func(attr uintptr, start, end uint32) uintptr {
		setAttributeRange(attr, start, end)
		return attr
	}
	const text = "日😀本" // 3, 4 and 3 bytes; 1, 2 and 1 UTF-16 units
	converting := func() uintptr {
		list := pangoAttrListNew()
		for _, a := range []uintptr{
			pangoAttrUnderlineNew(1), // over everything, to G_MAXUINT
			on(background(0xc8c8, 0xc8c8, 0xf0f0), 3, 7),
			on(backgroundAlpha(0x8080), 3, 7),
			on(pangoAttrForegroundNew(0x1111, 0x2222, 0x3333), 3, 7),
			on(pangoAttrWeightNew(700), 3, 7),
			on(underlineColor(0xffff, 0, 0), 7, 10),
		} {
			pangoAttrListInsert(list, a)
		}
		return list
	}
	bare := pangoAttrListNew
	steps := []struct {
		text   string
		cursor int32
		attrs  func() uintptr
		want   core.Composition
	}{
		{text, 2, converting, core.Composition{Composing: true, Text: text, HasSelection: true, Selection: core.TextRange{Start: 3, End: 3}, Clauses: []core.CompositionClause{
			{Range: core.TextRange{Start: 0, End: 1}},
			{Range: core.TextRange{Start: 1, End: 3}, Thick: true, Color: 0x112233ff, Background: 0xc8c8f080},
			{Range: core.TextRange{Start: 3, End: 4}, LineColor: 0xff0000ff},
		}}},
		{text, 1, bare, core.Composition{Composing: true, Text: text, HasSelection: true, Selection: core.TextRange{Start: 1, End: 1}}},
		{text, 0, bare, core.Composition{Composing: true, Text: text, HasSelection: true}},
	}
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			comps := make(chan core.Composition, 16)
			title := fmt.Sprintf("nsgo-preedit-detail-%t", multiline)
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				cx.SetTitle(title)
				return core.Input{Multiline: multiline, OnCompositionChange: func(c core.Composition) { comps <- c },
					Style: core.Style{Width: driver.Pt(200), Height: driver.Pt(40)}}
			}, Options{Title: title, Width: 240, Height: 80})
			waitForTitle(t, w, title)
			compose := scriptedPreedit(t, w)
			var editor uintptr
			for deadline := time.Now().Add(10 * time.Second); editor == 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the field never mounted")
				}
				w.onLoop(t, func() {
					for _, v := range w.entries {
						if v.kind != driver.KindInput {
							continue
						}
						w.focusEntry(v)
						if editor = v.textView; editor == 0 {
							editor = gtkEditableGetDelegate(v.entry)
						}
						return
					}
				})
			}
			next := func(step string, want core.Composition) {
				t.Helper()
				select {
				case got := <-comps:
					if !reflect.DeepEqual(got, want) {
						t.Errorf("%s: %+v, want %+v", step, got, want)
					}
				case <-time.After(10 * time.Second):
					t.Fatalf("%s: no composition reported", step)
				}
			}
			for i, s := range steps {
				w.onLoop(t, func() {
					im := inputMethodOf(editor)
					if im == 0 {
						t.Error("no input method context")
						return
					}
					compose(s.text, s.cursor, s.attrs)
					gSignalEmitByName(im, cstr("preedit-changed"), cstr(""))
				})
				next(fmt.Sprintf("step %d", i), s.want)
			}
			// A signal the context does not back up reports the text alone.
			w.onLoop(t, func() {
				compose(text, 1, converting)
				gSignalEmitByName(editor, cstr("preedit-changed"), cstr("ni"))
			})
			next("another text", core.Composition{Composing: true, Text: "ni"})
		})
	}
}
