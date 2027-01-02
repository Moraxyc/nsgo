---
title: Gaya dan tema
description: Gaya bertipe, kelas Tailwind, gaya state, serta tema terang dan gelap.
group: Konsep inti
order: 22
---

## Sebuah gaya

`core.Style` memuat tata letak, tampilan, dan teks sebuah kotak dalam satu nilai Go. Field yang tidak diatur tetap kosong, sehingga gaya bisa digabung: `Merge` hanya mengambil yang diatur gaya berikutnya, dan anak mewarisi field teks.

```go
card := core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Padding:      core.All(16),
	Gap:          12,
	BorderWidth:  1,
	BorderColor:  core.ColorBorder,
}
```

- **Warna**: `core.RGB`, `core.RGBA`, `core.ParseColor` (termasuk `currentColor` dan `color-mix()`), `core.CurrentColor`; `core.Transparent` menghapusnya.
- **Bentuk**: sudut, garis tepi, outline, bayangan, dan gradien, seperti CSS. `BorderCurveContinuous` membulatkan sudut seperti iOS.
- **Efek**: filter, mask, mode blend, transformasi 3D, dan transisi.
- **Latar belakang**: `BackdropFilters` memburamkan yang ada di belakang view. `GlassEffect` menggambar Liquid Glass di macOS dan iOS 26, dan tiruannya di tempat lain.
- `core.Zero` menyetel panjang menjadi kosong di atas gaya yang memberinya nilai.

```go
core.View{Style: core.Style{
	CornerRadii: core.Corners{TopLeft: 28, BottomRight: 28},
	BorderCurve: core.BorderCurveContinuous,
	Shadows:     []core.BoxShadow{core.Ring(1, core.RGBA(0x000000, 0.08)), ui.Shadow(0, 8, 24, -6, ui.Black(0.18))},
}}
```

## State

`Hover`, `Focus`, `Active`, `Selected`, `Checked`, `Disabled`, dan lainnya adalah gaya yang berlaku selama state itu ada.

```go
core.View{
	OnPress: func(core.PressEvent) { open() },
	Style: core.Style{
		Background: core.RGB(0x007aff),
		Active:     &core.Style{Opacity: core.Alpha(0.85)},
		Hover:      &core.Style{Background: core.RGB(0x006be0)},
	},
	Disabled: func() bool { return saving },
}
```

`Active` mengikuti tekanan, jadi view butuh handler tekan. Gaya state saja tidak membuat view bisa ditekan atau difokuskan.

## Kelas

`Class` menerima kelas Tailwind CSS 4, dengan tema dan palet bawaan Tailwind. Kelas digabung di bawah gaya, jadi gaya yang menang.

```go
core.View{Class: "flex items-center gap-3 rounded-xl border border-zinc-200 bg-white p-4 shadow-sm dark:border-zinc-800 dark:bg-zinc-900"}
```

- `ClassFunc` mengikuti sinyal.
- Varian state berfungsi: `hover:`, `checked:`, `group-hover:`, `peer-checked:`, `aria-checked:`, `data-open:`.
- Varian lingkungan: `dark:`, `rtl:`, `pointer-fine:`, `pointer-coarse:`.
- Kueri kontainer: `@container` menjadikan view sebuah kontainer, dan `@md:`, `@max-md:` serta `@[480px]:` mengikuti lebarnya, bukan lebar jendela.
- Selektor bebas seperti `[&_svg]:size-4` dan `has-[>svg]:px-3` cocok dengan elemen NSGo.
- Peran palet bisa dipakai sebagai warna: `bg-surface`, `hover:bg-surface-hover`, `bg-accent`, `text-text-muted/70`.

## Tema

`core.Theme` memiliki palet terang dan palet gelap, radius sudut, dan font. Peran palet mencakup `Background`, `Surface`, `Text`, `TextMuted`, `Border`, `Accent`, dan `Danger`.

