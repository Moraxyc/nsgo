package core

import (
	"testing"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/layout"
)

func TestNodeStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(node{}); got > 352 {
		t.Errorf("core.node size = %d B, want <= 352 B", got)
	}
	if got := unsafe.Sizeof(textNode{}); got > 480 {
		t.Errorf("core.textNode size = %d B, want <= 480 B", got)
	}
	if got := unsafe.Sizeof(spanNode{}); got > 64 {
		t.Errorf("core.spanNode size = %d B, want <= 64 B", got)
	}
	// The asked pointer replaced a leaf's four inline answers in stateExtra, which containers with an extra paid for too: a view with a text takes less in all, though State left the 480-byte size class.
	if got := unsafe.Sizeof(layout.State{}); got > 488 {
		t.Errorf("layout.State size = %d B, want <= 488 B", got)
	}
}

func TestIconSharesImmutableDrawing(t *testing.T) {
	svg, err := ParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M5 12h14"/><path d="M12 5l7 7-7 7"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	h := newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node {
		kids := make([]Node, 0, 16)
		for range 16 {
			kids = append(kids, Icon{SVG: svg, Style: Style{Width: Pt(16), Height: Pt(16), Color: RGB(0x222222)}})
		}
		return View{Children: kids}
	})
	b := h.commit()
	var first *driver.Drawing
	count := 0
	for _, it := range b.Items {
		if it.Kind != driver.ItemCanvas || it.Drawing == nil {
			continue
		}
		count++
		if first == nil {
			first = it.Drawing
		} else if it.Drawing != first {
			t.Fatalf("identical static icons produced distinct *driver.Drawing instances (%p vs %p)", first, it.Drawing)
		}
	}
	if count != 16 {
		t.Fatalf("expected 16 ItemCanvas items, got %d", count)
	}
}

func TestInternViewStyleSkipsPointerEffects(t *testing.T) {
	rt := &runtime{}
	for i := range 32 {
		vs := defaultViewStyle
		vs.Effects = &driver.Effects{Shadows: []driver.BoxShadow{{Blur: Points(i + 1), Color: RGB(0x000000)}}}
		got := rt.internViewStyle(vs)
		if got.Effects != vs.Effects {
			t.Fatal("internViewStyle altered Effects pointer")
		}
	}
	if n := rt.viewStyles.Len(); n != 0 {
		t.Fatalf("internViewStyle retained %d pointer-bearing ViewStyle entries, want 0", n)
	}
}

func TestInternViewPropsSharesStaticAndSkipsUnique(t *testing.T) {
	rt := &runtime{}
	p1 := driver.ViewProps{Role: RoleText, Selectable: SelectableOn}
	a := rt.internViewProps(p1)
	b := rt.internViewProps(p1)
	if a == nil || a != b {
		t.Fatalf("internViewProps did not share identical static ViewProps (%p vs %p)", a, b)
	}
	if got := rt.internViewProps(driver.ViewProps{Role: RoleButton, TestID: "unique"}); got != nil {
		t.Fatalf("internViewProps cached unique TestID ViewProps: %+v", got)
	}
	ids := []NodeID{1, 2}
	if got := rt.internViewProps(driver.ViewProps{LabelledBy: &ids}); got != nil {
		t.Fatalf("internViewProps cached pointer-bearing ViewProps: %+v", got)
	}
	if n := rt.viewProps.Len(); n != 1 {
		t.Fatalf("internViewProps retained %d entries, want 1", n)
	}
}

func TestShowToggleReleasesSubtree(t *testing.T) {
	var on *Signal[bool]
	h := newHost(t, Size{Width: 400, Height: 400}, func(cx *Scope) Node {
		on = NewSignal(cx, true)
		return View{Children: []Node{
			Show{
				When: on.Get,
				Then: func(cx *Scope) Node {
					kids := make([]Node, 0, 50)
					for range 50 {
						kids = append(kids, View{
							Class: "p-2 border",
							Style: Style{Height: Pt(20), Background: RGB(0xeeeeee)},
							Children: []Node{
								Text{Content: "item", Style: Style{FontSize: 13}},
							},
						})
					}
					return View{Children: kids}
				},
			},
		}}
	})
	h.commit()
	baseNodes := len(h.tree.nodes)
	for range 20 {
		on.Set(false)
		h.commit()
		on.Set(true)
		h.commit()
	}
	on.Set(false)
	h.commit()
	if got := len(h.tree.nodes); got > baseNodes+8 {
		t.Fatalf("Tree.nodes grew after Show toggles: got %d, base %d", got, baseNodes)
	}
	if len(h.tree.classParents) != 0 {
		t.Fatalf("classParents retained %d entries after Show hid", len(h.tree.classParents))
	}
	if len(h.tree.peerParents) != 0 {
		t.Fatalf("peerParents retained %d entries after Show hid", len(h.tree.peerParents))
	}
	if len(h.tree.relationSources) != 0 {
		t.Fatalf("relationSources retained %d entries after Show hid", len(h.tree.relationSources))
	}
}
