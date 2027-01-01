package core

import (
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestInteractionLookVisualOnlyPatches(t *testing.T) {
	restBg := RGB(0xffffff)
	hoverBg := RGB(0xf0f0f0)
	activeBg := RGB(0xd0d0d0)
	hoverBorder := RGB(0x007aff)

	s := NewRoot(RootOptions{})
	tr := NewTree(s, nil)
	var ref Ref
	tr.Mount(func(cx *Scope) Node {
		return View{
			Ref:     &ref,
			OnPress: func(PressEvent) {},
			Style: Style{
				Width:       Pt(100),
				Height:      Pt(40),
				Background:  restBg,
				BorderWidth: 1,
				BorderColor: RGB(0xcccccc),
				Hover: &Style{
					Background:  hoverBg,
					BorderColor: hoverBorder,
				},
				Active: &Style{
					Background: activeBg,
					Opacity:    Alpha(0.85),
				},
			},
		}
	})
	tr.Resize(Size{Width: 300, Height: 200}, Geometry{})
	b := tr.Commit()
	vs := viewStyles(b)[ref.n.id]
	if vs == nil || vs.Interaction == nil {
		t.Fatalf("expected InteractionLook on ViewStyle, got %+v", vs)
	}
	look := vs.Interaction
	if look.Hover == nil || !look.Hover.HasBackground || look.Hover.Background != hoverBg || !look.Hover.HasBorderColor || look.Hover.BorderColor != hoverBorder {
		t.Fatalf("unexpected Hover patch: %+v", look.Hover)
	}
	if look.Active == nil || !look.Active.HasBackground || look.Active.Background != activeBg || !look.Active.HasOpacity || look.Active.Opacity != 0.85 {
		t.Fatalf("unexpected Active patch: %+v", look.Active)
	}
	if look.Rest == nil || look.Rest.Background != restBg || look.Rest.BorderColor != RGB(0xcccccc) || look.Rest.Opacity != 1 {
		t.Fatalf("unexpected Rest patch: %+v", look.Rest)
	}

	// Verify immediate main-thread transitions: rest -> hover -> active -> hover -> rest.
	hovered := look.Apply(*vs, true, false)
	if hovered.Background != hoverBg || hovered.BorderColor != hoverBorder || hovered.Opacity != 1 {
		t.Fatalf("hovered look = %+v", hovered)
	}
	active := look.Apply(*vs, true, true)
	if active.Background != activeBg || active.BorderColor != hoverBorder || active.Opacity != 0.85 {
		t.Fatalf("active look = %+v", active)
	}
	backToRest := look.Apply(active, false, false)
	if backToRest.Background != restBg || backToRest.BorderColor != RGB(0xcccccc) || backToRest.Opacity != 1 {
		t.Fatalf("rest look = %+v", backToRest)
	}

	// Engine receiving EventMouseEnter keeps Rest intact so main-thread leave restores rest immediately.
	tr.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: ref.n.id})
	b2 := tr.Commit()
	vs2 := viewStyles(b2)[ref.n.id]
	if vs2 == nil || vs2.Interaction == nil || vs2.Interaction.Rest.Background != restBg {
		t.Fatalf("expected Rest background %v preserved while hovered, got %+v", restBg, vs2)
	}
	if vs2.Interaction != look {
		t.Fatalf("expected identical InteractionLook pointer reused across hover commit")
	}
}

