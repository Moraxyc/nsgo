package core

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestInputSubmitResolvesWithMultiline(t *testing.T) {
	for _, c := range []struct {
		set       SubmitBehavior
		multiline bool
		want      SubmitBehavior
	}{
		{SubmitBehaviorDefault, false, SubmitBehaviorBlurAndSubmit},
		{SubmitBehaviorDefault, true, SubmitBehaviorNewline},
		{SubmitBehaviorNewline, false, SubmitBehaviorBlurAndSubmit},
		{SubmitBehaviorNewline, true, SubmitBehaviorNewline},
		{SubmitBehaviorSubmit, true, SubmitBehaviorSubmit},
		{SubmitBehaviorBlurAndSubmit, true, SubmitBehaviorBlurAndSubmit},
	} {
		cfg := driver.InputConfig{SubmitBehavior: c.set, Multiline: c.multiline}
		if got := cfg.Submit(); got != c.want {
			t.Errorf("Submit(%v, multiline %v) = %v, want %v", c.set, c.multiline, got, c.want)
		}
	}
}

func TestInputConfigCarriesProps(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return View{Style: Style{SelectionColor: RGB(0x00ff00)}, Children: []Node{
			Input{TestID: "in", Multiline: true, MaxLength: 5, ReturnKeyType: ReturnKeySend,
				SubmitBehavior: SubmitBehaviorSubmit, AutoCapitalize: AutoCapitalizeWords, NoAutoCorrect: true,
				AutoComplete: AutoCompleteEmail, IOS: IOSInputProps{KeyboardAppearance: KeyboardAppearanceDark}, HideCaret: true,
				Style: Style{PlaceholderColor: RGB(0xff0000)}},
		}}
	})
	b := h.commit()
	var c *driver.InputConfig
	for _, it := range b.Items {
		if it.Kind == driver.ItemInput {
			c = it.Input()
		}
	}
	if c == nil {
		t.Fatal("no ItemInput")
	}
	want := driver.InputConfig{Multiline: true, MaxLength: 5, ReturnKey: ReturnKeySend, SubmitBehavior: SubmitBehaviorSubmit,
		AutoCapitalize: AutoCapitalizeWords, NoAutoCorrect: true, AutoComplete: AutoCompleteEmail,
		KeyboardAppearance: KeyboardAppearanceDark, HideCaret: true,
		PlaceholderColor: RGB(0xff0000), SelectionColor: RGB(0x00ff00), AccentColor: DefaultTheme().Light.Accent}
	got := *c
	got.Style, got.Content = driver.InputConfig{}.Style, Bounds{}
	if !got.Equal(want) {
		t.Fatalf("config = %+v\nwant %+v", got, want)
	}
	if AutoCompleteNewPassword.String() != "new-password" || AutoCompleteBirthdate.String() != "bday" {
		t.Fatal("autocomplete names")
	}
}

func TestInputTakesItsThemesColors(t *testing.T) {
	accent := func(c Color) *Theme {
		th := DefaultTheme().Clone()
		th.Light.Accent, th.Light.Selection = c, c.Faded(0.2)
		return th
	}
	var scope *Scope
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		scope = cx
		cx.SetTheme(accent(RGB(0x112233)))
		return View{Children: []Node{
			Input{TestID: "plain"},
			Input{TestID: "styled", Style: Style{SelectionColor: RGB(0x00ff00), CaretColor: RGB(0xff0000)}},
			Input{TestID: "selection", Style: Style{SelectionColor: RGB(0x00ff00)}},
		}}
	})
	inputs := func(b *driver.MountBatch) map[NodeID]*driver.InputConfig {
		out := map[NodeID]*driver.InputConfig{}
		for _, it := range b.Items {
			if it.Kind == driver.ItemInput {
				out[it.ID] = it.Input()
			}
		}
		return out
	}
	got := inputs(h.commit())
	plain := got[h.find("plain").id]
	if plain == nil || plain.SelectionColor != RGB(0x112233).Faded(0.2) || plain.Caret() != RGB(0x112233) {
		t.Fatalf("plain = %+v", plain)
	}
	if c := got[h.find("styled").id]; c.SelectionColor != RGB(0x00ff00) || c.Caret() != RGB(0xff0000) {
		t.Fatalf("styled = %+v", c)
	}
	if c := got[h.find("selection").id]; c.SelectionColor != RGB(0x00ff00) || c.Caret() != RGB(0x00ff00) {
		t.Fatalf("selection = %+v", c)
	}
	scope.SetTheme(accent(RGB(0x445566)))
	if c := inputs(h.commit())[h.find("plain").id]; c == nil || c.Caret() != RGB(0x445566) {
		t.Fatalf("after the theme changed, plain = %+v", c)
	}
}

func TestInputHighlightKeepsATranslucentColor(t *testing.T) {
	for _, c := range []struct{ set, want Color }{
		{0, 0},
		{RGB(0x112233), RGB(0x112233).Faded(0.3)},
		{RGB(0x112233).Faded(0.22), RGB(0x112233).Faded(0.22)},
	} {
		cfg := driver.InputConfig{SelectionColor: c.set}
		if got := cfg.Highlight(); got != c.want {
			t.Errorf("Highlight of %08x = %08x, want %08x", uint32(c.set), uint32(got), uint32(c.want))
		}
	}
}

func TestMultilineInputGrowsWithItsText(t *testing.T) {
	var text *Signal[string]
	var sizes []Size
	h := newHost(t, Size{Width: 200, Height: 400}, func(cx *Scope) Node {
		text = NewSignal(cx, "")
		return View{Style: Style{AlignItems: AlignStart}, Children: []Node{
			Input{TestID: "in", Multiline: true, Value: text.Get, OnChange: text.Set,
				Style:               Style{Width: Pt(100), FontSize: 10},
				OnContentSizeChange: func(s Size) { sizes = append(sizes, s) }},
		}}
	})
	h.commit()
	in := h.find("in")
	if in.frame.Size.Height != 12 {
		t.Fatalf("empty height %v, want a line of 12", in.frame.Size.Height)
	}
	if len(sizes) != 1 || sizes[0] != (Size{Width: 0, Height: 12}) {
		t.Fatalf("sizes %v, want an empty line", sizes)
	}
	// 20 characters of 6 points wrap at 100 points into two lines.
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "aaaaaaaaa bbbbbbbbbb", Count: 1})
	h.commit()
	if in.frame.Size.Height != 24 {
		t.Fatalf("height %v, want two lines", in.frame.Size.Height)
	}
	if len(sizes) != 2 || sizes[1].Height != 24 {
		t.Fatalf("sizes %v", sizes)
	}
	// A trailing line break takes a line.
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "a\n", Count: 2})
	h.commit()
	if in.frame.Size.Height != 24 {
		t.Fatalf("height %v with a trailing line break, want two lines", in.frame.Size.Height)
	}
}

