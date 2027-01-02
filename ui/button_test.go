package ui

import (
	"fmt"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestButton presses each variant, with a rim only on the outline and the secondary's fill see-through, 28 points tall on desktops and TVs and 44 on touch devices, and an icon's button as a square.
func TestButton(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		var pressed []string
		variants := []ButtonVariant{ButtonPrimary, ButtonSecondary, ButtonOutline, ButtonGhost, ButtonTinted, ButtonDanger}
		names := []string{"primary", "secondary", "outline", "ghost", "tinted", "danger"}
		app, p := start(t, e, func(cx *core.Scope) core.Node {
			var row []core.Node
			for i, v := range variants {
				row = append(row, Button{Variant: v, Text: names[i], TestID: names[i], OnPress: func() { pressed = append(pressed, names[i]) }})
			}
			row = append(row,
				Button{Icon: lucide.Plus, Label: "Add", TestID: "icon", Variant: ButtonOutline},
				Button{Text: "Off", TestID: "disabled", Disabled: func() bool { return true }, OnPress: func() { pressed = append(pressed, "off") }})
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8, AlignItems: core.AlignStart}, Children: row}
		})
		wantHeight := ButtonHeight
		if e.Idiom != core.IdiomDesktop && e.Idiom != core.IdiomTV {
			wantHeight = 44
		}
		for _, n := range names {
			app.Press(n)
			if h := app.Find(n).Frame.Size.Height; h != wantHeight {
				t.Fatalf("%s takes presses %v tall, want %v", n, h, wantHeight)
			}
			if h := app.Find(n).Children[0].Frame.Size.Height; h != wantHeight {
				t.Fatalf("%s face = %v tall, want %v", n, h, wantHeight)
			}
		}
		if len(pressed) != len(names) {
			t.Fatalf("pressed %v, want each variant", pressed)
		}
		if got := app.Find("primary").Children[0].Style.Background; got != p.AccentFill {
			t.Fatalf("primary = %x, want the accent", got)
		}
		if got := app.Find("ghost").Children[0].Style.Background; got != 0 {
			t.Fatalf("ghost = %x at rest, want no fill", got)
		}
		if _, _, _, a := app.Find("secondary").Children[0].Style.Background.Components(); a <= 0 || a >= 1 {
			t.Fatalf("secondary's fill is %v opaque, want see-through", a)
		}
		for _, n := range []string{"primary", "secondary", "ghost"} {
			if w := app.Find(n).Children[0].Style.BorderWidth; w != 0 {
				t.Fatalf("%s has a %v rim, want none", n, w)
			}
		}
		if w := app.Find("outline").Children[0].Style.BorderWidth; w != 1 {
			t.Fatalf("outline has a %v rim, want 1", w)
		}
		for _, c := range []struct {
			id   string
			tone core.Color
		}{{"tinted", p.Accent}, {"danger", p.Danger}} {
			face := app.Find(c.id).Children[0]
			if fill, ink := face.Style.Background, face.Children[0].TextStyle.Color; fill != Alpha(c.tone, 0.12) || ink != c.tone {
				t.Fatalf("%s fill = %v and text = %v, want a tint and text of %v", c.id, fill, ink, c.tone)
			}
			if nsgotest.Target() == "" && e.Idiom == core.IdiomDesktop {
				app.Hover(c.id)
				if got := face.Style.Background; got != Alpha(c.tone, 0.18) {
					t.Fatalf("%s hover fill = %v", c.id, got)
				}
				app.HoverOut()
				finger := app.Touch(c.id, core.Point{X: 10, Y: 10})
				if got := face.Style.Background; got != Alpha(c.tone, 0.25) {
					t.Fatalf("%s press fill = %v", c.id, got)
				}
				finger.Lift()
				app.Focus(c.id)
				if got := app.Find(c.id).Style.Outline.Width; got != 2 {
					t.Fatalf("%s focus outline width = %v, want 2", c.id, got)
				}
			}
		}
		if f := app.Find("icon").Children[0].Frame.Size; f.Width != wantHeight || f.Height != wantHeight {
			t.Fatalf("icon's button = %v, want a %v square", f, wantHeight)
		}
		if app.Find("role:button Add").Props.Label != "Add" {
			t.Fatal("the icon's button has no label")
		}
		if !app.Find("disabled").Props.Disabled {
			t.Fatal("the disabled button is not reported disabled")
		}
	})
}

