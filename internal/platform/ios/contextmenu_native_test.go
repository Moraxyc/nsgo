//go:build ios && nsgotest

package ios_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestLinkContextMenuUsesDetachedSnapshotPreview checks that long-pressing a
// link inside a multi-line paragraph lifts a detached snapshot anchored to the
// text view rather than lifting the live text view itself (which would hide the
// surrounding lines while the menu is open).
func TestLinkContextMenuUsesDetachedSnapshotPreview(t *testing.T) {
	md := "First line of surrounding prose before the link appears on a lower line. " +
		"Reload [http://192.168.1.191:4322/](http://192.168.1.191:4322/) on your phone " +
		"and verify the surrounding paragraph text stays visible while the menu is open.\n\n" +
		"Introductory line before the wrapped link begins on the next lines of this paragraph. " +
		"Open [https://nsgo.dev/docs/guides/getting-started-with-native-text-views-and-menus](https://nsgo.dev/docs/guides/getting-started-with-native-text-views-and-menus) " +
		"and keep reading the trailing lines below to verify multi-line spans."

	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{
				FlexGrow:   1,
				Background: core.RGB(0x0D0F14),
				Padding:    core.Edges{Top: 72, Left: 20, Right: 20, Bottom: 32},
			},
			Children: []core.Node{
				textview.TextView{
					TestID:   "md",
					Markdown: md,
					Styles: textview.Styles{
						textview.PartRoot: {
							Color:      core.RGB(0xE6EAF2),
							FontSize:   16,
							LineHeight: 24,
						},
						textview.PartLink: {
							Color: core.RGB(0x3B82F6),
						},
					},
					OnLinkPress: func(textview.LinkPressEvent) {},
				},
			},
		}
	})

	checkLink := func(name, needle string) {
		t.Helper()
		x, y, ok := ios.LinkSpanPointForTest(needle)
		if !ok {
			t.Fatalf("%s: link span rect not found", name)
		}
		app.LongPressAt("text:"+needle, core.Point{X: core.Points(x), Y: core.Points(y)})
		app.WaitUntil(5*time.Second, func() bool {
			shown := slices.DeleteFunc(ios.ShownMenuLabelsForTest(), func(s string) bool {
				return s != "Open Link" && s != "Copy Link"
			})
			return len(shown) == 2
		})
		info := ios.ActiveLinkContextMenuPreviewForTest()
		app.ClosePopup()
		if !info.Found {
			t.Fatalf("%s: expected targeted preview for link span", name)
		}
		if info.UsesLiveTextView {
			t.Fatalf("%s: preview must not lift the live text view directly (hides surrounding text)", name)
		}
		if !info.Detached {
			t.Fatalf("%s: preview view should be detached from the view hierarchy", name)
		}
		if !info.TargetIsTextView {
			t.Fatalf("%s: preview target container should be the original text view", name)
		}
		if !info.HasRenderedContent {
			t.Fatalf("%s: snapshot preview drew no visible pixels (size %.1fx%.1f)", name, info.Width, info.Height)
		}
		if info.Height >= info.TextHeight {
			t.Fatalf("%s: snapshot height %.1f should be smaller than full paragraph height %.1f", name, info.Height, info.TextHeight)
		}
	}

	checkLink("single-line link", "http://192.168.1.191:4322/")
	checkLink("multi-line link", "getting-started-with-native-text-views")
}

// TestSystemContextMenuOfAListRow holds a row of a ui.List whose ui.ContextMenu is the system's under Adapt.System: UIKit shows its items beside the row lifted to its rounded corners, the row hears no press, the choice runs, a finger that moves scrolls the list, and a text field in a row keeps its hold.
func TestSystemContextMenuOfAListRow(t *testing.T) {
	if nsgotest.Target() != "ios_simulator" {
		t.Skip("requires UIKit with simulator touch input")
	}
	var chosen, pressed string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		ui.SetAdapt(cx, ui.Adapt{System: ui.SystemAuto})
		return core.List{TestID: "builds", Count: func() int { return 60 }, Style: core.Style{FlexGrow: 1},
			Row: func(_ *core.Scope, r core.ListRow) core.Node {
				name := fmt.Sprintf("Build %02d", r.Index())
				row := []core.Node{core.Text{Content: name}}
				if r.Index() == 3 {
					row = append(row, core.Input{TestID: "field", Label: "Note", Style: core.Style{Height: core.Pt(40)}})
				}
				return ui.ContextMenu{TestID: name, Style: core.Style{CornerRadius: 12}, Children: []core.Node{
					ui.MenuItem{Text: "Share", OnSelect: func() { chosen = "share " + name }},
					ui.Submenu{Text: "Copy", Children: []core.Node{ui.MenuItem{Text: "Commit", OnSelect: func() { chosen = "commit " + name }}}},
					ui.MenuSeparator{},
					ui.MenuItem{Text: "Cancel", Variant: ui.MenuItemDanger, OnSelect: func() { chosen = "cancel " + name }},
				}, Trigger: core.View{OnPress: func(core.PressEvent) { pressed = name }, Style: core.Style{Height: core.Pt(80)}, Children: row}}
			}}
	})
	shown := func() []string {
		return slices.DeleteFunc(ios.ShownMenuLabelsForTest(), func(s string) bool { return s != "Share" && s != "Copy" && s != "Cancel" })
	}

	app.LongPress("text:Build 02")
	want := []string{"Share", "Copy", "Cancel"}
	app.WaitUntil(10*time.Second, func() bool { return slices.Equal(shown(), want) })
	if live, rounded := ios.ViewContextMenuPreviewForTest(); !live || !rounded {
		t.Errorf("the menu lifts the row itself %v, cut to its rounded corners %v", live, rounded)
	}
	if app.Exists("role:menuitem") {
		t.Error("ui's own menu opened as well")
	}
	app.ChoosePopup("Cancel")
	app.WaitUntil(5*time.Second, func() bool { return len(shown()) == 0 })
	if chosen != "cancel Build 02" || pressed != "" {
		t.Fatalf("chose %q, the row pressed %q", chosen, pressed)
	}
	app.LongPress("text:Build 01")
	app.WaitUntil(10*time.Second, func() bool { return slices.Equal(shown(), want) })
	app.ChoosePopup("Copy", "Commit")
	app.WaitUntil(5*time.Second, func() bool { return len(shown()) == 0 })
	if chosen != "commit Build 01" {
		t.Fatalf("chose %q", chosen)
	}

	app.LongPress("id:field")
	app.Settle()
	if got := shown(); len(got) > 0 {
		t.Errorf("holding the field opened %q", got)
	}

	app.Drag("text:Build 05", core.Point{Y: -200})
	if y := app.FindMounted("id:builds").Offset.Y; y < 100 {
		t.Errorf("a finger moved 200 points scrolled the list to %v", y)
	}
	if got := shown(); len(got) > 0 || pressed != "" {
		t.Errorf("the scroll opened %q and pressed %q", got, pressed)
	}
}
