---
title: Navigation
description: Navigation stacks, headers, modals, menus, split views and tab bars.
group: Core concepts
order: 27
---

## A stack

`base.NewNav` keeps a stack of pages: `Push` opens one, `Pop` goes back, `PopToRoot` returns to the first, `Replace` swaps the top. Pages underneath stay mounted with their state. `ui.NavPage` gives a page a background and a `ui.NavHeader`.

```go
nav := base.NewNav(cx, "inbox")

return nav.Stack(core.Style{FlexGrow: 1}, func(cx *core.Scope, route string, depth func() int) base.NavPage {
	if route == "inbox" {
		return ui.NavPage(cx, base.NavPage{Title: "Inbox", Children: []core.Node{
			ui.Button{Text: "Open a message", OnPress: func() { nav.Push("message") }},
		}}, ui.NavHeader{})
	}
	return ui.NavPage(cx, base.NavPage{Title: "Message"}, ui.NavHeader{
		OnBack: func() { nav.Pop(1) }, BackLabel: "Inbox",
		Trailing: []core.Node{ui.IconButton{Icon: lucide.Archive, Label: "Archive", Variant: ui.IconButtonGhost, OnPress: archive}},
	})
})
```

On iOS and Android, the system draws the header and its back button. Elsewhere `ui` draws it. UIKit slides pages on iOS, under a bar that stays in place while its buttons change into the next page's. Elsewhere a pushed page slides in from the trailing edge over 300 ms while the page underneath moves a quarter of the width the other way, and a pop slides the leaving page out while the page below slides back. `ui.NavPage` fills each page with the theme's background, so the page below does not show through. A `base.NavPage` has no background of its own.

Set `Animation: core.ScreenShared` on the page you push to fade it in and move matching views between pages. Give a thumbnail and its detail view the same `core.View.MatchID`, unique within each page. The same pair moves back on pop, and a view scrolled out of its scroll view pairs with nothing. Each stack matches its own content, excluding overlays and nested stacks. A page's `TransitionShader` takes precedence. `Animation: core.ScreenFade` fades the page without moving matched views. Both fade in over the page underneath on a push and fade out over it on a pop, hiding the counterparts of any views in flight. `core.ScreenNone` moves nothing, and reduced motion turns every page transition off.

The keyboard focus follows the pages. A page pushed while the page below has the focus takes it: a field with `AutoFocus`, or on desktops the first enabled control. A pop gives the focus back to what had it, such as the button that opened the page. On a touch screen without a keyboard, no text field gets it back, so the software keyboard stays closed.

`OnTransitionStart`, `OnTransitionEnd` and `OnGestureCancel` take a `core.ScreenTransitionEvent`. Its `Closing` field is true when the page leaves. A cancelled back gesture sends `OnGestureCancel` in place of `OnTransitionEnd`. A change without animation reports start and end together.

- A page's own `Header` replaces the title, such as with a custom bar.
- `Search` (`*core.HeaderSearch`, on `base.NavPage` or `ui.NavHeader`) hosts a native search field in the header: `UISearchController` under the navigation bar on iOS (collapsing while scrolling when `HideWhenScrolling` is set), `NSSearchToolbarItem` in the window's toolbar on macOS, an expandable `SearchView` in Android's top app bar, and an inline `core.RoleSearchField` search bar in `ui.NavHeader` elsewhere. Set `TextFunc`/`OnChange`, `PlaceholderFunc`, `OnSubmit`, `OnCancel`, and optional `Scopes`/`SelectedScopeFunc`/`OnScopeChange`. Headless `nsgotest` tests find the field via `role:searchbox` (`core.RoleSearchField`), type into it, submit, cancel, and switch scopes.
- `HeaderLeft` and `HeaderRight` hold your own views in the bar. One that shows nothing, such as a `core.Show` whose `When` is false, takes no button on iOS until it has content.
- `HeaderLargeTitle` shows a large title that collapses as the page scrolls.
- `HeaderBackgroundOnScroll` keeps a transparent native header clear at the top of the page and fades in its background once the content scrolls underneath (iOS and Android).
- `HeaderTitleStyle` sets the title's font.
- Use `TitleFunc` for a title that changes. The next page's system back button uses that title unless you give this page a `HeaderBackTitle` or `HeaderBackTitleFunc`.
- `cx.OnBackPress` runs before going back, for unsaved changes. Set `core.BackOptions.IgnoreEscape` on `cx.OnBackPressWith` so history-back handlers respond to back buttons, trackpad swipes and `Cmd-[` / `Alt+Left` without firing on Escape, pair forward history with `cx.OnForwardPress`, and follow live macOS trackpad horizontal swipe progress with `cx.OnSwipeNav` (`core.SwipeNavEvent`). Use `cx.OnBackPressWith` with `core.BackOptions.OnProgress` on Android 14+ to drive custom dismiss gestures (such as a vertical bottom sheet or edge-aware drawer) from `core.BackProgress` (`Edge`, clamped `Progress` in `[0, 1]`, and `BackGestureStart`/`Move`/`Cancel`/`Finish` phase); cancellation restores state without dispatching back, completion delivers finish followed by one back action, and handlers inside the topmost modal run before closing it while modals suppress handlers behind them. On iOS 26+, dragging across the page content also swipes back interactively while yielding to horizontal scroll views, pan handlers, touch responders, sliders, row swipe actions, text selection handles, web views and maps. `NoPopOnSwipe` turns off both edge and content swipe-back on iOS.

## Full screen

