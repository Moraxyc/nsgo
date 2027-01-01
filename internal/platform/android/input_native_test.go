//go:build android && nsgotest

package android

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type imeInput struct {
	surface                        *testSurface
	bindings, automatic, submits   atomic.Int32
	blurs, keyPresses, textChanges atomic.Int32
}

// openIMEInput waits for the native field's focus before sending input through the same InputConnection an IME uses; Activity.dispatchKeyEvent bypasses that path.
func openIMEInput(t *testing.T, bind bool, submit core.SubmitBehavior, multiline bool) *imeInput {
	t.Helper()
	i := &imeInput{}
	focused := make(chan struct{}, 1)
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		if bind {
			cx.OnKeyWith("enter", core.KeyOptions{When: core.KeyAlways}, func() { i.bindings.Add(1) })
		}
		// A newer automatic binding must leave the field its Return, so the older KeyAlways binding can take it.
		cx.OnKeyWith("enter", core.KeyOptions{When: core.KeyNotEditing}, func() { i.automatic.Add(1) })
		cx.OnKey("enter", func() { i.automatic.Add(1) })
		return core.Input{AutoFocus: true, Multiline: multiline, SubmitBehavior: submit,
			Style: core.Style{Width: core.Pt(240), Height: core.Pt(100)},
			OnFocus: func() {
				select {
				case focused <- struct{}{}:
				default:
				}
			},
			OnBlur:     func() { i.blurs.Add(1) },
			OnSubmit:   func(string) { i.submits.Add(1) },
			OnKeyPress: func(string) { i.keyPresses.Add(1) },
			OnChange:   func(string) { i.textChanges.Add(1) },
		}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	i.surface = s.(*testSurface)
	select {
	case <-focused:
	case <-time.After(5 * time.Second):
		t.Fatal("the native input did not take the focus")
	}
	i.surface.Sync()
	return i
}

func TestIMEActionRunsEnterBinding(t *testing.T) {
	i := openIMEInput(t, true, core.SubmitBehaviorDefault, false)
	for n := range 2 {
		if err := i.surface.do(map[string]any{"op": "editor-action"}); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
		if i.bindings.Load() != int32(n+1) || i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.keyPresses.Load() != 0 {
			t.Fatalf("IME action: bindings=%d automatic=%d submits=%d blurs=%d key presses=%d", i.bindings.Load(), i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load())
		}
	}
}

func TestIMEActionWithoutBindingSubmits(t *testing.T) {
	i := openIMEInput(t, false, core.SubmitBehaviorDefault, false)
	if err := i.surface.do(map[string]any{"op": "editor-action"}); err != nil {
		t.Fatal(err)
	}
	i.surface.Sync()
	if i.automatic.Load() != 0 || i.submits.Load() != 1 || i.blurs.Load() != 1 || i.keyPresses.Load() != 1 {
		t.Fatalf("IME action: automatic=%d submits=%d blurs=%d key presses=%d", i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load())
	}
}

func TestIMEActionSubmitKeepsFocus(t *testing.T) {
	i := openIMEInput(t, false, core.SubmitBehaviorSubmit, false)
	for range 2 {
		if err := i.surface.do(map[string]any{"op": "editor-action"}); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
	}
	if i.automatic.Load() != 0 || i.submits.Load() != 2 || i.blurs.Load() != 0 || i.keyPresses.Load() != 2 {
		t.Fatalf("IME action: automatic=%d submits=%d blurs=%d key presses=%d", i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load())
	}
}

func TestIMEReturnCommitRunsBinding(t *testing.T) {
	i := openIMEInput(t, true, core.SubmitBehaviorDefault, true)
	for range 2 {
		if err := i.surface.Commit("\n"); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
	}
	if i.bindings.Load() != 2 || i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.keyPresses.Load() != 0 || i.textChanges.Load() != 0 {
		t.Fatalf("IME Return: bindings=%d automatic=%d submits=%d blurs=%d key presses=%d text changes=%d", i.bindings.Load(), i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load(), i.textChanges.Load())
	}
}

