//go:build ios && !tvos && nsgotest

package ios_test

import (
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// splitStack is a column's stack, its pages titled and identified by
// their routes.
func splitStack(nav *base.Nav[string]) core.Node {
	return nav.Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, route string, _ func() int) base.NavPage {
		return base.NavPage{TestID: route, Title: route}
	})
}

// splitApp mounts a split of three columns whose visibility and compact
// width the test sets, recording what it reports.
type splitApp struct {
	app        *nsgotest.App
	visibility *core.Signal[base.ColumnVisibility]
	compact    *core.Signal[core.Points]
	reported   []base.ColumnVisibility
	keep       bool
	env        *core.Env
	// remove deletes the split, fading it out for d when positive.
	remove func(d time.Duration)
}

// reports are what the split reported.
func (sa *splitApp) reports() []base.ColumnVisibility {
	var r []base.ColumnVisibility
	sa.set(func() { r = slices.Clone(sa.reported) })
	return r
}

// shown is the app's visibility.
func (sa *splitApp) shown() base.ColumnVisibility {
	var v base.ColumnVisibility
	sa.set(func() { v = sa.visibility.Get() })
	return v
}

// width is the window's width.
func (sa *splitApp) width() core.Points {
	var w core.Points
	sa.set(func() { w = sa.env.Window().Width })
	return w
}

func startSplit(t *testing.T, keep bool) *splitApp {
	t.Helper()
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	sa := &splitApp{keep: keep}
	sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sa.env = cx.Env()
		sa.visibility = core.NewSignal(cx, base.AllColumns)
		sa.compact = core.NewSignal(cx, core.Points(0))
		removed, all := core.NewSignal(cx, false), &core.Ref{}
		sa.remove = func(d time.Duration) {
			cx.Post(func() {
				if d > 0 {
					all.AnimateLayout(core.LayoutAnimation{Delete: &core.LayoutTransition{Duration: d}})
				}
				removed.Set(true)
			})
		}
		return core.View{Ref: all, Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			if removed.Get() {
				return core.View{}
			}
			return base.SplitView{TestID: "split", Visibility: sa.visibility.Get, CompactWidth: sa.compact.Get(),
				OnVisibilityChange: func(v base.ColumnVisibility) {
					sa.reported = append(sa.reported, v)
					if !sa.keep {
						sa.visibility.Set(v)
					}
				},
				SidebarWidth: base.SplitColumnWidth{Min: 240, Ideal: 280, Max: 360},
				ContentWidth: base.SplitColumnWidth{Ideal: 300},
				Sidebar:      splitStack(base.NewNav(cx, "folders")),
				Content:      splitStack(base.NewNav(cx, "messages")),
				Detail:       splitStack(base.NewNav(cx, "message")),
				Style:        core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		})}}
	})
	return sa
}

func (sa *splitApp) set(f func()) {
	sa.app.Post(f)
	sa.app.Settle()
}

