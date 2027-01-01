package driver

import (
	"slices"
	"testing"
	"time"
)

// TestMenuShortcutEditing holds MenuShortcut to the items the desktop menus choose while a field or web view has the focus (#710): each desktop stops at a NotInText item, Windows and Linux by the shortcut's spelling, and Linux offers no unmodified key to the menu.
func TestMenuShortcutEditing(t *testing.T) {
	cmdR := []string{"mod+r", "meta+r"}
	ctrlR := []string{"mod+r", "ctrl+r"}
	for _, c := range []struct {
		name    string
		os      OS
		entries []MenuEntry
		names   []string
		editing bool
		want    string // the label of the item that takes the key, "" for none
	}{
		{"mac NotInText ends the search", OSMacOS, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "mod+r"}}, cmdR, true, ""},
		{"mac NotInText ends the search for another spelling", OSMacOS, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "meta+r"}}, cmdR, true, ""},
		{"windows NotInText ends the search", OSWindows, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "mod+r"}}, ctrlR, true, ""},
		{"linux NotInText ends the search", OSLinux, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "mod+r"}}, ctrlR, true, ""},
		{"linux NotInText in a submenu ends the search", OSLinux, []MenuEntry{{Label: "View", Items: []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}}}, {Label: "Run", Shortcut: "mod+r"}}, ctrlR, true, ""},
		// Windows and Linux look an item up by its shortcut's spelling, each name of the press in turn.
		{"windows names beat menu order", OSWindows, []MenuEntry{{Label: "Ctrl", Shortcut: "ctrl+r"}, {Label: "Mod", Shortcut: "mod+r"}}, ctrlR, false, "Mod"},
		{"linux names beat menu order", OSLinux, []MenuEntry{{Label: "Ctrl", Shortcut: "ctrl+r"}, {Label: "Mod", Shortcut: "mod+r"}}, ctrlR, false, "Mod"},
		{"windows NotInText keeps only its spelling", OSWindows, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "ctrl+r"}}, ctrlR, true, "Run"},
		{"linux NotInText keeps only its spelling", OSLinux, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "ctrl+r"}}, ctrlR, true, "Run"},
		// Windows and Linux never register an editing role's key, so a NotInText one keeps nothing from later items.
		{"windows NotInText editing role", OSWindows, []MenuEntry{{Label: "Copy", Role: MenuCopy, Shortcut: "mod+c", NotInText: true}, {Label: "Clone", Shortcut: "mod+c"}}, []string{"mod+c", "ctrl+c"}, true, "Clone"},
		{"windows NotInText not editing", OSWindows, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "mod+r"}}, ctrlR, false, "Refresh"},
		{"mac NotInText not editing", OSMacOS, []MenuEntry{{Label: "Refresh", Shortcut: "mod+r", NotInText: true}, {Label: "Run", Shortcut: "mod+r"}}, cmdR, false, "Refresh"},
		{"linux unmodified key while editing", OSLinux, []MenuEntry{{Label: "Reload", Shortcut: "f5"}}, []string{"f5"}, true, ""},
		{"linux shifted key while editing", OSLinux, []MenuEntry{{Label: "Reload", Shortcut: "shift+f5"}}, []string{"shift+f5"}, true, ""},
		{"linux alt key while editing", OSLinux, []MenuEntry{{Label: "Reload", Shortcut: "alt+f5"}}, []string{"alt+f5"}, true, "Reload"},
		{"linux unmodified key not editing", OSLinux, []MenuEntry{{Label: "Reload", Shortcut: "f5"}}, []string{"f5"}, false, "Reload"},
		{"windows unmodified key while editing", OSWindows, []MenuEntry{{Label: "Reload", Shortcut: "f5"}}, []string{"f5"}, true, "Reload"},
		{"mac unmodified key while editing", OSMacOS, []MenuEntry{{Label: "Reload", Shortcut: "f5"}}, []string{"f5"}, true, "Reload"},
		{"windows editing role with OnSelect", OSWindows, []MenuEntry{{Label: "Undo", Role: MenuUndo, ID: 1}}, []string{"mod+z", "ctrl+z"}, false, "Undo"},
		{"linux editing role with OnSelect", OSLinux, []MenuEntry{{Label: "Undo", Role: MenuUndo, ID: 1}}, []string{"mod+z", "ctrl+z"}, false, "Undo"},
		{"windows editing role without OnSelect", OSWindows, []MenuEntry{{Label: "Undo", Role: MenuUndo}}, []string{"mod+z", "ctrl+z"}, false, ""},
		{"linux editing role without OnSelect", OSLinux, []MenuEntry{{Label: "Undo", Role: MenuUndo}}, []string{"mod+z", "ctrl+z"}, false, ""},
	} {
		e, ok := MenuShortcut(c.entries, c.names, c.os, c.editing, true)
		if got := map[bool]string{true: e.Label}[ok]; got != c.want {
			t.Errorf("%s: item %q (found %v), want %q", c.name, got, ok, c.want)
		}
	}
}

