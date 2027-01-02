---
title: Cửa sổ và panel
description: Mở và đặt cửa sổ, panel và icon khay trên máy tính, gắn phím tắt toàn cục, và đọc màn hình.
group: Tính năng nền tảng
order: 63
---

## Ứng dụng nhiều cửa sổ

`nsgo.Run(Root)` hiển thị một cửa sổ. Để tự mở cửa sổ, panel và icon khay, hãy truyền vào một hàm của ứng dụng. Nó chạy một lần, và những gì nó mở dùng chung signal của nó:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` mở cửa sổ chính ở trạng thái ẩn, cho ứng dụng khay; `app.MainWindow().Show()` hiển thị nó. Điều này hoạt động trên macOS, Windows và Linux.

## Kích thước và vị trí

- `desktop.SetWindowConstraints` giới hạn kích thước và tắt đổi cỡ, thu nhỏ hoặc phóng to.
- `desktop.SetWindowFrame` di chuyển và đổi cỡ cửa sổ; `desktop.Frame` đọc nó. Wayland tự đặt cửa sổ, nên hãy kiểm tra `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` phóng to; `nsgo.WindowMaximized()` mở cửa sổ chính như vậy.
- `desktop.SetWindowLevel` cho cửa sổ nổi trên các cửa sổ khác, hoặc với `WindowLevelScreenSaver` nổi cả trên menu đang mở của ứng dụng khác, như lớp phủ chụp màn hình cần; `desktop.SetWindowWorkspaces` giữ nó trên mọi không gian làm việc, như cho đồng hồ hẹn giờ.
- `WindowOptions.Parent` tạo cửa sổ con đóng cùng cửa sổ cha.

Để mở lại cửa sổ chính ở nơi người dùng để lại, hãy lưu khung của nó và khôi phục trước khi cửa sổ hiện:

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

Giữ trình xử lý đổi cỡ nhanh: một lần đổi cỡ chờ bố cục của bạn tới 16 ms.

## Thanh tiêu đề

Thanh tiêu đề mặc định lấy màu dọc mép trên nội dung, để hòa vào. `desktop.TitleBarSystem` giữ thanh mờ đục của hệ thống.

`desktop.TitleBarHidden` bỏ thanh tiêu đề, như game hay ứng dụng nhập vai cần; các nút cửa sổ vẫn còn. Đánh dấu thanh của bạn bằng `Desktop.WindowDrag` để cửa sổ vẫn kéo được:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` đọc chiều cao thanh và vị trí các nút cửa sổ. Không có thanh menu, Alt hoặc F10 mở menu ứng dụng trên Windows và Linux.

## Cửa sổ trong suốt

`desktop.WindowOptions{Transparent: true}` (hoặc `nsgo.WindowTransparent()`) không vẽ nền, nên desktop lộ ra ở nơi ứng dụng không vẽ gì, như cho thú cưng trên desktop. `NoShadow` bỏ đổ bóng, và `SkipTaskbar` giữ nó ngoài thanh tác vụ. `desktop.CanMakeWindowsTransparent` cho biết hệ thống có hỗ trợ không.

## Cửa sổ cho nhấp xuyên qua

`desktop.SetWindowPointerEvents` cho con trỏ đi xuyên tới cửa sổ bên dưới: `WindowPointerNone` ở mọi nơi, như cho HUD, hoặc `WindowPointerPainted` chỉ ở nơi không vẽ gì, như quanh thú cưng trên desktop:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` của `Image` hoặc `Video` không có điều khiển cho con trỏ đi xuyên pixel trong suốt và khoảng trống quanh hình đã căn vừa trên macOS, Windows và Linux. Cửa sổ không nhận con trỏ cần một lối quay lại khác, như phím tắt hoặc icon khay.

## Tránh khỏi ảnh chụp màn hình

`ExcludeFromCapture: true` trong `WindowOptions` hoặc `PanelOptions` giữ cửa sổ ngoài ảnh chụp, bản ghi và chia sẻ màn hình, như cho điều khiển của trình ghi hoặc ô nhập mật khẩu. `desktop.CanExcludeWindowsFromCapture` cho biết có hoạt động không: trên macOS và Windows 10 2004 trở lên.

## Panel

`desktop.OpenPanel` mở một cửa sổ không viền phía trên các cửa sổ khác, hiện ra từ phím tắt hoặc icon khay:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Panel `Transparent` chỉ hiện những gì bạn vẽ, nên chỉ thấy góc bo và bóng của một thẻ. `FitContent` định kích thước panel theo nội dung.
- `HideOnBlur` ẩn nó khi mất focus; `NoActivate` để bàn phím ở nguyên chỗ cũ.
- Trên macOS, một chất liệu nền làm mờ desktop phía sau panel trong suốt:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` giữ panel ở mép màn hình, như cho danh sách gợi ý của bộ gõ:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Cửa sổ, panel hay icon khay thuộc về scope bạn truyền vào, nên truyền scope của ứng dụng sẽ giữ nó sống sau khi nút đã mở nó biến mất.

## Icon khay

`desktop.NewTray` thêm icon vào thanh menu hoặc vùng thông báo với `Menu`, `OnClick` hoặc `Panel`. `TrayOptions.View` vẽ icon động; `Title` hiện văn bản bên cạnh trên macOS.

macOS ẩn các icon không đủ chỗ. `tray.Visible()` cho biết người dùng có thấy nó không, để ứng dụng hiển thị điều khiển riêng thay thế:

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

## Phím tắt toàn cục

`desktop.RegisterHotKey` gắn phím tắt hoạt động bất kể ứng dụng nào ở trước. `State` cho biết hệ thống đã nhận nó chưa, để cài đặt phím tắt có thể xin phím khác:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Con trỏ và thời gian rảnh

- `desktop.CursorPoint` đọc vị trí con trỏ, kể cả ngoài ứng dụng.
- `desktop.IdleTime` cho biết người dùng đã không chạm bàn phím hay chuột bao lâu; `desktop.WatchIdle` báo khi họ rảnh và khi quay lại, như trạng thái vắng mặt của ứng dụng chat.

Cả hai đều không hoạt động trên điện thoại hay web. Trên hầu hết compositor Wayland chỉ `desktop.WatchIdle` hoạt động: hãy kiểm tra `desktop.CanWatchIdle` và `desktop.CanReadIdleTime`.

## Toàn màn hình

`desktop.SetFullScreen(cx, true, displayID)` lấp đầy một màn hình; `false` thoát toàn màn hình. Trên web, gọi nó từ một lần nhấn. `cx.Env().FullScreen()` theo dõi trạng thái.

## Màn hình

`cx.Env().Display()` mô tả màn hình của cửa sổ và `cx.Env().Displays()` liệt kê tất cả, kèm tần số làm mới và hỗ trợ HDR.

View GPU có thể yêu cầu bề mặt HDR bằng `gpu.ViewProps.ColorSpace`. Trong `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 là màu trắng SDR trên các nền tảng Apple, nhưng là 80 nit trên màn hình Windows ở chế độ HDR. Vì vậy, hãy nhân các màu tuyến tính có 1.0 là trắng SDR, như màu giao diện, với `SurfaceSDRWhiteScale`:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Giá trị này thay đổi theo thiết lập độ sáng SDR, việc bật tắt HDR và khi cửa sổ chuyển sang màn hình khác. Khi đó view có `OnDemand` vẽ một khung hình; view vẽ không dùng `OnFrame` thì vẽ lại trong `OnSDRWhiteScaleChange`. Giá trị là 1 trong mọi không gian màu khác, kể cả sRGB được dùng khi không có HDR (`Device.SurfaceColorSpace`).