func TestInputReportsContentSizeCompositionSettlesAt(t *testing.T) {
	var heights []Points
	h := newHost(t, Size{Width: 200, Height: 400}, func(cx *Scope) Node {
		return View{Style: Style{AlignItems: AlignStart}, Children: []Node{
			Input{
				TestID:              "in",
				Multiline:           true,
				Style:               Style{Width: Pt(100), FontSize: 10},
				OnContentSizeChange: func(s Size) { heights = append(heights, s.Height) },
			},
		}}
	})
	drain := func() []Points {
		out := append([]Points(nil), heights...)
		heights = heights[:0]
		return out
	}
	h.commit()
	in := h.find("in")
	if !in.events().Has(driver.EventCompositionChange) {
		t.Fatal("input with OnContentSizeChange does not listen to EventCompositionChange")
	}
	init := drain()
	if len(init) != 1 || init[0] != 12 {
		t.Fatalf("initial heights = %v, want [12]", init)
	}
	line := init[0]

	// 1. A composition wraps to two lines and commits as the same text:
	// the settled size must be reported once more after composition ends.
	wrapped := "aaaaaaaaa bbbbbbbbbb"
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: wrapped})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: wrapped, Count: 1})
	h.commit()
	two := drain()
	if len(two) != 1 || two[0] <= line {
		t.Fatalf("composing heights = %v, want single wrapped height > %v", two, line)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Finished: true})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, two) {
		t.Fatalf("settled heights on same-size commit = %v, want %v", got, two)
	}
	// Once settled, no extra reports fire.
	h.commit()
	if got := drain(); len(got) != 0 {
		t.Fatalf("extra heights after settle = %v, want none", got)
	}

	// 2. A composition that keeps the current size reports nothing during or after.
	stillTwo := "aaaaaaaaa cccccccccc"
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: stillTwo})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: stillTwo, Count: 2})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Finished: true})
	h.commit()
	if got := drain(); len(got) != 0 {
		t.Fatalf("same-size composition reported %v, want none", got)
	}

	// 3. A composition wraps, shrinks back to one line while composing, and is
	// cancelled: the settled single-line size must be reported again after cancel.
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "", Count: 3})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, []Points{line}) {
		t.Fatalf("reset to empty heights = %v, want [%v]", got, line)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: wrapped})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: wrapped, Count: 4})
	h.commit()
	_ = drain()
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: "xx"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "xx", Count: 5})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, []Points{line}) {
		t.Fatalf("shrunk composing heights = %v, want [%v]", got, line)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "", Count: 6})
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Finished: true})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, []Points{line}) {
		t.Fatalf("settled heights after cancel = %v, want [%v]", got, line)
	}

	// 4. A composition wraps and commits to shorter text (single line) in one
	// batch: the settled size is reported once.
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: wrapped})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: wrapped, Count: 7})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, two) {
		t.Fatalf("wrapped composing heights = %v, want %v", got, two)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "x", Count: 8})
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Finished: true})
	h.commit()
	if got := drain(); !reflect.DeepEqual(got, []Points{line}) {
		t.Fatalf("settled heights on shrunk commit = %v, want [%v]", got, line)
	}
	h.commit()
	if got := drain(); len(got) != 0 {
		t.Fatalf("extra heights after shrunk commit = %v, want none", got)
	}
}

func TestInputSelectionKeysAndComposition(t *testing.T) {
	var sel *Signal[TextRange]
	var got []TextRange
	var keys []string
	var comps []Composition
	ref := &Ref{}
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		sel = NewSignal(cx, TextRange{Start: 1, End: 2})
		return Input{TestID: "in", Ref: ref, DefaultValue: "abc", SelectedRange: sel.Get,
			OnSelectionChange:   func(r TextRange) { got = append(got, r) },
			OnKeyPress:          func(k string) { keys = append(keys, k) },
			OnCompositionChange: func(c Composition) { comps = append(comps, c) }}
	})
	b := h.commit()
	in := h.find("in")
	value, selected := -1, -1
	for i, it := range b.Items {
		switch it.Kind {
		case driver.ItemInputValue:
			value = i
		case driver.ItemSelection:
			selected = i
			if it.Selection != (TextRange{Start: 1, End: 2}) {
				t.Fatalf("selection %v", it.Selection)
			}
		}
	}
	if value < 0 || selected < value {
		t.Fatalf("value at %d, selection at %d: want the selection after the value", value, selected)
	}
	for _, k := range []driver.EventKind{driver.EventSelectionChange, driver.EventKeyPress, driver.EventCompositionChange} {
		if !in.events().Has(k) {
			t.Fatalf("mask lacks %v", k)
		}
	}
	sel.Set(TextRange{Start: 0, End: 3})
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].Kind != driver.ItemSelection || b.Items[0].Selection != (TextRange{Start: 0, End: 3}) {
		t.Fatalf("items %+v", b.Items)
	}
	ref.SetSelection(2, 2)
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].Selection != (TextRange{Start: 2, End: 2}) {
		t.Fatalf("items %+v", b.Items)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: in.id, Index: 1, Count: 3})
	h.tree.Dispatch(driver.Event{Kind: driver.EventKeyPress, ID: in.id, Text: "Backspace"})
	dotted := []driver.CompositionClause{{Range: driver.TextRange{End: 2}, Underline: driver.CompositionUnderlineDotted}}
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: "ni", Clauses: dotted})
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: "ni", Finished: true})
	if len(got) != 1 || got[0] != (TextRange{Start: 1, End: 3}) || len(keys) != 1 || keys[0] != "Backspace" {
		t.Fatalf("selection %v, keys %v", got, keys)
	}
	if len(comps) != 2 || !reflect.DeepEqual(comps[0], Composition{Composing: true, Text: "ni", Clauses: dotted}) || !reflect.DeepEqual(comps[1], Composition{}) {
		t.Fatalf("compositions %v", comps)
	}
}

