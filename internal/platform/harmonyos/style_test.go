//go:build js && wasm

package harmonyos

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/webstyle"
)

// TestStyleSendsClip checks that a view whose only style is clipping, as a plain Overflow: Hidden container is, still writes its style operation, with the clip where Index.ets reads it: o[7] hidden, o[8] clip, then the transform.
func TestStyleSendsClip(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{}}
	m.style(3, &driver.ViewStyle{Clip: true})
	var got [][]any
	if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("a clip-only style wrote %d operations, want 1: %v", len(got), got)
	}
	o := got[0]
	if len(o) != 16 || o[0] != "s" {
		t.Fatalf("style operation %v, want s with 14 arguments", o)
	}
	if o[7] != false || o[8] != true {
		t.Fatalf("hidden %v and clip %v, want false and true", o[7], o[8])
	}
	if o[11] != float64(1) || o[12] != float64(1) {
		t.Fatalf("scale %v, %v after the clip, want 1, 1", o[11], o[12])
	}
}

// styleOps decodes the style operations m wrote and clears them.
func styleOps(t *testing.T, m *mounter) [][]any {
	t.Helper()
	var got [][]any
	if err := json.Unmarshal(m.o.bytes(), &got); err != nil {
		t.Fatal(err)
	}
	m.o.reset()
	var out [][]any
	for _, o := range got {
		if o[0] == "s" {
			out = append(out, o)
		}
	}
	return out
}

// TestStyleSendsClipPathAndBlur checks that the style operation carries the
// widest blur filter at o[14], then the clip path's rectangle at the view's
// size and its corners, where Index.ets reads them.
func TestStyleSendsClipPathAndBlur(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{}}
	m.views[3] = &view{id: 3, frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 40}}}
	st := driver.DefaultViewStyle
	st.Effects = &driver.Effects{
		Filters:  []driver.Filter{{Kind: driver.FilterBlur, Amount: 3}, {Kind: driver.FilterGrayscale, Amount: 1}},
		ClipPath: &driver.ClipPath{Insets: driver.Edges{Top: 4}, Fractions: driver.Edges{Left: .1}, Radii: driver.Corners{TopLeft: 6, BottomRight: 2}},
	}
	m.style(3, &st)
	ops := styleOps(t, m)
	if len(ops) != 1 {
		t.Fatalf("style operations %v, want 1", ops)
	}
	got, _ := json.Marshal(ops[0][14:])
	if want := `[3,true,10,4,90,36,6,0,2,0]`; string(got) != want {
		t.Fatalf("blur and clip path %s, want %s", got, want)
	}
}

// TestStyleTransitionMovesBlurAndClipPath checks that a style with a
// transition moves a lone blur's radius and a clip path's edges frame by
// frame, and changes another filter at once.
func TestStyleTransitionMovesBlurAndClipPath(t *testing.T) {
	var now time.Duration
	m := &mounter{views: map[driver.NodeID]*view{}, clock: func() time.Duration { return now }}
	m.views[3] = &view{id: 3, style: &driver.DefaultViewStyle, frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 40}}}
	from := driver.DefaultViewStyle
	from.Effects = &driver.Effects{ClipPath: &driver.ClipPath{}}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &from})
	to := driver.DefaultViewStyle
	to.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	to.Effects = &driver.Effects{Filters: []driver.Filter{{Kind: driver.FilterBlur, Amount: 8}}, ClipPath: &driver.ClipPath{Insets: driver.All(10)}}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &to})
	if !m.animating() {
		t.Fatal("the transition does not ask for frames")
	}
	m.o.reset()
	now = 500 * time.Millisecond
	m.anim = driver.NewAnimator(func(driver.Event) {})
	m.applyAnimated()
	ops := styleOps(t, m)
	if len(ops) != 1 {
		t.Fatalf("halfway style operations %v, want 1", ops)
	}
	got, _ := json.Marshal(ops[0][14:])
	if want := `[4,true,5,5,90,30,0,0,0,0]`; string(got) != want {
		t.Fatalf("halfway blur and clip path %s, want %s", got, want)
	}
	now = 2 * time.Second
	m.applyAnimated()
	if m.animating() {
		t.Fatal("the transition still runs after its end")
	}
	m.o.reset()

	gray := to
	gray.Effects = &driver.Effects{Filters: []driver.Filter{{Kind: driver.FilterGrayscale, Amount: 1}}, ClipPath: to.Effects.ClipPath}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &gray})
	if m.animating() {
		t.Fatal("a change to another filter transitions")
	}
	if ops := styleOps(t, m); len(ops) != 1 || ops[0][14] != float64(0) {
		t.Fatalf("style operations after a change to grayscale %v, want no blur at once", ops)
	}
}

