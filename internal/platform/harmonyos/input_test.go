//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestInputSendsEditability checks that a field's input operation carries its editability at o[13] and o[14], its padding (top, right, bottom, left) at o[15]..o[18] (#1598), whether it hides its scroll indicator at o[19] (#1596), its font family, italic style, line height and alignment at o[20]..o[23] (#1597), and its MaxLength and PasteBehavior at o[24]..o[25] (#3987).
func TestInputSendsEditability(t *testing.T) {
	pad := driver.Edges{Top: 18, Right: 20, Bottom: 22, Left: 12}
	for _, c := range []driver.InputConfig{
		{Readonly: true},
		{Disabled: true},
		{Multiline: true, Padding: pad, HideIndicator: true},
		{Style: driver.TextStyle{Font: driver.Font{Family: "Avenir", Italic: true}, LineHeight: 28, Align: driver.TextAlignCenter}},
		{MaxLength: 6, PasteBehavior: driver.PasteReport},
		{},
	} {
		m := &mounter{views: map[driver.NodeID]*view{}}
		m.input(4, &c)
		var got [][]any
		if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || len(got[0]) != 29 || got[0][0] != "in" {
			t.Fatalf("input operations %v, want one in of 29 elements", got)
		}
		o := got[0]
		if o[13] != c.Readonly || o[14] != c.Disabled || o[19] != c.HideIndicator {
			t.Errorf("readonly %v, disabled %v, hideIndicator %v; want %v, %v, %v",
				o[13], o[14], o[19], c.Readonly, c.Disabled, c.HideIndicator)
		}
		if o[15] != float64(c.Padding.Top) || o[16] != float64(c.Padding.Right) ||
			o[17] != float64(c.Padding.Bottom) || o[18] != float64(c.Padding.Left) {
			t.Errorf("padding %v %v %v %v, want %+v", o[15], o[16], o[17], o[18], c.Padding)
		}
		if o[20] != c.Style.Font.Family || o[21] != c.Style.Font.Italic ||
			o[22] != float64(c.Style.LineHeight) || o[23] != float64(c.Style.Align) {
			t.Errorf("style %v %v %v %v, want %q %v %v %v", o[20], o[21], o[22], o[23],
				c.Style.Font.Family, c.Style.Font.Italic, c.Style.LineHeight, c.Style.Align)
		}
		if o[24] != float64(c.MaxLength) || o[25] != float64(c.PasteBehavior) {
			t.Errorf("maxLength %v, pasteBehavior %v; want %d, %d",
				o[24], o[25], c.MaxLength, c.PasteBehavior)
		}
	}
}

// TestInputUpdatesMaxLengthAndPasteBehavior verifies that updating an existing
// field's MaxLength and PasteBehavior updates the mounter view and emits
// updated "in" op arguments for the ArkTS host.
func TestInputUpdatesMaxLengthAndPasteBehavior(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{5: {id: 5, kind: driver.KindInput}}}
	steps := []struct {
		maxLen int
		paste  driver.PasteBehavior
	}{
		{6, driver.PasteReport},
		{12, driver.PasteInsert},
		{0, driver.PasteReport},
		{0, driver.PasteInsert},
	}
	for _, step := range steps {
		m.o.reset()
		m.input(5, &driver.InputConfig{MaxLength: step.maxLen, PasteBehavior: step.paste})
		var got [][]any
		if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || len(got[0]) != 29 || got[0][0] != "in" {
			t.Fatalf("input ops = %v, want single 29-element in op", got)
		}
		if got[0][24] != float64(step.maxLen) || got[0][25] != float64(step.paste) {
			t.Errorf("encoded (%v, %v), want (%d, %d)", got[0][24], got[0][25], step.maxLen, step.paste)
		}
		if m.views[5].maxLength != step.maxLen || m.views[5].pasteBehavior != step.paste {
			t.Errorf("view (%d, %d), want (%d, %d)", m.views[5].maxLength, m.views[5].pasteBehavior, step.maxLen, step.paste)
		}
	}
}

