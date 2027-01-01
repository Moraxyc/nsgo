// Package field keeps what a backend reports about one text field the way
// NSH's platforms do, whatever control edits it: the user's edits and
// their count, a composition and the value and selection the app sets during one,
// the selection, keys and maxLength.
package field

import (
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// State is the reporting side of one text field. Backends call it from
// their main thread as the control changes, and it dispatches the events
// the field's mask asks for.
type State struct {
	ID driver.NodeID
	// Inline says the control keeps what an input method composes in its
	// text, so that Edited reports it as it changes, and not beside it.
	Inline bool
	// Events is the field's mask (ItemEvents); Config its last ItemInput.
	Events   driver.EventMask
	Config   driver.InputConfig
	Dispatch func(driver.Event)

	// CompositionReplacement is the range the backend says the composition
	// replaces in the original field text. Set it before the first Compose.
	CompositionReplacement driver.TextRange

	// Count is the user's edits reported.
	Count       uint32
	composing   bool
	hasCompSel  bool
	replacing   bool   // Replace has the input method end the composition
	cancelled   bool   // an edit that only took the composition out waits for the composition's end
	known       string // the text last reported or set
	composition string
	compSel     driver.TextRange
	clauses     []driver.CompositionClause
	held        *held  // what the app set during a composition
	inText      string // Inline: the composition known holds, as Edited last reported it
	selection   driver.TextRange
}

// held is the value and the selection the app set last during a composition, each with its item's count.
type held struct {
	value          string
	valueCount     uint32
	hasValue       bool
	selection      driver.TextRange
	selectionCount uint32 // 0 for no selection
}

// hold is s.held to set a part of.
func (s *State) hold() *held {
	if s.held == nil {
		s.held = &held{}
	}
	return s.held
}

func (s *State) send(ev driver.Event) {
	if s.Events.Has(ev.Kind) && s.Dispatch != nil {
		ev.ID = s.ID
		s.Dispatch(ev)
	}
}

// Known is the text the engine knows the field holds.
func (s *State) Known() string { return s.known }

// Edited reports the user's edit leaving text in the field, unless the
// engine already knows it holds text, or a value the app set waits and the
// edit only took what was composed out again: Compose applies the value as
// the composition ends, and the app hears no edit. It returns whether it
// reported.
func (s *State) Edited(text string) bool {
	if text == s.known || s.replacing {
		return false
	}
	if s.composing && s.Holds() && s.uncomposed(text) {
		s.cancelled = true
		return false
	}
	s.cancelled = false
	s.inText = ""
	if s.Inline && s.composing && strings.Contains(text, s.composition) {
		s.inText = s.composition
	}
	shown := s.known
	s.known = text
	s.Count++
	if s.Dispatch != nil {
		// Always reported: the engine keeps the text.
		s.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: s.ID, Text: text, Count: s.Count, Shown: &shown})
	}
	return true
}

// uncomposed reports whether text is what the engine knows without the composition in it: the input method cancelled it, or the user deleted all of it.
func (s *State) uncomposed(text string) bool {
	if s.inText == "" || len(text)+len(s.inText) != len(s.known) {
		return false
	}
	for at := 0; ; at++ {
		i := strings.Index(s.known[at:], s.inText)
		if i < 0 {
			return false
		}
		at += i
		if text[:at] == s.known[:at] && text[at:] == s.known[at+len(s.inText):] {
			return true
		}
	}
}

// Value is ItemInputValue: it reports whether the backend sets the text
// now. A value older than the user's last edit is dropped, and one that
// comes during a composition is held until it ends, since setting the
// text would end the composition and commit what it composes. It drops a
// selection held from before it, which was one in the text it replaces: core
// sends a selection after the value set with it.
func (s *State) Value(text string, count uint32) bool {
	if count < s.Count {
		return false
	}
	if s.held != nil {
		s.held.selectionCount = 0
	}
	if s.composing {
		h := s.hold()
		h.value, h.valueCount, h.hasValue = text, count, true
		return false
	}
	s.known = text
	return true
}

