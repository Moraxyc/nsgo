---
title: Dialog
description: Modals, sheets and alerts.
group: Components
order: 51
---

`ui.Dialog` shows a surface over the app, or a sheet from the bottom in small windows with [`ui.SetAdapt`](../ui.md#adapt-to-devices-and-windows).

```go preview=dialog/basic height=360
open := core.NewSignal(cx, false)
ui.Dialog{
	Open:         open.Get,
	OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
	Title:        "Rename the file",
	Description:  "The new name shows everywhere.",
	Children:     []core.Node{ui.Input{Value: name.Get, OnChange: name.Set}},
	Footer: []core.Node{
		ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: func() { open.Set(false) }},
		ui.Button{Text: "Save", OnPress: save},
	},
}
```

## Opening and closing

The app holds whether it is open. `OnOpenChange` hears each request to close, with a reason, such as Escape or a press outside.

- `NoCloseOnEscape` and `NoCloseOnBackdropPress` keep it open.
- The second click of a double click on the button that opened it does not close it.
- `OnCancel` hears each try to close it by Escape, back, the backdrop or a sheet's swipe, also while those keep it open.
- `Title`, `Description` and `Footer` fill it; `Bare` leaves the whole surface to `Children`.
- `Description` and `Children` scroll between the title and the footer when they are taller than the window. A `core.Scroll` or `core.List` among them takes the room left and scrolls itself.
- `Leading` and `Trailing` put buttons, such as Cancel and Done, beside the title.
- `Style` and `StyleFunc` restyle the surface; `BackdropStyle` and `BackdropStyleFunc` restyle the backdrop.

To ask before unsaved changes are lost, keep the dialog open while there are any and ask from `OnCancel`. Asking from `OnOpenChange` is too late: the dialog has closed by then, even while `Open` stays true.

```go
ui.Dialog{
	Open:                   open.Get,
	OnOpenChange:           func(v bool, _ base.Reason) { open.Set(v) },
	NoCloseOnEscape:        true,
	NoCloseOnBackdropPress: true,
	OnCancel: func() {
		if unsaved() {
			ask.Set(true) // opens a ui.AlertDialog whose Discard sets open to false
			return
		}
		open.Set(false)
	},
}
```

## Sheets

`ui.Sheet` is a panel from the bottom. A press outside, Escape or back calls `OnClose`; `CloseOnSwipe` adds a downward swipe. While the software keyboard is shown (`cx.Env().KeyboardHeight() > 0`), bottom sheets — including `ui.Dialog` in its compact sheet form — lift above the keyboard without duplicating the bottom safe area, cap their maximum height to the remaining space, and dismiss the keyboard when closing. On desktops a sheet focuses its first enabled control as it opens, keeps Tab and Shift+Tab inside its panel, and returns the focus when it closes.

`Detents` (`base.DetentMedium`, `DetentLarge`, `DetentHeight`, `DetentFraction`) rest it, and `ui.Dialog`'s sheet form, at those heights: `DefaultDetent` picks the first, `Detent` with `OnDetentChange` controls it, and the grabber, which screen readers adjust, moves between them. `NoGrabber` hides `ui.Dialog`'s.

```go preview=dialog/sheet height=320
ui.Sheet{Open: filters.Get, OnClose: func() { filters.Set(false) }, Children: filterControls}
```

## Alerts

`ui.AlertDialog` asks the user to confirm. Each action closes it; a press outside does not.

```go preview=dialog/alert height=320
ui.AlertDialog{
	Open:         confirm.Get,
	OnOpenChange: func(v bool, _ base.Reason) { confirm.Set(v) },
	Title:        "Delete the note?",
	Description:  "This cannot be undone.",
	Actions: []ui.AlertAction{
		{Text: "Cancel", Variant: ui.ButtonSecondary, Role: core.AlertCancel},
		{Text: "Delete", Variant: ui.ButtonDanger, Role: core.AlertDestructive, Default: true, OnPress: remove},
	},
}
```

- `Role: core.AlertCancel` runs on Escape or back.
- `Default: true` runs on Return and takes focus.

For the system's own alert, use `cx.ShowAlert` ([platform services](../services.md#alerts-and-the-clipboard)).

## Accessibility

Dialogs read their title and description as they open. Focus moves in and returns when they close. `Busy` says a dialog that stays open is still loading, as while the request it confirmed runs.

Need your own look, or iOS's presentations? Use [`base.Dialog` and `base.Sheet`](../authoring/base.md#dialog).
