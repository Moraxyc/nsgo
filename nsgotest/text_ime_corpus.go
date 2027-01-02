package nsgotest

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

// RunTextIMECorpus runs the shared Unicode, selection, and IME composition
// test corpus against the active nsgotest host (headless by default, or any
// native/web target under `nsgo test -target`).
//
// Single-app targets that permit one Start per test process can invoke each
// ContractTextIME* helper in its own top-level Test function.
func RunTextIMECorpus(t *testing.T, opts ...Option) {
	t.Helper()
	t.Run("CJKPreeditCommitCancel", func(t *testing.T) {
		ContractTextIMECJKPreeditCommitCancel(t, opts...)
	})
	t.Run("EmojiAndZWJ", func(t *testing.T) {
		ContractTextIMEEmojiAndZWJ(t, opts...)
	})
	t.Run("RTLAndBiDi", func(t *testing.T) {
		ContractTextIMERTLAndBiDi(t, opts...)
	})
	t.Run("FocusLossMidComposition", func(t *testing.T) {
		ContractTextIMEFocusLossMidComposition(t, opts...)
	})
	t.Run("ExternalValueUpdateMidComposition", func(t *testing.T) {
		ContractTextIMEExternalValueUpdateMidComposition(t, opts...)
	})
	t.Run("ValueSetMidComposition", func(t *testing.T) {
		ContractTextIMEValueSetMidComposition(t, opts...)
	})
	t.Run("SelectionSetMidComposition", func(t *testing.T) {
		ContractTextIMESelectionSetMidComposition(t, opts...)
	})
	t.Run("WindowTeardownMidComposition", func(t *testing.T) {
		ContractTextIMEWindowTeardownMidComposition(t, opts...)
	})
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// ContractTextIMECJKPreeditCommitCancel verifies Japanese, Chinese, and Korean
// IME preedit, cancellation, commit, and caret-anchor reporting.
func ContractTextIMECJKPreeditCommitCancel(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		mu          sync.Mutex
		valueSig    *core.Signal[string]
		composing   bool
		compHistory []core.Composition
		caretMoves  []core.Bounds
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		valueSig = core.NewSignal(cx, "")
		return core.View{
			Style: core.Style{Padding: core.All(12), Gap: 8},
			Children: []core.Node{
				core.Input{
					TestID:    "ime-field",
					Value:     valueSig.Get,
					AutoFocus: true,
					Style:     core.Style{Width: core.Pt(300), Height: core.Pt(36)},
					OnChange:  func(v string) { valueSig.Set(v) },
					OnCompositionChange: func(c core.Composition) {
						mu.Lock()
						composing = c.Composing
						compHistory = append(compHistory, c)
						mu.Unlock()
					},
					OnCaretMove: func(ev core.CaretEvent) {
						mu.Lock()
						caretMoves = append(caretMoves, ev.Frame)
						mu.Unlock()
					},
				},
			},
		}
	}, contractOpts(opts, Size(360, 140))...)

	app.Focus("id:ime-field")

	cases := []struct {
		name    string
		preedit string
		commit  string
	}{
		{name: "Japanese", preedit: "にほんご", commit: "日本語"},
		{name: "Chinese", preedit: "nihao", commit: "你好世界"},
		{name: "Korean", preedit: "한글", commit: "한글입력"},
	}

	for _, tc := range cases {
		app.Post(func() { valueSig.Set("") })
		app.Settle()

		mu.Lock()
		compHistory = nil
		mu.Unlock()

		// 1. Preedit followed by cancel leaves the value untouched and ends composition.
		app.Compose("id:ime-field", tc.preedit)
		mu.Lock()
		inComp := composing
		mu.Unlock()
		if !inComp {
			t.Fatalf("%s: Compose(%q) did not enter composing state", tc.name, tc.preedit)
		}

		app.Compose("id:ime-field", "")
		mu.Lock()
		stillComp := composing
		mu.Unlock()
		if stillComp {
			t.Fatalf("%s: Compose(\"\") did not end composition", tc.name)
		}
		if got := app.Find("id:ime-field").Text; got != "" {
			t.Fatalf("%s: cancelled composition mutated value to %q", tc.name, got)
		}

		// 2. Preedit followed by commit delivers committed text and ends composition.
		app.Compose("id:ime-field", tc.preedit)
		app.Commit("id:ime-field", tc.commit)

		mu.Lock()
		stillComp = composing
		history := slices.Clone(compHistory)
		moves := slices.Clone(caretMoves)
		mu.Unlock()

		if stillComp {
			t.Fatalf("%s: Commit(%q) left composing state active", tc.name, tc.commit)
		}
		if got := app.Find("id:ime-field").Text; !strings.Contains(got, tc.commit) {
			t.Fatalf("%s: value after Commit = %q, want substring %q", tc.name, got, tc.commit)
		}
		if len(history) < 2 || history[len(history)-1].Composing {
			t.Fatalf("%s: composition history did not terminate cleanly: %+v", tc.name, history)
		}
		for _, b := range moves {
			if b.Size.Height < 0 || b.Size.Width < 0 {
				t.Fatalf("%s: negative caret anchor bounds: %+v", tc.name, b)
			}
		}
	}
}

