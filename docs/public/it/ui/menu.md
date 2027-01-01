---
title: Menu
description: Menu, menu contestuali e le loro voci.
group: Componenti
order: 52
---

`ui.Menu` apre voci da un pulsante, o come foglio dal basso nelle finestre piccole con [`ui.SetAdapt`](../ui.md).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Il menu si apre e si chiude da sé; `Open` e `OnOpenChange` permettono all'app di controllarlo.

## Voci

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` e `OnSelect`. `Checked` mostra un segno di spunta; `Disabled` lo disattiva; `ui.MenuItemDanger` lo segna come distruttivo.
- `ui.MenuLabel` intitola un gruppo; `ui.MenuSeparator` separa i gruppi.
- `ui.Submenu` contiene altre voci. `TextFunc` cambia il suo testo sul posto; `Key` lo tiene aperto quando la sua riga viene ridisegnata.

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

## Menu contestuali

`ui.ContextMenu` apre voci con un clic destro, o una pressione prolungata sugli schermi touch:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Con `System` in [`ui.SetAdapt`](../ui.md), iOS mostra il proprio menu contestuale: solleva l'attivatore, arrotondato secondo lo `Style.CornerRadius` del menu, e mostra accanto le voci, sottomenu compresi. Il sistema non segnala apertura e chiusura, quindi un menu con `Open`, `OnOpenChange`, `OnCancel` o `NoLongPress`, o con una voce che iOS non sa disegnare, mantiene l'aspetto di ui.

## Tastiera

Esc o una pressione all'esterno chiude un menu. Le frecce scorrono le voci, Destra apre un sottomenu, e Invio sceglie.

Ti serve un aspetto tuo? Usa [`base.Menu`](../authoring/base.md#menu).
