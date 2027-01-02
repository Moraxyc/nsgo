package ios

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/field"
)

type fakeIOSEditor struct {
	fs       field.State
	text     string
	sel      driver.TextRange
	focused  bool
	applying bool
	events   []driver.Event
}

func newFakeIOSEditor(initial string) *fakeIOSEditor {
	e := &fakeIOSEditor{
		text:    initial,
		focused: true,
	}
	e.fs = field.State{
		ID:     1,
		Inline: true,
		Events: ^driver.EventMask(0),
		Dispatch: func(ev driver.Event) {
			e.events = append(e.events, ev)
		},
	}
	return e
}

func (e *fakeIOSEditor) shouldChange(repl string) bool {
	if e.applying {
		return true
	}
	_, _, whole := e.fs.Insert(e.text, 0, repl)
	return whole
}

func (e *fakeIOSEditor) changed() {
	if e.applying {
		return
	}
	e.fs.Edited(e.text)
}

func (e *fakeIOSEditor) applyText(text string) {
	if e.text == text {
		return
	}
	e.applying = true
	e.text = text
	// Simulate UIKit firing EditingChanged synchronously during replaceRange:withText:.
	e.changed()
	e.applying = false
}

func (e *fakeIOSEditor) applySelection(r driver.TextRange) {
	e.fs.SetSelection(r)
	e.applying = true
	e.sel = r
	e.applying = false
}

func TestApplyIOSInputValueDrainsQueuedEditInWillChange(t *testing.T) {
	// Failure mode 1 from #7026: shouldChange already ran for "l" (sending
	// EventKeyPress("l")), and EditingChanged ("Hel") drains re-entrantly inside
	// textWillChange: when ItemInputValue("", count=2) arrives.
	e := newFakeIOSEditor("")
	e.shouldChange("H")
	e.text = "H"
	e.changed() // Count=1, Known="H"
	e.shouldChange("e")
	e.text = "He"
	e.changed() // Count=2, Known="He"
	e.shouldChange("l")
	// EditingChanged for "l" has not fired yet when ItemInputValue("", 2) arrives.

	applyIOSInputValue(
		&e.fs,
		e.focused,
		"",
		2,
		func() string { return e.text },
		func(change func()) {
			// textWillChange: drains the pending insertion + EditingChanged.
			e.text = "Hel"
			e.changed()
			change()
		},
		e.applyText,
	)

	if e.text != "Hel" {
		t.Fatalf("editor text = %q, want %q (queued edit must not be wiped)", e.text, "Hel")
	}
	if e.fs.Count != 3 {
		t.Fatalf("fs.Count = %d, want 3", e.fs.Count)
	}
	// Verify the drained edit carried Shown="He" (not ""), preserving #6943 rebasing.
	var changes []driver.Event
	for _, ev := range e.events {
		if ev.Kind == driver.EventChangeText {
			changes = append(changes, ev)
		}
	}
	if len(changes) != 3 {
		t.Fatalf("got %d change events, want 3: %+v", len(changes), changes)
	}
	last := changes[2]
	if last.Text != "Hel" || last.Shown == nil || *last.Shown != "He" {
		t.Fatalf("last change = {Text:%q Shown:%v}, want {Text:%q Shown:%q}", last.Text, last.Shown, "Hel", "He")
	}
}

