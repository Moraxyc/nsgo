package core

import (
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// composedEdit holds the state of an in-flight composition whose edits the app
// answered in OnChange rather than replacing externally: value is the app's
// value after the last edit, withheld from the field while composing so
// cancelling the composition does not resurrect rewritten letters, and
// baseShown/baseValue are what the field showed and what the app held before
// the composition's first edit.
type composedEdit struct {
	value     string
	baseShown string
	baseValue string
}

// rebase is the text the app hears of ev, a field's edit. A value the app set takes a moment to reach the field, and an edit made meanwhile is one of the text the field still showed: the app hears it made to its own value, or what it cleared, formatted or refused would come back. ok is false for an edit of the app's value itself, heard as it is.
func (in *inputNode) rebase(ev driver.Event) (text string, ok bool) {
	if ev.Shown == nil || in.valueFn == nil {
		in.composed = nil
		return ev.Text, false
	}
	if in.composing && in.composed != nil && in.value == in.composed.value {
		shown, base := in.composed.baseShown, in.composed.baseValue
		if shown == base {
			text = ev.Text
		} else {
			text = rebaseEdit(shown, ev.Text, base, in.config.MaxLength)
		}
		if *ev.Shown != in.value {
			in.typedCaret, in.listCaret = 0, 0
			return text, true
		}
		return text, false
	}
	var baseShown, baseValue string
	if in.composing {
		baseShown, baseValue = *ev.Shown, in.value
	}
	if *ev.Shown == in.value {
		if in.composing {
			in.composed = &composedEdit{value: ev.Text, baseShown: baseShown, baseValue: baseValue}
		} else {
			in.composed = nil
		}
		return ev.Text, false
	}
	in.typedCaret, in.listCaret = 0, 0
	text = rebaseEdit(*ev.Shown, ev.Text, in.value, in.config.MaxLength)
	if in.composing {
		in.composed = &composedEdit{value: text, baseShown: baseShown, baseValue: baseValue}
	} else {
		in.composed = nil
	}
	return text, true
}

// composesEdit reports whether the field's value came from answering an edit
// while an input method composes. The field gets it once the composition ends:
// holding it on the platform would apply it when the user cancels.
func (in *inputNode) composesEdit() bool {
	return in.composing && in.composed != nil && in.value == in.composed.value
}

// rebaseEdit makes the edit that turned shown into text to value instead, which the app made of shown, leaving no more than maxLength UTF-16 units of what it inserts when that is set.
func rebaseEdit(shown, text, value string, maxLength int) string {
	start := commonHead(shown, text, false)
	tail := commonTail(shown[start:], text[start:], false)
	end := len(shown) - tail
	a := align(shown, value)
	at, from := a.next(start)
	to := from
	if at < end {
		to = a.endBefore(end)
	}
	before, added, after := value[:from], text[start:len(text)-tail], value[to:]
	if maxLength > 0 {
		added, _ = driver.LimitEdit(before+after, 0, added, maxLength)
	}
	return before + added + after
}

// placed is r, a selection in shown, in value, which the app made of it.
func placed(shown, value string, r TextRange) TextRange {
	if shown == value {
		return r
	}
	a := align(shown, value)
	offset := func(units int) int {
		_, to := a.next(driver.UTF16Offset(shown, units))
		return driver.UTF16Len(value[:to])
	}
	start := offset(r.Start)
	if r.End == r.Start {
		return TextRange{Start: start, End: start}
	}
	return TextRange{Start: start, End: offset(r.End)}
}

// alignment is where the characters of a text went in the one an app made of it. All offsets are bytes.
type alignment struct {
	shown, value string
	// head and tail are how much the two share at their ends, in any case.
	head, tail int
	// middle is each character of shown between them.
	middle []aligned
}

// aligned is a character at at in shown, and from to to in value; from is -1 when the app took it out.
type aligned struct{ at, from, to int }

// alignCells bounds the work align does past the ends two texts share.
const alignCells = 1 << 18

// align finds what each character of shown became in value: the longest common subsequence in any case, and between its characters, those of stretches as long in both one by one, as a mask's or an upper case's are. The end they share more of is matched first, and with as much at both the last, as the user types on there.
func align(shown, value string) alignment {
	a := alignment{shown: shown, value: value}
	a.head, a.tail = commonHead(shown, value, true), commonTail(shown, value, true)
	if a.head > a.tail {
		a.tail = commonTail(shown[a.head:], value[a.head:], true)
	} else {
		a.head = commonHead(shown[:len(shown)-a.tail], value[:len(value)-a.tail], true)
	}
	inShown, inValue := shown[a.head:len(shown)-a.tail], value[a.head:len(value)-a.tail]
	if inShown == "" || inValue == "" {
		return a
	}
	if rows, cols := utf8.RuneCountInString(inShown), utf8.RuneCountInString(inValue); rows != cols && rows > alignCells/cols {
		return a // too long to align, and not one by one
	}
	old, now := []rune(inShown), []rune(inValue)
	pairs := matchRunes(old, now)
	starts := make([]int, 0, len(now)+1)
	for i := range inValue {
		starts = append(starts, a.head+i)
	}
	starts = append(starts, len(value)-a.tail)
	a.middle = make([]aligned, 0, len(old))
	for i := range inShown {
		c := aligned{at: a.head + i, from: -1}
		if p := pairs[len(a.middle)]; p >= 0 {
			c.from, c.to = starts[p], starts[p+1]
		}
		a.middle = append(a.middle, c)
	}
	return a
}

// next is the first character of shown at or after i that is left in value, and where it is there, or the ends of both. It is where offset i goes: in front of what follows, as a field's caret stays (driver.CaretAfter).
func (a *alignment) next(i int) (at, from int) {
	if i < a.head {
		return i, i
	}
	if tail := len(a.shown) - a.tail; i >= tail {
		return i, len(a.value) - (len(a.shown) - i)
	}
	for _, c := range a.middle[a.search(i):] {
		if c.from >= 0 {
			return c.at, c.from
		}
	}
	return len(a.shown) - a.tail, len(a.value) - a.tail
}

// endBefore is where the last character of shown before i that is left in value ends there.
func (a *alignment) endBefore(i int) int {
	if i <= a.head {
		return i
	}
	if tail := len(a.shown) - a.tail; i > tail {
		return len(a.value) - (len(a.shown) - i)
	}
	for _, c := range slices.Backward(a.middle[:a.search(i)]) {
		if c.from >= 0 {
			return c.to
		}
	}
	return a.head
}

// search is the first of middle at or after i.
func (a *alignment) search(i int) int {
	at, _ := slices.BinarySearchFunc(a.middle, i, func(c aligned, i int) int { return c.at - i })
	return at
}

// matchRunes finds the rune of value that each of shown became, or -1.
func matchRunes(shown, value []rune) []int {
	at := make([]int, len(shown))
	for i := range at {
		at[i] = -1
	}
	if rows, cols := len(shown), len(value); rows <= alignCells/cols {
		// longest[i*(cols+1)+j] is the longest of shown[i:] and value[j:].
		longest := make([]int32, (rows+1)*(cols+1))
		cell := func(i, j int) *int32 { return &longest[i*(cols+1)+j] }
		for i := rows - 1; i >= 0; i-- {
			for j := cols - 1; j >= 0; j-- {
				if sameFold(shown[i], value[j]) {
					*cell(i, j) = *cell(i+1, j+1) + 1
				} else {
					*cell(i, j) = max(*cell(i+1, j), *cell(i, j+1))
				}
			}
		}
		// Fewer than half of the shorter one's are chance: the app put another text there.
		related := 2*int(*cell(0, 0)) >= min(rows, cols)
		for i, j := 0, 0; related && i < rows && j < cols; {
			switch {
			case sameFold(shown[i], value[j]):
				at[i] = j
				i++
				j++
			case *cell(i+1, j) >= *cell(i, j+1):
				i++
			default:
				j++
			}
		}
	}
	for i, next := 0, 0; i < len(at); {
		if at[i] >= 0 {
			next = at[i] + 1
			i++
			continue
		}
		end, stop := i, len(value)
		for end < len(at) && at[end] < 0 {
			end++
		}
		if end < len(at) {
			stop = at[end]
		}
		if stop-next == end-i {
			for ; i < end; i++ {
				at[i] = next
				next++
			}
		}
		i = end
	}
	return at
}

func sameFold(a, b rune) bool { return a == b || unicode.ToLower(a) == unicode.ToLower(b) }

// sharedChunk is how many bytes commonHead and commonTail compare at once.
const sharedChunk = 64

// commonHead is how many bytes of whole characters a and b start with alike, in any case with fold.
func commonHead(a, b string, fold bool) int {
	n := 0
	for {
		for n+sharedChunk <= min(len(a), len(b)) && a[n:n+sharedChunk] == b[n:n+sharedChunk] {
			n += sharedChunk
		}
		for back := 0; back < utf8.UTFMax-1 && n > 0 && n < len(a) && !utf8.RuneStart(a[n]); back++ {
			n--
		}
		r, size := utf8.DecodeRuneInString(a[n:])
		s, other := utf8.DecodeRuneInString(b[n:])
		if size == 0 || size != other || a[n:n+size] != b[n:n+size] && (!fold || !sameFold(r, s) || r == utf8.RuneError) {
			return n
		}
		n += size
	}
}

// commonTail is how many bytes of whole characters a and b end with alike, in any case with fold.
func commonTail(a, b string, fold bool) int {
	n := 0
	for {
		for n+sharedChunk <= min(len(a), len(b)) && a[len(a)-n-sharedChunk:len(a)-n] == b[len(b)-n-sharedChunk:len(b)-n] {
			n += sharedChunk
		}
		for back := 0; back < utf8.UTFMax-1 && n > 0 && !utf8.RuneStart(a[len(a)-n]); back++ {
			n--
		}
		r, size := utf8.DecodeLastRuneInString(a[:len(a)-n])
		s, other := utf8.DecodeLastRuneInString(b[:len(b)-n])
		if size == 0 || size != other || a[len(a)-n-size:len(a)-n] != b[len(b)-n-size:len(b)-n] && (!fold || !sameFold(r, s) || r == utf8.RuneError) {
			return n
		}
		n += size
	}
}

// selectText queues a selection of the text the app heard last. It goes when the user edited the field since, as the app's value does: it would move the caret in what they typed.
func (t *Tree) selectText(n *node, r TextRange) {
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemSelection, ID: n.id, Selection: r, Count: n.input.count + 1})
}
