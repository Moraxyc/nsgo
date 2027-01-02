package ui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestFormRowTextColumnOptions(t *testing.T) {
	each(t, func(t *testing.T, env core.Environment) {
		var note *core.Signal[string]
		app, _ := start(t, env, func(cx *core.Scope) core.Node {
			note = core.NewSignal(cx, "Preparing")
			return core.View{Style: core.Style{Width: core.Pt(280)}, Children: []core.Node{
				FormRow{TestID: "row", Title: "First line\nSecond line\nThird line", TitleMaxLines: 1,
					Detail: "Details", MinHeight: 84, Leading: core.View{Style: core.Style{Width: core.Pt(24), Height: core.Pt(24)}},
					Control: core.Text{TestID: "control", Content: "Value"},
					Below:   core.Text{TestID: "below", ContentFunc: note.Get}},
				FormRow{TestID: "uncapped", Title: "First line\nSecond line\nThird line"},
			}}
		})
		row := app.Find("row")
		if row.Frame.Size.Height != 84 {
			t.Fatalf("row height = %v, want 84", row.Frame.Size.Height)
		}
		title := row.Children[1].Children[0].Children[0]
		if title.MaxLines != 1 || title.Frame.Size.Height >= app.Find("uncapped").Children[0].Children[0].Frame.Size.Height {
			t.Fatalf("title was not limited to one line: max %d, height %v", title.MaxLines, title.Frame.Size.Height)
		}
		below, detail, control := app.Find("below"), app.Find("text:Details"), app.Find("control")
		if below.Bounds().Origin.X != title.Bounds().Origin.X || below.Bounds().Origin.Y < detail.Bounds().Origin.Y+detail.Frame.Size.Height || below.Bounds().Origin.X+below.Frame.Size.Width > control.Bounds().Origin.X {
			t.Fatalf("below node is outside the text column: below %v, detail %v, control %v", below.Bounds(), detail.Bounds(), control.Bounds())
		}
		id := below.ID
		app.Post(func() { note.Set("Ready") })
		app.Settle()
		if below = app.Find("below"); below.Text != "Ready" || below.ID != id {
			t.Fatal("the below slot did not update in place")
		}
	})
}

func TestFormRowRadioUsesControlledGroupBehavior(t *testing.T) {
	headless(t)
	var choice *core.Signal[string]
	presses := 0
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		choice = core.NewSignal(cx, "a")
		row := func(name string, disabled bool) core.Node {
			return FormRow{TestID: name, Title: name, Role: core.RoleRadio, Checked: func() bool { return choice.Get() == name },
				Disabled: func() bool { return disabled }, OnPress: func() { presses++; choice.Set(name) }}
		}
		return base.RadioGroup{Label: "Plan", Children: []core.Node{FormSection{Children: []core.Node{row("a", false), row("off", true), row("b", false)}}}}
	})
	a, b := app.Find("a"), app.Find("b")
	if a.Props.Role != core.RoleRadio || !a.Props.Checked || !a.Props.Selected || a.Props.Label != "a" || b.Props.Checked {
		t.Fatalf("radio state = %+v, %+v", a.Props, b.Props)
	}
	app.Press("a")
	if !app.Find("off").Props.Disabled {
		t.Fatal("disabled radio did not report its state")
	}
	if presses != 0 {
		t.Fatal("checked radio invoked its action")
	}
	app.Press("b")
	if choice.GetUntracked() != "b" || presses != 1 || a.Props.Checked || !b.Props.Checked {
		t.Fatal("press did not update the controlled choice")
	}
	app.Key("Tab")
	if !b.Focused || !b.Props.Focusable || a.Props.Focusable {
		t.Fatal("the group did not enter at its checked row")
	}
	app.Key("up")
	if choice.GetUntracked() != "a" || !a.Focused || presses != 2 {
		t.Fatal("arrow navigation did not skip the disabled row and select a")
	}
}

func TestFormRowRadioTitleFuncUpdatesAccessibleName(t *testing.T) {
	headless(t)
	var title *core.Signal[string]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		title = core.NewSignal(cx, "Plan A")
		return base.RadioGroup{Children: []core.Node{
			FormRow{TestID: "radio", Role: core.RoleRadio, TitleFunc: title.Get, Checked: func() bool { return true }},
		}}
	})
	before := app.Find("id:radio").ID
	app.Post(func() { title.Set("Plan B") })
	app.Settle()
	v := app.Find("id:radio")
	if v.ID != before || v.Props.Label != "Plan B" {
		t.Fatalf("radio after title update = %+v on %v, want updated label on %v", v.Props, v.ID, before)
	}
}