func TestInputCompositionSelection(t *testing.T) {
	var comps []Composition
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return Input{TestID: "in", OnCompositionChange: func(c Composition) { comps = append(comps, c) }}
	})
	h.commit()
	in := h.find("in")
	clauses := []CompositionClause{
		{Range: TextRange{Start: 0, End: 5}, Underline: CompositionUnderlineSolid, Thick: true},
		{Range: TextRange{Start: 5, End: 8}, Underline: CompositionUnderlineSolid},
	}
	h.tree.Dispatch(driver.Event{
		Kind:                    driver.EventCompositionChange,
		ID:                      in.id,
		Text:                    "zhongwen",
		CompositionSelection:    TextRange{Start: 5, End: 5},
		HasCompositionSelection: true,
		Clauses:                 clauses,
	})
	// Caret explicitly at 0 stays distinct from an unset selection.
	h.tree.Dispatch(driver.Event{
		Kind:                    driver.EventCompositionChange,
		ID:                      in.id,
		Text:                    "zhongwen",
		CompositionSelection:    TextRange{Start: 0, End: 0},
		HasCompositionSelection: true,
	})
	// Out-of-range and reversed selections normalize to [0, UTF16Len(text)].
	h.tree.Dispatch(driver.Event{
		Kind:                    driver.EventCompositionChange,
		ID:                      in.id,
		Text:                    "😀a",
		CompositionSelection:    TextRange{Start: 9, End: -2},
		HasCompositionSelection: true,
	})
	h.tree.Dispatch(driver.Event{
		Kind:                    driver.EventCompositionChange,
		ID:                      in.id,
		Text:                    "😀a",
		CompositionSelection:    TextRange{Start: 1, End: 1},
		HasCompositionSelection: true,
		Finished:                true,
	})
	want := []Composition{
		{Composing: true, Text: "zhongwen", Selection: TextRange{Start: 5, End: 5}, HasSelection: true, Clauses: clauses},
		{Composing: true, Text: "zhongwen", Selection: TextRange{Start: 0, End: 0}, HasSelection: true},
		{Composing: true, Text: "😀a", Selection: TextRange{Start: 0, End: 3}, HasSelection: true},
		{},
	}
	if !reflect.DeepEqual(comps, want) {
		t.Fatalf("compositions = %+v, want %+v", comps, want)
	}
}

func TestLimitEditAndUTF16(t *testing.T) {
	if UTF16Len("a😀") != 3 || driver.ClipUTF16("a😀b", 2) != "a" || driver.ClipUTF16("a😀b", 3) != "a😀" {
		t.Fatal("utf-16 lengths")
	}
	if driver.UTF16Offset("a😀b", 3) != 5 || driver.UTF16Units("a😀b", 5) != 3 {
		t.Fatal("utf-16 offsets")
	}
	if kept, ok := driver.LimitEdit("abc", 0, "de", 4); kept != "d" || !ok {
		t.Fatalf("kept %q %v", kept, ok)
	}
	if _, ok := driver.LimitEdit("abcd", 0, "e", 4); ok {
		t.Fatal("a full field took a character")
	}
	if kept, ok := driver.LimitEdit("abcd", 2, "xyz", 4); kept != "xy" || !ok {
		t.Fatalf("replacing kept %q %v", kept, ok)
	}
}

func TestCaretAndPasteReachTheInputAndAnOverlayAnchorsToTheCaret(t *testing.T) {
	var caret *Signal[Bounds]
	var pasted []PasteEvent
	h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
		caret = NewSignal(cx, Bounds{})
		return View{Style: Style{Padding: All(20)}, Children: []Node{
			Input{TestID: "field", Style: Style{Height: Pt(30)}, PasteBehavior: PasteReport,
				OnCaretMove: func(e CaretEvent) { caret.Set(e.Page) },
				OnPaste:     func(e PasteEvent) { pasted = append(pasted, e) }},
			Overlay{AnchorBounds: caret.Get, Offset: 4, TestID: "mentions",
				Style: Style{Width: Pt(80), Height: Pt(40)}},
		}}
	})
	h.commit()
	field := h.find("field")
	if m := field.events(); !m.Has(driver.EventCaretMove) || !m.Has(driver.EventPaste) {
		t.Fatal("an input with OnCaretMove and OnPaste does not report them")
	}
	if field.input.config.PasteBehavior != PasteReport {
		t.Fatal("PasteBehavior does not reach the platform")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventCaretMove, ID: field.id, Point: Point{X: 50, Y: 4}, Size: Size{Width: 2, Height: 20}})
	if got, want := caret.GetUntracked(), (Bounds{Origin: Point{X: 70, Y: 24}, Size: Size{Width: 2, Height: 20}}); got != want {
		t.Fatalf("caret page bounds = %v, want %v", got, want)
	}
	h.commit()
	if got := h.find("mentions").frame.Origin; got != (Point{X: 31, Y: 48}) {
		t.Fatalf("overlay at %v, want centred under the caret, 4 points below", got)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPaste, ID: field.id, Data: &PasteEvent{HTML: "<b>hi</b>", Text: "hi",
		Files: []PastedFile{{MIME: "image/png", Data: []byte{1}}}}})
	if len(pasted) != 1 || pasted[0].HTML != "<b>hi</b>" || pasted[0].Text != "hi" || len(pasted[0].Files) != 1 {
		t.Fatalf("pasted %+v", pasted)
	}
}