func (sa *splitApp) wait(t *testing.T, what string, ok func(ios.SplitState) bool) ios.SplitState {
	t.Helper()
	var st ios.SplitState
	deadline := time.Now().Add(5 * time.Second)
	for {
		sa.app.Settle()
		st = ios.Split()
		if st.Loop != "" {
			t.Fatalf("%s: the controllers are each other's parents: %s", what, st.Loop)
		}
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %+v, reported %v", what, st, sa.reports())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// On a window wide enough, the columns stand side by side in a
// UISplitViewController, each its box's view under the split, with only
// the pages' own headers; the widths are the column widths; the app's
// visibility is the display mode, and what the user shows is reported.
func TestSplitViewIsAUISplitViewController(t *testing.T) {
	sa := startSplit(t, false)
	if sa.width() < 700 {
		t.Skip("needs a window as wide as an iPad's")
	}
	st := sa.wait(t, "the split shows its columns", func(st ios.SplitState) bool {
		// All columns: beside the detail, or over it where the window is narrow.
		return st.Found && !st.Collapsed && st.Adopted && st.DisplayMode >= 4
	})
	if st.Primary != [3]float64{240, 280, 360} {
		t.Errorf("primary column widths %v, want 240, 280, 360", st.Primary)
	}
	if st.Supplementary[1] != 300 {
		t.Errorf("supplementary column's preferred width %v, want 300", st.Supplementary[1])
	}
	if st.Bars != 0 {
		t.Errorf("UIKit shows %d navigation bars of its own over the pages'", st.Bars)
	}
	sa.wait(t, "the sidebar's page carries the sidebar button", func(st ios.SplitState) bool { return st.Button == "folders" })
	for _, id := range []string{"folders", "messages", "message"} {
		if !sa.app.Exists("id:" + id) {
			t.Errorf("the %s page does not show", id)
		}
	}
	sidebar := sa.app.Find("id:split-sidebar").Bounds()
	detail := sa.app.Find("id:split-detail").Bounds()
	if sidebar.Size.Width < 240 || sidebar.Size.Width > 360 || detail.Origin.X < sidebar.Size.Width {
		t.Errorf("the sidebar is laid out at %v and the detail at %v", sidebar, detail)
	}

	sa.set(func() { sa.visibility.Set(base.DetailOnly) })
	sa.wait(t, "detail only hides the sidebar and the content", func(st ios.SplitState) bool { return st.DisplayMode == 1 })
	sa.wait(t, "the detail's page carries the sidebar button", func(st ios.SplitState) bool { return st.Button == "message" })
	if r := sa.reports(); len(r) != 0 {
		t.Errorf("the app's own visibility was reported: %v", r)
	}

	if st := ios.Split(); st.ButtonLabel != "Show Sidebar" {
		t.Errorf("the sidebar button says %q, want Show Sidebar", st.ButtonLabel)
	}
	ios.SplitToggleSidebar()
	sa.wait(t, "the user's sidebar shows", func(ios.SplitState) bool { return len(sa.reports()) > 0 })
	if r := sa.reports(); r[len(r)-1] == base.DetailOnly {
		t.Errorf("showing the sidebar reported %v", r)
	}
	if sa.shown() == base.DetailOnly {
		t.Error("the app did not follow")
	}
	t.Run("stacks join the columns", splitStacksJoinTheirColumns)
}

// The columns' stacks are their controllers' children whatever the split shows first, and in the split made anew as a column comes and goes.
func splitStacksJoinTheirColumns(t *testing.T) {
	for _, first := range []base.ColumnVisibility{base.AllColumns, base.DoubleColumn, base.DetailOnly} {
		t.Run(first.String(), func(t *testing.T) {
			sa := &splitApp{}
			var three *core.Signal[bool]
			sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
				sa.env = cx.Env()
				sa.visibility = core.NewSignal(cx, first)
				three = core.NewSignal(cx, true)
				folders, messages, message := base.NewNav(cx, "folders"), base.NewNav(cx, "messages"), base.NewNav(cx, "message")
				return core.Dynamic(func(*core.Scope) core.Node {
					sp := base.SplitView{TestID: "split", Visibility: sa.visibility.Get, OnVisibilityChange: sa.visibility.Set,
						Sidebar: splitStack(folders), Detail: splitStack(message),
						Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
					if three.Get() {
						sp.Content = splitStack(messages)
					}
					return sp
				})
			})
			for _, content := range []bool{true, false, true} {
				sa.set(func() { three.Set(content) })
				sa.wait(t, "the stacks join their columns", func(st ios.SplitState) bool {
					return st.Found && !st.Collapsed && st.Adopted && st.Joined
				})
			}
		})
	}
}

// An expanded split shows the columns its visibility says at any width, a phone's too, and so does the next one the app mounts.
func TestSplitShowsItsColumnsAtAnyWidth(t *testing.T) {
	sa := startSplit(t, false)
	for i := range 3 {
		// Another CompactWidth mounts the split anew.
		sa.set(func() { sa.compact.Set(core.Points(i)) })
		for v, ok := range map[base.ColumnVisibility]func(int) bool{
			base.AllColumns:   func(mode int) bool { return mode >= 4 },
			base.DoubleColumn: func(mode int) bool { return mode == 2 || mode == 3 },
			base.DetailOnly:   func(mode int) bool { return mode == 1 },
		} {
			sa.set(func() { sa.visibility.Set(v) })
			sa.wait(t, "the split shows "+v.String(), func(st ios.SplitState) bool {
				return st.Found && !st.Collapsed && st.Adopted && ok(st.DisplayMode)
			})
		}
		sa.set(func() { sa.visibility.Set(base.AllColumns) })
	}
	if r := sa.reports(); len(r) != 0 {
		t.Errorf("the app's own visibility was reported: %v", r)
	}
}

// The sidebar button shows and hides the sidebar at any width, and the split reports it.
func TestSplitSidebarButtonWorksAtAnyWidth(t *testing.T) {
	sa := startSplit(t, false)
	sa.set(func() { sa.visibility.Set(base.DoubleColumn) })
	shows := func(what string, sidebar bool, v base.ColumnVisibility) {
		t.Helper()
		sa.wait(t, what, func(st ios.SplitState) bool {
			return st.Found && !st.Collapsed && st.Adopted && st.DisplayMode >= 4 == sidebar && sa.shown() == v
		})
	}
	shows("the content shows without the sidebar", false, base.DoubleColumn)
	for range 2 {
		ios.SplitToggleSidebar()
		shows("the button shows the sidebar", true, base.AllColumns)
		ios.SplitToggleSidebar()
		shows("the button hides the sidebar", false, base.DoubleColumn)
	}
}

// A split that fades out keeps its columns until it is gone, then releases them.
func TestSplitFadesOutWithItsColumns(t *testing.T) {
	waitClosed := func(t *testing.T) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ios.Split().Found; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the split did not close")
			}
		}
	}
	start := func(t *testing.T) (*splitApp, func() int, int) {
		t.Helper()
		sa := startSplit(t, false)
		st := sa.wait(t, "the split shows its columns", func(st ios.SplitState) bool {
			return st.Found && !st.Collapsed && st.Adopted && st.DisplayMode >= 4
		})
		columns, release := ios.SplitColumnsInWindow()
		t.Cleanup(release)
		shown := 3
		if st.DisplayMode == 6 {
			// Before iOS 26 the two others move a phone's detail aside, out of the window.
			shown = 2
		}
		if n := columns(); n != shown {
			t.Errorf("%d columns show, want %d", n, shown)
		}
		return sa, columns, shown
	}

	t.Run("during fade", func(t *testing.T) {
		sa, columns, shown := start(t)
		sa.remove(10 * time.Second)
		waitClosed(t)
		if n := columns(); n != shown {
			t.Errorf("%d columns fade out with the split, want %d", n, shown)
		}
	})

	t.Run("releases after fade", func(t *testing.T) {
		sa, columns, _ := start(t)
		sa.remove(150 * time.Millisecond)
		waitClosed(t)
		for deadline := time.Now().Add(5 * time.Second); columns() != 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d columns stayed in the window after the fade ended, want 0", columns())
			}
		}
	})

	t.Run("without fade", func(t *testing.T) {
		sa, columns, _ := start(t)
		sa.remove(0)
		waitClosed(t)
		if n := columns(); n != 0 {
			t.Errorf("%d columns stayed in the window without a fade, want 0", n)
		}
	})
}

