---
title: Sürükle ve bırak
description: Değerleri görünümler arasında, dosyaları uygulamanın dışına sürükleyin.
group: Temel kavramlar
order: 29
---

## Uygulamanın içinde

`base/dragdrop`, bir `Source` ile bir `Target`'ı aynı `Area` içinde bağlar:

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

- `Data` sürükleme başladığında çalışır. Birkaç öğe sürüklemek için bir dilim döndürün; sürüklemeyi kapatmak için nil döndürün.
- `Preview` işaretçiyi izler; yoksa kaynağın etiketi görünür.
- `Accept` bir hedefin neyi kabul edeceğine karar verir, `OnDrop` onu işler. `OnEnter` ve `OnLeave` hedefi vurgulayabilir.
- `Activation: dragdrop.AfterLongPress` uzun basışı bekler; böylece kaydırma hareketi yine kaydırır.
- `OnEnd` öğenin bırakılıp bırakılmadığını bildirir.

Sürükleme bir kısayoldur: aynı eylem için bir menü öğesi veya düğme sunun. `app.DragTo("id:poster", "id:playlist")` ile test edin ([test](testing.md)).

Başka uygulamalardan bırakılan dosyalar `OnFileDrop` ile gelir. `core.FileFromURL` bir dosyanın URL'sini `core.File` olarak, masaüstünde `core.DirectoryFromURL` ise bir klasörünkini, seçilen bir klasör gibi okunan bir `core.Directory` olarak açar.

## Dosyaları uygulamanın dışına

`Desktop.DragFiles`, bir görünümün dosyaları Finder'a, Gezgin'e, e-postaya veya dosya kabul eden herhangi bir uygulamaya sürüklemesini sağlar:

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

- Diğer uygulama dosyaları kopyalar; `DragFilesMove` onları taşımasına izin verir.
- `OnDragFilesEnd`, `core.DragCopied`, `DragMoved`, `DragLinked` veya `DragCancelled` bildirir.
- iOS ve Android'de sürükleme, görünüm basılı tutulunca başlar ve diğer uygulama her zaman kopyalar.
- macOS, Windows, Linux, iOS ve Android'de `Desktop.LoadDragFile` bir dosyayı ancak diğer uygulama istediğinde yazar (Linux'ta `text/uri-list` okunduğunda çalışır; üzerine gelindiğinde URI'leri önceden yükleyen dosya yöneticileri bırakmadan önce çağırabilir).
- Android'de klasörler ve uygulamanın kendi depolama alanı dışındaki dosyalar dışarıda bırakılır.
- Web'de `DragFiles` URL döndürür; sayfanın dışına bırakılan dosyayı yalnızca Windows ve macOS'taki Chromium tarayıcıları, o da yalnızca ilkini kaydeder.

`app.DragFilesOut("id:recording", core.DragCopied)` ile test edin.
