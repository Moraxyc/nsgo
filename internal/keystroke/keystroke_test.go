package keystroke

import (
	"slices"
	"testing"
)

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		in   string
		mods []string
		name string
	}{
		{"a", nil, "a"},
		{"+", nil, "+"},
		{"mod++", []string{"mod"}, "+"},
		{"Mod + +", []string{"Mod"}, "+"},
		{"ctrl+shift+left", []string{"ctrl", "shift"}, "left"},
		{"mod+", []string{"mod"}, ""},
		{" ", nil, ""},
		{" + ", nil, "+"},
		{" + + ", []string{""}, "+"},
		{"mod + ", []string{"mod"}, ""},
		{"Ctrl + Shift + Alt + K", []string{"Ctrl", "Shift", "Alt"}, "K"},
		{"c t r l + s h i f t", []string{"ctrl"}, "shift"},
	} {
		mods, name := Split(c.in)
		if !slices.Equal(mods, c.mods) || name != c.name {
			t.Errorf("Split(%q) = %q, %q, want %q, %q", c.in, mods, name, c.mods, c.name)
		}
	}
}
