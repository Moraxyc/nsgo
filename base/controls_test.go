package base_test

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestButtonAutoFocusHonorsKeyboardStops(t *testing.T) {
	desktop := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	phone := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}
	for _, c := range []struct {
		name                    string
		env                     core.Environment
		disabled, noFocus, want bool
	}{{"enabled", desktop, false, false, true}, {"disabled", desktop, true, false, false}, {"no-focus", desktop, false, true, false}, {"phone", phone, false, false, true}} {
		t.Run(c.name, func(t *testing.T) {
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return base.Button{TestID: "action", AutoFocus: true, NoFocus: c.noFocus, OnPress: func(core.PressEvent) {},
					Disabled: func() bool { return c.disabled }, Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)}}
			}, nsgotest.Environment(c.env))
			if got := app.Find("id:action").Focused; got != c.want {
				t.Fatalf("focused %v, want %v", got, c.want)
			}
		})
	}
}

func TestControlsReportWhatTheyAskForAndStyleTheirParts(t *testing.T) {
	var asked []bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		checked := core.NewSignal(cx, false)
		mixed := core.NewSignal(cx, true)
		on := core.NewSignal(cx, false)
		plan := core.NewSignal(cx, "a")
		radio := func(name string) core.Node {
			return base.Radio{Label: name, TestID: "radio-" + name, Style: core.Style{Height: core.Pt(20)}, Checked: func() bool { return plan.Get() == name },
				OnChange: func(bool) { plan.Set(name) }}
		}
		return core.View{Children: []core.Node{
			base.Checkbox{Label: "All", TestID: "check", Checked: checked.Get, Indeterminate: mixed.Get,
				OnChange: func(v bool) { asked = append(asked, v); checked.Set(v); mixed.Set(false) },
				IndicatorStyle: core.Style{Width: core.Pt(10), Height: core.Pt(10), Checked: &core.Style{Width: core.Pt(12)},
					Indeterminate: &core.Style{Width: core.Pt(14)}}},
			base.Switch{Label: "Wi-Fi", TestID: "switch", Checked: on.Get, OnChange: on.Set,
				TrackStyle: core.Style{Width: core.Pt(30), Height: core.Pt(10), Checked: &core.Style{Width: core.Pt(40)}}},
			base.RadioGroup{TestID: "plans", Children: []core.Node{radio("a"), radio("b")}},
		}}
	})
	indicator := func() core.Points { return app.Find("id:check").Children[0].Frame.Size.Width }
	if got := indicator(); got != 14 {
		t.Fatalf("indeterminate indicator is %v wide, want its Indeterminate style", got)
	}
	if p := app.Find("id:check").Children[0].Props; p.Checked || p.Indeterminate {
		t.Errorf("the indicator reports %+v, want its states for its style only", p)
	}
	app.Press("id:check")
	if got := indicator(); got != 12 {
		t.Errorf("checked indicator is %v wide", got)
	}
	app.Press("id:check")
	if len(asked) != 2 || !asked[0] || asked[1] {
		t.Errorf("asked %v, want checked from indeterminate, then unchecked", asked)
	}
	if app.Find("id:check").Props.Checked {
		t.Error("the checkbox still reports checked")
	}

	app.Press("id:switch")
	if v := app.Find("id:switch"); !v.Props.Checked || v.Children[0].Frame.Size.Width != 40 {
		t.Errorf("switch: checked %v, track %v wide", v.Props.Checked, v.Children[0].Frame.Size.Width)
	}

	if v := app.Find("id:plans"); v.Props.Role != core.RoleRadioGroup {
		t.Errorf("group role = %v", v.Props.Role)
	}
	app.Press("id:radio-b")
	a, b := app.Find("id:radio-a").Props, app.Find("id:radio-b").Props
	if a.Checked || !b.Checked || !b.Selected || b.Role != core.RoleRadio {
		t.Errorf("radios: a %+v, b %+v", a, b)
	}
}

