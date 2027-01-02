---
title: Input
description: The platform's text field, with focus and the keyboard.
group: Components
order: 43
---

`ui.Input` is the platform's text field. With `Value` and `OnChange`, the app holds its text.

```go preview=input/basic
name := core.NewSignal(cx, "")
ui.Input{
	Value:       name.Get,
	OnChange:    name.Set,
	Placeholder: "Your name",
	TestID:      "name",
}
```

`OnSubmit` runs on Return. Set the value to `""` to clear the field:

```go preview=input/submit
draft := core.NewSignal(cx, "")
ui.Input{Value: draft.Get, OnChange: draft.Set, Placeholder: "New task",
	OnSubmit: func(string) { add(); draft.Set("") }}
```

With `DefaultValue` instead of `Value`, the field keeps its own text.

## Options

- `Multiline` wraps and grows; `Masked` hides characters.
- `Readonly` allows selecting but not editing; `Disabled` turns it off.
- `MaxLength` caps the length.
- `KeyboardType`, `ReturnKeyType` and `AutoComplete` tune the phone keyboard and autofill.
- `InputSource` switches the keyboard layout while focused, such as to English for a code field.

```go
ui.Input{Masked: true, Value: password.Get, OnChange: password.Set,
	AutoComplete: core.AutoCompletePassword}
```

## Style

`Style` replaces only what it sets: height, font, colors. `ui.Field` is a field with no frame of its own, for text that looks plain but edits:

```go
ui.Input{Placeholder: "Filter", Style: core.Style{Height: core.Pt(ui.SizeSmall.Height()), FontSize: 12}}
ui.Field{DefaultValue: "Untitled", Style: core.Style{FontSize: 24, FontWeight: ui.Bold,
	Background: core.Transparent, BorderWidth: core.Zero}}
```

## Focus and events

`Ref` focuses and blurs the field, moves its selection (`SetSelection`, which waits while [an input method composes](../forms.md#values-set-while-composing)), replaces the selection or inserts at the caret as one edit (`InsertText`), ends an input method's composition (`CommitComposition`), and runs the edit menu's actions (`Cut`, `Copy`, `Paste`, `SelectAll`, `Undo`, `Redo`). `OnFocus`, `OnBlur`, `OnKeyPress`, `OnPaste` and `OnSelectionChange` follow what the user does.

When [sending a draft](../forms.md#sending-a-draft) mid-composition, wait for `OnCompositionChange` with `Composing: false` after `Ref.CommitComposition` before reading or clearing the field.

The field shows the platform's edit menu. Put it in a `ui.ContextMenu`'s `Trigger`, or set `OnContextMenu`, to show your own instead. Selection stays native. `Ref.EditActions` says what the platform's menu would have offered when it opened:

```go
field := &core.Ref{}
ui.ContextMenu{Trigger: ui.Input{Ref: field}, Children: []core.Node{
	ui.MenuItem{Text: "Cut", OnSelect: field.Cut,
		Disabled: func() bool { return field.EditActions()&core.EditCut == 0 }},
	ui.MenuItem{Text: "Paste", OnSelect: field.Paste,
		Disabled: func() bool { return field.EditActions()&core.EditPaste == 0 }},
}}
```

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Keep content above the phone keyboard with `core.EnvKeyboard` ([Forms](../forms.md#focus-and-the-keyboard)).

## Validation

The app owns the rules ([Forms](../forms.md#validation)):

```go preview=input/validation
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{Value: email.Get, OnChange: email.Set, Label: "Email",
		Invalid: func() bool { return err.Get() != "" },
		OnSubmit: func(string) {
			if !strings.Contains(email.Get(), "@") {
				err.Set("Enter an email address.")
			} else {
				err.Set("")
			}
		}},
	core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}},
)
```

`Invalid` tells screen readers and gives the field a red rim, focused or not. An `AriaInvalid` style of your own replaces it. The other `ui` controls that take `Invalid` show it too.

## Accessibility

Give a field with no visible label a `Label`: a placeholder is not a label.