// A window on Windows and Linux looks each spelling up in its own menu, then in its opener's.
func TestWindowMenuShortcut(t *testing.T) {
	ctrlR := []string{"mod+r", "ctrl+r"}
	run := []MenuEntry{{Label: "Run", Shortcut: "mod+r"}}
	for _, os := range []OS{OSWindows, OSLinux} {
		for _, c := range []struct {
			name        string
			own, opener []MenuEntry
			names       []string
			editing     bool
			want        string // the label of the item that takes the key, "" for none
			openers     bool
		}{
			{"no menu of its own", nil, run, ctrlR, false, "Run", true},
			{"own item first", []MenuEntry{{Label: "Own", Shortcut: "mod+r"}}, run, ctrlR, false, "Own", false},
			{"own disabled item takes nothing", []MenuEntry{{Label: "Own", Shortcut: "mod+r", Disabled: true}}, run, ctrlR, false, "Run", true},
			{"opener's disabled item takes nothing", nil, []MenuEntry{{Label: "Run", Shortcut: "mod+r", Disabled: true}}, ctrlR, false, "", false},
			{"own item leaves the key to the field", []MenuEntry{{Label: "Own", Shortcut: "mod+r", NotInText: true}}, run, ctrlR, true, "", false},
			{"which keeps only its spelling", []MenuEntry{{Label: "Own", Shortcut: "ctrl+r", NotInText: true}}, run, ctrlR, true, "Run", true},
			{"opener's item leaves the key to the field", nil, []MenuEntry{{Label: "Run", Shortcut: "mod+r", NotInText: true}}, ctrlR, true, "", false},
			{"opener's first spelling beats the own second", []MenuEntry{{Label: "Own", Shortcut: "ctrl+r"}}, run, ctrlR, false, "Run", true},
		} {
			e, openers, ok := WindowMenuShortcut(c.own, c.opener, c.names, os, c.editing, true)
			if got := map[bool]string{true: e.Label}[ok]; got != c.want || openers != c.openers {
				t.Errorf("%s: %s: item %q (the opener's: %v), want %q (%v)", os, c.name, got, openers, c.want, c.openers)
			}
		}
	}
	if e, _, ok := WindowMenuShortcut(nil, run, []string{"mod+r", "meta+r"}, OSMacOS, false, true); ok {
		t.Errorf("macos: the one menu bar has no item, yet %q took the key", e.Label)
	}
}

