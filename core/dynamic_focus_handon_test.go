package core

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestDynamicFocusHandsOnWhenItemIsCertain(t *testing.T) {
	for _, c := range []struct {
		name       string
		next       []string
		wantFocus  string
		wantBlur   bool
		itemTestID bool
		rowTestID  bool
	}{
		{"same rows", []string{"a", "b", "c"}, "b", false, false, false},
		{"row added after", []string{"a", "b", "c", "n"}, "", true, false, false},
		{"row removed after", []string{"a", "b"}, "", true, false, false},
		{"row added before", []string{"n", "a", "b", "c"}, "", true, false, false},
		{"rows shifted up", []string{"b", "c"}, "", true, false, false},
		{"focused row removed", []string{"a", "c"}, "", true, false, false},
		{"same count by position", []string{"a", "c", "d"}, "c", false, false, false},
		{"item test ID keeps a row that stays in place", []string{"a", "b", "c", "n"}, "b", false, true, false},
		{"item test ID drops a removed row", []string{"a", "c"}, "", true, true, false},
		{"row test ID keeps its child", []string{"n", "a", "b", "c"}, "b", false, false, true},
		{"row test ID drops a removed row", []string{"a", "c"}, "", true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var rows *Signal[[]string]
			var run *Signal[int]
			refs := map[string]*Ref{}
			var blurs []string
			h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
				rows = NewSignalFunc(cx, []string{"a", "b", "c"}, slices.Equal[[]string])
				run = NewSignal(cx, 0)
				return View{Children: []Node{Dynamic(func(*Scope) Node {
					run.Get()
					var out []Node
					for _, s := range rows.Get() {
						ref := new(Ref)
						refs[s] = ref
						button := View{Ref: ref, Style: Style{Width: Pt(80), Height: Pt(20)}, OnPress: func(PressEvent) {},
							OnBlur: func() { blurs = append(blurs, s) }}
						if c.itemTestID {
							button.TestID = "remove-" + s
						}
						row := View{Children: []Node{Text{Content: s}, button}}
						if c.rowTestID {
							row.TestID = "row-" + s
						}
						out = append(out, row)
					}
					return View{Children: out}
				})}}
			})
			defer h.root.Dispose()
			h.commit()
			h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: refs["b"].n.id})
			h.commit()
			h.drain()
			if h.tree.focus != refs["b"].n {
				t.Fatal("b's button did not take the focus")
			}

			refs = map[string]*Ref{}
			rows.Set(c.next)
			run.Set(run.GetUntracked() + 1)
			h.commit()
			h.drain()
			got := ""
			for s, ref := range refs {
				if ref.n != nil && ref.n.states&stateFocused != 0 {
					if got != "" {
						t.Fatalf("both %q and %q have the focus", got, s)
					}
					got = s
				}
			}
			if got != c.wantFocus {
				t.Errorf("focus is on %q, want %q", got, c.wantFocus)
			}
			if (h.tree.focus == nil) != (c.wantFocus == "") {
				t.Errorf("tree focus = %v, want %q", h.tree.focus, c.wantFocus)
			}
			if hasBlur := slices.Equal(blurs, []string{"b"}); hasBlur != c.wantBlur {
				t.Errorf("blur heard %q, want blur %v", blurs, c.wantBlur)
			}
		})
	}
}

func collectInputs(n *node, out *[]*node) {
	if n.input != nil && !n.deleted {
		*out = append(*out, n)
	}
	for _, c := range n.children {
		collectInputs(c, out)
	}
}

