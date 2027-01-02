---
title: Ventanas y paneles
description: Abre y coloca ventanas, paneles e iconos de bandeja de escritorio, vincula atajos globales y lee las pantallas.
group: Funciones de plataforma
order: 63
---

## Una app de ventanas

`nsgo.Run(Root)` muestra una ventana. Para abrir ventanas, paneles e iconos de bandeja por tu cuenta, pasa en su lugar una función de la app. Se ejecuta una vez, y lo que abre comparte sus señales:

```go
func main() { nsgo.Run(App) }

func App(app *core.Scope) {
	nsgo.SetMainView(app, Root)
	desktop.NewTray(app, desktop.TrayOptions{Title: "Timer"})
}
```

`nsgo.Run(App, nsgo.StartHidden())` abre la ventana principal oculta, para una app de bandeja; `app.MainWindow().Show()` la muestra. Funciona en macOS, Windows y Linux.

## Tamaño y posición

- `desktop.SetWindowConstraints` limita el tamaño y desactiva redimensionar, minimizar o maximizar.
- `desktop.SetWindowFrame` mueve y dimensiona una ventana; `desktop.Frame` la lee. Wayland coloca las ventanas por sí mismo, así que comprueba `desktop.CanPlaceWindows`.
- `desktop.SetMaximized` maximiza; `nsgo.WindowMaximized()` abre así la ventana principal.
- `desktop.SetWindowLevel` hace flotar una ventana sobre las demás, o con `WindowLevelScreenSaver` también sobre los menús abiertos de otras apps, como necesita una capa de captura; `desktop.SetWindowWorkspaces` la mantiene en todos los escritorios, como un temporizador.
- `WindowOptions.Parent` crea una ventana hija que se cierra con su madre.

Para reabrir la ventana principal donde la dejó el usuario, guarda su marco y restáuralo antes de que se muestre:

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

Mantén rápidos los manejadores de redimensionado: un redimensionado espera tu diseño hasta 16 ms.

## Barras de título

La barra de título por defecto toma el color de la parte superior de tu contenido, para integrarse. `desktop.TitleBarSystem` mantiene la barra opaca del sistema.

`desktop.TitleBarHidden` quita la barra de título, como quiere un juego o una app inmersiva; los botones de la ventana se quedan. Marca tu propia barra con `Desktop.WindowDrag` para que la ventana siga moviéndose:

```go
nsgo.Run(App, nsgo.WindowTitleBar(core.TitleBarHidden, 40))
```

`desktop.TitleBar` lee la altura de la barra y dónde están los botones de la ventana. Sin barra de menús, Alt o F10 abren el menú de la aplicación en Windows y Linux.

## Ventanas transparentes

`desktop.WindowOptions{Transparent: true}` (o `nsgo.WindowTransparent()`) no dibuja fondo, así que el escritorio se ve donde la app no dibuja nada, como en una mascota de escritorio. `NoShadow` quita la sombra y `SkipTaskbar` la mantiene fuera de la barra de tareas. `desktop.CanMakeWindowsTransparent` dice si el sistema lo admite.

## Ventanas que dejan pasar los clics

