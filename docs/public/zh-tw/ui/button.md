---
title: 按鈕
description: 按鈕、它的變體和尺寸、圖示按鈕和連結。
group: 元件
order: 41
---

`ui.Button` 被按下時執行 `OnPress`。

```go preview=button/basic
ui.Button{Text: "儲存", OnPress: save}
ui.Button{Text: "取消", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## 變體與尺寸

- `Variant`：`ButtonPrimary`（預設）、`ButtonSecondary`、`ButtonOutline`、`ButtonGhost`、`ButtonTinted`、`ButtonDanger`、`ButtonGhostTinted` 或 `ButtonGhostDanger`。
- `Size`：`SizeDefault`、`SizeSmall` 或 `SizeLarge`。[`ui.SetAdapt`](../ui.md) 的觸控尺寸下按鈕更高。
- `Icon` 新增前置圖示；`Flex` 分享一行的寬度。

```go preview=button/variants
ui.Button{Text: "刪除", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "繼續", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "儲存", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` 控制按鈕的版面配置，比如填滿容器：

```go
ui.Button{Text: "繼續", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## 圖示按鈕

`ui.IconButton` 只有圖示。請給它 `Label`：螢幕閱讀器會讀出它，桌面上它還會作為提示顯示。

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "刪除", Variant: ui.IconButtonGhost, OnPress: remove}
```

## 狀態

`Disabled` 接受函式，所以能跟隨 訊號：

```go
ui.Button{Text: "正在儲存…", Disabled: saving.Get, OnPress: save}
```

`Busy` 在操作進行時顯示載入指示並忽略按下。`BusyLabel` 在旁邊顯示一條訊息。

```go preview=button/busy
ui.Button{Text: "儲存", Busy: saving.Get, BusyLabel: "正在儲存…", OnPress: save}
```

`Shortcut` 在文字後顯示快捷鍵，比如 `⌘↩`。按鍵由應用程式自己繫結。

```go
ui.Button{Text: "傳送給 " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## 連結

`ui.Link{Text: "Docs", Href: "/docs"}` 是強調色的連結。

## 無障礙

按鈕被讀作按鈕，名稱是它的文字；`Label` 可以替換名稱。回車和空格按下聚焦的按鈕。

需要自己的外觀？用 [`base.Button`](../authoring/base.md#button)。
