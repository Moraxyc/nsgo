---
title: Platform services
description: Alerts, the clipboard, links and files, menus, the app's lifecycle, the battery, orientation and gestures.
group: Platform features
order: 62
---

## Alerts and the clipboard

`cx.ShowAlert` shows the system's alert or action sheet, and answers with the index of the action pressed (or `-1` when dismissed). An alert with no `Actions` shows one localized dismissal button in the app's language and answers `-1`:

```go
cx.ShowAlert(core.AlertConfig{
	Title:   "Delete the file?",
	Message: "This cannot be undone.",
	Actions: []core.AlertAction{
		{Label: "Cancel", Role: core.AlertCancel},
		{Label: "Delete", Role: core.AlertDestructive},
	},
}, func(index int) {
	if index == 1 {
		remove()
	}
})
```

`Input` adds a text field to an alert, never an action sheet: it shows on macOS, iOS, tvOS, watchOS, Android, Windows, Linux, the web, the terminal and mini programs, and elsewhere (HarmonyOS) the alert shows without it. Before `done` runs, `Input.Value` holds the text the user left there, or the text it started with where no field showed. `SelectAll` selects the starting text where supported, and `Required` disables every action but the cancel ones while the field is empty (re-prompting on mini programs). Set `Secure` to ask for a password: the field shows bullets, its text cannot be copied or cut, and screen readers do not read it. Mini programs (whose modals have no password masking, and whose alerts of more than two actions open an action sheet) and an Android runtime that cannot hide the text show the alert without the field. A test types into it with `App.AnswerInput`:

```go
name := &core.AlertInput{Value: "Trip", SelectAll: true, Required: true}
cx.ShowAlert(core.AlertConfig{
	Title:   "Rename",
	Input:   name,
	Actions: []core.AlertAction{{Label: "Cancel", Role: core.AlertCancel}, {Label: "Rename"}},
}, func(index int) {
	if index == 1 {
		rename(name.Value)
	}
})
```

Read and write the clipboard; reads answer asynchronously:

```go
cx.ReadClipboard(func(text string) { pasted.Set(text) })
cx.SetClipboard("Hello")
```

- A secret, such as a password or a token, takes `ClipboardOptions`: `Sensitive` keeps it out of clipboard history, clipboard managers and other devices where the platform can say so, and `Expire` empties the clipboard after that long if it still holds the text:

```go
cx.SetClipboard(token, core.ClipboardOptions{Sensitive: true, Expire: time.Minute})
```

  iOS expires it itself, even once the app is suspended; elsewhere the engine empties it while the app runs, whichever of the app's windows copied it. Android lets an app check the clipboard only while it has the input focus, so an expiry that falls while the app is in the background empties it when the app returns to the foreground. Copying again, the same text included, cancels the earlier expiry. The web has no mark and expires it only where the page may already read the clipboard; HarmonyOS and mini programs do neither yet. A test reads the mark in `App.ClipboardSensitive` and sees the clipboard empty once `Advance` passes the expiry.
- `ClipboardOptions.HTML` puts the same content with its formatting beside the text, so a rich text editor pastes the one and a plain field the other. Mini programs and the terminal take the text alone:

```go
cx.SetClipboard("Hello", core.ClipboardOptions{HTML: "<b>Hello</b>"})
```

- `ClipboardOptions.Done` hears what became of a write: `ClipboardWritten` or `ClipboardFailed` where the system says (macOS, Windows, Android, the web, HarmonyOS, mini programs and mini games), `ClipboardFailed` on tvOS and watchOS, which have no clipboard, `ClipboardRequested` at once where it does not (iOS, Linux and the terminal). In tests it is `ClipboardWritten`:

```go
cx.SetClipboard(link, core.ClipboardOptions{Done: func(w core.ClipboardWrite) { copied.Set(w != core.ClipboardFailed) }})
```

- `SetClipboardImage` and `ReadClipboardImage` handle images.
- On desktops, `WriteClipboardFiles` copies files as a file manager does:

```go
cx.WriteClipboardFiles([]string{exported}, func(err error) {
	if err != nil {
		status.Set(err.Error())
	}
})
```

