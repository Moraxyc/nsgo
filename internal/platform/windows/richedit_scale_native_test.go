//go:build windows

package windows

import (
	"fmt"
	"math"
	"syscall"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	richEditDPI         int32
	richEditDPICallback = syscall.NewCallback(func(_ uintptr, x, y *int32) uintptr {
		*x, *y = richEditDPI, richEditDPI
		return 0
	})
)

// nearlyNone changes no pixel by more than a level, but is not left out as brightness 1 could be.
var nearlyNone = []core.Filter{core.Brightness(0.999)}

// startedAt has the test run as on a system whose primary display has scale, which RichEdit otherwise reads once from Direct2D.
func startedAt(t *testing.T, scale float64) {
	t.Helper()
	override := msftedit.NewProc("SetTextServicesDpiCalculationOverride")
	if override.Find() != nil {
		t.Skip("this RichEdit takes no other DPI than the system's")
	}
	was := systemScale
	set := func(scale float64) {
		richEditDPI = int32(math.Round(96 * scale))
		override.Call(richEditDPICallback, 0)
		override.Call(0, 0)
	}
	set(scale)
	systemScale = func() float64 { return scale }
	t.Cleanup(func() {
		systemScale = was
		set(was())
	})
}

// drawnStartedAt calls fn on the window's thread with the window at each of scales and the views of nodes, each at its origin, as on a system whose primary display has scale started. Each scale is a call of its own, as onMain waits only so long.
func drawnStartedAt(t *testing.T, started float64, scales []float64, nodes []core.Node, fn func(w *window, views []*view)) {
	t.Helper()
	startedAt(t, started)
	hwnd := startApp(t, fmt.Sprintf("nsgo-input-started-%v", started), func(*core.Scope) core.Node {
		var boxes []core.Node
		for _, n := range nodes {
			// All in the window, as what shows nowhere is not drawn.
			boxes = append(boxes, core.View{Style: core.Style{Position: core.Absolute, Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{n}})
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(240)}, Children: boxes}
	}, 320, 240)
	windows[hwnd].engine.Sync()
	var views []*view
	onMain(t, hwnd, func(w *window) {
		w.applyBatches()
		var find func(v *view)
		find = func(v *view) {
			if len(v.children) == len(nodes) {
				views = v.children
				return
			}
			for _, c := range v.children {
				find(c)
			}
		}
		for _, v := range w.views {
			if v != nil && v.parent == nil && views == nil {
				find(v)
			}
		}
		if len(views) != len(nodes) {
			t.Fatalf("%d of %d inputs are mounted", len(views), len(nodes))
		}
		for _, v := range views {
			if in := fieldIn(v); in == nil || in.ensureRichEdit() == nil {
				t.Fatal("an input has no RichEdit")
			}
		}
	})
	for _, scale := range scales {
		onMain(t, hwnd, func(w *window) {
			was := w.scale
			w.scale = scale
			w.rescaleEditors()
			fn(w, views)
			w.scale = was
			w.rescaleEditors()
		})
	}
}

// fieldIn returns the first input in v.
func fieldIn(v *view) *textInput {
	if v.field != nil {
		return v.field
	}
	for _, c := range v.children {
		if in := fieldIn(c); in != nil {
			return in
		}
	}
	return nil
}

// inkOf returns how dark what draw draws is, and the box of its pixels.
func inkOf(t *testing.T, w *window, draw func(p *painter)) (ink int, box rect) {
	t.Helper()
	width := int32(320 * w.scale)
	box = rect{Left: math.MaxInt32, Top: math.MaxInt32}
	pix := drawnPicture(t, w, draw)
	for i := 0; i+3 < len(pix); i += 4 {
		dark := 3*255 - int(pix[i]) - int(pix[i+1]) - int(pix[i+2])
		ink += dark
		if dark > 3*40 {
			x, y := int32(i/4)%width, int32(i/4)/width
			box = rect{min(box.Left, x), min(box.Top, y), max(box.Right, x+1), max(box.Bottom, y+1)}
		}
	}
	return ink, box
}