```go
theme := core.DefaultTheme()
theme.Light.Accent, theme.Dark.Accent = core.RGB(0xbd481b), core.RGB(0xed986e)
theme.Radius = 10
cx.SetTheme(theme)
```

- `cx.SetTheme` memberi tema pada scope dan semua di bawahnya, sehingga sidebar bisa punya temanya sendiri.
- `core.ParseTheme` membaca file tema YAML, atau variabel CSS tema shadcn/ui.
- `ui.WarmDuskTheme()` adalah tema hangat siap pakai.
- `theme.Dynamic = true` menampilkan tema dengan warna dinamis sistem bila perangkat memilikinya (Material You di Android 12 ke atas) dan mengikuti wallpaper baru di tempat; `cx.Env().DynamicColors()` membaca peran Material 3-nya.
- `theme.Mapped(s)` melewatkan setiap warna tema melalui `core.ColorMap`, sehingga warna yang ditulis dalam satu palet tampil di palet lain: `core.NewAnchorScheme` memetakan warna pilihan ke pasangannya dan menginterpolasi sisanya, sedangkan `core.OKLCHScheme` dan `core.HCTScheme` menggeser kecerahan, rona, dan kroma. `s.Map(c)` memetakan satu warna.
- `cx.SetAppearance` memaksa terang atau gelap; `core.AppearanceSystem` mengikuti sistem. `cx.Dark()` memberi tahu mana yang tampil.

## Warna di komponen

Warna tema semantik (`core.Color*`, `ui.Color*`, `core.ThemeColor`) adalah nilai `core.Color` yang ditempatkan langsung di field `Style` (`Background`, `Color`, `BorderColor`, `Hover`, dll.), agar view mengikuti perubahan tema dan tampilan tanpa `StyleFunc`:

```go
row := core.Style{
	Gap:          12,
	Padding:      core.Symmetric(12, 16),
	CornerRadius: 8,
	Background:   core.ColorSurface,
	BorderWidth:  1,
	BorderColor:  core.ColorBorder,
	Hover:        &core.Style{Background: core.ColorSurfaceHover},
}

core.HStack(row,
	core.Text{Content: "Hello", Style: core.Style{FontSize: 15, Color: core.ColorText}},
)
```

- `core.Color*` (`ColorBackground`, `ColorSurface`, `ColorText`, `ColorTextMuted`, `ColorBorder`, `ColorAccent`, `ColorDanger` dan lainnya) serta `ui.Color*` (`ColorInset`, `ColorRaised`, `ColorLine`, `ColorFaint`, `ColorCode` dan lainnya) adalah nilai `core.Color` yang ditempatkan langsung di field `Style`, diselesaikan dari palet scope saat commit untuk tema terang, gelap, dan kustom tanpa `StyleFunc`.
- `core.ThemeColor("card")` mengembalikan `core.Color` untuk token `Palette.Colors` apa pun (termasuk nama shadcn/ui), dan `.Faded(0.15)`, `.WithAlpha`, `.Mix` (`ui.Mix`), serta `.Over` langsung bergabung pada warna semantik.
- Untuk warna berbasis sinyal atau menggambar di kanvas, selesaikan peran dengan `cx.ResolveColor` atau baca `ui.ColorsOf(cx)` (dan `ui.TintsOf(cx)`) di dalam `StyleFunc` atau `Canvas.Draw`.

## Kursor

Biarkan penunjuk apa adanya pada elemen yang bisa ditekan: mereka tetap memakai panah platform. `Style.Cursor` untuk hal yang tidak bisa diungkapkan panah, seperti `core.CursorText` atau `core.CursorColResize`. `Style.CursorImage` menerima gambar khusus di desktop dan web, dengan `Image2x` dan `Image3x` untuk layar padat. PNG, GIF, atau WebP beranimasi diputar selama penunjuk berada di atas view pada aplikasi yang aktif.
