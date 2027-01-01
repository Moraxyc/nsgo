---
title: Menu
description: Menus, menus contextuels et leurs éléments.
group: Composants
order: 52
---

`ui.Menu` ouvre des éléments depuis un bouton, ou dans une feuille depuis le bas dans les petites fenêtres avec [`ui.SetAdapt`](../ui.md).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Le menu s'ouvre et se ferme seul ; `Open` et `OnOpenChange` permettent à l'application de le contrôler.

## Éléments

- `ui.MenuItem` : `Text`, `Icon`, `Shortcut` et `OnSelect`. `Checked` affiche une coche ; `Disabled` le désactive ; `ui.MenuItemDanger` le marque comme destructif.
- `ui.MenuLabel` titre un groupe ; `ui.MenuSeparator` sépare les groupes.
- `ui.Submenu` contient d'autres éléments. `TextFunc` change son texte sur place ; `Key` le garde ouvert quand sa ligne est rendue à nouveau.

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

## Menus contextuels

`ui.ContextMenu` ouvre des éléments au clic droit, ou à l'appui long sur écran tactile :

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Avec `System` dans [`ui.SetAdapt`](../ui.md), iOS affiche son propre menu contextuel : il soulève le déclencheur, arrondi selon le `Style.CornerRadius` du menu, et place les éléments à côté, sous-menus compris. Le système ne signale ni l'ouverture ni la fermeture ; un menu qui définit `Open`, `OnOpenChange`, `OnCancel` ou `NoLongPress`, ou qui contient un élément qu'iOS ne sait pas dessiner, garde donc l'apparence d'ui.

## Clavier

Échap ou un appui à l'extérieur ferme un menu. Les flèches parcourent les éléments, Droite ouvre un sous-menu, et Entrée choisit.

Besoin de votre propre apparence ? Utilisez [`base.Menu`](../authoring/base.md#menu).
