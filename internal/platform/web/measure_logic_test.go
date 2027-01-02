package web

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestTabStopCSS(t *testing.T) {
	tests := []struct {
		name          string
		eightSpaces   driver.Points
		letterSpacing driver.Points
		want          string
	}{
		{"unavailable zero", 0, 0, "8"},
		{"unavailable negative", -1, 0, "8"},
		{"unavailable NaN", driver.Points(math.NaN()), 0, "8"},
		{"plain", 30.296875, 0, "30.296875px"},
		{"positive letter spacing", 30.296875, 2, "46.296875px"},
		{"negative letter spacing", 30.296875, -1, "22.296875px"},
		{"clamped at zero", 30.296875, -5, "0px"},
	}
	for _, tc := range tests {
		if got := tabStopCSS(tc.eightSpaces, tc.letterSpacing); got != tc.want {
			t.Errorf("%s: tabStopCSS(%v, %v) = %q, want %q", tc.name, tc.eightSpaces, tc.letterSpacing, got, tc.want)
		}
	}
}

func TestLineMetricsIncludesHalfLeading(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	// Natural line height (12 + 4 = 16): no extra leading.
	y, h, asc, desc := lineMetrics(0, 16, 0, 12, 4)
	if !near(y, 0) || !near(h, 16) || !near(asc, 12) || !near(desc, 4) {
		t.Fatalf("natural = (%v, %v, %v, %v), want (0, 16, 12, 4)", y, h, asc, desc)
	}

	// Explicit line-height 20 on a 12+4 font: +4 leading -> +2 above, +2 below.
	// Inline glyph rect sits at y0=2, height=16; line box starts at y=0, height=20.
	y, h, asc, desc = lineMetrics(2, 16, 20, 12, 4)
	if !near(y, 0) || !near(h, 20) || !near(asc, 14) || !near(desc, 6) {
		t.Fatalf("lineHeight 20 = (%v, %v, %v, %v), want (0, 20, 14, 6)", y, h, asc, desc)
	}
	if !near(y+asc, 14) || !near(asc+desc, h) {
		t.Fatalf("baseline/sum invariant broken: y+asc=%v asc+desc=%v h=%v", y+asc, asc+desc, h)
	}

	// Second line with explicit line-height 20: glyph rect starts at 20 + 2 = 22.
	y2, h2, asc2, desc2 := lineMetrics(22, 16, 20, 12, 4)
	if !near(y2, 20) || !near(h2, 20) || !near(asc2, 14) || !near(desc2, 6) {
		t.Fatalf("second line = (%v, %v, %v, %v), want (20, 20, 14, 6)", y2, h2, asc2, desc2)
	}
	if !near(y2+asc2, h+asc) {
		t.Fatalf("second line baseline = %v, want %v", y2+asc2, h+asc)
	}

	// Odd leading (line-height 21 on 16px font): half-leading 2.5 above/below.
	y3, h3, asc3, desc3 := lineMetrics(2.5, 16, 21, 12, 4)
	if !near(y3, 0) || !near(h3, 21) || !near(asc3, 14.5) || !near(desc3, 6.5) {
		t.Fatalf("lineHeight 21 = (%v, %v, %v, %v), want (0, 21, 14.5, 6.5)", y3, h3, asc3, desc3)
	}
	if !near(asc3+desc3, h3) {
		t.Fatalf("odd leading sum = %v, want %v", asc3+desc3, h3)
	}

	if got := parseCSSLineHeight("normal"); got != 0 {
		t.Fatalf("parseCSSLineHeight(normal) = %v, want 0", got)
	}
	if got := parseCSSLineHeight("24px"); got != 24 {
		t.Fatalf("parseCSSLineHeight(24px) = %v, want 24", got)
	}
}
