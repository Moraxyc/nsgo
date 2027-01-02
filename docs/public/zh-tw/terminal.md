---
title: 終端機
description: 在終端機中執行程式或顯示遠端會話。
group: 核心概念
order: 35
---

## 會話

`base/terminal` 執行終端機會話並顯示它；`ui/terminal` 加上 `ui` 的外觀、右鍵選單和觸屏按鍵欄。會話由應用程式建立和關閉。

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

- 桌面執行本地程式；用 `Command` 選擇程式。
- 手機和瀏覽器透過 `Options.Conn` 連線遠端程式，它是一個 `io.ReadWriteCloser`，比如 WebSocket 介面卡。
- 瀏覽器版本以 WebAssembly 內嵌 libghostty-vt，不需要安裝任何東西。

## 外觀

- `Font`、`Theme` 和 `DarkTheme` 設定字型和顏色。
- `MinimumContrast: 4.5` 讓文字在任何背景上都清晰。
- `Padding` 和 `PaddingColor` 設定網格周圍的空白。
- `Options.Cursor` 和 `CursorBlink` 設定游標。

## 搜尋

`Search(text)` 高亮匹配項，`SearchNext` 和 `SearchPrevious` 逐個跳轉，`EndSearch` 清除。

## 快捷鍵與縮放

`Keybinds` 修改快捷鍵。預設 `mod+=` 和 `mod+-` 縮放，`mod+0` 復原。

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

`Ref.SetFontSize` 和 `Ref.Perform` 從應用程式自己的控制項執行操作。

## 滑鼠與選單

- 請求滑鼠的程式能收到點選和拖動；按住 Shift 仍可選擇文字，除非程式要求接收 Shift；`MouseShiftCapture` 可更改這一行為。`MouseReporting` 返回 false 時滑鼠保留給選擇。
- `ReadOnly: true` 顯示程式的輸出，但不向它傳送按鍵、貼上、滑鼠或焦點；選擇、複製、搜尋和捲動照常可用。
- 右鍵開啟復制、貼上、全選和清除。`RightClickAction` 可以修改。
- 程式可以用 Kitty 協議顯示圖片；`Options.ImageLimit` 限制佔用的記憶體。

## 連結與剪貼簿

- Command 點選（Windows 和 Linux 上是 Control 點選）開啟 URL 和本地檔案路徑。
- 除非 `AllowClipboardRead` 和 `AllowClipboardWrite` 允許，程式不能讀寫剪貼簿。