// ContractTextIMEEmojiAndZWJ verifies multi-codepoint Emoji ZWJ sequences,
// skin-tone modifiers, regional flags, and UTF-16 selection preservation.
func ContractTextIMEEmojiAndZWJ(t *testing.T, opts ...Option) {
	t.Helper()

	const (
		prefix  = "Hi "
		family  = "👨‍👩‍👧‍👦"
		thumbs  = "👍🏽"
		flagJP  = "🇯🇵"
		tech    = "👩‍💻"
		suffix  = " 中文"
		initial = prefix + family + " " + thumbs + " " + flagJP + " " + tech + suffix
	)

	var (
		fieldRef = &core.Ref{}
		valueSig *core.Signal[string]
		mu       sync.Mutex
		lastSel  core.TextRange
		gotSel   bool
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		valueSig = core.NewSignal(cx, initial)
		return core.View{
			Style: core.Style{Padding: core.All(12), Gap: 8},
			Children: []core.Node{
				core.Input{
					TestID:    "emoji-field",
					Ref:       fieldRef,
					Value:     valueSig.Get,
					AutoFocus: true,
					Style:     core.Style{Width: core.Pt(320), Height: core.Pt(36)},
					OnChange:  valueSig.Set,
					OnSelectionChange: func(r core.TextRange) {
						mu.Lock()
						lastSel = r
						gotSel = true
						mu.Unlock()
					},
				},
				core.Text{
					TestID:  "emoji-text",
					Content: initial,
					Style:   core.Style{FontSize: 16},
				},
			},
		}
	}, contractOpts(opts, Size(360, 160))...)

	app.Focus("id:emoji-field")

	if got := app.Find("id:emoji-field").Text; got != initial {
		t.Fatalf("initial emoji field value = %q, want %q", got, initial)
	}
	if b := app.Find("id:emoji-text").Bounds(); b.Size.Width <= 0 || b.Size.Height <= 0 {
		t.Fatalf("emoji text bounds = %+v, want non-zero", b)
	}

	// Verify exact UTF-16 cluster ranges via Ref.SetSelection across ZWJ and
	// surrogate-pair sequences without splitting code units.
	familyStart := utf16Len(prefix)
	familyEnd := familyStart + utf16Len(family)
	thumbsStart := familyEnd + 1
	thumbsEnd := thumbsStart + utf16Len(thumbs)
	fullEnd := utf16Len(initial)

	for _, want := range []core.TextRange{
		{Start: familyStart, End: familyEnd},
		{Start: thumbsStart, End: thumbsEnd},
		{Start: fullEnd, End: fullEnd},
	} {
		app.Post(func() { fieldRef.SetSelection(want.Start, want.End) })
		app.Settle()

		v := app.Find("id:emoji-field")
		if v.Text != initial {
			t.Fatalf("SetSelection(%+v) altered text to %q", want, v.Text)
		}
		if v.Selection != want {
			t.Fatalf("field Selection = %+v, want %+v", v.Selection, want)
		}
	}

	// Headless Select also drives OnSelectionChange at exact UTF-16 offsets.
	if Target() == "" {
		app.Select("id:emoji-field", familyStart, familyEnd)
		mu.Lock()
		sel, ok := lastSel, gotSel
		mu.Unlock()
		if !ok || sel != (core.TextRange{Start: familyStart, End: familyEnd}) {
			t.Fatalf("OnSelectionChange = (%+v, %v), want (%d..%d, true)", sel, ok, familyStart, familyEnd)
		}
	}
}

