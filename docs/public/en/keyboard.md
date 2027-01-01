---
title: Keyboard and pointer
description: Keyboard shortcuts, shortcut recorders, polling keys, mouse buttons and pointer lock.
group: Platform features
order: 64
---

## Shortcuts

`cx.OnKey` binds a shortcut while its owner shows. Sequences of strokes work too:

```go
cx.OnKey("mod+k", func() { palette.Set(true) })
stop := cx.OnKeySequence([]string{"ctrl+k", "ctrl+c"}, commentLine)
```

- `mod` is Command on Apple platforms and Control elsewhere.
- An unknown or empty modifier invalidates the shortcut. `core.NormalizeShortcut` returns `""` for `ctrl+shfit+q`. A global shortcut takes one stroke, and `desktop.RegisterHotKey` reports `HotKeyUnsupported` for a malformed stroke or a sequence.
- A letter, digit or punctuation key is the one the keyboard layout types without modifiers. On a layout without Latin letters, such as Russian or Hebrew, a key also matches as on a US keyboard, so `mod+c` works at C's position. So do the digit keys where a layout types digits only with Shift, as French does.
- Ordinary shortcuts use the most recently bound eligible match. With `core.KeyOptions{FocusWithin: ref}`, a shortcut only takes part while the referenced view or a descendant has focus in its own surface. It wins over ordinary shortcuts even if they were bound later. `When`, menu, visibility and modal rules still apply, and `AllSurfaces` does not extend a focus-local binding to other windows.
- Write `+` for the plus key alone and `mod++` or `shift++` with modifiers. `Mod + +` is the same shortcut as `mod++`.
  A literal plus is not shorthand for the US layout's `shift+=`.