// Below CompactWidth the split collapses into one stack of the columns'
// pages, up to the first the visibility shows; going back from a column's
// first page shows the column before and reports it.
func TestSplitViewCollapsesIntoOneStack(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	t.Run("columns", collapsedSplitShowsItsColumns)
	t.Run("backdrop", func(t *testing.T) { collapsedSplitFillsBehind(t, true) })
	t.Run("backdrop of each column", ios.CollapsedSplitBackdropFollowsColumn)
	t.Run("see-through backdrop", func(t *testing.T) { collapsedSplitFillsBehind(t, false) })
}

func collapsedSplitShowsItsColumns(t *testing.T) {
	sa := startSplit(t, false)
	sa.set(func() { sa.compact.Set(100000) })
	sa.wait(t, "the split collapses onto the sidebar", func(st ios.SplitState) bool {
		return st.Found && st.Collapsed && st.Adopted && st.Pages == 1
	})
	sa.set(func() { sa.visibility.Set(base.DetailOnly) })
	st := sa.wait(t, "detail only pushes the content and the detail", func(st ios.SplitState) bool {
		return st.Pages == 3 && st.Adopted && st.BackTitles[2] == "messages"
	})
	if st.BackTitles[1] != "folders" {
		t.Errorf("the content's first page goes back to %q, want folders", st.BackTitles[1])
	}
	if st.Button != "" {
		t.Errorf("the collapsed split shows the sidebar button on %q", st.Button)
	}
	if w, window := sa.app.Find("id:split-detail").Bounds().Size.Width, sa.width(); w != window {
		t.Errorf("the detail is %v wide, want the window's %v", w, window)
	}
	if !ios.SplitGoBack() {
		t.Fatal("the detail's first page did not go back")
	}
	sa.wait(t, "back shows the content", func(st ios.SplitState) bool { return st.Pages == 2 })
	sa.wait(t, "going back reports the content", func(ios.SplitState) bool { return len(sa.reports()) > 0 })
	if r := sa.reports(); !slices.Equal(r, []base.ColumnVisibility{base.DoubleColumn}) {
		t.Errorf("reported %v, want double column", r)
	}

	// An app that keeps its visibility shows it again.
	sa.set(func() { sa.keep = true })
	ios.SplitGoBack()
	sa.wait(t, "the kept visibility shows again", func(st ios.SplitState) bool {
		return len(sa.reports()) == 2 && st.Pages == 2
	})

	sa.set(func() { sa.keep = false })
	sa.set(func() { sa.compact.Set(0) })
	sa.wait(t, "the split expands", func(st ios.SplitState) bool { return !st.Collapsed && st.Adopted })
}