// ContractTextIMERTLAndBiDi verifies Arabic/Hebrew RTL and mixed BiDi text
// layout, UTF-16 selection ranges, and caret movement in RTL and LTR fields.
func ContractTextIMERTLAndBiDi(t *testing.T, opts ...Option) {
	t.Helper()

	const (
		hebrew = "שלום"
		arabic = "مرحبا بالعالم"
		mixed  = "Hello " + hebrew + " 2026 " + arabic
	)

	var (
		rtlRef   = &core.Ref{}
		valueSig *core.Signal[string]
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		valueSig = core.NewSignal(cx, mixed)
		return core.View{
			Style: core.Style{Padding: core.All(12), Gap: 8},
			Children: []core.Node{
				core.Input{
					TestID:    "rtl-field",
					Ref:       rtlRef,
					Value:     valueSig.Get,
					AutoFocus: true,
					Style: core.Style{
						Width:            core.Pt(320),
						Height:           core.Pt(36),
						WritingDirection: core.WritingRTL,
					},
					OnChange: valueSig.Set,
				},
				core.Text{
					TestID:  "bidi-text",
					Content: mixed,
					Style: core.Style{
						FontSize:         15,
						WritingDirection: core.WritingRTL,
					},
				},
			},
		}
	}, contractOpts(opts, Size(360, 160))...)

	app.Focus("id:rtl-field")

	if got := app.Find("id:rtl-field").Text; got != mixed {
		t.Fatalf("RTL field value = %q, want %q", got, mixed)
	}
	if b := app.Find("id:bidi-text").Bounds(); b.Size.Width <= 0 || b.Size.Height <= 0 {
		t.Fatalf("RTL BiDi text bounds = %+v, want non-zero", b)
	}

	hebrewStart := utf16Len("Hello ")
	hebrewEnd := hebrewStart + utf16Len(hebrew)
	arabicStart := utf16Len("Hello " + hebrew + " 2026 ")
	arabicEnd := utf16Len(mixed)

	for _, want := range []core.TextRange{
		{Start: 0, End: 0},
		{Start: hebrewStart, End: hebrewEnd},
		{Start: arabicStart, End: arabicEnd},
		{Start: arabicEnd, End: arabicEnd},
	} {
		app.Post(func() { rtlRef.SetSelection(want.Start, want.End) })
		app.Settle()

		v := app.Find("id:rtl-field")
		if v.Text != mixed {
			t.Fatalf("RTL SetSelection(%+v) altered text to %q", want, v.Text)
		}
		if v.Selection != want {
			t.Fatalf("RTL Selection = %+v, want %+v", v.Selection, want)
		}
	}
}