`mobile.Immersive(cx, true)` hides the system bars on phones, and `false` brings them back. A page or dialog can ask for it while it shows with `StatusBar: core.StatusBarSetting{Immersive: core.ToggleOn}`.

## Modals

`ui.Dialog` shows a surface over the app; `ui.Sheet` slides a panel up. Both close on Escape or a press outside.

```go
ui.Dialog{
	Open:         dialog.Get,
	OnOpenChange: func(open bool, _ base.Reason) { dialog.Set(open) },
	Title:        "Rename",
	Description:  "The new name shows everywhere.",
	Children:     []core.Node{ui.Input{Value: name.Get, OnChange: name.Set}},
	Footer: []core.Node{
		ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: func() { dialog.Set(false) }},
		ui.Button{Text: "Save", OnPress: save},
	},
}
```

`ui.AlertDialog` asks for confirmation, and `cx.ShowAlert` shows the system's alert ([Dialog](ui/dialog.md)).

## Menus

`ui.Menu` opens items from a button. `ui.ContextMenu` opens them on a right-click or long press. `ui.Popover`, `ui.HoverCard` and `ui.Tooltip` show other content beside a control. On `ui.Popover` and `base.Popover`, `Label`/`LabelFunc` name the trigger and `PopupLabel`/`PopupLabelFunc` name the popup dialog for screen readers.

```go
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", OnSelect: duplicate},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

A popover's `OnPress` can return false to stay closed, for an action that asks first only sometimes:

```go
ui.Popover{Trigger: ui.Button{Text: "Ship", Disabled: nothingToShip}, OnPress: func() bool {
	if !protected() {
		ship()
	}
	return protected()
}, Children: []core.Node{confirmShip}}
```

## Split views

`base.SplitView` shows a sidebar, an optional content column and a detail side by side, each a stack of its own. The user resizes the columns within the bounds you set, by handles screen readers call "Resize" unless `HandleLabel` names them. `Visibility` says which show: `base.AllColumns`, `base.DoubleColumn` (no sidebar) or `base.DetailOnly`. While the window is narrower than `CompactWidth`, only the first column it shows fills the view, and every stack keeps its pages. Leave `Visibility` nil to let the split keep its own, and `OnVisibilityChange` tells you what the user shows. `ui.SplitView` takes the same fields in NSGo's look.

On iOS the split is the system's `UISplitViewController`: a floating Liquid Glass sidebar with the system's sidebar button and edge swipe, collapsing into one navigation stack below `CompactWidth`, where going back from a column's first page shows the previous one. Give the sidebar's page a transparent background there so the glass shows.

```go
return base.SplitView{
	Sidebar:      folders.Stack(core.Style{FlexGrow: 1}, folderPage),
	Detail:       messages.Stack(core.Style{FlexGrow: 1}, messagePage),
	Visibility:   visibility.Get, // set base.DetailOnly to open a message when compact
	CompactWidth: 600,
	SidebarWidth: base.SplitColumnWidth{Min: 180, Ideal: 240, Max: 320},
	HandleStyle:  core.Style{Background: core.RGB(0xdddddd)},
}
```

## Tabs

- `ui.Tabs` is a segmented control or tab list.
- `ui.Sidebar` holds the sections of a desktop sidebar, named for screen readers with `Label`/`LabelFunc`. `SidebarItem` supports compact two-line rows (`Subtitle`/`SubtitleFunc`, `SubtitleIcon` aligned under `Icon`, `Trailing`, `SubtitleTrailing` and `Dimmed`), and `SectionsFunc` keeps each item by its `ID` so reorders move rows in place without rebuilding them. `RowStyle` restyles the rows: put the chosen one's fill and text weight in its `Selected`, or in `AriaSelected` to keep them under the pointer when you also set `Hover`.
- `ui.TabShell` keeps top-level sections beside a tab bar. When every tab is a section with `SystemIcon` or `Icon`, it uses the system's bar on iOS and Android, and draws its own elsewhere. `BarHidden` hides it on detail pages.
  - Set `ShellTab.TestID` to name the tab or action button in the drawn bar (and the item's identifier on system bars) so tests can press and check selection by ID; use `ShellTab.SectionTestID` for the section's container view.
  - Set `ShellTab.OnPress` (with optional `Variant: ui.ShellTabAccent` and `Label`/`LabelFunc` for icon-only actions) to place an action button such as a compose `+` in the bar: pressing it runs the callback without changing `Selected`, and maps to an accessibility button rather than a tab. A `TabShell` with an action item falls back to the drawn bar on every platform.
  - Set `Form: ui.TabShellSidebar` for a sidebar, or `Widths` to choose the form and edge by window width, such as a bottom bar on phones, a rail (`Edge: mobile.TabBarLeading`) on tablets and a sidebar on wide windows ([Tab bars](ui/tabs.md#tab-bars)). Sections keep their state as the form changes.
- `mobile.TabBar` is the system tab bar on iOS and Android, with Liquid Glass or Material looks. `Badge` shows a count or a dot, `TabBarItem.IconColor` gives one tab's icon its own color, selected or not, and `TabBarItem.TestID` sets each item's identifier.

```go
mobile.TabBar{
	Items: []mobile.TabBarItem{{Title: "Home", Icon: "house"}, {Title: "Search", Icon: "magnifyingglass"}},
	Selected: func() int { return tab.Get() },
	OnChange: func(i int) { tab.Set(i) },
}
```

`mobile.IsAvailable(cx)` says whether the system bar shows; elsewhere use `ui.Tabs`.
