---
title: Command
description: A command palette and its dialog.
group: Components
order: 54
---

`ui.Command` shows a search field over ranked commands, grouped under their sections. `ui.CommandDialog` hosts it in a modal surface, or a sheet in small windows with [`ui.SetAdapt`](../ui.md#adapt-to-devices-and-windows).

```go
open := core.NewSignal(cx, false)
ui.CommandDialog{
	Open:         open.Get,
	OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
	Command: ui.Command{
		Items: func() []base.CommandItem {
			return []base.CommandItem{
				{ID: "new", Label: "New file", Group: "Files", Shortcut: "mod+n"},
				{ID: "open", Label: "Open file", Group: "Files", Shortcut: "mod+o"},
			}
		},
		OnSelect: func(id string) {
			open.Set(false)
			run(id)
		},
	},
}
```

## Items and filtering

- Each `base.CommandItem` has an `ID` and `Label`, and optionally `Description`, `Keywords`, `Group`, `Shortcut`, `Icon`, `Leading`, `Trailing`, `Disabled` and `Checked`.
- `Query`, `DefaultQuery` and `OnQueryChange` let the app own or observe the search text; `Filter` replaces `base.FilterCommands` and `NoFilter` leaves filtering to `Items`.
- `ExpandOnSearch` keeps only the search field visible until the query holds more than spaces.
- `Header`, `Footer`, `SearchSuffix`, `Row`, `RenderItem` (with `ui.CommandRow`) and `RenderGroup` customize the palette's slots. Prefer `Row` over `RenderItem` for custom item rows so list cells recycle their views in place across filtering.

## Text and state

- `Placeholder`, `SearchLabel`, `EmptyText` and `LoadingText` set the search field's hint, its accessible name, the no-matches message and the loading message; all four have localized defaults when empty.
- `PlaceholderFunc`, `SearchLabelFunc`, `EmptyTextFunc` and `LoadingTextFunc` replace those strings and follow the signals they read while the palette stays open, without remounting it or losing the query, highlight or focus. Returning an empty string falls back to the localized default.
- `Style` and `StyleFunc` of `ui.CommandDialog` restyle its surface; `StyleFunc` follows the signals it reads while the palette stays open, as a surface that changes with the appearance needs.
- `Empty` replaces `EmptyText` and `EmptyTextFunc` with a custom node.
- `Loading` replaces the rows with the loading text while true; `Error` replaces them with its message while non-empty.

```go
filesOnly := core.NewSignal(cx, false)
ui.Command{
	Items: items,
	PlaceholderFunc: func() string {
		if filesOnly.Get() {
			return "Search files…"
		}
		return "Search commands…"
	},
	SearchLabelFunc: func() string {
		if filesOnly.Get() {
			return "Search files"
		}
		return "Search commands"
	},
	EmptyTextFunc: func() string {
		if filesOnly.Get() {
			return "No files match"
		}
		return "No commands match"
	},
	LoadingTextFunc: func() string {
		if filesOnly.Get() {
			return "Searching files…"
		}
		return "Searching commands…"
	},
	Loading:  loading.Get,
	OnSelect: run,
}
```

## Keyboard

Up, Down, Page Up and Page Down move the highlight while the search field keeps focus; Return runs the highlighted item. Escape clears a non-empty query first, then calls `OnCancel` (closing a `ui.CommandDialog`); without `OnCancel` it closes the dialog or popover around the command.

Need your own look? Use `base.Command` ([unstyled controls](../authoring/base.md)).
