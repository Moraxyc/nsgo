//go:build ios && !tvos && nsgotest

package ios_test

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/ui"
)

// The large title scrolls with the page's content point by point, whatever scrolls the page, and the bar shows its own once the large one left.
func TestLargeTitleScrollsWithThePage(t *testing.T) {
	rows := func(row func(i int) core.Node) []core.Node {
		var out []core.Node
		for i := range 40 {
			out = append(out, row(i))
		}
		return out
	}
	for name, page := range map[string]func(cx *core.Scope, scroll *core.Ref, layouts *int) core.Node{
		"scroll": func(_ *core.Scope, scroll *core.Ref, layouts *int) core.Node {
			return core.Scroll{Ref: scroll, Style: core.Style{FlexGrow: 1}, OnLayout: func(core.Bounds) { *layouts++ }, Children: rows(func(int) core.Node { return core.View{Style: core.Style{Height: core.Pt(60)}} })}
		},
		"list": func(_ *core.Scope, scroll *core.Ref, _ *int) core.Node {
			return core.List{Ref: scroll, Style: core.Style{FlexGrow: 1}, Count: func() int { return 60 }, EstimatedSize: 60, Row: func(*core.Scope, core.ListRow) core.Node {
				return core.View{Style: core.Style{Height: core.Pt(60)}}
			}}
		},
		"system list": func(cx *core.Scope, scroll *core.Ref, _ *int) core.Node {
			return ui.FormList{Ref: scroll, Children: []core.Node{ui.FormSection{Children: rows(func(int) core.Node { return ui.FormRow{Title: "Row"} })}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			layouts := 0
			app := startTable(t, titledPage("Inbox", func(cx *core.Scope, scroll *core.Ref) core.Node { return page(cx, scroll, &layouts) }))
			if !ios.TitleScrolls() {
				t.Skip("UIKit keeps the large title in the bar before iOS 26")
			}
			app.Settle()
			title := func(what string, ok func(ios.DrawnTitle) bool) ios.DrawnTitle {
				t.Helper()
				var seen []ios.DrawnTitle
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
					if seen = ios.DrawnTitles("Inbox"); len(seen) == 1 && ok(seen[0]) {
						return seen[0]
					}
				}
				t.Fatalf("%s: the header draws %+v", what, seen)
				return ios.DrawnTitle{}
			}
			large := func(d ios.DrawnTitle) bool { return d.Height > 30 }
			rest := title("at the start", large)
			before := layouts
			for _, y := range []float64{10, 26, 45, 80, 45, 26, 10, 0, -30, 0} {
				ios.ScrollPageBy(y)
				if y > 52 {
					title("once it left", func(d ios.DrawnTitle) bool { return !large(d) })
					// UIKit lays the bar out again as its change ends.
					app.Settle()
					continue
				}
				title("as the page scrolls", func(d ios.DrawnTitle) bool { return large(d) && math.Abs(d.Y-(rest.Y-y)) < 1 })
			}
			app.Settle()
			if layouts != before {
				t.Errorf("scrolling laid the page out %d times", layouts-before)
			}
			for _, end := range [][2]float64{{10, 0}, {40, 52}, {52, 52}, {300, 300}} {
				if at := ios.EndPageDrag(end[0]); math.Abs(at-end[1]) > 0.5 {
					t.Errorf("a drag that would end at %v rests at %v, want %v", end[0], at, end[1])
				}
			}
		})
	}
}

// A page that refreshes when pulled shows its indicator under the title, which stays while the page is pulled.
func TestLargeTitleStaysOverARefresh(t *testing.T) {
	na := startNav(t, func(_ *core.Scope, _ string, p *base.NavPage) {
		p.HeaderLargeTitle = true
		p.Children = []core.Node{core.Scroll{OnRefresh: func() {}, Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(3000)}}}}}
	})
	if !ios.TitleScrolls() {
		t.Skip("UIKit keeps the large title in the bar before iOS 26")
	}
	na.Settle()
	rest := ios.DrawnTitles("Home")
	ios.ScrollPageBy(-40)
	if now := ios.DrawnTitles("Home"); len(rest) != 1 || len(now) != 1 || now[0] != rest[0] {
		t.Fatalf("pulling the page moved the title from %+v to %+v", rest, now)
	}
}