// The states that rank above hover and press keep what they set; those below give way to the pointer.
func TestInteractionLookKeepsTheOrderOfStates(t *testing.T) {
	hover, active, mark := RGB(0xeeeeee), RGB(0xdddddd), RGB(0x3366ff)
	on := func() bool { return true }
	marked := &Style{Background: mark}
	for _, tc := range []struct {
		name string
		// outranks says whether the state ranks above hover and press.
		outranks bool
		set      func(*View)
	}{
		{"none", false, func(*View) {}},
		{"off", false, func(v *View) { v.Style.AriaSelected = marked }},
		{"Selected", false, func(v *View) { v.Selected, v.Style.Selected = on, marked }},
		{"AriaSelected", true, func(v *View) { v.Selected, v.Style.AriaSelected = on, marked }},
		{"Expanded", true, func(v *View) { v.Expanded, v.Style.Expanded = on, marked }},
		{"AriaBusy", true, func(v *View) { v.Busy, v.Style.AriaBusy = on, marked }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewRoot(RootOptions{})
			defer s.Dispose()
			tr := NewTree(s, nil)
			var ref Ref
			v := View{Ref: &ref, Role: RoleButton, OnPress: func(PressEvent) {}, Style: Style{
				Width: Pt(100), Height: Pt(40), Background: RGB(0xffffff),
				Hover:  &Style{Background: hover, Opacity: Alpha(0.9)},
				Active: &Style{Background: active, Opacity: Alpha(0.8)},
			}}
			tc.set(&v)
			tr.Mount(func(*Scope) Node { return v })
			tr.Resize(Size{Width: 300, Height: 200}, Geometry{})
			vs := viewStyles(tr.Commit())[ref.n.id]
			if vs == nil || vs.Interaction == nil {
				t.Fatalf("no InteractionLook: %+v", vs)
			}
			wantHover, wantActive := hover, active
			if tc.outranks {
				wantHover, wantActive = mark, mark
			}
			if got := vs.Interaction.Apply(*vs, true, false); got.Background != wantHover || got.Opacity != 0.9 {
				t.Errorf("hovered: background %v, opacity %v; want %v, 0.9", got.Background, got.Opacity, wantHover)
			}
			if got := vs.Interaction.Apply(*vs, true, true); got.Background != wantActive || got.Opacity != 0.8 {
				t.Errorf("pressed: background %v, opacity %v; want %v, 0.8", got.Background, got.Opacity, wantActive)
			}
		})
	}
}

func TestInteractionLookSkipsLayoutDisabledAndTransition(t *testing.T) {
	s := NewRoot(RootOptions{})
	tr := NewTree(s, nil)
	var layoutRef, disabledRef, transitionRef Ref
	tr.Mount(func(cx *Scope) Node {
		return Group{
			View{
				Ref: &layoutRef,
				Style: Style{
					Width:      Pt(100),
					Height:     Pt(40),
					Background: RGB(0xffffff),
					Hover: &Style{
						Background: RGB(0xeeeeee),
						Padding:    All(8), // layout change disqualifies local patch
					},
				},
			},
			View{
				Ref:      &disabledRef,
				Disabled: func() bool { return true },
				OnPress:  func(PressEvent) {},
				Style: Style{
					Width:      Pt(100),
					Height:     Pt(40),
					Background: RGB(0xffffff),
					Hover:      &Style{Background: RGB(0xeeeeee)},
				},
			},
			View{
				Ref: &transitionRef,
				Style: Style{
					Width:      Pt(100),
					Height:     Pt(40),
					Background: RGB(0xffffff),
					Transition: Transition{Duration: 150 * time.Millisecond},
					Hover:      &Style{Background: RGB(0xeeeeee)},
				},
			},
		}
	})
	tr.Resize(Size{Width: 300, Height: 200}, Geometry{})
	b := tr.Commit()
	styles := viewStyles(b)
	if vs := styles[layoutRef.n.id]; vs != nil && vs.Interaction != nil {
		t.Fatalf("layout-changing hover must not produce InteractionLook, got %+v", vs.Interaction)
	}
	if vs := styles[disabledRef.n.id]; vs != nil && vs.Interaction != nil {
		t.Fatalf("disabled view must not produce InteractionLook, got %+v", vs.Interaction)
	}
	if vs := styles[transitionRef.n.id]; vs != nil && vs.Interaction != nil {
		t.Fatalf("transitioning view must not produce InteractionLook, got %+v", vs.Interaction)
	}
}