// TestFormRowShortSideStaysWhole keeps the shorter of a row's text and its Value as wide as its words while the longer gives way, in each form of the row and in both directions, and lets two long ones share the row.
func TestFormRowShortSideStaysWhole(t *testing.T) {
	const (
		width = 366
		id    = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a6"
		words = "Up to 25 messages or 10 seconds, 5 retries, then to orders-failed"
	)
	value := func(s string) func() string { return func() string { return s } }
	press := func() {}
	rows := []struct {
		name string
		row  FormRow
		// short is the text that keeps its width and long the one that gives way; without short both do.
		short, long string
	}{
		{"short title", FormRow{Title: "版本", Value: value(id)}, "版本", id},
		{"short title pressed", FormRow{Title: "版本", Value: value(id), OnPress: press}, "版本", id},
		{"short title danger", FormRow{Title: "版本", Value: value(id), OnPress: press, Variant: FormRowDanger}, "版本", id},
		{"short title radio", FormRow{Title: "版本", Value: value(id), OnPress: press, Role: core.RoleRadio}, "版本", id},
		{"short title icon control", FormRow{Icon: lucide.Bell, Title: "版本", Value: value(id), OnPress: press,
			Control: core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(20)}}}, "版本", id},
		{"short value", FormRow{Title: "acme", Detail: words, Value: value("Worker")}, "Worker", words},
		{"short value pressed", FormRow{Title: "acme", Detail: words, Value: value("Worker"), OnPress: press}, "Worker", words},
		{"short value icon", FormRow{Icon: lucide.Bell, Title: words, Value: value("Worker"), OnPress: press}, "Worker", words},
		{"both long", FormRow{Title: words, Value: value(id)}, "", ""},
	}
	find := func(t *testing.T, row *nsgotest.View, text string) *nsgotest.View {
		t.Helper()
		for _, v := range views(row) {
			if v.Text == text {
				return v
			}
		}
		t.Fatalf("no text %q in the row", text)
		return nil
	}
	for _, rtl := range []bool{false, true} {
		direction, name := core.DirectionLTR, "ltr"
		if rtl {
			direction, name = core.DirectionRTL, "rtl"
		}
		t.Run(name, func(t *testing.T) {
			each(t, func(t *testing.T, e core.Environment) {
				app, _ := start(t, e, func(*core.Scope) core.Node {
					section := func(id string, w core.Points) core.Node {
						children := make([]core.Node, len(rows))
						for i, r := range rows {
							r.row.TestID = id + r.name
							children[i] = r.row
						}
						return core.View{Style: core.Style{Width: core.Pt(w), LayoutDirection: direction}, Children: []core.Node{FormSection{Children: children}}}
					}
					return core.Group{section("", width), section("wide ", 2000)}
				}, nsgotest.Size(2100, 2400))
				for _, r := range rows {
					row, wide := app.Find("id:"+r.name), app.Find("id:wide "+r.name)
					if row.Frame.Size.Width != width {
						t.Fatalf("%s: row is %v wide, want %v", r.name, row.Frame.Size.Width, width)
					}
					if r.short == "" {
						title, val := find(t, row, words), find(t, row, id)
						if d := title.Frame.Size.Width - val.Frame.Size.Width; d < -1 || d > 1 {
							t.Errorf("%s: %v beside %v, want the row shared", r.name, title.Frame.Size.Width, val.Frame.Size.Width)
						}
						continue
					}
					short, long := find(t, row, r.short), find(t, row, r.long)
					want := find(t, wide, r.short).Frame.Size
					if r.short == "Worker" && short.Frame.Size != want {
						t.Errorf("%s: %q is %v, want its %v", r.name, r.short, short.Frame.Size, want)
					}
					if r.short != "Worker" && short.Frame.Size.Height != want.Height {
						t.Errorf("%s: %q is %v tall, want one line's %v", r.name, r.short, short.Frame.Size.Height, want.Height)
					}
					if long.Frame.Size.Width >= find(t, wide, r.long).Frame.Size.Width || long.Frame.Size.Width < width/2 {
						t.Errorf("%s: the long side is %v wide, want what the short one leaves", r.name, long.Frame.Size.Width)
					}
					if title, val := find(t, row, r.row.Title).Bounds(), find(t, row, r.row.Value()).Bounds(); rtl != (val.Origin.X < title.Origin.X) {
						t.Errorf("%s: title at %v, value at %v", r.name, title, val)
					}
				}
			})
		})
	}
}

