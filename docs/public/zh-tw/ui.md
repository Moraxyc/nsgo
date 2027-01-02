---
title: 元件參考
description: 最常用的元件，以及它們的變體、狀態和無障礙。
group: 元件
order: 40
---

這些是 `ui` 的元件：帶樣式、跟隨主題、支援無障礙。每頁都從最短的範例開始。[線上體驗](https://nsgo.dev/gallery/)可以在瀏覽器中檢視每個元件的演示。

## 適配裝置和視窗

元件在所有裝置上都是同一尺寸、形態和外觀。在根上呼叫 `ui.SetAdapt`，可以分別開啟各項適配：

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch`：按鈕高 40、44 和 48 點，輸入框與預設按鈕等高，表單列至少 48 點。`ui.TouchAuto` 在觸控螢幕上（包括手機瀏覽器）開啟。
- `Compact`：對話框、選單和選擇器從底部彈出面板。`ui.CompactAuto` 在視窗窄於 600 點時開啟。
- `System`：使用平台自己的開關。`ui.SystemAuto` 在 macOS 和 iOS 上開啟；`ui.SystemOn` 再加上 Android。在 iOS 上，按鈕、選單、選擇框、分段標籤、進度列、計量條和載入指示也使用 UIKit 自己的控制項，iOS 26 起為液態玻璃，`ui.FormList` 就是它的表格（[整頁的行](forms.md#整頁的行)），其他地方的表單分組採用系統的尺寸；UIKit 控制項做不到的用法（例如可搜尋的選擇框）保持 ui 的外觀。在 `Icon` 之外設定 `Symbol`，這些控制項在 iOS 上就改用對應的 SF Symbol，例如 `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`。
- 每項預設關閉；`ui.TouchOn` 和 `ui.CompactOn` 在所有裝置上開啟。更深處的 `SetAdapt` 只作用於它自己的子樹；只改一項時，修改 `ui.AdaptOf(cx)` 再設回去。

## 操作

- [按鈕](ui/button.md)：按鈕、圖示按鈕和連結。

## 文字與輸入

- [文字](ui/text.md)：段落、span 和連結。
- [輸入框](ui/input.md)：文字欄位。
- [核取方塊](ui/checkbox.md)、[開關](ui/switch.md)、[選擇器](ui/select.md)和[滑桿](ui/slider.md)。

## 集合

- [清單](ui/list.md)：任意數量的行，支援選擇。
- [捲動](ui/scroll.md)：支援分頁、吸附、縮放和重新整理的捲動檢視。

## 導覽

- [分頁](ui/tabs.md)：標籤清單、分段控制項和系統標籤欄。

## 浮層

- [對話框](ui/dialog.md)：模態框、底部面板和提醒框。
- [選單](ui/menu.md)：選單和右鍵選單。

## 通知訊息

`ui.Toaster` 顯示會自動消失的簡短訊息。`Limit` 讓它們排隊，`ToastContent.Action` 新增按鈕，`Toasts.Style` 統一修改樣式。

## 線上體驗中的更多元件

表格、圖表、程式碼編輯器、富文字、終端機、停靠面板、命令面板，以及顏色、日期和表情選擇器。

一些較大的元件可以複製到你的應用程式裡修改：聊天、程式碼編輯器、提交圖、差異檢視、檔案選擇器、流程圖、富文字編輯器和終端機。見[複製元件](copying-components.md)。
