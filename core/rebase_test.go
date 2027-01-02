package core

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// lateField is a controlled field whose platform side runs behind the engine: shown is its text, which takes the value a commit sends only through take, as field.State does.
type lateField struct {
	*host
	t         *testing.T
	in        *node
	value     *Signal[string]
	heard     []string
	sent      []string
	selection TextRange
	shown     string
	count     uint32
	waiting   *driver.MountItem
	silent    bool // the platform does not say what the field showed
}

// newLateField is a field whose app makes of each change what change returns, and clears it on submit.
func newLateField(t *testing.T, input Input, change func(old, text string) string) *lateField {
	f := &lateField{t: t}
	f.host = newHost(t, Size{Width: 200, Height: 400}, func(cx *Scope) Node {
		f.value = NewSignal(cx, "")
		input.TestID, input.Value = "in", f.value.Get
		input.OnChange = func(s string) {
			f.heard = append(f.heard, s)
			if change != nil {
				s = change(f.value.GetUntracked(), s)
			}
			f.value.Set(s)
		}
		input.OnSubmit = func(s string) { f.sent = append(f.sent, s); f.value.Set("") }
		input.OnSelectionChange = func(r TextRange) { f.selection = r }
		return View{Children: []Node{input}}
	})
	f.flush()
	f.take()
	f.in = f.find("in")
	return f
}

// edit is the user leaving text in the field with the caret at at.
func (f *lateField) edit(text string, at int) {
	shown, now := &f.shown, &text
	if before := f.shown; f.silent {
		shown, now = nil, nil
	} else {
		shown = &before
	}
	f.count++
	f.shown = text
	f.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: f.in.id, Text: text, Count: f.count, Shown: shown})
	f.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: f.in.id, Index: at, Count: uint32(at), Shown: now})
}

// keys types each rune of s at caret at, all before the field takes a value. A "<" deletes backward. It returns the caret.
func (f *lateField) keys(s string, at int) int {
	for _, r := range s {
		old := []rune(f.shown)
		if r == '<' {
			at--
			f.edit(string(old[:at])+string(old[at+1:]), at)
		} else {
			at++
			f.edit(string(old[:at-1])+string(r)+string(old[at-1:]), at)
		}
		f.flush()
	}
	return at
}

func (f *lateField) enter() {
	f.tree.Dispatch(driver.Event{Kind: driver.EventSubmitEditing, ID: f.in.id, Text: f.shown, Count: f.count})
}

func (f *lateField) compose(text string, finished bool) {
	f.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: f.in.id, Text: text, Finished: finished})
}

// flush commits, leaving the value on its way to the field.
func (f *lateField) flush() {
	b := f.commit()
	if b == nil {
		return
	}
	for _, it := range b.Items {
		if it.Kind == driver.ItemInputValue {
			f.waiting = &it
		}
	}
}

// take has the value on its way reach the field.
func (f *lateField) take() {
	if it := f.waiting; it != nil && it.Count >= f.count {
		f.shown = it.Value
	}
	f.waiting = nil
}

func (f *lateField) want(heard, sent []string) {
	f.t.Helper()
	if !slices.Equal(f.heard, heard) || !slices.Equal(f.sent, sent) {
		f.t.Fatalf("heard %q, submitted %q; want %q, %q", f.heard, f.sent, heard, sent)
	}
}

// settle has the field take what is on its way, and compares it and the app's value.
func (f *lateField) settle(want string) {
	f.t.Helper()
	f.flush()
	f.take()
	if v := f.value.GetUntracked(); v != want || f.shown != want {
		f.t.Fatalf("the app has %q and the field shows %q, want %q", v, f.shown, want)
	}
}

func TestTypingAfterSubmitLeavesTheSentText(t *testing.T) {
	f := newLateField(t, Input{}, nil)
	f.edit("hello", 5)
	f.enter()
	f.flush()
	f.keys("th", 5)
	f.want([]string{"hello", "t", "th"}, []string{"hello"})
	if want := (TextRange{Start: 2, End: 2}); f.selection != want {
		t.Fatalf("selection %v, want %v", f.selection, want)
	}
	// A second Return sends what came after the first alone, a third nothing.
	f.enter()
	f.enter()
	f.keys("x", 7)
	f.want([]string{"hello", "t", "th", "x"}, []string{"hello", "th", ""})
	f.settle("x")
}

