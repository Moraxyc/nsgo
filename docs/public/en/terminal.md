---
title: Terminal
description: Run a program or show a remote session in a terminal.
group: Core concepts
order: 35
---

## A session

`base/terminal` runs a terminal session and shows it; `ui/terminal` adds `ui`'s look, a context menu and a touch key bar. The app creates the session and closes it.

```go
t, err := terminal.New(terminal.Options{CursorBlink: true})
if err != nil {
	return core.Text{Content: err.Error()}
}
cx.Cleanup(func() { t.Close() })
return terminal.View{
	Terminal: t, AutoFocus: true,
	MinimumContrast: 4.5, PaddingColor: terminal.PaddingExtend,
	Style: core.Style{FlexGrow: 1},
}
```

- Desktops run a local program; set `Command` to choose it.
- Phones and browsers connect to a remote program through `Options.Conn`, an `io.ReadWriteCloser` such as a WebSocket adapter.
- The browser build embeds libghostty-vt as WebAssembly, with nothing to install.
- On Linux, an app built without a beside or embedded library (a release repackaged by a distribution) loads the system `libghostty-vt.so.1` when one is installed; a library staged beside the executable or embedded always wins.
- `Options.OnOutput` receives a copy of each raw output chunk (for observing custom OSC sequences) outside the terminal's lock, `Options.OnDir` fires when the shell reports a changed working directory (OSC 7), and `Options.OnNotification` delivers desktop notifications requested via OSC 9 (with an empty title) or OSC 777 outside the terminal's lock.
- `Options.OnProgress` receives OSC 9;4 progress reports outside the terminal's lock: `ProgressSet`, `ProgressRemove`, `ProgressError`, `ProgressIndeterminate` or `ProgressPaused`, with `-1` when the program sends no percentage. `Options.OnProgramStatus` receives OSC 7501 program status reports (`ProgramStatus` with state, kind, optional progress, ID, app, title and decoded message), and the terminal answers OSC 7501 support queries whether or not it is set. `Options.OnReset` runs after a full reset (`ESC c`), after the progress removal and program status clear reports.
- `Terminal.Pid` returns the spawned PTY child's OS process ID (or `0` for `Options.Conn`, before launch, or on platforms without local PTYs).
- `Terminal.AltScreen`, `Terminal.Modes` (active screen, bracketed paste, cursor/keypad modes, mouse tracking, synchronized output, focus events, in-band resize mode 2048, modifyOtherKeys and Kitty keyboard flags), `Terminal.VT` (VT/ANSI snapshot of screen, scrollback and modes) and `Terminal.Reset` inspect and reset a live session without stopping its program.

## Look and grid size

- `Font`, `Theme` and `DarkTheme` set the font and colors. `GhosttyTheme` and `GhosttyThemes` resolve user Ghostty themes ahead of NSGo's embedded catalog, `BundledTheme` and `BundledThemes` read only the embedded catalog, and `ParseGhosttyTheme` parses theme files from app-owned directories.
- `Ref.Colors` returns the colors the view draws with: the theme's, with what programs changed (OSC 4, 10, 11 and 12), and all 256 of the palette. Use it for content of the app's own that should match the terminal, such as a header of `Terminal.CommandRows`. It is a signal, so that content follows a new theme or a program's change, as long as it comes after the `View` in the tree: what is mounted before the view finds none to follow. For a header above the terminal, put it second in a `core.ColumnReverse`.
- `MinimumContrast: 4.5` keeps text readable on any background.
- `Padding` and `PaddingColor` set the space around the grid.
- `Options.Cursor` and `CursorBlink` set the initial cursor; `Terminal.SetCursor` and `Terminal.SetCursorBlink` update them on a running terminal.
- `View.SmoothBlink` fades a blinking cursor out and in. `View.CursorPainter` draws the cursor in the view's place, such as an animated one: it gets the cursor's cell, style and colors as a `CursorPaint`, whose `DrawText` draws the character under it and `Blink` binds the blink, and returns how soon to draw again, 0 at rest.
- `Label` names the terminal's input for assistive technology, and `LabelFunc` binds a changing label (such as the live title from `Options.OnTitle` or directory from `Options.OnDir`) without remounting or losing focus.
- By default, a mounted `View` derives its columns and rows from its pixel size. Set `Cols` or `Rows` on `View`, or call `Ref.SetGridSize(cols, rows)`, to apply an explicit grid size to the view and its backing PTY; zero returns that axis to automatic sizing.

