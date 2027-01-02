//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// A canvas with ElementsHidden is aria-hidden with the elements of its CanvasNodes, so no image in the page goes without a name, as axe's role-img-alt requires, while a labelled canvas stays a named image (#5408).
func TestCanvasElementsHiddenARIA(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-canvas-hidden")
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	scene := func(d *core.Drawing, _ core.Size) {
		d.SetFillColor(core.RGB(0x336699)).FillRect(0, 0, 40, 40)
		d.Node(core.CanvasNode{ID: "door", Bounds: core.Bounds{Size: core.Size{Width: 20, Height: 20}}, Role: core.RoleButton, Label: "Door"})
	}
	size := core.Style{Width: core.Pt(40), Height: core.Pt(40)}
	s := open(func(cx *core.Scope) core.Node {
		return core.View{Children: []core.Node{
			core.Canvas{TestID: "scene", ElementsHidden: true, Style: size, Draw: scene},
			core.Canvas{TestID: "chart", Label: "Sales", Style: size, Draw: scene},
		}}
	}, Options{Mount: "#nsgo-canvas-hidden"}, nil)
	defer s.engine.Close()
	find := func(id string) js.Value { return mount.Call("querySelector", "[data-testid="+id+"]") }
	nodes := func(id string) js.Value {
		if el := find(id); el.Truthy() {
			return el.Call("querySelectorAll", "[data-canvas-node]")
		}
		return js.Undefined()
	}
	deadline := time.Now().Add(5 * time.Second)
	for !nodes("scene").Truthy() || nodes("scene").Length() == 0 || !nodes("chart").Truthy() || nodes("chart").Length() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the canvases' nodes")
		}
		time.Sleep(10 * time.Millisecond)
	}
	hidden, chart := find("scene"), find("chart")
	if got := hidden.Call("getAttribute", "aria-hidden"); got.IsNull() || got.String() != "true" {
		t.Errorf("hidden canvas aria-hidden = %v, want true", got)
	}
	if node := nodes("scene").Index(0); !node.Call("closest", `[aria-hidden="true"]`).Truthy() {
		t.Error("the hidden canvas's node is outside an aria-hidden subtree")
	}
	if chart.Call("hasAttribute", "aria-hidden").Bool() || chart.Call("getAttribute", "role").String() != "img" ||
		chart.Call("getAttribute", "aria-label").String() != "Sales" {
		t.Errorf("labelled canvas = role %v, label %v, aria-hidden %v; want a named image",
			chart.Call("getAttribute", "role"), chart.Call("getAttribute", "aria-label"), chart.Call("getAttribute", "aria-hidden"))
	}
	// axe's role-img-alt: every image that assistive technology can reach has a name.
	images := mount.Call("querySelectorAll", `[role="img"]`)
	for i := range images.Length() {
		img := images.Index(i)
		if img.Call("closest", `[aria-hidden="true"]`).Truthy() {
			continue
		}
		if label := img.Call("getAttribute", "aria-label"); label.IsNull() || label.String() == "" {
			t.Errorf("image %v has no name", img.Call("getAttribute", "data-testid"))
		}
	}
}

// TestCanvasNodeOrientationARIA reports a canvas node's orientation as
// aria-orientation, follows a redraw that changes it on the element it keeps,
// and reports none without one.
func TestCanvasNodeOrientationARIA(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("run with nsgo test -target web")
	}
	mount := doc.Call("createElement", "div")
	mount.Set("id", "nsgo-canvas-orientation")
	doc.Get("body").Call("appendChild", mount)
	defer mount.Call("remove")
	var set func(core.AccessibilityOrientation)
	s := open(func(cx *core.Scope) core.Node {
		orientation := core.NewSignal(cx, core.AccessibilityVertical)
		set = func(o core.AccessibilityOrientation) { cx.Post(func() { orientation.Set(o) }) }
		return core.Canvas{Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}, Draw: func(d *core.Drawing, _ core.Size) {
			d.Node(core.CanvasNode{TestID: "gain", Role: core.RoleAdjustable, Label: "Gain", Max: 10, Orientation: orientation.Get()})
		}}
	}, Options{Mount: "#nsgo-canvas-orientation"}, nil)
	defer s.engine.Close()
	wait := func(want string) js.Value {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			el := mount.Call("querySelector", "[data-testid=gain]")
			got := "no element"
			if el.Truthy() {
				got = ""
				if attr := el.Call("getAttribute", "aria-orientation"); !attr.IsNull() {
					got = attr.String()
				}
			}
			if got == want {
				return el
			}
			if time.Now().After(deadline) {
				t.Fatalf("aria-orientation = %q, want %q", got, want)
			}
		}
	}
	el := wait("vertical")
	set(core.AccessibilityHorizontal)
	if !wait("horizontal").Equal(el) {
		t.Error("a changed orientation replaced the node's element")
	}
	set(core.AccessibilityOrientationNone)
	wait("")
}
