//go:build darwin && !ios

package macos

import (
	"testing"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestSystemHotKeyTaken checks the comparison against macOS's system shortcuts: an enabled entry matches, one switched off does not, and entries without a key code, with other modifiers, or outside the list do not.
func TestSystemHotKeyTaken(t *testing.T) {
	entries := []systemHotKey{
		{keyCode: 49, modifiers: carbonCmd, enabled: true, hasKey: true},                   // Spotlight
		{keyCode: 21, modifiers: carbonCmd | carbonShift, enabled: false, hasKey: true},    // screenshot, switched off
		{keyCode: 49, modifiers: carbonCmd | carbonOption, enabled: true, hasKey: false},   // no key code
		{keyCode: 120, modifiers: carbonOption | carbonShift, enabled: true, hasKey: true}, // Mission Control
	}
	cases := []struct {
		name string
		code uint32
		mods uint32
		want bool
	}{
		{"enabled system shortcut", 49, carbonCmd, true},
		{"switched-off system shortcut", 21, carbonCmd | carbonShift, false},
		{"entry without a key", 49, carbonCmd | carbonOption, false},
		{"different modifiers", 49, carbonCmd | carbonShift, false},
		{"other combination", 40, carbonOption, false},
	}
	for _, tc := range cases {
		if got := systemHotKeyTaken(entries, tc.code, tc.mods); got != tc.want {
			t.Errorf("%s: systemHotKeyTaken(%d, %#x) = %v, want %v", tc.name, tc.code, tc.mods, got, tc.want)
		}
	}
	if systemHotKeyTaken(nil, 49, carbonCmd) {
		t.Error("empty list matched a system shortcut")
	}
}

// TestParseSystemHotKeys reads a CFArray of symbolic hot key dictionaries as CopySymbolicHotKeys returns them, including one enabled, one switched off, and one without a key.
func TestParseSystemHotKeys(t *testing.T) {
	if !loadSymbolicHotKeys() {
		t.Skip("CopySymbolicHotKeys is unavailable")
	}
	dicts := []uintptr{
		makeTestCFDictionary(t, map[string]any{
			"kHISymbolicHotKeyCode":      int64(49),
			"kHISymbolicHotKeyModifiers": int64(carbonCmd),
			"kHISymbolicHotKeyEnabled":   true,
		}),
		makeTestCFDictionary(t, map[string]any{
			"kHISymbolicHotKeyCode":      int64(21),
			"kHISymbolicHotKeyModifiers": int64(carbonCmd | carbonShift),
			"kHISymbolicHotKeyEnabled":   false,
		}),
		makeTestCFDictionary(t, map[string]any{
			"kHISymbolicHotKeyModifiers": int64(carbonCmd | carbonOption),
			"kHISymbolicHotKeyEnabled":   true,
		}),
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("dlopen CoreFoundation: %v", err)
	}
	var cfArrayCreate func(alloc uintptr, values *uintptr, n int, cb uintptr) uintptr
	purego.RegisterLibFunc(&cfArrayCreate, cf, "CFArrayCreate")
	callbacks, err := purego.Dlsym(cf, "kCFTypeArrayCallBacks")
	if err != nil {
		t.Fatalf("kCFTypeArrayCallBacks: %v", err)
	}
	array := cfArrayCreate(0, &dicts[0], len(dicts), callbacks)
	for _, dict := range dicts {
		apple.Release(dict)
	}
	if array == 0 {
		t.Fatal("CFArrayCreate returned 0")
	}
	defer apple.Release(array)
	entries := parseSystemHotKeys(array)
	if len(entries) != len(dicts) {
		t.Fatalf("parsed %d system shortcuts, want %d", len(entries), len(dicts))
	}
	if !systemHotKeyTaken(entries, 49, carbonCmd) {
		t.Error("enabled system shortcut was not taken")
	}
	if systemHotKeyTaken(entries, 21, carbonCmd|carbonShift) {
		t.Error("switched-off system shortcut was taken")
	}
	if systemHotKeyTaken(entries, 49, carbonCmd|carbonOption) {
		t.Error("system shortcut without a key was taken")
	}
}

func TestLiteralPlusKeyEquivalentAndHotKey(t *testing.T) {
	if name, mods := keyEquivalent("mod++"); name != "+" || mods != flagCommand {
		t.Errorf("mod++ key equivalent = (%q, %#x), want literal Command+Plus", name, mods)
	}
	if name, _ := keyEquivalent("mod+"); name != "" {
		t.Errorf("dangling modifier produced key equivalent %q", name)
	}
	if code, mods, ok := carbonKey("mod++"); !ok || code != 69 || mods != carbonCmd {
		t.Errorf("mod++ hot key = (%d, %#x, %v), want Command and keypad plus", code, mods, ok)
	}
	if name, mods := keyEquivalent("ctrl+shift+printscreen"); name != "\uF738" || mods != flagControl|flagShift {
		t.Errorf("ctrl+shift+printscreen key equivalent = (%q, %#x), want NSPrintScreenFunctionKey", name, mods)
	}
	if code, mods, ok := carbonKey("ctrl+shift+printscreen"); !ok || code != 105 || mods != carbonControl|carbonShift {
		t.Errorf("ctrl+shift+printscreen hot key = (%d, %#x, %v), want F13 (105) with Ctrl+Shift", code, mods, ok)
	}
}

// TestHotKeyRegistrationAnswers registers global shortcuts with Carbon and checks each one's answer: a combination registers, the same one again is taken, a key without a virtual key code is unsupported, and the combination registers again once the set that held it is gone.
func TestHotKeyRegistrationAnswers(t *testing.T) { onMain(func() { hotKeyRegistrationAnswers(t) }) }

func hotKeyRegistrationAnswers(t *testing.T) {
	answers := map[uint32]driver.HotKeyState{}
	eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{Event: func(_ uint32, e driver.Event) {
		if e.Kind == driver.EventHotKeyState {
			answers[e.Count] = driver.HotKeyState(e.Index)
		}
	}})
	defer eng.Close()
	s := &surface{engine: eng}
	defer s.hotKeys(nil)
	const combo = "ctrl+alt+shift+f19"
	s.hotKeys([]driver.KeyBinding{{Key: combo, ID: 1}, {Key: combo, ID: 2}, {Key: "ctrl+alt+shift+f21", ID: 3}})
	want := map[uint32]driver.HotKeyState{1: driver.HotKeyRegistered, 2: driver.HotKeyTaken, 3: driver.HotKeyUnsupported}
	for id, state := range want {
		if answers[id] != state {
			t.Errorf("shortcut %d answered %v, want %v", id, answers[id], state)
		}
	}
	if len(registered) != 1 {
		t.Errorf("%d hot keys registered, want 1", len(registered))
	}
	s.hotKeys([]driver.KeyBinding{{Key: combo, ID: 4}})
	if answers[4] != driver.HotKeyRegistered {
		t.Errorf("the combination answered %v once the set holding it was replaced, want registered", answers[4])
	}
	s.hotKeys(nil)
	if len(registered) != 0 {
		t.Errorf("%d hot keys stay registered without shortcuts", len(registered))
	}
}