func TestMultilineInputScrolls(t *testing.T) {
	s := &surface{}
	m := newMounter(s)
	m.views[1] = &view{id: 1, kind: driver.KindView, frame: driver.Bounds{Size: driver.Size{Width: 300, Height: 400}}}
	m.views[2] = &view{id: 2, kind: driver.KindInput, parent: 1, frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 200, Height: 80}}}
	m.views[3] = &view{id: 3, kind: driver.KindInput, parent: 1, frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 120}, Size: driver.Size{Width: 200, Height: 40}}}
	m.input(2, &driver.InputConfig{Multiline: true, HideIndicator: true})
	m.input(3, &driver.InputConfig{Multiline: false})

	if got := m.scrollTarget(driver.Point{X: 50, Y: 40}); got != 2 {
		t.Fatalf("multiline scrollTarget = %d, want 2", got)
	}
	if got := m.scrollTarget(driver.Point{X: 50, Y: 140}); got != 0 {
		t.Fatalf("single-line scrollTarget = %d, want 0", got)
	}

	m.o.reset()
	m.scrollTo(2, driver.Point{Y: 45}, false)
	var ops [][]any
	if err := json.Unmarshal(m.o.bytes(), &ops); err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0][0] != "so" || ops[0][1] != float64(2) || ops[0][3] != float64(45) {
		t.Fatalf("scrollTo ops = %v, want [so 2 0 45 false]", ops)
	}
	if m.views[2].applied != 1 {
		t.Fatalf("applied = %d, want 1", m.views[2].applied)
	}
}

func TestInputEditedEnforcesMaxLengthAndSyncsValue(t *testing.T) {
	var events []driver.Event
	var batches [][][]any
	s := &surface{
		dispatchFn: func(ev driver.Event) { events = append(events, ev) },
		submitFn: func(ops []byte) {
			var got [][]any
			if err := json.Unmarshal(ops, &got); err != nil {
				t.Errorf("unmarshal ops %q: %v", ops, err)
				return
			}
			batches = append(batches, got)
		},
	}
	m := newMounter(s)
	s.m = m
	m.views[7] = &view{id: 7, kind: driver.KindInput}
	m.input(7, &driver.InputConfig{MaxLength: 6})
	m.o.reset()

	// Typing/pasting past MaxLength clamps to 6 UTF-16 units and pushes "iv" back.
	m.edited(7, "1234567890")
	if len(events) != 1 || events[0].Kind != driver.EventChangeText || events[0].Text != "123456" {
		t.Fatalf("events after over-cap edit = %+v, want one ChangeText(123456)", events)
	}
	if len(batches) != 1 || len(batches[0]) != 1 || batches[0][0][0] != "iv" || batches[0][0][2] != "123456" {
		t.Fatalf("synced ops = %v, want [[iv 7 123456]]", batches)
	}
	if m.views[7].value != "123456" {
		t.Fatalf("view value = %q, want 123456", m.views[7].value)
	}

	// Typing another char at the cap syncs "iv" back without dispatching a duplicate EventChangeText.
	events = nil
	batches = nil
	m.edited(7, "1234567")
	if len(events) != 0 {
		t.Fatalf("expected no EventChangeText at cap, got %+v", events)
	}
	if len(batches) != 1 || batches[0][0][0] != "iv" || batches[0][0][2] != "123456" {
		t.Fatalf("expected iv revert at cap, got %v", batches)
	}

	// Surrogate pair counts as two UTF-16 units: fits in 4+2=6, rejected in 5+2=7.
	events = nil
	batches = nil
	m.views[7].value = "12345"
	m.edited(7, "12345😀")
	if len(events) != 0 || m.views[7].value != "12345" {
		t.Fatalf("surrogate pair in 1 remaining unit: events=%+v value=%q", events, m.views[7].value)
	}
	m.views[7].value = "1234"
	m.edited(7, "1234😀x")
	if len(events) != 1 || events[0].Text != "1234😀" {
		t.Fatalf("surrogate pair in 2 remaining units: events=%+v", events)
	}
}

func TestInputPasteEventDispatchesOnPaste(t *testing.T) {
	var events []driver.Event
	s := &surface{dispatchFn: func(ev driver.Event) { events = append(events, ev) }}
	m := newMounter(s)
	s.m = m
	m.views[8] = &view{id: 8, kind: driver.KindInput}
	m.input(8, &driver.InputConfig{PasteBehavior: driver.PasteReport})

	s.event([]js.Value{js.ValueOf("paste"), js.ValueOf(8), js.ValueOf(0), js.ValueOf(0), js.ValueOf("998877")})
	if len(events) != 1 || events[0].Kind != driver.EventPaste || events[0].ID != 8 {
		t.Fatalf("paste events = %+v, want one EventPaste for id 8", events)
	}
	pe, ok := events[0].Data.(*driver.PasteEvent)
	if !ok || pe == nil || pe.Text != "998877" {
		t.Fatalf("paste data = %#v, want Text=998877", events[0].Data)
	}

	// Readonly/disabled fields do not dispatch EventPaste.
	events = nil
	m.input(8, &driver.InputConfig{Readonly: true, PasteBehavior: driver.PasteReport})
	s.event([]js.Value{js.ValueOf("paste"), js.ValueOf(8), js.ValueOf(0), js.ValueOf(0), js.ValueOf("ignored")})
	if len(events) != 0 {
		t.Fatalf("readonly field dispatched paste: %+v", events)
	}
}
