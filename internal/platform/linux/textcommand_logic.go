package linux

import "github.com/nsgo-dev/nsgo/internal/driver"

// This file builds on every system so unit tests verify Linux/GTK 4
// text-editing command resolution on any host.

// GtkMovementStep values from <gtk/gtkenums.h>.
const (
	textCmdMoveLogical        int32 = 0 // GTK_MOVEMENT_LOGICAL_POSITIONS
	textCmdMoveVisual         int32 = 1 // GTK_MOVEMENT_VISUAL_POSITIONS
	textCmdMoveWords          int32 = 2 // GTK_MOVEMENT_WORDS
	textCmdMoveDisplayLines   int32 = 3 // GTK_MOVEMENT_DISPLAY_LINES
	textCmdMoveDisplayLineEnd int32 = 4 // GTK_MOVEMENT_DISPLAY_LINE_ENDS
	textCmdMoveParagraphs     int32 = 5 // GTK_MOVEMENT_PARAGRAPHS
	textCmdMoveParagraphEnd   int32 = 6 // GTK_MOVEMENT_PARAGRAPH_ENDS
	textCmdMovePages          int32 = 7 // GTK_MOVEMENT_PAGES
	textCmdMoveBufferEnds     int32 = 8 // GTK_MOVEMENT_BUFFER_ENDS
)

// GtkDeleteType values from <gtk/gtkenums.h>.
const (
	textCmdDeleteChars           int32 = 0 // GTK_DELETE_CHARS
	textCmdDeleteWordEnds        int32 = 1 // GTK_DELETE_WORD_ENDS
	textCmdDeleteWords           int32 = 2 // GTK_DELETE_WORDS
	textCmdDeleteDisplayLineEnds int32 = 4 // GTK_DELETE_DISPLAY_LINE_ENDS
	textCmdDeleteParagraphEnds   int32 = 5 // GTK_DELETE_PARAGRAPH_ENDS
)

// GDK modifier mask bits used by gtkEntrySelectAllKey.
const (
	textCmdModShift   uint32 = 1 << 0
	textCmdModControl uint32 = 1 << 2
	textCmdModAlt     uint32 = 1 << 3
	textCmdModSuper   uint32 = 1 << 26
	textCmdModMeta    uint32 = 1 << 28
	textCmdModMask           = textCmdModShift | textCmdModControl | textCmdModAlt | textCmdModSuper | textCmdModMeta
)

// shouldReportTextCommand reports whether a GTK editor signal or key binding
// should be intercepted and dispatched via EventTextCommand instead of running
// on the native GTK widget's buffer.
func shouldReportTextCommand(cfg driver.InputConfig, setting, composing bool) bool {
	return cfg.ReportTextCommands && !cfg.Disabled && !setting && !composing
}

// gtkMoveCursorCommand maps a GTK move-cursor action signal's (step, count,
// extend) arguments to the canonical Cocoa NSResponder selector name reported
// through EventTextCommand, or "" when count is 0 or step is unsupported.
func gtkMoveCursorCommand(step, count, extend int32) string {
	if count == 0 {
		return ""
	}
	fwd := count > 0
	var base string
	switch step {
	case textCmdMoveLogical:
		if fwd {
			base = "moveForward"
		} else {
			base = "moveBackward"
		}
	case textCmdMoveVisual:
		if fwd {
			base = "moveRight"
		} else {
			base = "moveLeft"
		}
	case textCmdMoveWords:
		if fwd {
			base = "moveWordForward"
		} else {
			base = "moveWordBackward"
		}
	case textCmdMoveDisplayLines:
		if fwd {
			base = "moveDown"
		} else {
			base = "moveUp"
		}
	case textCmdMoveDisplayLineEnd:
		if fwd {
			base = "moveToEndOfLine"
		} else {
			base = "moveToBeginningOfLine"
		}
	case textCmdMoveParagraphs, textCmdMoveParagraphEnd:
		if fwd {
			base = "moveToEndOfParagraph"
		} else {
			base = "moveToBeginningOfParagraph"
		}
	case textCmdMovePages:
		if fwd {
			base = "pageDown"
		} else {
			base = "pageUp"
		}
	case textCmdMoveBufferEnds:
		if fwd {
			base = "moveToEndOfDocument"
		} else {
			base = "moveToBeginningOfDocument"
		}
	default:
		return ""
	}
	if extend != 0 {
		return base + "AndModifySelection:"
	}
	return base + ":"
}

// gtkDeleteFromCursorCommand maps a GTK delete-from-cursor action signal's
// (kind, count) arguments to the canonical selector name reported through
// EventTextCommand, or "" when count is 0 or kind is unsupported.
func gtkDeleteFromCursorCommand(kind, count int32) string {
	if count == 0 {
		return ""
	}
	fwd := count > 0
	switch kind {
	case textCmdDeleteChars:
		if fwd {
			return "deleteForward:"
		}
		return "deleteBackward:"
	case textCmdDeleteWordEnds, textCmdDeleteWords:
		if fwd {
			return "deleteWordForward:"
		}
		return "deleteWordBackward:"
	case textCmdDeleteDisplayLineEnds:
		if fwd {
			return "deleteToEndOfLine:"
		}
		return "deleteToBeginningOfLine:"
	case textCmdDeleteParagraphEnds:
		if fwd {
			return "deleteToEndOfParagraph:"
		}
		return "deleteToBeginningOfParagraph:"
	default:
		return ""
	}
}

// gtkSelectAllCommand maps GtkTextView's select-all action signal to
// "selectAll:" when selecting.
func gtkSelectAllCommand(selectAll int32) string {
	if selectAll != 0 {
		return "selectAll:"
	}
	return ""
}

// gtkEntrySelectAllKey reports whether (keyval, state) is GtkText's built-in
// selection.select-all shortcut (Ctrl+A or Ctrl+/), which GtkText invokes via
// widget action rather than a GObject signal.
func gtkEntrySelectAllKey(keyval, state uint32) bool {
	if state&textCmdModMask != textCmdModControl {
		return false
	}
	return keyval == 'a' || keyval == 'A' || keyval == '/'
}
