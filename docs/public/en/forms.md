---
title: Forms
description: Text fields, focus, the keyboard, choices and validation.
group: Core concepts
order: 28
---

## Text fields

`ui.Input` is the platform's text field. With `Value` and `OnChange`, the app holds the text:

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `OnSubmit` runs on Return with your `Value`, as `OnChange` last left it, or with the field's text when you set none.
- `Masked` (`MaskedFunc`) hides characters; `Multiline` wraps and grows.
- `Readonly` (`ReadonlyFunc`) allows selecting but not editing, and Return still runs `OnSubmit`; `Disabled` turns it off.
- `KeyboardType` (`KeyboardTypeFunc`) picks the phone keyboard, such as `core.KeyboardEmail`; `ReturnKeyType` (`ReturnKeyTypeFunc`) and `SubmitBehavior` (`SubmitBehaviorFunc`) update what Return shows and does in place without losing focus or selection.
- `ContinueLists` goes on with a Markdown list as the user breaks the line in a multiline field, and ends it in an item without words; `chat.Composer` has it too.
- `AutoComplete` tells the system what to autofill.
- `MaxLength` caps the length.
- `OnKeyPress` and `OnPaste` hear keys and pastes; with `PasteBehavior: core.PasteReport`, call `Ref.InsertText` to replace the selection or insert at the caret as one edit obeying single-line, `MaxLength`, `Readonly` and `Disabled` rules without firing another paste.
- On macOS, Windows, Linux and the web, `Ref.SetSelection` and `Ref.InsertText` reveal the caret while the field has the focus and keep an unfocused field's viewport still. On macOS, a nonempty selection reveals the range's end regardless of selection direction.
- `OnContextMenu` replaces the platform's edit menu with your own: on a right-click, Control-click or the [context menu key](ui/menu.md#context-menus), and the touch edit menu on iOS 16 and later and Android (`ContextMenuEvent.Anchor` gives the selected lines' or field's vertical band so a menu opens beside the text rather than over it). Selection stays native. `Ref.EditActions` says which of `Cut`, `Copy`, `Paste`, `SelectAll`, `Undo` and `Redo` the field offered, and `Ref` runs them. A field in a `ContextMenu`'s trigger opens that menu instead.
- On iOS a custom editor can supply `Input.IOS.HistoryActions`, a function returning the available `EditUndo` and `EditRedo` bits, and run them in `OnEditAction`. Return zero for an empty history. Leave the function nil for UIKit's own undo history.
- `Suggest` with a `ui.SuggestList` offers completions after `@` or another trigger, and with `Several` it stays open for more rows while Command or Control is down.

## Values set while composing

The field holds back a `Value` you set while an input method composes, so it never breaks the composition. If the user cancels, the field shows the last value you set, with no `OnChange`. If they commit text `OnChange` hasn't heard, that edit is newer: `OnChange` hears it made to your value, or on HarmonyOS to the text from before it. On macOS, iOS, Android and the web `OnChange` hears text as it's composed, so your value stays when that text is committed unchanged. On Windows and Linux `OnChange` hears it only on commit.

A selection you set while composing, with `Ref.SetSelection` or `SelectedRange`, waits by the same rule: the field selects the last one once the composition ends, after your `Value`, and drops it if the text was edited or you set another `Value` since. HarmonyOS and mini programs don't tell NSGo about compositions, so a `Value` or selection you set there applies at once.

## Sending a draft

On macOS, `OnCompositionChange` reports an explicit nonempty replacement in `Composition.Replacement` throughout composition. The UTF-16 range refers to the original field text. In a rich editor it refers to the hidden input's local window. A stale range is omitted. Other compositions and the end event leave it nil.

`Ref.CommitComposition` requests a commit. On Windows, Linux and in headless tests the draft may still lack the word being composed when the call returns. Wait for `OnCompositionChange` with `Composing: false` before reading and clearing the draft. It follows the final `OnChange`. When the user isn't composing, send immediately: there's no event to wait for.

```go
draft, field := core.NewSignal(cx, ""), &core.Ref{}
var composing, pending bool
send := func() {
	if composing {
		pending = true
		field.CommitComposition()
		return
	}
	deliver(draft.GetUntracked())
	draft.Set("")
}
return core.VStack(core.Style{},
	ui.Input{Ref: field, Value: draft.Get, OnChange: draft.Set,
		OnCompositionChange: func(c core.Composition) {
			composing = c.Composing
			if !composing && pending {
				pending = false
				send()
			}
		}},
	ui.Button{Text: "Send", OnPress: send},
)
```

`chat.Composer` waits for the commit for you, including in drafts with inline tokens. Return sends its draft on desktops and breaks the line on phones and tablets, unless `SubmitBehavior` says otherwise; `SubmitBehaviorFunc` follows a "Press Return to send" setting while the user writes. `base.TokenInput.OnCompositionChange` reports the end after updating the token draft.