// TestStyleSendsPerCornerRadiiAndPerSideBorders checks that (*mounter).style
// serializes distinct per-corner radii and per-side border widths/colors on
// regular views and text inputs, keeps uniform styles compact, and resets
// cleanly back to uniform/zero values.
func TestStyleSendsPerCornerRadiiAndPerSideBorders(t *testing.T) {
	m := &mounter{views: map[driver.NodeID]*view{
		3: {id: 3, kind: driver.KindView},
		4: {id: 4, kind: driver.KindInput},
	}}
	red := driver.RGB(0xff0000)
	green := driver.RGB(0x00ff00)
	blue := driver.RGB(0x0000ff)
	yellow := driver.RGB(0xffff00)
	clear := webstyle.Color(0)

	// Top-rounded clipped sheet with bottom-only border.
	sheet := driver.DefaultViewStyle
	sheet.Clip = true
	sheet.Corners = driver.Corners{TopLeft: 16, TopRight: 16}
	sheet.Borders = driver.Edges{Bottom: 1}
	sheet.BorderColors = driver.EdgeColors{Bottom: blue}
	m.style(3, &sheet)

	ops := styleOps(t, m)
	if len(ops) != 1 {
		t.Fatalf("sheet style ops = %v, want 1", ops)
	}
	got, _ := json.Marshal(ops[0][3:9])
	want := `[[16,16,0,0],[0,0,1,0],["` + clear + `","` + clear + `","` + webstyle.Color(blue) + `","` + clear + `"],1,false,true]`
	if string(got) != want {
		t.Fatalf("sheet style = %s, want %s", got, want)
	}

	// Text field with four distinct corner radii, widths and colors.
	field := driver.DefaultViewStyle
	field.Corners = driver.Corners{TopLeft: 2, TopRight: 6, BottomRight: 10, BottomLeft: 14}
	field.Borders = driver.Edges{Top: 1, Right: 2, Bottom: 3, Left: 4}
	field.BorderColors = driver.EdgeColors{Top: red, Right: green, Bottom: blue, Left: yellow}
	m.style(4, &field)

	ops = styleOps(t, m)
	if len(ops) != 1 {
		t.Fatalf("field style ops = %v, want 1", ops)
	}
	got, _ = json.Marshal(ops[0][3:6])
	want = `[[2,6,10,14],[1,2,3,4],["` + webstyle.Color(red) + `","` + webstyle.Color(green) + `","` + webstyle.Color(blue) + `","` + webstyle.Color(yellow) + `"]]`
	if string(got) != want {
		t.Fatalf("field style = %s, want %s", got, want)
	}

	// Reset both views back to uniform/zero: compact scalars.
	reset := driver.DefaultViewStyle
	m.style(3, &reset)
	m.style(4, &reset)
	ops = styleOps(t, m)
	if len(ops) != 2 {
		t.Fatalf("reset style ops = %v, want 2", ops)
	}
	for i, o := range ops {
		got, _ = json.Marshal(o[3:6])
		if wantReset := `[0,0,"` + clear + `"]`; string(got) != wantReset {
			t.Errorf("reset op %d = %s, want %s", i, got, wantReset)
		}
	}
}

// TestStyleTransitionMovesPerCornerRadiiAndPerSideBorders checks that style
// transitions interpolate per-corner radii and per-side border colors, and that
// resetting back to uniform collapses to scalars.
func TestStyleTransitionMovesPerCornerRadiiAndPerSideBorders(t *testing.T) {
	var now time.Duration
	m := &mounter{views: map[driver.NodeID]*view{}, clock: func() time.Duration { return now }}
	m.views[3] = &view{id: 3, style: &driver.DefaultViewStyle, frame: driver.Bounds{Size: driver.Size{Width: 100, Height: 40}}}

	from := driver.DefaultViewStyle
	from.Corners = driver.Corners{TopLeft: 20, TopRight: 20}
	from.Borders = driver.Edges{Bottom: 2}
	from.BorderColors = driver.EdgeColors{Bottom: driver.RGB(0xff0000)}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &from})

	to := driver.DefaultViewStyle
	to.Transition = driver.Transition{Duration: time.Second, Easing: driver.Linear}
	to.Corners = driver.Corners{TopLeft: 4, TopRight: 12, BottomRight: 8, BottomLeft: 0}
	to.Borders = driver.Edges{Bottom: 2}
	to.BorderColors = driver.EdgeColors{Bottom: driver.RGB(0x0000ff)}
	m.item(&driver.MountBatch{}, &driver.MountItem{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &to})
	if !m.animating() {
		t.Fatal("per-corner/per-side transition did not request frames")
	}
	m.o.reset()

	now = 500 * time.Millisecond
	m.anim = driver.NewAnimator(func(driver.Event) {})
	m.applyAnimated()
	ops := styleOps(t, m)
	if len(ops) != 1 {
		t.Fatalf("halfway ops = %v, want 1", ops)
	}
	gotRadii, _ := json.Marshal(ops[0][3])
	if wantRadii := `[12,16,4,0]`; string(gotRadii) != wantRadii {
		t.Fatalf("halfway corners = %s, want %s", gotRadii, wantRadii)
	}
	gotWidths, _ := json.Marshal(ops[0][4])
	if wantWidths := `[0,0,2,0]`; string(gotWidths) != wantWidths {
		t.Fatalf("halfway border widths = %s, want %s", gotWidths, wantWidths)
	}
	gotColors, _ := json.Marshal(ops[0][5])
	clear := webstyle.Color(0)
	mid := webstyle.Color(driver.RGB(0x800080))
	wantColors := `["` + clear + `","` + clear + `","` + mid + `","` + clear + `"]`
	if string(gotColors) != wantColors {
		t.Fatalf("halfway border colors = %s, want %s", gotColors, wantColors)
	}
}
