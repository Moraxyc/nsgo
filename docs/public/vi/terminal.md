---
title: Terminal
description: Chạy chương trình hoặc hiển thị phiên từ xa trong terminal.
group: Khái niệm cốt lõi
order: 35
---

## Một phiên

`base/terminal` chạy một phiên terminal và hiển thị nó; `ui/terminal` thêm giao diện của `ui`, menu ngữ cảnh và thanh phím cảm ứng. Ứng dụng tạo phiên và đóng nó.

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

- Máy tính chạy chương trình cục bộ; đặt `Command` để chọn nó.
- Điện thoại và trình duyệt kết nối đến chương trình từ xa qua `Options.Conn`, một `io.ReadWriteCloser` như adapter WebSocket.
- Bản build cho trình duyệt nhúng libghostty-vt dạng WebAssembly, không cần cài gì.

## Giao diện

- `Font`, `Theme` và `DarkTheme` đặt phông chữ và màu.
- `MinimumContrast: 4.5` giữ văn bản dễ đọc trên mọi nền.
- `Padding` và `PaddingColor` đặt khoảng trống quanh lưới.
- `Options.Cursor` và `CursorBlink` đặt con trỏ.

## Tìm kiếm

`Search(text)` tô sáng kết quả khớp, `SearchNext` và `SearchPrevious` duyệt qua chúng, và `EndSearch` xóa chúng.

## Phím và thu phóng

`Keybinds` đổi phím tắt. Mặc định `mod+=` và `mod+-` thu phóng, còn `mod+0` đặt lại.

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

`Ref.SetFontSize` và `Ref.Perform` chạy hành động từ các điều khiển của ứng dụng.

## Chuột và menu

- Chương trình yêu cầu chuột sẽ nhận nhấp và kéo; Shift vẫn dùng để chọn trừ khi chương trình yêu cầu nhận phím này; `MouseShiftCapture` thay đổi điều đó. `MouseReporting` trả về false giữ chuột cho việc chọn.
- `ReadOnly: true` hiện đầu ra của chương trình mà không gửi cho nó phím, nội dung dán, chuột hay focus; chọn, sao chép, tìm kiếm và cuộn vẫn hoạt động.
- Nhấp chuột phải mở Sao chép, Dán, Chọn tất cả và Xóa. `RightClickAction` thay đổi điều này.
- Chương trình có thể hiển thị ảnh bằng giao thức Kitty; `Options.ImageLimit` giới hạn bộ nhớ cho chúng.

## Liên kết và bộ nhớ tạm

- Command-click (Control-click trên Windows và Linux) mở URL và đường dẫn tệp cục bộ.
- Chương trình không đọc hay ghi được bộ nhớ tạm trừ khi `AllowClipboardRead` và `AllowClipboardWrite` cho phép.
