---
title: Drag and drop
description: Drag values between views, and drag files out of the app.
group: Core concepts
order: 29
---

## Within the app

Set `DragValue` on a source and `OnDrop` on a destination in the same window. The value stays in Go and can be any non-nil value.

```go
core.View{Children: []core.Node{
	core.View{
		Class: "data-dragging:opacity-50", DragValue: "film-42",
		DragPreview: core.Text{Content: "Film"},
		Children: []core.Node{core.Text{Content: "Film"}},
	},
	core.View{
		Class: "data-drag-over:bg-emerald-200",
		CanDrop: func(v any) bool { _, ok := v.(string); return ok },
		OnDrop: func(e core.DragEvent) { addToPlaylist(e.Value.(string)) },
		Children: []core.Node{core.Text{Content: "Playlist"}},
	},
}}
```

`CanDrop` runs once per candidate per drag. The innermost accepting target receives `OnDragEnter` and `OnDragOver`, then `OnDragLeave` or `OnDrop`. Each event includes the view's `Size` and the pointer's local `Position`. The source label supplies the default preview. Hold near the edge of a scroll view or list to scroll it. The source uses its responder for pointer drags, so keep custom responders on a separate view. Escape cancels the drag, with or without a preview. A disabled view starts no drag and takes no drop, nor does a view inside it.

## Scoped drags

`base/dragdrop` connects a `Source` and a `Target` inside one `Area`:

```go
import "github.com/nsgo-dev/nsgo/base/dragdrop"

dragdrop.Area{Children: []core.Node{
	dragdrop.Source{
		View: core.View{
			Label: "Film", TestID: "poster",
			Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Poster"}},
		},
		Data: func() any { return filmID },
		Preview: func(any) core.Node { return core.Text{Content: "Film"} },
	},
	dragdrop.Target{
		View: core.View{
			TestID: "playlist",
			Style: core.Style{Width: core.Pt(160), Height: core.Pt(80)},
			Children: []core.Node{core.Text{Content: "Playlist"}},
		},
		Accept: func(value any) bool { _, ok := value.(string); return ok },
		OnDrop: func(e dragdrop.Event) { addToPlaylist(e.Data.(string)) },
	},
}}
```

- `Data` runs when the drag starts. Return a slice to drag several items; return nil to disable dragging.
- `Preview` follows the pointer; without one, the source's label shows.
- `Accept` decides what a target takes, and `OnDrop` handles it. `OnEnter` and `OnLeave` can highlight the target.
- `Activation: dragdrop.AfterLongPress` waits for a long press, so a swipe still scrolls.
- `OnEnd` reports whether the item was dropped.

Dragging is a shortcut: offer a menu item or button for the same action. Test it with `app.DragTo("id:poster", "id:playlist")` ([testing](testing.md)).

Files dropped from other apps arrive through `OnFileDrop`. `core.FileFromURL` opens the URL of a file as a `core.File`, and on desktops `core.DirectoryFromURL` that of a folder as a `core.Directory`, which reads as a picked one does.

On iOS and Android, where apps share the screen in split view, each file is a copy in the app's cache: it stays readable after the drop, and the app moves what it keeps and deletes the rest. What the other app does not let it read is left out.

## Files out of the app

`Desktop.DragFiles` lets a view drag files to Finder, Explorer, Files, mail or any app that takes files:

```go
core.View{
	Label: "Recording", OnPress: func(core.PressEvent) { open(rec) },
	Desktop: core.DesktopViewProps{
		DragFiles:      func() []string { return []string{rec.Path} },
		OnDragFilesEnd: func(op core.DragOperation) { status.Set(op.String()) },
	},
	Children: []core.Node{thumbnail(rec)},
}
```

- The other app copies the files; `DragFilesMove` lets it move them.
- `OnDragFilesEnd` reports `core.DragCopied`, `DragMoved`, `DragLinked` or `DragCancelled`.
- On iOS and Android the drag starts once the view is held, and the other app always copies.
- On Android, folders and files outside the app's own storage are left out.
- On the web, `DragFiles` returns URLs: absolute, `asset:` or the `blob:` URLs `OnFileDrop` gives. Only Chromium browsers on Windows and macOS save a file dropped outside the page, and only the first.

On macOS, Windows, Linux, iOS and Android the files need not be on the device yet: `Desktop.LoadDragFile` writes one when the other app asks for it.

```go
core.View{
	Desktop: core.DesktopViewProps{
		DragFiles:    func() []string { return []string{filepath.Join(cacheDir, doc.Name)} },
		LoadDragFile: func(ctx context.Context, path string) error { return download(ctx, doc, path) },
	},
}
```