func TestDynamicUncontrolledInputTextMovesOnlyWhenItemIsCertain(t *testing.T) {
	for _, c := range []struct {
		name     string
		next     []string
		fieldID  bool
		rowID    bool
		wantText map[string]string
	}{
		{"no test IDs drop shifted text", []string{"b", "c"}, false, false, map[string]string{"b": "", "c": ""}},
		{"field test IDs keep text in place", []string{"a", "b"}, true, false, map[string]string{"field-a": "", "field-b": "for b"}},
		{"row test IDs keep shifted text", []string{"b", "c"}, false, true, map[string]string{"b": "for b", "c": ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var rows *Signal[[]string]
			h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
				rows = NewSignalFunc(cx, []string{"a", "b", "c"}, slices.Equal[[]string])
				return View{Children: []Node{Dynamic(func(*Scope) Node {
					var out []Node
					for _, s := range rows.Get() {
						field := Input{DefaultValue: "", Style: Style{Width: Pt(80), Height: Pt(20)}}
						if c.fieldID {
							field.TestID = "field-" + s
						}
						row := View{Children: []Node{Text{Content: s}, field}}
						if c.rowID {
							row.TestID = "row-" + s
						}
						out = append(out, row)
					}
					return View{Children: out}
				})}}
			})
			defer h.root.Dispose()
			h.commit()
			var inputs []*node
			collectInputs(h.tree.view, &inputs)
			if len(inputs) != 3 {
				t.Fatalf("found %d inputs, want 3", len(inputs))
			}
			h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: inputs[1].id})
			h.tree.Dispatch(driver.Event{Kind: driver.EventChangeText, ID: inputs[1].id, Text: "for b", Count: uint32(len("for b"))})
			h.commit()
			h.drain()

			rows.Set(c.next)
			h.commit()
			h.drain()
			inputs = inputs[:0]
			collectInputs(h.tree.view, &inputs)
			if len(inputs) != len(c.next) {
				t.Fatalf("found %d inputs, want %d", len(inputs), len(c.next))
			}
			for i, in := range inputs {
				key := c.next[i]
				if c.fieldID {
					key = in.props.TestID
				}
				if got, want := in.input.value, c.wantText[key]; got != want {
					t.Errorf("input %s value = %q, want %q", key, got, want)
				}
			}
		})
	}
}

func TestDynamicFocusDropsWhenReplacementTakesNoFocus(t *testing.T) {
	for _, sameID := range []bool{false, true} {
		name := "no TestID"
		if sameID {
			name = "same TestID"
		}
		t.Run(name, func(t *testing.T) {
			var busy *Signal[bool]
			var btnRef, plainRef Ref
			blurs := 0
			h := newHost(t, Size{Width: 300, Height: 300}, func(cx *Scope) Node {
				busy = NewSignal(cx, false)
				return View{Children: []Node{
					View{TestID: "first", Style: Style{Width: Pt(80), Height: Pt(20)}, OnPress: func(PressEvent) {}},
					Dynamic(func(*Scope) Node {
						if busy.Get() {
							v := View{Ref: &plainRef, Style: Style{Width: Pt(80), Height: Pt(20)}, Children: []Node{Text{Content: "Loading"}}}
							if sameID {
								v.TestID = "slot"
							}
							return v
						}
						v := View{
							Ref:     &btnRef,
							Style:   Style{Width: Pt(80), Height: Pt(20)},
							OnPress: func(PressEvent) {},
							OnBlur:  func() { blurs++ },
						}
						if sameID {
							v.TestID = "slot"
						}
						return v
					}),
				}}
			})
			defer h.root.Dispose()
			h.commit()
			oldID := btnRef.n.id
			h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: oldID})
			h.commit()
			h.drain()
			if h.tree.focus != btnRef.n {
				t.Fatal("button did not take focus")
			}

			busy.Set(true)
			h.commit()
			h.drain()
			if plainRef.n.id == oldID {
				t.Errorf("plain view took focused button's native ID %d", oldID)
			}
			if h.tree.focus != nil {
				t.Errorf("tree focus = %v, want nil", h.tree.focus)
			}
			if blurs != 1 {
				t.Errorf("OnBlur ran %d times, want 1", blurs)
			}
			if last, _ := h.tree.focusStart.before(); last != h.find("first") {
				t.Errorf("focusStart.before() = %v, want first (%v)", last, h.find("first"))
			}
		})
	}
}