func TestInputEditMenuCommandsAndActions(t *testing.T) {
	var ref Ref
	var actions []EditAction
	var show *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		return Show{When: show.Get, Then: func(*Scope) Node {
			return Input{Ref: &ref, TestID: "sink", OnEditAction: func(a EditAction) { actions = append(actions, a) }}
		}}
	})
	h.commit()
	sink := h.find("sink")

	// Multiple OpenEditMenu calls in one turn coalesce to the latest command.
	first := Bounds{Origin: Point{X: 10, Y: 20}, Size: Size{Width: 40, Height: 18}}
	second := Bounds{Origin: Point{X: 12, Y: 22}, Size: Size{Width: 60, Height: 24}}
	ref.OpenEditMenu(first, EditCopy|EditSelectAll)
	ref.OpenEditMenu(second, EditCut|EditCopy|EditPaste)
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemEditMenu || b.Items[0].ID != sink.id ||
		b.Items[0].Frame != second || EditAction(b.Items[0].Count) != EditCut|EditCopy|EditPaste {
		t.Fatalf("open batch = %+v", b.Items)
	}

	// EventEditAction dispatches to Input.OnEditAction.
	h.tree.Dispatch(driver.Event{Kind: driver.EventEditAction, ID: sink.id, Count: uint32(EditCut)})
	h.tree.Dispatch(driver.Event{Kind: driver.EventEditAction, ID: sink.id, Count: uint32(EditSelectAll)})
	if len(actions) != 2 || actions[0] != EditCut || actions[1] != EditSelectAll {
		t.Fatalf("actions = %v, want [EditCut EditSelectAll]", actions)
	}

	// CloseEditMenu sends ItemEditMenu with Count 0.
	ref.CloseEditMenu()
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemEditMenu || b.Items[0].Count != 0 {
		t.Fatalf("close batch = %+v", b.Items)
	}

	// Unmounting the input drops any pending edit menu command.
	ref.OpenEditMenu(second, EditCopy)
	show.Set(false)
	b = h.commit()
	for _, it := range b.Items {
		if it.Kind == driver.ItemEditMenu {
			t.Fatalf("unmounted input still emitted ItemEditMenu: %+v", it)
		}
	}
}

func TestInputInsertTextCommand(t *testing.T) {
	var ref, viewRef Ref
	var show *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		return View{Ref: &viewRef, Children: []Node{
			Show{When: show.Get, Then: func(*Scope) Node {
				return Input{Ref: &ref, TestID: "field", DefaultValue: "Hello world"}
			}},
		}}
	})
	h.commit()
	field := h.find("field")

	// SetSelection followed by InsertText preserves command order.
	ref.SetSelection(6, 11)
	ref.InsertText("Ada")
	b := h.commit()
	if len(b.Items) != 2 ||
		b.Items[0].Kind != driver.ItemSelection || b.Items[0].ID != field.id || b.Items[0].Selection != (TextRange{Start: 6, End: 11}) ||
		b.Items[1].Kind != driver.ItemInsertText || b.Items[1].ID != field.id || b.Items[1].Value != "Ada" {
		t.Fatalf("items = %+v", b.Items)
	}

	// Non-input and nil refs are safe no-ops.
	var emptyRef Ref
	var nilRef *Ref
	viewRef.InsertText("ignored")
	emptyRef.InsertText("ignored")
	nilRef.InsertText("ignored")
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("unexpected items from non-input/nil refs: %+v", b.Items)
	}

	// Unmounting the input drops any pending ItemInsertText.
	ref.InsertText("dropped")
	show.Set(false)
	b = h.commit()
	for _, it := range b.Items {
		if it.Kind == driver.ItemInsertText {
			t.Fatalf("unmounted input still emitted ItemInsertText: %+v", it)
		}
	}
}

func TestInputCommitCompositionCommand(t *testing.T) {
	var ref, viewRef Ref
	var show *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		return View{Ref: &viewRef, Children: []Node{
			Show{When: show.Get, Then: func(*Scope) Node {
				return Input{Ref: &ref, TestID: "field"}
			}},
		}}
	})
	h.commit()
	field := h.find("field")

	// The commit goes before the value the app sets after it, so the composition's end applies that value.
	ref.CommitComposition()
	ref.InsertText("")
	b := h.commit()
	if len(b.Items) != 2 ||
		b.Items[0].Kind != driver.ItemCommitComposition || b.Items[0].ID != field.id ||
		b.Items[1].Kind != driver.ItemInsertText {
		t.Fatalf("items = %+v", b.Items)
	}

	var emptyRef Ref
	var nilRef *Ref
	viewRef.CommitComposition()
	emptyRef.CommitComposition()
	nilRef.CommitComposition()
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("unexpected items from non-input/nil refs: %+v", b.Items)
	}

	ref.CommitComposition()
	show.Set(false)
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemCommitComposition {
			t.Fatalf("unmounted input still emitted ItemCommitComposition: %+v", it)
		}
	}
}

func TestInputPlaceholderFollowsItsSignal(t *testing.T) {
	var text *Signal[string]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		text = NewSignal(cx, "one")
		return Input{PlaceholderFunc: text.Get, TestID: "in"}
	})
	sent := func(b *driver.MountBatch) string {
		for _, it := range b.Items {
			if it.Kind == driver.ItemInput {
				return it.Input().Placeholder
			}
		}
		return ""
	}
	if got := sent(h.commit()); got != "one" {
		t.Fatalf("placeholder %q", got)
	}
	text.Set("two")
	if got := sent(h.commit()); got != "two" {
		t.Fatalf("placeholder %q after it changed", got)
	}
}

func TestInputLanguageInheritsAndUpdates(t *testing.T) {
	var scope *Scope
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		scope = cx
		return View{Children: []Node{
			Input{TestID: "default"},
			View{Style: Style{Language: "ja"}, Children: []Node{
				Input{TestID: "inherited"},
				Input{TestID: "korean", Multiline: true, DefaultValue: "안녕하세요 세계", Style: Style{Language: "ko-KR"}},
			}},
		}}
	})
	sent := func(b *driver.MountBatch) map[NodeID]string {
		out := map[NodeID]string{}
		for _, it := range b.Items {
			if it.Kind == driver.ItemInput {
				out[it.ID] = it.Input().Style.Font.Language
			}
		}
		return out
	}
	h.tree.SetEnvironment(Environment{Locale: "en-US"})
	got := sent(h.commit())
	if g := got[h.find("default").id]; g != "en-US" {
		t.Fatalf("default input language = %q, want en-US", g)
	}
	if g := got[h.find("inherited").id]; g != "ja" {
		t.Fatalf("inherited input language = %q, want ja", g)
	}
	if g := got[h.find("korean").id]; g != "ko-KR" {
		t.Fatalf("korean input language = %q, want ko-KR", g)
	}
	if g := h.find("korean").input.measured.text.Style.Font.Language; g != "ko-KR" {
		t.Fatalf("multiline measurement language = %q, want ko-KR", g)
	}
	// An input without a language follows runtime locale switches and re-emits ItemInput.
	scope.SetLocale("zh-Hant")
	got = sent(h.commit())
	if g := got[h.find("default").id]; g != "zh-Hant" {
		t.Fatalf("default input language after SetLocale = %q, want zh-Hant", g)
	}
	if _, ok := got[h.find("inherited").id]; ok {
		t.Errorf("inherited input unexpectedly re-sent when app locale changed")
	}
}