`desktop.SetWindowPointerEvents` deja pasar el puntero a las ventanas de debajo: `WindowPointerNone` en todas partes, como un HUD, o `WindowPointerPainted` solo donde no hay nada dibujado, como alrededor de una mascota de escritorio:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 600, Height: 400, PointerEvents: desktop.WindowPointerPainted}, Pet)
```

`HitTestAlpha` de una `Image` o un `Video` sin controles deja pasar el puntero por sus píxeles transparentes y por el espacio alrededor de la imagen ajustada en macOS, Windows y Linux. Una ventana que no acepta el puntero necesita otra forma de volver, como un atajo o un icono de bandeja.

## Fuera de las capturas de pantalla

`ExcludeFromCapture: true` en `WindowOptions` o `PanelOptions` deja una ventana fuera de capturas, grabaciones y uso compartido de pantalla, como los controles de una grabadora o una petición de contraseña. `desktop.CanExcludeWindowsFromCapture` dice si funciona: en macOS y Windows 10 2004 o posterior.

## Paneles

`desktop.OpenPanel` abre una ventana sin bordes sobre las demás, mostrada desde un atajo o un icono de bandeja:

```go
lookup := desktop.OpenPanel(cx, desktop.PanelOptions{Width: 380, Height: 520, Transparent: true, FitContent: true, HideOnBlur: true}, Card)
desktop.RegisterHotKey(cx, "alt+space", lookup.Toggle)
```

- Los paneles `Transparent` solo muestran lo que dibujas, así que solo se ven las esquinas redondeadas y la sombra de una tarjeta. `FitContent` ajusta el panel a su contenido.
- `HideOnBlur` lo oculta al perder el foco; `NoActivate` deja el teclado donde estaba.
- En macOS, un material de fondo esmerila el escritorio detrás de un panel transparente:

```go
desktop.OpenPanel(cx, desktop.PanelOptions{Width: 320, Height: 64, Transparent: true}, func(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{CornerRadius: 16, BackdropFilters: []core.Filter{core.Blur(30)}},
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThin},
	}
})
```

- `Dock` mantiene un panel en el borde de la pantalla, como los candidatos de un método de entrada:

```go
panel := desktop.OpenPanel(cx, desktop.PanelOptions{
	Width: 320, Height: 80, NoActivate: true,
	Dock: desktop.PanelDock{Edge: core.PlaceBottom, Margin: 12},
}, Candidates)
panel.OnPlacementError(cx, func(err error) { /* offer another presentation */ })
panel.Show()
```

Una ventana, panel o bandeja pertenece al scope que pasas, así que pasar el scope de la app lo mantiene vivo aunque desaparezca el botón que lo abrió.

## Iconos de bandeja

`desktop.NewTray` añade un icono a la barra de menús o al área de notificación, con un `Menu`, un `OnClick` o un `Panel`. `TrayOptions.View` dibuja un icono animado; `Title` muestra texto a su lado en macOS.

macOS oculta los iconos para los que no tiene sitio. `tray.Visible()` dice si el usuario puede verlo, para que la app muestre en su lugar un control propio:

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

## Atajos globales

`desktop.RegisterHotKey` vincula un atajo que funciona con cualquier app delante. `State` dice si el sistema lo aceptó, para que un ajuste de atajos pida otro:

```go
shortcut := desktop.RegisterHotKey(cx, "alt+space", launcher.Toggle)
warning := core.Text{ContentFunc: func() string {
	if shortcut.State() == desktop.HotKeyTaken {
		return "Another app uses Alt+Space"
	}
	return ""
}}
```

## El puntero y el tiempo de inactividad

- `desktop.CursorPoint` lee la posición del puntero, incluso fuera de la app.
- `desktop.IdleTime` dice cuánto hace que el usuario no toca teclado ni ratón; `desktop.WatchIdle` avisa cuando se ausenta y cuando vuelve, como el estado de ausencia de una app de chat.

Ninguno funciona en teléfonos ni en la web. En la mayoría de compositores Wayland solo funciona `desktop.WatchIdle`: comprueba `desktop.CanWatchIdle` y `desktop.CanReadIdleTime`.

## Pantalla completa

`desktop.SetFullScreen(cx, true, displayID)` llena una pantalla; `false` sale de la pantalla completa. En la web, llámalo desde una pulsación. `cx.Env().FullScreen()` sigue el estado.

## Pantallas

`cx.Env().Display()` describe la pantalla de la ventana y `cx.Env().Displays()` las lista todas, con su frecuencia de refresco y soporte HDR.

Una vista GPU puede pedir una superficie HDR con `gpu.ViewProps.ColorSpace`. En `gpu.ColorSpaceExtendedLinearSRGB`, 1.0 es el blanco SDR en las plataformas de Apple, pero 80 nits en una pantalla de Windows en modo HDR. Por eso, multiplica por `SurfaceSDRWhiteScale` los colores lineales cuyo 1.0 es el blanco SDR, como los de una interfaz:

```go
OnFrame: func(f *gpu.Frame) {
	// The fragment shader multiplies its linear output by this uniform.
	uniforms.SDRWhite = f.Device().SurfaceSDRWhiteScale()
	draw(f, uniforms)
},
```

El valor sigue el ajuste de brillo SDR, la activación de HDR y el paso de la ventana a otra pantalla. Una vista con `OnDemand` dibuja entonces un fotograma; una que dibuja sin `OnFrame` vuelve a dibujar en `OnSDRWhiteScaleChange`. Es 1 en cualquier otro espacio de color, incluido el sRGB que se usa cuando no hay HDR (`Device.SurfaceColorSpace`).
