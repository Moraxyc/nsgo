package diff

import (
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func setNonZeroValue(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Type() {
	case reflect.TypeFor[core.Length]():
		v.Set(reflect.ValueOf(core.Pt(1)))
		return
	case reflect.TypeFor[core.Paint]():
		v.Set(reflect.ValueOf(core.PaintColor(core.RGB(0x112233))))
		return
	case reflect.TypeFor[core.Opacity]():
		v.Set(reflect.ValueOf(core.Alpha(0.5)))
		return
	case reflect.TypeFor[core.FlexShrink]():
		v.Set(reflect.ValueOf(core.NoShrink))
		return
	case reflect.TypeFor[core.GridPlacement]():
		v.Set(reflect.ValueOf(core.GridLine(1)))
		return
	case reflect.TypeFor[core.Style]():
		v.Set(reflect.ValueOf(core.Style{ZIndex: 1}))
		return
	case reflect.TypeFor[*core.Style]():
		v.Set(reflect.ValueOf(&core.Style{ZIndex: 1}))
		return
	case reflect.TypeFor[*core.GroupStyle]():
		v.Set(reflect.ValueOf(&core.GroupStyle{Name: "grp"}))
		return
	case reflect.TypeFor[*core.CustomCursor]():
		v.Set(reflect.ValueOf(&core.CustomCursor{Fallback: core.CursorPointer}))
		return
	case reflect.TypeFor[*core.AnimatedStyle]():
		v.Set(reflect.ValueOf(&core.AnimatedStyle{}))
		return
	case reflect.TypeFor[*core.ClipInset]():
		v.Set(reflect.ValueOf(&core.ClipInset{Top: core.Pt(1)}))
		return
	case reflect.TypeFor[*core.Gradient]():
		v.Set(reflect.ValueOf(&core.Gradient{Angle: 45}))
		return
	case reflect.TypeFor[core.KeyframeAnimation]():
		v.Set(reflect.ValueOf(core.KeyframeAnimation{Duration: time.Second}))
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.String:
		v.SetString("x")
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		setNonZeroValue(t, s.Index(0))
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k := reflect.New(v.Type().Key()).Elem()
		val := reflect.New(v.Type().Elem()).Elem()
		setNonZeroValue(t, k)
		setNonZeroValue(t, val)
		m.SetMapIndex(k, val)
		v.Set(m)
	case reflect.Struct:
		for _, f := range v.Fields() {
			if f.CanSet() {
				setNonZeroValue(t, f)
				return
			}
		}
		t.Fatalf("cannot set any exported field on struct %v", v.Type())
	default:
		t.Fatalf("unhandled kind %v for type %v", v.Kind(), v.Type())
	}
}

func TestStylesEqualFieldCoverage(t *testing.T) {
	t.Run("core.Style", func(t *testing.T) {
		var zero core.Style
		if !styleEqual(&zero, &zero) {
			t.Fatal("zero style should equal itself")
		}
		typ := reflect.TypeFor[core.Style]()
		for i := range typ.NumField() {
			f := typ.Field(i)
			var a, b core.Style
			setNonZeroValue(t, reflect.ValueOf(&a).Elem().Field(i))
			setNonZeroValue(t, reflect.ValueOf(&b).Elem().Field(i))
			if styleEqual(&zero, &a) {
				t.Errorf("core.Style.%s not compared by styleEqual (zero == non-zero)", f.Name)
			}
			if styleEqual(&a, &zero) {
				t.Errorf("core.Style.%s not compared by styleEqual (non-zero == zero)", f.Name)
			}
			// AnimatedStyle is compared by pointer identity (matching core's sameStyle).
			if f.Name == "Animated" {
				b.Animated = a.Animated
			}
			if !styleEqual(&a, &b) {
				t.Errorf("core.Style.%s failed equal check on identical values", f.Name)
			}
		}
	})

	t.Run("diff.Styles", func(t *testing.T) {
		var zero Styles
		if !stylesEqual(&zero, &zero) {
			t.Fatal("zero Styles should equal itself")
		}
		typ := reflect.TypeFor[Styles]()
		for i := range typ.NumField() {
			f := typ.Field(i)
			var a, b Styles
			setNonZeroValue(t, reflect.ValueOf(&a).Elem().Field(i))
			setNonZeroValue(t, reflect.ValueOf(&b).Elem().Field(i))
			if stylesEqual(&zero, &a) {
				t.Errorf("diff.Styles.%s not compared by stylesEqual", f.Name)
			}
			if !stylesEqual(&a, &b) {
				t.Errorf("diff.Styles.%s failed equal check on identical values", f.Name)
			}
		}
	})

	t.Run("diff.Decoration", func(t *testing.T) {
		var zero Decoration
		typ := reflect.TypeFor[Decoration]()
		for i := range typ.NumField() {
			f := typ.Field(i)
			var a, b Decoration
			setNonZeroValue(t, reflect.ValueOf(&a).Elem().Field(i))
			setNonZeroValue(t, reflect.ValueOf(&b).Elem().Field(i))
			if decorationsEqual([]Decoration{zero}, []Decoration{a}) {
				t.Errorf("diff.Decoration.%s not compared by decorationsEqual", f.Name)
			}
			if !decorationsEqual([]Decoration{a}, []Decoration{b}) {
				t.Errorf("diff.Decoration.%s failed equal check on identical values", f.Name)
			}
		}
	})
}

func TestStylesEqualZeroAllocs(t *testing.T) {
	a, b := makeBenchStyles(), makeBenchStyles()
	if allocs := testing.AllocsPerRun(100, func() {
		if !stylesEqual(&a, &b) {
			t.Fatal("expected equal styles")
		}
	}); allocs != 0 {
		t.Fatalf("stylesEqual allocated %.1f allocs/run, want 0", allocs)
	}

	cx := core.NewRoot(core.RootOptions{})
	defer cx.Dispose()
	tick := core.NewSignal(cx, 0)
	m := stylesMemo(cx, Styles{}, func() Styles {
		_ = tick.Get()
		return a
	})
	first := m.Get()
	i := 0
	if allocs := testing.AllocsPerRun(100, func() {
		i++
		tick.Set(i)
		if got := m.Get(); got != first {
			t.Fatal("unchanged stylesMemo returned a new *Styles pointer")
		}
	}); allocs != 0 {
		t.Fatalf("unchanged stylesMemo allocated %.1f allocs/run, want 0", allocs)
	}

	d1 := []Decoration{{Side: New, File: "a.go", Range: Range{Start: Position{1, 0}, End: Position{1, 4}}, Style: core.Style{Color: core.RGB(0x112233)}}}
	d2 := []Decoration{{Side: New, File: "a.go", Range: Range{Start: Position{1, 0}, End: Position{1, 4}}, Style: core.Style{Color: core.RGB(0x112233)}}}
	if allocs := testing.AllocsPerRun(100, func() {
		if !decorationsEqual(d1, d2) {
			t.Fatal("expected equal decorations")
		}
	}); allocs != 0 {
		t.Fatalf("decorationsEqual allocated %.1f allocs/run, want 0", allocs)
	}
}

func TestStylesFuncUnchangedSkipsSpanRebuild(t *testing.T) {
	oldText := "package main\n\nfunc greet(name string) string {\n\treturn \"hello \" + name\n}\n"
	newText := "package main\n\nfunc greet(user string) string {\n\treturn \"hi \" + user\n}\n"

	var tick *core.Signal[int]
	var gutterBg *core.Signal[core.Color]
	var wordBg *core.Signal[core.Color]
	var wordColor *core.Signal[core.Color]
	var ref Ref

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		tick = core.NewSignal(cx, 0)
		gutterBg = core.NewSignal(cx, core.RGB(0xf7f7f7))
		wordBg = core.NewSignal(cx, core.RGB(0xacf2bd))
		wordColor = core.NewSignal(cx, core.Color(0))
		return DiffView{
			Ref:        &ref,
			OldValue:   func() string { return oldText },
			NewValue:   func() string { return newText },
			Language:   "go",
			ExpandAll:  true,
			LineHeight: 20,
			StylesFunc: func() Styles {
				_ = tick.Get()
				st := makeBenchStyles()
				st.Gutter.Background = gutterBg.Get()
				st.WordAdded.Background = wordBg.Get()
				st.WordAdded.Color = wordColor.Get()
				return st
			},
			Style: core.Style{Width: core.Pt(800), Height: core.Pt(400)},
		}
	}, nsgotest.Size(800, 400))
	app.Settle()
	app.WaitUntil(5*time.Second, func() bool {
		return ref.v != nil && len(ref.v.hlNew) > 0 && !ref.v.highlightActive() && len(ref.v.hlNew[0]) > 0
	})

	v := ref.v
	var ptrBefore *Styles
	var spansBefore int
	app.Post(func() {
		ptrBefore = v.looks.Get()
		spansBefore = v.spanBuildCount
	})
	app.Settle()

	// 1. Unchanged StylesFunc reruns must reuse *Styles and skip buildSpans.
	for n := 1; n <= 5; n++ {
		app.Post(func() { tick.Set(n) })
		app.Settle()
	}
	app.Post(func() {
		if got := v.looks.Get(); got != ptrBefore {
			t.Errorf("unchanged StylesFunc allocated a new *Styles pointer")
		}
		if v.spanBuildCount != spansBefore {
			t.Errorf("unchanged StylesFunc rebuilt spans: %d -> %d", spansBefore, v.spanBuildCount)
		}
	})
	app.Settle()

	// 2. Changing Gutter or WordAdded.Background updates Styles without rebuilding spans.
	app.Post(func() {
		gutterBg.Set(core.RGB(0xeeeeee))
		wordBg.Set(core.RGB(0x88ee99))
	})
	app.Settle()
	app.Post(func() {
		if got := v.looks.Get(); got == ptrBefore {
			t.Errorf("changing Gutter/WordAdded.Background did not update *Styles")
		}
		if v.spanBuildCount != spansBefore {
			t.Errorf("non-text Styles change rebuilt spans: %d -> %d", spansBefore, v.spanBuildCount)
		}
	})
	app.Settle()

	// 3. Changing WordAdded.Color must rebuild marked spans and apply the new color.
	highlightColor := core.RGB(0x114499)
	app.Post(func() { wordColor.Set(highlightColor) })
	app.Settle()
	app.Post(func() {
		if v.spanBuildCount <= spansBefore {
			t.Errorf("changing WordAdded.Color did not rebuild spans: before=%d after=%d", spansBefore, v.spanBuildCount)
		}
	})
	app.Settle()

	line := app.Find("text:/func greet\\(user/")
	foundColor := false
	for _, sp := range line.Spans {
		if sp.Style.Color == highlightColor {
			foundColor = true
			break
		}
	}
	if !foundColor {
		t.Fatalf("expected updated WordAdded.Color %#x in spans, got %+v", highlightColor, line.Spans)
	}
}
