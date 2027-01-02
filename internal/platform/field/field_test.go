package field

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func newState(events ...driver.EventKind) (*State, *[]driver.Event) {
	var got []driver.Event
	s := &State{ID: 7, Dispatch: func(ev driver.Event) { got = append(got, ev) }}
	for _, k := range events {
		s.Events |= 1 << k
	}
	return s, &got
}

func TestEditsAndStaleValues(t *testing.T) {
	s, got := newState()
	if !s.Edited("a") || s.Edited("a") {
		t.Fatal("an edit to the known text was reported")
	}
	if len(*got) != 1 || (*got)[0].Kind != driver.EventChangeText || (*got)[0].Count != 1 {
		t.Fatalf("events %+v", *got)
	}
	if s.Value("x", 0) {
		t.Fatal("a value older than the edit was applied")
	}
	if !s.Value("A", 1) || s.Known() != "A" || s.Edited("A") {
		t.Fatal("the app's value was not applied and known")
	}
}

func TestCompositionClauses(t *testing.T) {
	s, got := newState(driver.EventCompositionChange)
	dotted := []driver.CompositionClause{{Range: driver.TextRange{End: 2}, Underline: driver.CompositionUnderlineDotted}}
	s.Compose(true, "ni", nil, dotted, "")
	// The same text restyled is a change; the same clauses again are not.
	thick := []driver.CompositionClause{{Range: driver.TextRange{End: 2}, Thick: true}}
	s.Compose(true, "ni", nil, thick, "")
	s.Compose(true, "ni", nil, thick, "")
	s.Compose(false, "", nil, nil, "你")
	if len(*got) != 3 {
		t.Fatalf("events %+v, want 3", *got)
	}
	if c := (*got)[0].Clauses; len(c) != 1 || c[0].Underline != driver.CompositionUnderlineDotted {
		t.Fatalf("first clauses %+v", c)
	}
	if c := (*got)[1].Clauses; len(c) != 1 || !c[0].Thick {
		t.Fatalf("second clauses %+v", c)
	}
	if ev := (*got)[2]; !ev.Finished || ev.Clauses != nil {
		t.Fatalf("end %+v", ev)
	}
	// The event keeps its own copy.
	thick[0].Thick = false
	if !(*got)[1].Clauses[0].Thick {
		t.Fatal("the reported clauses alias the caller's")
	}
}

