---
title: 視窗與面板
description: 開啟和放置桌面視窗、面板和托盤圖示，繫結全域性快捷鍵，讀取顯示器資訊。
group: 平台功能
order: 63
---

## 多視窗應用程式

`nsgo.Run(Root)` 顯示一個視窗。要自己開啟視窗、面板和托盤圖示，改為傳入一個應用程式函式。它只執行一次，開啟的內容共享它的 訊號：

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` 隱藏地開啟主視窗，適合托盤應用程式；`app.MainWindow().Show()` 顯示它。適用於 macOS、Windows 和 Linux。

## 尺寸與位置

- `desktop.SetWindowConstraints` 限制尺寸，並可禁止調整大小、最小化或最大化。
- `desktop.SetWindowFrame` 移動和調整視窗；`desktop.Frame` 讀取它。Wayland 自己放置視窗，請檢查 `desktop.CanPlaceWindows`。
- `desktop.SetMaximized` 最大化；`nsgo.WindowMaximized()` 讓主視窗以最大化開啟。
- `desktop.SetWindowLevel` 讓視窗浮在其他視窗之上，用 `WindowLevelScreenSaver` 還能蓋過其他應用程式已開啟的選單，適合截圖遮罩；`desktop.SetWindowWorkspaces` 讓它出現在每個工作區，比如計時器。
- `WindowOptions.Parent` 建立隨父視窗關閉的子視窗。

要在使用者上次離開的位置重新開啟主視窗，儲存它的位置和大小，並在視窗顯示前恢復：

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

調整大小時的處理請保持簡短：調整大小會等待你的版面配置最多 16 毫秒。

## 標題欄

預設標題欄會取內容頂部的顏色，與內容融為一體。`desktop.TitleBarSystem` 保留系統的不透明標題欄。

`desktop.TitleBarHidden` 去掉標題欄，適合遊戲或沉浸式應用程式；視窗按鈕保留。給你自己的標題欄加上 `Desktop.WindowDrag`，視窗仍可拖動：

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` 讀取標題欄的高度和視窗按鈕的位置。沒有選單欄時，在 Windows 和 Linux 上按 Alt 或 F10 開啟應用程式選單。

## 透明視窗

`desktop.WindowOptions{Transparent: true}`（或 `nsgo.WindowTransparent()`）不繪製背景，應用程式沒畫的地方顯示桌面，適合桌面寵物。`NoShadow` 去掉陰影，`SkipTaskbar` 不在工作列顯示。`desktop.CanMakeWindowsTransparent` 說明系統是否支援。

## 點選穿透視窗

`desktop.SetWindowPointerEvents` 讓指標穿過視窗到達下面的視窗：`WindowPointerNone` 全部穿透，適合 HUD；`WindowPointerPainted` 只在沒有繪製的地方穿透，適合桌面寵物周圍：

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`Image` 和不帶控制列的 `Video` 設定 `HitTestAlpha` 後，在 macOS、Windows 和 Linux 上讓指標穿過畫面的透明畫素和畫面四周的空白。不接收指標的視窗需要別的返回方式，比如快捷鍵或托盤圖示。

## 不出現在螢幕錄製中

`WindowOptions` 或 `PanelOptions` 中的 `ExcludeFromCapture: true` 讓視窗不出現在截圖、錄屏和螢幕共享中，適合錄屏控制項或密碼輸入框。`desktop.CanExcludeWindowsFromCapture` 說明是否支援：macOS 和 Windows 10 2004 及以上。

## 面板

`desktop.OpenPanel` 開啟一個浮在其他視窗之上的無邊框視窗，從快捷鍵或托盤圖示顯示：

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- `Transparent` 面板只顯示你畫的內容，所以只有卡片的圓角和陰影可見。`FitContent` 讓面板適應內容尺寸。
- `HideOnBlur` 在失去焦點時隱藏；`NoActivate` 讓鍵盤焦點留在原處。
- 在 macOS 上，背景材質會讓透明面板後面的桌面呈現磨砂效果：

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` 讓面板停靠在螢幕邊緣，比如輸入法的候選框：

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

視窗、面板和托盤圖示屬於你傳入的 scope，所以傳入應用程式的 scope 時，即使開啟它的按鈕已經消失，它們仍然存在。

## 托盤圖示

`desktop.NewTray` 在選單欄或通知區域新增圖示，帶 `Menu`、`OnClick` 或 `Panel`。`TrayOptions.View` 繪製動態圖示；`Title` 在 macOS 上在旁邊顯示文字。

macOS 會隱藏放不下的圖示。`tray.Visible()` 說明使用者能否看到它，應用程式可以改為顯示自己的控制項：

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

## 全域性快捷鍵

`desktop.RegisterHotKey` 繫結在任何應用程式位於前臺時都有效的快捷鍵。`State` 說明系統是否接受，快捷鍵設定可以據此請使用者換一個：

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Alt+Space 已被其他應用使用"
	}
	return ""
}}
```

## 指標與空閒時間

- `desktop.CursorPoint` 讀取指標位置，即使在應用程式之外。
- `desktop.IdleTime` 說明使用者多久沒碰鍵盤和滑鼠；`desktop.WatchIdle` 在使用者離開和回來時回呼，就像聊天應用程式的"離開"狀態。

手機和 Web 都不支援。大多數 Wayland 合成器只支援 `desktop.WatchIdle`，請檢查 `desktop.CanWatchIdle` 和 `desktop.CanReadIdleTime`。

## 全屏

`desktop.SetFullScreen(cx, true, displayID)` 佔滿某個顯示器；`false` 退出全屏。在 Web 上請在按下時呼叫。`cx.Env().FullScreen()` 跟蹤狀態。

## 顯示器

`cx.Env().Display()` 描述視窗所在的顯示器，`cx.Env().Displays()` 列出所有顯示器，包括重新整理率和 HDR 支援。

GPU 視圖可以用 `gpu.ViewProps.ColorSpace` 要求 HDR 表面。在 `gpu.ColorSpaceExtendedLinearSRGB` 中，1.0 在 Apple 平台上是 SDR 白，在處於 HDR 模式的 Windows 顯示器上卻是 80 尼特，所以請把以 1.0 為 SDR 白的線性色彩（例如介面的色彩）乘以 `SurfaceSDRWhiteScale`：

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

這個值會跟隨 SDR 亮度設定、HDR 開關和視窗所在的顯示器變化。此時設定了 `OnDemand` 的視圖會繪製一幀；不用 `OnFrame` 繪製的視圖請在 `OnSDRWhiteScaleChange` 中重新繪製。在其他色彩空間中它都是 1，包括 HDR 無法使用時視圖退回的 sRGB（`Device.SurfaceColorSpace`）。
