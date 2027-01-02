---
title: 列表与滚动
description: 原生滚动视图，以及只构建屏幕上的行的列表。
group: 核心概念
order: 26
---

## 滚动视图

`core.Scroll` 是平台自己的滚动视图：惯性、回弹和滚动条都是原生的。子元素纵向排列，设置 `Horizontal` 后横向排列。

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

把内边距放在内容上，而不是滚动视图外面，这样滚动条贴着边缘。

- `Behavior` 设置分页、吸附、回弹，以及何时收起键盘。
- `OnRefresh` 和 `Refreshing` 实现下拉刷新。
- `OnLoadMore` 在接近末尾时运行，用于加载下一页；`LoadingMore` 返回 true 期间不运行。
- `MinZoomScale` 和 `MaxZoomScale` 允许双指缩放。
- `OnScroll` 报告偏移；`Ref` 用 `ScrollTo`、`ScrollToEnd` 和 `ScrollBy` 在代码中滚动，用 `RevealKey` 滚动到 `core.Each` 的某一行。

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## 列表

`core.List` 显示任意数量的行，只构建靠近屏幕的行。`Count` 给出行数，`Row` 构建一行，`Key` 让每行始终对应自己的条目。

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

行会被复用：在 `ContentFunc` 等函数里读取 `r.Index()`，不要在构建行时只读一次。

- `Header`、`Footer`、`Empty` 和 `Separator` 填充行的前后和之间。
- `NumColumns` 排成网格；`Horizontal` 横向滚动。
- `StickyHeaderIndices` 固定某些行，比如分组标题。
- `FollowEnd` 返回 false 时暂停跟随末尾，比如列表正显示较早的一段聊天记录。
- `Ref.ListItemRange` 给出某一行在内容中的起点和尺寸，尚未测量的行用估算值。
- `StickySpans` 在单列且未反转的列表里，为每段连续的行叠放一个 `StickyAccessory`，比如一组消息旁的发送者头像。其中设了 `Position: core.Sticky` 的内容在整段行内保持固定。
- `OnLoadMore` 在接近末尾时运行，用于加载下一页。
- `Alignment: core.ListAlignEnd` 从末尾开始并跟随新行，就像聊天那样。
- `Ref.ScrollToIndex` 滚动到某一行；`Ref.RevealIndex` 按最小距离滚动以完整显示该行，行高于列表时对齐到行首。
- `RetainNearbyRows` 在两侧各额外保留三屏已绑定的行，回滚时可以直接复用。保留的行仍然活跃，会占用更多内存，不计入 `MaxCells`。
- `MaxCells` 限制保留供复用的闲置单元数量，超出时优先销毁最早的单元以释放解码图片等资源（`0` 表示不限制）。

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## 分列的卡片

`ui.Masonry` 把高矮不一的卡片分列排开，列平分宽度，像卡片墙一样。宽度能放下几列至少 `MinColumnWidth` 宽、间隔 `Gap` 的列，就分几列；每张卡片按实际测得的高度，放到当前最矮那一列的下面。

```go
ui.Masonry{
	MinColumnWidth: 260,
	Gap:            12,
	Padding:        core.All(16),
	Count:          func() int { return len(groups.Get()) },
	Key:            func(i int) any { return groups.Get()[i].Owner },
	Item: func(cx *core.Scope, index func() int) core.Node {
		return groupCard(cx, groups.Get()[core.Untracked(cx, index)])
	},
}
```

- 它只上下滚动，宽度或卡片高度变化时重新排列。
- `Key` 让卡片在数据变化时保留下来，移到新位置。
- 它会构建所有卡片：大量同高的行请用列表。

## 分组列表

`ui.FormList` 把行显示在卡片上，分成带标题的分组，例如设置或按天分组的条目；开启 `ui.Adapt.System` 后，在 iOS 上就是系统自己的表格：[整页的行](forms.md#整页的行)。

## 表格

`base/datatable` 能显示百万行，带固定表头、固定列、排序、选择，以及调整和移动列。`base.Table` 是适合少量数据的普通表格，`base/plot` 绘制图表。
