---
title: Daftar dan gulir
description: Scroll view native, dan daftar yang hanya membangun baris di layar.
group: Konsep inti
order: 26
---

## Scroll view

`core.Scroll` adalah scroll view milik platform: lontaran, pantulan, dan bilah gulir semuanya native. Anak tersusun dalam kolom, atau baris dengan `Horizontal`.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Taruh padding di konten, bukan di sekitar scroll view, agar bilah gulir tetap di tepi.

- `Behavior` mengatur paging, snapping, pantulan, dan kapan keyboard disembunyikan.
- `OnRefresh` dan `Refreshing` menambahkan tarik untuk menyegarkan.
- `OnLoadMore` berjalan di dekat akhir, untuk memuat halaman berikutnya, dan tidak selama `LoadingMore` mengembalikan true.
- `MinZoomScale` dan `MaxZoomScale` memungkinkan zoom cubit.
- `OnScroll` melaporkan offset; `Ref` menggulir dari kode dengan `ScrollTo`, `ScrollToEnd`, dan `ScrollBy`, serta ke baris dari `core.Each` dengan `RevealKey`.

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## Daftar

`core.List` menampilkan berapa pun baris dan hanya membangun yang dekat layar. `Count` memberi jumlahnya, `Row` membangun satu baris, dan `Key` menjaga setiap baris tetap bersama item-nya.

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

Baris didaur ulang: baca `r.Index()` di dalam fungsi seperti `ContentFunc`, bukan sekali saat membangun baris.

- `Header`, `Footer`, `Empty`, dan `Separator` mengisi sekitar dan di antara baris.
- `NumColumns` membuat grid; `Horizontal` menggulir mendatar.
- `StickyHeaderIndices` menyematkan baris, seperti header bagian.
- `OnLoadMore` berjalan di dekat akhir, untuk memuat halaman berikutnya.
- `Alignment: core.ListAlignEnd` mulai dari akhir dan mengikuti baris baru, seperti chat.
- `Ref.ScrollToIndex` menggulir ke sebuah baris.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Daftar berkelompok

`ui.FormList` menampilkan baris di atas kartu, dalam bagian berjudul, seperti pengaturan atau item per hari, dan di iOS sebagai tabel milik sistem saat `ui.Adapt.System` aktif: [halaman berisi baris](forms.md#halaman-berisi-baris).

## Tabel

`base/datatable` menampilkan sejuta baris dengan header lengket, kolom tetap, pengurutan, seleksi, serta kolom yang bisa diubah ukurannya dan dipindah. `base.Table` adalah tabel sederhana untuk data kecil, dan `base/plot` menggambar grafik.