- `left`, `right`, `up` and `down` are the arrow keys, which `ArrowLeft`, `ArrowRight`, `ArrowUp` and `ArrowDown` name too, as on the web.
- `print`, `prtsc` and `printscreen` bind Print Screen (labelled `PrtSc` by `KeyLabel`), including as a desktop global shortcut via `desktop.RegisterHotKey`.
- `contextmenu` is the Menu key on Windows, Linux and the web. It and `shift+f10` open the [context menu](ui/menu.md#context-menus) of the focused view unless a shortcut or the view takes them, as `ctrl+enter` does from macOS 15.
- `insert` is a PC keyboard's Insert, on a Mac too. A Mac reports that keyboard's Print Screen as `f13`.
- `cx.OnKeyWith` takes options, such as a `Title` that lists the shortcut in iPad's keyboard menu.
- `cx.KeyLabel` writes a shortcut the platform's way, such as `⌘K` or `Ctrl+K`, localizing named word keys (such as Space, and Enter, Esc, Tab and Backspace outside Apple glyphs) through `desktop/locales`.
- `cx.Env().HardwareKeyboard()` reports (tracked) whether a physical keyboard is attached, so apps can show shortcut hints or keyboard-only UI on iPads, tablets and phones without guessing from the idiom: always true on desktops, following connect and disconnect on iOS, iPadOS, tvOS and Android, and true on the web where `navigator.keyboard` is available or after a non-virtual `keydown` has been seen. Set `core.Environment.HardwareKeyboard` in `nsgotest.Environment` to test both states.
- `core.NormalizeShortcut(key, apple)` compares spellings by resolving `mod` and normalizing aliases; pass `cx.Env().AppleKeys()` for the current keyboard.
- The application menu's edit items act on the focused field and are disabled when it has nothing for them to do, such as Undo with no edits. With no field focused, one with an `OnSelect` runs that, and Undo, Redo, Cut, Copy, Paste and Select All without one run your binding for their shortcut.

## Typing without a focused field

A chat's or a search's field can take what the user types while nothing has the focus, as after a click on an empty area:

```go
var composer core.Ref
cx.FocusOnTyping(&composer)

return core.Input{Ref: &composer, Value: draft.Get, OnChange: draft.Set}
```

- The first key takes the focus to the field and lands in it. On macOS, Windows and Linux an input method composes in the field from that key on. A browser runs an input method only in a field, so there the first key arrives as the letter on the key.
- Keys that type text count: not Space, which scrolls the page, nor a key held with a command modifier. A binding of `OnKey` comes first, and a focused button keeps its keys.
- It rests while its owner is hidden or under a modal, and while the field is hidden, disabled or read-only. Of several, the newest that does not rest takes the key.
- It works on macOS, Windows, Linux, the web and the terminal, and `nsgotest`'s `Key` follows it.

## Actions and keymaps

A shortcut can name the command it runs instead: an action, `namespace::Name` (`editor::Rename`). The app's keymap binds keys to actions, and code handles the action, not the key, so a user's keymap file rebinds it:

```go
keymap := cx.Keymap()
keymap.Bind("", "mod+k", core.Action{Name: "workspace::Search"})
keymap.Bind("Editor && !read_only", "mod+shift+r", core.Action{Name: "editor::Rename"})
cx.OnAction("editor::Rename", func(e core.ActionEvent) { rename() })

return core.View{KeyContext: "Editor", Children: []core.Node{editor}}
```

- `View.KeyContext` turns its names and `key=value` pairs (`"Editor mode=single_line"`) on while the focus is in the view. A binding's context is a predicate over one of them: a name, `key == value`, `key != value`, `!`, `&&`, `||` and parentheses; `""` binds at the root.
- The innermost context around the focus that binds a key decides what it runs, the newest binding there, then the root's. A context's key fires over a focused field too; a root key yields to the focused control, as `OnKey`'s does.
- `OnAction` handlers live with their owner and rest while it is hidden, as `OnKey`'s do; the newest of an action's handlers runs.
- `keymap.Load(file)` loads a user's YAML keymap over the app's bindings: the same key in the same context rebinds it, `null` unbinds it, and a file it refuses (`core.ErrKeymap`) changes nothing.

```yaml
- bindings:
    mod+p: workspace::Search
- context: Editor
  bindings:
    "mod+]": [editor::Indent, {levels: 1}]
    mod+shift+r: null
```

- `keymap.Keys("editor::Rename", "Editor")` lists the keys that run an action at the root or in the contexts given, innermost first, for `cx.KeyLabel` to show; `keymap.Empty()` reports a keymap with no bindings at all.

## Recording a shortcut

A `Focusable` view's `OnKeyDown` hears each key first; returning `true` keeps it from the app's bindings. `KeyEvent.Key` is what the layout types without modifiers, so C's position is `с` on a Russian keyboard; compare `KeyEvent.Code` (`KeyC`) for a position, as a game does. In a browser or a mini program, a key held with Option or AltGr has its US name. `KeyEvent.IsComposing` reports whether an input method is actively composing, and `KeyEvent.Shortcut()` writes the press as `OnKey` takes it:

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

Return promptly from `OnKeyDown`. Desktops and iOS/tvOS wait at most two seconds before letting the shortcut or the system take the key. Returning `true` later cannot undo that action.

A focused text input passes Tab and Shift+Tab (single-line inputs only) and F1–F24 to the `OnKeyDown` of the views around it, nearest first, before its own Tab moves the focus. It keeps every other key, and passes none while an input method composes.

## Keys and mouse buttons

Games poll keys instead: `core.KeyHeld(cx, "left")` and `core.KeysDown(cx)` read what is held on the window, in a frame loop:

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

- `core.KeyCodeHeld(cx, "KeyW")` reads a physical position, whatever the layout; `core.KeyCodeLabel` gives its label on the user's keyboard.
- `core.KeysDownIn(cx)`, `core.KeyHeldIn(cx, key)`, `core.KeyCodesDownIn(cx)` and `core.KeyCodeHeldIn(cx, code)` follow the scope's views as `OnKey` bindings do: while a modal covers them, such as a `base.Dialog` or `core.Modal` outside the scope, they report nothing. A key held when the modal opens reads as released, and keys pressed after it closes read normally. The window-wide forms keep reporting keys held under a modal.
- `View.OnMouseDown` and `OnMouseUp` report every mouse button on desktops and the web; `core.MouseButtonHeld` polls them.
- `View.OnAuxClick` hears a click of the right, middle, back, forward or another button, after `OnMouseUp`, unless a context menu takes it; call `AuxClickEvent.StopPropagation()` to keep enclosing listeners from hearing it.

## Pointer lock

For a game camera, call `ref.LockPointer()` from a press. The pointer hides and stays put, and `OnPointerDelta(dx, dy)` reports movement. Call the returned function to release it; Escape releases it too, calling `OnPointerUnlock`. `cx.Env().CanLockPointer()` says whether it is supported.