func TestIMEReturnCommitWithoutBindingInsertsNewline(t *testing.T) {
	i := openIMEInput(t, false, core.SubmitBehaviorDefault, true)
	if err := i.surface.Commit("\n"); err != nil {
		t.Fatal(err)
	}
	i.surface.Sync()
	if i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.keyPresses.Load() != 1 || i.textChanges.Load() != 1 {
		t.Fatalf("IME Return: automatic=%d submits=%d blurs=%d key presses=%d text changes=%d", i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load(), i.textChanges.Load())
	}
}

func TestIMEReturnCommitWithoutBindingSubmits(t *testing.T) {
	i := openIMEInput(t, false, core.SubmitBehaviorSubmit, true)
	if err := i.surface.Commit("\n"); err != nil {
		t.Fatal(err)
	}
	i.surface.Sync()
	if i.automatic.Load() != 0 || i.submits.Load() != 1 || i.blurs.Load() != 0 || i.keyPresses.Load() != 1 || i.textChanges.Load() != 0 {
		t.Fatalf("IME Return: automatic=%d submits=%d blurs=%d key presses=%d text changes=%d", i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load(), i.textChanges.Load())
	}
}

func TestIMEHardwareEnterRunsBinding(t *testing.T) {
	i := openIMEInput(t, true, core.SubmitBehaviorDefault, true)
	for range 2 {
		if err := i.surface.do(map[string]any{"op": "editor-action", "hardware": true}); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
	}
	if i.bindings.Load() != 2 || i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.keyPresses.Load() != 0 || i.textChanges.Load() != 0 {
		t.Fatalf("IME hardware Enter: bindings=%d automatic=%d submits=%d blurs=%d key presses=%d text changes=%d", i.bindings.Load(), i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load(), i.textChanges.Load())
	}
}

func TestIMEHardwareShiftEnterInsertsNewline(t *testing.T) {
	i := openIMEInput(t, true, core.SubmitBehaviorSubmit, true)
	if err := i.surface.do(map[string]any{"op": "editor-action", "hardware": true, "shift": true}); err != nil {
		t.Fatal(err)
	}
	i.surface.Sync()
	if i.bindings.Load() != 0 || i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.textChanges.Load() != 1 {
		t.Fatalf("IME Shift+Enter: bindings=%d automatic=%d submits=%d blurs=%d text changes=%d", i.bindings.Load(), i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.textChanges.Load())
	}
}

func TestHardwareEnterRunsOneBinding(t *testing.T) {
	i := openIMEInput(t, true, core.SubmitBehaviorDefault, false)
	for range 2 {
		if err := i.surface.Key("enter"); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
	}
	if i.bindings.Load() != 2 || i.automatic.Load() != 0 || i.submits.Load() != 0 || i.blurs.Load() != 0 || i.keyPresses.Load() != 0 {
		t.Fatalf("hardware Enter: bindings=%d automatic=%d submits=%d blurs=%d key presses=%d", i.bindings.Load(), i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load())
	}
}

func TestHardwareEnterWithoutBindingSubmits(t *testing.T) {
	i := openIMEInput(t, false, core.SubmitBehaviorSubmit, false)
	for range 2 {
		if err := i.surface.Key("enter"); err != nil {
			t.Fatal(err)
		}
		i.surface.Sync()
	}
	if i.automatic.Load() != 0 || i.submits.Load() != 2 || i.blurs.Load() != 0 || i.keyPresses.Load() != 2 {
		t.Fatalf("hardware Enter: automatic=%d submits=%d blurs=%d key presses=%d", i.automatic.Load(), i.submits.Load(), i.blurs.Load(), i.keyPresses.Load())
	}
}