// Whoever clears it, such as a Send button.
func TestTypingAfterTheAppSetTheValue(t *testing.T) {
	for _, c := range []struct{ name, next, keys, want string }{
		{"cleared", "", " you", " you"},
		{"a mention", "@ann ", "hi", "@ann hi"},
		{"a long mention", "@annabelle ", "hi", "@annabelle hi"},
		{"deleting what is gone", "", "<<", ""},
		{"deleting typing", "", "hi<", "h"},
		{"the text sent again", "", "hello", "hello"},
		{"deleting the text sent again", "", "hello<", "hell"},
		{"deleting beside a mention", "@bob", "<", "@bob"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLateField(t, Input{}, nil)
			f.edit("hello", 5)
			f.value.Set(c.next)
			f.flush()
			f.keys(c.keys, 5)
			f.settle(c.want)
		})
	}
	t.Run("not sent yet", func(t *testing.T) {
		f := newLateField(t, Input{}, nil)
		f.edit("hello", 5)
		f.value.Set("")
		f.keys("a", 5)
		f.settle("a")
	})
	t.Run("select all and type", func(t *testing.T) {
		f := newLateField(t, Input{}, nil)
		f.edit("hello", 5)
		f.value.Set("")
		f.flush()
		f.edit("x", 1)
		f.settle("x")
	})
	t.Run("MaxLength", func(t *testing.T) {
		f := newLateField(t, Input{MaxLength: 10}, nil)
		f.edit("hello", 5)
		f.value.Set("12345678")
		f.flush()
		f.edit("helloabcd", 9)
		f.settle("12345678ab")
	})
}

// What the field took ends it, though an edit looks like one of the text sent: "好" and then "好的".
func TestEditAfterTheFieldTookTheValueStaysWhole(t *testing.T) {
	f := newLateField(t, Input{}, nil)
	f.edit("好", 1)
	f.enter()
	f.flush()
	f.take()
	f.edit("好的", 2)
	f.want([]string{"好", "好的"}, []string{"好"})
}

func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, s)
}

func groupedOf(_, s string) string {
	s = digitsOf(s)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// controlled are apps that answer every key with a value of their own.
var controlled = map[string]func(old, text string) string{
	"as it is":    func(_, s string) string { return s },
	"upper case":  func(_, s string) string { return strings.ToUpper(s) },
	"digits":      func(_, s string) string { return digitsOf(s) },
	"grouped":     groupedOf,
	"spaces to -": func(_, s string) string { return strings.ReplaceAll(s, " ", "-") },
	"no spaces":   func(_, s string) string { return strings.ReplaceAll(s, " ", "") },
	"masked":      func(_, s string) string { return strings.Repeat("*", len([]rune(s))) },
	"at most 5": func(old, s string) string {
		if len([]rune(s)) > 5 {
			return old
		}
		return s
	},
	"numbers only": func(old, s string) string {
		if digitsOf(s) != s {
			return old
		}
		return s
	},
	"refuses all": func(old, _ string) string { return old },
}

// Typing faster than the field takes the app's values ends as typing slowly does, with the caret in the middle too, or as it does on a platform that does not say what the field showed: the app then hears the field's own text.
func TestFastTypingInControlledFields(t *testing.T) {
	for name, change := range controlled {
		for _, c := range []struct {
			start string
			at    int
			keys  string
		}{
			{"", 0, "abc"}, {"", 0, "a b c d"}, {"", 0, "1234567"}, {"", 0, "1a2b3"}, {"", 0, "12345678<<<"},
			{"hello", 5, " wo<r"}, {"hello", 2, "xy z"}, {"hello", 2, "xy<<<"}, {"hello", 0, "1 a"},
			{"1234567", 7, "89"}, {"1234567", 2, "89"}, {"1234567", 5, "<<<"}, {"1234567", 3, "0a0<"}, {"1111", 2, "11<"},
		} {
			start := change(c.start, c.start)
			if name == "refuses all" {
				start = "kept"
			}
			at := min(c.at, len(start))
			if name == "grouped" && at == len(c.start) {
				at = len(start)
			}
			run := func(slow, silent bool) *lateField {
				f := newLateField(t, Input{}, change)
				f.silent = silent
				f.value.Set(start)
				f.flush()
				f.take()
				at := at
				for _, r := range c.keys {
					if r == '<' && at == 0 {
						continue
					}
					at = f.keys(string(r), at)
					if typed := f.shown; slow {
						f.take()
						if f.shown != typed {
							// The field's caret stays where the platforms' does.
							at = driver.CaretAfter(typed, at, f.shown)
						}
					}
				}
				f.flush()
				f.take()
				return f
			}
			slow, fast, silent := run(true, false), run(false, false), run(false, true)
			if silent.shown != slow.shown || fast.shown != slow.shown {
				t.Logf("%s: %q into %q at %d: slowly %q, fast %q, without Shown %q", name, c.keys, start, at, slow.shown, fast.shown, silent.shown)
			}
			if fast.shown != slow.shown && fast.shown != silent.shown || fast.value.GetUntracked() != fast.shown {
				t.Errorf("%s: %q into %q at %d is %q (field %q) typed fast, %q slowly; heard %q", name, c.keys, start, at, fast.value.GetUntracked(), fast.shown, slow.shown, fast.heard)
			}
		}
	}
}

// An input method that composes in the field's text: the app hears its own value with the composition, and the field gets it as the composition ends.
func TestCompositionBegunBeforeTheValueCame(t *testing.T) {
	for _, c := range []struct{ name, last, want string }{
		{"committed", "hello你", "你"},
		{"cancelled", "hello", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLateField(t, Input{}, nil)
			f.edit("hello", 5)
			f.enter()
			f.flush()
			f.compose("n", false)
			f.edit("hellon", 6)
			f.waiting = nil // stale by now
			f.flush()
			f.edit("helloni", 7)
			f.flush()
			if f.waiting != nil {
				t.Fatalf("the field was sent %q as the input method composes", f.waiting.Value)
			}
			f.edit(c.last, len([]rune(c.last)))
			f.compose("", true)
			f.want([]string{"hello", "n", "ni", c.want}, []string{"hello"})
			f.settle(c.want)
		})
	}
}

