---
title: Fenster und Panels
description: Desktop-Fenster, Panels und Tray-Icons öffnen und platzieren, globale Kürzel binden und Bildschirme lesen.
group: Plattformfunktionen
order: 63
---

## Eine App aus Fenstern

`nsgo.Run(Root)` zeigt ein Fenster. Um selbst Fenster, Panels und Tray-Icons zu öffnen, übergib stattdessen eine Funktion der App. Sie läuft einmal, und was sie öffnet, teilt ihre Signale:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` öffnet das Hauptfenster verborgen, für eine Tray-App; `app.MainWindow().Show()` zeigt es. Das funktioniert auf macOS, Windows und Linux.

## Größe und Platzierung

- `desktop.SetWindowConstraints` begrenzt die Größe und schaltet Größenänderung, Minimieren oder Maximieren ab.
- `desktop.SetWindowFrame` verschiebt ein Fenster und ändert seine Größe; `desktop.Frame` liest sie. Wayland platziert Fenster selbst, prüfe also `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` maximiert; `nsgo.WindowMaximized()` öffnet das Hauptfenster so.
- `desktop.SetWindowLevel` lässt ein Fenster über anderen schweben, mit `WindowLevelScreenSaver` auch über geöffneten Menüs anderer Apps, wie es ein Screenshot-Overlay braucht; `desktop.SetWindowWorkspaces` hält es auf jedem Arbeitsbereich, etwa für einen Timer.
- `WindowOptions.Parent` erzeugt ein Kindfenster, das mit seinem Elternfenster schließt.

Um das Hauptfenster dort wieder zu öffnen, wo der Nutzer es verlassen hat, sichere seinen Rahmen und stelle ihn wieder her, bevor das Fenster erscheint:

```go
func App(app *core.Scope) {
	frame := core.NewPersisted(app, "window.frame", core.WindowFrame{}, core.PersistOptions{})
	desktop.SetMainWindowFrame(app, core.Untracked(app, frame.Get))
	nsgo.SetMainView(app, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			if f := desktop.Frame(cx); f.Width > 0 {
				_ = frame.Set(f)
			}
		})
		return Root(cx)
	})
}
```

Halte Handler für Größenänderungen schnell: Eine Größenänderung wartet bis zu 16 ms auf dein Layout.

## Titelleisten

Die Standard-Titelleiste übernimmt die Farbe am oberen Rand deines Inhalts und fügt sich so ein. `desktop.TitleBarSystem` behält die undurchsichtige Leiste des Systems.

`desktop.TitleBarHidden` entfernt die Titelleiste, wie es ein Spiel oder eine immersive App will; die Fensterknöpfe bleiben. Markiere deine eigene Leiste mit `Desktop.WindowDrag`, damit sich das Fenster weiter bewegen lässt:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` liest die Höhe der Leiste und wo die Fensterknöpfe sitzen. Ohne Menüleiste öffnet Alt oder F10 unter Windows und Linux das App-Menü.

## Transparente Fenster

`desktop.WindowOptions{Transparent: true}` (oder `nsgo.WindowTransparent()`) zeichnet keinen Hintergrund, sodass der Desktop überall durchscheint, wo die App nichts zeichnet, etwa für ein Desktop-Haustier. `NoShadow` entfernt den Schatten, und `SkipTaskbar` hält es aus der Taskleiste. `desktop.CanMakeWindowsTransparent` sagt, ob das System es unterstützt.

## Durchklickbare Fenster

