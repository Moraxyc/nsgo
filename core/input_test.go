package core

import (
	"reflect"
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
	if len(menus) != 1 || menus[0] != (ContextMenuEvent{Position: Point{X: 3, Y: 4}, PagePosition: Point{X: 3, Y: 34}, Anchor: wantAnchor}) {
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
