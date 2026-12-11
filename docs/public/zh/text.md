---
title: 文本
description: 用 span、字体、选择和文档显示文本。
group: 核心概念
order: 23
---

## 一段文本

`core.Text` 是一个段落，由平台的文本引擎排版，在盒子内自动换行。

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` 是固定内容；`ContentFunc` 跟随 signal。
- `MaxLines` 限制行数，`EllipsizeMode` 决定省略号的位置。
- `AdjustsFontSizeToFit` 缩小文字以放得下，最小到 `MinimumFontScale`。
- 文本像 CSS 一样继承外层视图的 `FontSize`、`Color`、`LineHeight` 等文字字段。

## Span 与链接

`Spans` 用多段内容组成一段文本，每段有自己的样式。带 `OnPress` 的 span 就是链接。

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "继续即表示你同意"},
	{Content: "服务条款", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: "和"},
	{Content: "隐私政策", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "。"},
}}
```

- `SpansFunc` 随 signal 重建 span，只更新变化的部分。
- span 的 `Background` 和 `CornerRadius` 在文字后面画一个框。
- `Attachment` 把一个视图（比如图标）放进行内：

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "用 "},
	{Attachment: core.Icon{SVG: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " 搜索 NSGo"},
}}
```

## 字体

`FontFamily` 接受字体族名或 CSS 风格的列表，后面的字体补上前面缺少的字符。`core.FontMonospace` 是系统的等宽字体。`FontAxes` 和 `FontFeatures` 设置可变字体轴和 OpenType 特性。

把字体放在 `resources/` 下并在启动时注册，或之后注册字节：

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

cx.RegisterFont(data) // 一个 TrueType 或 OpenType 字体
```

`Language` 设置文本的语言，用于选择地区字形，比如日文汉字：

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

文本跟随用户的文字大小，除非设置了 `NoFontScaling`；`MaxFontSizeMultiplier` 限制放大倍数。

## 选择

`SelectableOn` 让用户选择和复制一段文本。设置了 `Selectable` 的 `View` 会让其中的文本像网页一样一起选择。`OnTextSelection` 以纯文本、Markdown 和 HTML 报告选区。

双击或长按选中一个词。在 macOS 和 iOS 上，词来自系统词典，中文和日文也按词切分；其他平台按 Unicode 词边界切分。`cx.WordRange` 和 `cx.NextWord` 给应用自己的文本处理同样的词，以 UTF-16 偏移表示。

`cx.MeasureText` 测量一段文字在某个字体下的尺寸。

## 文档

`base/textview` 显示 Markdown 或 HTML：标题、列表、表格、代码、图片、公式和链接。

```go
textview.TextView{
	Markdown: "## NSGo\n\n用 **Go** 写的原生视图。",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **公式和图表**：把 [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich)（同时启用两者用 `rich.Plugins()`，或按需单独导入 `nsgo-rich/formula` / `nsgo-rich/diagram` 以隔离链接体积）加入 `Plugins`，即可绘制 TeX 和 Mermaid。任何 `textview.Plugin` 都可以绘制一种代码语言。
- **流式内容**：`Options.Streaming` 显示分段到达的文档（比如聊天回复），不会闪现写了一半的 Markdown，`TextView` 也会对增长中的 `MarkdownFunc` 自动进行增量解析（缓存已定型的块、围栏代码块和管道表格）。如果在传给 `TextView` 之前需要先变换 `Document`，可使用 `textview.NewMarkdownStream(opts, extensions...)` 并在每个分片调用 `stream.Update(source)`。`FadeIn` 让新字符淡入。
- **Span 与剧透**：要求颜色的 HTML `<span>` 和 `<font>` 元素，或带 `data-*` 属性的元素，会读作带颜色和属性的 `textview.Span`，应用可据此映射自己的标记；`textview.Spoiler` 把内容藏在 `PartSpoiler` 的遮挡条后，按下才显示，`TextView.SpoilerTooltip` 说明原因，隐藏剧透中的附件不可见也不接收按下。
- **代码块**：`CodeBlockMaxLines` 把每个代码块限制在该行数内，其余部分在固定高度内纵向滚动；高度在布局前由代码的行高和 `PartCodeBlockScroll` 的上下内边距算出，代码块尺寸因此不会变化；没有代码行高时不限制。
- **搜索**：`textview.Search` 在多个视图中查找并高亮文字：

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## 富文本编辑

`ui/richeditor.View` 以主题外观编辑富文本；`base/richeditor` 是无样式形式。在手机上，长按选择文字，系统编辑菜单提供复制、剪切和粘贴。

自定义文本控件可以用 `Ref.OpenEditMenu` 在聚焦的 `core.Input` 上打开系统编辑菜单。
