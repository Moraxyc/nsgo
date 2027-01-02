---
title: Aksesibilitas
description: Label, peran, nilai, aksi, dan fokus untuk pembaca layar dan keyboard.
group: Konsep inti
order: 32
---

Komponen `ui` sudah aksesibel. Halaman ini untuk view yang Anda bangun sendiri.

## Yang dibaca pembaca layar

- `Label`: yang diucapkan. Teks tanpa label membacakan isinya.
- `Role`: jenisnya, seperti `core.RoleButton`, `RoleHeader`, `RoleCheckbox`, atau `RoleAdjustable`.
- `Hint`: apa yang terjadi bila diaktifkan.
- `LabelFunc` dan `HintFunc` mengikuti sinyal, seperti perubahan bahasa.
- `KeyShortcuts` (`KeyShortcutsFunc`) memberi tahu pembaca layar tombol mana yang mengaktifkan kontrol, ditulis seperti pada `cx.OnKey` dengan spasi di antara alternatif, seperti `"mod+k"` atau `"3 f5"`. Ini tidak mengikat tombol apa pun: panggil juga `cx.OnKey`. `base.Button`, `base.Toggle`, `base.Checkbox`, dan `base.MenuItem` menerimanya, dan kontrol `ui` yang memiliki `Shortcut` melaporkan pintasan itu. macOS, Windows, Linux (GTK 4.18 ke atas), dan web melaporkannya; iOS, Android, dan platform lain tidak memiliki properti untuk itu.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` membaca satu grup sebagai satu elemen, sehingga nama dan harga kartu dibacakan bersama:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` menyembunyikan dekorasi, seperti chevron.
- `AccessibilityValue` memberi nilai, seperti angka slider.
- `AccessibilityOrientation` menyebut arah sebuah kontrol, seperti slider vertikal; `base.Slider` mengaturnya.
- `Checked`, `Selected`, `Expanded`, `Busy`, dan `Invalid` melaporkan state kontrol.
- `AccessibilityCurrent` menandai item saat ini dalam suatu kumpulan, seperti halaman paginasi atau langkah wizard; `base.Pagination`, `base.Link`, `ui.Breadcrumbs`, dan `ui.Stepper` mengaturnya.

## Label yang terlihat

`LabelFor` mengikat teks ke kontrol: menekan teks memfokuskan kontrol, dan teks itu menamainya.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` menamai kontrol dari beberapa elemen.

## Aksi

`AccessibilityActions` mendaftar apa yang bisa dilakukan pembaca layar pada elemen, seperti menaikkan dan menurunkan; `OnAccessibilityAction` menanganinya.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Perubahan langsung

`LiveRegion` mengumumkan teks view saat berubah. `core.LiveRegionPolite` menunggu; `LiveRegionAssertive` menyela. `cx.Announce` mengucapkan satu pesan.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Fokus dan keyboard

Di desktop, web, dan Apple TV, view yang menerima tekanan adalah perhentian Tab. Return dan Space menekan view yang fokus, dan tombol panah berpindah antar-tab, grup radio, dan menu.

- `NoFocus` menghapus perhentian; `Focusable` menambahkannya.
- `Style.FocusVisible` menggambar cincin fokus hanya untuk fokus keyboard.
- `Ref.Focus()` memindahkan fokus; `core.FocusedRef(cx)` mengingat posisinya, untuk dipulihkan nanti.
- Ponsel dengan keyboard fisik juga bisa memfokuskan elemen yang bisa ditekan.

## Pengaturan pengguna

`cx.Env()` melaporkan `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()`, dan `RTL()`. Teks mengikuti ukuran teks pengguna kecuali `NoFontScaling` diatur.
