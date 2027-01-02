---
title: 平台服务
description: 提醒框、剪贴板、链接与文件、菜单、应用生命周期、电池、方向和手势。
group: 平台功能
order: 62
---

## 提醒框与剪贴板

`cx.ShowAlert` 显示系统的提醒框或操作表，并以按下的操作的下标作答：

```go
cx.ShowAlert(core.AlertConfig{
	Title:   "删除这个文件？",
	Message: "此操作无法撤销。",
	Actions: []core.AlertAction{
		{Label: "取消", Role: core.AlertCancel},
		{Label: "删除", Role: core.AlertDestructive},
	},
}, func(index int) {
	if index == 1 {
		remove()
	}
})
```

`Input` 给提醒框加一个文本框，操作表不能加：macOS、iOS、tvOS、watchOS、Android、Windows、Linux、Web、终端和小程序支持显示文本框，HarmonyOS 显示不带文本框的提醒框。`done` 运行前，`Input.Value` 是用户留在框里的文字；没有显示文本框时，它保持初始文字。`SelectAll` 在支持的平台上选中初始文字，`Required` 在文本框为空时禁用取消以外的所有操作（小程序会重新弹出提示）。要输入密码时设置 `Secure`：文本框只显示圆点，文字不能复制或剪切，屏幕阅读器也不会读出它；小程序弹窗不支持密码掩码（且超过两个操作时会打开操作表），旧版 Android 运行时若无法隐藏文字，提醒框都不显示文本框。测试用 `App.AnswerInput` 往里输入：

```go
name := &core.AlertInput{Value: "旅行", SelectAll: true, Required: true}
cx.ShowAlert(core.AlertConfig{
	Title:   "重命名",
	Input:   name,
	Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "重命名"}},
}, func(index int) {
	if index == 1 {
		rename(name.Value)
	}
})
```

读写剪贴板；读取是异步应答的：

```go
cx.ReadClipboard(func(text string) { pasted.Set(text) })
cx.SetClipboard("Hello")
```

- 密码、令牌这类机密用 `ClipboardOptions` 写入：`Sensitive` 在平台支持时让它不进剪贴板历史、剪贴板管理器和其他设备，`Expire` 在指定时间后若剪贴板仍是这段文本就清空它：

```go
cx.SetClipboard(token, core.ClipboardOptions{Sensitive: true, Expire: time.Minute})
```

  iOS 自己让它过期，应用挂起后也有效；其他平台由引擎在应用运行期间清空，无论是应用的哪个窗口复制的。Android 只允许拥有输入焦点的应用检查剪贴板，所以在应用处于后台时到期的内容，会在应用回到前台时清空。再次复制（包括相同文本）会取消之前的过期。Web 没有标记，只在页面已能读取剪贴板时才清空；HarmonyOS 和小程序暂时都不支持。测试用 `App.ClipboardSensitive` 读取标记，`Advance` 越过过期时间后剪贴板为空。
- `ClipboardOptions.HTML` 把同样内容的带格式版本与文本一起写入，富文本编辑器粘贴前者，纯文本输入框粘贴后者。小程序和终端只写入文本：

```go
cx.SetClipboard("Hello", core.ClipboardOptions{HTML: "<b>Hello</b>"})
```

- `ClipboardOptions.Done` 告诉应用这次写入的结果：系统会回报的平台（macOS、Windows、Android、Web、HarmonyOS、小程序和小游戏）给出 `ClipboardWritten` 或 `ClipboardFailed`，没有剪贴板的 tvOS 和 watchOS 给出 `ClipboardFailed`，不回报的平台（iOS、Linux 和终端）立即给出 `ClipboardRequested`。测试中为 `ClipboardWritten`：

```go
cx.SetClipboard(link, core.ClipboardOptions{Done: func(w core.ClipboardWrite) { copied.Set(w != core.ClipboardFailed) }})
```

- `SetClipboardImage` 和 `ReadClipboardImage` 处理图片。
- 在桌面上，`WriteClipboardFiles` 像文件管理器一样复制文件：

```go
cx.WriteClipboardFiles([]string{exported}, func(err error) {
	if err != nil {
		status.Set(err.Error())
	}
})
```

- 在 macOS 和 Windows 上，`ReadClipboardItems` 和 `WriteClipboardItems` 保存和恢复剪贴板上的所有格式；`ClipboardChangeCount` 检测新的复制。

## 打开链接与文件

`cx.OpenURL` 在浏览器或对应的应用中打开链接。`core.CheckURL` 检查 URL 是否可以打开：