// ContractTextIMEFocusLossMidComposition verifies that losing focus or becoming
// disabled/read-only while an IME composition is active ends the composition
// cleanly before OnBlur without leaving dangling composing state.
func ContractTextIMEFocusLossMidComposition(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		mu          sync.Mutex
		events      []string
		valueSig    *core.Signal[string]
		disabledSig *core.Signal[bool]
		readonlySig *core.Signal[bool]
		firstRef    = &core.Ref{}
		secondRef   = &core.Ref{}
	)
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(events)
	}

	app := Start(t, func(cx *core.Scope) core.Node {
		valueSig = core.NewSignal(cx, "")
		disabledSig = core.NewSignal(cx, false)
		readonlySig = core.NewSignal(cx, false)
		field := core.Style{Width: core.Pt(300), Height: core.Pt(32)}
		return core.View{
			Style: core.Style{Padding: core.All(10), Gap: 10},
			Children: []core.Node{
				core.Input{
					TestID:       "first-field",
					Ref:          firstRef,
					Value:        valueSig.Get,
					Disabled:     disabledSig.Get,
					ReadonlyFunc: readonlySig.Get,
					AutoFocus:    true,
					Style:        field,
					OnChange:     func(v string) { valueSig.Set(v); record("change") },
					OnCompositionChange: func(c core.Composition) {
						if c.Composing {
							record("composition")
						} else {
							record("end")
						}
					},
					OnFocus: func() { record("focus") },
					OnBlur:  func() { record("blur") },
				},
				core.Input{
					TestID: "second-field",
					Ref:    secondRef,
					Style:  field,
				},
			},
		}
	}, contractOpts(opts, Size(340, 140))...)

	transitions := []struct {
		name      string
		expectEnd bool
		expectBlr bool
		trigger   func()
	}{
		{
			name:      "click-other",
			expectEnd: true,
			expectBlr: true,
			trigger:   func() { app.Press("id:second-field") },
		},
		{
			name:      "programmatic-focus",
			expectEnd: true,
			expectBlr: true,
			trigger: func() {
				app.Post(secondRef.Focus)
				app.Settle()
			},
		},
		{
			name:      "disable",
			expectEnd: true,
			expectBlr: true,
			trigger: func() {
				app.Post(func() { disabledSig.Set(true) })
				app.Settle()
			},
		},
		{
			name:      "readonly",
			expectEnd: true,
			expectBlr: false,
			trigger: func() {
				app.Post(func() { readonlySig.Set(true) })
				app.Settle()
			},
		},
	}

	for _, tr := range transitions {
		app.Post(func() {
			disabledSig.Set(false)
			readonlySig.Set(false)
			valueSig.Set("")
		})
		app.Settle()
		app.Focus("id:first-field")

		mu.Lock()
		events = nil
		mu.Unlock()

		app.Compose("id:first-field", "ni")
		tr.trigger()

		evs := snapshot()
		endIdx := slices.Index(evs, "end")
		blurIdx := slices.Index(evs, "blur")
		if tr.expectEnd && endIdx < 0 {
			t.Fatalf("%s: expected composition end event, got %v", tr.name, evs)
		}
		if tr.expectBlr {
			if blurIdx < 0 {
				t.Fatalf("%s: expected blur event, got %v", tr.name, evs)
			}
			if endIdx > blurIdx {
				t.Fatalf("%s: composition end (%d) arrived after blur (%d): %v", tr.name, endIdx, blurIdx, evs)
			}
		}
		if got := app.Find("id:first-field").Composing; got != "" {
			t.Fatalf("%s: dangling composing text %q after transition", tr.name, got)
		}
	}
}

// ContractTextIMEExternalValueUpdateMidComposition verifies that a controlled
// Input holds external Value updates while an IME composition is active and
// reconciles cleanly once composition ends or commits.
func ContractTextIMEExternalValueUpdateMidComposition(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		mu        sync.Mutex
		composing bool
		valueSig  *core.Signal[string]
	)

	app := Start(t, func(cx *core.Scope) core.Node {
		valueSig = core.NewSignal(cx, "start")
		return core.View{
			Style: core.Style{Padding: core.All(12)},
			Children: []core.Node{
				core.Input{
					TestID:    "ctrl-field",
					Value:     valueSig.Get,
					AutoFocus: true,
					Style:     core.Style{Width: core.Pt(300), Height: core.Pt(36)},
					OnChange:  valueSig.Set,
					OnCompositionChange: func(c core.Composition) {
						mu.Lock()
						composing = c.Composing
						mu.Unlock()
					},
				},
			},
		}
	}, contractOpts(opts, Size(340, 120))...)

	app.Focus("id:ctrl-field")

	// 1. External update mid-composition is held until composition cancels.
	app.Compose("id:ctrl-field", "nihao")
	app.Post(func() { valueSig.Set("external-sync") })
	app.Settle()

	mu.Lock()
	stillComp := composing
	mu.Unlock()
	if !stillComp {
		t.Fatal("external Value update prematurely ended active composition")
	}
	if Target() == "" && app.Find("id:ctrl-field").Text == "external-sync" {
		t.Fatal("external Value update overwrote field while composing")
	}

	app.Compose("id:ctrl-field", "")
	if got := app.Find("id:ctrl-field").Text; got != "external-sync" {
		t.Fatalf("after cancelling composition, held value = %q, want %q", got, "external-sync")
	}

	// 2. External update mid-composition followed by user commit keeps user commit.
	app.Post(func() { valueSig.Set("") })
	app.Settle()
	app.Compose("id:ctrl-field", "kan")
	app.Post(func() { valueSig.Set("stale-external") })
	app.Settle()
	app.Commit("id:ctrl-field", "看")

	mu.Lock()
	stillComp = composing
	mu.Unlock()
	if stillComp {
		t.Fatal("composition stayed active after Commit")
	}
	if got := app.Find("id:ctrl-field").Text; !strings.Contains(got, "看") {
		t.Fatalf("value after Commit = %q, want committed text %q", got, "看")
	}
}