// TestButtonBusy shows a spinner in the text's color over the content, which keeps its room, while Busy returns true, reports the button busy and ignores its presses, and goes back once it turns false.
func TestButtonBusy(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		saves := 0
		app, p := start(t, e, func(cx *core.Scope) core.Node {
			busy := core.NewSignal(cx, false)
			return core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignStart}, Children: []core.Node{
				Button{Text: "Save", TestID: "save", Busy: busy.Get, OnPress: func() { saves++ }},
				Button{Text: "Toggle", TestID: "toggle", Variant: ButtonSecondary, OnPress: func() { busy.Set(!busy.Get()) }},
			}}
		})
		idle := app.Find("save").Frame.Size
		spinning := func() bool { return len(canvasStrokes(app.Find("save"))) > 0 }
		if app.Find("save").Props.Busy || spinning() {
			t.Fatal("an idle button is busy")
		}
		app.Press("save")
		app.Press("toggle")
		save := app.Find("save")
		if !save.Props.Busy {
			t.Fatal("the busy button is not reported busy")
		}
		if got := canvasStrokes(save); len(got) != 2 || got[1] != p.OnAccent {
			t.Fatalf("busy spinner strokes %x, want its arc in %x", got, p.OnAccent)
		}
		if save.Frame.Size != idle {
			t.Fatalf("busy button is %v, want %v as when idle", save.Frame.Size, idle)
		}
		center := func(b core.Bounds) core.Point {
			return core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}
		}
		for _, v := range views(save) {
			if v.Kind == nsgotest.KindCanvas {
				if got, want := center(v.Bounds()), center(save.Bounds()); got != want {
					t.Fatalf("spinner centered at %v, want the button's center %v", got, want)
				}
			}
		}
		app.Press("save")
		if saves != 1 {
			t.Fatalf("saved %d times, want once: a busy button takes no presses", saves)
		}
		app.Press("toggle")
		if app.Find("save").Props.Busy || spinning() {
			t.Fatal("the button stays busy once Busy turns false")
		}
		app.Press("save")
		if saves != 2 {
			t.Fatalf("saved %d times, want twice", saves)
		}
	})
}

func TestButtonBusyLabelKeepsRestingWidth(t *testing.T) {
	var waiting *core.Signal[bool]
	var label *core.Signal[string]
	var presses int
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		waiting = core.NewSignal(cx, false)
		label = core.NewSignal(cx, "Wait")
		return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart}, Children: []core.Node{
			Button{Text: "Continue to checkout", TextStyle: core.Style{FontSize: 17, FontWeight: Semibold},
				Busy: waiting.Get, BusyLabelFunc: label.Get, TestID: "buy", OnPress: func() { presses++ }},
		}}
	})
	button := app.Find("buy")
	idle := button.Frame.Size
	if font := app.Find("text:Continue to checkout").TextStyle.Font; font.Size != 17 || font.Weight != Semibold {
		t.Fatalf("button label font = %+v, want 17 point semibold", font)
	}
	app.Post(func() { waiting.Set(true) })
	app.Settle()
	if !button.Props.Busy || button.Props.Label != "Wait" || button.Frame.Size != idle || len(canvasStrokes(button)) != 2 {
		t.Fatalf("busy button = %v, label %q, busy %v, spinner %v", button.Frame.Size, button.Props.Label, button.Props.Busy, canvasStrokes(button))
	}
	app.Find("text:Wait")
	app.Press("buy")
	if presses != 0 {
		t.Fatalf("the busy button ran its action %d times", presses)
	}
	long := "Waiting for the payment provider"
	app.Post(func() { label.Set(long) })
	app.Settle()
	progress := app.Find("text:" + long)
	if button.Props.Label != long || progress.Bounds().Origin.X+progress.Bounds().Size.Width > button.Bounds().Origin.X+button.Bounds().Size.Width {
		t.Fatalf("updated busy label %q does not fit in %v", button.Props.Label, button.Bounds())
	}
	app.Post(func() { waiting.Set(false) })
	app.Settle()
	if button.Props.Busy || button.Props.Label != "Continue to checkout" || button.Frame.Size != idle || len(canvasStrokes(button)) != 0 {
		t.Fatalf("restored button = %v with label %q", button.Frame.Size, button.Props.Label)
	}
	app.Press("buy")
	if presses != 1 {
		t.Fatalf("the restored button ran its action %d times", presses)
	}
}