// Compose records the input method's composition (composing false once
// it ended), with an optional inner selection sel in UTF-16 units of text
// (nil where the platform does not report one) and the clauses it styles
// (nil where the platform does not say), and reports a change. When it
// ends, it returns a value the app set meanwhile for the backend to set,
// provided no edit came since and current, the field's text, is what the
// engine knows, or that without the composition. The selection the app set
// comes after it (TakeSelection).
func (s *State) Compose(composing bool, text string, sel *driver.TextRange, clauses []driver.CompositionClause, current string) (value string, apply bool) {
	var compSel driver.TextRange
	hasSel := false
	if !composing {
		text, clauses = "", nil
		s.CompositionReplacement = driver.TextRange{}
	} else if sel != nil {
		n := driver.UTF16Len(text)
		start := min(max(sel.Start, 0), n)
		end := min(max(sel.End, 0), n)
		if start > end {
			start, end = end, start
		}
		compSel, hasSel = driver.TextRange{Start: start, End: end}, true
	}
	if composing == s.composing && text == s.composition &&
		hasSel == s.hasCompSel && compSel == s.compSel &&
		slices.Equal(clauses, s.clauses) {
		return "", false
	}
	var shown *string
	if !s.composing && s.CompositionReplacement.End != 0 {
		value := s.known
		shown = &value
	}
	s.composing, s.composition, s.compSel, s.hasCompSel, s.clauses = composing, text, compSel, hasSel, slices.Clone(clauses)
	if h := s.held; !composing && h != nil {
		known := current == s.known
		if h.hasValue && h.valueCount >= s.Count && (known || s.uncomposed(current)) {
			s.known = h.value
			value, apply = h.value, true
		}
		h.hasValue = false
		if !known && !apply {
			// An edit is on its way: the selection was in the text before it.
			h.selectionCount = 0
		}
	}
	if !composing {
		s.inText, s.cancelled = "", false
	} else if s.inText != "" && text != "" && current == s.known && strings.Contains(current, text) {
		// The edit came before the composition it made.
		s.inText = text
	}
	s.send(driver.Event{
		Kind:     driver.EventCompositionChange,
		Text:     text,
		Finished: !composing,
		Shown:    shown, CompositionReplacement: s.CompositionReplacement,
		CompositionSelection:    compSel,
		HasCompositionSelection: hasSel,
		Clauses:                 s.clauses,
	})
	return value, apply
}

// Holds reports whether a value the app set during the composition waits for its end, and is not stale.
func (s *State) Holds() bool {
	return s.held != nil && s.held.hasValue && s.held.valueCount >= s.Count
}

// Replace ends the composition with the value the app set during it, for a backend that keeps the composition out of the text: end has the input method end it, and what the input method commits meanwhile, as TSF's termination and some GTK input methods' reset do whatever was asked, is neither reported nor counted, nor are the keys and selection it leaves, since the value replaces it. It returns the value for the backend to set, before a selection (TakeSelection), or false without calling end when no value waits or it is stale (Holds).
func (s *State) Replace(end func()) (value string, ok bool) {
	if !s.Holds() {
		return "", false
	}
	h := s.held
	s.held = nil
	s.replacing = true
	end()
	s.replacing = false
	s.Compose(false, "", nil, nil, "")
	h.hasValue, s.held = false, h
	s.known = h.value
	return h.value, true
}

// Composing reports whether an input method composes in the field.
func (s *State) Composing() bool { return s.composing }

// Selected reports the selection the user left, in UTF-16 units, if it
// moved. One a held value or selection is about to replace is not reported.
func (s *State) Selected(r driver.TextRange) {
	if r == s.selection || s.replacing || s.cancelled || !s.composing && s.HoldsSelection() {
		return
	}
	s.selection = r
	shown := s.known
	s.send(driver.Event{Kind: driver.EventSelectionChange, Index: r.Start, Count: uint32(r.End), Shown: &shown})
}

// Selection is the selection last reported or set.
func (s *State) Selection() driver.TextRange { return s.selection }

