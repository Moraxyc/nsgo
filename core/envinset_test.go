package core_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestEnvInsets(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "safe", Style: core.Style{Padding: core.All(10),
			PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea, Bottom: core.EnvSafeArea}},
			Children: []core.Node{
				core.View{TestID: "avoid", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}},
					Children: []core.Node{core.Text{Content: "x", Style: core.Style{FontSize: 17}}}},
			}}
	})
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34, Left: 5}, KeyboardHeight: 300})
	safe, avoid := app.Find("id:safe"), app.Find("id:avoid")
	if got := avoid.Frame.Origin; got != (core.Point{X: 10, Y: 54}) {
		t.Errorf("content origin = %v, want the inset added to the top padding only", got)
	}
	// Text 17 points tall is 20.4, rounded up to 21. The keyboard covers the
	// bottom safe area, so EnvSafeArea adds 0 on the bottom while EnvKeyboard
	// adds 300.
	if got, want := safe.Frame.Size.Height, core.Points(10+44+300+21+10); got != want {
		t.Errorf("height = %v, want %v", got, want)
	}
	app.LayoutAnimation = nil
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34, Left: 5}, KeyboardHeight: 0,
		KeyboardDuration: 280 * time.Millisecond})
	if a := app.LayoutAnimation; a == nil || a.Update == nil || a.Update.Curve != core.LayoutKeyboard ||
		a.Update.Duration != 280*time.Millisecond {
		t.Fatalf("the keyboard going animates %+v, want its frames on the keyboard's curve and time", a)
	}
	if got, want := app.Find("id:safe").Frame.Size.Height, core.Points(10+44+21+10+34); got != want {
		t.Errorf("height without the keyboard = %v, want %v", got, want)
	}
}