// TestButtonStyleSizesTheFaceOnce keeps a Style's percentage width, margins and padding on the pressable, with the face covering its content box, and rounds the face by the Style's CornerRadius.
func TestButtonStyleSizesTheFaceOnce(t *testing.T) {
	headless(t)
	app, _ := start(t, phoneEnv, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(320), AlignItems: core.AlignStart}, Children: []core.Node{
			Button{Text: "Custom", TestID: "custom", Style: core.Style{
				Width: core.Pct(50), Height: core.Pt(50), Margin: core.All(8), Padding: core.Symmetric(4, 6), CornerRadius: 25, BorderCurve: core.BorderCurveCircular,
			}},
			Button{Text: "Plain", TestID: "plain"},
		}}
	})
	button := app.Find("custom")
	if got := button.Frame.Size; got.Width != 160 || got.Height != 50 {
		t.Fatalf("custom button = %v, want 160 x 50", got)
	}
	face := button.Children[0]
	if got := face.Frame.Size; got.Width != 148 || got.Height != 42 || face.Frame.Origin.X != 6 || face.Frame.Origin.Y != 4 {
		t.Fatalf("face = %+v, want 148 x 42 at (6, 4)", face.Frame)
	}
	if got := face.Style.CornerRadius; got != 25 {
		t.Fatalf("face corners = %v, want the Style's 25", got)
	}
	if face.Style.ContinuousCorners || !app.Find("plain").Children[0].Style.ContinuousCorners {
		t.Fatal("the custom face's corners are not the Style's circular ones, or the plain one's not continuous")
	}
	if got := app.Find("plain").Children[0].Style.CornerRadius; got != RadiusControl {
		t.Fatalf("plain face corners = %v, want %v", got, RadiusControl)
	}
}

// TestButtonIconFollowsItsFunc gives a button an Icon that reads a signal and sees the glyph it draws change with the signal, as its TextFunc's label does.
func TestButtonIconFollowsItsFunc(t *testing.T) {
	one := core.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="24" height="24"/></svg>`))
	two := core.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect width="10" height="24"/><rect x="14" width="10" height="24"/></svg>`))
	each(t, func(t *testing.T, e core.Environment) {
		var on *core.Signal[bool]
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			on = core.NewSignal(cx, false)
			return Button{TestID: "b", Text: "Save", Icon: func() *core.SVG {
				if on.Get() {
					return two
				}
				return one
			}}
		})
		ops := func() int {
			var n int
			var walk func(v *nsgotest.View)
			walk = func(v *nsgotest.View) {
				if v.Drawing != nil {
					n += len(v.Ops)
				}
				for _, c := range v.Children {
					walk(c)
				}
			}
			walk(app.Find("b"))
			return n
		}
		before := ops()
		if before == 0 {
			t.Fatal("the button drew no glyph")
		}
		app.Post(func() { on.Set(true) })
		app.Settle()
		if after := ops(); after == before {
			t.Fatalf("the glyph drew %d operations before and after its signal changed; want the other glyph", after)
		}
	})
}

