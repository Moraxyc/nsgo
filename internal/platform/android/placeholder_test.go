package android

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPlaceholderVerticalAlignJava(t *testing.T) {
	base := driver.TextStyle{Font: driver.Font{Size: 16, Weight: 400}}
	att := string(driver.AttachmentRune)

	cases := []struct {
		name          string
		fontAscent    float32 // negative in Android FontMetrics
		fontDescent   float32 // positive in Android FontMetrics
		xHeight       int32
		width, height driver.Points
		align         driver.VerticalAlign
		descent       driver.Points
		wantWidth     int32
		wantAscent    int32
		wantFMAscent  int32
		wantFMDescent int32
	}{
		{
			name:          "baseline with descent",
			fontAscent:    -15,
			fontDescent:   5,
			xHeight:       8,
			width:         10,
			height:        20,
			align:         driver.VerticalAlignBaseline,
			descent:       6,
			wantWidth:     10,
			wantAscent:    14,
			wantFMAscent:  -15,
			wantFMDescent: 6,
		},
		{
			name:          "text-top",
			fontAscent:    -15,
			fontDescent:   5,
			xHeight:       8,
			width:         10,
			height:        20,
			align:         driver.VerticalAlignTextTop,
			descent:       6,
			wantWidth:     10,
			wantAscent:    15,
			wantFMAscent:  -15,
			wantFMDescent: 5,
		},
		{
			name:          "text-bottom",
			fontAscent:    -15,
			fontDescent:   5,
			xHeight:       8,
			width:         10,
			height:        20,
			align:         driver.VerticalAlignTextBottom,
			descent:       6,
			wantWidth:     10,
			wantAscent:    15,
			wantFMAscent:  -15,
			wantFMDescent: 5,
		},
		{
			name:          "middle uses x-height",
			fontAscent:    -15,
			fontDescent:   5,
			xHeight:       8,
			width:         10,
			height:        20,
			align:         driver.VerticalAlignMiddle,
			descent:       6,
			wantWidth:     10,
			wantAscent:    14,
			wantFMAscent:  -15,
			wantFMDescent: 6,
		},
		{
			name:          "center uses font ascent-descent box",
			fontAscent:    -15,
			fontDescent:   5,
			xHeight:       8,
			width:         10,
			height:        20,
			align:         driver.VerticalAlignCenter,
			descent:       6,
			wantWidth:     10,
			wantAscent:    15,
			wantFMAscent:  -15,
			wantFMDescent: 5,
		},
		{
			name:          "center rounds half-up on tall chip",
			fontAscent:    -14,
			fontDescent:   4,
			xHeight:       8,
			width:         40,
			height:        21,
			align:         driver.VerticalAlignCenter,
			descent:       0,
			wantWidth:     40,
			wantAscent:    16,
			wantFMAscent:  -16,
			wantFMDescent: 5,
		},
		{
			name:          "center small attachment keeps font strut",
			fontAscent:    -8,
			fontDescent:   2,
			xHeight:       5,
			width:         10,
			height:        4,
			align:         driver.VerticalAlignCenter,
			descent:       0,
			wantWidth:     10,
			wantAscent:    5,
			wantFMAscent:  -8,
			wantFMDescent: 2,
		},
	}

	var input writer
	input.u32(uint32(len(cases)))
	for _, tc := range cases {
		input.float(tc.fontAscent)
		input.float(tc.fontDescent)
		input.u32(uint32(tc.xHeight))
		at := driver.AttributedText{
			Text:  "a" + att + "b",
			Style: base,
			Attachments: []driver.TextAttachment{{
				Offset:  1,
				Size:    driver.Size{Width: tc.width, Height: tc.height},
				Align:   tc.align,
				Descent: tc.descent,
			}},
		}
		writeTextPrepare(&input, &at, 0)
	}

	out := runJavaAlgorithm(t, "hiddenspan", "PlaceholderAlignCheck", input.buf, "Text", "VerticalText", "LineBoxes", "LineWrap", "TextNode", "Protocol", "FontFallback", "RasterScale", "TextCopy")
	r := reader{out}
	for _, tc := range cases {
		gotWidth := int32(r.u32())
		gotAscent := int32(r.u32())
		gotFMAscent := int32(r.u32())
		gotFMDescent := int32(r.u32())
		if gotWidth != tc.wantWidth || gotAscent != tc.wantAscent || gotFMAscent != tc.wantFMAscent || gotFMDescent != tc.wantFMDescent {
			t.Errorf("%s: got width=%d ascent=%d fm=(%d,%d), want width=%d ascent=%d fm=(%d,%d)",
				tc.name, gotWidth, gotAscent, gotFMAscent, gotFMDescent,
				tc.wantWidth, tc.wantAscent, tc.wantFMAscent, tc.wantFMDescent)
		}
	}
	if len(r.buf) != 0 {
		t.Errorf("Java wrote %d unexpected bytes", len(r.buf))
	}
}