func TestCompositionSelection(t *testing.T) {
	s, got := newState(driver.EventCompositionChange)
	end := driver.TextRange{Start: 8, End: 8}
	mid := driver.TextRange{Start: 5, End: 5}
	start := driver.TextRange{Start: 0, End: 0}
	outOfRange := driver.TextRange{Start: 20, End: -3}

	// Unset selection reports HasCompositionSelection false; setting {0,0} is a change.
	s.Compose(true, "zhongwen", nil, nil, "")
	s.Compose(true, "zhongwen", &start, nil, "")
	s.Compose(true, "zhongwen", &start, nil, "") // duplicate suppressed
	s.Compose(true, "zhongwen", &mid, nil, "")
	s.Compose(true, "zhongwen", &end, nil, "")
	s.Compose(true, "zhongwen", &outOfRange, nil, "")
	s.Compose(false, "", &mid, nil, "中文")

	if len(*got) != 6 {
		t.Fatalf("got %d events, want 6: %+v", len(*got), *got)
	}
	if (*got)[0].HasCompositionSelection {
		t.Fatalf("event 0 unexpectedly set HasCompositionSelection: %+v", (*got)[0])
	}
	if !(*got)[1].HasCompositionSelection || (*got)[1].CompositionSelection != start {
		t.Fatalf("event 1 = %+v, want HasCompositionSelection at 0..0", (*got)[1])
	}
	if !(*got)[2].HasCompositionSelection || (*got)[2].CompositionSelection != mid {
		t.Fatalf("event 2 = %+v, want 5..5", (*got)[2])
	}
	if !(*got)[3].HasCompositionSelection || (*got)[3].CompositionSelection != end {
		t.Fatalf("event 3 = %+v, want 8..8", (*got)[3])
	}
	wantClamped := driver.TextRange{Start: 0, End: 8}
	if !(*got)[4].HasCompositionSelection || (*got)[4].CompositionSelection != wantClamped {
		t.Fatalf("event 4 = %+v, want clamped %+v", (*got)[4], wantClamped)
	}
	if !(*got)[5].Finished || (*got)[5].HasCompositionSelection || (*got)[5].CompositionSelection != (driver.TextRange{}) {
		t.Fatalf("end event = %+v, want finished with cleared selection", (*got)[5])
	}
}
func TestValueHeldDuringComposition(t *testing.T) {
	s, got := newState(driver.EventCompositionChange)
	s.Compose(true, "ni", nil, nil, "")
	if s.Value("X", 0) {
		t.Fatal("a value was applied during a composition")
	}
	s.Edited("你")
	// The committed text was reported after the value: it is dropped.
	if _, apply := s.Compose(false, "", nil, nil, "你"); apply {
		t.Fatal("a stale held value was applied")
	}
	s.Compose(true, "hao", nil, nil, "你")
	s.Value("你!", 1)
	if v, apply := s.Compose(false, "", nil, nil, "你"); !apply || v != "你!" {
		t.Fatalf("held value %q %v", v, apply)
	}
	n := 0
	for _, ev := range *got {
		if ev.Kind == driver.EventCompositionChange {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("%d composition events, want 4", n)
	}
}

func TestHoldsAFreshValue(t *testing.T) {
	s, _ := newState()
	s.Compose(true, "ni", nil, nil, "")
	if s.Holds() {
		t.Fatal("holds with no value set")
	}
	s.Value("", 0)
	if !s.Holds() {
		t.Fatal("does not hold the value set during the composition")
	}
	s.Edited("n")
	if s.Holds() {
		t.Fatal("holds a value an edit made stale")
	}
	s.Compose(false, "", nil, nil, "n")
	s.Compose(true, "hao", nil, nil, "n")
	s.Value("", 1)
	if v, apply := s.Compose(false, "", nil, nil, "n"); !apply || v != "" || s.Holds() {
		t.Fatalf("held value %q %v, still holds %v", v, apply, s.Holds())
	}
}

// TestReplaceIgnoresWhatTheInputMethodCommits checks that a value the app set during a composition replaces it even when the input method commits as it ends, as TSF's termination does after a cancel.
func TestReplaceIgnoresWhatTheInputMethodCommits(t *testing.T) {
	s, got := newState(driver.EventCompositionChange, driver.EventKeyPress, driver.EventSelectionChange)
	s.Edited("ni ")
	s.Compose(true, "hao", nil, nil, "ni ")
	s.Value("", 1)
	*got = nil
	value, ok := s.Replace(func() {
		if kept, ok, whole := s.Insert("ni ", 0, "hao"); kept != "hao" || !ok || !whole {
			t.Errorf("insert during the replace %q %v %v", kept, ok, whole)
		}
		s.Edited("ni hao")
		s.Selected(driver.TextRange{Start: 6, End: 6})
		s.Compose(false, "", nil, nil, "ni hao")
	})
	if !ok || value != "" || s.Count != 1 || s.Known() != "" || s.Composing() || s.Holds() {
		t.Fatalf("replace %q %v, count %d, known %q, composing %v", value, ok, s.Count, s.Known(), s.Composing())
	}
	if len(*got) != 1 || (*got)[0].Kind != driver.EventCompositionChange || !(*got)[0].Finished {
		t.Fatalf("events %+v, want only the composition's end", *got)
	}
	if s.Edited("x"); s.Count != 2 {
		t.Fatal("an edit after the replace was not counted")
	}
	s.Compose(true, "a", nil, nil, "x")
	s.Value("", 0)
	if _, ok := s.Replace(func() { t.Error("a stale value ended the composition") }); ok {
		t.Fatal("replaced with a stale value")
	}
}

func TestInsertAndReturn(t *testing.T) {
	s, got := newState(driver.EventKeyPress, driver.EventSubmitEditing)
	s.Config.MaxLength = 3
	if kept, ok, whole := s.Insert("ab", 0, "c\nd"); kept != "c" || !ok || whole {
		t.Fatalf("kept %q %v %v", kept, ok, whole)
	}
	if _, ok, _ := s.Insert("abc", 0, "d"); ok {
		t.Fatal("a full field took more")
	}
	if insert, blur := s.Return("abc", false); insert || !blur {
		t.Fatal("a single line's return did not blur and submit")
	}
	s.Config.Multiline = true
	if insert, _ := s.Return("abc", false); !insert {
		t.Fatal("a multiline return did not break the line")
	}
	s.Config.SubmitBehavior = driver.SubmitBehaviorSubmit
	if insert, _ := s.Return("abc", true); !insert {
		t.Fatal("shift-return did not break the line")
	}
	if insert, blur := s.Return("abc", false); insert || blur {
		t.Fatal("submit blurred")
	}
	var keys []string
	for _, ev := range *got {
		if ev.Kind == driver.EventKeyPress {
			keys = append(keys, ev.Text)
		}
	}
	if len(keys) != 3 || keys[0] != "c" || keys[1] != "Enter" {
		t.Fatalf("keys %q", keys)
	}
}

// Return submits a read-only field without a key, and breaks no line in one; a disabled field takes no Return at all.
func TestReturnInAFieldThatTakesNoText(t *testing.T) {
	submit, blur := driver.SubmitBehaviorSubmit, driver.SubmitBehaviorBlurAndSubmit
	for _, c := range []struct {
		name          string
		config        driver.InputConfig
		lineBreak     bool
		submits, blur bool
	}{
		{"one line", driver.InputConfig{Readonly: true}, false, true, true},
		{"one line, shift", driver.InputConfig{Readonly: true}, true, true, true},
		{"one line that stays", driver.InputConfig{Readonly: true, SubmitBehavior: submit}, false, true, false},
		{"lines", driver.InputConfig{Readonly: true, Multiline: true}, false, false, false},
		{"lines that submit", driver.InputConfig{Readonly: true, Multiline: true, SubmitBehavior: submit}, false, true, false},
		{"lines that submit, shift", driver.InputConfig{Readonly: true, Multiline: true, SubmitBehavior: submit}, true, false, false},
		{"lines that blur", driver.InputConfig{Readonly: true, Multiline: true, SubmitBehavior: blur}, false, true, true},
		{"disabled", driver.InputConfig{Disabled: true}, false, false, false},
		{"disabled lines", driver.InputConfig{Disabled: true, Multiline: true}, false, false, false},
	} {
		s, got := newState(driver.EventKeyPress, driver.EventSubmitEditing)
		s.Config = c.config
		insert, blur := s.Return("abc", c.lineBreak)
		if insert || blur != c.blur {
			t.Errorf("%s: insert %v, blur %v, want false and %v", c.name, insert, blur, c.blur)
		}
		if submitted := len(*got) == 1 && (*got)[0].Kind == driver.EventSubmitEditing && (*got)[0].Text == "abc"; submitted != c.submits || !c.submits && len(*got) != 0 {
			t.Errorf("%s: reported %+v, want one submit: %v", c.name, *got, c.submits)
		}
	}
}

// TestReplaced checks the range a backend replaces to turn one text into another, in UTF-16 units, as an accepted suggestion replaces its trigger and query.
func TestReplaced(t *testing.T) {
	for _, c := range []struct {
		old, text  string
		start, end int
		insert     string
	}{
		{"@re", "README.md", 0, 3, "README.md"},
		{"hi @re there", "hi README.md there", 3, 6, "README.md"},
		{"see @al", "see @alice ", 7, 7, "ice "},
		{"same", "same", 4, 4, ""},
		{"", "new", 0, 0, "new"},
		{"draft", "", 0, 5, ""},
		{"aaa", "aaaa", 3, 3, "a"},
		// Offsets past an emoji count its two units.
		{"😀 @b", "😀 @bob", 5, 5, "ob"},
		// Emoji that share a high surrogate are replaced whole.
		{"x😀y", "x😁y", 1, 3, "😁"},
		{"😀", "😀😁", 2, 2, "😁"},
		{"a😀😁", "a😁", 1, 3, ""},
	} {
		start, end, insert := Replaced(c.old, c.text)
		if start != c.start || end != c.end || insert != c.insert {
			t.Errorf("Replaced(%q, %q) = %d, %d, %q, want %d, %d, %q", c.old, c.text, start, end, insert, c.start, c.end, c.insert)
		}
	}
}

// TestCompositionsEndOverAHeldValue ends compositions a field keeps in its text while a value the app set waits: one that commits nothing, or the text the app has heard, gives the value unreported, and a commit of other text is a newer edit.
func TestCompositionsEndOverAHeldValue(t *testing.T) {
	compose := func(s *State, text string) {
		s.Compose(true, text, nil, nil, s.Known())
		s.Edited("start" + text)
	}
	for _, c := range []struct {
		name   string
		before func(s *State)
		values []string
		end    func(s *State) (string, bool)
		value  string
		apply  bool
		want   []string // the edits reported once the app set its values
	}{
		{"cancelled", nil, []string{"X"}, func(s *State) (string, bool) {
			s.Edited("start")
			s.Selected(driver.TextRange{Start: 5, End: 5})
			return s.Compose(false, "", nil, nil, "start")
		}, "X", true, nil},
		{"cancelled, several values", nil, []string{"X", "", "Y"}, func(s *State) (string, bool) {
			s.Edited("start")
			return s.Compose(false, "", nil, nil, "start")
		}, "Y", true, nil},
		{"cancelled, the text from before", nil, []string{"start"}, func(s *State) (string, bool) {
			s.Edited("start")
			return s.Compose(false, "", nil, nil, "start")
		}, "start", true, nil},
		{"cancelled, the end before the edit", nil, []string{"X"}, func(s *State) (string, bool) {
			return s.Compose(false, "", nil, nil, "start")
		}, "X", true, nil},
		{"cancelled, the composition after its edit", func(s *State) {
			// As AppKit marks more text.
			s.Edited("startnih")
			s.Compose(true, "nih", nil, nil, "startnih")
		}, []string{"X"}, func(s *State) (string, bool) {
			s.Edited("start")
			return s.Compose(false, "", nil, nil, "start")
		}, "X", true, nil},
		{"cancelled with no value", nil, nil, func(s *State) (string, bool) {
			s.Edited("start")
			return s.Compose(false, "", nil, nil, "start")
		}, "", false, []string{"start"}},
		{"deleted in part", nil, []string{"X"}, func(s *State) (string, bool) {
			compose(s, "n")
			s.Edited("start")
			return s.Compose(false, "", nil, nil, "start")
		}, "", false, []string{"startn", "start"}},
		{"committed", nil, []string{"X"}, func(s *State) (string, bool) {
			s.Edited("start你")
			return s.Compose(false, "", nil, nil, "start你")
		}, "", false, []string{"start你"}},
		{"committed after a deletion, as in Safari", nil, []string{"X"}, func(s *State) (string, bool) {
			s.Edited("start")
			s.Edited("start你")
			return s.Compose(false, "", nil, nil, "start你")
		}, "", false, []string{"start你"}},
		{"committed as composed", nil, []string{"X"}, func(s *State) (string, bool) {
			return s.Compose(false, "", nil, nil, "startni")
		}, "X", true, nil},
		{"committed as composed after a deletion, as in Safari", nil, []string{"X"}, func(s *State) (string, bool) {
			s.Edited("start")
			s.Edited("startni")
			return s.Compose(false, "", nil, nil, "startni")
		}, "X", true, nil},
		{"committed as composed with no value", nil, nil, func(s *State) (string, bool) {
			return s.Compose(false, "", nil, nil, "startni")
		}, "", false, nil},
	} {
		s, got := newState(driver.EventCompositionChange, driver.EventSelectionChange)
		s.Inline = true
		s.Edited("start")
		compose(s, "ni")
		if c.before != nil {
			c.before(s)
		}
		*got = nil
		for _, v := range c.values {
			if s.Value(v, s.Count) {
				t.Errorf("%s: %q was applied during the composition", c.name, v)
			}
		}
		value, apply := c.end(s)
		var edits []string
		for _, ev := range *got {
			switch ev.Kind {
			case driver.EventChangeText:
				edits = append(edits, ev.Text)
			case driver.EventSelectionChange:
				t.Errorf("%s: reported the selection of a text about to go", c.name)
			}
		}
		if value != c.value || apply != c.apply || !slices.Equal(edits, c.want) {
			t.Errorf("%s: gives %q %v and reports %q, want %q %v and %q", c.name, value, apply, edits, c.value, c.apply, c.want)
		}
		if s.Composing() || s.Holds() || c.apply && s.Known() != c.value {
			t.Errorf("%s: composing %v, holding %v, knows %q", c.name, s.Composing(), s.Holds(), s.Known())
		}
		// The next edit is reported, one back to what the composition left too.
		if n := s.Count; !s.Edited("startni!") || s.Count != n+1 {
			t.Errorf("%s: the next edit was not reported", c.name)
		}
	}
}

func TestEventsSayWhatTheFieldShowed(t *testing.T) {
	s, got := newState(driver.EventSelectionChange)
	s.Edited("a")
	s.Edited("ab")
	s.Value("", 1) // too late
	at := driver.TextRange{}
	if s.Select(at, 2) || !s.Select(at, 3) || !s.Select(at, 0) {
		t.Fatal("a selection does not go with its value")
	}
	s.Selected(driver.TextRange{Start: 2, End: 2})
	s.Value("AB", 2)
	s.Edited("ABc")
	// A value held for the composition's end is not shown before.
	s.Compose(true, "n", nil, nil, "")
	s.Value("x", 3)
	if s.Select(at, 4) {
		t.Fatal("a selection moves the caret of a composition its value waits for")
	}
	s.Selected(driver.TextRange{Start: 1, End: 1})
	s.Compose(false, "", nil, nil, "ABc")
	s.Edited("xy")
	var shown []string
	for _, ev := range *got {
		shown = append(shown, *ev.Shown)
	}
	if want := []string{"", "a", "ab", "AB", "ABc", "x"}; !slices.Equal(shown, want) {
		t.Fatalf("shown %q, want %q", shown, want)
	}
}

// TestSelectionHeldDuringComposition sets a selection, and one after a value, while an input method composes, and ends the composition in each way.
func TestSelectionHeldDuringComposition(t *testing.T) {
	caret := func(at int) driver.TextRange { return driver.TextRange{Start: at, End: at} }
	for _, test := range []struct {
		name   string
		inline bool
		value  string // the app's, "" for none
		// end is what the control does as the composition ends, leaving text.
		end  func(s *State)
		text string
		want bool // the selection stands
	}{
		{"cancelled", false, "", nil, "ab", true},
		{"cancelled, with a value", false, "xy", nil, "ab", true},
		{"cancelled in the text", true, "", func(s *State) { s.Edited("ab") }, "ab", false},
		{"cancelled in the text, unreported yet", true, "", nil, "ab", false},
		{"cancelled in the text, with a value", true, "xy", func(s *State) { s.Edited("ab") }, "ab", true},
		{"committed", false, "", func(s *State) { s.Edited("abn") }, "abn", false},
		{"committed, with a value", false, "xy", func(s *State) { s.Edited("abn") }, "abn", false},
		{"committed as composed", true, "", nil, "abn", true},
		{"committed as composed, with a value", true, "xy", nil, "abn", true},
		{"committed other text", true, "xy", func(s *State) { s.Edited("ab你") }, "ab你", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got []driver.Event
			s := &State{Inline: test.inline, Events: ^driver.EventMask(0), Dispatch: func(ev driver.Event) { got = append(got, ev) }}
			s.Value("ab", 0)
			s.Compose(true, "n", nil, nil, "ab")
			if test.inline {
				s.Edited("abn")
			}
			if s.Select(caret(2), s.Count) && s.Count > 0 {
				t.Error("a selection from before the last edit is selected")
			}
			if test.value != "" {
				s.Value(test.value, s.Count)
			}
			if s.Select(caret(0), s.Count+1) || s.Select(caret(1), s.Count+1) {
				t.Fatal("selected during the composition, which ends it")
			}
			if _, ok := s.TakeSelection(); ok {
				t.Fatal("given back during the composition")
			}
			if test.end != nil {
				test.end(s)
			}
			value, _ := s.Compose(false, "", nil, nil, test.text)
			if wantValue := test.want && test.value != ""; (value != "") != wantValue {
				t.Errorf("applies the value %q, want one: %v", value, wantValue)
			}
			got = nil
			s.Selected(caret(3))
			if reported := len(got) > 0; reported == test.want {
				t.Errorf("reports the caret the selection replaces: %v", reported)
			}
			if r, ok := s.TakeSelection(); ok != test.want || ok && r != caret(1) {
				t.Errorf("gives back %v, %v; want the last, %v", r, ok, test.want)
			}
			if _, ok := s.TakeSelection(); ok || !s.Select(caret(0), s.Count+1) {
				t.Error("the selection still waits")
			}
		})
	}
}

