---
title: Finestre e pannelli
description: Apri e posiziona finestre, pannelli e icone nella barra di sistema, collega scorciatoie globali e leggi gli schermi.
group: Funzionalità di piattaforma
order: 63
---

## Un'app di finestre

`nsgo.Run(Root)` mostra una finestra. Per aprire tu stesso finestre, pannelli e icone nella barra di sistema, passa invece una funzione dell'app. Viene eseguita una volta, e ciò che apre ne condivide i segnali:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` apre la finestra principale nascosta, per un'app nella barra di sistema; `app.MainWindow().Show()` la mostra. Funziona su macOS, Windows e Linux.

## Dimensione e posizione

- `desktop.SetWindowConstraints` limita la dimensione e disattiva ridimensionamento, riduzione a icona o ingrandimento.
- `desktop.SetWindowFrame` sposta e dimensiona una finestra; `desktop.Frame` la legge. Wayland posiziona da sé le finestre, quindi verifica `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` ingrandisce; `nsgo.WindowMaximized()` apre così la finestra principale.
- `desktop.SetWindowLevel` tiene una finestra sopra le altre, o con `WindowLevelScreenSaver` anche sopra i menu aperti di altre app, come serve a un overlay per gli screenshot; `desktop.SetWindowWorkspaces` la tiene su ogni spazio di lavoro, come per un timer.
- `WindowOptions.Parent` crea una finestra figlia che si chiude con la genitrice.

Per riaprire la finestra principale dove l'utente l'ha lasciata, salva la sua cornice e ripristinala prima che la finestra compaia:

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

Tieni rapidi i gestori di ridimensionamento: un ridimensionamento attende fino a 16 ms il tuo layout.

## Barre del titolo

La barra del titolo predefinita prende il colore del bordo superiore del contenuto, per fondersi. `desktop.TitleBarSystem` mantiene la barra opaca del sistema.

`desktop.TitleBarHidden` rimuove la barra del titolo, come vuole un gioco o un'app immersiva; i controlli della finestra restano. Segna la tua barra con `Desktop.WindowDrag` perché la finestra si possa ancora spostare:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` legge l'altezza della barra e dove stanno i controlli della finestra. Senza barra dei menu, Alt o F10 apre il menu dell'app su Windows e Linux.

## Finestre trasparenti

`desktop.WindowOptions{Transparent: true}` (o `nsgo.WindowTransparent()`) non disegna lo sfondo, quindi la scrivania si vede dove l'app non disegna nulla, come per un animaletto da scrivania. `NoShadow` toglie l'ombra, e `SkipTaskbar` la tiene fuori dalla barra delle applicazioni. `desktop.CanMakeWindowsTransparent` dice se il sistema lo supporta.

## Finestre attraversabili dal clic

`desktop.SetWindowPointerEvents` lascia passare il puntatore alle finestre sotto: `WindowPointerNone` ovunque, come per un HUD, o `WindowPointerPainted` solo dove non è disegnato nulla, come attorno a un animaletto da scrivania:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` di una `Image` o di un `Video` senza controlli lascia passare il puntatore attraverso i pixel trasparenti e lo spazio attorno all'immagine adattata su macOS, Windows e Linux. Una finestra che non riceve il puntatore ha bisogno di un'altra via di ritorno, come una scorciatoia o un'icona nella barra di sistema.

## Restare fuori dalle catture dello schermo

`ExcludeFromCapture: true` in `WindowOptions` o `PanelOptions` tiene una finestra fuori da screenshot, registrazioni e condivisione dello schermo, come per i controlli di un registratore o una richiesta di password. `desktop.CanExcludeWindowsFromCapture` dice se funziona: su macOS e Windows 10 2004 o successivo.

## Pannelli

`desktop.OpenPanel` apre una finestra senza bordi sopra le altre, mostrata da una scorciatoia o un'icona nella barra di sistema:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- I pannelli `Transparent` mostrano solo ciò che disegni, così si vedono solo gli angoli arrotondati e l'ombra di una scheda. `FitContent` dimensiona il pannello sul contenuto.
- `HideOnBlur` lo nasconde quando perde il focus; `NoActivate` lascia la tastiera dov'era.
- Su macOS, un materiale di sfondo rende smerigliata la scrivania dietro un pannello trasparente:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` tiene un pannello a un bordo dello schermo, come per i candidati di un metodo di input:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Una finestra, un pannello o un'icona nella barra di sistema appartiene allo scope che passi, quindi passare lo scope dell'app lo tiene vivo anche dopo che il pulsante che l'ha aperto è sparito.

## Icone nella barra di sistema

`desktop.NewTray` aggiunge un'icona alla barra dei menu o all'area di notifica con un `Menu`, un `OnClick` o un `Panel`. `TrayOptions.View` disegna un'icona viva; `Title` mostra del testo accanto su macOS.

macOS nasconde le icone per cui non c'è spazio. `tray.Visible()` dice se l'utente la vede, così un'app può mostrare un proprio controllo al suo posto:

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

## Scorciatoie globali

`desktop.RegisterHotKey` collega una scorciatoia che funziona qualunque app sia in primo piano. `State` dice se il sistema l'ha accettata, così un'impostazione di scorciatoia può chiederne un'altra:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## Puntatore e inattività

- `desktop.CursorPoint` legge la posizione del puntatore, anche fuori dall'app.
- `desktop.IdleTime` dice da quanto l'utente non tocca tastiera o mouse; `desktop.WatchIdle` avvisa quando diventa inattivo e quando torna, come lo stato "assente" di un'app di chat.

Nessuno dei due funziona sui telefoni o sul web. Nella maggior parte dei compositor Wayland funziona solo `desktop.WatchIdle`: verifica `desktop.CanWatchIdle` e `desktop.CanReadIdleTime`.

## Schermo intero

`desktop.SetFullScreen(cx, true, displayID)` riempie uno schermo; `false` esce dallo schermo intero. Sul web, chiamalo da una pressione. `cx.Env().FullScreen()` segue lo stato.

## Schermi

`cx.Env().Display()` descrive lo schermo della finestra e `cx.Env().Displays()` li elenca tutti, con frequenza di aggiornamento e supporto HDR.

Una vista GPU può richiedere una superficie HDR con `gpu.ViewProps.ColorSpace`. In `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 è il bianco SDR sulle piattaforme Apple, ma 80 nit su uno schermo Windows in modalità HDR. Moltiplica quindi per `SurfaceSDRWhiteScale` i colori lineari il cui 1.0 è il bianco SDR, come quelli di un'interfaccia:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

Il valore segue la regolazione della luminosità SDR, l'attivazione dell'HDR e lo spostamento della finestra su un altro schermo. Una vista con `OnDemand` disegna allora un fotogramma; una che disegna senza `OnFrame` ridisegna in `OnSDRWhiteScaleChange`. Vale 1 in ogni altro spazio colore, compreso l'sRGB usato quando l'HDR non è disponibile (`Device.SurfaceColorSpace`).