func TestEnvSafeAreaSubtractsKeyboardWithoutDoubleCounting(t *testing.T) {
	t.Run("outer EnvKeyboard and inner EnvSafeArea", func(t *testing.T) {
		var rawSafe, contentInsets core.Edges
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			env := cx.Env()
			cx.Effect(func() {
				rawSafe = env.SafeArea()
				contentInsets = core.Insets(cx)
			})
			return core.View{TestID: "outer", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}}, Children: []core.Node{
				core.View{TestID: "inner", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(40)}},
				}},
			}}
		})
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0})
		if got, want := app.Find("id:outer").Frame.Size.Height, core.Points(40+34); got != want {
			t.Fatalf("closed keyboard height = %v, want %v", got, want)
		}
		if rawSafe.Bottom != 34 || contentInsets.Bottom != 34 {
			t.Fatalf("closed keyboard: raw=%+v insets=%+v, want bottom 34", rawSafe, contentInsets)
		}

		// Partial overlap (0 < kb < safeBottom): only the uncovered remainder stays.
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 20})
		if got, want := app.Find("id:outer").Frame.Size.Height, core.Points(40+20+14); got != want {
			t.Fatalf("partial keyboard height = %v, want %v", got, want)
		}
		if rawSafe.Bottom != 34 || contentInsets.Bottom != 14 {
			t.Fatalf("partial keyboard: raw=%+v insets=%+v, want raw 34 and insets 14", rawSafe, contentInsets)
		}

		// Full keyboard: Env.SafeArea keeps raw 34 while Insets drops to 0.
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 300})
		if got, want := app.Find("id:outer").Frame.Size.Height, core.Points(40+300); got != want {
			t.Fatalf("open keyboard height = %v, want %v", got, want)
		}
		if rawSafe.Bottom != 34 || contentInsets.Bottom != 0 {
			t.Fatalf("open keyboard: raw=%+v insets=%+v, want raw 34 and insets 0", rawSafe, contentInsets)
		}
	})

	t.Run("same node EnvAll(EnvSafeArea) padding and EnvKeyboard bottom margin", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{TestID: "root", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{
					TestID: "editor",
					Style: core.Style{
						FlexGrow:   1,
						Padding:    core.All(16),
						PaddingEnv: core.EnvAll(core.EnvSafeArea),
						MarginEnv:  core.EnvEdges{Bottom: core.EnvKeyboard},
					},
					Children: []core.Node{core.View{TestID: "field", Style: core.Style{FlexGrow: 1}}},
				},
			}}
		}, nsgotest.Size(390, 844))

		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 47, Bottom: 34}, KeyboardHeight: 0})
		field := app.Find("id:field").Bounds()
		if got, want := field.Origin.Y+field.Size.Height, core.Points(844-34-16); got != want {
			t.Fatalf("closed keyboard field bottom = %v, want %v", got, want)
		}

		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 47, Bottom: 34}, KeyboardHeight: 300})
		field = app.Find("id:field").Bounds()
		if got, want := field.Origin.Y+field.Size.Height, core.Points(844-300-16); got != want {
			t.Fatalf("open keyboard field bottom = %v, want %v (no SafeArea.Bottom gap)", got, want)
		}
	})

	t.Run("nested ProvideInsets does not subtract keyboard twice", func(t *testing.T) {
		var nested core.Edges
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			outer1 := core.InsetsFunc(cx)
			core.ProvideInsets(cx, func() core.Edges {
				in := outer1()
				in.Left = 0
				return in
			})
			return core.Func(func(cx *core.Scope) core.Node {
				outer2 := core.InsetsFunc(cx)
				core.ProvideInsets(cx, func() core.Edges {
					in := outer2()
					in.Top = 0
					return in
				})
				return core.Func(func(cx *core.Scope) core.Node {
					cx.Effect(func() { nested = core.Insets(cx) })
					return core.View{TestID: "leaf"}
				})
			})
		})
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Right: 10, Bottom: 34, Left: 12}, KeyboardHeight: 20})
		if want := (core.Edges{Right: 10, Bottom: 14}); nested != want {
			t.Fatalf("nested ProvideInsets with partial keyboard = %+v, want %+v", nested, want)
		}
	})

	t.Run("bottom-only EnvSafeArea animates with keyboard while top-only does not", func(t *testing.T) {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{TestID: "bar", Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(44)}},
			}}
		})
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0})
		app.LayoutAnimation = nil
		app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 300, KeyboardDuration: 260 * time.Millisecond})
		if a := app.LayoutAnimation; a == nil || a.Update == nil || a.Update.Curve != core.LayoutKeyboard || a.Update.Duration != 260*time.Millisecond {
			t.Fatalf("bottom EnvSafeArea layout animation = %+v, want LayoutKeyboard 260ms", a)
		}
		if got, want := app.Find("id:bar").Frame.Size.Height, core.Points(44); got != want {
			t.Fatalf("bar height over keyboard = %v, want %v", got, want)
		}

		topOnly := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{TestID: "hdr", Style: core.Style{PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea}}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(44)}},
			}}
		})
		topOnly.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0})
		topOnly.LayoutAnimation = nil
		topOnly.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 300, KeyboardDuration: 260 * time.Millisecond})
		if topOnly.LayoutAnimation != nil {
			t.Fatalf("top-only EnvSafeArea triggered unexpected layout animation %+v", topOnly.LayoutAnimation)
		}
	})

	t.Run("native screen EventScreenInsets and modal EventModalSize subtract keyboard", func(t *testing.T) {
		var screenIn, modalIn core.Edges
		env := core.Environment{
			OS:           core.OSIOS,
			Idiom:        core.IdiomPhone,
			SafeArea:     core.Edges{Top: 47, Bottom: 34},
			HeaderHeight: 44,
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
					core.Screen{Title: "Home", TestID: "home", Children: []core.Node{
						core.Func(func(cx *core.Scope) core.Node {
							cx.Effect(func() { screenIn = core.Insets(cx) })
							return core.View{TestID: "screen-body"}
						}),
					}},
				}},
				core.Modal{TestID: "sheet", Presentation: core.ModalPageSheet, Animation: core.ModalNone, Children: []core.Node{
					core.Func(func(cx *core.Scope) core.Node {
						cx.Effect(func() { modalIn = core.Insets(cx) })
						return core.View{TestID: "modal-body"}
					}),
				}},
			}}
		}, nsgotest.Size(390, 844), nsgotest.Environment(env))

		app.PresentModal("id:sheet", core.Size{Width: 390, Height: 600}, core.Edges{Bottom: 34})
		if screenIn.Bottom != 34 || modalIn.Bottom != 34 {
			t.Fatalf("before keyboard: screen=%+v modal=%+v, want bottom 34", screenIn, modalIn)
		}

		env.KeyboardHeight = 20
		app.SetEnvironment(env)
		if screenIn.Bottom != 14 || modalIn.Bottom != 14 {
			t.Fatalf("partial keyboard: screen=%+v modal=%+v, want bottom 14", screenIn, modalIn)
		}

		env.KeyboardHeight = 300
		app.SetEnvironment(env)
		if screenIn.Bottom != 0 || modalIn.Bottom != 0 {
			t.Fatalf("open keyboard: screen=%+v modal=%+v, want bottom 0", screenIn, modalIn)
		}

		env.KeyboardHeight = 0
		app.SetEnvironment(env)
		if screenIn.Bottom != 34 || modalIn.Bottom != 34 {
			t.Fatalf("closed keyboard: screen=%+v modal=%+v, want bottom 34", screenIn, modalIn)
		}
	})
}

