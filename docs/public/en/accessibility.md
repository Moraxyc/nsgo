---
title: Accessibility
description: Labels, roles, values, actions and focus for screen readers and keyboards.
group: Core concepts
order: 32
---

`ui`'s components are accessible already. This page is for views you build yourself.

## What a screen reader reads

- `Label`: what it says. A text without a label reads its content.
- `Role`: what it is, such as `core.RoleButton`, `RoleHeader`, `RoleCheckbox` or `RoleAdjustable`.
- `Hint`: what activating it does.
- `LabelFunc` and `HintFunc` follow signals, such as a language change.
- `KeyShortcuts` (`KeyShortcutsFunc`) tells a screen reader which keys activate the control, spelled as `cx.OnKey` spells them with a space between alternatives, such as `"mod+k"` or `"3 f5"`. It binds nothing: call `cx.OnKey` too. `base.Button`, `base.Toggle`, `base.Checkbox` and `base.MenuItem` take it, and `ui`'s controls with a `Shortcut` report that one. macOS, Windows, Linux (GTK 4.18 and later) and the web report it; iOS, Android and the other platforms have no property for it.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` reads a group as one element, so a card's name and price come together:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` hides decoration, such as a chevron.
- `AccessibilityValue` gives a value, such as a slider's number.
- `AccessibilityOrientation` says which way a control runs, such as a vertical slider; `base.Slider` sets it.
- `Checked`, `Selected`, `Expanded`, `Busy` and `Invalid` report a control's state.
- `AccessibilityCurrent` marks the current item of a set, such as a pagination's page or a wizard's step; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` and `ui.Stepper` set it.

## Visible labels

`LabelFor` ties a text to a control: pressing the text focuses the control, and the text names it.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` names a control from several elements.

## Lists and tab panels

`RoleList` holds `RoleListItem`s, which screen readers announce with their count, as a leaderboard or a shop's rows. A view with `RoleTabPanel` that a tab lists in `Controls` is named by that tab, and by the selected one when several tabs share it:

```go
panel := new(core.Ref)
base.Tabs{Children: []core.Node{base.Tab{Label: "Candy", Controls: []*core.Ref{panel}, Selected: candy}}}
core.View{Ref: panel, Role: core.RoleTabPanel, Children: []core.Node{
	core.View{Role: core.RoleList, Children: rows}, // each row a core.View with RoleListItem
}}
```

Tests find them as `role:list`, `role:listitem` and `role:tabpanel`.

## Active descendant and controlled elements

When keyboard focus stays on a search field or combobox while arrow keys move through popup suggestions, `ActiveDescendant` (`ActiveDescendantFunc`) identifies the highlighted option and `Controls` (`ControlsFunc`) lists the elements the control owns, in declared order:

```go
listRef, optRef := new(core.Ref), new(core.Ref)
core.Input{
	Role:                 core.RoleCombobox,
	Expanded:             open.Get,
	ActiveDescendantFunc: active.Get,
	Controls:             []*core.Ref{listRef},
}
```

- Targets mounted later resolve automatically without refocusing the control.
- Unmounted, hidden, detached, duplicate, self, cross-surface, cross-confinement, and recycled `core.List` row references are cleared automatically.
- `base.List`, `base.Tree`, `base.Combobox`, `base.Select`, `base.Command`, `base.SuggestList` (via `core.Suggest`), and `base.TokenInput` wire their active row or popup option automatically while keeping keyboard focus on the list, tree, or input.
- Web maps them to `aria-activedescendant` and `aria-controls`; Linux GTK 4 exposes `active-descendant` and `controls` relations; macOS exposes `AXActiveElement` and `AXLinkedUIElements`, moving `AXFocusedUIElement` to the active row on focused lists and trees and announcing active-descendant changes on comboboxes and inputs; Windows UIA exposes `ControllerFor`, moves UIA focus to the active row on focused lists and trees (and raises `ElementSelected` on selection), and raises active-descendant announcements on comboboxes and inputs; iOS and tvOS announce active-descendant changes without moving focus. Android does the same when the runtime reports `CAP_ACTIVE_DESCENDANT`. Older Android runtimes ignore both refs. UIKit and Android `AccessibilityNodeInfo` have no native `controls` relation API. In `nsgotest`, inspect them with `App.ActiveDescendant` and `App.Controls`.

## Actions

A [context menu](ui/menu.md#context-menus), or your own `OnContextMenu`, needs no action of yours: a screen reader's own command opens it on the element, or on the canvas node, that it reads (VO-Shift-M in VoiceOver on macOS, UI Automation's `ShowContextMenu` on Windows, the `menu.popup` action on Linux, `context.menu` on a multi-line field, and the context click and long click actions on Android). In TalkBack a double tap and hold is a touch hold, which opens a `ContextMenu` as a finger does. Linux has no such action on canvas nodes and single-line text fields, where the Menu key opens the field's menu.

`AccessibilityActions` lists what a screen reader can do on an element, such as increment and decrement; `OnAccessibilityAction` handles them.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Live changes

`LiveRegion` announces a view's text when it changes. `core.LiveRegionPolite` waits; `LiveRegionAssertive` interrupts. `cx.Announce` says one message.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

A countdown or a clock takes `RoleTimer` instead: a screen reader reads it when it reaches it and does not announce each tick. Tests find it as `role:timer`.

## Focus and the keyboard

On desktops, the web and Apple TV, views that take presses and text fields, read-only ones included, are Tab stops. Disabled ones and everything in a disabled view are not. Return and Space press the focused view, and arrow keys move through tabs, radio groups and menus.

- `NoFocus` removes a stop; `Focusable` adds one.
- While a modal shows, screen readers reach only it and what shows above it, such as a menu it opened or a sheet the page opens over it.
- `View.FocusScope` confines Tab, Shift+Tab, `core.MoveFocus` and `gamepad.EnableFocusNavigation` to that view's subtree while focus is inside it without blocking pointer input outside; modals still take precedence, and `core.MoveFocusWithin` navigates within a specific `Ref`.
- When the focused view leaves the tree, as a button a progress row replaces, or when Return blurs a text field, nothing takes the focus, but Tab, `core.MoveFocus` and `gamepad.EnableFocusNavigation` go on from its place until something else is focused or pressed. To put the focus somewhere at once, call `Ref.Focus`.
- `Style.FocusVisible` draws a focus ring only for keyboard focus.
- A code editor keeps Tab for indenting until Ctrl+M, or Ctrl+Shift+M on Apple platforms, gives it to the focus ([Code editing](text.md#code-editing)).
- `Ref.Focus()` moves focus; `core.FocusedRef(cx)` and `Ref.HoldsFocus()` reflect pending focus changes within the same step so you can inspect or restore focus immediately.
- A `ui.Dialog` or `base.Dialog` focuses its first enabled control as it opens on desktops, unless you focus another (`AutoFocus`), it has an `OnConfirm`, or you set `NoAutoFocus`; so does a sheet, whose panel keeps Tab and Shift+Tab inside it and gives the focus back as it closes.
- `OnFocusIn` and `OnFocusOut`, on `core.View` and on `base` and `ui` controls, hear the focus come to the control or a part of it and leave, such as to scroll it clear of a floating bar.
- Phones with a hardware keyboard can focus pressables too.

## The user's settings

`cx.Env()` reports `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `Captions()`, `MonoAudio()`, `DifferentiateWithoutColor()`, `DimFlashingLights()`, `SwitchControl()`, `FontScale()` and `RTL()`. Each is a signal that updates when the system changes it, and reports `false` on targets without a system API for it:

- `Captions()`: iOS, tvOS, macOS and Android.
- `MonoAudio()`: iOS, tvOS, Android and Windows.
- `DifferentiateWithoutColor()`: iOS, tvOS, macOS and watchOS.
- `DimFlashingLights()`: iOS, tvOS (16.4+) and macOS (13.3+).
- `SwitchControl()`: iOS, tvOS, macOS, watchOS and Android (Switch Access).

Text is drawn at the size the app sets, the same on every device, and follows the user's text size unless `NoFontScaling` is set.

## Canvas accessibility

Custom-drawn `core.Canvas` controls expose semantic children to screen readers and `nsgotest` through `Drawing.Node(core.CanvasNode{...})`. Each node carries an `ID`, `Bounds`, `Role`, `Label`, `Hint`, numeric range (`Value`, `Min`, `Max`, `Step`) and `ValueText`, states (`Selected`, `Disabled`, `Expanded`, tri-state `Checked`, `Busy`), `Orientation` as a view's `AccessibilityOrientation`, `Live` region, and `Actions`. Handle screen-reader actions on `core.Canvas.OnAccessibilityAction` and move focus programmatically with `Ref.SetAccessibilityFocusNode(id)`.

A canvas is an image to assistive technology, named by its `Label`; one without a label is an unlabelled image, which accessibility audits report. Set `ElementsHidden` on a canvas that only decorates, or draws a scene whose meaning other views carry, to hide it and its nodes on every platform (`aria-hidden` on the web).

## Target support

| Target | Assistive technology | Standard views | `CanvasNode` |
| --- | --- | --- | --- |
| macOS | VoiceOver (`NSAccessibility`) | Supported | Supported |
| iOS | VoiceOver (`UIAccessibility`) | Supported | Supported |
| tvOS | VoiceOver (`UIAccessibility` + Focus Engine) | Supported | Supported |
| Android | TalkBack (`AccessibilityNodeInfo` / `AccessibilityNodeProvider`) | Supported | Supported |
| Windows | Narrator / NVDA (UI Automation) | Supported (standard UIA patterns; no custom-action menu) | Partial (`Invoke`, `RangeValue`, `Toggle`, `ExpandCollapse`, `SelectionItem`, live regions, focus; `CanvasActionScroll` / `CanvasActionDismiss` fall back to keyboard or pointer) |
| Linux | Orca (GTK 4 `GtkAccessible` / AT-SPI) | Partial (no GTK grouping or custom-action menu) | Supported |
| Web | VoiceOver / NVDA / JAWS (WAI-ARIA DOM) | Supported (standard keyboard actions; no custom-action menu) | Supported |
| watchOS | VoiceOver (SwiftUI modifiers) | Partial (labels, hints, values, traits, Digital Crown; no live regions or programmatic focus) | Unsupported (no-op; canvas draws normally with view-level label/hint) |
| HarmonyOS | HarmonyOS Screen Reader (ArkUI) | Partial (labels, hints, disabled/invalid, `Announce`; no roles, focus, or actions yet) | Unsupported (no-op; canvas draws normally with view-level label/hint) |
| Mini programs | Host ARIA attributes | Partial (roles, labels, states, `aria-live`; no ranges, focus, or actions) | Unsupported (no-op; canvas draws normally with view-level ARIA) |
| Mini games | None (canvas-only runtime) | Fallback (kept in engine/`nsgotest`; no host accessibility tree) | Unsupported (no-op; inspectable in `nsgotest`) |
| TUI | Terminal emulator screen reader | Fallback (keyboard Tab focus supported; no OS accessibility tree) | Unsupported (empty cell box; inspectable in `nsgotest`) |
