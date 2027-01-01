package core

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// drawnBaselines collects where the texts of batches are drawn: how far each one's first baseline is below its view's top.
type drawnBaselines map[NodeID]Points

func (d drawnBaselines) take(b *driver.MountBatch) {
	for _, it := range b.Items {
		if it.Kind == driver.ItemText {
			y, _ := firstLineBaseline(it.Text.Layout)
			d[it.ID] = it.Text.Content.Origin.Y + y
		}
	}
}

// of is how far the first baseline of the text testID is below the window's top.
func (d drawnBaselines) of(h *host, testID string) Points {
	n := h.find(testID)
	y, ok := d[n.id]
	if !ok {
		h.t.Fatalf("text %q was not drawn", testID)
	}
	for ; n != nil; n = n.nativeParent() {
		y += n.frame.Origin.Y
	}
	return y
}

func TestBaselineAlignedTextsShareTheirFirstBaseline(t *testing.T) {
	small := func(s Style) Text {
		s.FontSize = 12
		return Text{TestID: "small", Content: "GB", Style: s}
	}
	for name, item := range map[string]Node{
		"text":                small(Style{}),
		"padded":              small(Style{Padding: Edges{Top: 5, Bottom: 3}}),
		"in a taller box":     small(Style{Height: Pt(40), TextAlignVertical: TextAlignVerticalCenter}),
		"unwrapped":           small(Style{WhiteSpace: WhiteSpaceNoWrap, Width: Pt(4)}),
		"in a column":         View{Children: []Node{small(Style{}), Text{Content: "more"}}},
		"in a row in a block": View{Style: Style{Display: DisplayBlock}, Children: []Node{View{Style: Style{Direction: Row}, Children: []Node{small(Style{})}}}},
		"wrapped":             View{Style: Style{Width: Pt(40)}, Children: []Node{Text{TestID: "small", Content: "of many gigabytes", Style: Style{FontSize: 12}}}},
		"fitted":              Text{TestID: "small", Content: "of many gigabytes", AdjustsFontSizeToFit: true, MaxLines: 1, Style: Style{FontSize: 24, Width: Pt(120)}},
	} {
		for _, ratio := range []float32{1, 2, 2.625} {
			h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
				cx.Env().ratio.Set(ratio)
				return View{Style: Style{Direction: Row, AlignItems: AlignBaseline, Gap: 4}, Children: []Node{
					Text{TestID: "big", Content: "994", Style: Style{FontSize: 32}}, item,
				}}
			})
			drawn := drawnBaselines{}
			drawn.take(h.commit())
			// Each is drawn within half a pixel of the pixel both are on.
			if a, b := drawn.of(h, "big"), drawn.of(h, "small"); math.Abs(float64(a-b))*float64(ratio) > 1.01 {
				t.Errorf("%s at %v: first baselines at %v and %v", name, ratio, a, b)
			}
		}
	}
}

func TestABaselineRowFollowsATextsNewSize(t *testing.T) {
	var size *Signal[Points]
	h := newHost(t, Size{Width: 400, Height: 200}, func(cx *Scope) Node {
		size = NewSignal(cx, Points(32))
		return View{Style: Style{Direction: Row, AlignItems: AlignBaseline}, Children: []Node{
			Text{TestID: "big", Content: "994", StyleFunc: func() Style { return Style{FontSize: size.Get()} }},
			Text{TestID: "small", Content: "GB", Style: Style{FontSize: 12}},
		}}
	})
	drawn := drawnBaselines{}
	drawn.take(h.commit())
	for _, s := range []Points{60, 8, 32} {
		size.Set(s)
		drawn.take(h.commit())
		if a, b := drawn.of(h, "big"), drawn.of(h, "small"); math.Abs(float64(a-b)) > 1.01 {
			t.Errorf("at size %v: first baselines at %v and %v", s, a, b)
		}
	}
}