// TestCompositionEndsBeforeBlur checks that blurring a composing InputField
// reports OnCompositionChange{Composing:false} before OnBlur and keeps the
// composed text (#1563).
func TestCompositionEndsBeforeBlur(t *testing.T) {
	var mu sync.Mutex
	var events []string
	var text string
	focused := make(chan struct{}, 1)
	blurred := make(chan struct{}, 1)
	var root *core.Scope
	ref := &core.Ref{}
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		root = cx
		return core.Input{
			Ref:       ref,
			AutoFocus: true,
			Style:     core.Style{Width: core.Pt(240), Height: core.Pt(60)},
			OnFocus: func() {
				record("focus")
				select {
				case focused <- struct{}{}:
				default:
				}
			},
			OnChange: func(v string) {
				mu.Lock()
				text = v
				events = append(events, "change:"+v)
				mu.Unlock()
			},
			OnCompositionChange: func(c core.Composition) {
				if c.Composing {
					record("comp:" + c.Text)
				} else {
					record("end")
				}
			},
			OnBlur: func() {
				record("blur")
				select {
				case blurred <- struct{}{}:
				default:
				}
			},
		}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ts := s.(*testSurface)
	select {
	case <-focused:
	case <-time.After(5 * time.Second):
		t.Fatal("the native input did not take the focus")
	}
	ts.Sync()
	if err := ts.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	ts.Sync()
	root.Post(ref.Blur)
	select {
	case <-blurred:
	case <-time.After(5 * time.Second):
		t.Fatal("the native input did not blur")
	}
	ts.Sync()
	mu.Lock()
	gotEvents := slices.Clone(events)
	gotText := text
	mu.Unlock()
	endIdx := slices.Index(gotEvents, "end")
	blurIdx := slices.Index(gotEvents, "blur")
	if gotText != "ni" || endIdx < 0 || blurIdx < 0 || endIdx > blurIdx {
		t.Fatalf("text=%q events=%v, want text \"ni\" and \"end\" before \"blur\"", gotText, gotEvents)
	}
}

// TestIMEReportsTheCompositionsSelectionAndClauses composes through a field's InputConnection as a converting input method does, with the caret inside the text and a clause filled, then moves the selection alone.
func TestIMEReportsTheCompositionsSelectionAndClauses(t *testing.T) { composesInDetail(t, false) }

func TestIMEReportsAMultilineCompositionsSelectionAndClauses(t *testing.T) { composesInDetail(t, true) }

func composesInDetail(t *testing.T, multiline bool) {
	t.Helper()
	var mu sync.Mutex
	var last core.Composition
	focused := make(chan struct{}, 1)
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		return core.Input{AutoFocus: true, Multiline: multiline, DefaultValue: "x", Style: core.Style{Width: core.Pt(240), Height: core.Pt(60)},
			OnFocus: func() {
				select {
				case focused <- struct{}{}:
				default:
				}
			},
			OnCompositionChange: func(c core.Composition) {
				mu.Lock()
				last = c
				mu.Unlock()
			}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ts := s.(*testSurface)
	select {
	case <-focused:
	case <-time.After(5 * time.Second):
		t.Fatal("the native input did not take the focus")
	}
	const text = "日😀本" // 1, 2 and 1 UTF-16 units
	for _, step := range []struct {
		op   map[string]any
		want core.Composition
	}{
		{map[string]any{"text": text}, core.Composition{Composing: true, Text: text, HasSelection: true, Selection: core.TextRange{Start: 4, End: 4}}},
		{map[string]any{"text": text, "selection": []int{1, 1}, "highlight": []int{1, 3, -3618576}}, core.Composition{Composing: true, Text: text, HasSelection: true, Selection: core.TextRange{Start: 1, End: 1},
			Clauses: []core.CompositionClause{{Range: core.TextRange{Start: 0, End: 1}}, {Range: core.TextRange{Start: 1, End: 3}, Background: 0xc8c8f0ff}, {Range: core.TextRange{Start: 3, End: 4}}}}},
		{map[string]any{"text": text, "selection": []int{1, 3}}, core.Composition{Composing: true, Text: text, HasSelection: true, Selection: core.TextRange{Start: 1, End: 3}}},
		{map[string]any{"text": "日", "selection": []int{0, 0}}, core.Composition{Composing: true, Text: "日", HasSelection: true}},
		{map[string]any{"text": ""}, core.Composition{}},
	} {
		step.op["op"] = "compose"
		if err := ts.do(step.op); err != nil {
			t.Fatal(err)
		}
		ts.Sync()
		mu.Lock()
		got := last
		mu.Unlock()
		if !reflect.DeepEqual(got, step.want) {
			t.Errorf("%v: %+v, want %+v", step.op, got, step.want)
		}
	}
}

// The device's keyboard connects to a field a press focuses, and leaves what the test composes there alone when it connects anew, as the changed Return key has it do.
func TestIMEComposingInAPressedField(t *testing.T) {
	var submit *core.Signal[core.SubmitBehavior]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		submit = core.NewSignal(cx, core.SubmitBehaviorNewline)
		text := core.NewSignal(cx, "")
		return core.View{Style: core.Style{Padding: core.All(40), Gap: 10}, Children: []core.Node{
			core.Input{TestID: "field", Multiline: true, SubmitBehaviorFunc: submit.Get, OnChange: text.Set, Style: core.Style{Width: core.Pt(240), Height: core.Pt(60)}},
			core.Text{ContentFunc: func() string { return "Holds " + text.Get() }},
		}}
	})
	app.Press("id:field")
	app.Compose("id:field", "ni")
	app.WaitFor("text:Holds ni", 2*time.Second)
	app.Post(func() { submit.Set(core.SubmitBehaviorSubmit) })
	app.Settle()
	app.Compose("id:field", "nihao")
	app.WaitFor("text:Holds nihao", 2*time.Second)
	app.Commit("id:field", "你好")
	app.WaitFor("text:Holds 你好", 2*time.Second)
}

