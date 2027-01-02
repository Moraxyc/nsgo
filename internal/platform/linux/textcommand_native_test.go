//go:build linux && !android

package linux

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputReportsTextCommands opens a live GTK 4 window and checks that
// single-line (GtkEntry/GtkText) and multiline (GtkTextView) inputs with
// OnTextCommand intercept GTK's move-cursor, delete-from-cursor, backspace,
// and select-all commands without mutating their own buffer, suppress commands
// while composing or during programmatic InsertText, and leave plain inputs
// without OnTextCommand editing normally.
func TestInputReportsTextCommands(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const title = "nsgo-linux-text-command"
	var (
		mu       sync.Mutex
		lineCmds []string
		areaCmds []string
		lineRef  core.Ref
		areaRef  core.Ref
		scope    *core.Scope
	)
	heard := func(dst *[]string) []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(*dst)
	}
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scope = cx
		cx.SetTitle(title)
		row := core.Style{Width: driver.Pt(300), Height: driver.Pt(28), FontSize: 14}
		return core.View{Style: core.Style{Width: driver.Pt(360), Height: driver.Pt(300), Padding: driver.All(8), Gap: 6,
			Background: driver.RGB(0xffffff)}, Children: []core.Node{
			core.Input{TestID: "line", Ref: &lineRef, DefaultValue: "abc", Style: row,
				OnTextCommand: func(c string) {
					mu.Lock()
					lineCmds = append(lineCmds, c)
					mu.Unlock()
				}},
			core.Input{TestID: "area", Ref: &areaRef, DefaultValue: "one\ntwo", Multiline: true,
				Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(80), FontSize: 14},
				OnTextCommand: func(c string) {
					mu.Lock()
					areaCmds = append(areaCmds, c)
					mu.Unlock()
				}},
			core.Input{TestID: "plain", DefaultValue: "xyz", Style: row},
		}}
	}, Options{Title: title, Width: 360, Height: 300})
	waitForTitle(t, w, title)

	field := func(id string) *view {
		for _, v := range w.views {
			if v != nil && v.viewProps().TestID == id && v.entry != 0 {
				return v
			}
		}
		return nil
	}
	waitCond := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			ok := false
			w.onLoop(t, func() { ok = cond() })
			if ok {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s (line=%v area=%v)", desc, heard(&lineCmds), heard(&areaCmds))
	}
	waitCond("inputs mounted", func() bool {
		return field("line") != nil && field("area") != nil && field("plain") != nil
	})

	// Single-line GtkEntry (GtkText delegate): move-cursor, delete-from-cursor,
	// backspace, and Ctrl+A report EventTextCommand without mutating text/selection.
	w.onLoop(t, func() {
		v := field("line")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 2, End: 2})
		delegate := gtkEditableGetDelegate(v.entry)
		gSignalEmitByName(delegate, cstr("move-cursor"), textCmdMoveBufferEnds, int32(-1), int32(0))
		gSignalEmitByName(delegate, cstr("move-cursor"), textCmdMoveWords, int32(1), int32(1))
		gSignalEmitByName(delegate, cstr("delete-from-cursor"), textCmdDeleteWordEnds, int32(-1))
		gSignalEmitByName(delegate, cstr("backspace"))
		keyPressedCallback(0, 'a', 38, gdkControl, w.handle)
		if got := w.editorText(v); got != "abc" {
			t.Errorf("line text mutated to %q, want abc", got)
		}
		if s, e := w.selection(v); s != 2 || e != 2 {
			t.Errorf("line selection moved to %d..%d, want 2..2", s, e)
		}
	})
	wantLine := []string{
		"moveToBeginningOfDocument:",
		"moveWordForwardAndModifySelection:",
		"deleteWordBackward:",
		"deleteBackward:",
		"selectAll:",
	}
	waitCond("single-line commands", func() bool { return slices.Equal(heard(&lineCmds), wantLine) })

	// Suppress commands while an IME preedit is active (GTK handles backspace itself,
	// turning "abc" at caret 2 -> move right to 3 -> backspace -> "ab").
	w.onLoop(t, func() {
		v := field("line")
		delegate := gtkEditableGetDelegate(v.entry)
		v.preedit.Changed("ni", true)
		gSignalEmitByName(delegate, cstr("move-cursor"), textCmdMoveVisual, int32(1), int32(0))
		gSignalEmitByName(delegate, cstr("backspace"))
		v.preedit.Reset()
	})
	waitCond("composing backspace reached GTK", func() bool { return w.editorText(field("line")) == "ab" })
	if got := heard(&lineCmds); !slices.Equal(got, wantLine) {
		t.Fatalf("commands while composing = %v, want %v", got, wantLine)
	}

	// Programmatic Ref.InsertText uses GTK's backspace signal under v.setting=true
	// and must not emit spurious EventTextCommand.
	w.onLoop(t, func() {
		w.selectRange(field("line"), driver.TextRange{Start: 0, End: 1})
	})
	scope.Post(func() { lineRef.InsertText("Z") })
	waitCond("programmatic insertText", func() bool { return w.editorText(field("line")) == "Zb" })
	if got := heard(&lineCmds); !slices.Equal(got, wantLine) {
		t.Fatalf("commands after Ref.InsertText = %v, want %v", got, wantLine)
	}

	// Multiline GtkTextView: move-cursor, delete-from-cursor, backspace, select-all.
	w.onLoop(t, func() {
		v := field("area")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 3, End: 3})
		gSignalEmitByName(v.textView, cstr("move-cursor"), textCmdMoveDisplayLines, int32(1), int32(0))
		gSignalEmitByName(v.textView, cstr("move-cursor"), textCmdMoveBufferEnds, int32(1), int32(1))
		gSignalEmitByName(v.textView, cstr("delete-from-cursor"), textCmdDeleteChars, int32(1))
		gSignalEmitByName(v.textView, cstr("backspace"))
		gSignalEmitByName(v.textView, cstr("select-all"), int32(1))
		if got := w.editorText(v); got != "one\ntwo" {
			t.Errorf("area text mutated to %q, want one\\ntwo", got)
		}
		if s, e := w.selection(v); s != 3 || e != 3 {
			t.Errorf("area selection moved to %d..%d, want 3..3", s, e)
		}
	})
	wantArea := []string{
		"moveDown:",
		"moveToEndOfDocumentAndModifySelection:",
		"deleteForward:",
		"deleteBackward:",
		"selectAll:",
	}
	waitCond("multiline commands", func() bool { return slices.Equal(heard(&areaCmds), wantArea) })

	// Plain input without OnTextCommand executes backspace on its own buffer.
	w.onLoop(t, func() {
		v := field("plain")
		w.focusEntry(v)
		w.selectRange(v, driver.TextRange{Start: 3, End: 3})
		delegate := gtkEditableGetDelegate(v.entry)
		gSignalEmitByName(delegate, cstr("backspace"))
	})
	waitCond("plain input deletes itself", func() bool { return w.editorText(field("plain")) == "xy" })
	if got := heard(&lineCmds); !slices.Equal(got, wantLine) {
		t.Fatalf("plain input affected line commands = %v", got)
	}
}