// ContractTextIMEValueSetMidComposition verifies what becomes of a Value the
// app sets while an input method composes. A composition that ends with nothing
// committed leaves the value the app set last, which no OnChange reports back
// as typed. A commit of text the app has not heard is an edit of the text
// from before that value: the app hears it made to its value, and the field
// shows what the app makes of it. HarmonyOS does not say what the field showed
// (driver.Event.Shown), and the app hears the field's text there, without its
// value. Text committed as it was composed, as when the focus leaves, is news
// only on Windows, on Linux and headless without InlineComposition, where the
// app hears it no sooner: elsewhere the app's value stands, so a draft cleared
// as it is sent stays cleared.
func ContractTextIMEValueSetMidComposition(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		mu        sync.Mutex
		log       []string
		value     *core.Signal[string]
		upper     *core.Signal[string]
		selection core.TextRange
		follows   = &core.Ref{}
		rejects   = &core.Ref{}
		rewrites  = &core.Ref{}
	)
	add := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	heard := func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := log
		log = nil
		return got
	}
	field := func(name string, ref *core.Ref, value func() string, change func(string)) core.Node {
		return core.Input{
			TestID: name, Ref: ref, Value: value,
			Style: core.Style{Width: core.Pt(300), Height: core.Pt(36)},
			OnChange: func(s string) {
				add("change " + s)
				change(s)
			},
			OnSelectionChange: func(r core.TextRange) {
				mu.Lock()
				selection = r
				mu.Unlock()
			},
			OnCompositionChange: func(c core.Composition) {
				if !c.Composing {
					add("end")
				}
			},
		}
	}
	app := Start(t, func(cx *core.Scope) core.Node {
		value = core.NewSignal(cx, "")
		upper = core.NewSignal(cx, "")
		return core.View{
			Style: core.Style{Padding: core.All(12), Gap: 8},
			Children: []core.Node{
				field("follows", follows, value.Get, value.Set),
				field("rejects", rejects, func() string { return "fixed" }, func(string) {}),
				field("rewrites", rewrites, upper.Get, func(s string) { upper.Set(strings.ToUpper(s)) }),
				core.View{
					TestID: "send", Style: core.Style{Width: core.Pt(60), Height: core.Pt(30)},
					OnPress: func(core.PressEvent) { value.Set("") },
				},
			},
		}
	}, contractOpts(opts, Size(340, 230))...)

	// What text committed as it was composed leaves: the app's value where the app has heard the text, else the commit.
	inText := slices.Contains([]string{"macos", "ios", "ios_simulator", "tvos", "tvos_simulator", "android", "web"}, Target()) || Target() == "" && app.inlineComposition
	// rebased is what a commit makes of the value "the app's" set after "start".
	rebased := func(committed string) string {
		if Target() == "harmonyos" {
			return "start" + committed
		}
		return "the app's" + committed
	}
	asComposed, heardFollows, heardRejects := rebased("ni"), []string{"change " + rebased("ni"), "end"}, []string{"change fixedni", "end"}
	heardRewriteCancel, heardRewriteAsComposed := []string{"end"}, []string{"change STARTni", "end"}
	if inText {
		asComposed, heardFollows, heardRejects = "the app's", []string{"end"}, []string{"end"}
		heardRewriteCancel, heardRewriteAsComposed = []string{"change START", "end"}, []string{"end"}
	}

	set := func(s string) func(string) {
		return func(string) {
			app.Post(func() { value.Set(s) })
			app.Settle()
		}
	}
	compose := func(s string) func(string) { return func(id string) { app.Compose(id, s) } }
	commit := func(s string) func(string) { return func(id string) { app.Commit(id, s) } }
	post := func(fn func()) func(string) {
		return func(string) {
			app.Post(fn)
			app.Settle()
		}
	}
	send := func(string) { app.Press("id:send") }
	type step = func(id string)
	for _, c := range []struct {
		name, field string
		before      []step // up to the app's last value
		after       []step // how the composition ends
		want        string
		heard       []string // after the app's last value
	}{
		{"cancelled", "follows", []step{compose("ni"), set("the app's")}, []step{compose("")}, "the app's", []string{"end"}},
		{"cancelled, a shorter value", "follows", []step{compose("ni"), set("s")}, []step{compose("")}, "s", []string{"end"}},
		{"cancelled, emptied", "follows", []step{compose("ni"), set("")}, []step{compose("")}, "", []string{"end"}},
		{"cancelled, several values", "follows", []step{compose("ni"), set("one"), set("two"), set("three")}, []step{compose("")}, "three", []string{"end"}},
		{"cancelled, the text from before", "follows", []step{compose("ni"), set("one"), set("start")}, []step{compose("")}, "start", []string{"end"}},
		{"deleted", "follows", []step{compose("ni"), compose("n"), set("the app's")}, []step{compose("")}, "the app's", []string{"end"}},
		{"cancelled, the app rejects", "rejects", []step{compose("ni"), compose("nih")}, []step{compose("")}, "fixed", []string{"end"}},
		{"cancelled, the app rewrites", "rewrites", []step{compose("ni")}, []step{compose("")}, "START", heardRewriteCancel},
		{"committed", "follows", []step{compose("ni"), set("the app's")}, []step{commit("你")}, rebased("你"), []string{"change " + rebased("你"), "end"}},
		{"committed as composed", "follows", []step{compose("ni"), set("the app's")}, []step{commit("ni")}, asComposed, heardFollows},
		{"committed, the app rejects", "rejects", []step{compose("ni")}, []step{commit("你")}, "fixed", []string{"change fixed你", "end"}},
		{"committed as composed, the app rejects", "rejects", []step{compose("ni")}, []step{commit("ni")}, "fixed", heardRejects},
		{"committed, the app rewrites", "rewrites", []step{compose("ni")}, []step{commit("你")}, "START你", []string{"change START你", "end"}},
		{"committed as composed, the app rewrites", "rewrites", []step{compose("ni")}, []step{commit("ni")}, "STARTNI", heardRewriteAsComposed},
		{"the focus lost", "follows", []step{compose("ni"), set("the app's")}, []step{post(follows.Blur)}, asComposed, heardFollows},
		{"sent, then committed as composed", "follows", []step{compose("ni"), send}, []step{commit("ni")}, "", []string{"end"}},
		{"sent, then the focus lost", "follows", []step{compose("ni"), send}, []step{post(follows.Blur)}, "", []string{"end"}},
		{"ended by the app", "follows", []step{compose("ni"), set("the app's")}, []step{post(follows.CommitComposition)}, "the app's", []string{"end"}},
	} {
		if strings.HasPrefix(c.name, "sent") && !inText {
			continue // The press may end the composition itself, before OnPress.
		}
		id, ref, start := "id:"+c.field, follows, "start"
		switch c.field {
		case "rejects":
			ref, start = rejects, "fixed"
		case "rewrites":
			ref, start = rewrites, "START"
		}
		app.Post(func() {
			value.Set("start")
			upper.Set("START")
		})
		app.Settle()
		app.Post(func() {
			ref.Focus()
			ref.SetSelection(5, 5)
		})
		app.Settle()
		if got := app.Find(id).Text; got != start {
			t.Errorf("%s: the field starts with %q, want %q", c.name, got, start)
		}
		for _, s := range c.before {
			s(id)
		}
		heard()
		for _, s := range c.after {
			s(id)
		}
		app.Settle()
		got := heard()
		if Target() == "" && !inText && len(got) > len(c.heard) {
			// Headless, a commit types its characters one by one.
			got = got[len(got)-len(c.heard):]
		}
		if !slices.Equal(got, c.heard) {
			t.Errorf("%s: the app heard %q, want %q", c.name, got, c.heard)
		}
		v := app.Find(id)
		if v.Text != c.want {
			t.Errorf("%s: the field holds %q, want %q", c.name, v.Text, c.want)
		}
		if c.field == "follows" || c.field == "rewrites" {
			sig := value
			if c.field == "rewrites" {
				sig = upper
			}
			var got string
			app.Post(func() { got = sig.GetUntracked() })
			app.Settle()
			if got != c.want {
				t.Errorf("%s: the app holds %q, want %q", c.name, got, c.want)
			}
		}
		mu.Lock()
		r := selection
		mu.Unlock()
		// A commit moves the caret, which a value of the app's does unreported.
		if n := utf16Len(c.want); len(c.heard) > 1 && c.field == "follows" && r.End > n {
			t.Errorf("%s: the app heard the selection %+v in %d units", c.name, r, n)
		}
		// Typing goes on from a caret in range, with no edit lost or doubled.
		app.Post(ref.Focus)
		app.Settle()
		app.Type(id, "!")
		var changes []string
		for _, s := range heard() {
			if s, ok := strings.CutPrefix(s, "change "); ok {
				changes = append(changes, s)
			}
		}
		if len(changes) != 1 || strings.Replace(changes[0], "!", "", 1) != c.want {
			t.Errorf("%s: typing after it reported %q, want one change of %q", c.name, changes, c.want)
		}
	}
}