// TestFormRowTextColumnFillsBesideValue keeps the text column as wide as the row leaves it beside a Value, so a bar Below spans it and the Value sits at the row's end.
func TestFormRowTextColumnFillsBesideValue(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(320)}, Children: []core.Node{
				FormRow{TestID: "row", Title: "Disk", Value: func() string { return "40%" }, Below: core.View{TestID: "bar", Style: core.Style{Height: core.Pt(4)}}},
			}}
		})
		row, bar, value := app.Find("row").Bounds(), app.Find("bar").Bounds(), app.Find("text:40%").Bounds()
		if end := row.Origin.X + row.Size.Width - formRowPad; value.Origin.X+value.Size.Width != end {
			t.Fatalf("value ends at %v, want the row's end %v", value.Origin.X+value.Size.Width, end)
		}
		if bar.Origin.X != row.Origin.X+formRowPad || bar.Origin.X+bar.Size.Width != value.Origin.X-formRowGap {
			t.Fatalf("bar = %v, want from the row's start to the value at %v", bar, value)
		}
	})
}

// TestFormRowStyle merges Style over a plain, a pressable and a radio row's, whose hover, press and checked fills are the app's.
func TestFormRowStyle(t *testing.T) {
	const hover, press, checked = core.Color(0xfff0f0f0), core.Color(0xffe0e0e0), core.Color(0xffece9fb)
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		style := core.Style{MinHeight: core.Pt(52), Hover: &core.Style{Background: hover}, Active: &core.Style{Background: press}, Checked: &core.Style{Background: checked}}
		return FormSection{Children: []core.Node{
			FormRow{TestID: "plain", Title: "Plain", Style: core.Style{MinHeight: core.Pt(52)}},
			FormRow{TestID: "press", Title: "Press", OnPress: func() {}, Style: style},
			FormRow{TestID: "radio", Title: "Radio", Role: core.RoleRadio, Checked: func() bool { return true }, Style: style},
			FormRow{TestID: "default", Title: "Default", OnPress: func() {}},
		}}
	})
	fill := func(id string) core.Color { return app.Find(id).Style.Background }
	for _, id := range []string{"plain", "press", "radio"} {
		if got := app.Find(id).Frame.Size.Height; got != 52 {
			t.Errorf("%s's height = %v, want Style's 52", id, got)
		}
	}
	if fill("radio") != checked || fill("press") != 0 {
		t.Errorf("fills = %x checked, %x at rest", fill("radio"), fill("press"))
	}
	app.Hover("press")
	if fill("press") != hover {
		t.Errorf("fill under the pointer = %x, want %x", fill("press"), hover)
	}
	app.PressDown("press")
	if fill("press") != press {
		t.Errorf("fill while pressed = %x, want %x", fill("press"), press)
	}
	app.PressUp("press")
	app.Hover("default")
	if fill("default") != 0 {
		t.Errorf("a row without a Style shows %x under the pointer", fill("default"))
	}
}

// TestFormRowLook gives a row's icon tile, its icon and its value the colors and type the app sets, the same in ui's look and with iOS's measures.
func TestFormRowLook(t *testing.T) {
	headless(t)
	green, red, white := core.RGB(0x00ff00), core.RGB(0xff0000), core.RGB(0xffffff)
	for _, env := range []core.Environment{desktopEnv, iosEnv} {
		var shown Palette
		app := startSystem(t, env, func(cx *core.Scope) core.Node {
			colors := ColorsOf(cx)
			shown = core.Untracked(cx, colors.Now)
			return FormSection{Style: core.Style{Width: core.Pt(360)}, Children: []core.Node{
				FormRow{TestID: "plain", Icon: lucide.Bell, Title: "Alerts"},
				FormRow{TestID: "danger", Icon: lucide.Bell, Title: "Delete", Variant: FormRowDanger},
				FormRow{TestID: "tile", Icon: lucide.Bell, TileColor: green, Title: "Devices", Value: func() string { return "a1b2c3" },
					ValueStyle: core.Style{FontFamily: Mono, FontSize: 15, Color: red}},
				FormRow{TestID: "ink", Icon: lucide.Bell, TileColor: green, IconColor: red, Title: "Android"},
			}}
		})
		for id, want := range map[string][2]core.Color{"plain": {shown.AccentFill, shown.OnAccent}, "danger": {shown.Danger, shown.OnAccent}, "tile": {green, white}, "ink": {green, red}} {
			tile := app.Find("id:" + id).Children[0]
			drawn := slices.ContainsFunc(tile.Children[0].Ops, func(op driver.DrawOp) bool { return op.Color == want[1] })
			if tile.Style.Background != want[0] || !drawn {
				t.Errorf("%s: the tile of %s is %x, and its icon in %x is %v", env.OS, id, tile.Style.Background, want[1], drawn)
			}
		}
		if v := app.Find("text:a1b2c3").TextStyle; v.Color != red || v.Font.Size != 15 || v.Font.Family != Mono {
			t.Errorf("%s: the value is %+v", env.OS, v)
		}
	}
}

