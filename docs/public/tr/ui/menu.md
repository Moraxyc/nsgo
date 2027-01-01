---
title: Menu
description: Menüler, bağlam menüleri ve öğeleri.
group: Bileşenler
order: 52
---

`ui.Menu` öğeleri bir düğmeden açar; [`ui.SetAdapt`](../ui.md) ile küçük pencerelerde alttan bir sayfa olarak açar.

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Menü kendiliğinden açılıp kapanır; `Open` ve `OnOpenChange` uygulamanın onu denetlemesini sağlar.

## Öğeler

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` ve `OnSelect`. `Checked` bir onay işareti gösterir; `Disabled` onu kapatır; `ui.MenuItemDanger` onu yıkıcı olarak işaretler.
- `ui.MenuLabel` bir gruba başlık verir; `ui.MenuSeparator` grupları ayırır.
- `ui.Submenu` daha fazla öğe içerir. `TextFunc` metnini yerinde değiştirir; `Key`, satırı yeniden çizildiğinde onu açık tutar.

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

## Bağlam menüleri

`ui.ContextMenu`, öğeleri sağ tıklamayla veya dokunmatik ekranlarda uzun basışla açar:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

[`ui.SetAdapt`](../ui.md) içinde `System` ayarlandığında iOS kendi bağlam menüsünü gösterir: tetikleyiciyi menünün `Style.CornerRadius` değerine göre yuvarlatılmış olarak kaldırır ve öğeleri alt menülerle birlikte yanında listeler. Sistem açılıp kapanmayı bildirmez; bu yüzden `Open`, `OnOpenChange`, `OnCancel` veya `NoLongPress` ayarlayan ya da iOS'un çizemediği bir öğe içeren menü ui görünümünü korur.

## Klavye

Escape veya dışarıya basış bir menüyü kapatır. Ok tuşları öğeler arasında gezinir, Sağ bir alt menü açar ve Return seçer.

Kendi görünümünüz mü gerekiyor? [`base.Menu`](../authoring/base.md#menu) kullanın.
