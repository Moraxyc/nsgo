---
title: 键盘与指针
description: 键盘快捷键、快捷键录制、轮询按键、鼠标按键和指针锁定。
group: 平台功能
order: 64
---

## 快捷键

`cx.OnKey` 在所属内容显示时绑定快捷键。多键序列也可以：

```go
cx.OnKey("mod+k", func() { palette.Set(true) })
stop := cx.OnKeySequence([]string{"ctrl+k", "ctrl+c"}, commentLine)
```

- `mod` 在 Apple 平台上是 Command，其他平台是 Control。
- `contextmenu` 是 Windows、Linux 和网页上的菜单键。没有快捷键或视图使用它和 `shift+f10` 时，它们打开有焦点的视图的[右键菜单](ui/menu.md#右键菜单)；macOS 15 及以上对应的是 `ctrl+enter`。
- `cx.OnKeyWith` 接受选项，比如 `Title` 会把快捷键列入 iPad 的键盘菜单。
- `cx.KeyLabel` 按平台的方式写出快捷键，比如 `⌘K` 或 `Ctrl+K`。
- 应用菜单中的编辑项作用于聚焦的文本框，没有可做的事时会禁用，例如没有编辑过时的撤销。没有聚焦文本框时，带 `OnSelect` 的项运行它；不带的撤销、重做、剪切、复制、粘贴和全选运行你为其快捷键绑定的操作。

## 动作与按键映射

快捷键也可以只说出它要执行的命令：动作，写作 `namespace::Name`（`editor::Rename`）。应用的按键映射把按键绑定到动作，代码处理的是动作而不是按键，所以用户的按键映射文件能重新绑定它：

```go
keymap := cx.Keymap()
keymap.Bind("", "mod+k", core.Action{Name: "workspace::Search"})
keymap.Bind("Editor && !read_only", "mod+shift+r", core.Action{Name: "editor::Rename"})
cx.OnAction("editor::Rename", func(e core.ActionEvent) { rename() })

return core.View{KeyContext: "Editor", Children: []core.Node{editor}}
```

- 焦点在视图里时，`View.KeyContext` 打开它的名字和 `key=value`（`"Editor mode=single_line"`）。绑定的上下文是针对其中一个的条件：名字、`key == value`、`key != value`、`!`、`&&`、`||` 和括号；`""` 绑定在根上。
- 焦点外层最内的、绑定了该按键的上下文决定它执行什么（其中最新的绑定），其次是根上的绑定。上下文里的按键在聚焦的文本框里也会触发；根上的按键像 `OnKey` 一样让给聚焦的控件。
- `OnAction` 处理函数随所属作用域存在，隐藏时暂停，和 `OnKey` 一样；同一动作有多个处理函数时执行最新的。
- `keymap.Load(file)` 把用户的 YAML 按键映射加载到应用的绑定之上：同一上下文里的同一按键会被重新绑定，`null` 解除绑定；被拒绝的文件（`core.ErrKeymap`）不改变任何绑定。

```yaml
- bindings:
    mod+p: workspace::Search
- context: Editor
  bindings:
    "mod+]": [editor::Indent, {levels: 1}]
    mod+shift+r: null
```

- `keymap.Keys("editor::Rename", "Editor")` 按从内到外给出的上下文（不给则在根上）列出执行该动作的按键，供 `cx.KeyLabel` 显示；`keymap.Empty()` 表示映射里没有任何绑定。

## 录制快捷键

`Focusable` 视图的 `OnKeyDown` 最先收到每个按键；返回 `true` 就不会交给应用的快捷键。`KeyEvent.Shortcut()` 按 `OnKey` 接受的格式写出按键：

```go
core.View{
	Focusable: func() bool { return true },
	OnKeyDown: func(e core.KeyEvent) bool {
		if s := e.Shortcut(); s != "" {
			shortcut.Set(s)
		}
		return true
	},
	OnKeyUp: func(core.KeyEvent) { recording.Set(false) },
	Children: []core.Node{core.Text{ContentFunc: shortcut.Get}},
}
```

获得焦点的文本输入框会把 Tab 和 Shift+Tab（仅单行输入框）以及 F1–F24 交给外层视图的 `OnKeyDown`，由近及远，先于它自己的 Tab 移动焦点。其他按键仍归输入框，输入法组字期间不传递任何按键。

## 按键与鼠标按键

游戏改为轮询按键：在帧循环中用 `core.KeyHeld(cx, "left")` 和 `core.KeysDown(cx)` 读取按住的键：

```go
var loop func(time.Time)
loop = func(time.Time) {
	if core.KeyHeld(cx, "left") {
		x.Update(func(x float32) float32 { return x - 4 })
	}
	if core.KeyHeld(cx, "right") {
		x.Update(func(x float32) float32 { return x + 4 })
	}
	cx.RequestAnimationFrame(loop)
}
cx.RequestAnimationFrame(loop)
```

- `core.KeyCodeHeld(cx, "KeyW")` 读取物理位置，与键盘布局无关；`core.KeyCodeLabel` 给出它在用户键盘上的标签。
- `View.OnMouseDown` 和 `OnMouseUp` 在桌面和 Web 上报告每个鼠标按键；`core.MouseButtonHeld` 轮询它们。
- `View.OnAuxClick` 在 `OnMouseUp` 之后收到右键、中键、后退、前进或其他按键的单击，除非上下文菜单接管；调用 `AuxClickEvent.StopPropagation()` 可阻止外层监听器继续收到该事件。

## 指针锁定

做游戏视角时，在按下时调用 `ref.LockPointer()`。指针会隐藏并停住，`OnPointerDelta(dx, dy)` 报告移动。调用返回的函数释放锁定；按 Esc 也会释放并调用 `OnPointerUnlock`。`cx.Env().CanLockPointer()` 说明是否支持。
