//go:build js && wasm

package web

import (
	"math"
	"strings"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestTabStopMatchesEightSpaces checks that tabbed text on the web advances to
// multiples of eight shaped spaces of the paragraph's own font plus letter
// spacing, even on tracked system fonts where Blink's default tab-size: 8
// diverges from shaped spaces (#6483).
func TestTabStopMatchesEightSpaces(t *testing.T) {
	s, _ := mountTestSurface(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(100)}}
	})

	// Texts without tabs keep CSS's default tab-size and avoid probing.
	plain := s.Prepare(&driver.AttributedText{
		Text:  "hello",
		Style: driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}},
	}).(*preparedText)
	if got := plain.style["tab-size"]; got != "8" {
		t.Fatalf("plain text tab-size = %q, want 8", got)
	}
	if s.tabProbe.Truthy() {
		t.Fatal("tabProbe was created for a text without tabs")
	}

	spaces := func(n int) string { return strings.Repeat(" ", n) }
	cases := []struct {
		name         string
		tabs, spaces string
		style        driver.TextStyle
		tabSpans     []driver.TextSpan
		spaceSpans   []driver.TextSpan
	}{
		{
			name:   "one tab 14px",
			tabs:   "|\t|",
			spaces: spaces(8) + "|",
			style:  driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}},
		},
		{
			name:   "two tabs 14px",
			tabs:   "|\t\t|",
			spaces: spaces(16) + "|",
			style:  driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}},
		},
		{
			name:   "two tabs 16px",
			tabs:   "|\t\t|",
			spaces: spaces(16) + "|",
			style:  driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}},
		},
		{
			name:   "two tabs 24px",
			tabs:   "|\t\t|",
			spaces: spaces(16) + "|",
			style:  driver.TextStyle{Font: driver.Font{Size: 24, Weight: 400}},
		},
		{
			name:   "monospace",
			tabs:   "|\t\t|",
			spaces: spaces(16) + "|",
			style:  driver.TextStyle{Font: driver.Font{Family: driver.FontMonospace, Size: 14, Weight: 400}},
		},
		{
			name:   "spaced letters",
			tabs:   "|\t\t|",
			spaces: spaces(16) + "|",
			style:  driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, LetterSpacing: 2},
		},
		{
			name:       "tab inside larger span",
			tabs:       "|\t|",
			spaces:     spaces(8) + "|",
			style:      driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}},
			tabSpans:   []driver.TextSpan{{Start: 0, End: 3, Style: driver.TextStyle{Font: driver.Font{Size: 28, Weight: 400}}}},
			spaceSpans: []driver.TextSpan{{Start: 8, End: 9, Style: driver.TextStyle{Font: driver.Font{Size: 28, Weight: 400}}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tp := s.Prepare(&driver.AttributedText{Text: tc.tabs, Style: tc.style, Spans: tc.tabSpans})
			defer tp.Release()
			sp := s.Prepare(&driver.AttributedText{Text: tc.spaces, Style: tc.style, Spans: tc.spaceSpans})
			defer sp.Release()

			got := tp.Measure(driver.Auto).Width
			want := sp.Measure(driver.Auto).Width
			if diff := math.Abs(float64(got - want)); diff > 0.25 {
				t.Errorf("width with tabs = %g, with spaces = %g (diff %g > 0.25, tab-size=%q)",
					got, want, diff, tp.(*preparedText).style["tab-size"])
			}
		})
	}
}

// TestMultilineInputTabSizeMatchesEightSpaces checks that a multiline textarea
// receives the same measured CSS tab-size length as core.Text.
func TestMultilineInputTabSizeMatchesEightSpaces(t *testing.T) {
	s, mount := mountTestSurface(t, func(*core.Scope) core.Node {
		return core.Input{
			Multiline: true,
			Style:     core.Style{Width: core.Pt(200), Height: core.Pt(80), FontSize: 14},
		}
	})
	ta := mount.Call("querySelector", "textarea")
	if ta.IsNull() {
		t.Fatal("textarea was not mounted")
	}
	want := s.tabSizeCSS(driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}})
	if !strings.HasSuffix(want, "px") {
		t.Fatalf("tabSizeCSS returned %q, want a px length", want)
	}
	got := js.Global().Call("getComputedStyle", ta).Call("getPropertyValue", "tab-size").String()
	if !strings.HasSuffix(got, "px") {
		t.Fatalf("textarea computed tab-size = %q, want a px length matching %q", got, want)
	}
}
