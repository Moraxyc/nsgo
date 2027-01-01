package driver

import "testing"

func TestNormalizeKeyShortcuts(t *testing.T) {
	for _, c := range []struct{ in, other, apple string }{
		{"3", "3", "3"},
		{"mod+k", "ctrl+k", "meta+k"},
		{"Mod + Shift + K", "ctrl+shift+k", "shift+meta+k"},
		{"cmd+k  control+k", "meta+k ctrl+k", "meta+k ctrl+k"},
		{"mod+k ctrl+k", "ctrl+k", "meta+k ctrl+k"},
		{"mod++ ArrowUp Return", "ctrl++ up enter", "meta++ up enter"},
		// What OnKey binds nothing for, and a modifier alone.
		{"", "", ""},
		{"  ", "", ""},
		{"ctrl+", "", ""},
		{"3 mod+", "", ""},
		{"3 shift", "", ""},
		{"shift", "", ""},
		{"mod", "", ""},
	} {
		if got := NormalizeKeyShortcuts(c.in, false); got != c.other {
			t.Errorf("NormalizeKeyShortcuts(%q, false) = %q, want %q", c.in, got, c.other)
		}
		if got := NormalizeKeyShortcuts(c.in, true); got != c.apple {
			t.Errorf("NormalizeKeyShortcuts(%q, true) = %q, want %q", c.in, got, c.apple)
		}
	}
}

func TestSpellKeyShortcuts(t *testing.T) {
	names := map[string]string{"meta": "Command", "up": "Up"}
	for _, c := range []struct{ in, aria, named string }{
		{"", "", ""},
		{"3", "3", "3"},
		{"ctrl+k shift+meta+k", "Control+K Shift+Meta+K", "Control+K Shift+Command+K"},
		{"alt+up left", "Alt+ArrowUp ArrowLeft", "Alt+Up ArrowLeft"},
		{"ctrl++ +", "Control+Plus Plus", "Control+Plus Plus"},
		{"space enter escape pageup f5 delete", "Space Enter Escape PageUp F5 Delete", "Space Enter Escape PageUp F5 Delete"},
		{"ctrl+. é", "Control+. É", "Control+. É"},
	} {
		if got := SpellKeyShortcuts(c.in, nil); got != c.aria {
			t.Errorf("SpellKeyShortcuts(%q) = %q, want %q", c.in, got, c.aria)
		}
		if got := SpellKeyShortcuts(c.in, names); got != c.named {
			t.Errorf("SpellKeyShortcuts(%q, names) = %q, want %q", c.in, got, c.named)
		}
	}
}
