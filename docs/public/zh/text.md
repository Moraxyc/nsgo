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
- `WritingMode` 可设为 `core.WritingModeVerticalRL` 以竖排显示中文和日文文本（默认 `core.WritingModeHorizontal`），只作用于当前 `core.Text`，不会继承给子视图。行自上而下、列自右向左排布；中日文字符与竖排标点直立并使用竖排字形（`vert`），拉丁字符顺时针旋转 90°。固定高度下会自动向左换列，`MaxLines` 与 `EllipsizeMode` 按列生效。支持 macOS、iOS、tvOS、watchOS、Windows、Linux、Android 和 Web（仅限展示文本，输入框保持横排）。
- `MaxLines` 限制行数，`EllipsizeMode` 决定省略号的位置。
- `Style.LineBreak` 决定在哪里换行。`core.LineBreakSpaces` 只在空白处换行，`git status --short` 这样的命令不会把 `--` 留在行尾；只有一个词本身就比一行宽时才会从词中间断开。`core.LineBreakAnywhere` 可在任意两个字符之间换行，适合哈希值和长标识符。默认按平台对文本语言的规则换行；外层视图设置了其他值时，用 `core.LineBreakAuto` 恢复默认。它作用于整段文本，因此 span 上的设置会被忽略，输入框也会忽略它。复制的内容和屏幕阅读器读到的文本不变。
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
- 设置 `TextDecorationStyle: core.DecorationZigzag`（或样式类 `decoration-zigzag`）可绘制锐利的 45° 诊断锯齿下划线；显式的小于 1pt 的 `TextDecorationThickness`（如 `core.Pt(0.7)`）在高 DPI 屏幕上保持原值。
- span 的 `Background` 和 `CornerRadius` 在文字后面画一个框。
- `Attachment` 把一个视图（比如图标）放进行内：

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "用 "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " 搜索 NSGo"},
}}
```

## 字体

`FontFamily` 接受字体族名或 CSS 风格的列表，后面的字体补上前面缺少的字符。`core.FontMonospace` 是系统的等宽字体。`FontAxes` 和 `FontFeatures` 设置可变字体轴和 OpenType 特性。

把字体放在 `resources/` 下并在启动时注册，或之后注册字节：

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType、OpenType、字体集合、WOFF 1.0 或 WOFF2
```

返回的字体族名称可直接用于 `Style.FontFamily`。NSGo 从字体内容而非文件名中读取名称。WOFF2 只支持单个字体，不支持字体集合。压缩数据流、解压后的表和重建的字体大小均不得超过 64 MiB。无效的数据流会返回错误，不会替换已注册的字体。在 Web 上，浏览器加载完字体后会刷新文本。

`Language` 设置文本的语言，用于选择地区字形，比如日文汉字：

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

文本跟随用户的文字大小，除非设置了 `NoFontScaling`；`MaxFontSizeMultiplier` 限制放大倍数。

`FontSmoothing: core.FontSmoothingAntialiased` 或 `antialiased` 类在 macOS（含输入框）和 Web 上以灰度抗锯齿绘制更细的字形，如同 CSS 的 `-webkit-font-smoothing: antialiased`；文本与输入框会继承它，`FontSmoothingAuto`（`subpixel-antialiased`）恢复平台的渲染。

## 选择

`SelectableOn` 让用户选择和复制一段文本。设置了 `Selectable` 的 `View` 会让其中的文本像网页一样一起选择。`OnTextSelection` 以纯文本、Markdown 和 HTML 报告选区，并给出 `Bounds`（选中各行的外框）和 `FocusBounds`（用户拖动结束处的光标），都以该视图为坐标：用视图的 `Ref.Bounds` 换算到界面坐标后，就能把 `Overlay` 锚定在选区旁边。`Ranges` 列出每段文本的 `Ref` 和其中选中的 UTF-16 偏移。HarmonyOS 和终端不报告选区。`cx.ClearTextSelection` 清除当前的文本选区，并取消正在进行的选择拖动。

在 iOS、iPadOS、Android 和 macOS 上，`SelectionActions` 把应用自己的菜单项（各有 `Name` 和 `Label`）加进系统的选择菜单：编辑菜单或 Android 工具栏里排在“复制”和“全选”之后，macOS 右键菜单里排在最后。`OnSelectionAction` 收到所选项的 `Name`，它作用于 `OnTextSelection` 最近报告的选区。`SelectionActionsFunc` 让菜单项随应用状态变化，测试里用 `nsgotest` 的 `App.SelectionAction` 选择一项。其他平台没有这样的菜单，请用别的方式提供同样的操作，例如选区旁的 `Overlay`。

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

