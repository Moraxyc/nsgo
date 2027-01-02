package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestGTKMoveCursorCommand(t *testing.T) {
	cases := []struct {
		name   string
		step   int32
		count  int32
		extend int32
		want   string
	}{
		{"logical forward", textCmdMoveLogical, 1, 0, "moveForward:"},
		{"logical backward", textCmdMoveLogical, -1, 0, "moveBackward:"},
		{"logical forward extend", textCmdMoveLogical, 1, 1, "moveForwardAndModifySelection:"},
		{"logical backward extend", textCmdMoveLogical, -1, 1, "moveBackwardAndModifySelection:"},
		{"visual right", textCmdMoveVisual, 1, 0, "moveRight:"},
		{"visual left", textCmdMoveVisual, -1, 0, "moveLeft:"},
		{"visual right extend", textCmdMoveVisual, 1, 1, "moveRightAndModifySelection:"},
		{"visual left extend", textCmdMoveVisual, -1, 1, "moveLeftAndModifySelection:"},
		{"word forward", textCmdMoveWords, 1, 0, "moveWordForward:"},
		{"word backward", textCmdMoveWords, -1, 0, "moveWordBackward:"},
		{"word forward extend", textCmdMoveWords, 1, 1, "moveWordForwardAndModifySelection:"},
		{"word backward extend", textCmdMoveWords, -1, 1, "moveWordBackwardAndModifySelection:"},
		{"line down", textCmdMoveDisplayLines, 1, 0, "moveDown:"},
		{"line up", textCmdMoveDisplayLines, -1, 0, "moveUp:"},
		{"line down extend", textCmdMoveDisplayLines, 1, 1, "moveDownAndModifySelection:"},
		{"line up extend", textCmdMoveDisplayLines, -1, 1, "moveUpAndModifySelection:"},
		{"line end", textCmdMoveDisplayLineEnd, 1, 0, "moveToEndOfLine:"},
		{"line start", textCmdMoveDisplayLineEnd, -1, 0, "moveToBeginningOfLine:"},
		{"line end extend", textCmdMoveDisplayLineEnd, 1, 1, "moveToEndOfLineAndModifySelection:"},
		{"line start extend", textCmdMoveDisplayLineEnd, -1, 1, "moveToBeginningOfLineAndModifySelection:"},
		{"paragraph forward", textCmdMoveParagraphs, 1, 0, "moveToEndOfParagraph:"},
		{"paragraph backward", textCmdMoveParagraphs, -1, 0, "moveToBeginningOfParagraph:"},
		{"paragraph end", textCmdMoveParagraphEnd, 1, 0, "moveToEndOfParagraph:"},
		{"paragraph start", textCmdMoveParagraphEnd, -1, 0, "moveToBeginningOfParagraph:"},
		{"paragraph end extend", textCmdMoveParagraphEnd, 1, 1, "moveToEndOfParagraphAndModifySelection:"},
		{"paragraph start extend", textCmdMoveParagraphEnd, -1, 1, "moveToBeginningOfParagraphAndModifySelection:"},
		{"page down", textCmdMovePages, 1, 0, "pageDown:"},
		{"page up", textCmdMovePages, -1, 0, "pageUp:"},
		{"page down extend", textCmdMovePages, 1, 1, "pageDownAndModifySelection:"},
		{"page up extend", textCmdMovePages, -1, 1, "pageUpAndModifySelection:"},
		{"buffer end", textCmdMoveBufferEnds, 1, 0, "moveToEndOfDocument:"},
		{"buffer start", textCmdMoveBufferEnds, -1, 0, "moveToBeginningOfDocument:"},
		{"buffer end extend", textCmdMoveBufferEnds, 1, 1, "moveToEndOfDocumentAndModifySelection:"},
		{"buffer start extend", textCmdMoveBufferEnds, -1, 1, "moveToBeginningOfDocumentAndModifySelection:"},
		{"zero count", textCmdMoveVisual, 0, 0, ""},
		{"horizontal pages unsupported", 9, 1, 0, ""},
	}
	for _, tc := range cases {
		if got := gtkMoveCursorCommand(tc.step, tc.count, tc.extend); got != tc.want {
			t.Errorf("%s: gtkMoveCursorCommand(%d, %d, %d) = %q, want %q", tc.name, tc.step, tc.count, tc.extend, got, tc.want)
		}
	}
}