func TestButtonTabsCollapsibleAndProgress(t *testing.T) {
	var log []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open := core.NewSignal(cx, false)
		tab := core.NewSignal(cx, 0)
		value := core.NewSignal[float32](cx, 150)
		return core.View{Style: core.Style{Width: core.Pt(200)}, Children: []core.Node{
			base.Button{Label: "Toggle", Style: core.Style{Height: core.Pt(20)}, Role: core.RoleLink, Selected: open.Get, Expanded: open.Get,
				OnPressDown: func(core.PressEvent) { log = append(log, "down") },
				OnPressUp:   func(core.PressEvent) { log = append(log, "up") },
				OnPress:     func(core.PressEvent) { open.Update(func(o bool) bool { return !o }) }},
			base.Collapsible{Open: open.Get, TestID: "more",
				Content: base.Input{TestID: "kept"}},
			base.Tabs{TestID: "tabs", Children: []core.Node{
				base.Tab{Label: "One", Style: core.Style{Height: core.Pt(20)}, Selected: func() bool { return tab.Get() == 0 }, OnPress: func(core.PressEvent) { tab.Set(0) }},
				base.Tab{Label: "Two", Style: core.Style{Height: core.Pt(20)}, Selected: func() bool { return tab.Get() == 1 }, OnPress: func(core.PressEvent) { tab.Set(1) }},
			}},
			base.Progress{Label: "Upload", TestID: "progress", Value: value.Get,
				TrackStyle: core.Style{Width: core.Pt(100)}, IndicatorStyle: core.Style{Height: core.Pt(4)}},
		}}
	})
	if app.Exists("id:kept") {
		t.Fatal("closed content is shown")
	}
	app.PressDown("label:Toggle")
	app.PressUp("label:Toggle")
	app.Press("label:Toggle")
	if b := app.Find("label:Toggle").Props; b.Role != core.RoleLink || !b.Selected || !b.Expanded {
		t.Errorf("button props %+v", b)
	}
	if len(log) < 2 || log[0] != "down" || log[1] != "up" {
		t.Errorf("log = %v", log)
	}
	app.Type("id:kept", "hello")
	app.Press("label:Toggle")
	if app.Exists("id:kept") {
		t.Fatal("content still shown after closing")
	}
	app.Press("label:Toggle")
	if got := app.Find("id:kept").Text; got != "hello" {
		t.Errorf("reopened content has %q, want what was typed kept", got)
	}

	app.Press("label:Two")
	if one, two := app.Find("label:One").Props, app.Find("label:Two").Props; one.Selected || !two.Selected || two.Role != core.RoleTab {
		t.Errorf("tabs: %+v %+v", one, two)
	}
	if app.Find("id:tabs").Props.Role != core.RoleTabList {
		t.Error("tabs have no tab list role")
	}

	p := app.Find("id:progress")
	if v := p.Props.Value; v.Max != 100 || v.Now != 100 || p.Props.Role != core.RoleProgressBar {
		t.Errorf("progress value %+v role %v, want clamped to 100", v, p.Props.Role)
	}
	if w := p.Children[0].Children[0].Frame.Size.Width; w != 100 {
		t.Errorf("indicator %v wide, want the whole track", w)
	}
}

