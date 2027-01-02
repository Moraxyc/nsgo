package web

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// This file builds on every system so unit tests verify browser text-editing
// command resolution on any host.

var appleEmacsWebCommands = map[string][]string{
	"a": {"moveToBeginningOfParagraph:"},
	"e": {"moveToEndOfParagraph:"},
	"f": {"moveForward:"},
	"b": {"moveBackward:"},
	"n": {"moveDown:"},
	"p": {"moveUp:"},
	"k": {"deleteToEndOfParagraph:"},
	"y": {"yank:"},
	"d": {"deleteForward:"},
	"h": {"deleteBackward:"},
	"t": {"transpose:"},
	"o": {"insertNewlineIgnoringFieldEditor:", "moveBackward:"},
	"v": {"pageDown:"},
	"l": {"centerSelectionInVisibleArea:"},
	"j": {"insertNewlineIgnoringFieldEditor:"},
}

var appleEmacsShiftWebCommands = map[string][]string{
	"a": {"moveToBeginningOfParagraphAndModifySelection:"},
	"e": {"moveToEndOfParagraphAndModifySelection:"},
	"f": {"moveForwardAndModifySelection:"},
	"b": {"moveBackwardAndModifySelection:"},
	"n": {"moveDownAndModifySelection:"},
	"p": {"moveUpAndModifySelection:"},
}

func normalizeWebLetter(key, code string) string {
	s := strings.ToLower(key)
	if len(s) == 1 && s[0] >= 'a' && s[0] <= 'z' {
		return s
	}
	if len(code) == 4 && strings.HasPrefix(code, "Key") {
		c := code[3]
		if c >= 'A' && c <= 'Z' {
			return string(rune(c - 'A' + 'a'))
		}
	}
	return ""
}

// resolveWebKeyTextCommands maps a browser keydown on a focused field with
// ReportTextCommands to canonical Cocoa NSResponder selector names, or nil
// when the key is not a native browser field editing command (or should stay
// untouched, such as during IME composition, on disabled fields, or for
// clipboard/history/submit/escape keys).
func resolveWebKeyTextCommands(cfg driver.InputConfig, composing, isApple bool, key, code string, mods driver.Modifiers) []string {
	if !cfg.ReportTextCommands || cfg.Disabled || composing || mods.AltGraph || key == "Unidentified" {
		return nil
	}
	if isApple {
		return resolveAppleWebKeyTextCommands(key, code, mods)
	}
	return resolveNonAppleWebKeyTextCommands(key, code, mods)
}

func resolveAppleWebKeyTextCommands(key, code string, mods driver.Modifiers) []string {
	// Standard Cocoa Emacs Control chords that macOS browsers handle in fields.
	if mods.Control && !mods.Alt && !mods.Platform {
		letter := normalizeWebLetter(key, code)
		if mods.Shift {
			return appleEmacsShiftWebCommands[letter]
		}
		return appleEmacsWebCommands[letter]
	}
	if mods.Control || (mods.Alt && mods.Platform) {
		return nil
	}
	var base string
	switch key {
	case "ArrowLeft":
		switch {
		case mods.Platform:
			base = "moveToLeftEndOfLine"
		case mods.Alt:
			base = "moveWordLeft"
		default:
			base = "moveLeft"
		}
	case "ArrowRight":
		switch {
		case mods.Platform:
			base = "moveToRightEndOfLine"
		case mods.Alt:
			base = "moveWordRight"
		default:
			base = "moveRight"
		}
	case "ArrowUp":
		switch {
		case mods.Platform:
			base = "moveToBeginningOfDocument"
		case mods.Alt:
			base = "moveToBeginningOfParagraph"
		default:
			base = "moveUp"
		}
	case "ArrowDown":
		switch {
		case mods.Platform:
			base = "moveToEndOfDocument"
		case mods.Alt:
			base = "moveToEndOfParagraph"
		default:
			base = "moveDown"
		}
	case "Home":
		if mods.Alt || mods.Platform {
			return nil
		}
		base = "moveToBeginningOfDocument"
	case "End":
		if mods.Alt || mods.Platform {
			return nil
		}
		base = "moveToEndOfDocument"
	case "PageUp":
		if mods.Alt || mods.Platform {
			return nil
		}
		base = "pageUp"
	case "PageDown":
		if mods.Alt || mods.Platform {
			return nil
		}
		base = "pageDown"
	case "Backspace":
		switch {
		case mods.Platform:
			return []string{"deleteToBeginningOfLine:"}
		case mods.Alt:
			return []string{"deleteWordBackward:"}
		default:
			return []string{"deleteBackward:"}
		}
	case "Delete":
		switch {
		case mods.Platform:
			return []string{"deleteToEndOfLine:"}
		case mods.Alt:
			return []string{"deleteWordForward:"}
		case !mods.Shift:
			return []string{"deleteForward:"}
		default:
			return nil
		}
	default:
		if mods.Platform && !mods.Alt && !mods.Shift && normalizeWebLetter(key, code) == "a" {
			return []string{"selectAll:"}
		}
		return nil
	}
	if mods.Shift {
		return []string{base + "AndModifySelection:"}
	}
	return []string{base + ":"}
}