// A held touch selects a word in a read-only field as in an editable one, no key changes it, and it keeps the selection once editable again.
func TestIMEReadonlyInputSelectsByTouch(t *testing.T) {
	var readonly *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		readonly = core.NewSignal(cx, true)
		selected, text, keys := core.NewSignal(cx, ""), core.NewSignal(cx, "hello world"), core.NewSignal(cx, "")
		return core.View{Style: core.Style{Padding: core.All(40), Gap: 10}, Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				return core.Input{TestID: "field", DefaultValue: "hello world", Readonly: readonly.Get(),
					Style:             core.Style{Width: core.Pt(280), Height: core.Pt(40), FontSize: 24},
					OnSelectionChange: func(r core.TextRange) { selected.Set(fmt.Sprintf("%d-%d", r.Start, r.End)) },
					OnKeyPress:        func(k string) { keys.Set(keys.GetUntracked() + k) },
					OnChange:          text.Set}
			}),
			core.Text{ContentFunc: func() string { return "Selected " + selected.Get() }},
			core.Text{ContentFunc: func() string { return "Holds " + text.Get() + ", heard " + keys.Get() }},
		}}
	})
	app.LongPressAt("id:field", core.Point{X: 20, Y: 20})
	app.WaitFor("text:Selected 0-5", 2*time.Second)
	app.Key("a")
	app.Key("backspace")
	app.WaitFor("text:Holds hello world, heard ", time.Second)
	app.Post(func() { readonly.Set(false) })
	app.Settle()
	app.Focus("id:field")
	app.Commit("id:field", "!")
	app.WaitFor("text:Holds ! world, heard !", 2*time.Second)
}

// Undo after the app formatted an edit leaves a text the field held.
func TestIMEUndoAfterTheAppFormats(t *testing.T) {
	var field core.Ref
	var mu sync.Mutex
	var heard []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		value := core.NewSignal(cx, "")
		return core.Input{TestID: "field", Ref: &field, AutoFocus: true, Value: value.Get,
			Style: core.Style{Width: core.Pt(240), Height: core.Pt(40)},
			OnChange: func(s string) {
				mu.Lock()
				heard = append(heard, s)
				mu.Unlock()
				if s = strings.ReplaceAll(s, ",", ""); len(s) > 3 {
					s = s[:len(s)-3] + "," + s[len(s)-3:]
				}
				value.Set(s)
			}}
	})
	app.Focus("id:field")
	for _, d := range "1234" {
		app.Commit("id:field", string(d))
	}
	app.Post(func() { field.Undo() })
	app.Settle()
	mu.Lock()
	defer mu.Unlock()
	for _, s := range heard {
		if !slices.Contains([]string{"", "1", "12", "123", "1234", "1,234"}, s) {
			t.Errorf("the field held %q, which nobody typed: %q", s, heard)
		}
	}
}