// TestCarouselLoopingMargin moves a looping carousel whose slides leave
// their spacing in a margin, so no gap sits between the runway and them.
func TestCarouselLoopingMargin(t *testing.T) {
	app := startDesktop(t, func(cx *core.Scope) core.Node {
		var slides []core.Node
		for range 5 {
			slides = append(slides, base.CarouselItem{Style: core.Style{Width: core.Pt(100), Margin: core.Edges{Right: 8}}})
		}
		return core.View{Style: core.Style{Width: core.Pt(200)}, Children: []core.Node{
			base.Carousel{Looping: true, Children: []core.Node{
				base.CarouselContent{TestID: "track", Style: core.Style{Height: core.Pt(50)}, Children: slides},
				base.CarouselNext{Label: "Next", Style: core.Style{Height: core.Pt(30)}},
			}},
		}}
	})
	rest := func(i int) core.Points { return core.Points(532 + 108*i) }
	if got := app.Find("track").Offset.X; got != rest(0) {
		t.Fatalf("rests at %v, want right after the runway", got)
	}
	for i := 1; i <= 5; i++ {
		app.Press("role:button Next")
		app.Advance(time.Second)
		if got, want := app.Find("track").Offset.X, rest(i%5); got != want {
			t.Fatalf("Next %d reached %v, want %v", i, got, want)
		}
	}
}

// TestCollapsibleRevealsMeasured opens a revealing collapsible to its
// content's height once the content is in, and takes the content out once
// it has closed.
func TestCollapsibleRevealsMeasured(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Style: core.Style{Width: core.Pt(200)}, Children: []core.Node{
			base.Collapsible{Open: open.Get, Reveal: func() bool { return true }, TestID: "more",
				Content: core.View{TestID: "tall", Style: core.Style{Height: core.Pt(600)}}},
		}}
	})
	if app.Exists("id:tall") {
		t.Fatal("closed content is in the tree")
	}
	open.Set(true)
	app.Settle()
	app.FastForward(time.Second)
	if got := app.Find("id:more").Frame.Size.Height; got != 600 {
		t.Fatalf("opened to %v high, want the content's 600", got)
	}
	open.Set(false)
	app.Settle()
	if got := app.FindMounted("id:more").Frame.Size.Height; got != 0 || len(app.QueryMounted("id:tall")) != 1 {
		t.Fatalf("closing is %v high: want 0 with the content kept while it springs", got)
	}
	app.FastForward(time.Second)
	if len(app.QueryMounted("id:tall")) != 0 {
		t.Fatal("the content stayed after closing")
	}
}

func TestCollapsibleRevealKeepsContentUntilClosed(t *testing.T) {
	var open *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		open = core.NewSignal(cx, false)
		return core.View{Style: core.Style{Width: core.Pt(200)}, Children: []core.Node{
			base.Collapsible{Open: open.Get, Reveal: func() bool { return true }, TestID: "more",
				Content: core.View{TestID: "tall", Style: core.Style{Height: core.Pt(3000)}}},
		}}
	})
	open.Set(true)
	app.Settle()
	app.Advance(time.Second)
	open.Set(false)
	app.Settle()
	app.Advance(600 * time.Millisecond)
	if len(app.QueryMounted("id:tall")) != 1 {
		t.Fatal("content left before the region closed")
	}
	if h := app.FindMounted("id:more").ShownFrame.Size.Height; h <= 0 {
		t.Fatalf("region shown height at 600ms = %v, want still closing", h)
	}
	app.Advance(300 * time.Millisecond)
	if len(app.QueryMounted("id:tall")) != 0 {
		t.Fatal("content stayed after the region closed")
	}
}

