---
title: Formulare
description: Textfelder, Fokus, Tastatur, Auswahlen und Validierung.
group: Kernkonzepte
order: 28
---

## Textfelder

`ui.Input` ist das Textfeld der Plattform. Mit `Value` und `OnChange` hält die App den Text:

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

- `Masked` verbirgt Zeichen; `Multiline` bricht um und wächst.
- `Readonly` erlaubt Auswählen, aber nicht Bearbeiten; `Disabled` schaltet es ab.
- `KeyboardType` wählt die Telefontastatur, etwa `core.KeyboardEmail`.
- `AutoComplete` sagt dem System, was es automatisch ausfüllen soll.
- `MaxLength` begrenzt die Länge.
- `OnKeyPress` und `OnPaste` hören Tasten und Einfügen.
- `Suggest` mit einer `ui.SuggestList` bietet Vervollständigungen nach `@` oder einem anderen Auslöser.

## Fokus und Tastatur

`Ref.Focus()` fokussiert ein Feld; `cx.DismissKeyboard()` schließt die Telefontastatur. `OnFocus` und `OnBlur` verfolgen den Fokus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Halte Inhalt mit `core.EnvKeyboard` über der Telefontastatur; er bewegt sich mit der Animation der Tastatur:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Eine Scroll-View kann die Tastatur beim Ziehen ausblenden:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Auswahlen

- `ui.Switch`: eine Einstellung, die sofort gilt.
- `ui.Checkbox`: angehakt, nicht angehakt oder gemischt.
- `ui.RadioGroup` und `ui.Radio`: eins von wenigen.
- `ui.Select`: eins von vielen, in einem Dropdown oder Sheet.
- `ui.NumberInput`: eine Zahl mit `Min`, `Max`, `Step` und `Precision`.
- `ui.DatePicker` (`DefaultMonth` ist der Monat, mit dem ein leerer öffnet), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` und `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` nimmt Buchstaben wie Ziffern).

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

## Gruppierte Zeilen

`ui.FormSection` setzt Zeilen auf eine Karte, mit Titel darüber, Fußzeile darunter und Trennlinie zwischen den Zeilen. `ui.FormRow` ist eine Zeile: ein Titel, ein Detail, ein Icon oder ein Steuerelement.

- `CardStyle` ändert die Karte; `DividerInset` passt Trennlinien an.
- `LeadingWidth`, `TileSize` und `MinHeight` bemessen eine Zeile.
- `TileColor` und `IconColor` färben ein Symbol und seine Kachel, mit `SymbolFunc` und `IconColorFunc` folgt es einem Zustand, `TitleMaxLines` und `DetailMaxLines` begrenzen die Zeilenzahl, `ValueStyle` gestaltet den Wert, und `Accessory: ui.FormRowAccessoryExternal` beendet eine Zeile, die die App verlässt, mit einem Pfeil.
- `IconVariant: ui.FormRowIconPlain` zeigt das Symbol in seiner Farbe ohne Kachel, etwa für einen Zustand.
- `Menu` ist das Kontextmenü der Zeile; `SwipeLeading` und `SwipeTrailing` sind die Aktionen, die ein Wischen freilegt und die auch Screenreader anbieten. Ein vollständiges Wischen führt die erste aus, wenn sie ein `ui.SwipeActionDanger` ist.
- Für eine Einfachauswahl umschließe den Abschnitt mit `base.RadioGroup` und gib Zeilen `Role: core.RoleRadio` und `Accessory: ui.FormRowAccessoryCheck`, einen Haken an der Zeile, die `Checked` ist. In einer `ui.FormList` lässt du die Gruppe weg.

## Eine Seite aus Zeilen

`ui.FormList` ist eine scrollende Seite aus Abschnitten: Einstellungen, ein Formular oder Tausende nach Tagen gruppierte Zeilen. Mit `ui.Adapt{System: ui.SystemAuto}` ist sie auf iOS die eigene Tabelle des Systems, ein `UITableView`, mit dessen Zellen, Wischaktionen, Menüs und großer Schrift. Anderswo hat sie das Aussehen von `ui` und baut die Zeilen eines langen `core.Each` erst, wenn sie ins Bild scrollen.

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

- Ihre Kinder sind `ui.FormSection`s, `ui.FormRow`s, beliebige andere Ansichten und die Bereiche, die sie hinzufügen und entfernen, etwa `core.Each` und `core.Show`. Eine Ansicht, die keine `ui.FormRow` ist, etwa ein `ui.FormField` oder ein Auszug aus einem Protokoll, erscheint auf iOS in einer Zelle, so breit wie die Karte und so hoch, wie sie selbst ist. Mit `ui.FormRowMargin(cx)` als seitlichem Innenabstand beginnen und enden die Texte einer eigenen Zeile dort, wo die der anderen Zeilen es tun.
- Übergib `Ref` an `Scroll` eines `ui.NavHeader`, um einen großen Titel zu erhalten. `Ref.RevealKey(id, core.RevealOptions{})` scrollt anhand des Schlüssels zur Zeile eines `core.Each`.
- `OnLoadMore` läuft nahe dem Ende, aber nicht, solange `LoadingMore` true zurückgibt; dann erscheint dort ein Spinner.
- Sie hält ihr Ende von sicherem Bereich, schwebender Leiste einer `ui.TabShell` und Tastatur frei: Füge dafür keinen Innenabstand hinzu.
- Eine Zeile, die verlangt, was der Zelle des Systems fehlt, etwa `Leading`, `Below` oder ein `Style`, behält in ihrer Zelle das Aussehen von `ui`.

## Validierung

Die App besitzt die Regeln: Halte den Fehler in einem Signal, setze ihn in `OnSubmit` oder `OnBlur` und zeige ihn mit `core.Show`:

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

`AnimateLayout` auf dem `Ref` der umgebenden Ansicht animiert das Einblenden der Meldung.