func TestApplyIOSInputValueDrainsQueuedKeyAndEditInWillChange(t *testing.T) {
	// Failure mode 2a from #7026: both shouldChange and EditingChanged for a
	// queued key drain re-entrantly inside textWillChange:.
	e := newFakeIOSEditor("")
	e.shouldChange("L")
	e.text = "L"
	e.changed() // Count=1, Known="L"
	e.events = nil

	applyIOSInputValue(
		&e.fs,
		e.focused,
		"",
		1,
		func() string { return e.text },
		func(change func()) {
			// textWillChange: drains queued key "l".
			e.shouldChange("l")
			e.text = "Ll"
			e.changed()
			change()
		},
		e.applyText,
	)

	if e.text != "Ll" {
		t.Fatalf("editor text = %q, want %q", e.text, "Ll")
	}
	var kinds []string
	for _, ev := range e.events {
		if ev.Kind == driver.EventKeyPress {
			kinds = append(kinds, "key "+ev.Text)
		} else if ev.Kind == driver.EventChangeText {
			kinds = append(kinds, "text "+ev.Text+" shown="+*ev.Shown)
		}
	}
	want := []string{"key l", "text Ll shown=L"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("events = %v, want %v", kinds, want)
	}
}

func TestApplyIOSInputValueDrainsQueuedKeyAndEditInDidChange(t *testing.T) {
	// Failure mode 2b from #7026: clearing "H" -> "" succeeds, then a queued key
	// "e" drains re-entrantly inside textDidChange:. applying must already be
	// false so both OnKeyPress("e") and OnChange("e") are reported.
	e := newFakeIOSEditor("")
	e.shouldChange("H")
	e.text = "H"
	e.changed() // Count=1, Known="H"
	e.events = nil

	applyIOSInputValue(
		&e.fs,
		e.focused,
		"",
		1,
		func() string { return e.text },
		func(change func()) {
			change()
			// textDidChange: drains queued key "e" after field was cleared to "".
			e.shouldChange("e")
			e.text = "e"
			e.changed()
		},
		e.applyText,
	)

	if e.text != "e" {
		t.Fatalf("editor text = %q, want %q", e.text, "e")
	}
	var kinds []string
	for _, ev := range e.events {
		if ev.Kind == driver.EventKeyPress {
			kinds = append(kinds, "key "+ev.Text)
		} else if ev.Kind == driver.EventChangeText {
			kinds = append(kinds, "text "+ev.Text+" shown="+*ev.Shown)
		}
	}
	want := []string{"key e", "text e shown="}
	if !slices.Equal(kinds, want) {
		t.Fatalf("events = %v, want %v", kinds, want)
	}
}

func TestApplyIOSInputValueHoldsValueWhenCompositionStartsInWillChange(t *testing.T) {
	// If an IME composition starts while textWillChange: drains queued tasks,
	// fs.Value holds the value until composition ends instead of wiping marked text.
	e := newFakeIOSEditor("")
	e.shouldChange("a")
	e.text = "a"
	e.changed() // Count=1

	applyIOSInputValue(
		&e.fs,
		e.focused,
		"",
		1,
		func() string { return e.text },
		func(change func()) {
			e.fs.Compose(true, "n", nil, nil, e.text)
			change()
		},
		e.applyText,
	)

	if e.text != "a" {
		t.Fatalf("editor text = %q, want %q (composition must not be wiped)", e.text, "a")
	}
	if !e.fs.Holds() {
		t.Fatal("expected value to be held until composition ends")
	}
}

func TestApplyIOSInputSelectionDropsStaleAfterWillChangeEdit(t *testing.T) {
	e := newFakeIOSEditor("")
	e.shouldChange("a")
	e.text = "a"
	e.changed() // Count=1
	e.sel = driver.TextRange{Start: 1, End: 1}

	applyIOSInputSelection(
		&e.fs,
		e.focused,
		driver.TextRange{Start: 0, End: 0},
		2, // targets Count=1 (Select expects count > fs.Count)
		func(change func()) {
			// selectionWillChange: drains a queued edit advancing Count to 2.
			e.shouldChange("b")
			e.text = "ab"
			e.changed()
			e.sel = driver.TextRange{Start: 2, End: 2}
			change()
		},
		e.applySelection,
	)

	if e.sel != (driver.TextRange{Start: 2, End: 2}) {
		t.Fatalf("selection = %+v, want {2, 2} (stale ItemSelection must be dropped)", e.sel)
	}
}
