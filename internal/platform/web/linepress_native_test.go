//go:build js && wasm && nsgotest

package web

import (
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/diff"
	"github.com/nsgo-dev/nsgo/core"
)

// A diff whose lines take presses on their text still selects it: a click or a tap presses its line, and a drag or a double click selects.
func TestDiffLinePressAndSelection(t *testing.T) {
	p := newProbe(t, func(p *probe, _ *core.Scope) core.Node {
		return diff.DiffView{Unified: true, Selectable: true, NoHighlighting: true,
			NewValue: func() string {
				return "alpha beta gamma\ndelta epsilon zeta\neta theta iota\n1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n19\n20\n"
			},
			OldValue:    func() string { return "" },
			OnLinePress: func(l diff.Line) { p.add("line%d", l.Line) },
			TestID:      "diff",
			Style:       core.Style{Width: core.Pt(300), Height: core.Pt(300)}}
	})
	selected := func() string { return js.Global().Call("getSelection").Call("toString").String() }
	// Past the multi-click interval, so that each press is a first click.
	rest := func() { time.Sleep(600 * time.Millisecond) }

	p.op("press", 80, 10)
	p.want("a click", "line0")
	rest()
	p.op("press", 80, 30)
	p.want("a click on the next line", "line1")
	rest()
	p.path("drag", 60, 10, 140, 30)
	p.want("a drag over the text", "")
	if selected() == "" {
		t.Error("a drag over the text selected nothing")
	}
	rest()
	p.op("press", 80, 10)
	p.take()
	rest()
	p.path("drag", 60, 10, 110, 10)
	p.want("a drag along a line", "")
	if selected() == "" {
		t.Error("a drag along a line selected nothing")
	}
	js.Global().Call("getSelection").Call("removeAllRanges")
	if p.mount.Call("contains", js.Global().Get("document").Get("activeElement")).Bool() {
		t.Error("a click focused a line")
	}
	if n := p.mount.Call("querySelectorAll", "[role=button][tabindex='0']").Get("length").Int(); n != 1 {
		t.Errorf("%d lines are Tab stops after the clicks, want 1", n)
	}
	rest()

	p.tap(80, 50)
	p.want("a tap", "line2")
	p.path("touchDrag", 80, 250, 80, 100)
	time.Sleep(200 * time.Millisecond)
	p.want("a finger's drag", "")
	if top := p.find("diff").Get("scrollTop").Float(); top <= 0 {
		t.Errorf("a finger's drag scrolled to %v", top)
	}
}
