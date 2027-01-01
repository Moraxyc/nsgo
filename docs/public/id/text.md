---
title: Teks
description: Tampilkan teks dengan span, font, seleksi, dan dokumen.
group: Konsep inti
order: 23
---

## Sebuah teks

`core.Text` adalah satu paragraf, ditata oleh mesin teks platform. Teks terbungkus di dalam kotaknya.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` tetap; `ContentFunc` mengikuti sinyal.
- `MaxLines` membatasi baris, dan `EllipsizeMode` menempatkan "…".
- `AdjustsFontSizeToFit` mengecilkan teks agar muat, hingga `MinimumFontScale`.
- Teks mewarisi `FontSize`, `Color`, `LineHeight`, dan field teks lain dari view di sekitarnya, seperti CSS.

## Span dan tautan

`Spans` membangun teks dari potongan, masing-masing dengan gayanya sendiri. Span dengan `OnPress` adalah tautan.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` membangun ulang span saat sinyal berubah, hanya memperbarui yang berbeda.
- `Background` dan `CornerRadius` span menggambar kotak di belakang kata-katanya.
- `Attachment` menaruh view, seperti ikon, di dalam baris:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Font

`FontFamily` menerima satu keluarga atau daftar gaya CSS, dengan setiap keluarga mencakup karakter yang tidak ada di keluarga sebelumnya. `core.FontMonospace` adalah font lebar tetap sistem. `FontAxes` dan `FontFeatures` mengatur sumbu variabel dan fitur OpenType.

Sertakan font di `resources/` dan daftarkan saat mulai, atau daftarkan byte nanti:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, koleksi, WOFF 1.0 atau WOFF2
```

Nama untuk `Style.FontFamily` dibaca dari isi fon, bukan nama berkas. WOFF2 hanya mendukung satu fon, bukan koleksi. Aliran data terkompresi, tabel setelah dekompresi, dan fon hasil rekonstruksi masing-masing dibatasi hingga 64 MiB. Aliran yang tidak valid mengembalikan galat tanpa mengganti fon yang telah terdaftar. Di web, teks diperbarui setelah peramban selesai memuat fon.

`Language` mengatur bahasa teks, yang memilih bentuk karakter regional, seperti kanji Jepang:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Teks mengikuti ukuran teks pengguna kecuali `NoFontScaling` diatur; `MaxFontSizeMultiplier` membatasinya.

`FontSmoothing: core.FontSmoothingAntialiased`, atau kelas `antialiased`, menggambar glyph yang lebih ringan dengan antialiasing skala abu-abu di macOS (termasuk input) dan web, seperti `-webkit-font-smoothing: antialiased` di CSS; teks dan input mewarisinya, dan `FontSmoothingAuto` (`subpixel-antialiased`) mengembalikan rendering platform.

## Seleksi

`SelectableOn` memungkinkan pengguna memilih dan menyalin teks. `View` dengan `Selectable` memilih teks-teksnya bersama, seperti halaman web. `OnTextSelection` melaporkan seleksi sebagai teks, Markdown, dan HTML.

`cx.MeasureText` mengukur string dalam sebuah font.

## Dokumen

`base/textview` menampilkan Markdown atau HTML: judul, daftar, tabel, kode, gambar, rumus, dan tautan.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **Rumus dan diagram**: tambahkan [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` untuk keduanya, atau `nsgo-rich/formula` / `nsgo-rich/diagram` secara terpisah untuk isolasi penautan) ke `Plugins` untuk menggambar TeX dan Mermaid. `textview.Plugin` apa pun bisa menggambar bahasa kode.
- **Streaming**: `Options.Streaming` menampilkan dokumen yang datang bertahap, seperti balasan chat, tanpa memunculkan Markdown setengah jadi. `FadeIn` memudarkan karakter baru masuk.
- **Pencarian**: `textview.Search` menemukan dan menyorot teks di beberapa view:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Mengedit teks kaya

`ui/richeditor.View` mengedit teks kaya dengan tampilan tema; `base/richeditor` memiliki bentuk tanpa gaya. Di ponsel, tekan lama untuk memilih, dan menu edit sistem menawarkan Salin, Potong, dan Tempel.

Untuk kontrol teks buatan sendiri, `Ref.OpenEditMenu` membuka menu edit sistem di atas `core.Input` yang sedang fokus.