func TestInputTextCommandDispatch(t *testing.T) {
	var cmds []string
	h := newHost(t, Size{Width: 300, Height: 200}, func(*Scope) Node {
		return Input{TestID: "sink", OnTextCommand: func(cmd string) { cmds = append(cmds, cmd) }}
	})
	b := h.commit()
	sink := h.find("sink")
	var gotCfg *driver.InputConfig
	for _, it := range b.Items {
		if it.Kind == driver.ItemInput && it.ID == sink.id {
			gotCfg = it.Input()
		}
	}
	if gotCfg == nil || !gotCfg.ReportTextCommands {
		t.Fatalf("InputConfig.ReportTextCommands = false, want true (%+v)", gotCfg)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: sink.id, Text: "moveToBeginningOfParagraph:"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventTextCommand, ID: sink.id, Text: "deleteToEndOfParagraph:"})
	if len(cmds) != 2 || cmds[0] != "moveToBeginningOfParagraph:" || cmds[1] != "deleteToEndOfParagraph:" {
		t.Fatalf("cmds = %v, want [moveToBeginningOfParagraph: deleteToEndOfParagraph:]", cmds)
	}
}

func TestInputCompositionBoxFollowsSignal(t *testing.T) {
	var box *Signal[Bounds]
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		box = NewSignal(cx, Bounds{Origin: Point{X: 12, Y: 4}, Size: Size{Width: 8, Height: 16}})
		return Input{TestID: "in", CompositionBox: box.Get}
	})
	sent := func(b *driver.MountBatch) (Bounds, bool) {
		for _, it := range b.Items {
			if it.Kind == driver.ItemInput {
				return it.Input().CompositionBox, true
			}
		}
		return Bounds{}, false
	}
	want1 := Bounds{Origin: Point{X: 12, Y: 4}, Size: Size{Width: 8, Height: 16}}
	if got, ok := sent(h.commit()); !ok || got != want1 {
		t.Fatalf("initial CompositionBox = %+v (ok=%v), want %+v", got, ok, want1)
	}
	want2 := Bounds{Origin: Point{X: 20, Y: 4}, Size: Size{Width: 10, Height: 20}}
	box.Set(want2)
	if got, ok := sent(h.commit()); !ok || got != want2 {
		t.Fatalf("updated CompositionBox = %+v (ok=%v), want %+v", got, ok, want2)
	}
	box.Set(Bounds{})
	if got, ok := sent(h.commit()); !ok || got != (Bounds{}) {
		t.Fatalf("cleared CompositionBox = %+v (ok=%v), want zero", got, ok)
	}
}

func TestInputContextMenuReplacesThePlatformsOnlyWhenSet(t *testing.T) {
	var menus []ContextMenuEvent
	var ref Ref
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		return View{Children: []Node{
			Input{TestID: "plain"},
			Input{TestID: "own", Ref: &ref, OnContextMenu: func(e ContextMenuEvent) { menus = append(menus, e) }},
			Func(func(cx *Scope) Node {
				ProvideInputContextMenu(cx, func(ContextMenuEvent) { menus = append(menus, ContextMenuEvent{}) })
				return Input{TestID: "provided"}
			}),
		}}
	})
	h.commit()
	if h.find("plain").events().Has(driver.EventContextMenu) {
		t.Fatal("an input without OnContextMenu asks for context menus, replacing the platform's")
	}
	for _, id := range []string{"own", "provided"} {
		if !h.find(id).events().Has(driver.EventContextMenu) {
			t.Fatalf("%s: the input does not ask for context menus", id)
		}
	}
	if got := ref.EditActions(); got != 0 {
		t.Fatalf("EditActions before a menu = %b, want 0", got)
	}
	own := h.find("own")
	ownBounds := h.tree.surfaceBounds(own)
	h.tree.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: own.id, Point: Point{X: 3, Y: 4}, Page: Point{X: 3, Y: 34},
		Count: uint32(EditCopy | EditPaste | EditUndo)})
	wantAnchor := Bounds{Origin: Point{X: 3, Y: ownBounds.Origin.Y}, Size: Size{Height: ownBounds.Size.Height}}
	if len(menus) != 1 || menus[0].Position != (Point{X: 3, Y: 4}) || menus[0].PagePosition != (Point{X: 3, Y: 34}) || menus[0].Modifiers != (Modifiers{}) || menus[0].Anchor != wantAnchor {
		t.Fatalf("menus = %+v", menus)
	}
	if got := ref.EditActions(); got != EditCopy|EditPaste|EditUndo {
		t.Fatalf("EditActions = %b, want Copy, Paste and Undo", got)
	}
	// Platform-reported selection bounds narrow the anchor vertically within the field.
	h.tree.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: own.id, Point: Point{X: 5, Y: 6}, Page: Point{X: 5, Y: 25},
		Bounds: Bounds{Origin: Point{X: 4, Y: ownBounds.Origin.Y + 2}, Size: Size{Width: 40, Height: 10}}})
	wantSelAnchor := Bounds{Origin: Point{X: 5, Y: ownBounds.Origin.Y + 2}, Size: Size{Height: 10}}
	if len(menus) != 2 || menus[1].Anchor != wantSelAnchor {
		t.Fatalf("selection anchor = %+v, want %+v", menus[len(menus)-1].Anchor, wantSelAnchor)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventContextMenu, ID: h.find("provided").id})
	if len(menus) != 3 {
		t.Fatalf("the provided menu did not open: %+v", menus)
	}
}

