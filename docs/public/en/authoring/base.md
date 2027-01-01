---
title: Unstyled components
description: NSGo's own controls without a look, to style part by part or to build a styled library on.
group: Writing components
order: 103
---

`base` holds every control `ui` has, with behavior, state and accessibility but no look. Each part takes a `Class`, `Style` and `StyleFunc` ([Parts and states](parts.md)), so you can give it your own design, or wrap it as `ui` does ([Looks and themes](looks.md)). The gallery shows each one beside its `ui` form.

Controls take `Invalid` to follow a validation signal, styled with `aria-invalid:`.

## Button

`base.Button` takes its look from `Style` and its content from `Children`:

```go
base.Button{
	Label:   "Save",
	OnPress: func(core.PressEvent) { save() },
	Style: core.Style{Background: core.ColorAccent, Padding: core.Symmetric(8, 14), CornerRadius: 8, AlignSelf: core.AlignStart,
		Active: &core.Style{Opacity: core.Alpha(0.85)}},
	Children: []core.Node{core.Text{Content: "Save", Style: core.Style{Color: core.ColorAccentText}}},
}
```

`Disabled`, `Busy`, `Selected` and `Expanded` report state to styles and screen readers. `OnPressDown` and `OnPressUp` give press feedback.

## Checkbox

A style for the box, one for the indicator, and your mark:

```go
base.Checkbox{
	Checked:        done.Get,
	OnChange:       done.Set,
	Label:          "Remember me",
	Style:          core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
	IndicatorStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), BorderWidth: 1, CornerRadius: 5},
	Indicator:      core.Icon{SVGFunc: lucide.Check, Style: core.Style{FontSize: 14}},
	Children:       []core.Node{core.Text{Content: "Remember me"}},
}
```

`checked:` classes reach the indicator. `OnChangeEvent` also gets the press's modifier keys, for Shift-range selection.

## Switch

A track and a thumb (with optional `Thumb` content inside it), then the label; `checked:`, `disabled:`, `hover:` and `aria-invalid:` classes on both parts follow the switch:

```go
base.Switch{
	Checked:    dark.Get,
	OnChange:   dark.Set,
	Label:      "Dark appearance",
	Style:      core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
	TrackStyle: core.Style{Width: core.Pt(38), Height: core.Pt(22), CornerRadius: 11},
	ThumbStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9},
}
```

## Slider

`base.Slider` takes `base.SingleValue(v)` or `base.RangeValue(low, high)`, and styles the track, indicator and thumbs apart:

```go
level := core.NewSignal(cx, 3.0)
base.Slider{
	Value:      func() base.SliderValue { return base.SingleValue(level.Get()) },
	OnChange:   func(v base.SliderValue) { level.Set(v.End) },
	Min:        func() float64 { return 0 },
	Max:        func() float64 { return 10 },
	Step:       func() float64 { return 1 },
	Label:      "Level",
	Style:      core.Style{Height: core.Pt(28)},
	TrackStyle: core.Style{Height: core.Pt(4), CornerRadius: 2},
	ThumbStyle: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9},
}
```

`Axis` makes it vertical, `Marks` adds ticks, and `OnChangeEnd` reports when a drag stops or a held key comes up.

## Rating

`base.Rating` draws each star from how full it is, 0 to 1:

```go
base.Rating{
	Value:    score.Get,
	OnChange: score.Set,
	Half:     true,
	Label:    "Rating",
	Star: func(i int, fill func() float64) core.Node {
		return core.Icon{SVGFunc: func() *core.SVG { return starOf(fill()) }}
	},
}
```

`Half` allows half stars. It is one adjustable Tab stop.

## Select

`base.Select` takes items and a `*string` value, `nil` for none. Style the trigger, popup and rows:

```go
choice := core.NewSignal[*string](cx, nil)
base.Select{
	Items: func() []base.SelectItem {
		return []base.SelectItem{{Value: "s", Title: "Small"}, {Value: "m", Title: "Medium"}}
	},
	Value:      choice.Get,
	OnChange:   choice.Set,
	Label:      "Size",
	Style:      core.Style{Height: core.Pt(28), Padding: core.Symmetric(4, 10), BorderWidth: 1, CornerRadius: 6},
	PopupStyle: core.Style{Padding: core.All(4), CornerRadius: 8},
	ItemStyle:  core.Style{Padding: core.Symmetric(4, 8), CornerRadius: 4},
}
```

By default, the popup aligns the selected row over the trigger. Set `Placement: core.PlaceBottom` to prefer opening below the trigger. The popup can flip above it when space is limited.

Items with the same `Group` share a header; `Searchable` adds a search field, whose text `OnQueryChange` reports and `Query` makes the app's; `Cleanable` adds a clear button.

## Tabs

`base.Tabs` holds `base.Tab`s and draws the indicator from `IndicatorStyle`:

```go
base.Tabs{Label: "Sections", IndicatorStyle: core.Style{Height: core.Pt(2), Background: core.ColorAccent}, Children: []core.Node{
	base.Tab{Label: "Overview", Selected: func() bool { return section.Get() == "overview" },
		OnPress: func(core.PressEvent) { section.Set("overview") }, Children: []core.Node{core.Text{Content: "Overview"}}},
	base.Tab{Label: "Activity", Selected: func() bool { return section.Get() == "activity" },
		OnPress: func(core.PressEvent) { section.Set("activity") }, Children: []core.Node{core.Text{Content: "Activity"}}},
}}
```

A tab's `Controls` lists the view that shows its content; with `core.RoleTabPanel`, that view is named by the tab ([Accessibility](../accessibility.md#lists-and-tab-panels)).

The arrow keys move between tabs. `Axis` picks one pair, Left and Right for a row or Up and Down for a column, and leaves the other to the page, such as a scroll view around the list: `Axis: new(base.Horizontal)`.

## Dialog

`base.Dialog` takes backdrop, layer and popup styles, an `Animation` or a `TransitionShader`, and your children. `OnConfirm` runs on Return. `Presentation` picks an iOS presentation. `base.Sheet` slides from any edge (a bottom sheet lifts above `Env.KeyboardHeight`, subtracts it from its bottom safe-area inset, caps its max height to the remaining space, and calls `DismissKeyboard` on close). On desktops an opening sheet focuses its first enabled control unless you set `NoAutoFocus`, it has an `OnConfirm`, or you focus another inside; its panel keeps Tab and Shift+Tab inside it, and closing gives focus back to what had it. Give a bottom sheet `Detents` (`DetentMedium`, `DetentLarge`, `DetentHeight`, `DetentFraction`) and it rests at those heights, a drag moving it between them; `Detent` or `DefaultDetent` picks one, `OnDetentChange` hears the user's (its `Height` and `Fraction` read its value back, to save it), and `Grabber` adds a handle that steps through them; `base.Popover` anchors to a trigger. `base.ShowAlertDialog` shows the system's alert:

```go
base.ShowAlertDialog(cx, base.AlertDialog{
	Title: "Delete the note?",
	Actions: []core.AlertAction{
		{Label: "Cancel", Role: core.AlertCancel},
		{Label: "Delete", Role: core.AlertDestructive},
	},
}, func(label string) {
	if label == "Delete" {
		remove()
	}
})
```

Its `Input` asks for text, as `cx.ShowAlert`'s does ([services](../services.md#alerts-and-the-clipboard)).

## Menu

`base.Menu` opens items from your trigger, and `base.ContextMenu` at the pointer, beside the focused view when [a key opens it](../ui/menu.md#context-menus), or at `AnchorAt` when opened through `Open` (keeping only one drawn context menu open per environment; `NoLongPress` disables `ContextMenu`'s built-in touch hold trigger). Set `NoCloseOnPressOutside` on `Menu`, `ContextMenu` or `Popover` to keep a popup open on presses outside while still reporting `OnCancel` on desktops, or `ConsumeOutsidePress` on `Menu` or `ContextMenu` so a press outside closes the popup without reaching what is underneath. `Checked` makes an item checkable, and `Indicator` draws its mark:

```go
base.Menu{Trigger: core.Text{Content: "Actions"}, Children: []core.Node{
	base.MenuItem{Label: "Show sidebar", Checked: sidebar.Get, OnSelect: func() { sidebar.Set(!sidebar.Get()) }},
	base.Submenu{Label: "Share", Children: []core.Node{
		base.MenuItem{Label: "Copy link", OnSelect: copyLink},
		base.MenuItem{Label: "Email", OnSelect: emailLink},
	}},
}}
```

## EmojiPicker

`base.EmojiPicker` searches every emoji by its names in the app's languages, with categories, recents and skin tones:

```go
base.EmojiPicker{
	Recent:   recent.Get,
	OnSelect: func(e base.Emoji) { insert(e.Emoji) },
	Style:    core.Style{Width: core.Pt(320), Height: core.Pt(360)},
}
```

`ui.EmojiPicker` is the themed form. `base.EmojiByShortcode` resolves an exact English shortcode (such as `:wave:` or `:wave_tone3:`) to its localized `base.Emoji`.

## Dock and resizable panels

`dock.Area` (`base/dock`, themed as `ui.DockArea`) arranges tab groups and splits with optional left, right and bottom docks, and `base.ResizablePanelGroup` resizes panels along one axis:

```go
dock.Area{
	Layout:         layout.Get,
	OnLayoutChange: layout.Set,
	HandleStyle:    core.Style{Background: core.ColorBorder},
	HandleStyleOf: func(h dock.Handle) core.Style {
		if h.State.Active() {
			return core.Style{Background: core.ColorAccent}
		}
		return core.Style{}
	},
	RenderPanel: renderPanel,
}
```

`HandleStyleOf`, `HandleThumbStyleOf`, `RenderHandle` and `OnHandleStateChange` follow each divider's `base.ResizeHandleState` (`HandleIdle`, `HandleHovered`, `HandlePressed`, `HandleDragging`) so a dragged divider stays highlighted outside its 3-point band, while `OnDividerDrag` reports live sizes. A double click on a `ResizablePanelGroup` handle gives the two panels beside it their `Size` again; an app whose `Size` returns what `OnResize` stored puts its default back in `OnReset`.
