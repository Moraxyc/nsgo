package android

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWriteTextPrepareWritingMode(t *testing.T) {
	horiz := driver.AttributedText{
		Text:  "月華渡口",
		Style: driver.TextStyle{Font: driver.Font{Size: 20}},
	}
	vert := horiz
	vert.Style.WritingMode = driver.WritingModeVerticalRL

	var wh, wv writer
	writeTextPrepare(&wh, &horiz, 7)
	writeTextPrepare(&wv, &vert, 7)

	// Vertical text appends indent (4 bytes), lineBreak (1 byte), writingMode (1 byte)
	// before the trailing surface ID (4 bytes).
	if len(wv.buf) != len(wh.buf)+6 {
		t.Fatalf("len(vert) = %d, len(horiz) = %d, want +6 bytes", len(wv.buf), len(wh.buf))
	}
	// Prefix before trailing surface ID must match.
	prefixLen := len(wh.buf) - 4
	if !bytes.Equal(wh.buf[:prefixLen], wv.buf[:prefixLen]) {
		t.Fatalf("vertical prepare prefix differs from horizontal")
	}
	tail := reader{buf: wv.buf[prefixLen:]}
	if ind := tail.points(); ind != 0 {
		t.Fatalf("indent = %v, want 0", ind)
	}
	if lb := tail.byte(); lb != 0 {
		t.Fatalf("lineBreak = %d, want 0", lb)
	}
	if wm := tail.byte(); wm != byte(driver.WritingModeVerticalRL) {
		t.Fatalf("writingMode = %d, want %d", wm, driver.WritingModeVerticalRL)
	}
	if surf := tail.u32(); surf != 7 {
		t.Fatalf("surface = %d, want 7", surf)
	}
}

func TestVerticalTextOnJVM(t *testing.T) {
	style := driver.TextStyle{
		Font:        driver.Font{Size: 20},
		LineHeight:  28,
		WritingMode: driver.WritingModeVerticalRL,
	}
	cases := []struct {
		name          string
		text          driver.AttributedText
		measureHeight driver.Points
		layoutHeight  driver.Points
	}{
		{
			name:          "unconstrained",
			text:          driver.AttributedText{Text: "月華渡口", Style: style},
			measureHeight: driver.Points(math.NaN()),
			layoutHeight:  200,
		},
		{
			name:          "wrapped",
			text:          driver.AttributedText{Text: "月華渡口", Style: style},
			measureHeight: 48,
			layoutHeight:  48,
		},
		{
			name:          "maxlines",
			text:          driver.AttributedText{Text: "月華渡口", Style: style, MaxLines: 1, Ellipsize: driver.EllipsizeTail},
			measureHeight: 48,
			layoutHeight:  48,
		},
	}

	var input writer
	input.u32(uint32(len(cases)))
	for _, tc := range cases {
		input.points(tc.measureHeight)
		input.points(tc.layoutHeight)
		writeTextPrepare(&input, &tc.text, 0)
	}

	out := runJavaAlgorithm(t, "hiddenspan", "VerticalTextCheck", input.buf,
		"Text", "VerticalText", "LineBoxes", "LineWrap", "TextNode", "Protocol", "FontFallback", "RasterScale", "TextCopy")
	r := reader{buf: out}

	// 1. Unconstrained: 1 column wide (28), 4 glyphs tall (80).
	w1, h1 := r.points(), r.points()
	cols1 := int(r.u32())
	_ = r.u32()
	_ = r.u32()
	ops1 := make([]string, int(r.u32()))
	for i := range ops1 {
		ops1[i] = r.str()
	}
	if w1 != 28 || h1 != 80 || cols1 != 1 {
		t.Fatalf("unconstrained = (%v,%v) cols=%d, want (28,80) cols=1", w1, h1, cols1)
	}

	// 2. Wrapped at height 48: 2 columns wide (56), 2 glyphs tall (40), right-to-left.
	w2, h2 := r.points(), r.points()
	cols2 := int(r.u32())
	rightIdx := int(r.u32())
	leftIdx := int(r.u32())
	ops2 := make([]string, int(r.u32()))
	for i := range ops2 {
		ops2[i] = r.str()
	}
	if w2 != 56 || h2 != 40 || cols2 != 2 {
		t.Fatalf("wrapped = (%v,%v) cols=%d, want (56,40) cols=2", w2, h2, cols2)
	}
	if rightIdx >= leftIdx {
		t.Fatalf("expected right column hit index (%d) < left column hit index (%d)", rightIdx, leftIdx)
	}

	// 3. MaxLines=1 with tail ellipsis: clamped to 1 column (28) and draws "…".
	w3, h3 := r.points(), r.points()
	cols3 := int(r.u32())
	_ = r.u32()
	_ = r.u32()
	ops3 := make([]string, int(r.u32()))
	for i := range ops3 {
		ops3[i] = r.str()
	}
	if w3 != 28 || h3 > 48 || cols3 != 1 {
		t.Fatalf("maxlines = (%v,%v) cols=%d, want (28,<=48) cols=1", w3, h3, cols3)
	}
	joined := strings.Join(ops3, ";")
	if !strings.Contains(joined, "…") {
		t.Fatalf("expected tail ellipsis in draw ops, got %v", ops3)
	}
	if len(r.buf) != 0 {
		t.Fatalf("%d unread bytes in VerticalTextCheck output", len(r.buf))
	}
}
