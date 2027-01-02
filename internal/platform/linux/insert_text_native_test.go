//go:build linux && !android

package linux

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputInsertTextAndNativeUndo exercises Ref.InsertText (ItemInsertText)
// end to end on a real GTK 4 window for controlled and uncontrolled single-line
// (GtkEntry) and multiline (GtkTextView / GtkTextBuffer) inputs, verifying
// intercepted paste, collapsed caret emoji insertion, single-line/max-length/
// read-only/disabled rules, unfocused edits, controlled rewrite resync, and
// native GTK undo.
func TestInputInsertTextAndNativeUndo(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	const title = "nsgo-linux-insert-text"
	var (
		mu                                                  sync.Mutex
		ctrlChanges, unctrlChanges, multiChanges, roChanges []string
		ctrlPastes, unctrlPastes, multiPastes               int
		ctrlKeys, unctrlKeys, multiKeys                     int
		ctrlSel, unctrlSel, multiSel                        core.TextRange
		declinePaste                                        bool
		ctrlRef, unctrlRef, multiRef, maxRef, roRef, disRef core.Ref
		rewriteRef                                          core.Ref
		ctrlVal, rewriteVal                                 *core.Signal[string]
		scope                                               *core.Scope
	)

	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		ctrlVal = core.NewSignal(cx, "Hello world")
		rewriteVal = core.NewSignal(cx, "Hello world")
		cx.Effect(func() {
			cx.SetTitle(fmt.Sprintf("%s|%s|%s", title, ctrlVal.Get(), rewriteVal.Get()))
		})
		return core.View{
			Style: core.Style{
				Width: driver.Pt(360), Height: driver.Pt(360), Padding: driver.All(8), Gap: 6,
				Background: driver.RGB(0xffffff),
			},
			Children: []core.Node{
				core.Input{
					TestID:        "ctrl",
					Ref:           &ctrlRef,
					Value:         ctrlVal.Get,
					PasteBehavior: core.PasteReport,
					OnChange: func(s string) {
						mu.Lock()
						ctrlChanges = append(ctrlChanges, s)
						mu.Unlock()
						ctrlVal.Set(s)
					},
					OnSelectionChange: func(r core.TextRange) {
						mu.Lock()
						ctrlSel = r
						mu.Unlock()
					},
					OnKeyPress: func(string) {
						mu.Lock()
						ctrlKeys++
						mu.Unlock()
					},
					OnPaste: func(p core.PasteEvent) {
						mu.Lock()
						ctrlPastes++
						decline := declinePaste
						mu.Unlock()
						if !decline {
							ctrlRef.InsertText(strings.TrimSpace(p.Text))
						}
					},
					Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
				core.Input{
					TestID:        "unctrl",
					Ref:           &unctrlRef,
					DefaultValue:  "Hello world",
					PasteBehavior: core.PasteReport,
					OnChange: func(s string) {
						mu.Lock()
						unctrlChanges = append(unctrlChanges, s)
						mu.Unlock()
					},
					OnSelectionChange: func(r core.TextRange) {
						mu.Lock()
						unctrlSel = r
						mu.Unlock()
					},
					OnKeyPress: func(string) {
						mu.Lock()
						unctrlKeys++
						mu.Unlock()
					},
					OnPaste: func(p core.PasteEvent) {
						mu.Lock()
						unctrlPastes++
						decline := declinePaste
						mu.Unlock()
						if !decline {
							unctrlRef.InsertText(strings.TrimSpace(p.Text))
						}
					},
					Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
				core.Input{
					TestID:        "multi",
					Ref:           &multiRef,
					DefaultValue:  "Hello world",
					Multiline:     true,
					PasteBehavior: core.PasteReport,
					OnChange: func(s string) {
						mu.Lock()
						multiChanges = append(multiChanges, s)
						mu.Unlock()
					},
					OnSelectionChange: func(r core.TextRange) {
						mu.Lock()
						multiSel = r
						mu.Unlock()
					},
					OnKeyPress: func(string) {
						mu.Lock()
						multiKeys++
						mu.Unlock()
					},
					OnPaste: func(p core.PasteEvent) {
						mu.Lock()
						multiPastes++
						mu.Unlock()
						multiRef.InsertText(strings.TrimSpace(p.Text))
					},
					Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(64), FontSize: 14},
				},
				core.Input{
					TestID:       "max",
					Ref:          &maxRef,
					DefaultValue: "ab",
					MaxLength:    5,
					Style:        core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
				core.Input{
					TestID:       "ro",
					Ref:          &roRef,
					DefaultValue: "locked",
					Readonly:     true,
					OnChange: func(s string) {
						mu.Lock()
						roChanges = append(roChanges, s)
						mu.Unlock()
					},
					Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
				core.Input{
					TestID:       "dis",
					Ref:          &disRef,
					DefaultValue: "disabled",
					Disabled:     func() bool { return true },
					OnChange: func(s string) {
						mu.Lock()
						roChanges = append(roChanges, s)
						mu.Unlock()
					},
					Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
				core.Input{
					TestID:   "rewrite",
					Ref:      &rewriteRef,
					Value:    rewriteVal.Get,
					OnChange: func(s string) { rewriteVal.Set(strings.ToUpper(s)) },
					Style:    core.Style{Width: driver.Pt(320), Height: driver.Pt(28), FontSize: 14},
				},
			},
		}
	}, Options{Title: title, Width: 360, Height: 360})

	waitForTitle(t, w, title+"|Hello world|Hello world")

	findField := func(id string) *view {
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == id && v.entry != 0 {
				return v
			}
		}
		return nil
	}

	waitCond := func(desc string, cond func() bool, dump ...func() string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		if len(dump) > 0 && dump[0] != nil {
			t.Fatalf("timed out waiting for %s: %s", desc, dump[0]())
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	// flushEngine drains pending GTK tasks/batches and waits for the engine
	// goroutine to process every event dispatched up to this point.
	flushEngine := func() {
		t.Helper()
		w.onLoop(t, func() {})
		w.engine.Sync()
	}

	dumpField := func(id string, changes *[]string, sel *core.TextRange) func() string {
		return func() string {
			mu.Lock()
			gotChanges := slices.Clone(*changes)
			gotSel := *sel
			mu.Unlock()
			var state string
			w.onLoop(t, func() {
				v := findField(id)
				if v == nil {
					state = fmt.Sprintf("<%s editor not found>", id)
					return
				}
				s, e := w.selection(v)
				state = fmt.Sprintf("text=%q sel=%d..%d known=%q count=%d acting=%v changed=%v deleting=%v replacing=%v",
					w.editorText(v), s, e, v.fs.Known(), v.fs.Count, v.acting, v.changed, v.deleting, v.replacing)
			})
			return fmt.Sprintf("changes=%q onSel=%+v %s", gotChanges, gotSel, state)
		}
	}

	// Wait until editors are mounted.
	waitCond("editors mounted", func() bool {
		var ok bool
		w.onLoop(t, func() {
			ok = findField("ctrl") != nil && findField("unctrl") != nil && findField("multi") != nil &&
				findField("max") != nil && findField("ro") != nil && findField("dis") != nil && findField("rewrite") != nil
		})
		return ok
	})

	// 1. Controlled single-line: intercepted paste replaces "world" with "Ada",
	// fires one OnChange and no second paste or key press.
	w.onLoop(t, func() {
		v := findField("ctrl")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 6, End: 11})
		w.engine.Dispatch(driver.Event{
			Kind: driver.EventPaste,
			ID:   v.id,
			Data: &driver.PasteEvent{Text: " Ada "},
		})
	})
	waitForTitle(t, w, title+"|Hello Ada|Hello world")
	flushEngine()
	w.onLoop(t, func() {
		v := findField("ctrl")
		if got := w.editorText(v); got != "Hello Ada" {
			t.Fatalf("ctrl text = %q, want %q", got, "Hello Ada")
		}
		s, e := w.selection(v)
		if s != 9 || e != 9 {
			t.Fatalf("ctrl sel = %d..%d, want 9..9", s, e)
		}
		mu.Lock()
		changes := slices.Clone(ctrlChanges)
		pastes, keys, sel := ctrlPastes, ctrlKeys, ctrlSel
		mu.Unlock()
		if !slices.Equal(changes, []string{"Hello Ada"}) || pastes != 1 || keys != 0 || sel != (core.TextRange{Start: 9, End: 9}) {
			t.Fatalf("ctrl after paste: changes=%v pastes=%d keys=%d sel=%+v", changes, pastes, keys, sel)
		}
	})

	// 2. Declining the paste leaves text and selection intact.
	mu.Lock()
	declinePaste = true
	ctrlPastes = 0
	mu.Unlock()
	w.onLoop(t, func() {
		v := findField("ctrl")
		w.selectRange(v, driver.TextRange{Start: 6, End: 9})
		w.engine.Dispatch(driver.Event{
			Kind: driver.EventPaste,
			ID:   v.id,
			Data: &driver.PasteEvent{Text: " Bob "},
		})
	})
	waitCond("declined paste reported", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return ctrlPastes == 1
	}, func() string {
		mu.Lock()
		pastes := ctrlPastes
		mu.Unlock()
		return fmt.Sprintf("ctrlPastes=%d %s", pastes, dumpField("ctrl", &ctrlChanges, &ctrlSel)())
	})
	flushEngine()
	w.onLoop(t, func() {
		v := findField("ctrl")
		if got := w.editorText(v); got != "Hello Ada" {
			t.Fatalf("declined paste changed text to %q", got)
		}
		if s, e := w.selection(v); s != 6 || e != 9 {
			t.Fatalf("declined paste changed sel to %d..%d, want 6..9", s, e)
		}
	})
	mu.Lock()
	declinePaste = false
	mu.Unlock()

	// 3. Multiline (GtkTextView / GtkTextBuffer): intercepted paste, newline
	// preservation, collapsed caret emoji insertion, and 1-step native undo.
	w.onLoop(t, func() {
		v := findField("multi")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 6, End: 11})
		w.engine.Dispatch(driver.Event{
			Kind: driver.EventPaste,
			ID:   v.id,
			Data: &driver.PasteEvent{Text: " Ada\nLovelace "},
		})
	})
	waitCond("multi paste applied", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(multiChanges, []string{"Hello Ada\nLovelace"})
	}, dumpField("multi", &multiChanges, &multiSel))
	flushEngine()
	w.onLoop(t, func() {
		v := findField("multi")
		want := "Hello Ada\nLovelace"
		if got := w.editorText(v); got != want {
			t.Fatalf("multi text = %q, want %q", got, want)
		}
		wantCaret := driver.UTF16Len(want)
		s, e := w.selection(v)
		if unitsOf(want, s) != wantCaret || unitsOf(want, e) != wantCaret {
			t.Fatalf("multi sel = %d..%d, want UTF-16 %d", s, e, wantCaret)
		}
		mu.Lock()
		pastes, keys, sel := multiPastes, multiKeys, multiSel
		mu.Unlock()
		if pastes != 1 || keys != 0 || sel != (core.TextRange{Start: wantCaret, End: wantCaret}) {
			t.Fatalf("multi after paste: pastes=%d keys=%d sel=%+v", pastes, keys, sel)
		}
		// One native GtkTextBuffer undo restores "Hello world" in one step.
		if gtkTextBufferGetCanUndo(v.buffer) == 0 {
			t.Fatal("GtkTextBuffer cannot undo InsertText edit")
		}
		gtkTextBufferUndo(v.buffer)
		if got := w.editorText(v); got != "Hello world" {
			t.Fatalf("multi after 1st undo = %q, want %q", got, "Hello world")
		}
	})
	// Drain async OnChange/OnSelectionChange events dispatched by the native
	// undo above before resetting multiChanges and setting up the next edit.
	flushEngine()

	// Multiline collapsed caret insertion with emoji + 1-step native undo.
	w.onLoop(t, func() {
		v := findField("multi")
		w.setText(v, "Hi 👋 world")
		// "Hi 👋" is 5 UTF-16 units (4 runes).
		w.selectRange(v, driver.TextRange{Start: 5, End: 5})
	})
	mu.Lock()
	multiChanges = nil
	mu.Unlock()
	scope.Post(func() { multiRef.InsertText(" 🎉") })
	waitCond("multi emoji insert", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(multiChanges, []string{"Hi 👋 🎉 world"})
	}, dumpField("multi", &multiChanges, &multiSel))
	flushEngine()
	w.onLoop(t, func() {
		v := findField("multi")
		want := "Hi 👋 🎉 world"
		wantCaret := driver.UTF16Len("Hi 👋 🎉")
		s, e := w.selection(v)
		if unitsOf(want, s) != wantCaret || unitsOf(want, e) != wantCaret {
			t.Fatalf("multi emoji sel = %d..%d (utf16 %d..%d), want %d", s, e, unitsOf(want, s), unitsOf(want, e), wantCaret)
		}
		gtkTextBufferUndo(v.buffer)
		if got := w.editorText(v); got != "Hi 👋 world" {
			t.Fatalf("multi emoji after 1st undo = %q, want %q", got, "Hi 👋 world")
		}
	})
	flushEngine()

	// 4. Uncontrolled single-line (GtkEntry): collapsed caret insertion with
	// emoji & flattened newlines (1-step text.undo), empty insert at collapsed
	// caret (no-op), and selection deletion (1-step text.undo).
	w.onLoop(t, func() {
		v := findField("unctrl")
		w.focusEntry(v)
		w.setText(v, "Hi 👋 world")
		w.selectRange(v, driver.TextRange{Start: 5, End: 5})
	})
	flushEngine()
	mu.Lock()
	unctrlChanges = nil
	mu.Unlock()
	scope.Post(func() { unctrlRef.InsertText(" 🎉\nline2\r\n3") })
	wantFlat := "Hi 👋 🎉 line2 3 world"
	waitCond("unctrl emoji + newline flattened", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(unctrlChanges, []string{wantFlat})
	}, dumpField("unctrl", &unctrlChanges, &unctrlSel))
	flushEngine()
	w.onLoop(t, func() {
		v := findField("unctrl")
		wantCaret := driver.UTF16Len("Hi 👋 🎉 line2 3")
		s, e := w.selection(v)
		if unitsOf(wantFlat, s) != wantCaret || unitsOf(wantFlat, e) != wantCaret {
			t.Fatalf("unctrl sel = %d..%d (utf16 %d..%d), want %d", s, e, unitsOf(wantFlat, s), unitsOf(wantFlat, e), wantCaret)
		}
		mu.Lock()
		gotUnctrlSel := unctrlSel
		mu.Unlock()
		if gotUnctrlSel != (core.TextRange{Start: wantCaret, End: wantCaret}) {
			t.Fatalf("unctrl OnSelectionChange = %+v, want {%d %d}", gotUnctrlSel, wantCaret, wantCaret)
		}
		if delegate := gtkEditableGetDelegate(v.entry); delegate != 0 {
			gtkWidgetActivateAction(delegate, cstr("text.undo"), 0)
			if got := w.editorText(v); got != "Hi 👋 world" {
				t.Fatalf("unctrl collapsed insert after 1st text.undo = %q, want %q", got, "Hi 👋 world")
			}
		}

		// Empty insert: no-op at collapsed caret; deletes selection with 1-step undo.
		w.setText(v, "Hello world")
		w.selectRange(v, driver.TextRange{Start: 5, End: 5})
		before := v.fs.Count
		w.insertText(v, "")
		if w.editorText(v) != "Hello world" || v.fs.Count != before {
			t.Fatalf("collapsed empty insert changed text=%q count=%d", w.editorText(v), v.fs.Count)
		}
		w.selectRange(v, driver.TextRange{Start: 5, End: 11})
		w.insertText(v, "")
		if got := w.editorText(v); got != "Hello" || v.fs.Count != before+1 {
			t.Fatalf("selection delete gave text=%q count=%d", got, v.fs.Count)
		}
		if delegate := gtkEditableGetDelegate(v.entry); delegate != 0 {
			gtkWidgetActivateAction(delegate, cstr("text.undo"), 0)
			if got := w.editorText(v); got != "Hello world" {
				t.Fatalf("unctrl delete after 1st text.undo = %q, want %q", got, "Hello world")
			}
		}
	})

	// 5. MaxLength (including surrogate boundary), Readonly, Disabled, and Unfocused edits.
	scope.Post(func() {
		maxRef.SetSelection(2, 2)
		maxRef.InsertText("12😀") // 2 existing + 3 room -> "12" fits, "😀" does not -> "ab12"
		roRef.SetSelection(0, 6)
		roRef.InsertText("nope")
		disRef.SetSelection(0, 8)
		disRef.InsertText("nope")
	})
	waitCond("unfocused max insert applied", func() bool {
		var got string
		w.onLoop(t, func() {
			if v := findField("max"); v != nil {
				got = w.editorText(v)
			}
		})
		return got == "ab12"
	}, func() string {
		var text string
		w.onLoop(t, func() {
			if v := findField("max"); v != nil {
				text = w.editorText(v)
			} else {
				text = "<max editor not found>"
			}
		})
		return fmt.Sprintf("maxText=%q", text)
	})
	flushEngine()
	w.onLoop(t, func() {
		maxV := findField("max")
		if s, e := w.selection(maxV); s != 4 || e != 4 {
			t.Fatalf("max sel = %d..%d, want 4..4", s, e)
		}
		if got := w.editorText(findField("ro")); got != "locked" {
			t.Fatalf("readonly text = %q, want %q", got, "locked")
		}
		if got := w.editorText(findField("dis")); got != "disabled" {
			t.Fatalf("disabled text = %q, want %q", got, "disabled")
		}
		mu.Lock()
		nRo := len(roChanges)
		mu.Unlock()
		if nRo != 0 {
			t.Fatalf("readonly/disabled changes = %d, want 0", nRo)
		}
	})

	// 6. Controlled input rewriting OnChange resyncs to upper-case value.
	scope.Post(func() {
		rewriteRef.SetSelection(6, 11)
		rewriteRef.InsertText("Ada")
	})
	waitForTitle(t, w, title+"|Hello Ada|HELLO ADA")
	w.onLoop(t, func() {
		if got := w.editorText(findField("rewrite")); got != "HELLO ADA" {
			t.Fatalf("rewrite editor text = %q, want %q", got, "HELLO ADA")
		}
	})
}

