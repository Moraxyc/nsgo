---
title: Jendela dan panel
description: Buka dan posisikan jendela, panel, dan ikon tray desktop, ikat pintasan global, dan baca layar.
group: Fitur platform
order: 63
---

## Aplikasi berjendela

`nsgo.Run(Root)` menampilkan satu jendela. Untuk membuka jendela, panel, dan ikon tray sendiri, berikan fungsi aplikasi. Fungsi itu berjalan sekali, dan apa yang dibukanya berbagi sinyalnya:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` membuka jendela utama dalam keadaan tersembunyi, untuk aplikasi tray; `app.MainWindow().Show()` menampilkannya. Ini berfungsi di macOS, Windows, dan Linux.

## Ukuran dan posisi

- `desktop.SetWindowConstraints` membatasi ukuran dan mematikan pengubahan ukuran, minimalkan, atau maksimalkan.
- `desktop.SetWindowFrame` memindahkan dan mengubah ukuran jendela; `desktop.Frame` membacanya. Wayland menempatkan jendela sendiri, jadi periksa `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` memaksimalkan; `nsgo.WindowMaximized()` membuka jendela utama dengan cara itu.
- `desktop.SetWindowLevel` mengapungkan jendela di atas yang lain, atau dengan `WindowLevelScreenSaver` juga di atas menu aplikasi lain yang terbuka, seperti untuk lapisan tangkapan layar; `desktop.SetWindowWorkspaces` menjaganya di setiap workspace, seperti untuk timer.
- `WindowOptions.Parent` membuat jendela anak yang tertutup bersama induknya.

Untuk membuka ulang jendela utama di tempat pengguna meninggalkannya, simpan frame-nya dan pulihkan sebelum jendela tampil:

```go
func App(app *core.Scope) {
	frame := core.NewPersisted(app, "window.frame", core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}
```

Jaga handler pengubahan ukuran tetap cepat: pengubahan ukuran menunggu tata letak Anda hingga 16 ms.

## Bilah judul

Bilah judul bawaan mengambil warna di sepanjang tepi atas konten Anda, sehingga menyatu. `desktop.TitleBarSystem` mempertahankan bilah buram milik sistem.

`desktop.TitleBarHidden` menghapus bilah judul, seperti yang diinginkan game atau aplikasi imersif; kontrol jendela tetap ada. Tandai bilah Anda sendiri dengan `Desktop.WindowDrag` agar jendela tetap bisa dipindah:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` membaca tinggi bilah dan posisi kontrol jendela. Tanpa bilah menu, Alt atau F10 membuka menu aplikasi di Windows dan Linux.

## Jendela transparan

`desktop.WindowOptions{Transparent: true}` (atau `nsgo.WindowTransparent()`) tidak menggambar latar, sehingga desktop terlihat di mana pun aplikasi tidak menggambar, seperti untuk peliharaan desktop. `NoShadow` menghapus bayangan, dan `SkipTaskbar` menjauhkannya dari taskbar. `desktop.CanMakeWindowsTransparent` memberi tahu apakah sistem mendukungnya.

## Jendela tembus klik

`desktop.SetWindowPointerEvents` meneruskan penunjuk ke jendela di bawahnya: `WindowPointerNone` di mana saja, seperti untuk HUD, atau `WindowPointerPainted` hanya di area yang tidak digambar, seperti di sekitar peliharaan desktop:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` pada `Image` atau `Video` tanpa kontrol meneruskan penunjuk melalui piksel transparan dan ruang di sekitar gambar yang disesuaikan di macOS, Windows, dan Linux. Jendela yang tidak menerima penunjuk butuh jalan kembali lain, seperti pintasan atau ikon tray.

## Menjauh dari tangkapan layar

`ExcludeFromCapture: true` di `WindowOptions` atau `PanelOptions` menjauhkan jendela dari tangkapan layar, rekaman, dan berbagi layar, seperti untuk kontrol perekam atau permintaan kata sandi. `desktop.CanExcludeWindowsFromCapture` memberi tahu apakah ini berfungsi: di macOS dan Windows 10 2004 atau lebih baru.

## Panel

`desktop.OpenPanel` membuka jendela tanpa bingkai di atas yang lain, ditampilkan dari pintasan atau ikon tray:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Panel `Transparent` hanya menampilkan yang Anda gambar, sehingga hanya sudut membulat dan bayangan kartu yang terlihat. `FitContent` mengukur panel sesuai isinya.
- `HideOnBlur` menyembunyikannya saat kehilangan fokus; `NoActivate` membiarkan keyboard tetap di tempatnya.
- Di macOS, material latar membuat desktop di belakang panel transparan tampak buram:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` menjaga panel di tepi layar, seperti untuk kandidat metode input:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Jendela, panel, atau tray milik scope yang Anda berikan, sehingga memberikan scope aplikasi menjaganya tetap hidup setelah tombol yang membukanya hilang.

## Ikon tray

`desktop.NewTray` menambahkan ikon di bilah menu atau area notifikasi dengan `Menu`, `OnClick`, atau `Panel`. `TrayOptions.View` menggambar ikon hidup; `Title` menampilkan teks di sampingnya di macOS.

macOS menyembunyikan ikon yang tidak muat. `tray.Visible()` memberi tahu apakah pengguna bisa melihatnya, sehingga aplikasi bisa menampilkan kontrolnya sendiri sebagai gantinya:

```go
tray := desktop.NewTray(app, desktop.TrayOptions{Title: "0:42"})
controls := desktop.OpenPanel(app, desktop.PanelOptions{Width: 160, Height: 44, NoActivate: true}, recordingControls)
app.Effect(func() {
	if tray.Visible() {
		controls.Hide()
	} else {
		controls.Show()
	}
})
```

## Pintasan global

`desktop.RegisterHotKey` mengikat pintasan yang berfungsi saat aplikasi apa pun ada di depan. `State` memberi tahu apakah sistem menerimanya, sehingga pengaturan pintasan bisa meminta yang lain:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Penunjuk dan waktu menganggur

- `desktop.CursorPoint` membaca posisi penunjuk, bahkan di luar aplikasi.
- `desktop.IdleTime` memberi tahu berapa lama pengguna tidak menyentuh keyboard atau mouse; `desktop.WatchIdle` memberi kabar saat mereka menganggur dan kembali, seperti status "pergi" di aplikasi chat.

Keduanya tidak berfungsi di ponsel atau web. Di sebagian besar compositor Wayland hanya `desktop.WatchIdle` yang berfungsi: periksa `desktop.CanWatchIdle` dan `desktop.CanReadIdleTime`.

## Layar penuh

`desktop.SetFullScreen(cx, true, displayID)` mengisi sebuah layar; `false` keluar dari layar penuh. Di web, panggil dari sebuah tekanan. `cx.Env().FullScreen()` mengikuti state-nya.

## Layar

`cx.Env().Display()` menjelaskan layar jendela dan `cx.Env().Displays()` mendaftar semuanya, dengan refresh rate dan dukungan HDR.

View GPU dapat meminta permukaan HDR dengan `gpu.ViewProps.ColorSpace`. Dalam `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 adalah putih SDR di platform Apple, tetapi 80 nit di layar Windows dalam mode HDR. Karena itu, kalikan warna linear yang 1.0-nya putih SDR, seperti warna antarmuka, dengan `SurfaceSDRWhiteScale`:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Nilainya mengikuti pengaturan kecerahan SDR, pengaktifan HDR, dan perpindahan jendela antarlayar. View dengan `OnDemand` lalu menggambar satu frame; view yang menggambar tanpa `OnFrame` menggambar ulang di `OnSDRWhiteScaleChange`. Nilainya 1 di semua ruang warna lain, termasuk sRGB yang dipakai saat HDR tidak tersedia (`Device.SurfaceColorSpace`).
