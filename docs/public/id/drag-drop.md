---
title: Seret dan lepas
description: Seret nilai antar-view, dan seret file keluar dari aplikasi.
group: Konsep inti
order: 29
---

## Di dalam aplikasi

`base/dragdrop` menghubungkan `Source` dan `Target` di dalam satu `Area`:

```go
import "github.com/nsgo-dev/nsgo/base/dragdrop"

dragdrop.Area{Children: []core.Node{
	dragdrop.Source{
		View: core.View{
			Label: "Film", TestID: "poster",
			Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Poster"}},
		},
		Data: func() any { return filmID },
		Preview: func(any) core.Node { return core.Text{Content: "Film"} },
	},
	dragdrop.Target{
		View: core.View{
			TestID: "playlist",
			Style: core.Style{Width: core.Pt(160), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Playlist"}},
		},
		Accept: func(value any) bool { _, ok := value.(string); return ok },
		OnDrop: func(e dragdrop.Event) { addToPlaylist(e.Data.(string)) },
	},
}}
```

- `Data` berjalan saat seret dimulai. Kembalikan slice untuk menyeret beberapa item; kembalikan nil untuk menonaktifkan seret.
- `Preview` mengikuti penunjuk; tanpanya, label sumber yang tampil.
- `Accept` menentukan apa yang diterima target, dan `OnDrop` menanganinya. `OnEnter` dan `OnLeave` bisa menyorot target.
- `Activation: dragdrop.AfterLongPress` menunggu tekan lama, sehingga gesek tetap menggulir.
- `OnEnd` melaporkan apakah item dilepas.

Menyeret adalah jalan pintas: sediakan item menu atau tombol untuk aksi yang sama. Uji dengan `app.DragTo("id:poster", "id:playlist")` ([pengujian](testing.md)).

File yang dilepas dari aplikasi lain tiba lewat `OnFileDrop`. `core.FileFromURL` membuka URL sebuah file sebagai `core.File`, dan di desktop `core.DirectoryFromURL` membuka URL sebuah folder sebagai `core.Directory`, yang dibaca seperti folder yang dipilih.

## File keluar dari aplikasi

`Desktop.DragFiles` memungkinkan view menyeret file ke Finder, Explorer, email, atau aplikasi apa pun yang menerima file:

```go
core.View{
	Label: "Recording", OnPress: func(core.PressEvent) { open(rec) },
	Desktop: core.DesktopViewProps{
		DragFiles:      func() []string { return []string{rec.Path} },
		OnDragFilesEnd: func(op core.DragOperation) { status.Set(op.String()) },
	},
	Children: []core.Node{thumbnail(rec)},
}
```

- Aplikasi lain menyalin file; `DragFilesMove` memungkinkannya memindahkan file.
- `OnDragFilesEnd` melaporkan `core.DragCopied`, `DragMoved`, `DragLinked`, atau `DragCancelled`.
- Di iOS dan Android penyeretan dimulai setelah view ditahan dan aplikasi lain selalu menyalin.
- Di macOS, Windows, Linux, iOS, dan Android, `Desktop.LoadDragFile` baru menulis file ketika aplikasi lain memintanya (di Linux saat `text/uri-list` dibaca; pengelola file yang memuat awal URI saat hover dapat memanggilnya sebelum dilepas).
- Di Android, folder dan file di luar penyimpanan aplikasi sendiri dilewatkan.
- Di web, `DragFiles` mengembalikan URL; hanya browser Chromium di Windows dan macOS yang menyimpan file yang dilepas di luar halaman, dan hanya yang pertama.

Uji dengan `app.DragFilesOut("id:recording", core.DragCopied)`.
