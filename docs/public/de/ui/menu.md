---
title: Menu
description: Menüs, Kontextmenüs und ihre Einträge.
group: Komponenten
order: 52
---

`ui.Menu` öffnet Einträge von einem Button aus, in kleinen Fenstern mit [`ui.SetAdapt`](../ui.md) als Sheet von unten.

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Das Menü öffnet und schließt sich selbst; `Open` und `OnOpenChange` lassen die App es steuern.

## Einträge

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` und `OnSelect`. `Checked` zeigt einen Haken; `Disabled` schaltet ihn ab; `ui.MenuItemDanger` markiert ihn als destruktiv.
- `ui.MenuLabel` überschreibt eine Gruppe; `ui.MenuSeparator` trennt Gruppen.
- `ui.Submenu` enthält weitere Einträge. `TextFunc` ändert seinen Text an Ort und Stelle; mit `Key` bleibt es offen, wenn seine Zeile neu gerendert wird.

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

## Kontextmenüs

`ui.ContextMenu` öffnet Einträge per Rechtsklick, oder per langem Druck auf Touchscreens:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Mit `System` in [`ui.SetAdapt`](../ui.md) zeigt iOS sein eigenes Kontextmenü: Es hebt den Auslöser an, gerundet nach `Style.CornerRadius` des Menüs, und zeigt die Einträge samt Untermenüs daneben. Öffnen und Schließen meldet das System nicht; ein Menü mit `Open`, `OnOpenChange`, `OnCancel` oder `NoLongPress` oder mit einem Eintrag, den iOS nicht zeichnen kann, behält daher das Aussehen von ui.

## Tastatur

Escape oder ein Druck außerhalb schließt ein Menü. Pfeiltasten bewegen sich durch Einträge, Rechts öffnet ein Untermenü, und Return wählt.

Brauchst du ein eigenes Aussehen? Nutze [`base.Menu`](../authoring/base.md#menu).