func BenchmarkInteractionLook(b *testing.B) {
	restBg := RGB(0xffffff)
	hoverBg := RGB(0xf3f4f6)
	activeBg := RGB(0xe5e7eb)
	restBorder := RGB(0xd1d5db)
	hoverBorder := RGB(0x2563eb)

	b.Run("SteadyStateViewStyle", func(b *testing.B) {
		var refs [64]Ref
		_ = benchTree(b, Size{Width: 1000, Height: 1200}, func(cx *Scope) Node {
			items := make([]Node, len(refs))
			for i := range items {
				items[i] = View{
					Ref:     &refs[i],
					OnPress: func(PressEvent) {},
					Style: Style{
						Width: Pt(120), Height: Pt(36), CornerRadius: 8, BorderWidth: 1,
						Background: restBg, BorderColor: restBorder,
						Hover:  &Style{Background: hoverBg, BorderColor: hoverBorder},
						Active: &Style{Background: activeBg, Opacity: Alpha(0.9)},
					},
				}
			}
			return View{Children: items}
		})
		var vs driver.ViewStyle
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			for i := range refs {
				vs = driver.ViewStyle{}
				refs[i].n.fillSimpleViewStyle(&vs)
			}
		}
		_ = vs
	})

	b.Run("ColdInteractionLook", func(b *testing.B) {
		var ref Ref
		_ = benchTree(b, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
			return View{
				Ref:     &ref,
				OnPress: func(PressEvent) {},
				Style: Style{
					Width: Pt(120), Height: Pt(36), CornerRadius: 8, BorderWidth: 1,
					Background: restBg, BorderColor: restBorder,
					Hover:  &Style{Background: hoverBg, BorderColor: hoverBorder},
					Active: &Style{Background: activeBg, Opacity: Alpha(0.9)},
				},
			}
		})
		n := ref.n
		var vs driver.ViewStyle
		n.fillSimpleViewStyle(&vs)
		n.sent.viewStyle.Interaction = nil
		var sink *driver.InteractionLook
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = n.interactionLook(vs, nil, true)
		}
		_ = sink
	})

	b.Run("NonVisualHoverReject", func(b *testing.B) {
		var ref Ref
		_ = benchTree(b, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
			return View{
				Ref:     &ref,
				OnPress: func(PressEvent) {},
				Style: Style{
					Width: Pt(120), Height: Pt(36),
					Background: restBg,
					Hover:      &Style{Background: hoverBg, Color: RGB(0x111111)},
				},
			}
		})
		n := ref.n
		var vs driver.ViewStyle
		n.fillSimpleViewStyle(&vs)
		var sink *driver.InteractionLook
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			sink = n.interactionLook(vs, nil, true)
		}
		_ = sink
	})

	b.Run("DiffVisualPatchAndRest", func(b *testing.B) {
		restStyle := Style{
			Width: Pt(120), Height: Pt(36), CornerRadius: 8, BorderWidth: 1,
			Background: restBg, BorderColor: restBorder,
			Hover:  &Style{Background: hoverBg, BorderColor: hoverBorder},
			Active: &Style{Background: activeBg, Opacity: Alpha(0.9), Transform: Transform{Scale: 0.98}},
		}
		size := Size{Width: 120, Height: 36}
		color := RGB(0x111827)
		restVS := restStyle.viewStyle(size, color, false)
		var sink *driver.VisualPatch
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			hp := diffVisualPatch(restStyle, restStyle.Hover, restVS, size, color, false, nil)
			ap := diffVisualPatch(restStyle, restStyle.Active, restVS, size, color, false, nil)
			sink = restPatchFor(restVS, hp, ap)
		}
		_ = sink
	})
}

func refDiffVisualPatch(restStyle Style, stateStyle *Style, restVS driver.ViewStyle, size Size, color Color, rtl bool, pal driver.ColorLookup) *driver.VisualPatch {
	if stateStyle == nil {
		return nil
	}
	visual := Style{
		Background:   stateStyle.Background,
		BorderColor:  stateStyle.BorderColor,
		BorderColors: stateStyle.BorderColors,
		Opacity:      stateStyle.Opacity,
		Transform:    stateStyle.Transform,
		Transforms:   stateStyle.Transforms,
	}
	if !sameStyle(stateStyle, &visual) {
		return nil
	}
	merged := mergeStyles(restStyle, *stateStyle)
	if merged.hasZeroSentinel() {
		merged = merged.unzeroed()
	}
	targetVS := merged.viewStyleWithPalette(size, color, rtl, pal)
	targetVS.Clip = restVS.Clip
	targetVS.Material, targetVS.Elevation = restVS.Material, restVS.Elevation
	targetVS.Hidden = restVS.Hidden
	if targetVS.Effects != nil {
		return nil
	}
	var patch driver.VisualPatch
	changed := false
	if targetVS.Background != restVS.Background {
		patch.Background = targetVS.Background
		patch.HasBackground = true
		changed = true
	}
	if targetVS.BorderColor != restVS.BorderColor {
		patch.BorderColor = targetVS.BorderColor
		patch.HasBorderColor = true
		changed = true
	}
	if targetVS.BorderColors != restVS.BorderColors {
		patch.BorderColors = targetVS.BorderColors
		patch.HasBorderColors = true
		changed = true
	}
	if targetVS.Opacity != restVS.Opacity {
		patch.Opacity = targetVS.Opacity
		patch.HasOpacity = true
		changed = true
	}
	if targetVS.Transform != restVS.Transform {
		patch.Transform = targetVS.Transform
		patch.HasTransform = true
		changed = true
	}
	if !changed || patch.Apply(restVS) != targetVS {
		return nil
	}
	return &patch
}

