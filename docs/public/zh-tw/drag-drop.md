---
title: 拖放
description: 在檢視之間拖動值，以及把檔案拖出應用程式。
group: 核心概念
order: 29
---

## 應用程式內拖放

`base/dragdrop` 在同一個 `Area` 中連線 `Source` 和 `Target`：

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

- `Data` 在開始拖動時執行。返回切片可以一起拖動多個條目；返回 nil 則禁止拖動。
- `Preview` 跟隨指標；沒有時顯示來源的標籤。
- `Accept` 決定目標接受什麼，`OnDrop` 處理放下。`OnEnter` 和 `OnLeave` 可以高亮目標。
- `Activation: dragdrop.AfterLongPress` 等待長按，這樣滑動仍然能捲動。
- `OnEnd` 報告是否放下了。

拖動只是捷徑：請為同一操作提供選單項或按鈕。用 `app.DragTo("id:poster", "id:playlist")` 測試（[測試](testing.md)）。

從其他應用程式拖入的檔案透過 `OnFileDrop` 到達。`core.FileFromURL` 把檔案的 URL 開啟為 `core.File`；在桌面上，`core.DirectoryFromURL` 把資料夾的 URL 開啟為 `core.Directory`，讀取方式與使用者選取的資料夾相同。

## 把檔案拖出應用程式

`Desktop.DragFiles` 讓檢視把檔案拖到訪達、資源管理器、郵件或任何接受檔案的應用程式：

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

- 對方應用程式複製檔案；`DragFilesMove` 允許它移動檔案。
- `OnDragFilesEnd` 報告 `core.DragCopied`、`DragMoved`、`DragLinked` 或 `DragCancelled`。
- 在 iOS 和 Android 上，按住檢視後開始拖曳，對方應用程式一律複製。
- 在 macOS、Windows、Linux、iOS 和 Android 上，`Desktop.LoadDragFile` 會在對方索取檔案時按需寫入（在 Linux 上，因 X11/Wayland 缺乏通用的多檔案延遲承諾協定，它會在目標請求 `text/uri-list` 時執行；懸停預載 URI 的檔案管理員如 GNOME 檔案可能會在放下前觸發）。
- 在 Android 上，資料夾和應用程式自身儲存空間之外的檔案會被略去。
- 在 Web 上，`DragFiles` 傳回 URL；只有 Windows 和 macOS 上的 Chromium 瀏覽器會儲存拖到頁面外的檔案，且只儲存第一個。

用 `app.DragFilesOut("id:recording", core.DragCopied)` 測試。
