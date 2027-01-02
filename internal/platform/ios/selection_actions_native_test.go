//go:build ios && nsgotest

package ios

import (
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeSelectionMenuDispatchesAction(t *testing.T) {
	if OnTVForTest() {
		t.Skip("iOS selection menu")
	}
	chosen := make(chan string, 1)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{
			TestID: "area", Selectable: true,
			SelectionActions:  []core.SelectionAction{{Name: "quote", Label: "Quote"}},
			OnSelectionAction: func(name string) { chosen <- name },
			Children:          []core.Node{core.Text{Content: "Selectable message"}},
		}
	})
	area := app.Find("id:area").ID
	var offered bool
	onMainSync(func() {
		sl := &selection{area: runner.views[area]}
		runner.selecting = sl
		sl.list()
		sl.model.SelectAll(sl)
		sl.showMenu()
		if sl.menu == 0 {
			return
		}
		menu := selectEditMenu(0, 0, sl.menu, 0, 0)
		apple.ForEach(menu.Send(sel("children")), func(item objc.ID) {
			apple.ForEach(item.Send(sel("children")), func(cmd objc.ID) {
				action := objc.Send[objc.SEL](cmd, sel("action"))
				if action == sel("nsgoSelectionAction:") {
					offered = true
					runner.controller.Send(action, cmd)
				}
			})
		})
	})
	if !offered {
		t.Fatal("UIKit selection menu did not offer Quote")
	}
	select {
	case got := <-chosen:
		if got != "quote" {
			t.Fatalf("selection action = %q, want quote", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the UIKit action did not reach OnSelectionAction")
	}
}
