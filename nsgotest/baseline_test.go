package nsgotest_test

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestBaselineRowsInThePlatformsFonts aligns texts by the first baselines the platform's own text engine lays them out on: two sizes of a font, and Chinese, which falls back to a font of other metrics than the Latin one asked for.
func TestBaselineRowsInThePlatformsFonts(t *testing.T) {
	engine := nsgotest.PlatformTextEngine()
	if engine == nil {
		t.Skip("no windowless platform TextEngine on this target")
	}
	for name, texts := range map[string][2]core.Text{
		"two sizes":       {{Content: "994.7", Style: core.Style{FontSize: 40}}, {Content: "GB", Style: core.Style{FontSize: 12}}},
		"a fallback font": {{Content: "Macintosh HD", Style: core.Style{FontFamily: "Helvetica", FontSize: 12}}, {Content: "共 994.7 GB", Style: core.Style{FontFamily: "Helvetica", FontSize: 12}}},
		"a wrapped text":  {{Content: "994.7", Style: core.Style{FontSize: 40}}, {Content: "可用 of many gigabytes", Style: core.Style{FontSize: 12, Width: core.Pt(60)}}},
	} {
		t.Run(name, func(t *testing.T) {
			var lines [2][]core.TextLine
			app := nsgotest.Start(t, func(*core.Scope) core.Node {
				row := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignBaseline, Gap: 8}}
				for i, text := range texts {
					text.TestID = []string{"first", "second"}[i]
					text.OnTextLayout = func(l []core.TextLine) { lines[i] = l }
					row.Children = append(row.Children, text)
				}
				return row
			}, nsgotest.TextEngine(engine), nsgotest.Size(400, 200))
			app.Settle()
			baseline := func(i int, id string) float64 {
				if len(lines[i]) == 0 {
					t.Fatalf("text %s reports no lines", id)
				}
				l := lines[i][0]
				lead := l.Bounds.Size.Height - l.Ascender - l.Descender
				return float64(app.Find(id).Frame.Origin.Y + l.Bounds.Origin.Y + lead/2 + l.Ascender)
			}
			if a, b := baseline(0, "first"), baseline(1, "second"); math.Abs(a-b) > 1.01 {
				t.Errorf("first baselines at %v and %v", a, b)
			}
		})
	}
}