`e.Modifiers` 是按下时按住的修饰键，可以让 Command 点按交给浏览器，普通点按留在应用里。指针停在链接上时，视图用 `LinkHint` 显示它指向哪里，`ui.TextView` 已经设好。右键点按链接或链接里的图片会打开菜单，含“打开链接”和“拷贝链接”：在 macOS、Windows、Linux、Android 和 iOS 上是系统菜单，iOS 上长按也会打开；在 Web 上是画在页面上的菜单。`LinkMenu` 拿到链接的 URL 和这两项，返回要显示的菜单，可以加上应用自己的项，返回 `nil` 则把点按交给平台。空白 URL 没有菜单。

- **公式和图表**：把 [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich)（同时启用两者用 `rich.Plugins()`，或按需单独导入 `nsgo-rich/formula` / `nsgo-rich/diagram` 以隔离链接体积）加入 `Plugins`，即可绘制 TeX 和 Mermaid。任何 `textview.Plugin` 都可以绘制一种代码语言。
- **流式内容**：`Options.Streaming` 显示分段到达的文档（比如聊天回复），不会闪现写了一半的 Markdown，`TextView` 也会对增长中的 `MarkdownFunc` 自动进行增量解析（缓存已定型的块、围栏代码块和管道表格）。如果在传给 `TextView` 之前需要先变换 `Document`，可使用 `textview.NewMarkdownStream(opts, extensions...)` 并在每个分片调用 `stream.Update(source)`。`FadeIn` 让新字符淡入。
- **Span、图片与剧透**：要求颜色或带 `data-*` 属性的 HTML `<span>` 和 `<font>` 元素会读作带颜色和 `Attributes` 的 `textview.Span`，`<img>` 元素也会在 `textview.Image.Attributes` 中保留 `data-*` 属性，应用可据此映射自己的标记；`textview.Spoiler` 把内容藏在 `PartSpoiler` 的遮挡条后，按下才显示，`TextView.SpoilerTooltip` 说明原因，隐藏剧透中的附件不可见也不接收按下。
- **代码块**：`CodeBlockMaxLines` 把每个代码块限制在该行数内，其余部分在固定高度内纵向滚动；高度在布局前由代码的行高和 `PartCodeBlockScroll` 的上下内边距算出，代码块尺寸因此不会变化；没有代码行高时不限制。
- **搜索**：`textview.Search` 在多个视图中查找并高亮文字：

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## 富文本编辑

`ui/richeditor.View` 以主题外观编辑富文本；`base/richeditor` 是无样式形式。在手机上，长按选择文字，系统编辑菜单提供复制、剪切和粘贴。复制和剪切同时写入选区的文本和 HTML，格式可以粘贴到其他应用，标记、提及和应用自己的节点则可以粘贴到另一个富文本编辑器。指向 `javascript:`、`vbscript:` 和 `data:` 地址的链接，从 HTML 和 Markdown 读入时只保留文字，也不会写出。

`richeditor.Toolbar` 里的按钮跟随编辑器：显示对应的标记或节点是否生效，命令用不了时禁用，按下后把键盘焦点还给编辑器。把 `ToolbarButton` 和 `ui.ToolbarGroup`、`ui.ToolbarSeparator` 以及自己的控件放进去即可。`View.BubbleMenu` 返回内容时会显示在选区旁边，同样的按钮放在里面会跟随所在的编辑器，不用设置 `Editor`：

```go
marks := ui.ToolbarGroup{Children: []core.Node{
	richeditor.ToolbarButton{Icon: lucide.Bold, Label: "粗体", Command: "toggleBold", Active: "bold"},
	richeditor.ToolbarButton{Icon: lucide.Italic, Label: "斜体", Command: "toggleItalic", Active: "italic"},
}}
return core.VStack(core.Style{Gap: 8},
	richeditor.Toolbar{Editor: session, Label: "格式", Children: []core.Node{marks}},
	richeditor.View{Editor: session, BubbleMenu: func() core.Node {
		if !selected.Get() {
			return nil
		}
		return richeditor.Toolbar{Label: "格式", Children: []core.Node{marks}}
	}},
)
```

`Run` 接受自己的 `Command`，`ActiveFunc` 接受自己的判断。工具栏和按钮的 `Style` 会合并到主题外观之上，`base/richeditor` 的 `ToolbarButton.Draw` 可以换成任意控件。气泡菜单默认在选区上方，可用 `BubbleMenuPlacement` 改变；`BubbleMenuOffset` 为 0 时离选区 4 点（`base/richeditor` 不留间距）。`Styles.BubbleMenu` 设置它的表面，`Styles.BubbleMenuEnding` 设置离开时 `Transition` 过渡到的样式，`Styles.TaskCheckbox` 设置任务的复选框（`Selected` 是勾选状态），`View.TaskCheckbox` 绘制框里的标记。

