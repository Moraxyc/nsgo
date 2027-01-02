//go:build ios && nsgotest

package ios_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A tap on the selection of an input with OnContextMenu opens the app's
// menu in place of UIKit's edit menu, and Ref's edit actions run in the
// field; an input without one keeps UIKit's menu.
func TestInputContextMenuReplacesTheEditMenu(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS has no touch edit menu")
	}
	const wait = 10 * time.Second
	var ref core.Ref
	var menus []core.EditAction
	var text string
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		field := core.Style{Width: core.Pt(300), Height: core.Pt(44), FontSize: 20}
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(60), Gap: 40}, Children: []core.Node{
			core.Input{TestID: "own", Ref: &ref, DefaultValue: "Hello world", Style: field,
				OnChange:      func(s string) { text = s },
				OnContextMenu: func(core.ContextMenuEvent) { menus = append(menus, ref.EditActions()) }},
			core.Input{TestID: "plain", DefaultValue: "Hello world", Style: field},
		}}
	})
	open := func(id string) {
		app.Select(id, 0, 5)
		app.PressAt(id, core.Point{X: 20, Y: 22})
	}
	open("plain")
	app.WaitUntil(wait, func() bool { return slices.Contains(ios.NativeEditMenuLabelsForTest(), "Copy") })

	open("own")
	app.WaitUntil(wait, func() bool { return len(menus) > 0 })
	if got := menus[len(menus)-1]; got&(core.EditCut|core.EditCopy|core.EditSelectAll) != core.EditCut|core.EditCopy|core.EditSelectAll {
		t.Errorf("the menu offered %b, want Cut, Copy and Select All", got)
	}
	time.Sleep(time.Second)
	if labels := ios.NativeEditMenuLabelsForTest(); slices.Contains(labels, "Copy") || slices.Contains(labels, "Cut") {
		t.Fatalf("UIKit's edit menu showed too: %q", labels)
	}
	app.Post(ref.Cut)
	// UIKit's smart delete takes the space after the word too.
	app.WaitUntil(wait, func() bool { return text == " world" || text == "world" })
	app.Post(ref.Undo)
	app.WaitUntil(wait, func() bool { return text == "Hello world" })
}