// A phone's split collapses in portrait and expands in landscape, and the stacks move with their columns, those of a hidden column too, whose controllers are in no window, and those in a page of another stack.
func TestSplitTurnsWithItsHiddenColumns(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	var scope *core.Scope
	var folders *base.Nav[string]
	sa := &splitApp{}
	sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope, sa.env = cx, cx.Env()
		sa.visibility = core.NewSignal(cx, base.AllColumns)
		folders = base.NewNav(cx, "folders")
		cx.RequestOrientation(core.OrientationLandscape)
		return base.SplitView{TestID: "split", Visibility: sa.visibility.Get, OnVisibilityChange: sa.visibility.Set, CompactWidth: 600,
			Sidebar: folders.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, route string, _ func() int) base.NavPage {
				return base.NavPage{TestID: route, Title: route, Children: []core.Node{splitStack(base.NewNav(cx, "in "+route))}}
			}),
			Content: splitStack(base.NewNav(cx, "messages")),
			Detail:  splitStack(base.NewNav(cx, "message")),
			Style:   core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	})
	phone := false
	sa.set(func() { phone = sa.env.Idiom() == core.IdiomPhone })
	if !phone {
		t.Skip("needs an iPhone, whose orientation the app sets")
	}
	expanded := func(what string, mode func(int) bool) {
		t.Helper()
		sa.wait(t, what, func(st ios.SplitState) bool {
			return st.Found && !st.Collapsed && st.Adopted && mode(st.DisplayMode)
		})
	}
	all := func(mode int) bool { return mode >= 4 }
	detail := func(mode int) bool { return mode == 1 }
	expanded("landscape shows the columns", all)
	for i := range 2 {
		sa.set(func() { sa.visibility.Set(base.DetailOnly) })
		expanded("detail only hides the others", detail)
		sa.set(func() { folders.Push("folder") })
		sa.set(func() { scope.RequestOrientation(core.OrientationPortrait) })
		sa.wait(t, "portrait collapses the split", func(st ios.SplitState) bool { return st.Collapsed && st.Adopted && st.Pages == 3 })
		sa.set(func() { scope.RequestOrientation(core.OrientationLandscape) })
		expanded("landscape expands it again", detail)
		sa.set(func() { sa.visibility.Set(base.AllColumns) })
		expanded("all columns show again", all)
		if !sa.app.Exists("id:in folder") {
			t.Errorf("turn %d: the folder's own stack does not show", i)
		}
	}
}

