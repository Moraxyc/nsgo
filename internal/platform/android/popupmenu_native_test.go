//go:build android && nsgotest

package android

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type popupRow struct {
	// Icon is the icon's side in points and the color and opacity of its middle (TestAgent.iconLook), empty for none.
	Label, Icon                       string
	Radio, Checkbox, Checked, Divider bool
}

// shownPopup is Android's popup menu as its window draws it, in the surface's points.
type shownPopup struct {
	X, Y, Width, Height core.Points
	// LabelX is how far into the menu its first label starts.
	LabelX core.Points
	Rows   []popupRow
}

// readPopup waits for the popup menu to show and stay where it is.
func readPopup(t *testing.T) shownPopup {
	t.Helper()
	live := testhost.Current().(*host).live
	var last string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		data, err := live.ask(map[string]any{"op": "popup-menu"})
		if err != nil {
			t.Fatal(err)
		}
		if data != "" && data == last {
			var p shownPopup
			if err := json.Unmarshal([]byte(data), &p); err != nil {
				t.Fatal(err)
			}
			return p
		}
		last = data
	}
	t.Fatal("no popup menu shows")
	return shownPopup{}
}

// closePopup closes the popup menu and waits for its window to go, so the next readPopup reads another.
func closePopup(t *testing.T, app *nsgotest.App) {
	t.Helper()
	live := testhost.Current().(*host).live
	app.WaitUntil(10*time.Second, func() bool {
		data, err := live.ask(map[string]any{"op": "popup-menu", "close": true})
		return err == nil && data == ""
	})
}

// Radio items draw radio buttons and the rest their own marks, with a divider at the separators alone.
func TestTouchRoutingPopupMenuMarks(t *testing.T) {
	none := func() {}
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Padding: core.All(60)}, Children: []core.Node{
			base.MenuButton{TestID: "menu", Style: core.Style{Width: core.Pt(120), Height: core.Pt(40)}, Items: func() []core.MenuItem {
				return []core.MenuItem{
					{Label: "Hidden files", Checkable: true, Checked: true, OnSelect: none},
					{Label: "Name", Radio: true, OnSelect: none},
					{Label: "Date", Radio: true, Checked: true, OnSelect: none},
					{Label: "Size", Radio: true, OnSelect: none},
					{Label: "Previews", Checkable: true, OnSelect: none},
					{Label: "Refresh", OnSelect: none},
					{Separator: true},
					{Label: "Up", Radio: true, Checked: true, OnSelect: none},
					{Label: "Down", Radio: true, OnSelect: none},
				}
			}},
		}}
	})
	app.Press("id:menu")
	want := []popupRow{
		{Label: "Hidden files", Checkbox: true, Checked: true},
		{Label: "Name", Radio: true},
		{Label: "Date", Radio: true, Checked: true},
		{Label: "Size", Radio: true},
		{Label: "Previews", Checkbox: true},
		{Label: "Refresh"},
		{Label: "Up", Radio: true, Checked: true, Divider: true},
		{Label: "Down", Radio: true},
	}
	if got := readPopup(t).Rows; !slices.Equal(got, want) {
		t.Errorf("the menu shows\n%+v, want\n%+v", got, want)
	}
}