func TestMenuShortcutSkipsUnsupportedRoles(t *testing.T) {
	for _, c := range []struct {
		name string
		os   OS
		role MenuRole
	}{
		{"linux macOS role", OSLinux, MenuAbout},
		{"windows speech role", OSWindows, MenuStartSpeaking},
	} {
		entries := []MenuEntry{{Label: "Unsupported", Role: c.role, Shortcut: "mod+r"}, {Label: "Run", Shortcut: "mod+r"}}
		e, ok := MenuShortcut(entries, []string{"mod+r", "ctrl+r"}, c.os, false, false)
		if !ok || e.Label != "Run" {
			t.Errorf("%s: got %+v, found %v, want Run", c.name, e, ok)
		}
	}
}

func TestNormalizeKeyPreservesLiteralPlus(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"+", "+"},
		{"mod++", "mod++"},
		{"Mod + +", "mod++"},
		{"shift++", "shift++"},
		{"Command + Shift + Control + Option + +", "ctrl+alt+shift+meta++"},
		{"mod+", "mod+"},
		{"Cmd + Shift + Return", "shift+meta+enter"},
		{"print", "printscreen"},
		{"PrtSc", "printscreen"},
		{"ctrl+print", "ctrl+printscreen"},
		{"Ctrl + Shift + PrtSc", "ctrl+shift+printscreen"},
		{"ArrowLeft", "left"},
		{"arrowright", "right"},
		{"Shift+ArrowUp", "shift+up"},
		{"Mod + Alt + ArrowDown", "mod+alt+down"},
	} {
		if got := NormalizeKey(c.in); got != c.want {
			t.Errorf("NormalizeKey(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeKeySequence(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"ctrl+s", []string{"ctrl+s"}},
		{"ctrl + s", []string{"ctrl+s"}},
		{"Cmd + Shift + K", []string{"shift+meta+k"}},
		{"ctrl+k ctrl+c", []string{"ctrl+k", "ctrl+c"}},
		{"  Ctrl+K   Ctrl+U  ", []string{"ctrl+k", "ctrl+u"}},
		{"ctrl + k  alt + shift + u", []string{"ctrl+k", "alt+shift+u"}},
		{"g g", []string{"g", "g"}},
		{"ctrl+x ctrl+k ctrl+c", []string{"ctrl+x", "ctrl+k", "ctrl+c"}},
		{"ctrl+k return", []string{"ctrl+k", "enter"}},
		{"+", []string{"+"}},
		{"+ +", []string{"+", "+"}},
		{"ctrl+k +", []string{"ctrl+k", "+"}},
		{"ctrl++", []string{"ctrl++"}},
		{"ctrl + +", []string{"ctrl++"}},
		{"Mod + + shift++ +", []string{"mod++", "shift++", "+"}},
		{"", nil},
		{"   ", nil},
		{"ctrl+", nil},
		{"ctrl+k ctrl+", nil},
		{"ctrl+shfit+q", nil},
		{"ctrl++q", nil},
		{"+q", nil},
		{"ctrl+k bad+q", nil},
		{"ctrl+k ctrl", nil},
		{"shift ctrl+k", nil},
	} {
		if got := NormalizeKeySequence(c.in); !slices.Equal(got, c.want) {
			t.Errorf("NormalizeKeySequence(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestNormalizeKeyStrokes(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want []string
	}{
		{[]string{"ctrl+k", "ctrl+c"}, []string{"ctrl+k", "ctrl+c"}},
		{[]string{"Cmd+K", "Option+Shift+U", "Return"}, []string{"meta+k", "alt+shift+u", "enter"}},
		{[]string{"ctrl+k ctrl+c"}, []string{"ctrl+k", "ctrl+c"}},
		{nil, nil},
		{[]string{}, nil},
		{[]string{"ctrl+k", ""}, nil},
		{[]string{"ctrl+k", "ctrl+"}, nil},
		{[]string{"ctrl+k", "shift"}, nil},
	} {
		if got := NormalizeKeyStrokes(c.in); !slices.Equal(got, c.want) {
			t.Errorf("NormalizeKeyStrokes(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestKeyMatcherMultiStroke(t *testing.T) {
	base := time.Unix(1000, 0)

	t.Run("two and three stroke sequences with shared prefix", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{
			{Key: "ctrl+k ctrl+c", InText: true, ID: 1},
			{Key: "ctrl+k ctrl+u", InText: true, ID: 2},
			{Key: "ctrl+k ctrl+x ctrl+s", InText: true, ID: 3},
		})
		if id, consumed := m.Match([]string{"ctrl+k"}, KeyUseText, false, base); id != 0 || !consumed {
			t.Fatalf("first stroke = (%d, %v), want (0, true)", id, consumed)
		}
		if !m.Pending(base) {
			t.Fatal("expected pending prefix after ctrl+k")
		}
		// Bare modifier between strokes does not cancel or consume.
		if id, consumed := m.Match([]string{"ctrl"}, KeyUseText, false, base.Add(50*time.Millisecond)); id != 0 || consumed {
			t.Fatalf("bare modifier = (%d, %v), want (0, false)", id, consumed)
		}
		if !m.Pending(base.Add(50 * time.Millisecond)) {
			t.Fatal("bare modifier cleared pending prefix")
		}
		if id, consumed := m.Match([]string{"ctrl+c"}, KeyUseText, false, base.Add(100*time.Millisecond)); id != 1 || !consumed {
			t.Fatalf("second stroke = (%d, %v), want (1, true)", id, consumed)
		}
		if m.Pending(base.Add(100 * time.Millisecond)) {
			t.Fatal("pending prefix still active after completion")
		}

		// Three-stroke sequence refreshes timeout at each stroke.
		t1 := base.Add(time.Second)
		if id, consumed := m.Match([]string{"ctrl+k"}, 0, false, t1); id != 0 || !consumed {
			t.Fatalf("3-stroke #1 = (%d, %v), want (0, true)", id, consumed)
		}
		t2 := t1.Add(KeySequenceTimeout - 100*time.Millisecond)
		if id, consumed := m.Match([]string{"ctrl+x"}, 0, false, t2); id != 0 || !consumed {
			t.Fatalf("3-stroke #2 = (%d, %v), want (0, true)", id, consumed)
		}
		t3 := t2.Add(KeySequenceTimeout - 100*time.Millisecond)
		if id, consumed := m.Match([]string{"ctrl+s"}, 0, false, t3); id != 3 || !consumed {
			t.Fatalf("3-stroke #3 = (%d, %v), want (3, true)", id, consumed)
		}
	})

	t.Run("timeout expires pending prefix and lets next key match fresh", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{
			{Key: "ctrl+k ctrl+c", InText: true, ID: 1},
			{Key: "ctrl+c", InText: true, ID: 2},
		})
		if id, consumed := m.Match([]string{"ctrl+k"}, 0, false, base); id != 0 || !consumed {
			t.Fatalf("prefix = (%d, %v), want (0, true)", id, consumed)
		}
		expired := base.Add(KeySequenceTimeout)
		if m.Pending(expired) {
			t.Fatal("expected pending prefix to be expired")
		}
		if id, consumed := m.Match([]string{"ctrl+c"}, 0, false, expired); id != 2 || !consumed {
			t.Fatalf("after timeout ctrl+c = (%d, %v), want (2, true)", id, consumed)
		}
	})

	t.Run("escape and unmatched keys cancel and consume without dispatching", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{
			{Key: "ctrl+k ctrl+c", InText: true, ID: 1},
			{Key: "escape", InText: true, ID: 2},
			{Key: "x", InText: true, ID: 3},
		})
		// Cancel with Escape: Escape is consumed and does NOT trigger binding 2.
		_, _ = m.Match([]string{"ctrl+k"}, 0, false, base)
		if id, consumed := m.Match([]string{"escape"}, 0, false, base.Add(100*time.Millisecond)); id != 0 || !consumed {
			t.Fatalf("cancel escape = (%d, %v), want (0, true)", id, consumed)
		}
		if m.Pending(base.Add(100 * time.Millisecond)) {
			t.Fatal("pending still active after Escape cancel")
		}
		// Subsequent Escape matches fresh.
		if id, consumed := m.Match([]string{"escape"}, 0, false, base.Add(200*time.Millisecond)); id != 2 || !consumed {
			t.Fatalf("fresh escape = (%d, %v), want (2, true)", id, consumed)
		}

		// Cancel with unmatched x: x is consumed and does NOT trigger binding 3.
		_, _ = m.Match([]string{"ctrl+k"}, 0, false, base.Add(300*time.Millisecond))
		if id, consumed := m.Match([]string{"x"}, 0, false, base.Add(400*time.Millisecond)); id != 0 || !consumed {
			t.Fatalf("cancel x = (%d, %v), want (0, true)", id, consumed)
		}
		if id, consumed := m.Match([]string{"ctrl+c"}, 0, false, base.Add(500*time.Millisecond)); id != 0 || consumed {
			t.Fatalf("ctrl+c after cancel = (%d, %v), want (0, false)", id, consumed)
		}
	})

	t.Run("explicit escape as second stroke completes instead of cancelling", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{{Key: "ctrl+k escape", InText: true, ID: 1}})
		_, _ = m.Match([]string{"ctrl+k"}, 0, false, base)
		if id, consumed := m.Match([]string{"escape"}, 0, false, base.Add(50*time.Millisecond)); id != 1 || !consumed {
			t.Fatalf("ctrl+k escape = (%d, %v), want (1, true)", id, consumed)
		}
	})

	t.Run("prefix vs single-stroke conflict follows newest-wins order", func(t *testing.T) {
		// Newer multi-stroke shadows older single-stroke on the same prefix.
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{
			{Key: "ctrl+k", InText: true, ID: 1},
			{Key: "ctrl+k ctrl+c", InText: true, ID: 2},
		})
		if id, consumed := m.Match([]string{"ctrl+k"}, 0, false, base); id != 0 || !consumed {
			t.Fatalf("newer sequence prefix = (%d, %v), want (0, true)", id, consumed)
		}
		if id, consumed := m.Match([]string{"ctrl+c"}, 0, false, base.Add(50*time.Millisecond)); id != 2 || !consumed {
			t.Fatalf("newer sequence complete = (%d, %v), want (2, true)", id, consumed)
		}

		// Newer single-stroke fires immediately over older multi-stroke.
		m.SetKeymap([]KeyBinding{
			{Key: "ctrl+k ctrl+c", InText: true, ID: 2},
			{Key: "ctrl+k", InText: true, ID: 1},
		})
		if id, consumed := m.Match([]string{"ctrl+k"}, 0, false, base); id != 1 || !consumed {
			t.Fatalf("newer single = (%d, %v), want (1, true)", id, consumed)
		}
		if m.Pending(base) {
			t.Fatal("single-stroke winner left pending prefix")
		}
	})

	t.Run("auto-repeat while pending neither advances nor cancels", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{{Key: "g g", ID: 1}})
		if id, consumed := m.Match([]string{"g"}, 0, false, base); id != 0 || !consumed {
			t.Fatalf("first g = (%d, %v), want (0, true)", id, consumed)
		}
		// Holding g produces repeats: must not fire g g or cancel pending.
		if id, consumed := m.Match([]string{"g"}, 0, true, base.Add(50*time.Millisecond)); id != 0 || !consumed {
			t.Fatalf("repeat g = (%d, %v), want (0, true)", id, consumed)
		}
		if !m.Pending(base.Add(50 * time.Millisecond)) {
			t.Fatal("repeat cleared pending prefix")
		}
		// Distinct second press completes g g.
		if id, consumed := m.Match([]string{"g"}, 0, false, base.Add(100*time.Millisecond)); id != 1 || !consumed {
			t.Fatalf("second g = (%d, %v), want (1, true)", id, consumed)
		}
	})

	t.Run("SetKeymap prunes removed candidates and clears when none remain", func(t *testing.T) {
		var m KeyMatcher
		b1 := KeyBinding{Key: "ctrl+k ctrl+c", InText: true, ID: 1}
		b2 := KeyBinding{Key: "ctrl+k ctrl+u", InText: true, ID: 2}
		m.SetKeymap([]KeyBinding{b1, b2})
		_, _ = m.Match([]string{"ctrl+k"}, 0, false, base)

		// Remove b1 only: b2 remains pending, b1 cannot complete.
		m.SetKeymap([]KeyBinding{b2})
		if !m.Pending(base) {
			t.Fatal("expected b2 to remain pending")
		}
		// Remove b2 as well: pending clears completely.
		m.SetKeymap(nil)
		if m.Pending(base) {
			t.Fatal("expected pending to clear when all candidates leave keymap")
		}
		// Even if b1 returns, the stale prefix is gone.
		m.SetKeymap([]KeyBinding{b1})
		if id, consumed := m.Match([]string{"ctrl+c"}, 0, false, base.Add(50*time.Millisecond)); id != 0 || consumed {
			t.Fatalf("stale prefix fired after re-adding = (%d, %v), want (0, false)", id, consumed)
		}
	})

	t.Run("focus moving to ineligible view clears stale prefix and passes key through", func(t *testing.T) {
		var m KeyMatcher
		m.SetKeymap([]KeyBinding{{Key: "g d", InText: false, ID: 1}})
		if id, consumed := m.Match([]string{"g"}, 0, false, base); id != 0 || !consumed {
			t.Fatalf("first g outside text = (%d, %v), want (0, true)", id, consumed)
		}
		// Focus moves into a text input: g d cannot fire over KeyUseText, so 'd' is not swallowed.
		if id, consumed := m.Match([]string{"d"}, KeyUseText, false, base.Add(50*time.Millisecond)); id != 0 || consumed {
			t.Fatalf("d inside text = (%d, %v), want (0, false)", id, consumed)
		}
		if m.Pending(base.Add(50 * time.Millisecond)) {
			t.Fatal("stale prefix not cleared on ineligible focus")
		}
	})

	t.Run("KeyCommands omits multi-stroke bindings and shadowed single-stroke bindings", func(t *testing.T) {
		keymap := []KeyBinding{
			{Key: "ctrl+k", InText: true, ID: 1, Title: "Kill"},
			{Key: "ctrl+k ctrl+c", InText: true, ID: 2, Title: "Comment"},
			{Key: "ctrl+s", InText: true, ID: 3, Title: "Save"},
		}
		cmds := KeyCommands(keymap, 0, func(k string) []string { return []string{k} })
		if len(cmds) != 1 || cmds[0].ID != 3 {
			t.Fatalf("KeyCommands = %+v, want only Save (ID 3)", cmds)
		}
	})
}

func TestShortcutNames(t *testing.T) {
	for _, c := range []struct {
		name  string
		mods  Modifiers
		apple bool
		want  []string
	}{
		{"space", Modifiers{}, false, []string{"space"}},
		{"k", Modifiers{Platform: true}, true, []string{"mod+k", "meta+k"}},
		{"k", Modifiers{Control: true, Shift: true}, false, []string{"mod+shift+k", "ctrl+shift+k"}},
		{"k", Modifiers{Control: true, Platform: true}, true, []string{"mod+ctrl+k", "ctrl+meta+k"}},
		{"k", Modifiers{Control: true, Platform: true}, false, []string{"mod+meta+k", "ctrl+meta+k"}},
	} {
		if got := ShortcutNames(c.name, c.mods, c.apple); !slices.Equal(got, c.want) {
			t.Errorf("ShortcutNames(%q, %+v, %v) = %v, want %v", c.name, c.mods, c.apple, got, c.want)
		}
	}
}