func TestIsVisualOnlyStyleCoversEveryField(t *testing.T) {
	allowed := map[string]bool{
		"Background":   true,
		"BorderColor":  true,
		"BorderColors": true,
		"Opacity":      true,
		"Transform":    true,
		"Transforms":   true,
	}
	if isVisualOnlyStyle(nil) {
		t.Fatal("isVisualOnlyStyle(nil) = true, want false")
	}
	if !isVisualOnlyStyle(&Style{}) {
		t.Fatal("isVisualOnlyStyle(&Style{}) = false, want true")
	}

	stType := reflect.TypeFor[Style]()
	for i := range stType.NumField() {
		f := stType.Field(i)
		if !f.IsExported() {
			continue
		}
		var s Style
		v := reflect.ValueOf(&s).Elem().Field(i)
		setNonZero(t, v)

		want := allowed[f.Name]
		if got := isVisualOnlyStyle(&s); got != want {
			t.Errorf("isVisualOnlyStyle with %s set = %v, want %v", f.Name, got, want)
		}

		// Also check non-nil empty slices and maps (which sameStyle treats as distinct from nil).
		if v.Kind() == reflect.Slice {
			var empty Style
			reflect.ValueOf(&empty).Elem().Field(i).Set(reflect.MakeSlice(v.Type(), 0, 0))
			if got := isVisualOnlyStyle(&empty); got != want {
				t.Errorf("isVisualOnlyStyle with non-nil empty slice %s = %v, want %v", f.Name, got, want)
			}
		} else if v.Kind() == reflect.Map {
			var empty Style
			reflect.ValueOf(&empty).Elem().Field(i).Set(reflect.MakeMap(v.Type()))
			if got := isVisualOnlyStyle(&empty); got != want {
				t.Errorf("isVisualOnlyStyle with non-nil empty map %s = %v, want %v", f.Name, got, want)
			}
		}
	}
}