// A composition in a field whose app changes each value commits once.
func TestCompositionInControlledFields(t *testing.T) {
	for name, change := range controlled {
		f := newLateField(t, Input{}, change)
		start := change("ab ", "ab ")
		f.value.Set(start)
		f.flush()
		f.take()
		f.compose("n", false)
		for _, s := range []string{"n", "ni", "ni h", "你好"} {
			f.edit(start+s, len([]rune(start+s)))
			f.flush()
		}
		f.compose("", true)
		if want := change(start, start+"你好"); name != "refuses all" || want == start {
			f.settle(want)
		}
	}
}

// Cancelling a composition in a field whose app rewrites its value in OnChange
// drops the composed letters (including non-1-to-1 rewrites), while committing
// unchanged applies the rewritten value and an external value set mid-composition
// still wins on cancel (#7065).
func TestCancelledCompositionInControlledFields(t *testing.T) {
	rewriters := map[string]func(old, text string) string{
		"ni to XYZ": func(_, s string) string { return strings.ReplaceAll(s, "ni", "XYZ") },
		"n to NN":   func(_, s string) string { return strings.ReplaceAll(s, "n", "NN") },
	}
	maps.Copy(rewriters, controlled)
	for name, change := range rewriters {
		t.Run(name, func(t *testing.T) {
			f := newLateField(t, Input{}, change)
			start := change("ab", "ab")
			if name == "refuses all" {
				start = "kept"
			}
			f.value.Set(start)
			f.flush()
			f.take()

			// Cancel after multi-step composition.
			f.compose("n", false)
			f.edit(start+"n", len([]rune(start+"n")))
			f.flush()
			if f.waiting != nil {
				t.Fatalf("sent %q during composition after first update", f.waiting.Value)
			}
			f.compose("ni", false)
			f.edit(start+"ni", len([]rune(start+"ni")))
			f.flush()
			if f.waiting != nil {
				t.Fatalf("sent %q during composition after second update", f.waiting.Value)
			}
			f.edit(start, len([]rune(start)))
			f.compose("", true)
			f.settle(start)

			// Subsequent typing applies cleanly to the pre-composition text.
			f.edit(start+"c", len([]rune(start+"c")))
			wantAfterC := change(start, start+"c")
			f.settle(wantAfterC)

			// Committing composed text unchanged applies the app's rewritten value once ended.
			f.compose("ni", false)
			f.edit(wantAfterC+"ni", len([]rune(wantAfterC+"ni")))
			f.flush()
			if f.waiting != nil {
				t.Fatalf("sent %q while composing before unchanged commit", f.waiting.Value)
			}
			f.compose("", true)
			wantCommitted := change(wantAfterC, wantAfterC+"ni")
			f.settle(wantCommitted)
		})
	}

	t.Run("non-1-to-1 commit other text", func(t *testing.T) {
		f := newLateField(t, Input{}, func(_, s string) string { return strings.ReplaceAll(s, "ni", "XYZ") })
		f.value.Set("ab")
		f.flush()
		f.take()
		f.compose("ni", false)
		f.edit("abni", 4)
		f.flush()
		f.edit("ab你", 3)
		f.compose("", true)
		f.settle("ab你")
	})

	t.Run("external value set after OnChange rewrite still sends during composition", func(t *testing.T) {
		f := newLateField(t, Input{}, controlled["upper case"])
		f.value.Set("AB")
		f.flush()
		f.take()
		f.compose("ni", false)
		f.edit("ABni", 4)
		f.flush()
		if f.waiting != nil {
			t.Fatalf("sent %q for OnChange rewrite during composition", f.waiting.Value)
		}
		f.value.Set("RESET")
		f.flush()
		if f.waiting == nil || f.waiting.Value != "RESET" {
			t.Fatalf("external value was not sent during composition: waiting=%+v", f.waiting)
		}
	})
}