// A page keeps its scrolled title while another covers it, which UIKit scrolls back to its start.
func TestLargeTitleKeepsItsPlaceUnderAPage(t *testing.T) {
	na := startNav(t, func(_ *core.Scope, _ string, p *base.NavPage) {
		p.HeaderLargeTitle = true
		p.Children = []core.Node{core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(3000)}}}}}
	})
	if !ios.TitleScrolls() {
		t.Skip("UIKit keeps the large title in the bar before iOS 26")
	}
	na.Settle()
	ios.ScrollPageBy(20)
	was := ios.DrawnTitles("Home")
	na.do(func() { na.nav.Push("Next") })
	na.rest(t, "Home", "Next")
	na.do(func() { na.nav.Pop(1) })
	na.rest(t, "Home")
	if now := ios.DrawnTitles("Home"); len(was) != 1 || len(now) != 1 || math.Abs(now[0].Y-was[0].Y) > 0.5 {
		t.Fatalf("the title went from %+v to %+v", was, now)
	}
}

// The first section is mounted before its enclosing navigation stack has settled its safe area. Its large title must stay above the first control, just like a section mounted later.
func TestInitialLargeTitleAboveFirstRow(t *testing.T) {
	var selected *core.Signal[int]
	app := startTable(t, func(cx *core.Scope) core.Node {
		selected = core.NewSignal(cx, 0)
		fill := core.Style{FlexGrow: 1}
		tab := func(name string) ui.ShellTab {
			return ui.ShellTab{Text: name, SystemIcon: "star", Content: func(*core.Scope) core.Node {
				return core.Stack{Style: fill, Children: []core.Node{base.NavPage{Title: name, HeaderLargeTitle: true, Children: []core.Node{
					core.Scroll{Style: fill, Children: []core.Node{
						core.View{TestID: "first-" + name, Style: core.Style{Height: core.Pt(44), Padding: core.All(12), Background: core.ColorSurfaceHover}, Children: []core.Node{core.Text{Content: "Search", Style: core.Style{Color: core.ColorText, FontSize: 16}}}},
						core.View{Style: core.Style{Height: core.Pt(1800)}},
					}},
				}}}}
			}}
		}
		return base.NewNav(cx, "Root").Stack(fill, func(*core.Scope, string, func() int) base.NavPage {
			return base.NavPage{HeaderHidden: true, Children: []core.Node{
				ui.TabShell{Selected: selected.Get, OnChange: selected.Set, Tabs: []ui.ShellTab{tab("Components"), tab("Basics")}},
			}}
		})
	})
	if !ios.TitleScrolls() {
		t.Skip("UIKit keeps the large title in the bar before iOS 26")
	}
	for index, name := range []string{"Components", "Basics", "Components"} {
		if index != 0 {
			app.do(func() { selected.Set(index % 2) })
		}
		app.Settle()
		var titles []ios.DrawnTitle
		var row core.Bounds
		clear := func() bool {
			var found bool
			row, found = ios.ViewBoundsForTest("first-" + name)
			titles = ios.DrawnTitles(name)
			return found && len(titles) == 1 && titles[0].Height > 30 && titles[0].Y+titles[0].Height <= float64(row.Origin.Y)+1
		}
		for deadline := time.Now().Add(3 * time.Second); !clear() && time.Now().Before(deadline); {
			time.Sleep(40 * time.Millisecond)
		}
		if index == 0 {
			app.Screenshot("FirstSection")
		}
		if !clear() {
			t.Errorf("section %d %s: title %v must be above first row %v", index, name, titles, row)
		}
	}
}