// TestReplaceKeepsTheSelection ends a composition with the value the app set, and the selection after it.
func TestReplaceKeepsTheSelection(t *testing.T) {
	s := &State{}
	s.Compose(true, "n", nil, nil, "")
	s.Value("xy", 0)
	s.Select(driver.TextRange{Start: 1, End: 2}, 1)
	if _, ok := s.Replace(func() {
		s.Edited("n")
		s.Compose(false, "", nil, nil, "n")
		if _, ok := s.TakeSelection(); ok {
			t.Error("selected in the text the value replaces")
		}
	}); !ok {
		t.Fatal("no value waits")
	}
	if r, ok := s.TakeSelection(); !ok || r != (driver.TextRange{Start: 1, End: 2}) {
		t.Errorf("gives back %v, %v", r, ok)
	}
}

// TestValueReplacesAHeldSelection sets a value after a selection, which was one in the text the value replaces.
func TestValueReplacesAHeldSelection(t *testing.T) {
	s := &State{}
	s.Compose(true, "n", nil, nil, "")
	s.Select(driver.TextRange{Start: 1, End: 1}, 1)
	s.Value("xy", 0)
	if value, ok := s.Compose(false, "", nil, nil, ""); !ok || value != "xy" {
		t.Fatalf("applies %q, %v", value, ok)
	}
	if r, ok := s.TakeSelection(); ok {
		t.Errorf("selects %v in the value set after it", r)
	}

	// The same once the composition has ended and the backend has yet to select.
	s.Compose(true, "n", nil, nil, "xy")
	s.Select(driver.TextRange{Start: 1, End: 1}, 1)
	s.Compose(false, "", nil, nil, "xy")
	if !s.Value("z", 0) {
		t.Fatal("the value waits")
	}
	if r, ok := s.TakeSelection(); ok {
		t.Errorf("selects %v in the value set as the composition ended", r)
	}

	// A value the user has typed since is dropped, and leaves the selection.
	s.Edited("za")
	s.Compose(true, "n", nil, nil, "za")
	s.Select(driver.TextRange{Start: 1, End: 1}, 2)
	s.Value("late", 0)
	s.Compose(false, "", nil, nil, "za")
	if _, ok := s.TakeSelection(); !ok {
		t.Error("a value that came too late drops the selection")
	}
}