// A turn that collapses the split and expands it again is no column the user showed or hid.
func TestSplitKeepsItsVisibilityAsItTurns(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	var scope *core.Scope
	sa := &splitApp{}
	sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope, sa.env = cx, cx.Env()
		sa.visibility = core.NewSignal(cx, base.AllColumns)
		cx.RequestOrientation(core.OrientationLandscape)
		return base.SplitView{TestID: "split", Visibility: sa.visibility.Get, CompactWidth: 600,
			OnVisibilityChange: func(v base.ColumnVisibility) { sa.reported = append(sa.reported, v); sa.visibility.Set(v) },
			Sidebar:            splitStack(base.NewNav(cx, "folders")), Content: splitStack(base.NewNav(cx, "messages")), Detail: splitStack(base.NewNav(cx, "message")),
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	})
	phone := false
	sa.set(func() { phone = sa.env.Idiom() == core.IdiomPhone })
	if !phone {
		t.Skip("needs an iPhone, whose orientation the app sets")
	}
	expanded := func(st ios.SplitState) bool {
		return st.Found && !st.Collapsed && st.Adopted && st.DisplayMode >= 4 && st.Button == "folders"
	}
	sa.wait(t, "landscape shows the columns", expanded)
	for range 2 {
		sa.set(func() { scope.RequestOrientation(core.OrientationPortrait) })
		sa.wait(t, "portrait collapses the split to its sidebar", func(st ios.SplitState) bool { return st.Collapsed && st.Adopted && st.Pages == 1 })
		sa.set(func() { scope.RequestOrientation(core.OrientationLandscape) })
		sa.wait(t, "landscape shows the columns again", expanded)
	}
	if r := sa.reports(); len(r) != 0 {
		t.Errorf("turning was reported as the user's: %v", r)
	}
	ios.SplitToggleSidebar()
	sa.wait(t, "the sidebar button hides the sidebar", func(st ios.SplitState) bool { return st.DisplayMode < 4 && st.Button == "messages" })
	ios.SplitToggleSidebar()
	sa.wait(t, "the sidebar button shows the sidebar again", expanded)
	if r := sa.reports(); !slices.Equal(r, []base.ColumnVisibility{base.DoubleColumn, base.AllColumns}) {
		t.Errorf("the sidebar button reported %v", r)
	}
}

// A column's page that carries the sidebar button pops with the button
// moving to the page under it.
func TestSplitMovesItsButtonOffAPoppedPage(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS does not use UISplitViewController")
	}
	nav := new(*base.Nav[string])
	sa := &splitApp{}
	sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sa.env = cx.Env()
		*nav = base.NewNav(cx, "folders")
		return base.SplitView{TestID: "split", Sidebar: splitStack(*nav), Detail: splitStack(base.NewNav(cx, "message")),
			Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
	})
	if sa.width() < 700 {
		t.Skip("needs a window as wide as an iPad's")
	}
	carries := func(title string) {
		t.Helper()
		sa.wait(t, title+" carries the sidebar button", func(st ios.SplitState) bool { return st.Found && st.Button == title })
	}
	carries("folders")
	for range 3 {
		sa.set(func() { (*nav).Push("folder") })
		carries("folder")
		sa.set(func() { (*nav).Pop(1) })
		carries("folders")
	}
}