// ContractTextIMESelectionSetMidComposition verifies that a selection the app sets while an input method composes, alone or after a Value, leaves the composition be, and that the field takes it, after the value, as the composition ends, unless the text was edited or a value set since.
func ContractTextIMESelectionSetMidComposition(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		mu    sync.Mutex
		text  string // the app heard last
		ended int
		value *core.Signal[string]
		ref   = &core.Ref{}
	)
	app := Start(t, func(cx *core.Scope) core.Node {
		value = core.NewSignal(cx, "")
		return core.View{
			Style: core.Style{Padding: core.All(12)},
			Children: []core.Node{core.Input{
				TestID: "field", Ref: ref, Value: value.Get,
				Style: core.Style{Width: core.Pt(300), Height: core.Pt(36)},
				OnChange: func(s string) {
					mu.Lock()
					text = s
					mu.Unlock()
					value.Set(s)
				},
				OnCompositionChange: func(c core.Composition) {
					if !c.Composing {
						mu.Lock()
						ended++
						mu.Unlock()
					}
				},
			}},
		}
	}, contractOpts(opts, Size(340, 120))...)

	const id = "id:field"
	// In a field that keeps the composition in its text, cancelling it is an edit, and committing it as composed is none.
	inText := slices.Contains([]string{"macos", "ios", "ios_simulator", "tvos", "tvos_simulator", "android", "web"}, Target()) || Target() == "" && app.inlineComposition
	pick := func(in, out string) string {
		if inText {
			return in
		}
		return out
	}
	cancel := func() { app.Compose(id, "") }
	commit := func(s string) func() { return func() { app.Commit(id, s) } }
	end := func() { app.Post(ref.CommitComposition) }
	const selectsFirst = "cancelled, with a value after the selection"
	for _, c := range []struct {
		name, value string // the app's value, "" for none
		end         func()
		want        string // once a "!" is typed at the caret
	}{
		{"cancelled", "", cancel, pick("start!", "s!tart")},
		{"committed", "", commit("你"), "start你!"},
		{"committed as composed", "", commit("ni"), pick("s!tartni", "startni!")},
		{"ended by the app", "", end, pick("s!tartni", "startni!")},
		{"cancelled, with a value", "the app's", cancel, "t!he app's"},
		{"committed, with a value", "the app's", commit("你"), "the app's你!"},
		{"committed as composed, with a value", "the app's", commit("ni"), pick("t!he app's", "the app'sni!")},
		{"ended by the app, with a value", "the app's", end, "t!he app's"},
		{selectsFirst, "the app's", cancel, "the app's!"},
	} {
		app.Post(func() { value.Set("start") })
		app.Settle()
		app.Post(func() {
			ref.Focus()
			ref.SetSelection(5, 5)
		})
		app.Settle()
		app.Compose(id, "ni")
		app.Settle()
		mu.Lock()
		before := ended
		mu.Unlock()
		setValue := func() {
			if c.value != "" {
				value.Set(c.value)
			}
		}
		app.Post(func() {
			if c.name != selectsFirst {
				setValue()
			}
			ref.SetSelection(0, 0)
			ref.SetSelection(1, 1)
		})
		app.Settle()
		if c.name == selectsFirst {
			app.Post(setValue)
			app.Settle()
		}
		mu.Lock()
		if ended != before {
			t.Errorf("%s: the selection ended the composition", c.name)
		}
		mu.Unlock()
		c.end()
		app.Settle()
		app.Type(id, "!")
		app.Settle()
		mu.Lock()
		if text != c.want {
			t.Errorf("%s: typing after it left %q, want %q", c.name, text, c.want)
		}
		if ended != before+1 {
			t.Errorf("%s: the composition ended %d times", c.name, ended-before)
		}
		mu.Unlock()
	}
}

