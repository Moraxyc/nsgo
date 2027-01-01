//go:build ios && !tvos && nsgotest

package ios_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTitledScreenAccessibility(t *testing.T) {
	const wait = 5 * time.Second
	var rename, labelNote func(string)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		title := core.NewSignal(cx, "Details")
		note := core.NewSignal(cx, "")
		rename, labelNote = title.Set, note.Set
		nav := base.NewNav(cx, false)
		buttonStyle := core.Style{Width: core.Pt(160), Height: core.Pt(44)}
		return nav.Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, open bool, _ func() int) base.NavPage {
			if !open {
				return base.NavPage{Title: "Home", Children: []core.Node{
					base.Button{TestID: "open", Label: "Open details", Style: buttonStyle, OnPress: func(core.PressEvent) { nav.Push(true) }},
				}}
			}
			return base.NavPage{TestID: "details", TitleFunc: title.Get, Children: []core.Node{
				base.Button{TestID: "edit", Label: "Edit", Style: buttonStyle},
				base.Button{TestID: "share", Label: "Share", Style: buttonStyle},
				core.View{TestID: "note", LabelFunc: note.Get, Style: buttonStyle},
			}}
		})
	})
	app.Press("id:open")
	check := func(id, wantLabel string, wantExposed bool) {
		t.Helper()
		app.WaitUntil(wait, func() bool {
			label, exposed, ok := ios.ViewAccessibilityForTest(id)
			return ok && label == wantLabel && exposed == wantExposed
		})
	}
	check("details", "Details", false)
	check("edit", "Edit", true)
	check("share", "Share", true)
	check("note", "", false)

	app.Post(func() { rename("Détails"); labelNote("A note") })
	check("details", "Détails", false)
	check("edit", "Edit", true)
	check("share", "Share", true)
	check("note", "A note", true)
	app.Post(func() { labelNote("") })
	check("note", "", false)
}

// VoiceOver reaches a dialog and what the page shows over it, a sheet and a Topmost overlay, and what the dialog covers only once it closes.
func TestVoiceOverReachesAPageSheetOverADialog(t *testing.T) {
	var dialog, sheet *core.Signal[bool]
	button := func(id string) core.Node {
		return base.Button{TestID: id, Label: id, Style: core.Style{Width: core.Pt(160), Height: core.Pt(44)}}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dialog, sheet = core.NewSignal(cx, false), core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			button("page"),
			base.Dialog{Open: dialog.Get, Children: []core.Node{button("in-dialog")}},
			core.Show{When: sheet.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{Topmost: true, Children: []core.Node{button("in-overlay")}}
			}},
			base.Sheet{Open: sheet.Get, Children: []core.Node{button("in-sheet")}},
		}}
	})
	for _, step := range []struct {
		dialog, sheet bool
		want          map[string]bool
	}{
		{false, false, map[string]bool{"page": true}},
		{true, false, map[string]bool{"page": false, "in-dialog": true}},
		{true, true, map[string]bool{"page": false, "in-dialog": true, "in-overlay": true, "in-sheet": true}},
		{true, false, map[string]bool{"page": false, "in-dialog": true}},
		{false, false, map[string]bool{"page": true}},
	} {
		app.Post(func() { dialog.Set(step.dialog); sheet.Set(step.sheet) })
		for id, want := range step.want {
			app.WaitUntil(5*time.Second, func() bool {
				_, exposed, ok := ios.ViewAccessibilityForTest(id)
				return ok && exposed == want
			})
		}
	}
}