func TestEnvInsetsFollowTheirEdge(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rtl, keyboard := core.NewSignal(cx, false), core.NewSignal(cx, true)
		return core.View{Style: core.Style{FlexGrow: 1}, StyleFunc: func() core.Style {
			if rtl.Get() {
				return core.Style{LayoutDirection: core.DirectionRTL}
			}
			return core.Style{LayoutDirection: core.DirectionLTR}
		}, Children: []core.Node{
			core.View{TestID: "toggle", Style: core.Style{Height: core.Pt(10)},
				OnPress: func(core.PressEvent) { rtl.Set(true); keyboard.Set(false) }},
			core.View{TestID: "row", Style: core.Style{Height: core.Pt(10), MarginEnv: core.EnvEdges{Left: core.EnvSafeArea}}},
			core.View{TestID: "bar", StyleFunc: func() core.Style {
				s := core.Style{Height: core.Pt(10), Padding: core.Edges{Bottom: -20}}
				if keyboard.Get() {
					s.PaddingEnv = core.EnvEdges{Bottom: core.EnvKeyboard}
				}
				return s
			}},
		}}
	})
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Left: 30, Right: 7}, KeyboardHeight: 100})
	if got := app.Find("id:row").Frame.Origin.X; got != 30 {
		t.Errorf("left to right, row x = %v, want the left inset", got)
	}
	if got := app.Find("id:bar").Frame.Size.Height; got != 80 {
		t.Errorf("bar height = %v, want the keyboard less 20", got)
	}
	app.Press("id:toggle")
	row := app.Find("id:row").Frame
	if got := app.Find("id:bar").Frame.Size.Width - row.Origin.X - row.Size.Width; got != 7 {
		t.Errorf("right to left, the row's right margin = %v, want the right inset", got)
	}
	if got := app.Find("id:bar").Frame.Size.Height; got != 10 {
		t.Errorf("bar height without the term = %v, want its own", got)
	}
}

// TestHiddenEnvKeyboardLeavesNoAnimation raises the keyboard over a view that follows it out of sight, which moves nothing: a change that comes later lands at once.
func TestHiddenEnvKeyboardLeavesNoAnimation(t *testing.T) {
	var height *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		height = core.NewSignal(cx, core.Points(100))
		return core.View{Children: []core.Node{
			core.View{Style: core.Style{Display: core.DisplayNone}, Children: []core.Node{
				core.View{Style: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}}},
			}},
			core.View{TestID: "box", StyleFunc: func() core.Style { return core.Style{Height: core.Pt(height.Get())} }},
		}}
	}, nsgotest.ManualFrames())
	app.SetEnvironment(core.Environment{KeyboardHeight: 300, KeyboardDuration: 250 * time.Millisecond})
	app.Advance(5 * time.Second)
	app.Post(func() { height.Set(200) })
	app.Advance(100 * time.Millisecond)
	if h := app.Find("id:box").ShownFrame.Size.Height; h != 200 {
		t.Errorf("the box shows %v high, want 200 at once", h)
	}
}