func TestGTKDeleteFromCursorCommand(t *testing.T) {
	cases := []struct {
		name  string
		kind  int32
		count int32
		want  string
	}{
		{"char backward", textCmdDeleteChars, -1, "deleteBackward:"},
		{"char forward", textCmdDeleteChars, 1, "deleteForward:"},
		{"word ends backward", textCmdDeleteWordEnds, -1, "deleteWordBackward:"},
		{"word ends forward", textCmdDeleteWordEnds, 1, "deleteWordForward:"},
		{"words backward", textCmdDeleteWords, -1, "deleteWordBackward:"},
		{"words forward", textCmdDeleteWords, 1, "deleteWordForward:"},
		{"line start", textCmdDeleteDisplayLineEnds, -1, "deleteToBeginningOfLine:"},
		{"line end", textCmdDeleteDisplayLineEnds, 1, "deleteToEndOfLine:"},
		{"paragraph start", textCmdDeleteParagraphEnds, -1, "deleteToBeginningOfParagraph:"},
		{"paragraph end", textCmdDeleteParagraphEnds, 1, "deleteToEndOfParagraph:"},
		{"zero count", textCmdDeleteChars, 0, ""},
		{"whitespace unsupported", 7, 1, ""},
	}
	for _, tc := range cases {
		if got := gtkDeleteFromCursorCommand(tc.kind, tc.count); got != tc.want {
			t.Errorf("%s: gtkDeleteFromCursorCommand(%d, %d) = %q, want %q", tc.name, tc.kind, tc.count, got, tc.want)
		}
	}
}

func TestGTKTextCommandGuardsAndSelectAll(t *testing.T) {
	if shouldReportTextCommand(driver.InputConfig{ReportTextCommands: false}, false, false) {
		t.Fatal("input without ReportTextCommands should not report text commands")
	}
	if shouldReportTextCommand(driver.InputConfig{ReportTextCommands: true, Disabled: true}, false, false) {
		t.Fatal("disabled input should not report text commands")
	}
	if !shouldReportTextCommand(driver.InputConfig{ReportTextCommands: true, Readonly: true}, false, false) {
		t.Fatal("readonly input with ReportTextCommands should report text commands")
	}
	if shouldReportTextCommand(driver.InputConfig{ReportTextCommands: true}, true, false) {
		t.Fatal("programmatic setting edit should not report text commands")
	}
	if shouldReportTextCommand(driver.InputConfig{ReportTextCommands: true}, false, true) {
		t.Fatal("composing input should not report text commands")
	}
	if got := gtkSelectAllCommand(1); got != "selectAll:" {
		t.Fatalf("gtkSelectAllCommand(1) = %q, want selectAll:", got)
	}
	if got := gtkSelectAllCommand(0); got != "" {
		t.Fatalf("gtkSelectAllCommand(0) = %q, want empty", got)
	}
	if !gtkEntrySelectAllKey('a', textCmdModControl) || !gtkEntrySelectAllKey('A', textCmdModControl) || !gtkEntrySelectAllKey('/', textCmdModControl) {
		t.Fatal("Ctrl+A and Ctrl+/ should match GtkText select-all")
	}
	for _, tc := range []struct {
		keyval uint32
		state  uint32
	}{
		{'a', 0},
		{'a', textCmdModControl | textCmdModShift},
		{'a', textCmdModControl | textCmdModAlt},
		{'a', textCmdModSuper},
		{'c', textCmdModControl},
	} {
		if gtkEntrySelectAllKey(tc.keyval, tc.state) {
			t.Errorf("gtkEntrySelectAllKey(%#x, %#x) = true, want false", tc.keyval, tc.state)
		}
	}
}
