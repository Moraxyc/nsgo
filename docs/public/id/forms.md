---
title: Formulir
description: Kolom teks, fokus, keyboard, pilihan, dan validasi.
group: Konsep inti
order: 28
---

## Kolom teks

`ui.Input` adalah kolom teks platform. Dengan `Value` dan `OnChange`, aplikasi yang menyimpan teksnya:

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `Masked` menyembunyikan karakter; `Multiline` membungkus dan membesar.
- `Readonly` memungkinkan memilih tetapi tidak mengedit; `Disabled` menonaktifkannya.
- `KeyboardType` memilih keyboard ponsel, seperti `core.KeyboardEmail`.
- `AutoComplete` memberi tahu sistem apa yang diisi otomatis.
- `MaxLength` membatasi panjang.
- `OnKeyPress` dan `OnPaste` mendengar tombol dan tempel.
- `Suggest` dengan `ui.SuggestList` menawarkan pelengkapan setelah `@` atau pemicu lain.

## Fokus dan keyboard

`Ref.Focus()` memfokuskan kolom; `cx.DismissKeyboard()` menutup keyboard ponsel. `OnFocus` dan `OnBlur` mengikuti fokus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Jaga konten di atas keyboard ponsel dengan `core.EnvKeyboard`; ia bergerak mengikuti animasi keyboard:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Scroll view bisa menyembunyikan keyboard saat diseret:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Pilihan

- `ui.Switch`: pengaturan yang langsung berlaku.
- `ui.Checkbox`: tercentang, tidak tercentang, atau campuran.
- `ui.RadioGroup` dan `ui.Radio`: satu dari beberapa.
- `ui.Select`: satu dari banyak, dalam dropdown atau sheet.
- `ui.NumberInput`: angka dengan `Min`, `Max`, `Step`, dan `Precision`.
- `ui.DatePicker` (`DefaultMonth` adalah bulan yang dibuka saat kosong), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput`, dan `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` menerima huruf selain angka).

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## Baris berkelompok

`ui.FormSection` menaruh baris di sebuah kartu, dengan judul di atas, footer di bawah, dan pemisah di antara baris. `ui.FormRow` adalah satu baris: judul, detail, ikon, atau kontrol.

- `CardStyle` mengubah kartu; `DividerInset` menyesuaikan pemisah.
- `LeadingWidth`, `TileSize`, dan `MinHeight` mengatur ukuran baris.
- `TileColor` dan `IconColor` mewarnai ikon dan petaknya, `SymbolFunc` dan `IconColorFunc` membuatnya mengikuti state, `TitleMaxLines` dan `DetailMaxLines` membatasi jumlah baris teks, `ValueStyle` mengatur gaya nilai, dan `Accessory: ui.FormRowAccessoryExternal` mengakhiri baris yang keluar dari aplikasi dengan panah.
- `IconVariant: ui.FormRowIconPlain` menampilkan ikon dalam warnanya tanpa petak, seperti ikon sebuah state.
- `Menu` adalah menu konteks baris; `SwipeLeading` dan `SwipeTrailing` adalah aksi yang dimunculkan oleh gesekan, yang juga ditawarkan pembaca layar. Gesekan penuh menjalankan aksi pertama jika itu `ui.SwipeActionDanger`.
- Untuk pilihan tunggal, bungkus bagian dalam `base.RadioGroup` dan beri baris `Role: core.RoleRadio` serta `Accessory: ui.FormRowAccessoryCheck`, centang pada baris yang `Checked`. Di dalam `ui.FormList`, tidak perlu grup itu.

## Halaman berisi baris

`ui.FormList` adalah halaman berisi bagian yang bisa digulir: pengaturan, formulir, atau ribuan baris yang dikelompokkan per hari. Dengan `ui.Adapt{System: ui.SystemAuto}`, di iOS ia adalah tabel milik sistem, sebuah `UITableView`, lengkap dengan sel, gesekan, menu, dan teks besarnya. Di tempat lain ia bertampilan `ui` dan membangun baris dari `core.Each` yang panjang saat baris itu tergulir masuk.

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- Anaknya adalah `ui.FormSection`, `ui.FormRow`, view lain apa pun, dan region yang menambah dan menghapusnya, seperti `core.Each` dan `core.Show`. View yang bukan `ui.FormRow`, seperti `ui.FormField` atau cuplikan log, tampil di dalam sel di iOS, selebar kartu dan setinggi view itu sendiri. Beri baris buatan Anda sendiri padding samping `ui.FormRowMargin(cx)` agar teksnya mulai dan berakhir di tempat yang sama dengan teks baris lain.
- Berikan `Ref` ke `Scroll` milik `ui.NavHeader` untuk judul besar. `Ref.RevealKey(id, core.RevealOptions{})` menggulir ke baris dari `core.Each` berdasarkan kuncinya.
- `OnLoadMore` berjalan di dekat akhir, dan tidak selama `LoadingMore` mengembalikan true, saat spinner tampil di sana.
- Ia menjaga bagian akhirnya bebas dari area aman, bilah mengambang `ui.TabShell`, dan keyboard: jangan tambahkan padding untuk itu.
- Baris yang meminta hal yang tidak dimiliki sel sistem, seperti `Leading`, `Below`, atau `Style`, tetap bertampilan `ui` di dalam selnya.

## Validasi

Aplikasi yang memiliki aturannya: simpan galat dalam sinyal, atur di `OnSubmit` atau `OnBlur`, dan tampilkan dengan `core.Show`:

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

`AnimateLayout` pada `Ref` view yang memuatnya menganimasikan munculnya pesan.
