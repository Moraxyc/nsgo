---
title: Kéo và thả
description: Kéo giá trị giữa các view, và kéo tệp ra khỏi ứng dụng.
group: Khái niệm cốt lõi
order: 29
---

## Trong ứng dụng

`base/dragdrop` nối một `Source` và một `Target` trong cùng một `Area`:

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

- `Data` chạy khi bắt đầu kéo. Trả về slice để kéo nhiều mục; trả về nil để tắt kéo.
- `Preview` đi theo con trỏ; không có nó, nhãn của nguồn sẽ hiện.
- `Accept` quyết định đích nhận gì, và `OnDrop` xử lý nó. `OnEnter` và `OnLeave` có thể tô sáng đích.
- `Activation: dragdrop.AfterLongPress` chờ nhấn giữ, để vuốt vẫn cuộn được.
- `OnEnd` báo mục đã được thả hay chưa.

Kéo là lối tắt: hãy cung cấp mục menu hoặc nút cho cùng hành động. Kiểm thử bằng `app.DragTo("id:poster", "id:playlist")` ([kiểm thử](testing.md)).

Tệp thả vào từ ứng dụng khác đến qua `OnFileDrop`. `core.FileFromURL` mở URL của một tệp thành `core.File`, và trên máy tính `core.DirectoryFromURL` mở URL của một thư mục thành `core.Directory`, đọc được như thư mục đã chọn.

## Tệp ra khỏi ứng dụng

`Desktop.DragFiles` cho một view kéo tệp sang Finder, Explorer, ứng dụng mail hoặc bất kỳ ứng dụng nào nhận tệp:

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

- Ứng dụng kia sao chép tệp; `DragFilesMove` cho phép nó di chuyển tệp.
- `OnDragFilesEnd` báo `core.DragCopied`, `DragMoved`, `DragLinked` hoặc `DragCancelled`.
- Trên iOS và Android, thao tác kéo bắt đầu khi giữ view và ứng dụng kia luôn sao chép.
- Trên macOS, Windows, Linux, iOS và Android, `Desktop.LoadDragFile` chỉ ghi tệp khi ứng dụng kia yêu cầu (trên Linux khi đọc `text/uri-list`; trình quản lý tệp tải trước URI khi di chuột qua có thể gọi trước khi thả).
- Trên Android, thư mục và tệp nằm ngoài bộ nhớ riêng của ứng dụng bị bỏ qua.
- Trên web, `DragFiles` trả về URL; chỉ trình duyệt Chromium trên Windows và macOS lưu tệp được thả ra ngoài trang, và chỉ tệp đầu tiên.

Kiểm thử bằng `app.DragFilesOut("id:recording", core.DragCopied)`.
