---
title: Widgets
description: Muestra las vistas de la app en la pantalla de inicio, la pantalla bloqueada, el escritorio del Mac y el lanzador de Android.
group: Funciones de plataforma
order: 74
---

Los widgets muestran un vistazo de la app, esté o no en marcha, en iPhone, iPad, Mac y Android.

## Un tipo de widget

Declara cada tipo en `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` compila la extensión de widgets de Apple con el compilador Swift de Xcode; Android dibuja el mismo contenido como App Widgets. `name` y `description` pueden ser claves de catálogo, para traducirlos. En una compilación `-embed` de iOS, el proyecto de Xcode del anfitrión firma la extensión ([integración](embedding.md#ios-y-tvos)).

Una compilación para la Mac App Store necesita `apple.app_group` y los perfiles `sign.macos_profile` y `sign.widgets_profile` ([tiendas](building/stores.md)).

## Una línea de tiempo

`widget.Update` fija lo que muestra un tipo, como entradas que el sistema alterna en sus fechas, sin la app:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Una `Date` cero significa ahora.
- `Entry.Families` da a un tamaño su propia vista; `Entry.URL` abre la app al pulsarlo.
- En segundo plano, iOS permite unas pocas decenas de actualizaciones al día.
- `widget.Available` dice si los widgets funcionan; puede ejecutarse antes de `nsgo.Run`.

## Vistas

Las vistas de widget se colocan como en SwiftUI: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` y `Date`, cuyos formatos `Timer` y `Relative` cuentan solos:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` y `Accent` siguen la apariencia.

## Botones

`widget.Button` ejecuta `widget.OnAction` sin abrir la app, en Android y en iOS 17 y macOS 14 o posteriores. Registra el manejador en `main`, antes de `nsgo.Run`, y llama a `widget.Update` antes de que termine:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

El lanzador elige un tamaño a partir de las dimensiones del widget. Los enlaces abren la app mediante un esquema de `url_schemes`. Las entradas futuras pueden llegar tarde en segundo plano. Un `Timer` conserva el grosor, el diseño y la cursiva de su fuente, pero Android no tiene diseño redondeado y, antes de Android 12, los grosores 200, 600 y 800 se muestran como el más cercano de la fuente del sistema. Apple solo licencia sus símbolos para sus propias plataformas, así que da a cada `Symbol` un `SVG` que dibujar aquí, como `lucide.Droplet()`: su `currentColor` toma el color del estilo y sus colores propios se conservan. Sin él, unos pocos nombres simples, como `plus`, muestran un carácter, y cualquier otro no dibuja nada y registra una advertencia. Un AAR de `-embed` también lleva los widgets, así que un anfitrión de Gradle los tiene junto a Play Billing ([integración](embedding.md#android)). Si la app no está en ejecución, pulsar un botón la inicia en segundo plano, sin sus vistas. Android puede cerrarla poco después de que termine el manejador, así que guarda en un archivo lo que cambie, por ejemplo en `core.AppDirs(id).Data`. Las pulsaciones pueden llegar tarde si el usuario restringe el uso de batería de la app y, tras forzar su detención, los botones no hacen nada hasta que se abra la app.