// MaxLength bounds what the user enters, not a value the app sets.
func TestIMEMaxLengthKeepsTheAppsValue(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		text := core.NewSignal(cx, "")
		return core.View{Children: []core.Node{
			core.Input{TestID: "field", DefaultValue: "abcdef", MaxLength: 3, AutoFocus: true, OnChange: text.Set, Style: core.Style{Width: core.Pt(240), Height: core.Pt(40)}},
			core.Text{ContentFunc: func() string { return "Holds " + text.Get() }},
		}}
	})
	app.Focus("id:field")
	app.Key("backspace")
	app.WaitFor("text:Holds abcde", 2*time.Second)
}

// A multi-line field without a height is as tall as its text, which then has nowhere to scroll.
func TestIMEMultilineInputFitsItsText(t *testing.T) {
	for _, lineHeight := range []core.Points{0, 24} {
		t.Run(fmt.Sprint(lineHeight), func(t *testing.T) {
			var field core.Ref
			var mu sync.Mutex
			var furthest core.Points
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				return core.Input{Ref: &field, DefaultValue: "one\ntwo\nthree\nfour", Multiline: true,
					Style: core.Style{Width: core.Pt(240), FontSize: 16, LineHeight: lineHeight},
					OnScroll: func(e core.ScrollEvent) {
						mu.Lock()
						furthest = max(furthest, e.Offset.Y, e.ContentSize.Height-e.Size.Height)
						mu.Unlock()
					}}
			})
			app.Post(func() { field.ScrollTo(core.Point{Y: 1000}, false) })
			app.Settle()
			mu.Lock()
			defer mu.Unlock()
			if furthest > 0.5 {
				t.Errorf("the text scrolls by %v", furthest)
			}
		})
	}
}

// decimalInput shows a focused decimal field in the language first, and a text saying what it holds.
func decimalInput(t *testing.T, first string) (app *nsgotest.App, language *core.Signal[string]) {
	t.Helper()
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		language = core.NewSignal(cx, first)
		text := core.NewSignal(cx, "")
		return core.View{Children: []core.Node{
			core.Dynamic(func(*core.Scope) core.Node {
				return core.Input{TestID: "field", KeyboardType: core.KeyboardDecimal, AutoFocus: true, OnChange: text.Set,
					Style: core.Style{Width: core.Pt(240), Height: core.Pt(40), Language: language.Get()}}
			}),
			core.Text{ContentFunc: func() string { return "Holds " + text.Get() }},
		}}
	})
	app.Focus("id:field")
	return app, language
}

// A decimal field takes the decimal separator of its own language, whatever the device's.
func TestIMEDecimalInItsLanguage(t *testing.T) {
	app, _ := decimalInput(t, "pt-BR")
	for _, s := range []string{"1", ",", "5"} {
		app.Commit("id:field", s)
	}
	app.WaitFor("text:Holds 1,5", 2*time.Second)
}

// A mounted decimal field takes the decimal separator of the language it changes to.
func TestIMEDecimalFollowsTheLanguage(t *testing.T) {
	app, language := decimalInput(t, "en-US")
	app.Commit("id:field", "1")
	app.Commit("id:field", ",")
	app.WaitFor("text:Holds 1", 2*time.Second)
	app.Post(func() { language.Set("pt-BR") })
	app.Settle()
	app.Commit("id:field", ",")
	app.Commit("id:field", "5")
	app.WaitFor("text:Holds 1,5", 2*time.Second)
}

// TestIMETypingAfterSending sends a text and types on while the app is still busy, so all that is typed reaches a field that shows the text sent. The app hears it made to the value it cleared.
func TestIMETypingAfterSending(t *testing.T) { sendsAndGoesOn(t, false, "type", "there") }

func TestIMEMultilineTypingAfterSending(t *testing.T) { sendsAndGoesOn(t, true, "type", "there") }

func TestIMEComposingAfterSending(t *testing.T) { sendsAndGoesOn(t, false, "commit", "你好") }

