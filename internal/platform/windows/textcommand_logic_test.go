package windows

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestResolveWindowsTextCommand(t *testing.T) {
	cfg := driver.InputConfig{ReportTextCommands: true}
	cases := []struct {
		name             string
		vk               uintptr
		ctrl, shift, alt bool
		want             string
	}{
		{"left", textCmdVKLeft, false, false, false, "moveLeft:"},
		{"shift+left", textCmdVKLeft, false, true, false, "moveLeftAndModifySelection:"},
		{"ctrl+left", textCmdVKLeft, true, false, false, "moveWordLeft:"},
		{"ctrl+shift+left", textCmdVKLeft, true, true, false, "moveWordLeftAndModifySelection:"},
		{"right", textCmdVKRight, false, false, false, "moveRight:"},
		{"shift+right", textCmdVKRight, false, true, false, "moveRightAndModifySelection:"},
		{"ctrl+right", textCmdVKRight, true, false, false, "moveWordRight:"},
		{"ctrl+shift+right", textCmdVKRight, true, true, false, "moveWordRightAndModifySelection:"},
		{"up", textCmdVKUp, false, false, false, "moveUp:"},
		{"shift+up", textCmdVKUp, false, true, false, "moveUpAndModifySelection:"},
		{"down", textCmdVKDown, false, false, false, "moveDown:"},
		{"shift+down", textCmdVKDown, false, true, false, "moveDownAndModifySelection:"},
		{"home", textCmdVKHome, false, false, false, "moveToBeginningOfLine:"},
		{"shift+home", textCmdVKHome, false, true, false, "moveToBeginningOfLineAndModifySelection:"},
		{"ctrl+home", textCmdVKHome, true, false, false, "moveToBeginningOfDocument:"},
		{"ctrl+shift+home", textCmdVKHome, true, true, false, "moveToBeginningOfDocumentAndModifySelection:"},
		{"end", textCmdVKEnd, false, false, false, "moveToEndOfLine:"},
		{"shift+end", textCmdVKEnd, false, true, false, "moveToEndOfLineAndModifySelection:"},
		{"ctrl+end", textCmdVKEnd, true, false, false, "moveToEndOfDocument:"},
		{"ctrl+shift+end", textCmdVKEnd, true, true, false, "moveToEndOfDocumentAndModifySelection:"},
		{"pageup", textCmdVKPrior, false, false, false, "pageUp:"},
		{"shift+pageup", textCmdVKPrior, false, true, false, "pageUpAndModifySelection:"},
		{"pagedown", textCmdVKNext, false, false, false, "pageDown:"},
		{"shift+pagedown", textCmdVKNext, false, true, false, "pageDownAndModifySelection:"},
		{"backspace", textCmdVKBack, false, false, false, "deleteBackward:"},
		{"shift+backspace", textCmdVKBack, false, true, false, "deleteBackward:"},
		{"ctrl+backspace", textCmdVKBack, true, false, false, "deleteWordBackward:"},
		{"delete", textCmdVKDelete, false, false, false, "deleteForward:"},
		{"ctrl+delete", textCmdVKDelete, true, false, false, "deleteWordForward:"},
		{"ctrl+a", 'A', true, false, false, "selectAll:"},
		{"shift+delete cuts", textCmdVKDelete, false, true, false, ""},
		{"alt+left navigates back", textCmdVKLeft, false, false, true, ""},
		{"ctrl+up ignored", textCmdVKUp, true, false, false, ""},
		{"ctrl+down ignored", textCmdVKDown, true, false, false, ""},
		{"ctrl+shift+a ignored", 'A', true, true, false, ""},
		{"plain a ignored", 'A', false, false, false, ""},
		{"ctrl+c clipboard", 'C', true, false, false, ""},
		{"ctrl+z undo", 'Z', true, false, false, ""},
	}
	for _, tc := range cases {
		if got := resolveWindowsTextCommand(cfg, false, tc.vk, tc.ctrl, tc.shift, tc.alt); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestResolveWindowsTextCommandGuards(t *testing.T) {
	if got := resolveWindowsTextCommand(driver.InputConfig{ReportTextCommands: false}, false, textCmdVKHome, true, false, false); got != "" {
		t.Fatalf("normal input got %q, want empty", got)
	}
	if got := resolveWindowsTextCommand(driver.InputConfig{ReportTextCommands: true, Disabled: true}, false, textCmdVKHome, true, false, false); got != "" {
		t.Fatalf("disabled input got %q, want empty", got)
	}
	if got := resolveWindowsTextCommand(driver.InputConfig{ReportTextCommands: true, Readonly: true}, false, textCmdVKHome, true, false, false); got != "moveToBeginningOfDocument:" {
		t.Fatalf("readonly input got %q, want moveToBeginningOfDocument:", got)
	}
	if got := resolveWindowsTextCommand(driver.InputConfig{ReportTextCommands: true}, true, textCmdVKHome, true, false, false); got != "" {
		t.Fatalf("composing input got %q, want empty", got)
	}
}
