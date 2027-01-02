---
title: 小组件
description: 在主屏幕、锁定屏幕、Mac 桌面和 Android 启动器上显示应用的视图。
group: 平台功能
order: 74
---

无论应用是否在运行，小组件都能在 iPhone、iPad、Mac 和 Android 上显示应用的概览。

## 小组件种类

在 `nsgo.yaml` 中声明每种小组件：

```yaml
widgets:
  - kind: counter
    name: Counter                 # 显示在系统的小组件库中
    description: Shows the count.
    families: [small, medium, circular]  # 另有 large、extra_large、rectangular 和 inline
    # platforms: [ios, android]   # 包含此种类的平台，可选 ios、macos 和 android；默认全部
# apple: { app_group: group.dev.example.hello }  # 共享 App Group，默认为 group.<id>
```

`build` 用 Xcode 的 Swift 编译器编译 Apple 小组件扩展；Android 以应用小部件显示同样的内容。`name` 和 `description` 可以是文案键，用于翻译。iOS 的 `-embed` 构建把扩展交给宿主的 Xcode 工程签名（[嵌入](embedding.md#ios-与-tvos)）。

Mac App Store 构建需要 `apple.app_group`，以及 `sign.macos_profile` 和 `sign.widgets_profile` 描述文件（[应用商店](building/stores.md)）。

## 时间线

`widget.Update` 设置某种小组件显示的内容，它是一组条目，系统到时间就切换，不需要应用：

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- `Date` 为零值表示现在。
- `Entry.Families` 给某个尺寸单独的视图；`Entry.URL` 在点按时打开应用。
- 在后台时，iOS 每天只允许几十次更新。
- `widget.Available` 说明小组件是否可用；它可以在 `nsgo.Run` 之前运行。

## 可配置的小组件

带 `parameters` 的种类让用户在添加或编辑每个小组件时选择它显示什么，例如多个账户中的一个：

```yaml
widgets:
  - kind: account
    name: Account
    parameters:
      - name: account
        title: Account   # 文案键或文本；为空时用 name
```

应用设置每个参数的选项，并为小组件可能显示的每种配置发布一条时间线：

```go
var options []widget.Option
for _, a := range accounts {
	options = append(options, widget.Option{ID: a.ID, Title: a.Name})
	widget.UpdateConfigured("account", widget.Configuration{"account": a.ID}, entryFor(a))
}
err := widget.SetOptions("account", "account", options...)
```

- 系统的编辑界面列出最后设置的选项，不需要应用；新的小组件显示第一个。
- 小组件显示其配置的时间线，没有时显示 `widget.Update` 设置的该种类的时间线。
- 不带条目的 `UpdateConfigured` 删除该配置的时间线。
- iOS 17 和 macOS 14 起可以配置小组件，更早的系统显示该种类的时间线。Android 启动器在添加小组件时询问，Android 12 起也可以重新配置。
- Android 12 之前已放置的小组件不能重新配置：还没有任何参数设置了选项时，小组件不会被添加，而是打开应用，所以应在启动时设置选项。
- 在 iOS 15-16 和 macOS 11-13 上，带参数的种类以另一个名字注册。给已经发布的种类加上 `parameters` 会移除用户在这些系统上放置的小组件，而在这些系统上放置的小组件在升级到 iOS 17 或 macOS 14 后需要重新添加。

选项很多时，只发布正在使用的配置。`widget.Placements` 向系统查询用户放置的小组件，每个都带有种类和配置：

```go
go func() {
	placed, err := widget.Placements(ctx)
	if err != nil {
		return // 这里没有小组件，或系统没有回答
	}
	for _, p := range placed {
		if p.Kind == "account" && p.Configuration != nil {
			widget.UpdateConfigured(p.Kind, p.Configuration, entryForID(p.Configuration["account"]))
		}
	}
}()
```

- 它会等待系统回答，所以应在单独的 goroutine 中调用，并在应用启动和回到前台时查询：用户放置或编辑小组件时，应用不会收到通知。
- 在 Apple 平台上，新添加的小组件使用第一个选项，也会如此报告。请始终发布该选项的时间线，供应用下次查询之前添加的小组件使用。
- 用户编辑小组件后，Apple 平台还会在一段时间内（可能超过一分钟）列出它之前的配置。
- 在 macOS、iOS 和 Android 以外的平台上，它报告 `widget.ErrUnsupported`。

## 视图

小组件的视图按 SwiftUI 的方式布局：`Text`、`Symbol`、`Image`、`Column`、`Row`、`Stack`、`Spacer`、`Divider`、`Rectangle`、`Progress`、`Gauge` 和 `Date`，`Date` 的 `Timer` 和 `Relative` 格式会自己计时：

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`、`Secondary` 和 `Accent` 跟随外观。

在 iOS 17、macOS 14 及以上，可以将 `Symbol.Effect` 设为 `widget.Pulse`、`widget.VariableColor`、`widget.Bounce` 或 `widget.Replace`。`Bounce` 和 `Replace` 在符号名称变化时触发，是否播放动画由系统决定。

数字变化时，可将 `Text.Transition` 或 `Date.Transition` 设为 `widget.NumericText`；显示的字符串不变、仅颜色或字号变化时，可使用 `widget.Interpolate`。如果字符串发生变化，SwiftUI 会改用透明度过渡。

要让进度条或圆环随时间推移自动填充，可为 `Progress` 或 `Gauge` 指定 `Start` 和 `End`（`time.Time`）。在 iOS 16.1、macOS 13 及以上，系统会自行推进进度，无需新条目；Android、旧系统以及缺失或倒置的区间会回退使用 `Value`。

## 按钮

`widget.Button` 在 Android 以及 iOS 17、macOS 14 及以上运行 `widget.OnAction`，不打开应用。请在 `main` 中、`nsgo.Run` 之前注册处理函数，并在返回前调用 `widget.Update`：

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

启动器根据小组件的大小选择尺寸。链接通过 `url_schemes` 中的 scheme 打开应用。未来的条目在后台可能延迟。`Timer` 保留字体的字重、设计和斜体；但 Android 没有圆体设计，Android 12 之前字重 200、600 和 800 显示为系统字体中最接近的一种。Apple 只许可在自家平台上使用它的符号，因此请给每个 `Symbol` 设置在这里绘制的 `SVG`，例如 `lucide.Droplet()`：其中的 `currentColor` 取样式的颜色，自带的颜色保持不变。没有 `SVG` 时，`plus` 等少数简单名称显示为字符，其他名称不绘制任何内容，并记录一条警告。`-embed` 的 AAR 也带上小组件，Gradle 宿主因此能和 Play Billing 一起使用（[嵌入](embedding.md#android)）。应用没有运行时，点按按钮会在后台启动它，不显示视图。处理函数返回后 Android 可能很快结束应用，因此请把它改动的内容存到文件里，例如 `core.AppDirs(id).Data` 下。用户限制应用的电池用量时，点按可能延迟送达；强行停止后，打开应用之前按钮不起作用。
