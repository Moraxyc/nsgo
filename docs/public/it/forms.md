---
title: Moduli
description: Campi di testo, focus, tastiera, scelte e validazione.
group: Concetti chiave
order: 28
---

## Campi di testo

`ui.Input` è il campo di testo della piattaforma. Con `Value` e `OnChange`, il testo lo tiene l'app:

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

- `Masked` nasconde i caratteri; `Multiline` va a capo e cresce.
- `Readonly` permette di selezionare ma non di modificare; `Disabled` lo disattiva.
- `KeyboardType` sceglie la tastiera del telefono, come `core.KeyboardEmail`.
- `AutoComplete` dice al sistema cosa compilare automaticamente.
- `MaxLength` limita la lunghezza.
- `OnKeyPress` e `OnPaste` ascoltano tasti e incollature.
- `Suggest` con una `ui.SuggestList` offre completamenti dopo `@` o un altro attivatore.

## Focus e tastiera

`Ref.Focus()` dà il focus a un campo; `cx.DismissKeyboard()` chiude la tastiera del telefono. `OnFocus` e `OnBlur` seguono il focus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Tieni il contenuto sopra la tastiera del telefono con `core.EnvKeyboard`; si muove con l'animazione della tastiera:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Una vista scorrevole può nascondere la tastiera al trascinamento:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Scelte

- `ui.Switch`: un'impostazione che si applica subito.
- `ui.Checkbox`: selezionato, deselezionato o misto.
- `ui.RadioGroup` e `ui.Radio`: uno tra pochi.
- `ui.Select`: uno tra molti, in un menu a tendina o un foglio.
- `ui.NumberInput`: un numero con `Min`, `Max`, `Step` e `Precision`.
- `ui.DatePicker` (`DefaultMonth` è il mese su cui si apre uno vuoto), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` e `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` accetta lettere oltre alle cifre).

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

## Righe raggruppate

`ui.FormSection` mette le righe su una scheda, con un titolo sopra, un piè di pagina sotto e un separatore tra le righe. `ui.FormRow` è una riga: un titolo, un dettaglio, un'icona o un controllo.

- `CardStyle` modifica la scheda; `DividerInset` regola i separatori.
- `LeadingWidth`, `TileSize` e `MinHeight` dimensionano una riga.
- `TileColor` e `IconColor` colorano un'icona e il suo riquadro, `SymbolFunc` e `IconColorFunc` le fanno seguire uno stato, `TitleMaxLines` e `DetailMaxLines` limitano le righe di testo, `ValueStyle` dà stile al valore e `Accessory: ui.FormRowAccessoryExternal` termina con una freccia una riga che esce dall'app.
- `IconVariant: ui.FormRowIconPlain` mostra l'icona nel suo colore senza riquadro, come quella di uno stato.
- `Menu` è il menu contestuale della riga; `SwipeLeading` e `SwipeTrailing` sono le azioni rivelate da uno scorrimento laterale, offerte anche dagli screen reader. Uno scorrimento completo esegue la prima quando è un `ui.SwipeActionDanger`.
- Per una scelta singola, avvolgi la sezione in `base.RadioGroup` e dai alle righe `Role: core.RoleRadio` e `Accessory: ui.FormRowAccessoryCheck`, un segno di spunta sulla riga che è `Checked`. In una `ui.FormList`, ometti il gruppo.

## Una pagina di righe

`ui.FormList` è una pagina di sezioni che scorre: impostazioni, un modulo o migliaia di righe raggruppate per giorno. Con `ui.Adapt{System: ui.SystemAuto}`, su iOS è la tabella del sistema, una `UITableView`, con le sue celle, i suoi scorrimenti laterali, i suoi menu e il testo grande. Altrove ha l'aspetto di `ui` e costruisce le righe di un `core.Each` lungo man mano che entrano nella vista.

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

- I suoi figli sono `ui.FormSection`, `ui.FormRow`, qualsiasi altra vista e le regioni che li aggiungono e li tolgono, come `core.Each` e `core.Show`. Una vista che non è una `ui.FormRow`, come un `ui.FormField` o un estratto di un log, su iOS appare dentro una cella, larga quanto la scheda e con la propria altezza. Dai a una riga tua `ui.FormRowMargin(cx)` come spaziatura interna ai lati perché i suoi testi inizino e finiscano dove quelli delle altre righe.
- Passa `Ref` a `Scroll` di un `ui.NavHeader` per un titolo grande. `Ref.RevealKey(id, core.RevealOptions{})` scorre fino alla riga di un `core.Each` in base alla sua chiave.
- `OnLoadMore` scatta vicino alla fine, ma non mentre `LoadingMore` restituisce true, quando lì appare un indicatore.
- Tiene la propria fine libera dall'area sicura, dalla barra flottante di una `ui.TabShell` e dalla tastiera: non aggiungere spaziatura interna per loro.
- Una riga che chiede ciò che la cella di sistema non ha, come `Leading`, `Below` o uno `Style`, mantiene l'aspetto di `ui` dentro la sua cella.

## Validazione

Le regole sono dell'app: tieni l'errore in un segnale, impostalo in `OnSubmit` o `OnBlur` e mostralo con `core.Show`:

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

`AnimateLayout` sul `Ref` della vista che lo contiene anima la comparsa del messaggio.
