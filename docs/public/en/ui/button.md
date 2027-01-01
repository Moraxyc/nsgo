---
title: Button
description: Push buttons, their variants and sizes, icon buttons and links.
group: Components
order: 41
---

`ui.Button` runs `OnPress` when pressed.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Variants and sizes

- `Variant`: `ButtonPrimary` (default), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` or `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` or `SizeLarge`. Touch sizes from [`ui.SetAdapt`](../ui.md#adapt-to-devices-and-windows) make buttons taller.
- `Icon` adds a leading icon; `Flex` shares a row's width.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` lays the button out, for example to fill its container:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Icon buttons

`ui.IconButton` is an icon alone. Give it a `Label`: screen readers read it, and desktops show it as a tooltip. Set `Shortcut` (such as `"mod+="`) to show the platform-formatted key beside the tooltip text when a hardware keyboard is connected; the app binds the keys itself.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## States

`Disabled` takes a function, so it follows a signal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` shows a spinner and ignores presses while an action runs. `BusyLabel` shows a message beside it.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` shows the keys after the text, such as `⌘↩`, when a hardware keyboard is connected. The app binds the keys itself.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Links

`ui.Link{Text: "Docs", Href: "/docs"}` is a link in the accent color. Resting the pointer on it shows where it goes, its host whole and a long path shortened, under its `Title` when set. `OnPress` gets the press, whose `Modifiers` tell a Command-click from a plain one.

## Accessibility

A button reads as a button named by its text; `Label` replaces the name. Return and Space press a focused button.

Need a button with your own look? Use [`base.Button`](../authoring/base.md#button).