// TestInputKeepsItsDescendersBesideAnotherScale checks that an input in a window at another scale than the primary display's shows its glyphs whole and its caret as tall as beside one of its own scale: at 100% beside 200% the bottom of a g was missing (#7025).
func TestInputKeepsItsDescendersBesideAnotherScale(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	const latin, arabic = "gypqj", "يجحغ"
	kinds := []struct {
		name  string
		input core.Input
	}{
		{"single line", core.Input{DefaultValue: latin}},
		{"multiline", core.Input{DefaultValue: latin, Multiline: true}},
		{"right to left", core.Input{DefaultValue: arabic}},
		{"placeholder", core.Input{Placeholder: latin}},
		{"masked", core.Input{DefaultValue: latin, Masked: true}},
	}
	type drawn struct {
		ink   int
		caret float64
	}
	scales := []float64{1, 1.25, 1.5, 2}
	got := map[string]drawn{}
	key := func(started, scale float64, what string) string { return fmt.Sprint(started, scale, what) }
	var whats []string
	var inputs []core.Node
	for _, font := range []string{"Segoe UI", "Microsoft YaHei UI"} {
		for _, size := range []core.Points{12, 13, 14} {
			for _, k := range kinds {
				in := k.input
				in.Style = core.Style{FontFamily: font, FontSize: size, Width: core.Pt(120), Height: core.Pt(28)}
				inputs = append(inputs, in, core.View{Style: core.Style{Filters: nearlyNone}, Children: []core.Node{in}})
				what := fmt.Sprintf("%s in %s at %v points", k.name, font, size)
				whats = append(whats, what, what+" in a filter")
			}
		}
	}
	for _, started := range scales {
		t.Run(fmt.Sprintf("started at %v", started), func(t *testing.T) {
			drawnStartedAt(t, started, scales, inputs, func(w *window, views []*view) {
				for i, v := range views {
					d := drawn{ink: math.MaxInt}
					// A line's rounding changes with where it starts.
					for _, y := range []core.Points{10, 10.2, 10.4, 10.6, 10.8} {
						ink, _ := inkOf(t, w, func(p *painter) { p.draw(v, identity, 10, y) })
						d.ink = min(d.ink, ink)
					}
					in := fieldIn(v)
					w.focusField(in, false)
					if d.caret = float64(in.re.caret.h) / w.scale; d.caret <= 0 {
						t.Errorf("%s has no caret", whats[i])
					}
					w.focusField(nil, false)
					got[key(started, w.scale, whats[i])] = d
				}
			})
		})
	}
	for _, started := range scales {
		for _, scale := range scales {
			for _, what := range whats {
				d, ok := got[key(started, scale, what)]
				want := got[key(scale, scale, what)]
				if !ok || want.ink == 0 {
					continue
				}
				if part := float64(d.ink) / float64(want.ink); part < 0.96 {
					t.Errorf("%s at %v beside %v shows %.0f%% of its glyphs", what, scale, started, 100*part)
				}
				if math.Round(math.Abs(d.caret-want.caret)*scale) > 1 {
					t.Errorf("%s at %v beside %v has a caret %v points tall, want %v", what, scale, started, d.caret, want.caret)
				}
			}
		}
	}
	if len(got) == 0 {
		t.Skip("no RichEdit takes another DPI than the system's")
	}
}

// TestInputKeepsItsSizeInEffectsBesideAnotherScale checks that an input in a window at another scale than the primary display's is as large, and as whole, as beside one of its own scale where its view is recorded for a filter, a blend mode or a shadow, transformed, or cut by a clip.
func TestInputKeepsItsSizeInEffectsBesideAnotherScale(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	if !richEditAvailable() {
		t.Skip("msftedit.dll windowless RichEdit unavailable on this architecture")
	}
	whats := []string{"plain", "filter", "blend mode", "filter in a blend mode", "shadow", "scaled", "turned", "turned in a filter", "cut below", "cut above in a filter"}
	in := func(style core.Style) core.Node {
		style.Width, style.Height = core.Pt(120), core.Pt(28)
		return core.View{Style: style, Children: []core.Node{
			core.Input{DefaultValue: "gypqj", Style: core.Style{FontFamily: "Segoe UI", FontSize: 13, Width: core.Pt(120), Height: core.Pt(28)}},
		}}
	}
	within := func(style core.Style, n core.Node) core.Node {
		return core.View{Style: style, Children: []core.Node{n}}
	}
	turned := core.Transform{Rotate: 20}
	nodes := []core.Node{
		in(core.Style{}),
		in(core.Style{Filters: nearlyNone}),
		in(core.Style{BlendMode: core.BlendMultiply}),
		within(core.Style{BlendMode: core.BlendMultiply}, in(core.Style{Filters: nearlyNone})),
		in(core.Style{ShadowColor: driver.RGBA(0, 1), ShadowOffset: driver.Point{Y: 30}}),
		in(core.Style{Transform: core.Transform{Scale: 1.5}}),
		in(core.Style{Transform: turned}),
		within(core.Style{Filters: nearlyNone}, in(core.Style{Transform: turned})),
		within(core.Style{Overflow: core.Hidden, Height: core.Pt(18)}, in(core.Style{})),
		within(core.Style{Filters: nearlyNone}, within(core.Style{Overflow: core.Hidden, Height: core.Pt(12)}, in(core.Style{Margin: core.Edges{Top: -12}}))),
	}
	type drawn struct {
		ink int
		box rect
	}
	draw := func(t *testing.T, started float64) (got map[float64][]drawn) {
		got = map[float64][]drawn{}
		drawnStartedAt(t, started, []float64{1, 2}, nodes, func(w *window, views []*view) {
			for _, v := range views {
				ink, box := inkOf(t, w, func(p *painter) { p.draw(v, identity, 30, 40) })
				got[w.scale] = append(got[w.scale], drawn{ink, box})
			}
		})
		return got
	}
	var at [3]map[float64][]drawn
	for _, started := range []int{1, 2} {
		t.Run(fmt.Sprintf("started at %v", started), func(t *testing.T) { at[started] = draw(t, float64(started)) })
	}
	if at[1] == nil || at[2] == nil {
		return
	}
	near := func(a, b int32) bool { return a-b <= 1 && b-a <= 1 }
	for i, what := range whats {
		for _, scale := range []int{1, 2} {
			got, want := at[3-scale][float64(scale)][i], at[scale][float64(scale)][i]
			t.Logf("%s at %v beside %v: %+v, beside its own %+v", what, scale, 3-scale, got, want)
			if want.ink == 0 {
				t.Errorf("%s at %v draws nothing", what, scale)
			}
			g, b := got.box, want.box
			if !near(g.Left, b.Left) || !near(g.Top, b.Top) || !near(g.Right, b.Right) || !near(g.Bottom, b.Bottom) {
				t.Errorf("%s at %v beside %v is in %+v, want %+v", what, scale, 3-scale, g, b)
			}
			if part := float64(got.ink) / float64(want.ink); part < 0.95 || part > 1.05 {
				t.Errorf("%s at %v beside %v has %.0f%% of its ink", what, scale, 3-scale, 100*part)
			}
		}
	}
}