`Mention` 或 `Suggestion` 通过 `SuggestionStateOf` 告诉应用正在输入什么；应用显示列表，并在 `SuggestionOptions.OnKey` 里移动选中项，对自己处理的按键返回 true。没有匹配项时返回 false，回车就会另起一行。

`Session.CoordsAtPos(pos, side)` 给出光标在某个位置时的坐标，`PageCoordsAtPos` 给出窗口中的坐标：位置正好在自动换行处时，`side` 小于 0 表示上一行末尾，否则表示下一行开头。指针停在链接上会显示它指向哪里；应用有自己的链接卡片时，让 `View.LinkHint` 返回 nil 就不再显示。

在 `ui/richeditor.View` 上设置 `BlockHandle: richeditor.BlockHandle`，选区所在的块旁边就会在页边显示一个手柄。拖动它可以把这个块，或选区覆盖的所有块，移到指示线所在的位置，只占一步撤销；按 Escape，或在没有指示线的地方松开，文档保持不变。触摸屏的页边很窄，不便抓取，因此在 `cx.Env().Desktop()` 为 true 时设置。`Styles.BlockHandle`、`DragPreview`、`DragSource` 和 `DropCursor` 设置各部分的样式。应用使用自己的手柄时，在它的 `Responder` 里调用 session 的 `DragBlock`、`DragTo`、`EndDrag` 和 `CancelDrag`。

自定义文本控件可以用 `Ref.OpenEditMenu` 在聚焦的 `core.Input` 上打开系统编辑菜单，拖动选区手柄时用 `Ref.ShowTextLoupe` 和 `Ref.HideTextLoupe` 显示和隐藏系统的文本放大镜（iOS 17+ 的 `UITextLoupeSession`、Android 的 `Magnifier`），并用 `Input.OnTextCommand` 接收各 Tier 1 平台输入框的编辑命令（macOS 按键绑定与 `~/Library/KeyBindings`、iOS 硬件键盘 Emacs 快捷键、Linux GTK 4 `GtkText`/`GtkTextView` 动作信号、Windows 标准 Win32/RichEdit 输入框按键、Android 硬件键盘 `EditText` 按键，以及 Web 输入框按键与可取消的 `beforeinput` 删除命令；输入法合成期间不上报）。

## 代码编辑

`ui/editor.Editor` 以主题外观编辑代码（`base/editor.Editor` 为无样式形式），支持语法高亮、代码折叠、搜索、诊断和装饰。

`Snippet: true` 的补全项会按 LSP `insertTextFormat` 2 将 `InsertText` 作为代码片段插入，例如 `func ${1:name}(${2}) {\n\t$0\n}`：插入后选中第一个占位符，Tab 和 Shift+Tab 在占位符之间跳转；到达 `$0` 或光标移出片段后，Tab 恢复为缩进。`OnScroll` 与 `core.Scroll` 一样报告编辑器的滚动偏移、内容尺寸和视口，可用于在文字滚入边缘下方时显示分隔线或渐变遮罩。

Tab 和 Shift+Tab 默认用于缩进；若要用键盘离开编辑器，请先按 Ctrl+M（Apple 平台为 Ctrl+Shift+M），此后 Tab 和 Shift+Tab 会移动焦点，再次按下后恢复缩进。请按 [WCAG 2.1.2](https://www.w3.org/WAI/WCAG22/Understanding/no-keyboard-trap.html) 的要求在编辑器首次显示处告知用户这一按键，或在自定义菜单、按钮中执行 `editor.ToggleTabMovesFocus`。在 `ReadOnly` 编辑器中，Tab 和 Shift+Tab 始终移动焦点。

若要在不复制整份大文件的情况下自定义语法配色或字形样式（粗体、斜体、下划线），可设置 `LineSpans` 为每个已挂载行同步返回 `[]editor.StyledSpan`（该行文本中的字节偏移）。当 `LineSpans` 替换内置语法高亮但仍保留 `Language` 规则（注释、括号匹配和缩进）时，请同时设置 `NoHighlighting: true`。返回的样式片段会覆盖在内置高亮之上、位于 `Decorations` 与 `Diagnostics` 之下，`LineSpans` 内读取的 signal 变化时只会更新当前已挂载的行。