// VoiceOver finds the options of a select that shows as a sheet, and activating one selects it; a sheet with a role and a label is a container of what it holds that keeps its label (#6882).
func TestVoiceOverReachesWhatASheetHolds(t *testing.T) {
	const wait = 5 * time.Second
	var chosen atomic.Value
	var settings *core.Signal[bool]
	box := core.Style{Width: core.Pt(160), Height: core.Pt(44)}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		settings = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.Edges{Top: 80}}, Children: []core.Node{
			base.Select{TestID: "color", Label: "Color", Style: box, Presentation: base.PresentSheet, Trigger: core.Text{Content: "Color"},
				Items: func() []base.SelectItem {
					return []base.SelectItem{{Value: "red", Title: "Red"}, {Value: "green", Title: "Green"}}
				},
				PopupStyle: core.Style{Height: core.Pt(200)}, ItemStyle: core.Style{Height: core.Pt(44)},
				OnChange: func(v *string) { chosen.Store(*v) }},
			base.Sheet{TestID: "settings", Label: "Settings", Open: settings.Get, Children: []core.Node{
				core.Text{TestID: "choose", Content: "Choose one"},
				base.Button{TestID: "save", Label: "Save", Style: box},
			}},
		}}
	})
	app.Press("id:color")
	var labels []string
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("with the select's sheet open VoiceOver found %q", labels)
		}
	})
	app.WaitUntil(wait, func() bool {
		labels = ios.AccessibilityLabelsForTest()
		return slices.Contains(labels, "Red") && slices.Contains(labels, "Green")
	})
	if !ios.ActivateForTest("Green") {
		t.Fatal("no element took the activation of Green")
	}
	app.WaitUntil(wait, func() bool { return chosen.Load() == "green" })
	app.WaitUntil(wait, func() bool { return !slices.Contains(ios.AccessibilityLabelsForTest(), "Green") })

	app.Post(func() { settings.Set(true) })
	for _, id := range []string{"choose", "save"} {
		app.WaitUntil(wait, func() bool {
			_, exposed, ok := ios.ViewAccessibilityForTest(id)
			return ok && exposed
		})
	}
	if label, element, ok := ios.ViewAccessibilityForTest("settings"); !ok || element || label != "Settings" {
		t.Errorf("the sheet: found %v, one element %v, label %q", ok, element, label)
	}
}

// A custom editor's field reads, to VoiceOver, as its document: the document's text and selection, and any range's boxes where the text that shows it is.
func TestCustomEditorDocumentAccessibility(t *testing.T) {
	text := new(core.Ref)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.Edges{Top: 80, Left: 20}}, Children: []core.Node{
			core.Text{Ref: text, TestID: "shown", Content: "hello world", Style: core.Style{FontSize: 17}},
			core.Input{TestID: "sink", Label: "Doc", Style: core.Style{Width: core.Pt(1), Height: core.Pt(20)},
				AccessibilityDocument: func() core.AccessibilityDocument {
					return core.AccessibilityDocument{Text: "say: world", Selection: core.TextRange{Start: 6, End: 8},
						Runs: []core.AccessibilityRun{{Start: 5, End: 10, Ref: text, From: 6, To: 11}}}
				}},
		}}
	})
	app.Settle()
	value, selection, rects, shown, ok := ios.DocumentAccessForTest("sink", "shown", 5, 10)
	if !ok {
		t.Fatal("no field or text")
	}
	if value != "say: world" || selection != [2]int{6, 8} {
		t.Fatalf("value %q, selection %v", value, selection)
	}
	if len(rects) != 1 {
		t.Fatalf("world's boxes %v", rects)
	}
	r := rects[0]
	// The text stretches across its parent: "world" starts past "hello " and is only a word wide.
	if r[0] <= shown[0]+10 || r[2] <= 10 || r[2] >= shown[2]/2 || r[1] < shown[1]-1 || r[1]+r[3] > shown[1]+shown[3]+1 {
		t.Errorf("world at %v in a text at %v", r, shown)
	}
	if _, _, rects, _, _ := ios.DocumentAccessForTest("sink", "shown", 0, 4); len(rects) != 0 {
		t.Errorf("a range no text shows has boxes %v", rects)
	}
}