func TestInputEditCommands(t *testing.T) {
	var ref, viewRef Ref
	var show *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		return View{Ref: &viewRef, Children: []Node{
			Show{When: show.Get, Then: func(*Scope) Node { return Input{Ref: &ref, TestID: "field"} }},
		}}
	})
	h.commit()
	field := h.find("field")
	ref.Cut()
	ref.Copy()
	ref.Paste()
	ref.SelectAll()
	ref.Undo()
	ref.Redo()
	b := h.commit()
	want := []EditAction{EditCut, EditCopy, EditPaste, EditSelectAll, EditUndo, EditRedo}
	if len(b.Items) != len(want) {
		t.Fatalf("items = %+v", b.Items)
	}
	for i, it := range b.Items {
		if it.Kind != driver.ItemEditCommand || it.ID != field.id || EditAction(it.Count) != want[i] {
			t.Fatalf("item %d = %+v, want ItemEditCommand %b", i, it, want[i])
		}
	}

	var nilRef *Ref
	viewRef.Copy()
	nilRef.Paste()
	if nilRef.EditActions() != 0 || viewRef.EditActions() != 0 {
		t.Fatal("a ref to no input reports edit actions")
	}
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("unexpected items from non-input/nil refs: %+v", b.Items)
	}

	ref.Undo()
	show.Set(false)
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemEditCommand {
			t.Fatalf("unmounted input still emitted ItemEditCommand: %+v", it)
		}
	}
}

func TestTextLoupeCommands(t *testing.T) {
	var ref Ref
	var show, hidden *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		show = NewSignal(cx, true)
		hidden = NewSignal(cx, false)
		return Show{When: show.Get, Then: func(*Scope) Node {
			return View{
				Ref:    &ref,
				TestID: "box",
				StyleFunc: func() Style {
					if hidden.Get() {
						return Style{Display: DisplayNone}
					}
					return Style{Width: Pt(200), Height: Pt(100)}
				},
			}
		}}
	})
	h.commit()
	box := h.find("box")

	// Multiple ShowTextLoupe calls in one turn coalesce to the latest command.
	firstCaret := Bounds{Origin: Point{X: 10, Y: 20}, Size: Size{Width: 2, Height: 18}}
	secondCaret := Bounds{Origin: Point{X: 44, Y: 20}, Size: Size{Width: 2, Height: 18}}
	ref.ShowTextLoupe(Point{X: 10, Y: 36}, firstCaret)
	ref.ShowTextLoupe(Point{X: 44, Y: 36}, secondCaret)
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemTextLoupe || b.Items[0].ID != box.id ||
		!b.Items[0].On || b.Items[0].Point != (Point{X: 44, Y: 36}) || b.Items[0].Frame != secondCaret {
		t.Fatalf("show batch = %+v", b.Items)
	}

	// HideTextLoupe sends ItemTextLoupe with On false.
	ref.HideTextLoupe()
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemTextLoupe || b.Items[0].ID != box.id || b.Items[0].On {
		t.Fatalf("hide batch = %+v", b.Items)
	}

	// Nil and unmounted refs are safe no-ops.
	var emptyRef Ref
	var nilRef *Ref
	emptyRef.ShowTextLoupe(Point{X: 1, Y: 2}, firstCaret)
	emptyRef.HideTextLoupe()
	nilRef.ShowTextLoupe(Point{X: 1, Y: 2}, firstCaret)
	nilRef.HideTextLoupe()
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("unexpected items from nil/empty refs: %+v", b.Items)
	}

	// Hiding or unmounting the view drops any pending loupe command.
	ref.ShowTextLoupe(Point{X: 10, Y: 36}, firstCaret)
	hidden.Set(true)
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemTextLoupe {
			t.Fatalf("hidden view still emitted ItemTextLoupe: %+v", it)
		}
	}

	hidden.Set(false)
	h.commit()
	ref.ShowTextLoupe(Point{X: 10, Y: 36}, firstCaret)
	show.Set(false)
	for _, it := range h.commit().Items {
		if it.Kind == driver.ItemTextLoupe {
			t.Fatalf("unmounted view still emitted ItemTextLoupe: %+v", it)
		}
	}
}

func TestInputContinuesLists(t *testing.T) {
	for _, tc := range []struct {
		name      string
		old, text string
		before    TextRange // reported before the edit, unless Start is -1
		input     Input
		want      string
	}{
		{name: "typed at the end", old: "- a", text: "- a\n", before: TextRange{Start: 3, End: 3}, want: "- a\n- "},
		{name: "empty item", old: "- a\n- ", text: "- a\n- \n", before: TextRange{Start: 6, End: 6}, want: "- a\n"},
		{name: "beside other breaks", old: "- a\n\nb", text: "- a\n\n\nb", before: TextRange{Start: 3, End: 3}, want: "- a\n- \n\nb"},
		{name: "over a selection", old: "- a and b", text: "- a\nb", before: TextRange{Start: 3, End: 8}, want: "- a\n- b"},
		{name: "nothing reported", old: "1. a", text: "1. a\n", before: TextRange{Start: -1}, want: "1. a\n2. "},
		{name: "after an emoji", old: "- 😀b", text: "- 😀\nb", before: TextRange{Start: 4, End: 4}, want: "- 😀\n- b"},
		{name: "a character", old: "- a", text: "- ab", before: TextRange{Start: 3, End: 3}, want: "- ab"},
		{name: "pasted lines", old: "- a", text: "- a\nb\n", before: TextRange{Start: 3, End: 3}, want: "- a\nb\n"},
		{name: "a break deleted", old: "- a\n", text: "- a", before: TextRange{Start: 4, End: 4}, want: "- a"},
		{name: "no room", old: "- a", text: "- a\n", before: TextRange{Start: 3, End: 3}, input: Input{MaxLength: 5}, want: "- a\n"},
		{name: "off", old: "- a", text: "- a\n", before: TextRange{Start: 3, End: 3}, input: Input{Multiline: true}, want: "- a\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var value *Signal[string]
			var changes []string
			h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
				value = NewSignal(cx, tc.old)
				in := tc.input
				in.TestID, in.Value = "in", value.Get
				in.ContinueLists, in.Multiline = !in.Multiline, true
				in.OnChange = func(s string) {
					changes = append(changes, s)
					value.Set(s)
				}
				return in
			})
			h.commit()
			in := h.find("in")
			if r := tc.before; r.Start >= 0 {
				h.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: in.id, Index: r.Start, Count: uint32(r.End)})
			}
			h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: tc.text, Count: 7})
			if len(changes) != 1 || changes[0] != tc.want {
				t.Fatalf("OnChange got %q, want %q once", changes, tc.want)
			}
			sent := ""
			for _, it := range h.commit().Items {
				if it.Kind == driver.ItemInputValue {
					if it.Count != 7 {
						t.Fatalf("the value answers edit %d, want 7", it.Count)
					}
					sent = it.Value
				}
			}
			if tc.want == tc.text {
				tc.want = ""
			}
			if sent != tc.want {
				t.Fatalf("the field was sent %q, want %q", sent, tc.want)
			}
		})
	}
}