// Entries show their icons at 24 points, fitted from any size: a template takes the text's color, light or dark, a colored one keeps its own, a disabled entry's fades, and marks and submenus keep theirs beside them. An entry without one lines up with the rest, but a menu without any leaves no room for them.
func TestTouchRoutingPopupMenuIcons(t *testing.T) {
	none := func() {}
	fill := func(c color.NRGBA, w, h int) core.MenuIcon {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return core.MenuIcon{Data: buf.Bytes()}
	}
	vector := core.MenuIcon{SVG: core.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><rect x="4" y="4" width="16" height="16" fill="currentColor"/></svg>`))}
	red, green := color.NRGBA{0xff, 0, 0, 0xff}, color.NRGBA{0, 0xff, 0, 0xff}
	template := fill(red, 64, 64)
	template.Template = true
	uri := func(icon core.MenuIcon) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(icon.Data)
	}
	green2x := uri(fill(green, 48, 48))
	dense := core.MenuIcon{Source: core.ImageSource{URI: uri(fill(red, 24, 24)), Scales: core.ScalesOf(1, 2, 3), Variants: map[float32]string{2: green2x, 3: green2x}}}
	icons := true
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{Style: core.Style{Padding: core.All(60)}, Children: []core.Node{
			base.MenuButton{TestID: "menu", Style: core.Style{Width: core.Pt(120), Height: core.Pt(40)}, Items: func() []core.MenuItem {
				if !icons {
					return []core.MenuItem{{Label: "Plain", OnSelect: none}}
				}
				return []core.MenuItem{
					{Label: "Vector", Icon: vector, OnSelect: none},
					{Label: "Template", Icon: template, OnSelect: none},
					{Label: "Colored", Icon: fill(red, 300, 300), OnSelect: none},
					{Label: "Dense", Icon: dense, OnSelect: none},
					{Label: "Disabled", Icon: fill(red, 24, 24), Disabled: true, OnSelect: none},
					{Label: "Off", Icon: vector, Disabled: true, OnSelect: none},
					{Label: "Checked", Icon: vector, Checkable: true, Checked: true, OnSelect: none},
					{Label: "None", OnSelect: none},
					{Label: "More", Icon: vector, Items: []core.MenuItem{{Label: "Inside", Icon: fill(green, 24, 24), OnSelect: none}}},
				}
			}},
		}}
	})
	for _, dark := range []bool{false, true} {
		appearance := core.AppearanceLight
		if dark {
			appearance = core.AppearanceDark
		}
		app.Post(func() { scope.SetAppearance(appearance) })
		app.Settle()
		app.Press("id:menu")
		rows := readPopup(t).Rows
		if len(rows) != 9 {
			t.Fatalf("dark %v: the menu shows %+v", dark, rows)
		}
		tint := rows[0].Icon
		if (dark && !strings.HasPrefix(tint, "24 #f")) || (!dark && !strings.HasPrefix(tint, "24 #1") && !strings.HasPrefix(tint, "24 #0")) {
			t.Errorf("dark %v: a vector icon shows as %q, want the text's color", dark, tint)
		}
		faded, _ := strings.CutPrefix(rows[4].Icon, "24 #ff0000 ")
		if faded == "" || faded == "100%" {
			t.Errorf("dark %v: a disabled entry's icon shows as %q, want it red and faded", dark, rows[4].Icon)
		}
		if off := rows[5].Icon; off == "" || off == tint {
			t.Errorf("dark %v: a disabled entry's vector icon shows as %q, want the disabled text's color", dark, off)
		}
		want := []popupRow{
			{Label: "Vector", Icon: tint}, {Label: "Template", Icon: tint}, {Label: "Colored", Icon: "24 #ff0000 100%"}, {Label: "Dense", Icon: "24 #00ff00 100%"},
			{Label: "Disabled", Icon: rows[4].Icon}, {Label: "Off", Icon: rows[5].Icon}, {Label: "Checked", Icon: tint, Checkbox: true, Checked: true}, {Label: "None", Icon: "24 #000000 0%"}, {Label: "More", Icon: tint},
		}
		if !slices.Equal(rows, want) {
			t.Errorf("dark %v: the menu shows\n%+v, want\n%+v", dark, rows, want)
		}
		closePopup(t, app)
	}
	icons = false
	app.Press("id:menu")
	plain := readPopup(t)
	if plain.Rows[0].Icon != "" || plain.LabelX > 24 {
		t.Errorf("a menu without icons shows %+v, want its label at the edge", plain)
	}
}

// A MenuButton's menu opens below it, or above it near the bottom of the screen, and covers it neither way.
func TestTouchRoutingPopupMenuClearsItsButton(t *testing.T) {
	var low *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		low = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.View{
			StyleFunc: func() core.Style {
				s := core.Style{Position: core.Absolute, Left: core.Pt(60), Top: core.Pt(80)}
				if low.Get() {
					s.Top, s.Bottom = core.Length{}, core.Pt(60)
				}
				return s
			},
			Children: []core.Node{base.MenuButton{TestID: "menu", Style: core.Style{Width: core.Pt(120), Height: core.Pt(48)}, Items: func() []core.MenuItem {
				var items []core.MenuItem
				for i := range 4 {
					items = append(items, core.MenuItem{Label: fmt.Sprint("Item ", i), OnSelect: func() {}})
				}
				return items
			}}},
		}}}
	})
	for _, up := range []bool{false, true} {
		app.Post(func() { low.Set(up) })
		app.Settle()
		button := app.Find("id:menu").Bounds()
		app.Press("id:menu")
		menu := readPopup(t)
		top, bottom := button.Origin.Y, button.Origin.Y+button.Size.Height
		t.Logf("button from %v to %v, menu from %v to %v", top, bottom, menu.Y, menu.Y+menu.Height)
		const slack = 1
		if up && menu.Y+menu.Height > top+slack || !up && menu.Y < bottom-slack {
			t.Errorf("opening upward %v: the menu spans %v to %v over the button's %v to %v", up, menu.Y, menu.Y+menu.Height, top, bottom)
		}
		if gap := max(menu.Y-bottom, top-menu.Y-menu.Height); gap > 24 {
			t.Errorf("opening upward %v: the menu is %v points away from its button", up, gap)
		}
		closePopup(t, app)
	}
}