// TestNumberInputSpinButtonAndLevels checks that NumberInput exposes RoleSpinButton with increment and decrement actions on phones too, and that AccordionHeader and Tree report their AccessibilityLevel (#1594).
func TestNumberInputSpinButtonAndLevels(t *testing.T) {
	start, minV, maxV := 5.0, 0.0, 20.0
	items := []base.TreeItem{{ID: "root", Label: "Root", Children: []base.TreeItem{{ID: "leaf", Label: "Leaf"}}}}
	for _, env := range []core.Environment{
		{OS: core.OSIOS, Idiom: core.IdiomPhone},
		{OS: core.OSAndroid, Idiom: core.IdiomPhone},
	} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			n := core.NewSignal(cx, &start)
			return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)}, Children: []core.Node{
				base.NumberInput{Label: "Quantity", Value: n.Get, OnChange: n.Set,
					Min: func() *float64 { return &minV }, Max: func() *float64 { return &maxV }, Step: func() float64 { return 2 }},
				base.Accordion{Children: []core.Node{
					base.AccordionItem{Value: "a", Children: []core.Node{
						base.AccordionHeader{TestID: "default-h", Children: []core.Node{base.AccordionTrigger{Children: []core.Node{core.Text{Content: "A"}}}}},
					}},
					base.AccordionItem{Value: "b", Children: []core.Node{
						base.AccordionHeader{TestID: "level-2-h", Level: 2, Children: []core.Node{base.AccordionTrigger{Children: []core.Node{core.Text{Content: "B"}}}}},
					}},
				}},
				base.Tree{Items: func() []base.TreeItem { return items }, DefaultExpanded: []string{"root"}, EstimatedSize: 24,
					Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}},
			}}
		}, nsgotest.Environment(env))
		field := app.Find("role:spinbutton Quantity")
		if field.Props.Role != core.RoleSpinButton {
			t.Fatalf("%v: role = %v, want RoleSpinButton", env.OS, field.Props.Role)
		}
		if v := field.Props.Value; !v.IsRange() || v.Min != 0 || v.Max != 20 || v.Now != 5 {
			t.Fatalf("%v: value = %+v, want range [0,20] now 5", env.OS, v)
		}
		app.AccessibilityAction("role:spinbutton Quantity", core.ActionIncrement)
		if got := app.Find("role:spinbutton Quantity").Props.Value.Now; got != 7 {
			t.Errorf("%v: after increment now = %v, want 7", env.OS, got)
		}
		app.AccessibilityAction("role:spinbutton Quantity", core.ActionDecrement)
		if got := app.Find("role:spinbutton Quantity").Props.Value.Now; got != 5 {
			t.Errorf("%v: after decrement now = %v, want 5", env.OS, got)
		}
		if got := app.Find("id:default-h").Props.Level; got != 3 {
			t.Errorf("%v: default AccordionHeader level = %d, want 3", env.OS, got)
		}
		if got := app.Find("id:level-2-h").Props.Level; got != 2 {
			t.Errorf("%v: explicit AccordionHeader level = %d, want 2", env.OS, got)
		}
		if got := app.Find("role:treeitem Root").Props.Level; got != 1 {
			t.Errorf("%v: root tree item level = %d, want 1", env.OS, got)
		}
		if got := app.Find("role:treeitem Leaf").Props.Level; got != 2 {
			t.Errorf("%v: child tree item level = %d, want 2", env.OS, got)
		}
	}
}

