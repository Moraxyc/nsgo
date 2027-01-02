//go:build js && wasm

package web

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/linebreaktest"
)

func TestLineBreaks(t *testing.T) {
	s, _ := mountTestSurface(t, spill)
	linebreaktest.Check(t, s, driver.Font{Size: 14, Weight: 400})
}

func TestLineBreaksKeepWords(t *testing.T) {
	s, _ := mountTestSurface(t, spill)
	linebreaktest.CheckWords(t, s, driver.Font{Size: 14, Weight: 400})
}

func TestLineBreaksFillColumns(t *testing.T) {
	s, _ := mountTestSurface(t, spill)
	linebreaktest.CheckColumns(t, s, driver.Font{Size: 14, Weight: 400})
}

// TestLineBreaksKeepTheText holds the drawn element to the app's text, its lines to those measured, and a press on a line past the first to its byte.
func TestLineBreaksKeepTheText(t *testing.T) {
	const text = "git status --short a/b/c"
	mountedAs := func(spans []core.Span) (*surface, *view) {
		content := text
		if spans != nil {
			content = ""
		}
		s, _ := mountTestSurface(t, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{AlignItems: core.AlignStart}, Children: []core.Node{
				core.Text{TestID: "text", Content: content, Spans: spans, Style: core.Style{Width: core.Pt(60), FontSize: 14, LineBreak: core.LineBreakAnywhere}},
			}}
		})
		for _, v := range s.views {
			if v != nil && v.kind == driver.KindText && v.layout != nil {
				return s, v
			}
		}
		t.Fatal("the text was not drawn")
		return nil, nil
	}
	for name, spans := range map[string][]core.Span{"plain": nil, "span": {{Content: text, OnPress: func(core.PressEvent) {}}}} {
		s, v := mountedAs(spans)
		if got := v.inner.Get("textContent").String(); got != text {
			t.Errorf("%s: the element holds %q", name, got)
		}
		lines := v.layout.TextLines()
		if len(lines) < 3 {
			t.Fatalf("%s: %d lines", name, len(lines))
		}
		if h, want := v.inner.Get("scrollHeight").Float(), float64(v.layout.width); h <= 0 || v.inner.Get("scrollWidth").Float() > want+1 {
			t.Errorf("%s: %v wide in %v", name, v.inner.Get("scrollWidth"), want)
		}
		if spans == nil {
			continue
		}
		r := v.inner.Call("getBoundingClientRect")
		for _, line := range lines {
			x := r.Get("left").Float() + float64(line.Bounds.Origin.X) + 2
			y := r.Get("top").Float() + float64(line.Bounds.Origin.Y+line.Bounds.Size.Height/2)
			if got := s.textIndexAt(v, s.doc.Call("elementFromPoint", x, y), x, y); got != line.Start {
				t.Errorf("%s: a press on the line at %d is at %d", name, line.Start, got)
			}
		}
	}
}
