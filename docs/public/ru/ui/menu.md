---
title: Menu
description: Меню, контекстные меню и их пункты.
group: Компоненты
order: 52
---

`ui.Menu` открывает пункты от кнопки, а в маленьких окнах с [`ui.SetAdapt`](../ui.md) — листом снизу.

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Меню открывается и закрывается само; `Open` и `OnOpenChange` позволяют приложению им управлять.

## Пункты

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` и `OnSelect`. `Checked` показывает галочку; `Disabled` отключает пункт; `ui.MenuItemDanger` помечает его как разрушительный.
- `ui.MenuLabel` озаглавливает группу; `ui.MenuSeparator` разделяет группы.
- `ui.Submenu` содержит другие пункты. `TextFunc` меняет его текст на месте; `Key` оставляет его открытым, когда его строка перерисовывается.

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

## Контекстные меню

`ui.ContextMenu` открывает пункты по правому клику или по долгому нажатию на сенсорных экранах:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

С `System` в [`ui.SetAdapt`](../ui.md) iOS показывает собственное контекстное меню: приподнимает триггер, скруглённый по `Style.CornerRadius` меню, и выводит рядом пункты вместе с подменю. Об открытии и закрытии система не сообщает, поэтому меню с `Open`, `OnOpenChange`, `OnCancel` или `NoLongPress` либо с пунктом, который iOS не может нарисовать, сохраняет вид ui.

## Клавиатура

Escape или нажатие снаружи закрывает меню. Стрелки перемещают по пунктам, стрелка вправо открывает подменю, а Return выбирает.

Нужно своё оформление? Используйте [`base.Menu`](../authoring/base.md#menu).