func TestAlign(t *testing.T) {
	for _, c := range []struct {
		shown, value string
		want         []int
	}{
		{"", "", []int{}},
		{"hello", "", []int{-1, -1, -1, -1, -1}},
		{"hello", "HELLO", []int{0, 1, 2, 3, 4}},
		{"1234567", "1,234,567", []int{0, 2, 3, 4, 6, 7, 8}},
		{"1,2345", "12,345", []int{0, -1, 1, 3, 4, 5}},
		{"a b", "a-b", []int{0, 1, 2}},
		{"helloh", "h", []int{-1, -1, -1, -1, -1, 0}},
		{"nohello", "no", []int{0, 1, -1, -1, -1, -1, -1}},
		{"héé", "***", []int{0, 1, 2}},
	} {
		a := align(c.shown, c.value)
		got := []int{}
		for i, r := range []byte(c.shown) {
			if !utf8.RuneStart(r) {
				continue
			}
			p := -1
			if at, from := a.next(i); at == i {
				p = utf8.RuneCountInString(c.value[:from])
			}
			got = append(got, p)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("align(%q, %q) = %v, want %v", c.shown, c.value, got, c.want)
		}
	}
}

// A selection belongs to the text the app had, whether or not a value goes with it.
func TestSelectionOfAnOlderText(t *testing.T) {
	ref := &Ref{}
	f := newLateField(t, Input{Ref: ref}, nil)
	f.edit("a", 1)
	ref.SetSelection(0, 1)
	f.edit("ab", 2)
	for _, it := range f.commit().Items {
		if it.Kind == driver.ItemSelection && it.Count != 2 {
			t.Fatalf("the selection has count %d, want 2, after the first edit", it.Count)
		}
	}
}

// The ends two texts share are found in chunks, which may end inside a character.
func TestCommonEnds(t *testing.T) {
	long := strings.Repeat("é你a😀", 20)
	for _, c := range []struct {
		a, b       string
		head, tail int
	}{
		{"", "", 0, 0},
		{"", "a", 0, 0},
		{"你", "佢", 0, 0}, // the first byte alone
		{"é", "©", 0, 0}, // the last byte alone
		{long + "x" + long, long + "y" + long, len(long), len(long)},
		{long + "你" + long, long + "佢" + long, len(long), len(long)},
		{long, long, len(long), len(long)},
		{long + long, long, len(long), len(long)},
		{strings.Repeat("\x80", 200), strings.Repeat("\x80", 200) + "a", 200, 0},
	} {
		if head, tail := commonHead(c.a, c.b, false), commonTail(c.a, c.b, false); head != c.head || tail != c.tail {
			t.Errorf("%.20q and %.20q share %d and %d bytes, want %d and %d", c.a, c.b, head, tail, c.head, c.tail)
		}
	}
	if head, tail := commonHead("ÀBCx", "àbcy", true), commonTail("xÀBC", "yàbc", true); head != 4 || tail != 4 {
		t.Errorf("in any case %d and %d bytes, want 4 and 4", head, tail)
	}
}

// Any edit of a text the app kept is that edit, and no edit of another text breaks characters.
func FuzzRebaseEdit(f *testing.F) {
	f.Add("hello", "hellot", "")
	f.Add("1234567", "12937", "1,234,567")
	f.Add("你好", "你们好", "您好")
	f.Fuzz(func(t *testing.T, shown, text, value string) {
		if !utf8.ValidString(shown) || !utf8.ValidString(text) || !utf8.ValidString(value) {
			return
		}
		if got := rebaseEdit(shown, text, shown, 0); got != text {
			t.Errorf("an edit of the text shown is %q, want %q", got, text)
		}
		if got := rebaseEdit(shown, text, value, 0); !utf8.ValidString(got) {
			t.Errorf("not valid: %q", got)
		}
		placed(shown, value, TextRange{Start: 1, End: driver.UTF16Len(shown)})
	})
}
