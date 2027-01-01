---
title: Referensi komponen
description: Komponen yang paling sering dipakai, varian, state, dan aksesibilitasnya.
group: Komponen
order: 40
---

Ini adalah komponen `ui`: bergaya, bertema, dan aksesibel. Setiap halaman dimulai dengan contoh terpendek. [Galeri](https://nsgo.dev/gallery/) memperagakan setiap komponen di browser.

## Menyesuaikan dengan perangkat dan jendela

Komponen punya satu ukuran, bentuk, dan tampilan di setiap perangkat. `ui.SetAdapt` di root menyesuaikannya, tiap cara secara terpisah:

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch` membuat tombol setinggi 40, 44, dan 48 poin, field setinggi tombol bawaan, dan baris formulir minimal 48 poin. `ui.TouchAuto` menerapkannya di layar sentuh, di browser ponsel juga.
- `Compact` membuka dialog, menu, dan pemilih sebagai sheet dari bawah. `ui.CompactAuto` menerapkannya selama jendela lebih sempit dari 600 poin.
- `System` menampilkan switch milik platform. `ui.SystemAuto` menerapkannya di macOS dan iOS; `ui.SystemOn` menambahkan Android. Di iOS, tombol, menu, pilihan, tab tersegmen, bilah kemajuan, pengukur, dan spinner juga milik UIKit, dengan Liquid Glass sejak iOS 26, `ui.FormList` adalah tabelnya ([halaman berisi baris](forms.md#halaman-berisi-baris)), dan bagian formulir di tempat lain memakai ukuran sistem; kontrol yang meminta hal yang tidak dimiliki UIKit, seperti pilihan dengan pencarian, tetap bertampilan ui. `Symbol` di samping `Icon` menamai SF Symbol yang ditampilkan di sana sebagai gantinya, seperti `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- Tiap cara mati sampai diatur; `ui.TouchOn` dan `ui.CompactOn` menerapkannya di setiap perangkat. `SetAdapt` yang lebih dalam berlaku untuk subtree-nya; untuk mengubah satu cara, ubah `ui.AdaptOf(cx)`.

## Aksi

- [Button](ui/button.md): tombol, tombol ikon, dan tautan.

## Teks dan input

- [Text](ui/text.md): paragraf, span, dan tautan.
- [Input](ui/input.md): kolom teks.
- [Checkbox](ui/checkbox.md), [Switch](ui/switch.md), [Select](ui/select.md), dan [Slider](ui/slider.md).

## Koleksi

- [List](ui/list.md): berapa pun baris, dengan seleksi.
- [Scroll](ui/scroll.md): scroll view dengan paging, snapping, zoom, dan penyegaran.

## Navigasi

- [Tabs](ui/tabs.md): daftar tab, kontrol tersegmentasi, dan bilah tab sistem.

## Lapisan atas

- [Dialog](ui/dialog.md): modal, sheet, dan peringatan.
- [Menu](ui/menu.md): menu dan menu konteks.

## Toast

`ui.Toaster` menampilkan pesan singkat yang hilang sendiri. `Limit` mengantrekannya, `ToastContent.Action` menambahkan tombol, dan `Toasts.Style` mengubah gaya semuanya.

## Lainnya di galeri

Tabel, grafik, editor kode, teks kaya, terminal, dock, palet perintah, serta pemilih warna, tanggal, dan emoji.

Beberapa komponen besar bisa disalin ke aplikasi Anda untuk diedit: chat, editor kode, grafik commit, tampilan diff, pemilih file, diagram alur, editor kaya, dan terminal. Lihat [Menyalin komponen](copying-components.md).