// TestInputContinuesListsCaret reports the caret behind the new marker, though the platform reports where the line break put it, and ends the list there while other breaks follow.
func TestInputContinuesListsCaret(t *testing.T) {
	var value *Signal[string]
	var carets []TextRange
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		value = NewSignal(cx, "- a\n\nb")
		return Input{TestID: "in", Multiline: true, ContinueLists: true, Value: value.Get, OnChange: value.Set, OnSelectionChange: func(r TextRange) { carets = append(carets, r) }}
	})
	h.commit()
	in := h.find("in")
	count := uint32(0)
	edit := func(text string, caret int) {
		count++
		h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: text, Count: count})
		h.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: in.id, Index: caret, Count: uint32(caret)})
		h.commit()
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventSelectionChange, ID: in.id, Index: 3, Count: 3})
	edit("- a\n\n\nb", 4)
	if got := value.Get(); got != "- a\n- \n\nb" {
		t.Fatalf("the list went on as %q", got)
	}
	edit("- a\n- \n\n\nb", 7)
	if got := value.Get(); got != "- a\n\n\nb" {
		t.Fatalf("the list ended as %q", got)
	}
	edit("- a\nc\n\nb", 5)
	want := []TextRange{{Start: 3, End: 3}, {Start: 6, End: 6}, {Start: 4, End: 4}, {Start: 5, End: 5}}
	if !reflect.DeepEqual(carets, want) {
		t.Fatalf("carets %v, want %v", carets, want)
	}
}

func TestInputContinuesNoListWhileComposing(t *testing.T) {
	var got string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return Input{TestID: "in", Multiline: true, ContinueLists: true, DefaultValue: "- a", OnChange: func(s string) { got = s }, OnCompositionChange: func(Composition) {}}
	})
	h.commit()
	in := h.find("in")
	h.tree.Dispatch(driver.Event{Kind: driver.EventCompositionChange, ID: in.id, Text: "ni"})
	h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: in.id, Text: "- a\n", Count: 1})
	if got != "- a\n" {
		t.Fatalf("a composition left %q", got)
	}
}

// editorEngine lays multiline inputs out in lines of 30 points for every 40 of width, and records what it was asked.
type editorEngine struct {
	ApproxTextEngine
	asked *[]string
}

type editorText struct {
	driver.PreparedText
	text  string
	ratio float32
	asked *[]string
}

func (e editorEngine) PrepareInput(t *driver.AttributedText, ratio float32) driver.PreparedInput {
	return editorText{e.Prepare(t), t.Text, ratio, e.asked}
}

func (p editorText) Height(width Points) Points {
	*p.asked = append(*p.asked, fmt.Sprintf("%s@%vx%v", p.text, width, p.ratio))
	return 300 - 30*Points(int(width/40))
}

func (p editorText) Measure(width Points) Size {
	return Size{Width: width, Height: p.Height(width)}
}

// TestMultilineInputTakesItsEditorsHeight checks that a multiline input's value is measured by the engine's editor where it has its own rules, at whole pixels, and again for another display, while the placeholder is measured as the text it is drawn as (#5943).
func TestMultilineInputTakesItsEditorsHeight(t *testing.T) {
	root := NewRoot(RootOptions{})
	t.Cleanup(root.Dispose)
	var asked []string
	tree := NewTree(root, editorEngine{asked: &asked})
	tree.Resize(Size{Width: 400, Height: 600}, Geometry{})
	style := Style{Width: Pt(80.7), FontSize: 16}
	tree.Mount(func(*Scope) Node {
		return View{Style: Style{AlignItems: AlignStart}, Children: []Node{
			Input{Multiline: true, DefaultValue: "v", Style: style},
			Input{Multiline: true, Placeholder: "p", Style: style},
			Input{DefaultValue: "l", Style: style},
		}}
	})
	tree.Commit()
	height := func(value string) Points {
		for _, n := range tree.nodes {
			if n != nil && n.input != nil && n.input.value == value {
				return n.frame.Size.Height
			}
		}
		t.Fatalf("no input holds %q", value)
		return 0
	}
	if got := height("v"); got != 240 {
		t.Errorf("the value's field is %v tall, want the editor's 240", got)
	}
	if got := height(""); got >= 240 {
		t.Errorf("the placeholder's field is %v tall, want a text's line", got)
	}
	tree.SetEnvironment(Environment{PixelRatio: 2})
	tree.Commit()
	want := []string{"v@81x1", "v@80.5x2"}
	if got := slices.Compact(asked); !slices.Equal(got, want) {
		t.Errorf("the editor was asked for %q, want %q", got, want)
	}
}

// stepEditorEngine changes height at an exact width threshold to expose any
// mismatch between measured width and rounded content width.
type stepEditorEngine struct {
	ApproxTextEngine
	threshold Points
	tall      Points
	short     Points
}

type stepEditorText struct {
	driver.PreparedText
	threshold Points
	tall      Points
	short     Points
}

func (e stepEditorEngine) PrepareInput(t *driver.AttributedText, _ float32) driver.PreparedInput {
	return stepEditorText{e.Prepare(t), e.threshold, e.tall, e.short}
}