## Search and command marks

- `Search(text)` highlights ASCII case-insensitive literal matches, and `SearchWith(query, opts)` adds `SearchOptions` (`CaseSensitive`, `Regex`, `WholeWord`), returning any regex compile error without altering existing search state. `SearchNext` and `SearchPrevious` step through matches, `SearchStatus` reads progress and counts, and `EndSearch` clears them.
- When the shell emits OSC 133 shell integration markers, `Options.OnCommandMark` reports prompt start (`A`), input start (`B`), output start (`C`) and command end (`D`) as structured `CommandMark` events with command text and exit status when available.
- `Terminal.CommandMarks` lists the marks currently in the scrollback and screen; `Terminal.PreviousCommandMark` and `Terminal.NextCommandMark` (and the `PreviousCommandMark` / `NextCommandMark` actions in `Keybinds` or `Ref.Perform`) jump between command prompts in the scrollback.
- `CommandMark.ID` identifies a command's block in the marks and the callbacks alike. It stays the same while its prompt's row is on the screen or in the scrollback, through scrolling and reflow, and is never used again.
- `Terminal.CommandRows(id)` returns a snapshot of a block's prompt and command as they were drawn, for headers or lists of the app's own: rows of spans with their columns, soft wraps and style. Colors say their source (the default, a palette index or RGB), so they follow the theme you draw with. It reports false once the block is gone.
- A block's output ends at the next prompt's `CommandMark.Row`. The last block has none yet: it ends at `Ref.Viewport().EndRow`, which grows with a running command's output and does not count the blank rows of the screen below it.

## Keys and zoom

`Keybinds` changes shortcuts. By default `mod+=` and `mod+-` zoom and `mod+0` resets. Set `OptionAsMeta: true` on `View` to send Meta/ESC-prefixed keystrokes for Option-modified keys on macOS instead of typing composed or accented characters (the default when false).

While the terminal input has focus, its bindings win over ordinary app shortcuts, even if the app rebinds them later. For example, Control+D still reaches the shell on Linux. To keep a shortcut for the app, bind it in the app and list it in `PassKeys` on either the base or styled terminal. Entries are single strokes, use the same aliases as `OnKey`, and take precedence over `Keybinds`.

```go
cx.OnKey("ctrl+shift+p", openPalette)
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	PassKeys: []string{"ctrl+shift+p"},
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` and `Ref.Perform` run actions from the app's own controls. `Ref.SelectedText` gives the text that Copy would take, for an app's own action on a selection; `Ref.Selected` is a signal that says whether there is one. `Ref.ScrollToTop`, `Ref.ScrollToBottom`, `Ref.ScrollLines` and `Ref.ScrollPages` (plus the `ScrollToTop`, `ScrollToBottom`, `ScrollPageUp` and `ScrollPageDown` actions) scroll the viewport on the primary screen.

`Ref.Viewport` says what the view shows and where, for content of the app's own beside or over the rows: the first row (as `CommandMark.Row` counts), the offset past it, the grid, a cell's size, the padding, the view's size, the rows there are with the scrollback, the row the output ends at, and whether the alternate screen shows. It is a signal, so a style that reads it moves with the rows, as long as it comes after the `View` in the tree: what is mounted before the view finds none to follow. For content above the terminal, put it second in a `core.ColumnReverse`. `View.OnViewportChange` hears the changes too:

