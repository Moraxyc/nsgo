package linux

import (
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// keyWaitTime bounds how long a Value or Selection waits for an input method
// that takes keys asynchronously (IBus's GTK module under
// IBUS_ENABLE_SYNC_MODE=0) to report a preedit or edit before applying it.
const keyWaitTime = 200 * time.Millisecond

type waitingValue struct {
	text  string
	count uint32
}

type waitingSelection struct {
	r     driver.TextRange
	count uint32
}

// keyWaitState tracks a key press that an input method may be handling
// asynchronously, together with the latest Value and Selection the app set
// while waiting for the input method's answer.
type keyWaitState struct {
	pending   bool
	until     time.Time
	value     *waitingValue
	selection *waitingSelection // applied after value
}

func (k *keyWaitState) empty() bool { return k.value == nil && k.selection == nil }

// press records a key press entering the editor's input method at now,
// extending the wait window while keeping any value or selection already
// waiting. It reports whether a value or selection is already waiting so the
// caller can extend its timer.
func (k *keyWaitState) press(now time.Time) (hasWaiting bool) {
	k.pending = true
	k.until = now.Add(keyWaitTime)
	return !k.empty()
}

// active reports whether an in-flight key is still within its wait window at
// now, returning the remaining duration.
func (k *keyWaitState) active(now time.Time) (time.Duration, bool) {
	if !k.pending {
		return 0, false
	}
	rem := k.until.Sub(now)
	if rem <= 0 {
		return 0, false
	}
	return rem, true
}

// holdValue stores a waiting ItemInputValue, dropping any prior waiting
// selection since a value replaces the text it referred to. It reports whether
// the value was held and, if a timer was not yet armed, the duration to arm it
// for.
func (k *keyWaitState) holdValue(text string, count uint32, now time.Time) (held bool, arm time.Duration) {
	rem, ok := k.active(now)
	if !ok {
		return false, 0
	}
	wasEmpty := k.empty()
	k.value, k.selection = &waitingValue{text: text, count: count}, nil
	if wasEmpty {
		return true, rem
	}
	return true, 0
}

// holdSelection stores a waiting ItemSelection, capturing the current edit
// count when count == 0 so an edit by the in-flight key makes it stale. It
// reports whether the selection was held and, if a timer was not yet armed,
// the duration to arm it for.
func (k *keyWaitState) holdSelection(r driver.TextRange, count, editCount uint32, now time.Time) (held bool, arm time.Duration) {
	rem, ok := k.active(now)
	if !ok {
		return false, 0
	}
	if count == 0 {
		count = editCount + 1
	}
	wasEmpty := k.empty()
	k.selection = &waitingSelection{r: r, count: count}
	if wasEmpty {
		return true, rem
	}
	return true, 0
}

// take clears the wait and returns any held value and selection to apply.
func (k *keyWaitState) take() (val *waitingValue, sel *waitingSelection) {
	val, sel = k.value, k.selection
	*k = keyWaitState{}
	return val, sel
}

// mayStartComposition reports whether a key press can start an input method
// composition in a focused field that is not composing yet: printable
// characters, dead and compose/CJK-input keys, and Ctrl+Shift+U for Unicode
// hex entry. Modifier, navigation, function and other shortcut keys never
// start one.
func mayStartComposition(keyval, state uint32, toRune func(uint32) rune) bool {
	const (
		shift   = 1 << 0
		control = 1 << 2
		alt     = 1 << 3
		super   = 1 << 26
		meta    = 1 << 28

		kp0       = 0xffb0
		kp9       = 0xffb9
		kpMul     = 0xffaa
		kpAdd     = 0xffab
		kpSep     = 0xffac
		kpSub     = 0xffad
		kpDec     = 0xffae
		kpDiv     = 0xffaf
		kpEq      = 0xffbd
		deadFirst = 0xfe50
		deadLast  = 0xfe9f
		imFirst   = 0xff20 // Multi_key, Kanji, Henkan, Muhenkan, Hiragana, Katakana, Hangul...
		imLast    = 0xff3f
		funcFirst = 0xfe00
		funcLast  = 0xffff
		unicodeBM = 0x01000000
	)
	mods := state & (control | alt | super | meta)
	if mods != 0 {
		return mods == control && state&shift != 0 && (keyval == 'u' || keyval == 'U')
	}
	switch {
	case keyval >= deadFirst && keyval <= deadLast:
		return true
	case keyval >= imFirst && keyval <= imLast:
		return true
	case keyval >= kp0 && keyval <= kp9:
		return true
	case keyval == kpMul || keyval == kpAdd || keyval == kpSep || keyval == kpSub || keyval == kpDec || keyval == kpDiv || keyval == kpEq:
		return true
	case keyval >= funcFirst && keyval <= funcLast:
		return false
	}
	var r rune
	switch {
	case keyval < 0x100:
		r = rune(keyval)
	case keyval&0xff000000 == unicodeBM:
		r = rune(keyval &^ unicodeBM)
	case toRune != nil:
		r = toRune(keyval)
	}
	return r >= ' ' && unicode.IsPrint(r)
}
