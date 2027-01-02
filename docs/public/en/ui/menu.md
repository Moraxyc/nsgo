---
title: Menu
description: Menus, context menus and their items.
group: Components
order: 52
---

`ui.Menu` opens items from a button, or as a sheet from the bottom in small windows with [`ui.SetAdapt`](../ui.md#adapt-to-devices-and-windows).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

The menu opens and closes itself; `Open` and `OnOpenChange` let the app control it.

## Items

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` and `OnSelect`. `Checked` shows a check; `Disabled` turns it off; `ui.MenuItemDanger` marks it destructive.
- `ui.MenuLabel` heads a group; `ui.MenuSeparator` divides groups.
- `ui.Submenu` holds more items. `TextFunc` changes its text in place, and `BackFunc` the label that returns from it on a sheet; `Key` keeps it open when the row holding it renders again.

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "View", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "Sort by"},
	ui.MenuItem{Text: "Name", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "Date", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "Share", Children: []core.Node{
		ui.MenuItem{Text: "Copy link", OnSelect: copyLink},
		ui.MenuItem{Text: "Email", OnSelect: emailLink},
	}},
}}
```

## Context menus

`ui.ContextMenu` opens items on a right-click, or a long press on touch screens (`NoLongPress` turns the touch hold off, and `AnchorAt` places a menu opened through `Open`):

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

With [`ui.SetAdapt`](../ui.md#adapt-to-devices-and-windows)'s `System`, iOS shows its own context menu: it lifts the trigger, rounded as the menu's `Style.CornerRadius`, and lists the items beside it, submenus included. It reports no opening or closing, so a menu that sets `Open`, `OnOpenChange`, `OnCancel` or `NoLongPress`, or holds an item iOS cannot draw, keeps ui's look.

The Menu key and Shift+F10 open it too on Windows, Linux and the web, Shift+F10 in terminals, and Control+Return from macOS 15, when nothing else takes them. On a view with `OnPress`, Control+Return presses it instead. The menu comes from the focused view or the nearest view around it that has one, opens beside that view or the selected row of a list, tree or table, and focuses its first item. A screen reader's menu command opens the menu the same way, on what it reads ([Accessibility](../accessibility.md#actions)).

A text field in the trigger opens these items in place of the platform's edit menu ([Input](input.md#focus-and-events)).

## System menus

`base.MenuButton` opens the system's own menu from its content: UIKit's menu on iOS and on tvOS 17.4 and later, where the remote's select button opens it, the popup menu on Android, ArkUI's menu on HarmonyOS, the context menu on macOS, Windows and Linux, and on the web and in terminals one NSGo draws. It takes `core.MenuItem`s (including an optional `Symbol` for SF Symbols on macOS and iOS, and `Subtitle` shown under the label on iOS and macOS 14.4+), as `desktop.PopupMenu` does, and lists them in their order wherever the menu opens. An item's `Icon` shows beside it on macOS, Windows, Linux, iOS and Android 10 and later; the menus of the web and HarmonyOS show no icons, subtitles or shortcuts. Other targets open no menu: watchOS, which has none of its own, tvOS 17.0 to 17.3, and mini programs. Use `ui.Menu` there, which NSGo draws on every target. With `GlassEffect` in its style, its glass and content morph into the menu on iOS 26 and later, as the system's buttons do, unless content such as a badge reaches outside it.

```go
base.MenuButton{Label: "Sort", Children: []core.Node{sortLabel}, Items: func() []core.MenuItem {
	return []core.MenuItem{
		{Label: "Name", Checked: sort.Get() == "name", OnSelect: func() { sort.Set("name") }},
		{Label: "Date", Checked: sort.Get() == "date", OnSelect: func() { sort.Set("date") }},
	}
}}
```

On iOS any view can have the system's context menu, which a long press or a secondary click opens: `core.View`'s `IOS.ContextMenu` returns its items, and the menu follows what they read. `base.ContextMenu` takes the same `IOS` and opens its `Children` on the other platforms:

```go
base.ContextMenu{Trigger: photo, Children: menuItems, IOS: core.IOSViewProps{ContextMenu: func() []core.MenuItem {
	return []core.MenuItem{{Label: "Share", Symbol: "square.and.arrow.up", OnSelect: share}}
}}}
```

## Keyboard

Escape or a press outside closes a menu unless `NoCloseOnPressOutside` is set (which still reports `OnCancel` on desktops); `ConsumeOutsidePress` closes a popup menu on an outside press without passing that press through to what is underneath. Arrow keys move through items, Right opens a submenu, and Return chooses.

Need your own look? Use [`base.Menu`](../authoring/base.md#menu).