```go
if err := core.CheckURL(url); err == nil {
	cx.OpenURL(url, func(opened bool) {
		if !opened {
			status.Set("没有应用能打开这个链接。")
		}
	})
}
```

- `cx.OpenFile` 用默认应用打开文件。
- `cx.Share` 显示文件或文字的分享面板：

```go
cx.Share(core.ShareOptions{
	Files: []core.SharedFile{{Path: path, Name: "Notes.txt"}},
	Text:  "来自 NSGo 的笔记",
}, func(shown bool, err error) {})
```

- `mobile.OnShared` 接收其他应用分享给你的内容（[接收分享](building/integration.md#接收-ios-分享)）。
- 在桌面上，`desktop.RevealFile` 在访达或资源管理器中显示文件，`desktop.TrashFile` 把它移到废纸篓。
- `desktop.QuickLook` 在 macOS、Windows 和 GNOME 上预览文件：

```go
if desktop.CanQuickLook(cx) {
	desktop.QuickLook(cx, []string{reportPath, sourcePath}, 0)
}
```

- `desktop.LookUp` 为选中的文字显示 macOS 词典：

```go
var area core.Ref
var selected core.TextSelection
core.View{Ref: &area, Selectable: true, OnTextSelection: func(s core.TextSelection) { selected = s }, Children: subtitles}
// 在菜单项或快捷键中：
if desktop.CanLookUp(cx) {
	desktop.LookUp(cx, selected.Text, &area, selected.Bounds)
}
```

## 原生菜单图标

`desktop.MenuItem.Icon` 在应用菜单、程序坞菜单、托盘菜单和弹出菜单中显示图标，在 iOS、tvOS 以及 Android 10 及以上，从视图打开的菜单（如 `base.MenuButton` 的菜单）也会显示。单色 SVG 跟随菜单的文字颜色。`desktop.MenuItem.Symbol` 在 macOS 和 iOS 上显示指定的 SF Symbol（符号不可用或在其他平台上时回退到 `Icon`）。

```go
desktop.SetApplicationMenu(cx, []desktop.MenuItem{{
	Label: "文件",
	Items: []desktop.MenuItem{
		{Label: "打开文件夹…", Symbol: "folder", Icon: desktop.MenuIcon{SVG: lucide.Folder()}, OnSelect: openFolder},
		{Label: "导出", Icon: desktop.MenuIcon{Data: exportPNG, Template: true}, OnSelect: exportFile},
	},
}})
```

`desktop/locales` 包按应用的语言提供标准菜单标题（`File`、`Edit`、`View`、`Window`、`Help`、`Services`、`Speech`）。

在 Windows 和 Linux 上，每个窗口只显示在它里面设置的菜单；它自己的菜单里没有的快捷键，会触发应用菜单（在 `nsgo.Run` 的作用域里设置）中的菜单项。“关闭”等菜单项作用于最前面的窗口。

## 生命周期与设备

- `cx.Env().Lifecycle()` 说明应用处于活跃、非活跃还是后台。
- `cx.OnQuit` 在应用退出时保存工作，有 200 毫秒完成：

```go
cx.OnQuit(func(ctx context.Context) { saveDraft(ctx) })
```

- `desktop.OnQuitRequest` 可以取消或推迟退出，比如询问未保存的修改。注销时、Linux 用 SIGTERM 结束应用时，以及 Windows 安装程序或卸载程序关闭应用时，`Forced()` 为 true，不能等待。应用随后会重启时 `Restart()` 为 true，例如 `desktop.RequestRestart` 和更新。
- `cx.OnKey` 绑定快捷键；`core.KeyOptions` 设置它在哪里生效。
- `cx.OnOpenFiles` 接收用应用打开的文档。
- `desktop.FrontmostApp` 说明哪个应用在最前面，用于桌面宠物和时间记录工具。
- `cx.Env().DeviceName()` 和 `DeviceModel()` 识别设备。
- `cx.Env().DisplayServer()` 在 Linux 上按 GDK 的显示返回 `"x11"` 或 `"wayland"`，其他平台为空。
- `core.NativeRuntime()` 报告界面字体、通用字体匹配、fontconfig 和 HarfBuzz 版本，以及 glycin 等图像解码器的支持格式或关闭原因，供应用做诊断。Windows 报告已安装的 WIC 解码器，macOS 和 iOS 报告 ImageIO 能读的格式，Android 报告 `ImageDecoder` 能读的格式，它们都不报告字体；其它平台暂时没有报告。
- `cx.Env().ThermalState()` 和 `LowPowerMode()` 帮助应用减轻负载。

## 电池

`cx.Env().Battery()` 给出 0 到 1 的电量以及是否在充电；`cx.OnBatteryChange` 接收变化。

```go
battery := cx.Env().Battery()
if battery.State == core.BatteryUnplugged && battery.Level >= 0 && battery.Level <= 0.2 {
	// 提示连接充电器。
}
cx.OnBatteryChange(func(b core.Battery) { log.Printf("battery %v %v", b.Level, b.State) })
```

## 保持屏幕常亮

`cx.KeepAwake("Playing video", core.KeepAwakeOptions{Display: true})` 让屏幕保持常亮，直到你调用它返回的释放函数或 scope 结束。在 Web 上，iframe 里的页面只有在嵌入方用 `allow="screen-wake-lock"` 委派这项功能时才能拿到常亮锁，否则这次保持不起作用。

## 界面方向

`cx.RequestOrientation(core.OrientationLandscape)` 请求横屏（比如全屏播放器），直到它的 scope 结束。在浏览器中，先在按下时用 `desktop.ToggleFullScreen(cx)` 进入全屏。

## 系统边缘手势

在屏幕边缘有控件的游戏，可以在控件活动时请系统推迟边缘手势：

```go
release := mobile.DeferSystemGestures(cx, mobile.SystemGestureOptions{
	IOSEdges: mobile.GestureEdgeBottom,
	AndroidRects: []core.Bounds{{
		Origin: core.Point{Y: 120},
		Size:   core.Size{Width: 24, Height: 96},
	}},
})
```

## Android 悬浮窗

`mobile.OpenOverlay` 在 Android 上把视图显示在其他应用之上，比如悬浮的比分。它需要 `android.permissions` 中的 `SYSTEM_ALERT_WINDOW`，并由用户在系统设置中授权：

```go
mobile.RequestOverlayPermission(cx, func(p core.OverlayPermission) {
	if p == mobile.OverlayGranted {
		mobile.OpenOverlay(cx, mobile.OverlayOptions{Width: 200, Height: 80}, Score)
	}
})
```

## Spotlight 索引与应用快捷方式

在支持系统搜索索引的平台（macOS 与 iOS 的 Core Spotlight，`cx.Env().CanIndexItems()` 为真）上，可以用 `core.IndexItems`、`core.RemoveIndexedItems` 和 `core.RemoveAllIndexedItems` 索引应用对象；用户在系统搜索中打开条目时，其 `Link` 会通过 `cx.OnOpenLinks` 送达：

```go
if cx.Env().CanIndexItems() {
	_ = core.IndexItems(core.SearchItem{
		ID:       "server:prod",
		Title:    "Production",
		Subtitle: "us-east-1",
		Keywords: []string{"prod", "api"},
		Link:     "myapp://servers/prod",
	})
}
```

其他平台的 `cx.Env().CanIndexItems()` 为假，调用会返回 `core.ErrSearchIndexUnavailable`。Android 也是如此：它的 AppSearch 可以存储应用的条目，但系统不保证会在任何搜索界面中显示或打开它们。

静态快捷方式可在 `nsgo.yaml` 的 `shortcuts:` 中声明（`id`、`title`、`subtitle`、`icon`、`link`），编译进 iOS `UIApplicationShortcutItems`、Android `res/xml/shortcuts.xml`、macOS 程序坞菜单、Windows 跳转列表（Jump Lists）以及 Linux `.desktop` 的 `Actions=`；动态快捷方式可在运行时调用 `core.SetShortcuts`（覆盖 iOS 主屏幕快捷操作、Android `ShortcutManager`、macOS 程序坞菜单、Windows 跳转列表，以及配置了应用 ID 且具备会话 D-Bus 时的 Linux Unity 启动器快捷菜单，由 `cx.Env().CanSetShortcuts()` 报告支持情况，并与 `desktop.SetDockMenu` 及 `desktop.AddRecentFile` 共存）。不传参调用 `core.SetShortcuts()` 会清空动态快捷方式并保留静态快捷方式；打开任一快捷方式都会通过 `cx.OnOpenLinks` 送达其 `Link`。不支持的目标（Web、tvOS、watchOS、HarmonyOS、小程序、TUI、嵌入视图，以及没有应用 ID 或会话 D-Bus 的 Linux 会话）通过 `Env` 返回 false 并返回 `core.ErrSearchIndexUnavailable` 或 `core.ErrShortcutsUnavailable`；无头测试可使用 `nsgotest.SearchIndex()` 与 `nsgotest.AppShortcuts(...)`。
