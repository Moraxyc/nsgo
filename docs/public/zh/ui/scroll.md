---
title: 滚动
description: 平台的滚动视图，支持分页、吸附、缩放和刷新。
group: 组件
order: 49
---

`core.Scroll` 是平台自己的滚动视图。它填满容器，内容在其中滚动。

```go preview=scroll/basic height=240
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

把内边距放在内容上，让滚动条贴着边缘。

## 行为

`Behavior` 设置分页、吸附、回弹，以及何时收起键盘：

```go preview=scroll/paging height=240
core.Scroll{
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: pages,
}
```

- `Horizontal` 横向滚动。
- `MinZoomScale` 和 `MaxZoomScale` 允许双指缩放。
- `HideIndicator` 隐藏滚动条；`Bar` 绘制自己的滚动条。
- `FlexContent` 让子元素先像在普通容器里一样伸缩，放不下再滚动，所以里面的列表会占用剩下的空间，自己滚动。
- `Behavior.ScrollbarInset` 让滚动条避开浮在内容上方的栏，内容仍从栏下滚过。在 iOS 上，滚动条已自动避开安全区、导航栏和键盘，这个边距在此之外再加；其他平台从视图边缘算起。

## 下拉刷新

设置 `OnRefresh`，并在工作进行时设置 `Refreshing`：

```go
refreshing := core.NewSignal(cx, false)
core.Scroll{
	Refreshing: refreshing.Get,
	OnRefresh:  func() { refreshing.Set(true); reload(cx) },
	Children:   content,
}
```

## 用代码滚动

`Ref` 用 `ScrollTo` 和 `ScrollToEnd` 滚动。`ScrollBy` 按差值移动偏移，不打断拖动或惯性滑行，用于补偿上方某行测得比估计更高的差值。内部的视图可以用 `Reveal` 把自己滚动到可见：

```go
row.Reveal(core.RevealOptions{Vertical: core.ScrollAlignCenter, Animated: true})
```

`OnScroll` 报告偏移；`OffsetValues` 每帧跟随它，用于随滚动收起的标题栏。

`AnchorContent` 在上方添加内容时保持阅读位置，比如加载更早的聊天消息时。设置 `AnchorContentPastStart` 后，停在起点的滚动视图不会随之滚动，上方新增的内容会直接显示。

## 边缘

每个平台保留自己的边缘效果：macOS 和 iOS 是回弹，Android 是拉伸，Windows 和 Linux 是停住。