// TestInputInsertTextSingleEventSet verifies that window.insertText emits
// exactly one EventChangeText and one EventSelectionChange and zero
// EventKeyPress, EventPaste, or EventCompositionChange on both GtkEntry and
// GtkTextView.
func TestInputInsertTextSingleEventSet(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	const title = "nsgo-linux-insert-events"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		return core.View{
			Style: core.Style{Width: driver.Pt(260), Height: driver.Pt(180), Background: driver.RGB(0xffffff)},
			Children: []core.Node{
				core.Input{TestID: "single", DefaultValue: "Hello world",
					Style: core.Style{Width: driver.Pt(220), Height: driver.Pt(28), FontSize: 14}},
				core.Input{TestID: "multi", DefaultValue: "Hello world", Multiline: true,
					Style: core.Style{Width: driver.Pt(220), Height: driver.Pt(60), FontSize: 14}},
			},
		}
	}, Options{Title: title, Width: 260, Height: 180})
	waitForTitle(t, w, title)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var ready bool
		w.onLoop(t, func() {
			n := 0
			for _, v := range w.views {
				if v != nil && (v.viewProps().TestID == "single" || v.viewProps().TestID == "multi") && v.entry != 0 {
					n++
				}
			}
			ready = n == 2
		})
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	for _, tc := range []struct {
		id       string
		insert   string
		wantText string
	}{
		{id: "single", insert: "Ada", wantText: "Hello Ada"},
		{id: "multi", insert: "Ada\nLovelace", wantText: "Hello Ada\nLovelace"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			w.onLoop(t, func() {
				var v *view
				for _, cand := range w.views {
					if cand != nil && cand.viewProps().TestID == tc.id && cand.entry != 0 {
						v = cand
						break
					}
				}
				if v == nil {
					t.Fatalf("%s editor not mounted", tc.id)
				}
				w.focusEntry(v)
				w.selectRange(v, driver.TextRange{Start: 6, End: 11})

				var events []driver.Event
				origDispatch := v.fs.Dispatch
				origEvents := v.fs.Events
				defer func() {
					v.fs.Dispatch = origDispatch
					v.fs.Events = origEvents
				}()
				v.fs.Events = driver.EventMask(^uint64(0))
				v.fs.Dispatch = func(ev driver.Event) { events = append(events, ev) }

				w.insertText(v, tc.insert)

				wantCaret := driver.UTF16Len(tc.wantText)
				if got := w.editorText(v); got != tc.wantText {
					t.Fatalf("text = %q, want %q", got, tc.wantText)
				}
				s, e := w.selection(v)
				if unitsOf(tc.wantText, s) != wantCaret || unitsOf(tc.wantText, e) != wantCaret {
					t.Fatalf("sel = %d..%d, want UTF-16 %d", s, e, wantCaret)
				}
				counts := map[driver.EventKind]int{}
				for _, ev := range events {
					counts[ev.Kind]++
					if ev.Kind == driver.EventChangeText && ev.Text != tc.wantText {
						t.Fatalf("EventChangeText = %q, want %q", ev.Text, tc.wantText)
					}
					if ev.Kind == driver.EventSelectionChange && (ev.Index != wantCaret || ev.Count != uint32(wantCaret)) {
						t.Fatalf("EventSelectionChange = %d..%d, want %d..%d", ev.Index, ev.Count, wantCaret, wantCaret)
					}
				}
				if counts[driver.EventChangeText] != 1 {
					t.Fatalf("EventChangeText count = %d, want 1; events = %+v", counts[driver.EventChangeText], events)
				}
				if counts[driver.EventSelectionChange] != 1 {
					t.Fatalf("EventSelectionChange count = %d, want 1; events = %+v", counts[driver.EventSelectionChange], events)
				}
				for _, unwanted := range []driver.EventKind{driver.EventKeyPress, driver.EventPaste, driver.EventCompositionChange} {
					if counts[unwanted] != 0 {
						t.Fatalf("%v count = %d, want 0; events = %+v", unwanted, counts[unwanted], events)
					}
				}

				if v.buffer != 0 {
					if gtkTextBufferGetCanUndo(v.buffer) == 0 {
						t.Fatal("GtkTextBuffer cannot undo")
					}
					gtkTextBufferUndo(v.buffer)
					if got := w.editorText(v); got != "Hello world" {
						t.Fatalf("after undo = %q, want %q", got, "Hello world")
					}
				}
			})
		})
	}
}