func TestRadioLabelAndHintFuncsUpdateInPlace(t *testing.T) {
	var groupLabel, label, hint *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		groupLabel = core.NewSignal(cx, "Plan")
		label, hint = core.NewSignal(cx, "Plan A"), core.NewSignal(cx, "Choose a plan")
		return base.RadioGroup{TestID: "group", LabelFunc: groupLabel.Get, Children: []core.Node{
			base.Radio{TestID: "radio", Style: core.Style{Height: core.Pt(20)}, LabelFunc: label.Get, HintFunc: hint.Get},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	groupBefore := app.Find("id:group").ID
	before := app.Find("id:radio").ID
	app.Focus("id:radio")
	app.Post(func() { groupLabel.Set("Subscription"); label.Set("Plan B"); hint.Set("Updated hint") })
	app.Settle()
	g := app.Find("id:group")
	if g.ID != groupBefore || g.Props.Label != "Subscription" {
		t.Fatalf("radio group after update = %+v on %v, want label Subscription on %v", g.Props, g.ID, groupBefore)
	}
	v := app.Find("id:radio")
	if v.ID != before || !v.Focused || v.Props.Label != "Plan B" || v.Props.Hint != "Updated hint" {
		t.Fatalf("radio after update = %+v focused=%v on %v, want updated props focused on %v", v.Props, v.Focused, v.ID, before)
	}
}

func TestToggleLabelAndHintFuncsUpdateInPlace(t *testing.T) {
	var label, hint *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		label, hint = core.NewSignal(cx, "Bold"), core.NewSignal(cx, "Toggle bold")
		return base.Toggle{TestID: "toggle", Style: core.Style{Width: core.Pt(40), Height: core.Pt(28)}, LabelFunc: label.Get, HintFunc: hint.Get}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	before := app.Find("id:toggle").ID
	app.Focus("id:toggle")
	app.Post(func() { label.Set("Gras"); hint.Set("Activer le gras") })
	app.Settle()
	v := app.Find("id:toggle")
	if v.ID != before || !v.Focused || v.Props.Label != "Gras" || v.Props.Hint != "Activer le gras" {
		t.Fatalf("toggle after update = %+v focused=%v on %v, want updated props focused on %v", v.Props, v.Focused, v.ID, before)
	}
}

func TestColorFieldRejectsNonFiniteHSBAndKeepsAreaThumbFinite(t *testing.T) {
	initial := core.Color(0x336699ff)
	var current *core.Signal[core.Color]
	changes := 0
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		current = core.NewSignal(cx, initial)
		return base.ColorPicker{
			Value: current.Get,
			OnChange: func(c core.Color, _ string) {
				changes++
				current.Set(c)
			},
			Children: []core.Node{
				base.ColorArea{
					TestID:     "area",
					Style:      core.Style{Width: core.Pt(100), Height: core.Pt(100)},
					ThumbStyle: core.Style{Width: core.Pt(10), Height: core.Pt(10)},
					Label:      "Color area",
				},
				base.ColorField{
					TestID: "field",
					Format: base.ColorFormatHSB,
					Style:  core.Style{Width: core.Pt(180), Height: core.Pt(28)},
				},
			},
		}
	}, nsgotest.Size(300, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()

	prevText := app.Find("id:field").Text
	prevThumb := app.Find("label:Color area").Frame.Origin
	for _, bad := range []string{
		"hsb(nan 50% 50%)",
		"hsb(inf 50% 50%)",
		"hsb(10 nan 50)",
		"hsb(10 50 50 / nan)",
	} {
		app.Clear("id:field")
		app.Type("id:field", bad)
		app.Submit("id:field")
		if got := current.Get(); got != initial {
			t.Fatalf("%q changed color to %#x, want %#x", bad, uint32(got), uint32(initial))
		}
		if got := app.Find("id:field").Text; got != prevText {
			t.Fatalf("%q left field showing %q, want %q", bad, got, prevText)
		}
		thumb := app.Find("label:Color area")
		x, y := float64(thumb.Frame.Origin.X), float64(thumb.Frame.Origin.Y)
		if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) || thumb.Frame.Origin != prevThumb {
			t.Fatalf("%q moved ColorArea thumb to %v, want finite %v", bad, thumb.Frame.Origin, prevThumb)
		}
		if now := float64(thumb.Props.Value.Now); math.IsNaN(now) || math.IsInf(now, 0) {
			t.Fatalf("%q produced non-finite ColorArea accessibility value %v", bad, now)
		}
	}
	if changes != 0 {
		t.Fatalf("OnChange ran %d times on non-finite HSB inputs, want 0", changes)
	}
}

func TestNumberInputStepperFocusesFieldWithHardwareKeyboard(t *testing.T) {
	for _, tc := range []struct {
		name      string
		env       core.Environment
		wantFocus bool
	}{
		{"tablet with hardware keyboard", core.Environment{OS: core.OSIOS, Idiom: core.IdiomTablet, HardwareKeyboard: true}, true},
		{"phone with hardware keyboard", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, HardwareKeyboard: true}, true},
		{"iOS on Mac idiom", core.Environment{OS: core.OSIOS, Idiom: core.IdiomMac}, true},
		{"phone without hardware keyboard", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := 5.0
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				v := core.NewSignal(cx, &start)
				return base.NumberInput{
					Label:           "Count",
					Value:           v.Get,
					OnChange:        v.Set,
					IncrementLabel:  "Increase",
					DecrementLabel:  "Decrease",
					IncrementButton: core.Text{Content: "+"},
					DecrementButton: core.Text{Content: "-"},
					Style:           core.Style{Width: core.Pt(160), Height: core.Pt(28)},
				}
			}, nsgotest.Environment(tc.env))
			app.Press("label:Increase")
			if got := app.Find("role:spinbutton Count").Focused; got != tc.wantFocus {
				t.Fatalf("after stepper press: focused=%v, want %v", got, tc.wantFocus)
			}
		})
	}
}