// Select is ItemSelection: it reports whether the backend selects r now. A selection in a text the user edited since is dropped, as a value is (count is the item's), and one that comes during a composition is held until it ends, since moving the caret would end it.
func (s *State) Select(r driver.TextRange, count uint32) bool {
	if count == 0 {
		count = s.Count + 1
	}
	if count <= s.Count {
		return false
	}
	if s.composing || s.HoldsSelection() {
		h := s.hold()
		h.selection, h.selectionCount = r, count
		return false
	}
	return true
}

// HoldsSelection reports whether a selection the app set during the composition waits, and is not stale.
func (s *State) HoldsSelection() bool { return s.held != nil && s.held.selectionCount > s.Count }

// TakeSelection returns the selection the app set during a composition that has ended, for the backend to select once it has set the value that waited with it. ok is false when none waits, or the user edited the text since.
func (s *State) TakeSelection() (r driver.TextRange, ok bool) {
	if s.composing || s.held == nil {
		return driver.TextRange{}, false
	}
	r, ok = s.held.selection, s.HoldsSelection()
	s.held = nil
	return r, ok
}

// SetSelection records a selection the app set, which is not reported.
func (s *State) SetSelection(r driver.TextRange) { s.selection = r }

// Key reports a key the user typed: its text, "Backspace" or "Enter".
func (s *State) Key(key string) {
	s.send(driver.Event{Kind: driver.EventKeyPress, Text: driver.KeyOf(key)})
}

// Insert answers whether the user's edit replacing replaced UTF-16 units
// of current with insert may happen, as the platforms' should-change
// callbacks ask: it reports the key and returns the part of insert
// MaxLength leaves room for, with line breaks made spaces in a single
// line. ok is false when nothing of a non-empty insert fits, and
// whole whether kept is insert as it came.
func (s *State) Insert(current string, replaced int, insert string) (kept string, ok, whole bool) {
	if s.replacing {
		return insert, true, true
	}
	if insert == "" {
		if replaced > 0 {
			s.Key("Backspace")
		}
		return "", true, true
	}
	text := insert
	if !s.Config.Multiline {
		text = SingleLine(text)
	}
	kept, ok = driver.LimitEdit(current, replaced, text, s.Config.MaxLength)
	if kept != "" {
		s.Key(kept)
	}
	return kept, ok, kept == insert
}

// Return decides what Return does: true when the backend lets the
// control insert a line break, else it has reported the key and the
// submit, and returns whether to blur. lineBreak is a modifier held
// (Shift, Option, Alt) that breaks the line of a multiline field that
// submits. A read-only field submits without reporting the key and takes
// no line break; a disabled one does nothing.
func (s *State) Return(text string, lineBreak bool) (insert, blur bool) {
	if s.Config.Disabled {
		return false, false
	}
	b := s.Config.Submit()
	if b == driver.SubmitBehaviorNewline || s.Config.Multiline && lineBreak {
		return !s.Config.Readonly, false
	}
	if !s.Config.Readonly {
		s.Key("Enter")
	}
	s.send(driver.Event{Kind: driver.EventSubmitEditing, Text: text, Count: s.Count})
	return false, b == driver.SubmitBehaviorBlurAndSubmit
}

// SingleLine replaces line breaks with spaces, as a single-line field
// holds them.
func SingleLine(s string) string { return driver.SingleLine(s) }

// Replaced is what turns old into text, in UTF-16 units, the offsets UIKit's and AppKit's text inputs take: old's units from start to end become insert. A surrogate pair stays whole, and equal texts give an empty range at old's end.
func Replaced(old, text string) (start, end int, insert string) {
	a, b := utf16.Encode([]rune(old)), utf16.Encode([]rune(text))
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	if start > 0 && isHighSurrogate(a[start-1]) {
		start--
	}
	same := 0
	for same < len(a)-start && same < len(b)-start && a[len(a)-1-same] == b[len(b)-1-same] {
		same++
	}
	if same > 0 && isLowSurrogate(a[len(a)-same]) {
		same--
	}
	return start, len(a) - same, string(utf16.Decode(b[start : len(b)-same]))
}

func isHighSurrogate(u uint16) bool { return u >= 0xd800 && u < 0xdc00 }

func isLowSurrogate(u uint16) bool { return u >= 0xdc00 && u < 0xe000 }
