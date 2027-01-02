package nsgotest_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSystemListRows drives the rows of a core.SystemList, which have no views of the core's, as any others: they are found by their texts and IDs, pressed, held for their menu, swiped, and take assistive technology's actions, and one far down is scrolled to.
func TestSystemListRows(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks the headless model")
	}
	var log []string
	say := func(s string) func() { return func() { log = append(log, s) } }
	var ref core.Ref
	var title *core.Signal[string]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		title = core.NewSignal(cx, "Build 7")
		keys := make([]int, 200)
		for i := range keys {
			keys[i] = i
		}
		return core.SystemList{Ref: &ref, TestID: "list", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.SystemListSection{Header: func() string { return "Today" }, Children: []core.Node{
				core.SystemListRow{TestID: "build", OnPress: say("press"),
					Cell: func() core.SystemListCell {
						return core.SystemListCell{Title: title.Get(), Subtitle: "main", Value: "1:02"}
					},
					Menu: func() []core.MenuItem { return []core.MenuItem{{Label: "Copy", OnSelect: say("copy")}} },
					Leading: func() []core.SystemListAction {
						return []core.SystemListAction{{Label: "Pin", TestID: "pin", OnSelect: say("pin")}}
					},
					Trailing: func() []core.SystemListAction {
						return []core.SystemListAction{{Label: "Delete", Destructive: true, OnSelect: say("delete")}}
					}},
				core.SystemListRow{Cell: func() core.SystemListCell { return core.SystemListCell{Title: "Alerts"} }, Control: core.View{TestID: "alerts", OnPress: func(core.PressEvent) { log = append(log, "alerts") }, Style: core.Style{Width: core.Pt(40), Height: core.Pt(30)}}},
			}},
			core.SystemListSection{Children: []core.Node{core.Each(func() []int { return keys }, func(i int) int { return i }, func(_ *core.Scope, i func() int, _ func() int) core.Node {
				return core.SystemListRow{Cell: func() core.SystemListCell { return core.SystemListCell{Title: fmt.Sprint("Row ", i())} }}
			})}},
		}}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))

	app.Press("text:Build 7")
	app.LongPress("id:build")
	app.ChoosePopup("Copy")
	app.SwipeAction("id:build", "Delete")
	app.SwipeAction("id:build", "pin")
	app.AccessibilityAction("id:build", "Pin")
	app.AccessibilityAction("id:build", driver.ActionActivate)
	app.Press("id:alerts")
	if want := []string{"press", "copy", "delete", "pin", "pin", "press", "alerts"}; !slices.Equal(log, want) {
		t.Errorf("ran %q, want %q", log, want)
	}
	row := app.Find("id:build")
	if row.Props.Role != core.RoleButton || row.Props.Actions == nil || len(*row.Props.Actions) != 2 {
		t.Errorf("row %+v", row.Props)
	}
	app.Post(func() { title.Set("Build 8") })
	app.Settle()
	if len(app.Query("text:Build 7")) != 0 || app.Find("id:build") != row {
		t.Error("the row did not change in place")
	}
	app.Post(func() { ref.RevealKey(150, core.RevealOptions{Vertical: core.ScrollAlignStart}) })
	app.Settle()
	if y := app.Find("text:Row 150").Bounds().Origin.Y; y < 0 || y > 60 {
		t.Errorf("the row shows at %v", y)
	}
	if n := app.Find("id:list").Parent; n == nil || app.Find("text:Today").Bounds().Origin.Y > 0 {
		t.Error("the header stayed")
	}
}