```go
marker := core.View{StyleFunc: func() core.Style {
	vp := ref.Viewport()
	top := vp.Padding.Y + core.Points(mark.Row-vp.Row)*vp.Cell.Height - vp.Offset
	return core.Style{Position: core.Absolute, Top: core.Pt(top), Width: core.Pt(4), Height: core.Pt(vp.Cell.Height)}
}}
```

To encode or send named keystrokes programmatically (such as `"ctrl+shift+left"`, `"alt+b"` or `"enter"`), call `terminal.EncodeKey(name, modes)` with explicit `KeyModes` (or `term.Modes().KeyModes()`), or `term.EncodeKey(name)` and `term.SendKey(name)` to use a running terminal's live modes.

## Mouse and menus

- Programs that ask for the mouse get clicks and drags; Shift bypasses capture for selection and secondary-click actions unless the program asks for it. `MouseShiftCapture` changes that, as Ghostty's `mouse-shift-capture`: `MouseShiftCaptureOn` gives programs Shift unless they decline it, and `MouseShiftCaptureNever` and `MouseShiftCaptureAlways` ignore what they ask. `MouseReporting` returning false disables mouse capture reactively, and `MouseReportingBypass` customizes which button events yield to the view and enclosing menus while capture is active.
- Touchpads, touch screens and the scroll bar move the scrollback by pixels, and it may rest between two rows; a mouse wheel steps whole lines, `MouseScrollMultiplier.Discrete` of them a notch.
- `ReadOnly: true` shows the program's output without sending it keys, pastes, the mouse or the focus; selecting, copying, searching and scrolling still work.
- Right-click opens Copy, Paste, Select All and Clear. `RightClickAction` changes it.
- `CopyOnSelect` copies finished selections automatically: `terminal.CopyOnSelectPrimary` writes to the Linux primary selection (where `cx.Env().PrimarySelection()` is true) without touching the regular clipboard, and `terminal.CopyOnSelectClipboard` writes to the system clipboard on all platforms.
- On Linux, `MiddleClickAction: terminal.MiddleClickPasteFromSelection` pastes the primary selection on a middle click whenever `cx.Env().PrimarySelection()` is true (check `cx.Env().PrimaryPaste()` if you want to honor the desktop's `gtk-enable-primary-paste` preference), and the `PasteFromSelection` action or `Ref.PasteFromSelection` pastes it explicitly, for example with `Keybinds: []terminal.Keybind{{Key: "shift+insert", Action: terminal.PasteFromSelection}}`. Programs can also read and write it through OSC 52 and Kitty `loc=primary` when `AllowClipboardRead`/`AllowClipboardWrite` allow it.
- Programs can show images with the Kitty protocol, Sixel and iTerm2's inline images; `Options.ImageLimit` caps their memory, and a negative one refuses them. On Windows, images a program names by path are read only from drives with a letter. A Sixel or iTerm2 picture belongs to the cells it covers: text written over it replaces it, and copied text leaves it out.

## Links and the clipboard

- Command-click (Control-click on Windows and Linux) activates OSC 8 hyperlinks, detected URLs and existing local paths, opening URLs accepted by `core.CheckLinkURL` (`http`, `https`, `mailto`, `tel`, the app's `nsgo.yaml` `url_schemes`, and `View.LinkSchemes`) with `Scope.OpenURL` and local paths with `Scope.OpenFile` by default. Set `OnOpenLink` on `View` to intercept activation with a `Link` (`URL`, resolved absolute `Path`, and 1-based `Line` and `Column` from a trailing `:line[:col]` suffix when present); return true to handle or suppress the link, or false to fall back to the default. Set `NoLinkHighlight: true` on `View` to turn off the hover underline without disabling modifier-click activation. On touch screens a tap opens hyperlinks and URLs the same way, also with `ReadOnly`; elsewhere, and on local paths found in the text, a tap focuses the terminal. On Windows, only files on drives with a letter are links, not those on network shares (`\\host\share`) or in WSL, also when a link in the path leads there.
- Programs cannot read or write the clipboard unless `AllowClipboardRead` and `AllowClipboardWrite` allow it.