// TestInputValueKeepsUndo types in a focused editor, has the app change the text as it does while the user types, types on, and undoes it all.
func TestInputValueKeepsUndo(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}

	const title = "nsgo-linux-value-undo"
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		cx.SetTitle(title)
		return core.View{
			Style: core.Style{Width: driver.Pt(260), Height: driver.Pt(180), Background: driver.RGB(0xffffff)},
			Children: []core.Node{
				core.Input{TestID: "single", Style: core.Style{Width: driver.Pt(220), Height: driver.Pt(28), FontSize: 14}},
				core.Input{TestID: "multi", Multiline: true, Style: core.Style{Width: driver.Pt(220), Height: driver.Pt(90), FontSize: 14}},
			},
		}
	}, Options{Title: title, Width: 260, Height: 180})
	waitForTitle(t, w, title)

	for _, tc := range []struct {
		id, typed, value, then string
	}{
		{id: "single", typed: "👋 a -> b", value: "👋 a → b", then: "!"},
		{id: "multi", typed: "- 👋\n", value: "- 👋\n- ", then: "two"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			var v *view
			for deadline := time.Now().Add(5 * time.Second); v == nil && time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
				w.onLoop(t, func() {
					for _, cand := range w.views {
						if cand != nil && cand.viewProps().TestID == tc.id && cand.entry != 0 {
							v = cand
						}
					}
				})
			}
			if v == nil {
				t.Fatalf("%s editor not mounted", tc.id)
			}
			w.onLoop(t, func() {
				w.focusEntry(v)
				w.insertText(v, tc.typed)
				edits := v.fs.Count
				w.setValue(v, tc.value, edits)
				if got := w.editorText(v); got != tc.value || v.fs.Count != edits {
					t.Fatalf("the app's text left %q after %d edits, want %q after %d", got, v.fs.Count, tc.value, edits)
				}
				if s, e := w.selection(v); s != utf8.RuneCountInString(tc.value) || e != s {
					t.Fatalf("the caret is at %d..%d, want the end of %q", s, e, tc.value)
				}
				w.insertText(v, tc.then)
				// GTK joins and splits steps in its own ways, so undo runs until each text is back.
				for _, want := range []string{tc.typed, ""} {
					for n := 0; w.editorText(v) != want; n++ {
						if n == 5 {
							t.Fatalf("undo does not bring back %q; it left %q", want, w.editorText(v))
						}
						if v.buffer != 0 {
							gtkTextBufferUndo(v.buffer)
						} else {
							gtkWidgetActivateAction(gtkEditableGetDelegate(v.entry), cstr("text.undo"), 0)
						}
					}
				}
			})
		})
	}
}