func TestIMEMultilineComposingAfterSending(t *testing.T) { sendsAndGoesOn(t, true, "commit", "你好") }

func sendsAndGoesOn(t *testing.T, multiline bool, op, want string) {
	t.Helper()
	var mu sync.Mutex
	var sent, draft string
	focused, sending, release := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		value := core.NewSignal(cx, "")
		return core.Input{AutoFocus: true, Multiline: multiline, SubmitBehavior: core.SubmitBehaviorSubmit, Value: value.Get,
			Style: core.Style{Width: core.Pt(240), Height: core.Pt(60)},
			OnFocus: func() {
				select {
				case focused <- struct{}{}:
				default:
				}
			},
			OnChange: func(s string) {
				value.Set(s)
				mu.Lock()
				draft = s
				mu.Unlock()
			},
			OnSubmit: func(s string) {
				value.Set("")
				mu.Lock()
				sent, draft = s, ""
				mu.Unlock()
				close(sending)
				<-release
			}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ts := s.(*testSurface)
	select {
	case <-focused:
	case <-time.After(5 * time.Second):
		t.Fatal("the native input did not take the focus")
	}
	ts.Sync()
	do := func(op map[string]any) {
		t.Helper()
		if err := ts.do(op); err != nil {
			t.Fatal(err)
		}
	}
	do(map[string]any{"op": "type", "text": "hello"})
	do(map[string]any{"op": "key", "parts": []string{"enter"}})
	select {
	case <-sending:
	case <-time.After(5 * time.Second):
		t.Fatal("Return sent nothing")
	}
	if op == "commit" {
		do(map[string]any{"op": "compose", "text": "nihao"})
	}
	do(map[string]any{"op": op, "text": want})
	close(release)
	ts.Sync()
	ts.Sync()
	mu.Lock()
	defer mu.Unlock()
	if sent != "hello" || draft != want {
		t.Errorf("sent %q and the draft is %q, want %q and %q", sent, draft, "hello", want)
	}
}

// TestIMESecureAlertField hides the text of an alert's secure field from the screen, copy and cut, accessibility services and the keyboard's suggestions and learning, which a plain field does not.
func TestIMESecureAlertField(t *testing.T) {
	const (
		password          = 0x81    // TYPE_CLASS_TEXT | TYPE_TEXT_VARIATION_PASSWORD
		noSuggestions     = 0x80000 // TYPE_TEXT_FLAG_NO_SUGGESTIONS
		noPersonalization = 0x1000000
	)
	secure, got := false, ""
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "ask", Style: core.Style{Height: core.Pt(200)}, OnPress: func(core.PressEvent) {
			in := &core.AlertInput{Value: "hunter2", Placeholder: "Password", Secure: secure}
			cx.ShowAlert(core.AlertConfig{Title: "Unlock", Input: in, Actions: []core.AlertAction{{Label: "Unlock"}}}, func(int) { got = in.Value })
		}}
	}, nsgotest.PendingAlerts())
	live := testhost.Current().(*host).live
	for _, secure = range []bool{false, true} {
		app.Press("id:ask")
		var f struct {
			Shown, Read         string
			InputType           int
			ImeOptions          int
			Password, Copy, Cut bool
		}
		var data string
		var err error
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if data, err = live.ask(map[string]any{"op": "alert-field", "id": app.Alerts()[0].ID}); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(data), &f); err != nil {
			t.Fatal(err)
		}
		if secure {
			if f.Shown != "•••••••" || strings.Contains(f.Read, "hunter2") || !f.Password || f.Copy || f.Cut ||
				f.InputType != password|noSuggestions || f.ImeOptions&noPersonalization == 0 {
				t.Errorf("the secure field is %s", data)
			}
		} else if f.Shown != "hunter2" || f.Password || !f.Copy || !f.Cut || f.InputType != 1 || f.ImeOptions&noPersonalization != 0 {
			t.Errorf("the plain field is %s", data)
		}
		app.AnswerInput("swordfish", 0)
		if got != "swordfish" {
			t.Errorf("secure %v: the app read %q, want what was typed", secure, got)
		}
	}
}