`Variant: chat.ComposerInline` puts the whole composer in one row, 40 points high with a one-line draft: `Accessory`, the text, `Trailing`, then Send or Stop. The buttons stay beside the last line as the draft grows to `MaxLines`, ten by default, and then scrolls. The default, `chat.ComposerStacked`, keeps the controls in a row below the text.

## Focus and the keyboard

`Ref.Focus()` focuses a field; `cx.DismissKeyboard()` closes the phone keyboard. `OnFocus` and `OnBlur` follow focus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Keep content above the phone keyboard with `core.EnvKeyboard`; it moves with the keyboard's animation, and combines cleanly with `core.EnvSafeArea` without adding an extra bottom safe-area gap:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

A scroll view can hide the keyboard on drag:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Choices

- `ui.Switch`: a setting that applies at once.
- `ui.Checkbox`: checked, unchecked or mixed.
- `ui.RadioGroup` and `ui.Radio`: one of a few.
- `ui.Select`: one of many, in a dropdown or sheet.
- `ui.NumberInput`: a number with `Min`, `Max`, `Step` and `Precision`; `Live` reports a number in range as it is typed, before the field is left, and `OnSubmit` reports Return.
- `ui.DatePicker` (`DefaultMonth` is the month an empty one opens on), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` and `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` takes letters as well as digits).
- `ui.ShortcutInput`: records a keyboard shortcut for a settings page. Focused, the next key pressed with its modifiers is its value, a stroke as the keymap binds it (`"ctrl+shift+t"`), and the app's shortcuts do not run; Escape ends the recording and Backspace clears it.

What is typed in a `ui.TagInput` becomes a tag on Return, at a comma or when the field loses focus, and what `Accept` refuses stays as text. `OnDraftChange` hears that text, so Save can stop on it rather than leave it out:

```go
draft := core.NewSignal(cx, "")
ui.TagInput{Label: "Domains", Tags: domains.Get, OnChange: domains.Set, Accept: validDomain, OnDraftChange: draft.Set}
ui.Button{Text: "Save", OnPress: func() {
	if draft.Get() != "" {
		problem.Set("Finish or remove " + draft.Get())
		return
	}
	save(domains.Get())
}}
```

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## Grouped rows

`ui.FormSection` puts rows on a card, with a title above and a footer below, and a divider between rows. `ui.FormRow` is one row: a title, a detail, an icon or a control. Its `Style` merges over the row's, such as a `Hover` fill, which rows have none of by default.

- `CardStyle` changes the card; `DividerInset` adjusts dividers.
- `LeadingWidth`, `TileSize` and `MinHeight` size a row.
- A `Control` too wide to leave the text a readable width, about two words, goes under it. `Style: core.Style{Wrap: core.NoWrap}` keeps it beside the text.
- `TileColor` and `IconColor` color an icon and its tile, `SymbolFunc` and `IconColorFunc` have it follow a state, `TitleMaxLines` and `DetailMaxLines` limit the lines, `ValueStyle` styles the value, and `Accessory: ui.FormRowAccessoryExternal` ends a row that leaves the app in an arrow.
- `IconVariant: ui.FormRowIconPlain` shows the icon in its color without a tile, as a state's.
- `Menu` is the row's context menu; `SwipeLeading` and `SwipeTrailing` are the actions a swipe reveals, which screen readers offer as well. A full swipe runs the first when it is a `ui.SwipeActionDanger`.
- For a single choice, wrap the section in `base.RadioGroup` and give rows `Role: core.RoleRadio` and `Accessory: ui.FormRowAccessoryCheck`, a checkmark on the row that is `Checked`. In a `ui.FormList`, leave the group out.

## A page of rows

`ui.FormList` is a page of sections that scrolls: settings, a form, or thousands of rows grouped by day. With `ui.Adapt{System: ui.SystemAuto}`, on iOS it is the system's own table, a `UITableView`, with its cells, swipes, menus and large text. Elsewhere it has `ui`'s look and builds the rows of a long `core.Each` as they scroll in.

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- Its children are `ui.FormSection`s, `ui.FormRow`s, any other views, and the regions that add and remove them, such as `core.Each` and `core.Show`. A view that is no `ui.FormRow`, such as a `ui.FormField` or an excerpt of a log, shows inside a cell on iOS, as wide as the card and as tall as it is. Pad a row of your own with `ui.FormRowMargin(cx)` at its sides for its texts to start and end where the other rows' do.
- Give `Ref` to a `ui.NavHeader`'s `Scroll` for a large title. `Ref.RevealKey(id, core.RevealOptions{})` scrolls to the row of a `core.Each` by its key.
- `OnLoadMore` runs as the end comes near and not while `LoadingMore` returns true, when a spinner shows there.
- It keeps its end clear of the safe area, a `ui.TabShell`'s floating bar and the keyboard: add no padding for them.
- A row that asks for what the system's cell lacks, such as `Leading`, `Below` or a `Style`, keeps `ui`'s look inside its cell.

## Validation

The app owns the rules: keep the error in a signal, set it in `OnSubmit` or `OnBlur`, and show it with `core.Show`:

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

`AnimateLayout` on the `Ref` of the view around it animates the message in.