// UIKit rounds the corners of a collapsed split's sliding columns, so the
// arriving one's opaque color lies behind them until they rest: the
// sidebar's page draws its own here, the content's box, as ui.SplitView's
// does, and the detail's a child covering its page. Columns that are not
// opaque leave UIKit's own.
func collapsedSplitFillsBehind(t *testing.T, opaque bool) {
	const sidebarColor, contentColor, detailColor, recolored = 0x102030, 0x203040, 0x405060, 0x708090
	sa := &splitApp{}
	var detail *core.Signal[core.Color]
	sa.app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sa.env = cx.Env()
		sa.visibility = core.NewSignal(cx, base.AllColumns)
		detail = core.NewSignal(cx, core.RGB(detailColor))
		column := func(title string, page base.NavPage) core.Node {
			return base.NewNav(cx, title).Stack(core.Style{FlexGrow: 1}, func(_ *core.Scope, route string, _ func() int) base.NavPage {
				p := page
				p.TestID, p.Title, p.HeaderTransparent = route, route, true
				return p
			})
		}
		var sidebarPage, detailPage base.NavPage
		sp := base.SplitView{TestID: "split", Visibility: sa.visibility.Get, CompactWidth: 100000,
			OnVisibilityChange: sa.visibility.Set,
			Style:              core.Style{Width: core.Pct(100), Height: core.Pct(100)}}
		if opaque {
			sidebarPage.StyleFunc = func() core.Style { return core.Style{Background: core.RGB(sidebarColor)} }
			sp.ContentStyle = core.Style{Background: core.RGB(contentColor)}
			detailPage.Children = []core.Node{core.View{Style: core.Style{FlexGrow: 1},
				StyleFunc: func() core.Style { return core.Style{Background: detail.Get()} }}}
		}
		sp.Sidebar, sp.Content, sp.Detail = column("folders", sidebarPage), column("messages", base.NavPage{}), column("message", detailPage)
		return sp
	})
	own := sa.wait(t, "the split collapses onto the sidebar", func(st ios.SplitState) bool {
		return st.Found && st.Collapsed && st.Adopted && !st.Moving && st.Pages == 1
	}).Behind

	// slides checks the colors behind the columns while step slides them to
	// a stack of pages, moving running once they do.
	slides := func(what string, step, moving func(), pages int, want ...uint32) {
		t.Helper()
		stop, done := make(chan struct{}), make(chan []uint32)
		go func() {
			var seen []uint32
			for {
				select {
				case <-stop:
					done <- seen
					return
				default:
				}
				if st := ios.Split(); st.Moving {
					if !slices.Contains(seen, st.Behind) {
						seen = append(seen, st.Behind)
					}
					if moving != nil {
						moving()
						moving = nil
					}
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		step()
		deadline := time.Now().Add(5 * time.Second)
		st := ios.Split()
		for ; (st.Moving || st.Pages != pages) && time.Now().Before(deadline); st = ios.Split() {
			time.Sleep(20 * time.Millisecond)
		}
		close(stop)
		seen := <-done
		if st.Moving || st.Pages != pages {
			t.Fatalf("%s: the columns do not rest at %d pages: %+v", what, pages, st)
		}
		if !opaque {
			want = []uint32{own}
		}
		if !slices.Equal(seen, want) {
			t.Errorf("%s: %08x behind the columns, want %08x", what, seen, want)
		}
		if st.Behind != own {
			t.Errorf("%s: %08x behind the resting column, want %08x", what, st.Behind, own)
		}
	}
	show := func(v base.ColumnVisibility) func() {
		return func() { sa.set(func() { sa.visibility.Set(v) }) }
	}
	slides("pushing the detail", show(base.DetailOnly), nil, 3, detailColor<<8|0xff)
	slides("going back to the content", func() {
		if !ios.SplitGoBack() {
			t.Error("the detail did not go back")
		}
	}, nil, 2, contentColor<<8|0xff)
	slides("popping to the sidebar", show(base.AllColumns), nil, 1, sidebarColor<<8|0xff)
	if opaque {
		slides("recoloring the arriving detail", show(base.DetailOnly), func() {
			sa.app.Post(func() { detail.Set(core.RGB(recolored)) })
		}, 3, detailColor<<8|0xff, recolored<<8|0xff)
	}
}