// TestEnvKeyboardMovesOnlyWhatItPushes raises the keyboard under a bar that stays above it: the bar and the content it takes room from move with the keyboard, while a view elsewhere that changes in the same commit lands at once.
func TestEnvKeyboardMovesOnlyWhatItPushes(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		env := cx.Env()
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{TestID: "content", Style: core.Style{FlexGrow: 1}},
			core.View{TestID: "bar", Style: core.Style{Height: core.Pt(44), MarginEnv: core.EnvEdges{Bottom: core.EnvKeyboard}}},
			core.View{TestID: "loose", StyleFunc: func() core.Style {
				return core.Style{Position: core.Absolute, Width: core.Pt(10), Height: core.Pt(10 + env.KeyboardHeight()/10)}
			}},
		}}
	}, nsgotest.Size(400, 800), nsgotest.ManualFrames())
	app.SetEnvironment(core.Environment{KeyboardHeight: 300, KeyboardDuration: 250 * time.Millisecond})
	app.Advance(0)
	if v := app.Find("id:loose"); v.Frame.Size.Height != 40 || v.ShownFrame != v.Frame {
		t.Errorf("the view elsewhere shows at %v, laid out at %v", v.ShownFrame, v.Frame)
	}
	app.Advance(80 * time.Millisecond)
	bar, content := app.Find("id:bar"), app.Find("id:content")
	if y := bar.ShownFrame.Origin.Y; bar.Frame.Origin.Y != 456 || y <= 456 || y >= 756 {
		t.Errorf("on its way the bar shows at %v of %v", y, bar.Frame.Origin.Y)
	}
	if d := content.ShownFrame.Size.Height - bar.ShownFrame.Origin.Y; d < -.1 || d > .1 {
		t.Errorf("the content is %v high while the bar starts at %v", content.ShownFrame.Size.Height, bar.ShownFrame.Origin.Y)
	}
}
func TestKeyboardFloorSuppressesLayoutAnimationDuringSwap(t *testing.T) {
	var rootCx *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		rootCx = cx
		panelOpen := core.NewSignal(cx, false)
		return core.View{
			TestID: "root",
			Style:  core.Style{FlexGrow: 1, PaddingEnv: core.EnvAll(core.EnvSafeArea)},
			Children: []core.Node{
				core.View{
					TestID:  "swap-in",
					Style:   core.Style{Height: core.Pt(10)},
					OnPress: func(core.PressEvent) { cx.SetKeyboardFloor(300); panelOpen.Set(true) },
				},
				core.View{
					TestID:  "swap-out",
					Style:   core.Style{Height: core.Pt(10)},
					OnPress: func(core.PressEvent) { cx.SetKeyboardFloor(0); panelOpen.Set(false) },
				},
				core.View{
					TestID: "composer",
					StyleFunc: func() core.Style {
						st := core.Style{Height: core.Pt(50)}
						if !panelOpen.Get() {
							st.PaddingEnv = core.EnvEdges{Bottom: core.EnvKeyboard}
						}
						return st
					},
				},
			},
		}
	}, nsgotest.Size(390, 844))

	// Keyboard opens normally -> LayoutKeyboard fires.
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0})
	app.LayoutAnimation = nil
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 300, KeyboardDuration: 250 * time.Millisecond})
	if a := app.LayoutAnimation; a == nil || a.Update == nil || a.Update.Curve != core.LayoutKeyboard {
		t.Fatalf("normal keyboard open animation = %+v, want LayoutKeyboard", a)
	}

	// Swap keyboard -> in-app panel of equal height: reserve keyboard floor, then dismiss keyboard.
	app.Press("id:swap-in")
	app.LayoutAnimation = nil
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0, KeyboardDuration: 250 * time.Millisecond})
	if app.LayoutAnimation != nil {
		t.Fatalf("keyboard->panel swap triggered layout animation %+v, want nil", app.LayoutAnimation)
	}
	if got := core.Untracked(rootCx, func() core.Edges { return core.Insets(rootCx) }).Bottom; got != 0 {
		t.Fatalf("Insets.Bottom while floor=300 = %v, want 0", got)
	}

	// Swap panel -> keyboard: keyboard returns while floor clears.
	app.LayoutAnimation = nil
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 300, KeyboardDuration: 250 * time.Millisecond})
	app.Press("id:swap-out")
	if app.LayoutAnimation != nil {
		t.Fatalf("panel->keyboard swap triggered layout animation %+v, want nil", app.LayoutAnimation)
	}

	// Closing keyboard normally with floor=0 still animates.
	app.LayoutAnimation = nil
	app.SetEnvironment(core.Environment{SafeArea: core.Edges{Top: 44, Bottom: 34}, KeyboardHeight: 0, KeyboardDuration: 250 * time.Millisecond})
	if a := app.LayoutAnimation; a == nil || a.Update == nil || a.Update.Curve != core.LayoutKeyboard {
		t.Fatalf("normal keyboard close animation = %+v, want LayoutKeyboard", a)
	}
	if got := core.Untracked(rootCx, func() core.Edges { return core.Insets(rootCx) }).Bottom; got != 34 {
		t.Fatalf("Insets.Bottom after close = %v, want 34", got)
	}
}