func TestVoiceOverTreeOrderUnderZIndexAndListRecycling(t *testing.T) {
	const wait = 5 * time.Second
	var list core.Ref
	var zFirst, zThird *core.Signal[int]
	var showExtra *core.Signal[bool]

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		zFirst = core.NewSignal(cx, 10)
		zThird = core.NewSignal(cx, 5)
		showExtra = core.NewSignal(cx, false)
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.Edges{Top: 60}}, Children: []core.Node{
			core.View{TestID: "zbox", Style: core.Style{Width: core.Pt(240), Height: core.Pt(120)}, Children: []core.Node{
				base.Button{TestID: "first", Label: "First",
					StyleFunc: func() core.Style { return core.Style{Width: core.Pt(100), Height: core.Pt(36), ZIndex: zFirst.Get()} }},
				core.View{Style: core.Style{Width: core.Pt(100), Height: core.Pt(36)}, Children: []core.Node{
					base.Button{TestID: "second", Label: "SecondNested", Style: core.Style{Width: core.Pt(90), Height: core.Pt(30)}},
				}},
				core.Show{When: showExtra.Get, Then: func(*core.Scope) core.Node {
					return base.Button{TestID: "inserted", Label: "Inserted",
						Style: core.Style{Width: core.Pt(100), Height: core.Pt(36), ZIndex: 20}}
				}},
				base.Button{TestID: "third", Label: "Third",
					StyleFunc: func() core.Style { return core.Style{Width: core.Pt(100), Height: core.Pt(36), ZIndex: zThird.Get()} }},
			}},
			core.List{
				Ref:                 &list,
				TestID:              "list",
				Style:               core.Style{Width: core.Pt(240), Height: core.Pt(160)},
				EstimatedSize:       40,
				StickyHeaderIndices: []int{0, 12},
				Count:               func() int { return 30 },
				Key:                 func(i int) any { return i },
				Row: func(_ *core.Scope, row core.ListRow) core.Node {
					return core.View{Style: core.Style{Width: core.Pt(220), Height: core.Pt(40)}, Children: []core.Node{
						base.Button{
							LabelFunc: func() string { return fmt.Sprintf("Row-%d", row.Index()) },
							Style:     core.Style{Width: core.Pt(200), Height: core.Pt(36)},
						},
					}}
				},
			},
			core.Canvas{
				TestID: "canvas",
				Style:  core.Style{Width: core.Pt(120), Height: core.Pt(40)},
				Draw: func(d *core.Drawing, _ core.Size) {
					d.Node(core.CanvasNode{ID: "n1", Role: core.RoleButton, Label: "NodeOne", Bounds: core.Bounds{Size: core.Size{Width: 50, Height: 30}}})
					d.Node(core.CanvasNode{ID: "n2", Role: core.RoleButton, Label: "NodeTwo", Bounds: core.Bounds{Origin: core.Point{X: 60}, Size: core.Size{Width: 50, Height: 30}}})
				},
			},
		}}
	})
	app.Settle()

	checkBox := func(want []string, wantCustom bool) {
		t.Helper()
		app.WaitUntil(wait, func() bool {
			got, custom, ok := ios.AccessibilityOrderForTest("zbox")
			return ok && custom == wantCustom && slices.Equal(got, want)
		})
	}
	checkBox([]string{"First", "SecondNested", "Third"}, true)

	app.Post(func() { showExtra.Set(true) })
	checkBox([]string{"First", "SecondNested", "Inserted", "Third"}, true)

	// Clearing ZIndex drops ItemTreeOrder to nil so accessibilityElements returns nil again.
	app.Post(func() {
		showExtra.Set(false)
		zFirst.Set(0)
		zThird.Set(0)
	})
	checkBox([]string{"First", "SecondNested", "Third"}, false)

	// Verify CanvasNode axNodes remain intact on KindCanvas.
	app.WaitUntil(wait, func() bool {
		got, custom, ok := ios.AccessibilityOrderForTest("canvas")
		return ok && custom && slices.Equal(got, []string{"NodeOne", "NodeTwo"})
	})

	// Scroll list through cell recycling and sticky headers (0 and 12).
	for _, row := range []int{6, 15, 11} {
		app.Post(func() { list.ScrollTo(core.Point{Y: core.Points(row * 40)}, false) })
		app.Settle()
	}
	app.WaitUntil(wait, func() bool {
		got, custom, ok := ios.AccessibilityOrderForTest("list")
		if !ok || !custom || len(got) == 0 {
			return false
		}
		prev := -1
		for _, item := range got {
			idx, err := strconv.Atoi(strings.TrimPrefix(item, "Row-"))
			if err != nil || idx <= prev {
				return false
			}
			prev = idx
		}
		joined := strings.Join(got, ",")
		return strings.Contains(joined, "Row-11,Row-12,Row-13,Row-14")
	})
}

// VoiceOver still reaches a screen's header where a ZIndex beside the screen stacks its siblings in another order.
func TestVoiceOverReachesTheHeaderBesideAZIndex(t *testing.T) {
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "around", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			base.Button{TestID: "float", Label: "Float",
				Style: core.Style{Position: core.Absolute, Bottom: core.Pt(60), Left: core.Pt(20), Width: core.Pt(100), Height: core.Pt(36), ZIndex: 1}},
			core.Screen{Title: "Inbox", Children: []core.Node{
				base.Button{TestID: "inside", Label: "Inside", Style: core.Style{Width: core.Pt(100), Height: core.Pt(36)}},
			}},
		}}
	})
	app.WaitUntil(5*time.Second, func() bool {
		got, custom, ok := ios.AccessibilityOrderForTest("around")
		return ok && custom && len(got) > 0 && got[0] == "Float" && slices.Contains(got, "Inside") && ios.HeaderAccessibleForTest("around")
	})
}
