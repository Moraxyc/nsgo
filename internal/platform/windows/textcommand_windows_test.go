//go:build windows

package windows

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestFieldKeyWithReportsTextCommandsWithoutMutatingBuffer(t *testing.T) {
	w := &window{}
	v := &view{id: 7, kind: driver.KindInput}
	in := newTextInput(w, v)
	v.field = in
	w.focus = in
	in.focused = true

	var cmds []string
	in.fs.Dispatch = func(ev driver.Event) {
		if ev.Kind == driver.EventTextCommand && ev.ID == v.id {
			cmds = append(cmds, ev.Text)
		}
	}
	in.config = driver.InputConfig{ReportTextCommands: true}
	in.fs.Config = in.config
	in.model.setText("abc")
	in.model.moveTo(3, false)

	for _, tc := range []struct {
		vk               uintptr
		ctrl, shift, alt bool
	}{
		{vkHome, true, false, false},
		{vkEnd, true, true, false},
		{vkBack, false, false, false},
		{vkDelete, true, false, false},
		{'A', true, false, false},
	} {
		if !w.fieldKeyWith(tc.vk, tc.ctrl, tc.shift, tc.alt) {
			t.Fatalf("fieldKeyWith(%#x) returned false, want true", tc.vk)
		}
	}
	want := []string{
		"moveToBeginningOfDocument:",
		"moveToEndOfDocumentAndModifySelection:",
		"deleteBackward:",
		"deleteWordForward:",
		"selectAll:",
	}
	if !slices.Equal(cmds, want) {
		t.Fatalf("commands = %v, want %v", cmds, want)
	}
	if in.model.text != "abc" || in.model.caret != 3 || in.model.anchor != 3 {
		t.Fatalf("sink buffer mutated: text=%q sel=%d..%d, want abc 3..3", in.model.text, in.model.anchor, in.model.caret)
	}

	// While composing, no text command is reported.
	in.model.composition = &imeText{text: "ni", cursor: 2}
	w.fieldKeyWith(vkLeft, false, false, false)
	if !slices.Equal(cmds, want) {
		t.Fatalf("commands while composing = %v, want %v", cmds, want)
	}
	in.model.composition = nil

	// Without ReportTextCommands, Backspace edits the field directly.
	in.config.ReportTextCommands = false
	in.fs.Config = in.config
	in.model.moveTo(3, false)
	if !w.fieldKeyWith(vkBack, false, false, false) {
		t.Fatal("plain input Backspace returned false")
	}
	if in.model.text != "ab" {
		t.Fatalf("plain input text = %q, want ab", in.model.text)
	}
	if !slices.Equal(cmds, want) {
		t.Fatalf("plain input emitted commands = %v, want %v", cmds, want)
	}
}