It runs on its own goroutine, may outlive the view, and an error leaves the file out. On Linux, there is no portable X11/Wayland file-promise protocol (`XdndDirectSave0` is X11-only and single-file, and the file transfer portal takes pre-opened file descriptors), so `LoadDragFile` runs when a destination requests `text/uri-list`; file managers that preload URIs while hovering (such as GNOME Files) may call it before the drop.

Test it with `app.DragFilesOut("id:recording", core.DragCopied)`.

## Values across windows

On desktop platforms (Linux over X11/Wayland, macOS, and Windows over OLE), call `desktop.StartDrag` from your own pointer gesture once your drag threshold is crossed, and receive drops on views with `Desktop.OnValueDrop`:

```go
// Source view in window 1: start a drag session from your own gesture
core.View{
	TestID: "tab-1",
	OnMouseDown: func(e core.MouseButtonEvent) {
		if e.Button == core.MouseButtonLeft {
			startPress(tab, e.PagePosition)
		}
	},
	OnMouseMove: func(e core.MouseEvent) {
		if pastThreshold(e.PagePosition) {
			_, err := desktop.StartDrag(cx, desktop.DragOptions{
				Type:    "myapp.tab",
				Data:    []byte(tab.ID),
				Value:   tab,
				Actions: desktop.DragActionMove,
				Image:   tabPreviewImage(tab),
				Hotspot: core.Point{X: 16, Y: 12},
				OnEnd: func(res desktop.DragResult) {
					if res.Reason == desktop.DragEndNoTarget {
						tearOffWindow(tab)
					}
				},
			})
			handleErr(err)
		}
	},
	Children: []core.Node{core.Text{Content: tab.Title}},
}

// Target view in the same window or another window
core.View{
	TestID: "tabbar",
	Desktop: core.DesktopViewProps{
		DropValueTypes:   []string{"myapp.tab"},
		DropValueActions: core.DragActionMove,
		OnValueDragEnter: func(e core.ValueDropEvent) { showSlot(e.Value, e.Position) },
		OnValueDragMove:  func(e core.ValueDropEvent) { showSlot(e.Value, e.Position) },
		OnValueDragLeave: func(core.ValueDropEvent) { clearSlot() },
		OnValueDrop:      func(e core.ValueDropEvent) { moveTabHere(e.Value, e.Data, e.Position) },
	},
}
```

- `desktop.StartDrag` returns a `*desktop.DragSession` with `ID()` and `Cancel()`, and fails with `desktop.ErrDragUnsupported` on unsupported targets (mobile, web, simulated environments, and non-windowed scopes) or `desktop.ErrDragInvalid` when `Type` is empty. Phones and browsers let no app start a system drag from its own gesture, and an app has one window there: use `View.DragValue`. Check availability ahead of time with `desktop.CanStartDrag(cx)`.
- `DragOptions.OnEnd` belongs to the session, not the source view: it runs once even when a drop deletes the source view or closes its window. `DragResult` carries both `Operation` (`DragMoved`, `DragCopied`, `DragLinked`, or `DragCancelled`) and `Reason` (`DragEndCompleted`, `DragEndNoTarget`, `DragEndCancelled`, or `DragEndFailed`), distinguishing Escape/cancel from dropping where no target accepted. On Windows OLE, `DoDragDrop` runs a modal message loop on the UI thread (still dispatching window updates); an external target that rejects inside `Drop` with `DROPEFFECT_NONE` reports `DragEndNoTarget`, while Escape, secondary-button abort, capture loss, and `Cancel()` report `DragEndCancelled`.
- For in-process drags (both within the same window and across windows), `ValueDropEvent` carries `SessionID`, `Data` and typed `Value` synchronously on enter, move and drop. Cross-process drags deliver `Data` on drop with `SessionID == 0` and `Value == nil`. On Wayland, an initial enter may report `(0, 0)` coordinates before motion resolves the target slot.
- `Actions` defaults to `DragActionCopy`; pass a single flag such as `DragActionMove` when only one operation applies. `DropValueTypes` filters accepted types (empty accepts any), and `DropValueActions` restricts accepted actions (zero accepts any offered action and selects one).
- Compose with `base/dragdrop` when you want app-drawn in-window reordering and OS-level cross-window transfers: handle local reordering in your gesture and call `desktop.StartDrag` when the pointer leaves the local region or starts a cross-window drag.
- Test headlessly by triggering your app's gesture, then driving `app.ValueDrag()` (`MoveTo`, `MoveToPoint`, `Leave`, `DropOn`, `DropAt`, `DropOutside`, `Cancel`, `Fail`), or simulate a cross-process drop with `app.DropValue`.