`desktop.SetWindowPointerEvents` lässt den Zeiger zu den Fenstern darunter durch: `WindowPointerNone` überall, etwa für ein HUD, oder `WindowPointerPainted` nur dort, wo nichts gezeichnet ist, etwa um ein Desktop-Haustier herum:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` eines `Image` oder eines `Video` ohne Bedienelemente lässt den Zeiger auf macOS, Windows und Linux durch transparente Pixel und den Raum um das eingepasste Bild. Ein Fenster, das keinen Zeiger annimmt, braucht einen anderen Rückweg, etwa ein Kürzel oder ein Tray-Icon.

## Aus Bildschirmaufnahmen heraushalten

`ExcludeFromCapture: true` in `WindowOptions` oder `PanelOptions` hält ein Fenster aus Screenshots, Aufnahmen und Bildschirmfreigaben heraus, etwa für die Steuerung eines Rekorders oder eine Passwortabfrage. `desktop.CanExcludeWindowsFromCapture` sagt, ob es funktioniert: auf macOS und Windows 10 2004 oder neuer.

## Panels

`desktop.OpenPanel` öffnet ein randloses Fenster über den anderen, angezeigt über ein Kürzel oder ein Tray-Icon:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- `Transparent`-Panels zeigen nur, was du zeichnest, sodass nur die abgerundeten Ecken und der Schatten einer Karte zu sehen sind. `FitContent` bemisst das Panel nach seinem Inhalt.
- `HideOnBlur` blendet es aus, wenn es den Fokus verliert; `NoActivate` lässt die Tastatur, wo sie war.
- Auf macOS lässt ein Hintergrundmaterial den Desktop hinter einem transparenten Panel milchig erscheinen:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` hält ein Panel an einem Bildschirmrand, etwa für die Kandidaten einer Eingabemethode:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Ein Fenster, Panel oder Tray gehört zum übergebenen Scope; der Scope der App hält es also am Leben, auch wenn der Button, der es öffnete, weg ist.

## Tray-Icons

`desktop.NewTray` fügt ein Icon in der Menüleiste oder im Infobereich hinzu, mit einem `Menu`, einem `OnClick` oder einem `Panel`. `TrayOptions.View` zeichnet ein lebendiges Icon; `Title` zeigt auf macOS Text daneben.

macOS blendet Icons aus, für die kein Platz ist. `tray.Visible()` sagt, ob der Nutzer es sehen kann, sodass eine App stattdessen ein eigenes Steuerelement zeigen kann:

```go
tray := desktop.NewTray(app, desktop.TrayOptions{Title: "0:42"})
controls := desktop.OpenPanel(app, desktop.PanelOptions{Width: 160, Height: 44, NoActivate: true}, recordingControls)
app.Effect(func() {
	if tray.Visible() {
		controls.Hide()
	} else {
		controls.Show()
	}
})
```

## Globale Kürzel

`desktop.RegisterHotKey` bindet ein Kürzel, das funktioniert, egal welche App vorne ist. `State` sagt, ob das System es übernommen hat, sodass eine Kürzel-Einstellung nach einem anderen fragen kann:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Zeiger und Leerlaufzeit

- `desktop.CursorPoint` liest die Position des Zeigers, auch außerhalb der App.
- `desktop.IdleTime` sagt, wie lange der Nutzer Tastatur oder Maus nicht berührt hat; `desktop.WatchIdle` meldet sich, wenn er untätig wird und zurückkehrt, wie der Abwesenheitsstatus einer Chat-App.

Beides funktioniert auf Telefonen und im Web nicht. Auf den meisten Wayland-Compositors funktioniert nur `desktop.WatchIdle`: prüfe `desktop.CanWatchIdle` und `desktop.CanReadIdleTime`.

## Vollbild

`desktop.SetFullScreen(cx, true, displayID)` füllt einen Bildschirm; `false` verlässt den Vollbildmodus. Im Web rufe es aus einem Druck auf. `cx.Env().FullScreen()` folgt dem Zustand.

## Bildschirme

`cx.Env().Display()` beschreibt den Bildschirm des Fensters, und `cx.Env().Displays()` listet alle, mit Bildwiederholrate und HDR-Unterstützung.

Eine GPU-Ansicht fordert mit `gpu.ViewProps.ColorSpace` eine HDR-Oberfläche an. In `gpu.ColorSpaceExtendedLinearSRGB` ist 1.0 auf Apple-Plattformen SDR-Weiß, auf einem Windows-Bildschirm im HDR-Modus aber 80 Nits. Multiplizieren Sie daher lineare Farben, deren 1.0 SDR-Weiß ist, etwa die einer Oberfläche, mit `SurfaceSDRWhiteScale`:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Der Wert folgt der SDR-Helligkeit, dem Umschalten von HDR und dem Wechsel des Fensters auf einen anderen Bildschirm. Eine Ansicht mit `OnDemand` zeichnet dann ein Bild; eine, die ohne `OnFrame` zeichnet, zeichnet in `OnSDRWhiteScaleChange` neu. In jedem anderen Farbraum ist er 1, auch in sRGB, auf das eine Ansicht ohne verfügbares HDR zurückfällt (`Device.SurfaceColorSpace`).