// TestFormRowAccessory ends a row in its chevron, the arrow out of the app or nothing, SF Symbols with iOS's measures and icons in ui's look.
func TestFormRowAccessory(t *testing.T) {
	headless(t)
	press := func() {}
	for name, c := range map[string]struct {
		row    FormRow
		mark   func() *core.SVG
		symbol string
	}{
		"plain":             {FormRow{}, nil, ""},
		"pressable":         {FormRow{OnPress: press}, lucide.ChevronRight, "chevron.forward"},
		"action":            {FormRow{OnPress: press, Variant: FormRowAccent}, nil, ""},
		"radio":             {FormRow{OnPress: press, Role: core.RoleRadio}, nil, ""},
		"external":          {FormRow{OnPress: press, Accessory: FormRowAccessoryExternal}, lucide.ArrowUpRight, "arrow.up.forward"},
		"external action":   {FormRow{OnPress: press, Variant: FormRowAccent, Accessory: FormRowAccessoryExternal}, lucide.ArrowUpRight, "arrow.up.forward"},
		"without accessory": {FormRow{OnPress: press, Accessory: FormRowAccessoryNone}, nil, ""},
	} {
		c.row.Title, c.row.TestID = "Row", "row"
		c.row.Icon, c.row.Symbol = lucide.Bell, "bell.fill"
		for _, env := range []core.Environment{desktopEnv, iosEnv} {
			var tile, end *core.Icon
			startSystem(t, env, func(cx *core.Scope) core.Node {
				var children []core.Node
				row := c.row.Render(cx)
				if cell, ok := row.(core.SystemListRow); ok {
					row = cell.Else(cx)
				}
				switch n := row.(type) {
				case core.View:
					children = n.Children
				case base.Button:
					children = n.Children
				case base.Radio:
					children = n.Children
				}
				icon := children[0].(core.View).Children[0].(core.Icon)
				tile = &icon
				if mark, ok := children[len(children)-1].(core.Icon); ok {
					end = &mark
				}
				return core.View{}
			})
			symbol := func(i *core.Icon) string {
				if i == nil || i.Symbol == nil {
					return ""
				}
				return i.Symbol.Name
			}
			wantTile, wantEnd := "", ""
			if env.OS == core.OSIOS {
				wantTile, wantEnd = "bell.fill", c.symbol
			}
			if got := symbol(tile); got != wantTile {
				t.Errorf("%s on %s: the tile shows the symbol %q, want %q", name, env.OS, got, wantTile)
			}
			if (end != nil) != (c.mark != nil) || end != nil && (end.SVGFunc() != c.mark() || symbol(end) != wantEnd) {
				t.Errorf("%s on %s ends in %+v, want the symbol %q", name, env.OS, end, wantEnd)
			}
		}
	}
}

// wideControl is three segments' width, wider than a narrow page leaves beside the words.
func wideControl(width core.Points) core.Node {
	return core.View{TestID: "control", Style: core.Style{Width: core.Pt(width), Height: core.Pt(28)}}
}