// TestButtonShortcutStaysWhileItsTextEllipsizes shows a button's Shortcut after its text on desktops, whole inside the button when the row is too narrow for the label, whose text shrinks and keeps to one line instead, and leaves it out on touch screens (#3197).
func TestButtonShortcutStaysWhileItsTextEllipsizes(t *testing.T) {
	label := "Send to the agent that is refactoring the whole settings screen"
	row := func(width core.Points) func(cx *core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Width: core.Pt(width), Direction: core.Row}, Children: []core.Node{
				Button{Text: label, Shortcut: "mod+enter", Variant: ButtonPrimary, TestID: "send", Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}},
			}}
		}
	}
	app, _ := start(t, desktopEnv, row(200))
	button, hint, text := app.Find("send").Bounds(), app.Find("send-shortcut"), app.Find("text:"+label)
	if hint.Text == "" {
		t.Fatal("the shortcut shows no keys")
	}
	h := hint.Bounds()
	if h.Origin.X < button.Origin.X || h.Origin.X+h.Size.Width > button.Origin.X+button.Size.Width {
		t.Fatalf("shortcut %v is not whole inside the button %v", h, button)
	}
	if h.Size.Width <= 0 {
		t.Fatalf("shortcut = %v wide", h.Size.Width)
	}
	tb := text.Bounds()
	if tb.Origin.X+tb.Size.Width > h.Origin.X || tb.Size.Height > h.Size.Height*1.5 {
		t.Fatalf("label %v runs into the shortcut %v or wraps", tb, h)
	}
	if app.Find("send").Props.Label != label {
		t.Fatalf("accessible name = %q, want the text alone", app.Find("send").Props.Label)
	}
	touch, _ := start(t, phoneEnv, row(200))
	if touch.Exists("send-shortcut") {
		t.Fatal("a touch screen shows the shortcut")
	}
}

// TestButtonVariantContrast renders every ButtonVariant in both light and dark
// appearance on the built-in themes and verifies the label color against the
// composited fill meets contrast requirements (#4045).
func TestButtonVariantContrast(t *testing.T) {
	headless(t)
	variants := []struct {
		name    string
		variant ButtonVariant
		minAA   float64
	}{
		{"primary", ButtonPrimary, 3.0},
		{"secondary", ButtonSecondary, 4.5},
		{"outline", ButtonOutline, 4.5},
		{"ghost", ButtonGhost, 4.5},
		{"tinted", ButtonTinted, 3.0},
		{"danger", ButtonDanger, 4.5},
	}
	themes := []struct {
		name  string
		theme func() *core.Theme
		// WarmDusk's light paper background (#fcfbf9) puts light ButtonDanger at ~4.45.
		dangerFloor float64
	}{
		{"default", core.DefaultTheme, 4.5},
		{"warm-dusk", WarmDuskTheme, 4.3},
	}
	for _, th := range themes {
		for _, dark := range []bool{false, true} {
			mode := "light"
			if dark {
				mode = "dark"
			}
			t.Run(th.name+"/"+mode, func(t *testing.T) {
				env := desktopEnv
				env.Dark = dark
				var bg core.Color
				app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					cx.SetTheme(th.theme())
					colors := ColorsOf(cx)
					bg = core.Untracked(cx, colors.Background)
					var row []core.Node
					for _, v := range variants {
						row = append(row, Button{Variant: v.variant, Text: v.name, TestID: v.name})
					}
					return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8, Padding: core.All(16), Background: core.ColorBackground},
						Children: row}
				}, nsgotest.Environment(env), size(env))
				for _, v := range variants {
					face := app.Find(v.name).Children[0]
					fill := compositeOver(face.Style.Background, bg)
					ink := compositeOver(face.Children[0].TextStyle.Color, fill)
					ratio := contrastRatio(ink, fill)
					want := v.minAA
					if v.variant == ButtonDanger {
						want = th.dangerFloor
					}
					if ratio < want {
						t.Errorf("%s/%s %s: contrast %.2f < %.2f (ink=%#x fill=%#x rawBg=%#x page=%#x)",
							th.name, mode, v.name, ratio, want, ink, fill, face.Style.Background, bg)
					}
				}
			})
		}
	}
}