- On macOS and Windows, `ReadClipboardItems` and `WriteClipboardItems` save and restore every format on the clipboard; `ClipboardChangeCount` detects a new copy.
- On Linux, `SetPrimarySelection` and `ReadPrimarySelection` read and write the X11/Wayland primary selection's text without touching the regular clipboard. Check `cx.Env().PrimarySelection()` before using it; on other platforms it is false, writes are no-ops and reads answer `""`. `cx.Env().PrimaryPaste()` reports the desktop's middle-click primary-paste preference (GtkSettings' `gtk-enable-primary-paste`, which GNOME turns off by default and NSGo follows live). In headless tests, opt in with `nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop, PrimarySelection: true, PrimaryPaste: true})` and inspect `App.PrimarySelection`.

## Opening links and files

`cx.OpenURL` opens a link in the browser or the app for it. `core.CheckURL` says whether `OpenURL` accepts a URL chosen by the app's code, and `core.CheckLinkURL` filters links from untrusted content to `http`, `https`, `mailto`, `tel`, the app's `nsgo.yaml` `url_schemes`, and any extra schemes you pass:

```go
if err := core.CheckLinkURL(url); err == nil {
	cx.OpenURL(url, func(opened bool) {
		if !opened {
			status.Set("No app opens that link.")
		}
	})
}
```

- An address of the app's own `app_links` opens in the browser, so `OnOpenLinks` can pass on a page the app does not have.
- `cx.OpenFile` opens a file in its default app.
- `cx.Share` shows the share sheet for files or text:

```go
cx.Share(core.ShareOptions{
	Files: []core.SharedFile{{Path: path, Name: "Notes.txt"}},
	Text:  "A note from NSGo",
}, func(shown bool, err error) {})
```

- `mobile.OnShared` receives what other apps share to yours, including `SharedItem.Subject` alongside shared text when provided ([incoming shares](building/integration.md#incoming-shares-on-ios)).
- On desktops, `desktop.RevealFile` shows a file in Finder or Explorer, and `desktop.TrashFile` moves it to the Trash.
- `desktop.QuickLook` previews files on macOS, Windows and GNOME:

```go
if desktop.CanQuickLook(cx) {
	desktop.QuickLook(cx, []string{reportPath, sourcePath}, 0)
}
```

- `desktop.LookUp` shows macOS's dictionary for selected text:

```go
var area core.Ref
var selected core.TextSelection
core.View{Ref: &area, Selectable: true, OnTextSelection: func(s core.TextSelection) { selected = s }, Children: subtitles}
// From a menu item or a shortcut:
if desktop.CanLookUp(cx) {
	desktop.LookUp(cx, selected.Text, &area, selected.Bounds)
}
```

## Native menu icons

`desktop.MenuItem.Icon` shows an icon in application, Dock, tray and popup menus, and in the menus phones open from a view, such as `base.MenuButton`'s, on iOS, tvOS and Android 10 and later. A one-color SVG follows the menu's text color. `desktop.MenuItem.Symbol` names an SF Symbol on macOS and iOS (falling back to `Icon` if the symbol name is unavailable or on other targets).

```go
desktop.SetApplicationMenu(cx, []desktop.MenuItem{{
	Label: "File",
	Items: []desktop.MenuItem{
		{Label: "Open Folder…", Symbol: "folder", Icon: desktop.MenuIcon{SVG: lucide.Folder()}, OnSelect: openFolder},
		{Label: "Export", Icon: desktop.MenuIcon{Data: exportPNG, Template: true}, OnSelect: exportFile},
	},
}})
```

Package `desktop/locales` provides localized titles for standard menus (`File`, `Edit`, `View`, `Window`, `Help`, `Services`, `Speech`) in the app's language.

On Windows and Linux each window shows only the menu set in it, but a shortcut its own menu lacks runs the item of the app's menu, set in `nsgo.Run`'s scope. Items such as Close act on the window in front.

## Lifecycle and the device

- `cx.Env().Lifecycle()` says whether the app is active, inactive or in the background.
- `desktop.SystemWakes(cx)` returns a reactive count of system wakes from sleep on macOS, Windows and Linux (for both standalone apps and embedded views), starting at `0` and advancing even when the window stays active so apps can verify expired connections without reacting to focus changes; other platforms keep it at `0`. In headless tests, `nsgotest.App.SimulateSystemWake` simulates a wake independently of lifecycle.
- `cx.OnQuit` saves work as the app quits, with 200 ms to finish:

```go
cx.OnQuit(func(ctx context.Context) { saveDraft(ctx) })
```

- `desktop.OnQuitRequest` can cancel or delay a quit, such as to ask about unsaved changes. `Forced()` is true at logout, when Linux ends the app with SIGTERM and when a Windows setup or uninstaller closes the app, when it cannot wait. `Restart()` is true when the app restarts afterwards, as `desktop.RequestRestart` and an update do.
- `cx.OnKey` binds a keyboard shortcut; `core.KeyOptions` sets where it works.
- `cx.OnOpenFiles` receives documents opened with the app.
- `desktop.FrontmostApp` says which app is in front, for desktop pets and time trackers.
- `cx.Env().DeviceName()` and `DeviceModel()` identify the device.
- `cx.Env().DisplayServer()` reports `"x11"` or `"wayland"` from GDK's display on Linux, and is empty elsewhere.
- `core.NativeRuntime()` reports the UI font, generic font matches, fontconfig and HarfBuzz versions, and image decoders such as glycin's formats or why it is off, for an app's diagnostics. Windows reports the WIC decoders installed, macOS and iOS the formats ImageIO reads and Android those `ImageDecoder` reads, and none of them reports fonts; other targets report nothing yet.
- `cx.Env().HardwareConcurrency()` and `DeviceMemoryGB()` report logical CPU cores and approximate RAM in GiB (from `navigator` on the web, 0 when absent, and native equivalents elsewhere).
- `cx.Env().ThermalState()` and `LowPowerMode()` help an app ease its work.
- `cx.OnMemoryPressure` runs on the engine goroutine when the system warns that memory is short (`core.MemoryPressureWarning` or `core.MemoryPressureCritical`), until the scope ends. After all handlers return, NSGo drops its own rebuildable caches (unkept image caches and idle decoded sounds) and returns unused heap memory with `runtime/debug.FreeOSMemory`:

```go
cx.OnMemoryPressure(func(level core.MemoryPressure) {
	if level == core.MemoryPressureCritical {
		dropAllCaches()
	} else {
		trimOptionalCaches()
	}
})
```

In headless tests, `nsgotest.App.SimulateMemoryPressure` drives either level.

## Battery

`cx.Env().Battery()` gives the charge from 0 to 1 and whether it is charging; `cx.OnBatteryChange` hears changes.

```go
battery := cx.Env().Battery()
if battery.State == core.BatteryUnplugged && battery.Level >= 0 && battery.Level <= 0.2 {
	// Offer to wait for a charger.
}
cx.OnBatteryChange(func(b core.Battery) { log.Printf("battery %v %v", b.Level, b.State) })
```

## Keeping the display awake

`cx.KeepAwake("Playing video", core.KeepAwakeOptions{Display: true})` keeps the screen on until you call the release function it returns, or the scope ends. On the web, a page in an iframe gets the lock only when its embedder delegates the feature with `allow="screen-wake-lock"`; elsewhere the hold does nothing.

## Interface orientation

`cx.Env().InterfaceOrientation()` returns the surface's current interface orientation — `core.OrientationPortrait`, `core.OrientationPortraitUpsideDown`, `core.OrientationLandscapeLeft` or `core.OrientationLandscapeRight`, or `0` where there is none (as on desktops) — and updates on rotation alongside `Window` and `SafeArea`. Names follow UIKit's `UIInterfaceOrientation`: `OrientationLandscapeLeft` puts the device's natural bottom (home edge) on the left and its natural top (camera/notch) on the right; `OrientationLandscapeRight` puts the natural bottom on the right and natural top on the left.

`cx.RequestOrientation(core.OrientationLandscape)` asks for landscape, such as for a full-screen player, until its scope ends. In a browser, enter full screen first with `desktop.ToggleFullScreen(cx)` from a press; `cx.OnOrientationError` reports browser refusals (`core.ErrOrientationNotAllowed`) and unsupported browsers (`core.ErrOrientationUnsupported`).

## System edge gestures

A game with controls at the screen's edge can ask the system to defer its edge gestures while they are active:

```go
release := mobile.DeferSystemGestures(cx, mobile.SystemGestureOptions{
	IOSEdges: mobile.GestureEdgeBottom,
	AndroidRects: []core.Bounds{{
		Origin: core.Point{Y: 120},
		Size:   core.Size{Width: 24, Height: 96},
	}},
})
```

## Overlays on Android

`mobile.OpenOverlay` shows a view over other apps on Android, such as a floating score. It needs `SYSTEM_ALERT_WINDOW` in `android.permissions`, granted in the system settings:

```go
mobile.RequestOverlayPermission(cx, func(p core.OverlayPermission) {
	if p == mobile.OverlayGranted {
		mobile.OpenOverlay(cx, mobile.OverlayOptions{Width: 200, Height: 80}, Score)
	}
})
```

## Age signals

`core.RequestAgeRange` asks the platform for the device account's age range and verification or supervision status without collecting a birth date:

```go
if cx.Env().CanRequestAgeRange() {
	core.RequestAgeRange(cx, []int{13, 16}, func(r core.AgeRange, err error) {
		if err != nil || r.Declined {
			return
		}
		if r.Lower >= 16 && r.Supervision == core.AgeSupervisionNone {
			enableChat()
		}
	})
}
```

- On iOS 26+, opt in with `ios.declared_age_range: true` in `nsgo.yaml`, which bundles the Declared Age Range helper framework and claims `com.apple.developer.declared-age-range`. Pass 1 to 3 strictly increasing age gates; a user who refuses to share returns `r.Declined == true`. Earlier iOS versions and apps without the setting report `errors.ErrUnsupported`.
- On Android, add `com.google.android.play:age-signals` (and keep `com.google.android.play.agesignals.**` and `com.google.android.gms.tasks.**` if shrinking) so the runtime's reflection hook reaches Google Play Age Signals, returning `Lower`, `Upper` (0 for open), `Declared`, `Supervision` and `InstallID`. Without the dependency it reports `errors.ErrUnsupported`.
- Other platforms report `errors.ErrUnsupported`. In headless tests, set `nsgotest.Environment(core.Environment{AgeRange: true})` and `App.AgeRangeAnswer`.

## Spotlight indexing and app shortcuts

Index app objects (servers, projects, documents) with system search using `core.IndexItems`, `core.RemoveIndexedItems` and `core.RemoveAllIndexedItems`, gated by `cx.Env().CanIndexItems()`:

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

Opening an indexed item from Spotlight on macOS or iOS delivers its `Link` through `cx.OnOpenLinks` (and updates `mobile.OpenedURL` on iOS). Targets without system search indexing report `Env.CanIndexItems()` false and return `core.ErrSearchIndexUnavailable` (wrapping `errors.ErrUnsupported`). Android is one of them: its AppSearch can store an app's items, but the system does not promise to show them in any search screen or to open them.

Declare static home-screen and desktop launcher shortcuts in `nsgo.yaml` under `shortcuts:` (`id`, `title`, `subtitle`, `icon`, `link`) — emitted into iOS `UIApplicationShortcutItems`, Android `res/xml/shortcuts.xml`, macOS Dock menus, Windows Jump Lists, and Linux `.desktop` `Actions=` — and update dynamic shortcuts at runtime with `core.SetShortcuts` where `cx.Env().CanSetShortcuts()` is true (iOS home-screen quick actions, Android `ShortcutManager`, macOS Dock menus, Windows Jump Lists, and Linux Unity launcher quicklists when an app ID and session D-Bus are present):

```go
if cx.Env().CanSetShortcuts() {
	_ = core.SetShortcuts(core.Shortcut{
		ID:       "new-note",
		Title:    "New Note",
		Subtitle: "Start a blank note",
		Icon:     "square.and.pencil",
		Link:     "myapp://notes/new",
	})
}
```

Calling `core.SetShortcuts()` with no arguments clears dynamic shortcuts while keeping static `nsgo.yaml` shortcuts (and coexisting with `desktop.SetDockMenu` and `desktop.AddRecentFile` on desktops). Opening any static or dynamic shortcut delivers its `Link` through `cx.OnOpenLinks`. Unsupported targets (web, tvOS, watchOS, HarmonyOS, mini programs, TUI, embedded views, and Linux sessions without an app ID or session D-Bus) report `Env.CanSetShortcuts()` false and return `core.ErrShortcutsUnavailable`. In headless tests, pass `nsgotest.SearchIndex()` and `nsgotest.AppShortcuts(static...)` and drive launches with `app.OpenIndexedItem` and `app.OpenShortcut`.

## Siri and the Shortcuts app

Declare what Siri, the Shortcuts app, Spotlight and the Action button can ask of the app in `nsgo.yaml` under `intents:`, on iOS 16 and later:

```yaml
url_schemes: [myapp]
intents:
  - id: add
    title: Add a note
    icon: square.and.pencil
    phrases: ["Add a note in {app}"]
    parameters:
      - {name: text, title: What should it say?}
    link: myapp://notes/new?text={text}
  - id: count
    title: Count my notes
    phrases: ["How many notes are in {app}"]
```

An intent with a `link` opens the app and delivers the link through `cx.OnOpenLinks`, with each `{name}` replaced by that parameter's text, percent-encoded. The link uses one of the app's `url_schemes`. An intent without one is answered in the background: register `widget.OnIntent` in `main`, before `nsgo.Run`, as the system may start the app for it without its views:

```go
widget.OnIntent(func(ctx context.Context, in widget.Intent) (string, error) {
	n, err := countNotes(ctx)
	return fmt.Sprintf("You have %d notes.", n), err
})
```

The system shows and says the text, and hands it to the shortcut's next action. It gives up after about half a minute, so `ctx` ends before that.

- An intent with `phrases` works without a shortcut the user makes, at most ten of them. Each phrase names the app once, as `{app}`, and Siri asks for the parameters.
- `title`, `description`, `phrases` and the parameters' `title` are text or keys of the app's [catalogs](localization.md). A phrase's message takes the argument `{app}`.
- Keep an intent's `id` and its parameters' names once it is published: shortcuts that users made refer to them.
- An intent runs without asking the user first, on a locked device too. Set `unlocked: true` for one whose answer is not for everyone, and leave out what the user should confirm in the app.