// ContractTextIMEWindowTeardownMidComposition verifies that unmounting a
// composing Input and tearing down the host window/engine mid-composition
// completes cleanly without deadlocks, panics, or late callbacks after cleanup.
func ContractTextIMEWindowTeardownMidComposition(t *testing.T, opts ...Option) {
	t.Helper()

	var (
		showField    *core.Signal[bool]
		valueSig     *core.Signal[string]
		rootCleaned  atomic.Int32
		fieldCleaned atomic.Int32
		lateEvents   atomic.Int32
		unmounted    atomic.Bool
	)

	// Registered before Start so it checks disposal after Start's cleanup finishes.
	t.Cleanup(func() {
		if got := rootCleaned.Load(); got != 1 {
			t.Errorf("root Scope.Cleanup ran %d times on mid-composition teardown, want 1", got)
		}
		if got := lateEvents.Load(); got != 0 {
			t.Errorf("received %d late input/composition callbacks after unmount", got)
		}
	})

	app := Start(t, func(cx *core.Scope) core.Node {
		cx.Cleanup(func() { rootCleaned.Add(1) })
		showField = core.NewSignal(cx, true)
		valueSig = core.NewSignal(cx, "")
		return core.View{
			Style: core.Style{Padding: core.All(12)},
			Children: []core.Node{
				core.Show{
					When: showField.Get,
					Then: func(fcx *core.Scope) core.Node {
						fcx.Cleanup(func() { fieldCleaned.Add(1) })
						return core.Input{
							TestID:    "teardown-field",
							Value:     valueSig.Get,
							AutoFocus: true,
							Style:     core.Style{Width: core.Pt(300), Height: core.Pt(36)},
							OnChange: func(v string) {
								if unmounted.Load() {
									lateEvents.Add(1)
								}
								valueSig.Set(v)
							},
							OnCompositionChange: func(core.Composition) {
								if unmounted.Load() {
									lateEvents.Add(1)
								}
							},
						}
					},
				},
			},
		}
	}, contractOpts(opts, Size(340, 120))...)

	// 1. Unmount the field mid-composition.
	app.Focus("id:teardown-field")
	app.Compose("id:teardown-field", "にほんご")
	app.Post(func() {
		unmounted.Store(true)
		showField.Set(false)
	})
	app.Settle()

	if fieldCleaned.Load() != 1 {
		t.Fatalf("field Scope.Cleanup ran %d times on mid-composition unmount, want 1", fieldCleaned.Load())
	}
	if app.Exists("id:teardown-field") {
		t.Fatal("teardown-field remained mounted after Show became false")
	}

	// 2. Remount and leave an active composition running as the test tears down
	// the window and engine via Start's cleanup.
	app.Post(func() {
		unmounted.Store(false)
		showField.Set(true)
	})
	app.Settle()
	app.Focus("id:teardown-field")
	app.Compose("id:teardown-field", "中文")
}