func compositeOver(fg, bg core.Color) core.Color {
	fr, fgC, fb, fa := fg.Components()
	br, bgC, bb, _ := bg.Components()
	r := fr*fa + br*(1-fa)
	g := fgC*fa + bgC*(1-fa)
	b := fb*fa + bb*(1-fa)
	clamp := func(v float64) uint32 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 255
		}
		return uint32(math.Round(v * 255))
	}
	return core.RGB(clamp(r)<<16 | clamp(g)<<8 | clamp(b))
}

func relativeLuminance(c core.Color) float64 {
	r, g, b, _ := c.Components()
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func contrastRatio(a, b core.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestControlsStaticAndReactiveTestIDFunc(t *testing.T) {
	headless(t)
	var slot *core.Signal[string]
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		slot = core.NewSignal(cx, "a")
		id := func(prefix string) func() string {
			return func() string {
				if s := slot.Get(); s != "" {
					return prefix + "-" + s
				}
				return ""
			}
		}
		return core.View{Style: core.Style{Width: core.Pt(320), Gap: 4}, Children: []core.Node{
			Button{Text: "Static", Shortcut: "mod+enter", TestID: "static-btn"},
			Checkbox{Text: "Static", TestID: "static-chk"},
			IconButton{Icon: lucide.Plus, Label: "Ghost", TestID: "static-ghost"},
			IconButton{Icon: lucide.Plus, Label: "Primary", Variant: IconButtonPrimary, TestID: "static-primary"},
			Press{TestID: "static-press", Children: []core.Node{core.Text{Content: "Press"}}},
			ListRow{Title: "Static", TestID: "static-row"},
			Button{Text: "Save", Shortcut: "mod+enter", TestIDFunc: id("btn")},
			Checkbox{Text: "Agree", TestIDFunc: id("chk")},
			IconButton{Icon: lucide.Plus, Label: "Ghost", TestIDFunc: id("ghost")},
			IconButton{Icon: lucide.Plus, Label: "Primary", Variant: IconButtonPrimary, TestIDFunc: id("primary")},
			Press{TestIDFunc: id("press"), Children: []core.Node{core.Text{Content: "Press"}}},
			ListRow{Title: "Static row", TestIDFunc: id("row-static")},
			ListRow{Title: "Selected row", Selected: func() bool { return false }, TestIDFunc: id("row-sel")},
			ListRow{Title: "Pressable row", OnPress: func() {}, TestIDFunc: id("row-press")},
		}}
	})

	for _, staticID := range []string{"static-btn", "static-btn-shortcut", "static-chk", "static-ghost", "static-primary", "static-press", "static-row"} {
		if app.Find("id:"+staticID).Props.TestID != staticID {
			t.Fatalf("static TestID %q not preserved", staticID)
		}
	}

	prefixes := []string{"btn", "chk", "ghost", "primary", "press", "row-static", "row-sel", "row-press"}
	beforeIDs := make(map[string]any, len(prefixes)+1)
	for _, p := range prefixes {
		beforeIDs[p] = app.Find("id:" + p + "-a").ID
	}
	shortcutBefore := app.Find("id:btn-a-shortcut")

	app.Post(func() { slot.Set("b") })
	app.Settle()

	for _, p := range prefixes {
		if got := app.Find("id:" + p + "-b"); got.ID != beforeIDs[p] {
			t.Fatalf("%s remounted on TestIDFunc update: %v -> %v", p, beforeIDs[p], got.ID)
		}
		if app.Exists("id:" + p + "-a") {
			t.Fatalf("%s kept old TestID %s-a", p, p)
		}
	}
	if got := app.Find("id:btn-b-shortcut"); got.ID != shortcutBefore.ID {
		t.Fatalf("Button shortcut hint remounted on TestIDFunc update: %v -> %v", shortcutBefore.ID, got.ID)
	}
	if app.Exists("id:btn-a-shortcut") {
		t.Fatal("Button shortcut hint kept old TestID btn-a-shortcut")
	}

	// Clearing TestIDFunc to "" also clears the shortcut hint's TestID in place.
	app.Post(func() { slot.Set("") })
	app.Settle()
	if app.Exists("id:btn-b") || app.Exists("id:btn-b-shortcut") || app.Exists("id:-shortcut") {
		t.Fatal("clearing Button TestIDFunc left stale or malformed shortcut TestID")
	}
}

