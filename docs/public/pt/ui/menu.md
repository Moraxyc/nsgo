---
title: Menu
description: Menus, menus de contexto e seus itens.
group: Componentes
order: 52
---

`ui.Menu` abre itens a partir de um botão, ou como sheet vindo de baixo em janelas pequenas com [`ui.SetAdapt`](../ui.md).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

O menu abre e fecha sozinho; `Open` e `OnOpenChange` deixam o app controlá-lo.

## Itens

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` e `OnSelect`. `Checked` mostra uma marca; `Disabled` o desativa; `ui.MenuItemDanger` o marca como destrutivo.
- `ui.MenuLabel` dá título a um grupo; `ui.MenuSeparator` separa grupos.
- `ui.Submenu` contém mais itens. `TextFunc` muda seu texto no lugar; `Key` o mantém aberto quando sua linha é renderizada de novo.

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

## Menus de contexto

`ui.ContextMenu` abre itens com clique direito, ou toque longo em telas de toque:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Com `System` em [`ui.SetAdapt`](../ui.md), o iOS mostra seu próprio menu de contexto: ele levanta o gatilho, arredondado conforme o `Style.CornerRadius` do menu, e mostra os itens ao lado, submenus incluídos. O sistema não informa a abertura nem o fechamento, então um menu com `Open`, `OnOpenChange`, `OnCancel` ou `NoLongPress`, ou com um item que o iOS não consegue desenhar, mantém a aparência do ui.

## Teclado

Escape ou um toque fora fecha um menu. As setas percorrem os itens, Direita abre um submenu, e Return escolhe.

Precisa de aparência própria? Use [`base.Menu`](../authoring/base.md#menu).
