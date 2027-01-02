package ui

import (
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// FormList is a page of FormSections that scrolls, as the pages of iOS Settings: its Children are FormSections, FormRows outside one, and any other views between them, such as a Tabs or a Button, and the regions among them, core.Each, core.Show and core.Dynamic, add and remove any of these. A section may have thousands of rows: in ui's look those of a core.Each are built as they scroll in, and on iOS a cell is made for those that show. Give it a height, or let it fill what the app sizes. Its content keeps clear of the safe area, a TabShell's floating bar and the keyboard at its end.
//
// As Adapt.System says, on iOS it is the system's table (core.SystemList), a UITableView: UIKit draws the sections, the rows and their presses, swipes and menus, animates what changes, and reuses its cells, on the system's grouped background unless Style has a Background. A view that is no FormRow, such as a FormField, is shown inside a cell.
type FormList struct {
	// Ref scrolls it: Ref.RevealKey to the row of a core.Each by its key, however far, and Ref.ScrollTo.
	Ref      *core.Ref
	Children []core.Node
	// OnRefresh and Refreshing add pull to refresh, as core.Scroll's do.
	OnRefresh  func()
	Refreshing func() bool
	// OnLoadMore runs as the end of the rows comes near, for the next page, and not while LoadingMore returns true, when a Spinner shows at the end.
	OnLoadMore  func()
	LoadingMore func() bool
	// Behavior is how it scrolls, such as whether a drag dismisses the keyboard.
	Behavior  core.ScrollBehavior
	Label     string
	LabelFunc func() string
	TestID    string
	Style     core.Style
	// ContentStyle merges over the column of sections in ui's look, such as its padding and greatest width.
	ContentStyle core.Style
}

// swipeGroupKey has a list's rows show one row's swipe actions at a time.
var swipeGroupKey = core.NewKey[*SwipeActionsGroup]("ui.formListSwipes", nil)

// Render implements core.Node.
func (l FormList) Render(cx *core.Scope) core.Node {
	return systemForm(cx, core.SystemListAvailable, l.own, l.system)
}

func (l FormList) children() []core.Node {
	if l.LoadingMore == nil {
		return l.Children
	}
	return append(l.Children[:len(l.Children):len(l.Children)], core.Show{When: l.LoadingMore, Then: func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 0)}, Children: []core.Node{Spinner{Size: 20, LabelFunc: func() string { return locales.ListLoading(cx) }}}}
	}})
}

func (l FormList) own(cx *core.Scope) core.Node {
	m, end := formMeasuresOf(cx), listEnd(cx)
	swipeGroupKey.Provide(cx, NewSwipeActionsGroup())
	return core.Scroll{Ref: l.Ref, Behavior: l.Behavior, OnRefresh: l.OnRefresh, Refreshing: l.Refreshing, OnLoadMore: l.OnLoadMore, LoadingMore: l.LoadingMore,
		Label: l.Label, LabelFunc: l.LabelFunc, TestID: l.TestID, AnchorContent: true, AnchorContentPastStart: true, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}.Merge(l.Style),
		Children: []core.Node{core.View{StyleFunc: func() core.Style {
			return mergeStyle(core.Style{Gap: 24, Padding: core.Edges{Top: 16, Right: m.pad, Bottom: 16 + end(), Left: m.pad},
				PaddingEnv: core.EnvEdges{Right: core.EnvSafeArea, Left: core.EnvSafeArea}}, l.ContentStyle)
		}, Children: l.children()}}}
}

// listEnd is what covers the end of a list in cx: the safe area or a TabShell's floating bar. The platform's scroll view makes room for the keyboard itself.
func listEnd(cx *core.Scope) func() core.Points {
	insets := core.InsetsFunc(cx)
	return func() core.Points { return max(insets().Bottom, TabBarInset(cx)) }
}

func (l FormList) system(cx *core.Scope) core.Node {
	end := listEnd(cx)
	return core.SystemList{Ref: l.Ref, Behavior: l.Behavior, OnRefresh: l.OnRefresh, Refreshing: l.Refreshing, OnLoadMore: l.OnLoadMore, LoadingMore: l.LoadingMore,
		Label: l.Label, LabelFunc: l.LabelFunc, TestID: l.TestID, Children: l.children(), StyleFunc: func() core.Style {
			return core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Padding: core.Edges{Bottom: end()}}.Merge(l.Style)
		}}
}