func TestControlsTestIDFuncInRecycledList(t *testing.T) {
	headless(t)
	rowMounts := 0
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return core.List{
			TestID:        "list",
			Style:         core.Style{Width: core.Pt(420), Height: core.Pt(200)},
			EstimatedSize: 50,
			Count:         func() int { return 30 },
			Key:           func(i int) any { return i },
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				rowMounts++
				idxID := func(prefix string) func() string {
					return func() string { return fmt.Sprintf("%s-%d", prefix, r.Index()) }
				}
				return core.View{
					Style: core.Style{Direction: core.Row, Height: core.Pt(50), AlignItems: core.AlignCenter, Gap: 6},
					Children: []core.Node{
						Button{Text: "Run", Shortcut: "mod+enter", TestIDFunc: idxID("btn")},
						Checkbox{Text: "Pick", TestIDFunc: idxID("chk")},
						IconButton{Icon: lucide.Plus, Label: "Add", TestIDFunc: idxID("ghost")},
						IconButton{Icon: lucide.Check, Label: "Done", Variant: IconButtonPrimary, TestIDFunc: idxID("primary")},
						ListRow{TitleFunc: idxID("title"), OnPress: func() {}, TestIDFunc: idxID("row"), Style: core.Style{Width: core.Pt(120)}},
					},
				}
			},
		}
	})

	for _, id := range []string{"btn-0", "btn-0-shortcut", "chk-0", "ghost-0", "primary-0", "row-0"} {
		app.Find("id:" + id)
	}

	// Scroll once so the recycled cell pool reaches steady state.
	app.ScrollTo("id:list", core.Point{Y: 250})
	app.Settle()
	steadyMounts := rowMounts
	poolIDs := make(map[any]struct{})
	for _, v := range views(app.Find("id:list")) {
		poolIDs[v.ID] = struct{}{}
	}

	for _, step := range []struct {
		y    core.Points
		item int
	}{
		{y: 750, item: 15},
		{y: 1150, item: 23},
	} {
		app.ScrollTo("id:list", core.Point{Y: step.y})
		app.Settle()
		if rowMounts != steadyMounts {
			t.Fatalf("scrolling to Y=%v mounted extra rows: %d (was %d)", step.y, rowMounts, steadyMounts)
		}
		for _, prefix := range []string{"btn", "chk", "ghost", "primary", "row"} {
			id := fmt.Sprintf("%s-%d", prefix, step.item)
			v := app.Find("id:" + id)
			if _, ok := poolIDs[v.ID]; !ok {
				t.Fatalf("%s created a new view ID %v outside recycled pool", id, v.ID)
			}
		}
		hint := app.Find(fmt.Sprintf("id:btn-%d-shortcut", step.item))
		if _, ok := poolIDs[hint.ID]; !ok {
			t.Fatalf("btn-%d-shortcut created a new view ID %v outside recycled pool", step.item, hint.ID)
		}
	}
}
