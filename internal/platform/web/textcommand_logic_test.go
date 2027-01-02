package web

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestResolveWebKeyTextCommandsNonApple(t *testing.T) {
	cfg := driver.InputConfig{ReportTextCommands: true}
	cases := []struct {
		name string
		key  string
		code string
		mods driver.Modifiers
		want []string
	}{
		{"left", "ArrowLeft", "ArrowLeft", driver.Modifiers{}, []string{"moveLeft:"}},
		{"shift+left", "ArrowLeft", "ArrowLeft", driver.Modifiers{Shift: true}, []string{"moveLeftAndModifySelection:"}},
		{"ctrl+left", "ArrowLeft", "ArrowLeft", driver.Modifiers{Control: true}, []string{"moveWordLeft:"}},
		{"ctrl+shift+right", "ArrowRight", "ArrowRight", driver.Modifiers{Control: true, Shift: true}, []string{"moveWordRightAndModifySelection:"}},
		{"up", "ArrowUp", "ArrowUp", driver.Modifiers{}, []string{"moveUp:"}},
		{"shift+down", "ArrowDown", "ArrowDown", driver.Modifiers{Shift: true}, []string{"moveDownAndModifySelection:"}},
		{"home", "Home", "Home", driver.Modifiers{}, []string{"moveToBeginningOfLine:"}},
		{"ctrl+home", "Home", "Home", driver.Modifiers{Control: true}, []string{"moveToBeginningOfDocument:"}},
		{"ctrl+shift+end", "End", "End", driver.Modifiers{Control: true, Shift: true}, []string{"moveToEndOfDocumentAndModifySelection:"}},
		{"pageup", "PageUp", "PageUp", driver.Modifiers{}, []string{"pageUp:"}},
		{"shift+pagedown", "PageDown", "PageDown", driver.Modifiers{Shift: true}, []string{"pageDownAndModifySelection:"}},
		{"backspace", "Backspace", "Backspace", driver.Modifiers{}, []string{"deleteBackward:"}},
		{"ctrl+backspace", "Backspace", "Backspace", driver.Modifiers{Control: true}, []string{"deleteWordBackward:"}},
		{"delete", "Delete", "Delete", driver.Modifiers{}, []string{"deleteForward:"}},
		{"ctrl+delete", "Delete", "Delete", driver.Modifiers{Control: true}, []string{"deleteWordForward:"}},
		{"ctrl+a", "a", "KeyA", driver.Modifiers{Control: true}, []string{"selectAll:"}},
		{"shift+delete cut ignored", "Delete", "Delete", driver.Modifiers{Shift: true}, nil},
		{"alt+left browser back ignored", "ArrowLeft", "ArrowLeft", driver.Modifiers{Alt: true}, nil},
		{"meta+a ignored on non-apple", "a", "KeyA", driver.Modifiers{Platform: true}, nil},
		{"ctrl+k ignored on non-apple", "k", "KeyK", driver.Modifiers{Control: true}, nil},
		{"unidentified soft key ignored", "Unidentified", "", driver.Modifiers{}, nil},
	}
	for _, tc := range cases {
		got := resolveWebKeyTextCommands(cfg, false, false, tc.key, tc.code, tc.mods)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveWebKeyTextCommandsApple(t *testing.T) {
	cfg := driver.InputConfig{ReportTextCommands: true}
	cases := []struct {
		name string
		key  string
		code string
		mods driver.Modifiers
		want []string
	}{
		{"ctrl+a", "a", "KeyA", driver.Modifiers{Control: true}, []string{"moveToBeginningOfParagraph:"}},
		{"ctrl+e", "e", "KeyE", driver.Modifiers{Control: true}, []string{"moveToEndOfParagraph:"}},
		{"ctrl+k", "k", "KeyK", driver.Modifiers{Control: true}, []string{"deleteToEndOfParagraph:"}},
		{"ctrl+o", "o", "KeyO", driver.Modifiers{Control: true}, []string{"insertNewlineIgnoringFieldEditor:", "moveBackward:"}},
		{"ctrl+shift+a", "A", "KeyA", driver.Modifiers{Control: true, Shift: true}, []string{"moveToBeginningOfParagraphAndModifySelection:"}},
		{"ctrl+code fallback", "\x01", "KeyA", driver.Modifiers{Control: true}, []string{"moveToBeginningOfParagraph:"}},
		{"opt+left", "ArrowLeft", "ArrowLeft", driver.Modifiers{Alt: true}, []string{"moveWordLeft:"}},
		{"cmd+left", "ArrowLeft", "ArrowLeft", driver.Modifiers{Platform: true}, []string{"moveToLeftEndOfLine:"}},
		{"cmd+shift+right", "ArrowRight", "ArrowRight", driver.Modifiers{Platform: true, Shift: true}, []string{"moveToRightEndOfLineAndModifySelection:"}},
		{"opt+up", "ArrowUp", "ArrowUp", driver.Modifiers{Alt: true}, []string{"moveToBeginningOfParagraph:"}},
		{"cmd+down", "ArrowDown", "ArrowDown", driver.Modifiers{Platform: true}, []string{"moveToEndOfDocument:"}},
		{"opt+backspace", "Backspace", "Backspace", driver.Modifiers{Alt: true}, []string{"deleteWordBackward:"}},
		{"cmd+backspace", "Backspace", "Backspace", driver.Modifiers{Platform: true}, []string{"deleteToBeginningOfLine:"}},
		{"cmd+delete", "Delete", "Delete", driver.Modifiers{Platform: true}, []string{"deleteToEndOfLine:"}},
		{"cmd+a", "a", "KeyA", driver.Modifiers{Platform: true}, []string{"selectAll:"}},
		{"cmd+c clipboard ignored", "c", "KeyC", driver.Modifiers{Platform: true}, nil},
	}
	for _, tc := range cases {
		got := resolveWebKeyTextCommands(cfg, false, true, tc.key, tc.code, tc.mods)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveWebBeforeInputAndGuards(t *testing.T) {
	cfg := driver.InputConfig{ReportTextCommands: true}
	for _, tc := range []struct {
		inputType string
		want      string
	}{
		{"deleteContentBackward", "deleteBackward:"},
		{"deleteContentForward", "deleteForward:"},
		{"deleteWordBackward", "deleteWordBackward:"},
		{"deleteWordForward", "deleteWordForward:"},
		{"deleteSoftLineBackward", "deleteToBeginningOfLine:"},
		{"deleteSoftLineForward", "deleteToEndOfLine:"},
		{"deleteHardLineBackward", "deleteToBeginningOfParagraph:"},
		{"deleteHardLineForward", "deleteToEndOfParagraph:"},
		{"insertLineBreak", "insertLineBreak:"},
		{"insertText", ""},
		{"insertParagraph", ""},
	} {
		if got := resolveWebBeforeInputTextCommand(cfg, false, false, false, true, tc.inputType); got != tc.want {
			t.Errorf("beforeinput %q: got %q, want %q", tc.inputType, got, tc.want)
		}
	}

	if got := resolveWebBeforeInputTextCommand(driver.InputConfig{ReportTextCommands: false}, false, false, false, true, "deleteWordBackward"); got != "" {
		t.Fatalf("normal input got %q", got)
	}
	if got := resolveWebBeforeInputTextCommand(driver.InputConfig{ReportTextCommands: true, Disabled: true}, false, false, false, true, "deleteWordBackward"); got != "" {
		t.Fatalf("disabled input got %q", got)
	}
	if got := resolveWebBeforeInputTextCommand(cfg, true, false, false, true, "deleteWordBackward"); got != "" {
		t.Fatalf("composing input got %q", got)
	}
	if got := resolveWebBeforeInputTextCommand(cfg, false, true, false, true, "deleteWordBackward"); got != "" {
		t.Fatalf("programmatic insert got %q", got)
	}
	if got := resolveWebBeforeInputTextCommand(cfg, false, false, true, true, "deleteContentBackward"); got != "" {
		t.Fatalf("soft keyboard beforeinput got %q", got)
	}
	if got := resolveWebBeforeInputTextCommand(cfg, false, false, false, false, "deleteWordBackward"); got != "" {
		t.Fatalf("non-cancelable beforeinput got %q", got)
	}
	if got := resolveWebKeyTextCommands(driver.InputConfig{ReportTextCommands: true, Readonly: true}, false, false, "Home", "Home", driver.Modifiers{Control: true}); !slices.Equal(got, []string{"moveToBeginningOfDocument:"}) {
		t.Fatalf("readonly input got %v", got)
	}
	if got := resolveWebKeyTextCommands(cfg, true, false, "Home", "Home", driver.Modifiers{Control: true}); got != nil {
		t.Fatalf("composing keydown got %v", got)
	}
}
