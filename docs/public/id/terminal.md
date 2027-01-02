---
title: Terminal
description: Jalankan program atau tampilkan sesi jarak jauh di terminal.
group: Konsep inti
order: 35
---

## Sebuah sesi

`base/terminal` menjalankan sesi terminal dan menampilkannya; `ui/terminal` menambahkan tampilan `ui`, menu konteks, dan bilah tombol sentuh. Aplikasi membuat sesi dan menutupnya.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- Desktop menjalankan program lokal; atur `Command` untuk memilihnya.
- Ponsel dan browser terhubung ke program jarak jauh lewat `Options.Conn`, sebuah `io.ReadWriteCloser` seperti adaptor WebSocket.
- Build browser menyematkan libghostty-vt sebagai WebAssembly, tanpa perlu memasang apa pun.

## Tampilan

- `Font`, `Theme`, dan `DarkTheme` mengatur font dan warna.
- `MinimumContrast: 4.5` menjaga teks terbaca di latar apa pun.
- `Padding` dan `PaddingColor` mengatur ruang di sekitar grid.
- `Options.Cursor` dan `CursorBlink` mengatur kursor.

## Pencarian

`Search(text)` menyorot kecocokan, `SearchNext` dan `SearchPrevious` menelusurinya, dan `EndSearch` menghapusnya.

## Tombol dan zoom

`Keybinds` mengubah pintasan. Secara bawaan `mod+=` dan `mod+-` melakukan zoom dan `mod+0` mengatur ulang.

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` dan `Ref.Perform` menjalankan aksi dari kontrol aplikasi sendiri.

## Mouse dan menu

- Program yang meminta mouse menerima klik dan seret; Shift tetap memilih kecuali program memintanya; `MouseShiftCapture` mengubah perilaku ini. `MouseReporting` yang mengembalikan false menyimpan mouse untuk seleksi.
- `ReadOnly: true` menampilkan keluaran program tanpa mengirim tombol, tempelan, mouse, atau fokus kepadanya; memilih, menyalin, mencari, dan menggulir tetap berfungsi.
- Klik kanan membuka Salin, Tempel, Pilih Semua, dan Bersihkan. `RightClickAction` mengubahnya.
- Program bisa menampilkan gambar dengan protokol Kitty; `Options.ImageLimit` membatasi memorinya.

## Tautan dan clipboard

- Command-klik (Control-klik di Windows dan Linux) membuka URL dan path file lokal.
- Program tidak bisa membaca atau menulis clipboard kecuali `AllowClipboardRead` dan `AllowClipboardWrite` mengizinkannya.