func TestDiffVisualPatchParity(t *testing.T) {
	pal := (*paletteLookup)(&Palette{
		Accent:  RGB(0x2563eb),
		Surface: RGB(0xf8fafc),
		Border:  RGB(0xcbd5e1),
		Text:    RGB(0x0f172a),
	})
	mix, _ := ParseColor("color-mix(in srgb, currentColor, white)")

	restCases := []struct {
		name  string
		style Style
	}{
		{"Empty", Style{}},
		{"UniformBorder", Style{Background: RGB(0xffffff), BorderWidth: 1, BorderColor: RGB(0xcccccc)}},
		{"UniformCurrentBorder", Style{Background: RGB(0xffffff), BorderWidth: 2}},
		{"NonUniformBorderWidths", Style{Background: RGB(0xffffff), Borders: Edges{Top: 1, Bottom: 2}, BorderColor: RGB(0xcccccc)}},
		{"NonUniformBorderColors", Style{Background: RGB(0xffffff), BorderWidth: 1, BorderColors: EdgeColors{Top: RGB(0xff0000), Right: RGB(0x00ff00), Bottom: RGB(0x0000ff), Left: RGB(0x111111)}}},
		{"PhysicalBorders", Style{BorderWidth: 1, BorderColors: EdgeColors{Left: RGB(0x112233), Right: RGB(0x445566)}, PhysicalBorders: PhysicalBorders{Colors: SideLeft}}},
		{"BorderNone", Style{BorderWidth: 1, BorderColor: RGB(0x111111), BorderStyle: BorderNone}},
		{"BorderHidden", Style{Borders: All(1), BorderColors: EdgeColors{Top: RGB(0x111111)}, BorderStyle: BorderHidden}},
		{"WithOpacityAndTransform", Style{Background: RGB(0x101010), Opacity: Alpha(0.8), Transform: Transform{TranslateXPercent: 10, Rotate: 5, RotateX: 15}}},
		{"WithTransformSteps", Style{Transforms: []TransformStep{{Kind: TransformTranslateX, Value: 10}, {Kind: TransformScaleX, Value: 1.1}}}},
		{"WithZeroSentinel", Style{Background: RGB(0xffffff), BorderWidth: Zero, Padding: All(Zero)}},
		{"WithShadowEffect", Style{Background: RGB(0xffffff), Shadows: []BoxShadow{{Blur: 4, Color: RGB(0x111111)}}}},
		{"WithPalette", Style{Background: ColorSurface, BorderWidth: 1, BorderColor: ColorBorder}},
	}

	stateCases := []struct {
		name  string
		style *Style
	}{
		{"Nil", nil},
		{"Empty", &Style{}},
		{"BgLiteral", &Style{Background: RGB(0xeeeeee)}},
		{"BgTransparent", &Style{Background: Transparent}},
		{"BgCurrent", &Style{Background: CurrentColor}},
		{"BgPalette", &Style{Background: ColorAccent}},
		{"BgColorMix", &Style{Background: mix}},
		{"BgSameAsWhite", &Style{Background: RGB(0xffffff)}},
		{"BorderColorLiteral", &Style{BorderColor: RGB(0x007aff)}},
		{"BorderColorCurrent", &Style{BorderColor: CurrentColor}},
		{"BorderColorPalette", &Style{BorderColor: ColorAccent}},
		{"BorderColorsSingleSide", &Style{BorderColors: EdgeColors{Top: RGB(0x007aff)}}},
		{"BorderColorsAllUniform", &Style{BorderColors: AllColors(RGB(0x007aff))}},
		{"BorderColorsCollapseToUniform", &Style{BorderColors: AllColors(RGB(0x111111))}},
		{"BorderColorsLeftRight", &Style{BorderColors: EdgeColors{Left: RGB(0xabcdef), Right: CurrentColor}}},
		{"OpacityHalf", &Style{Opacity: Alpha(0.5)}},
		{"OpacityZero", &Style{Opacity: Alpha(0)}},
		{"OpacityOne", &Style{Opacity: Alpha(1)}},
		{"TransformScale", &Style{Transform: Transform{Scale: 0.96}}},
		{"TransformTranslatePct", &Style{Transform: Transform{TranslateXPercent: 25, TranslateY: 4}}},
		{"TransformSteps", &Style{Transforms: []TransformStep{{Kind: TransformScaleX, Value: 1.05}, {Kind: TransformRotate, Value: 3}}}},
		{"TransformEmptyNonNilSteps", &Style{Transforms: []TransformStep{}}},
		{"CombinedVisual", &Style{Background: RGB(0xeeeeee), BorderColor: RGB(0x007aff), Opacity: Alpha(0.9), Transform: Transform{Scale: 0.98}}},
		{"NonVisualColor", &Style{Background: RGB(0xeeeeee), Color: RGB(0x111111)}},
		{"NonVisualEmptyGradients", &Style{Background: RGB(0xeeeeee), Gradients: []Gradient{}}},
		{"NonVisualPadding", &Style{Background: RGB(0xeeeeee), Padding: All(4)}},
	}

	size := Size{Width: 120, Height: 40}
	textColor := RGB(0x334455)

	for _, rc := range restCases {
		for _, rtl := range []bool{false, true} {
			restVS := rc.style.viewStyleWithPalette(size, textColor, rtl, pal)
			for _, sc := range stateCases {
				got := diffVisualPatch(rc.style, sc.style, restVS, size, textColor, rtl, pal)
				want := refDiffVisualPatch(rc.style, sc.style, restVS, size, textColor, rtl, pal)
				if !got.Equal(want) {
					t.Fatalf("rest=%s rtl=%v state=%s: got %+v, want %+v", rc.name, rtl, sc.name, got, want)
				}
			}
		}
	}
}

func TestInteractionLookSteadyStateZeroAllocs(t *testing.T) {
	s := NewRoot(RootOptions{})
	defer s.Dispose()
	tr := NewTree(s, nil)
	var ref Ref
	tr.Mount(func(cx *Scope) Node {
		return View{
			Ref:     &ref,
			OnPress: func(PressEvent) {},
			Style: Style{
				Width: Pt(120), Height: Pt(36), CornerRadius: 8, BorderWidth: 1,
				Background: RGB(0xffffff), BorderColor: RGB(0xd1d5db),
				Hover:  &Style{Background: RGB(0xf3f4f6), BorderColor: RGB(0x2563eb)},
				Active: &Style{Background: RGB(0xe5e7eb), Opacity: Alpha(0.9)},
			},
		}
	})
	tr.Resize(Size{Width: 300, Height: 200}, Geometry{})
	tr.Commit()
	n := ref.n
	if n.sent.viewStyle.Interaction == nil {
		t.Fatal("expected initial InteractionLook")
	}
	var vs driver.ViewStyle
	allocs := testing.AllocsPerRun(100, func() {
		vs = driver.ViewStyle{}
		n.fillSimpleViewStyle(&vs)
	})
	if allocs != 0 {
		t.Fatalf("steady-state fillSimpleViewStyle with InteractionLook allocated %.1f allocs/run, want 0", allocs)
	}
	if vs.Interaction != n.sent.viewStyle.Interaction {
		t.Fatal("steady-state InteractionLook did not reuse sent pointer")
	}
}