// TestFormRowWrapsAWideControl puts a Control that leaves the words no room under them, at their start and inside the row, and keeps it beside them where they have it as a row that never wraps does.
func TestFormRowWrapsAWideControl(t *testing.T) {
	const title, detail = "Default permission mode", "What a new session may do before it asks."
	press, value := func() {}, func() string { return "Ask" }
	rows := map[string]FormRow{
		"plain":     {Title: title, Detail: detail},
		"icon":      {Icon: lucide.Bell, Title: title, Detail: detail},
		"pressable": {Icon: lucide.Bell, Title: title, Detail: detail, OnPress: press},
		"radio":     {Title: title, Detail: detail, OnPress: press, Role: core.RoleRadio},
		"radio icon": {Icon: lucide.Bell, Title: title, Detail: detail, OnPress: press, Role: core.RoleRadio, Accessory: FormRowAccessoryCheck,
			Checked: func() bool { return true }},
		"value": {Title: title, Value: value},
		"below": {Title: "Mode", Below: core.View{Style: core.Style{Height: core.Pt(4)}}},
	}
	const wrapped, beside, page, short = "wrapped ", "beside ", 340, 180
	widths := []core.Points{440, 700, 2000}
	for _, direction := range []core.LayoutDirection{core.DirectionLTR, core.DirectionRTL} {
		each(t, func(t *testing.T, e core.Environment) {
			app, _ := start(t, e, func(*core.Scope) core.Node {
				var out []core.Node
				at := func(id string, width core.Points, control core.Points, row FormRow) {
					row.TestID, row.Control = id, wideControl(control)
					out = append(out, core.View{Style: core.Style{Width: core.Pt(width), LayoutDirection: direction}, Children: []core.Node{FormSection{Children: []core.Node{row}}}})
				}
				for name, row := range rows {
					at(wrapped+name, page, 260, row)
					at("over "+name, page, 900, row)
					flat := row
					flat.Style.Wrap = core.NoWrap
					for _, w := range widths {
						at(fmt.Sprint(beside, name, w), w, short, row)
						at(fmt.Sprint("flat ", name, w), w, short, flat)
					}
				}
				// A row as wide as its content.
				tight := core.Style{Direction: core.Row, AlignSelf: core.AlignStart, LayoutDirection: direction}
				out = append(out, core.View{Style: tight, Children: []core.Node{FormRow{TestID: "tight", Title: title, Control: wideControl(260)}}},
					core.View{Style: tight, Children: []core.Node{FormRow{TestID: "flat tight", Title: title, Control: wideControl(260), Style: core.Style{Wrap: core.NoWrap}}}})
				return core.Group(out)
			}, nsgotest.Size(2100, 9000))
			text := func(id, text string) core.Bounds { return app.Find(fmt.Sprintf("id:%s >> text:%s", id, text)).Bounds() }
			control := func(id string) core.Bounds { return app.Find(fmt.Sprintf("id:%s >> id:control", id)).Bounds() }
			line := text("flat plain2000", title).Size.Height
			for name, row := range rows {
				id := wrapped + name
				words, under, in := text(id, row.Title), control(id), app.Find("id:"+id).Bounds()
				if words.Size.Height != line {
					t.Errorf("%s: the title is %v tall, want one line's %v", id, words.Size.Height, line)
				}
				if bottom := words.Origin.Y + words.Size.Height; under.Origin.Y < bottom || under.Origin.Y+under.Size.Height > in.Origin.Y+in.Size.Height {
					t.Errorf("%s: the control at %v is not between the title at %v and the end of the row at %v", id, under, words, in)
				}
				start, end := words.Origin.X, under.Origin.X
				if direction == core.DirectionRTL {
					start, end = start+words.Size.Width, end+under.Size.Width
				}
				if start != end {
					t.Errorf("%s: the control starts at %v, the title at %v", id, end, start)
				}
				if row.Detail != "" {
					if d := text(id, detail); under.Origin.Y < d.Origin.Y+d.Size.Height || d.Size.Width < 200 {
						t.Errorf("%s: the detail at %v is over the control at %v or narrow", id, d, under)
					}
				}
				holder := app.Find("id:over " + name + " >> id:control").Parent.Bounds()
				if over := app.Find("id:over " + name).Bounds(); holder.Origin.X < over.Origin.X || holder.Origin.X+holder.Size.Width > over.Origin.X+over.Size.Width {
					t.Errorf("%s: a control wider than the page has %v of the row at %v", name, holder, over)
				}
				for _, w := range widths {
					got, want := fmt.Sprint(beside, name, w), fmt.Sprint("flat ", name, w)
					g, f := app.Find("id:"+got).Bounds(), app.Find("id:"+want).Bounds()
					same := func(what string, a, b core.Bounds) {
						a.Origin.X, a.Origin.Y, b.Origin.X, b.Origin.Y = a.Origin.X-g.Origin.X, a.Origin.Y-g.Origin.Y, b.Origin.X-f.Origin.X, b.Origin.Y-f.Origin.Y
						if a != b {
							t.Errorf("%s: %s at %v, want %v", got, what, a, b)
						}
					}
					same("the row", g, f)
					same("the title", text(got, row.Title), text(want, row.Title))
					same("the control", control(got), control(want))
					if row.Detail != "" {
						same("the detail", text(got, detail), text(want, detail))
					}
					if row.Value != nil {
						same("the value", text(got, "Ask"), text(want, "Ask"))
					}
				}
			}
			if got, want := app.Find("id:tight").Frame.Size, app.Find("id:flat tight").Frame.Size; got != want {
				t.Errorf("a row as wide as its content is %v, want %v", got, want)
			}
		})
	}
}
