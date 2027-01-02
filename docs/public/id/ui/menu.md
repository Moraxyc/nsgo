---
title: Menu
description: Menu, menu konteks, dan itemnya.
group: Komponen
order: 52
---

`ui.Menu` membuka item dari tombol, atau sebagai sheet dari bawah di jendela kecil dengan [`ui.SetAdapt`](../ui.md).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Menu membuka dan menutup sendiri; `Open` dan `OnOpenChange` memungkinkan aplikasi mengendalikannya.

## Item

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut`, dan `OnSelect`. `Checked` menampilkan centang; `Disabled` menonaktifkannya; `ui.MenuItemDanger` menandainya sebagai destruktif.
- `ui.MenuLabel` menjadi judul grup; `ui.MenuSeparator` memisahkan grup.
- `ui.Submenu` memuat item lainnya. `TextFunc` mengubah teksnya di tempat; `Key` membuatnya tetap terbuka saat barisnya dirender ulang.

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

## Menu konteks

`ui.ContextMenu` membuka item dengan klik kanan, atau tekan lama di layar sentuh:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Dengan `System` di [`ui.SetAdapt`](../ui.md), iOS menampilkan menu konteksnya sendiri: pemicunya terangkat, membulat sesuai `Style.CornerRadius` menu, dan item beserta submenunya tampil di sampingnya. Sistem tidak melaporkan saat menu dibuka atau ditutup, jadi menu yang memakai `Open`, `OnOpenChange`, `OnCancel`, atau `NoLongPress`, atau berisi item yang tidak bisa digambar iOS, tetap bertampilan ui.

## Keyboard

Escape atau tekan di luar menutup menu. Tombol panah berpindah antar-item, Kanan membuka submenu, dan Return memilih.

Butuh tampilan sendiri? Gunakan [`base.Menu`](../authoring/base.md#menu).
