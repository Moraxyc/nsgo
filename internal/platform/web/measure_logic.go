package web

import (
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// tabStopCSS returns the CSS tab-size value for eight spaces whose unspaced
// advance is eightSpaces, with per-character letterSpacing applied. It falls
// back to CSS's default "8" when eightSpaces is not positive (for example when
// DOM layout metrics are unavailable).
func tabStopCSS(eightSpaces, letterSpacing driver.Points) string {
	if !(eightSpaces > 0) {
		return "8"
	}
	stop := eightSpaces + 8*letterSpacing
	if stop < 0 {
		stop = 0
	}
	return webstyle.Px(stop)
}

// parseCSSLineHeight parses a computed CSS line-height value (such as "24px")
// into points, returning 0 for "normal" or unparseable values.
func parseCSSLineHeight(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "normal" {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64)
	if err != nil || !(v > 0) {
		return 0
	}
	return v
}

// lineMetrics converts an inline glyph box (y0, glyphH) and font metrics
// (fontAscent, fontDescent) into the CSS line box's top, height, ascender, and
// descender when computed CSS line-height is lineH (0 for "normal").
//
// As on Linux, Windows, and core's approximate engine, Ascender is measured
// from the line box's top to the baseline (half-leading included), so
// y + ascender is the baseline the line's glyphs sit on and
// ascender + descender equals the line's height.
func lineMetrics(y0, glyphH, lineH, fontAscent, fontDescent float64) (y, height, ascender, descender float64) {
	if lineH <= 0 {
		lineH = glyphH
	}
	fontH := fontAscent + fontDescent
	if fontH <= 0 {
		fontAscent = glyphH
		fontDescent = 0
		fontH = glyphH
	}
	// CSS distributes (lineH - glyphH) as half-leading above and below the
	// inline content box, so the line box starts half-leading above y0.
	halfBox := (lineH - glyphH) / 2
	y = y0 - halfBox
	height = lineH
	// Half-leading above the font's ascent places the baseline at y + ascender.
	ascender = fontAscent + (lineH-fontH)/2
	descender = math.Max(lineH-ascender, 0)
	return y, height, ascender, descender
}
