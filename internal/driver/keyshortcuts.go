package driver

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NormalizeKeyShortcuts reads alternative single-stroke shortcuts separated by spaces, as OnKey reads strokes (NormalizeKeySequence), into ViewProps.KeyShortcuts' form: normalized, "mod" resolved to meta if apple and ctrl otherwise, and without repeats. One malformed shortcut, or a modifier alone, which presses nothing, makes it all "".
func NormalizeKeyShortcuts(value string, apple bool) string {
	strokes := ResolveMod(NormalizeKeySequence(value), apple)
	if slices.ContainsFunc(strokes, isModifierToken) {
		return ""
	}
	var out []string
	for _, stroke := range strokes {
		if !slices.Contains(out, stroke) {
			out = append(out, stroke)
		}
	}
	return strings.Join(out, " ")
}

// ResolveMod replaces the "mod" of normalized strokes with meta if apple is true and ctrl otherwise.
func ResolveMod(strokes []string, apple bool) []string {
	command := "ctrl+"
	if apple {
		command = "meta+"
	}
	for i, stroke := range strokes {
		if rest, ok := strings.CutPrefix(stroke, "mod+"); ok {
			strokes[i] = NormalizeKey(command + rest)
		}
	}
	return strokes
}

// ariaKeyNames are aria-keyshortcuts' names of modifiers and keys: KeyboardEvent.key's, but for Space and Plus, whose characters separate shortcuts and their keys.
var ariaKeyNames = map[string]string{
	"ctrl": "Control", "alt": "Alt", "shift": "Shift", "meta": "Meta",
	"+": "Plus", "left": "ArrowLeft", "right": "ArrowRight", "up": "ArrowUp", "down": "ArrowDown",
	"pageup": "PageUp", "pagedown": "PageDown", "printscreen": "PrintScreen", "contextmenu": "ContextMenu",
}

// SpellKeyShortcuts writes ViewProps.KeyShortcuts as aria-keyshortcuts does, "Control+Shift+K F5", for platforms whose accessibility takes a text; names replaces ARIA's names of the modifiers and keys it holds.
func SpellKeyShortcuts(shortcuts string, names map[string]string) string {
	if shortcuts == "" {
		return ""
	}
	name := func(key string) string {
		if n := names[key]; n != "" {
			return n
		}
		if n := ariaKeyNames[key]; n != "" {
			return n
		}
		r, size := utf8.DecodeRuneInString(key)
		return string(unicode.ToUpper(r)) + key[size:]
	}
	strokes := strings.Split(shortcuts, " ")
	for i, stroke := range strokes {
		mods, key := SplitKeyStroke(stroke)
		parts := make([]string, 0, len(mods)+1)
		for _, m := range mods {
			parts = append(parts, name(m))
		}
		strokes[i] = strings.Join(append(parts, name(key)), "+")
	}
	return strings.Join(strokes, " ")
}