func resolveNonAppleWebKeyTextCommands(key, code string, mods driver.Modifiers) []string {
	if mods.Alt || mods.Platform {
		return nil
	}
	var base string
	switch key {
	case "ArrowLeft":
		if mods.Control {
			base = "moveWordLeft"
		} else {
			base = "moveLeft"
		}
	case "ArrowRight":
		if mods.Control {
			base = "moveWordRight"
		} else {
			base = "moveRight"
		}
	case "ArrowUp":
		if mods.Control {
			return nil
		}
		base = "moveUp"
	case "ArrowDown":
		if mods.Control {
			return nil
		}
		base = "moveDown"
	case "Home":
		if mods.Control {
			base = "moveToBeginningOfDocument"
		} else {
			base = "moveToBeginningOfLine"
		}
	case "End":
		if mods.Control {
			base = "moveToEndOfDocument"
		} else {
			base = "moveToEndOfLine"
		}
	case "PageUp":
		if mods.Control {
			return nil
		}
		base = "pageUp"
	case "PageDown":
		if mods.Control {
			return nil
		}
		base = "pageDown"
	case "Backspace":
		if mods.Control {
			return []string{"deleteWordBackward:"}
		}
		return []string{"deleteBackward:"}
	case "Delete":
		if mods.Shift && !mods.Control {
			return nil
		}
		if mods.Control {
			return []string{"deleteWordForward:"}
		}
		return []string{"deleteForward:"}
	default:
		if mods.Control && !mods.Shift && normalizeWebLetter(key, code) == "a" {
			return []string{"selectAll:"}
		}
		return nil
	}
	if mods.Shift {
		return []string{base + "AndModifySelection:"}
	}
	return []string{base + ":"}
}

// resolveWebBeforeInputTextCommand maps a cancelable, non-composing W3C
// beforeinput inputType on a field with ReportTextCommands to a canonical
// selector name. Non-cancelable or soft-keyboard (Unidentified) beforeinput
// events return "" so browser-managed mobile edits cannot double-apply.
func resolveWebBeforeInputTextCommand(cfg driver.InputConfig, composing, inserting, soft, cancelable bool, inputType string) string {
	if !cfg.ReportTextCommands || cfg.Disabled || composing || inserting || soft || !cancelable {
		return ""
	}
	switch inputType {
	case "deleteContentBackward":
		return "deleteBackward:"
	case "deleteContentForward":
		return "deleteForward:"
	case "deleteWordBackward":
		return "deleteWordBackward:"
	case "deleteWordForward":
		return "deleteWordForward:"
	case "deleteSoftLineBackward":
		return "deleteToBeginningOfLine:"
	case "deleteSoftLineForward":
		return "deleteToEndOfLine:"
	case "deleteHardLineBackward":
		return "deleteToBeginningOfParagraph:"
	case "deleteHardLineForward":
		return "deleteToEndOfParagraph:"
	case "insertLineBreak":
		return "insertLineBreak:"
	default:
		return ""
	}
}