func (p stepEditorText) Height(width Points) Points {
	if width >= p.threshold {
		return p.short
	}
	return p.tall
}

func (p stepEditorText) Measure(width Points) Size {
	return Size{Width: width, Height: p.Height(width)}
}

// TestGrowingInputRefitsToRoundedContentWidth checks that a growing multiline
// input matches the height for its actual rounded content width across
// fractional widths, fractional positions, odd-width flex rows, position moves
// and display scales (#6839).
func TestGrowingInputRefitsToRoundedContentWidth(t *testing.T) {
	const (
		threshold = Points(81)
		tall      = Points(96)
		short     = Points(72)
	)
	root := NewRoot(RootOptions{})
	t.Cleanup(root.Dispose)
	tree := NewTree(root, stepEditorEngine{threshold: threshold, tall: tall, short: short})
	tree.Resize(Size{Width: 400, Height: 600}, Geometry{})

	var shift *Signal[Points]
	tree.Mount(func(cx *Scope) Node {
		shift = NewSignal(cx, Points(0))
		return View{Style: Style{Width: Pt(400), Height: Pt(600)}, Children: []Node{
			// 80.5 at x=0 rounds to 81 -> short.
			View{Style: Style{Position: Absolute, Left: Pt(0)}, Children: []Node{
				Input{TestID: "w80.5", Multiline: true, DefaultValue: "v", Style: Style{Width: Pt(80.5), FontSize: 16}},
			}},
			// 80.3 at x=0.4 rounds [0.4, 80.7] -> [0, 81] = 81 -> short.
			View{Style: Style{Position: Absolute, Left: Pt(0.4)}, Children: []Node{
				Input{TestID: "w80.3-x0.4", Multiline: true, DefaultValue: "v", Style: Style{Width: Pt(80.3), FontSize: 16}},
			}},
			// 80.7 at x=0.6 rounds [0.6, 81.3] -> [1, 81] = 80 -> tall.
			View{Style: Style{Position: Absolute, Left: Pt(0.6)}, Children: []Node{
				Input{TestID: "w80.7-x0.6", Multiline: true, DefaultValue: "v", Style: Style{Width: Pt(80.7), FontSize: 16}},
			}},
			// 92.7 with fractional padding 6.4 at x=0.6 rounds box [0.6, 93.3]->[1, 93]=92,
			// pad left pixel(7.0)-1=6, pad right 93-pixel(86.9)=6 -> content 80 -> tall.
			View{Style: Style{Position: Absolute, Left: Pt(0.6)}, Children: []Node{
				Input{TestID: "pad6.4-x0.6", Multiline: true, DefaultValue: "v", Style: Style{Width: Pt(92.7), Padding: All(6.4), FontSize: 16}},
			}},
			// Two FlexGrow:1 inputs in a 161pt row split 80.5 each:
			// first rounds [0, 80.5] -> 81 (short), second [80.5, 161] -> 80 (tall).
			View{Style: Style{Direction: Row, Width: Pt(161), AlignItems: AlignStart}, Children: []Node{
				Input{TestID: "flex-a", Multiline: true, DefaultValue: "v", Style: Style{FlexGrow: 1, FontSize: 16}},
				Input{TestID: "flex-b", Multiline: true, DefaultValue: "v", Style: Style{FlexGrow: 1, FontSize: 16}},
			}},
			// Moving horizontally from x=0 to x=0.6 flips rounded width from 81 to 80.
			View{StyleFunc: func() Style { return Style{Position: Absolute, Left: Pt(shift.Get())} }, Children: []Node{
				Input{TestID: "moving", Multiline: true, DefaultValue: "v", Style: Style{Width: Pt(80.7), FontSize: 16}},
			}},
		}}
	})
	find := func(id string) *node {
		for _, n := range tree.nodes {
			if n != nil && !n.deleted && n.props.TestID == id {
				return n
			}
		}
		t.Fatalf("no node %q", id)
		return nil
	}
	check := func(id string, wantW, wantH Points) {
		t.Helper()
		c := find(id).input.config.Content.Size
		if c.Width != wantW || c.Height != wantH {
			t.Errorf("%s: content size = %v×%v, want %v×%v", id, c.Width, c.Height, wantW, wantH)
		}
	}

	tree.Commit()
	check("w80.5", 81, short)
	check("w80.3-x0.4", 81, short)
	check("w80.7-x0.6", 80, tall)
	check("pad6.4-x0.6", 80, tall)
	check("flex-a", 81, short)
	check("flex-b", 80, tall)
	check("moving", 81, short)

	// Shifting left from 0 to 0.6 changes rounded width from 81 to 80 without
	// changing the input's own unrounded width.
	shift.Set(0.6)
	tree.Commit()
	check("moving", 80, tall)

	// At scale 2, 80.7 at x=0 rounds to 161/2 = 80.5 (< 81 -> tall), while
	// 80.7 at x=0.6 rounds [1, 163]/2 = 81 (short).
	tree.SetEnvironment(Environment{PixelRatio: 2})
	tree.Commit()
	check("w80.5", 80.5, tall)
	check("w80.7-x0.6", 81, short)
}

func TestCompositionReplacementNeedsCurrentField(t *testing.T) {
	var got Composition
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		return Input{TestID: "in", Value: func() string { return "前新后" }, OnCompositionChange: func(c Composition) { got = c }}
	})
	h.commit()
	in := h.find("in")
	r := TextRange{End: 1}
	for _, base := range []string{"新", "前旧后", "前新后"} {
		for i, text := range []string{"a", "an"} {
			ev := driver.Event{ID: in.id, Kind: driver.EventCompositionChange, Text: text, CompositionReplacement: r}
			if i == 0 {
				ev.Shown = &base
			}
			h.tree.Dispatch(ev)
			if !got.Composing || (got.Replacement != nil) != (base == "前新后") || got.Replacement != nil && *got.Replacement != r {
				t.Fatalf("base %q update %d: replacement %v", base, i, got.Replacement)
			}
		}
		h.tree.Dispatch(driver.Event{ID: in.id, Kind: driver.EventCompositionChange, Finished: true})
		if got.Replacement != nil {
			t.Fatal("replacement survived end")
		}
	}
}