func TestBaseTextAndPartFuncTwinsUpdateInPlace(t *testing.T) {
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
	t.Run("combobox and color picker fields", func(t *testing.T) {
		var comboLabel, comboPlaceholder, clearLabel *core.Signal[string]
		var fieldLabel, fieldPlaceholder, areaLabel, swatchLabel *core.Signal[string]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			comboLabel = core.NewSignal(cx, "Assignee")
			comboPlaceholder = core.NewSignal(cx, "Pick someone")
			clearLabel = core.NewSignal(cx, "Clear assignee")
			fieldLabel = core.NewSignal(cx, "Hex color")
			fieldPlaceholder = core.NewSignal(cx, "#RRGGBB")
			areaLabel = core.NewSignal(cx, "Saturation and brightness")
			swatchLabel = core.NewSignal(cx, "Current color")
			chosen := []string{"a"}
			return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{
				base.Combobox{
					TestID:               "combo",
					Items:                func() []base.SelectItem { return []base.SelectItem{{Value: "a", Title: "Ada"}} },
					Value:                func() []string { return chosen },
					Cleanable:            true,
					ClearButton:          core.Text{Content: "×"},
					LabelFunc:            comboLabel.Get,
					PlaceholderFunc:      comboPlaceholder.Get,
					ClearButtonLabelFunc: clearLabel.Get,
				},
				base.ColorPicker{
					DefaultValue: core.RGB(0x336699),
					Children: []core.Node{
						base.ColorArea{TestID: "area", Style: core.Style{Width: core.Pt(60), Height: core.Pt(60)}, ThumbStyle: core.Style{Width: core.Pt(10), Height: core.Pt(10)}, LabelFunc: areaLabel.Get},
						base.ColorField{TestID: "hex", Style: core.Style{Width: core.Pt(120), Height: core.Pt(24)}, LabelFunc: fieldLabel.Get, PlaceholderFunc: fieldPlaceholder.Get},
						base.ColorSwatch{TestID: "swatch", Style: core.Style{Width: core.Pt(24), Height: core.Pt(24)}, LabelFunc: swatchLabel.Get},
					},
				},
			}}
		}, nsgotest.Size(400, 300), nsgotest.Environment(env))

		inputBefore := app.Find("role:combobox Assignee")
		clearBefore := app.Find("role:button Clear assignee")
		hexBefore := app.Find("id:hex")
		swatchBefore := app.Find("id:swatch")
		app.Focus("id:hex")

		app.Post(func() {
			comboLabel.Set("Responsable")
			comboPlaceholder.Set("Choisir")
			clearLabel.Set("Effacer")
			fieldLabel.Set("Couleur hex")
			fieldPlaceholder.Set("#RVB")
			areaLabel.Set("Saturation et luminosité")
			swatchLabel.Set("Couleur actuelle")
		})
		app.Settle()

		inputAfter := app.Find("role:combobox Responsable")
		if inputAfter.ID != inputBefore.ID || inputAfter.Input.Placeholder != "Choisir" {
			t.Fatalf("combobox input after update = %+v placeholder=%q on %v (was %v)", inputAfter.Props, inputAfter.Input.Placeholder, inputAfter.ID, inputBefore.ID)
		}
		if clearAfter := app.Find("role:button Effacer"); clearAfter.ID != clearBefore.ID {
			t.Fatalf("combobox clear button remounted: %v -> %v", clearBefore.ID, clearAfter.ID)
		}
		hexAfter := app.Find("id:hex")
		if hexAfter.ID != hexBefore.ID || !hexAfter.Focused || hexAfter.Props.Label != "Couleur hex" || hexAfter.Input.Placeholder != "#RVB" {
			t.Fatalf("color field after update = %+v placeholder=%q focused=%v on %v (was %v)", hexAfter.Props, hexAfter.Input.Placeholder, hexAfter.Focused, hexAfter.ID, hexBefore.ID)
		}
		app.Find("label:Saturation et luminosité")
		if swatchAfter := app.Find("id:swatch"); swatchAfter.ID != swatchBefore.ID || swatchAfter.Props.Label != "Couleur actuelle" {
			t.Fatalf("color swatch after update = %+v on %v (was %v)", swatchAfter.Props, swatchAfter.ID, swatchBefore.ID)
		}
	})

	t.Run("accordion, controls, calendar, pagination, and date presets", func(t *testing.T) {
		var accLabel, trigLabel, trigHint, panelLabel *core.Signal[string]
		var swHint, linkLabel, linkHint, incLabel, decLabel *core.Signal[string]
		var prevLabel, nextLabel, pageLabel, presetLabel, handleLabel *core.Signal[string]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			accLabel = core.NewSignal(cx, "FAQ")
			trigLabel = core.NewSignal(cx, "Billing")
			trigHint = core.NewSignal(cx, "Expand billing")
			panelLabel = core.NewSignal(cx, "Billing details")
			swHint = core.NewSignal(cx, "Toggles notifications")
			linkLabel = core.NewSignal(cx, "Docs")
			linkHint = core.NewSignal(cx, "Opens guide")
			incLabel = core.NewSignal(cx, "More")
			decLabel = core.NewSignal(cx, "Less")
			prevLabel = core.NewSignal(cx, "Prev")
			nextLabel = core.NewSignal(cx, "Next")
			pageLabel = core.NewSignal(cx, "Pages")
			presetLabel = core.NewSignal(cx, "Today")
			handleLabel = core.NewSignal(cx, "Resize panes")
			start := 2.0
			return core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
				base.Accordion{TestID: "acc", Value: func() []string { return []string{"a"} }, LabelFunc: accLabel.Get, Children: []core.Node{
					base.AccordionItem{Value: "a", Children: []core.Node{
						base.AccordionHeader{Children: []core.Node{
							base.AccordionTrigger{TestID: "trig", LabelFunc: trigLabel.Get, HintFunc: trigHint.Get, Children: []core.Node{core.Text{Content: "Trigger"}}},
						}},
						base.AccordionPanel{TestID: "panel", LabelFunc: panelLabel.Get, Children: []core.Node{core.Text{Content: "Body"}}},
					}},
				}},
				base.Switch{TestID: "sw", Style: core.Style{Width: core.Pt(36), Height: core.Pt(20)}, Label: "Alerts", HintFunc: swHint.Get},
				base.Link{TestID: "lnk", Href: "https://nsgo.dev", LabelFunc: linkLabel.Get, HintFunc: linkHint.Get, Children: []core.Node{core.Text{Content: "Docs"}}},
				base.NumberInput{TestID: "num", Value: func() *float64 { return &start }, IncrementLabelFunc: incLabel.Get, DecrementLabelFunc: decLabel.Get, IncrementButton: core.Text{Content: "+"}, DecrementButton: core.Text{Content: "-"}},
				base.Pagination{TestID: "pager", Page: func() int { return 2 }, TotalPages: func() int { return 5 }, LabelFunc: pageLabel.Get, PreviousLabelFunc: prevLabel.Get, NextLabelFunc: nextLabel.Get},
				base.Calendar{TestID: "cal", PreviousLabelFunc: prevLabel.Get, NextLabelFunc: nextLabel.Get},
				base.DatePicker{TestID: "dp", DefaultOpen: true, Presets: []base.DatePreset{{LabelFunc: presetLabel.Get, Value: base.DateValue{Start: base.NewDate(2026, 5, 1, base.TimeOfDay{})}}}},
				base.ResizablePanelGroup{TestID: "split", Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)}, HandleLabelFunc: handleLabel.Get, Panels: []base.ResizablePanel{{Children: []core.Node{core.Text{Content: "L"}}}, {Children: []core.Node{core.Text{Content: "R"}}}}},
			}}
		}, nsgotest.Size(600, 700), nsgotest.Environment(env))

		trigID := app.Find("id:trig").ID
		panelID := app.Find("id:panel").ID
		swID := app.Find("id:sw").ID
		lnkID := app.Find("id:lnk").ID
		handleID := app.Find("id:split-handle-0").ID
		app.Focus("id:trig")

		app.Post(func() {
			accLabel.Set("Questions")
			trigLabel.Set("Facturation")
			trigHint.Set("Ouvrir la facturation")
			panelLabel.Set("Détails")
			swHint.Set("Active les alertes")
			linkLabel.Set("Documentation")
			linkHint.Set("Ouvre le guide")
			incLabel.Set("Plus")
			decLabel.Set("Moins")
			prevLabel.Set("Précédent")
			nextLabel.Set("Suivant")
			pageLabel.Set("Pagination")
			presetLabel.Set("Aujourd'hui")
			handleLabel.Set("Redimensionner")
		})
		app.Settle()

		if got := app.Find("id:acc"); got.Props.Label != "Questions" {
			t.Fatalf("accordion label = %q, want Questions", got.Props.Label)
		}
		if trig := app.Find("id:trig"); trig.ID != trigID || !trig.Focused || trig.Props.Label != "Facturation" || trig.Props.Hint != "Ouvrir la facturation" {
			t.Fatalf("accordion trigger = %+v focused=%v id=%v (was %v)", trig.Props, trig.Focused, trig.ID, trigID)
		}
		if panel := app.Find("id:panel"); panel.ID != panelID || panel.Props.Label != "Détails" {
			t.Fatalf("accordion panel = %+v id=%v (was %v)", panel.Props, panel.ID, panelID)
		}
		if sw := app.Find("id:sw"); sw.ID != swID || sw.Props.Hint != "Active les alertes" {
			t.Fatalf("switch = %+v id=%v (was %v)", sw.Props, sw.ID, swID)
		}
		if lnk := app.Find("id:lnk"); lnk.ID != lnkID || lnk.Props.Label != "Documentation" || lnk.Props.Hint != "Ouvre le guide" {
			t.Fatalf("link = %+v id=%v (was %v)", lnk.Props, lnk.ID, lnkID)
		}
		app.Find("role:button Plus")
		app.Find("role:button Moins")
		if got := app.Find("id:pager"); got.Props.Label != "Pagination" {
			t.Fatalf("pagination label = %q, want Pagination", got.Props.Label)
		}
		app.Find("id:pager >> text:Précédent")
		app.Find("id:pager >> text:Suivant")
		app.Find("id:cal >> text:Précédent")
		app.Find("id:cal >> text:Suivant")
		app.Find("role:button Aujourd'hui")
		app.Find("text:Aujourd'hui")
		if h := app.Find("id:split-handle-0"); h.ID != handleID || h.Props.Label != "Redimensionner" {
			t.Fatalf("resize handle = %+v id=%v (was %v)", h.Props, h.ID, handleID)
		}
	})
}
