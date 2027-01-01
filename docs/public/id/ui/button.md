---
title: Button
description: Tombol, varian dan ukurannya, tombol ikon, dan tautan.
group: Komponen
order: 41
---

`ui.Button` menjalankan `OnPress` saat ditekan.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Varian dan ukuran

- `Variant`: `ButtonPrimary` (bawaan), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted`, atau `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall`, atau `SizeLarge`. Ukuran sentuh dari [`ui.SetAdapt`](../ui.md) membuat tombol lebih tinggi.
- `Icon` menambahkan ikon di depan; `Flex` berbagi lebar baris.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` menata tombol, misalnya untuk mengisi wadahnya:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Tombol ikon

`ui.IconButton` adalah ikon saja. Beri ia `Label`: pembaca layar membacakannya, dan desktop menampilkannya sebagai tooltip.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## State

`Disabled` menerima fungsi, sehingga mengikuti sinyal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` menampilkan spinner dan mengabaikan tekanan selama aksi berjalan. `BusyLabel` menampilkan pesan di sampingnya.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` menampilkan tombol setelah teks, seperti `⌘↩`. Aplikasi sendiri yang mengikat tombolnya.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Tautan

`ui.Link{Text: "Docs", Href: "/docs"}` adalah tautan berwarna aksen.

## Aksesibilitas

Tombol dibaca sebagai tombol bernama sesuai teksnya; `Label` menggantikan nama. Return dan Space menekan tombol yang fokus.

Butuh tombol dengan tampilan sendiri? Gunakan [`base.Button`](../authoring/base.md#button).
