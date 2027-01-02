package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestShownTexts reads the data InputField.shown writes (InputFieldCheck's 1c): a number for a text Go has, and the text where the app set another.
func TestShownTexts(t *testing.T) {
	var s shownTexts
	read := func(surface uint32, kind driver.EventKind, text, data string) string {
		ev := driver.Event{Kind: kind, ID: 7, Text: text}
		s.read(surface, &ev, data)
		if ev.Shown == nil {
			return "none"
		}
		return "shows " + *ev.Shown
	}
	const edit, selection = driver.EventChangeText, driver.EventSelectionChange
	for i, step := range []struct {
		surface    uint32
		kind       driver.EventKind
		text, data string
		want       string
	}{
		{0, selection, "", "1:", "shows "},
		{0, edit, "a", "1", "shows "},
		{0, selection, "", "2", "shows a"},
		{0, edit, "ab", "2", "shows a"},
		{0, edit, "d", "4:x:y", "shows x:y"},
		{0, selection, "", "5", "shows d"},
		// Another surface's field of the same number.
		{1, selection, "", "5", "none"},
		{1, edit, "q", "5", "none"},
		{1, edit, "qr", "6", "shows q"},
		// An event was lost.
		{0, edit, "de", "8", "none"},
		{0, edit, "def", "9", "shows de"},
		// A runtime from before featShownText, and a selection area's text.
		{0, edit, "g", "", "none"},
		{0, driver.EventPress, "", "10", "none"},
	} {
		if got := read(step.surface, step.kind, step.text, step.data); got != step.want {
			t.Errorf("step %d: %s, want %s", i, got, step.want)
		}
	}
	s.forget(0, 7)
	if got := read(0, selection, "", "10"); got != "none" {
		t.Errorf("a deleted field %s", got)
	}
	s.forgetSurface(1)
	if len(s.fields) != 0 {
		t.Errorf("%d texts kept of surfaces and fields that are gone", len(s.fields))
	}
}
