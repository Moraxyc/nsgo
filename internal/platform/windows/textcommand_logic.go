package windows

import "github.com/nsgo-dev/nsgo/internal/driver"

// This file builds on every system so unit tests verify Windows field
// text-editing command resolution on any host.

const (
	textCmdVKBack   uintptr = 0x08 // VK_BACK
	textCmdVKPrior  uintptr = 0x21 // VK_PRIOR (Page Up)
	textCmdVKNext   uintptr = 0x22 // VK_NEXT (Page Down)
	textCmdVKEnd    uintptr = 0x23 // VK_END
	textCmdVKHome   uintptr = 0x24 // VK_HOME
	textCmdVKLeft   uintptr = 0x25 // VK_LEFT
	textCmdVKUp     uintptr = 0x26 // VK_UP
	textCmdVKRight  uintptr = 0x27 // VK_RIGHT
	textCmdVKDown   uintptr = 0x28 // VK_DOWN
	textCmdVKDelete uintptr = 0x2E // VK_DELETE
)

// resolveWindowsTextCommand maps a Win32 virtual key press on an input with
// ReportTextCommands to the canonical Cocoa NSResponder selector name
// dispatched through EventTextCommand, or "" when the key is not a standard
// Windows field editing command or should not be intercepted (normal input,
// disabled, composing, Alt held, or clipboard/history/submit/escape keys).
func resolveWindowsTextCommand(cfg driver.InputConfig, composing bool, vk uintptr, ctrl, shift, alt bool) string {
	if !cfg.ReportTextCommands || cfg.Disabled || composing || alt {
		return ""
	}
	var base string
	switch vk {
	case textCmdVKLeft:
		if ctrl {
			base = "moveWordLeft"
		} else {
			base = "moveLeft"
		}
	case textCmdVKRight:
		if ctrl {
			base = "moveWordRight"
		} else {
			base = "moveRight"
		}
	case textCmdVKUp:
		if ctrl {
			return ""
		}
		base = "moveUp"
	case textCmdVKDown:
		if ctrl {
			return ""
		}
		base = "moveDown"
	case textCmdVKHome:
		if ctrl {
			base = "moveToBeginningOfDocument"
		} else {
			base = "moveToBeginningOfLine"
		}
	case textCmdVKEnd:
		if ctrl {
			base = "moveToEndOfDocument"
		} else {
			base = "moveToEndOfLine"
		}
	case textCmdVKPrior:
		if ctrl {
			return ""
		}
		base = "pageUp"
	case textCmdVKNext:
		if ctrl {
			return ""
		}
		base = "pageDown"
	case textCmdVKBack:
		if ctrl {
			return "deleteWordBackward:"
		}
		return "deleteBackward:"
	case textCmdVKDelete:
		if shift && !ctrl {
			// Shift+Delete cuts on Windows.
			return ""
		}
		if ctrl {
			return "deleteWordForward:"
		}
		return "deleteForward:"
	case 'A':
		if ctrl && !shift {
			return "selectAll:"
		}
		return ""
	default:
		return ""
	}
	if shift {
		return base + "AndModifySelection:"
	}
	return base + ":"
}
