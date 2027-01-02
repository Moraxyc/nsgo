---
title: Arrastrar y soltar
description: Arrastra valores entre vistas y arrastra archivos fuera de la app.
group: Conceptos básicos
order: 29
---

## Dentro de la app

`base/dragdrop` conecta un `Source` y un `Target` dentro de un `Area`:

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

- `Data` se ejecuta al empezar a arrastrar. Devuelve un slice para arrastrar varios elementos; devuelve nil para desactivar el arrastre.
- `Preview` sigue al puntero; sin él, se muestra la etiqueta del origen.
- `Accept` decide qué acepta un destino, y `OnDrop` lo gestiona. `OnEnter` y `OnLeave` pueden resaltar el destino.
- `Activation: dragdrop.AfterLongPress` espera una pulsación larga, para que deslizar siga desplazando.
- `OnEnd` informa de si se soltó el elemento.

Arrastrar es un atajo: ofrece un elemento de menú o un botón para la misma acción. Pruébalo con `app.DragTo("id:poster", "id:playlist")` ([pruebas](testing.md)).

Los archivos soltados desde otras apps llegan por `OnFileDrop`. `core.FileFromURL` abre la URL de un archivo como un `core.File` y, en escritorio, `core.DirectoryFromURL` abre la de una carpeta como un `core.Directory`, que se lee como una carpeta elegida.

## Archivos fuera de la app

`Desktop.DragFiles` permite que una vista arrastre archivos a Finder, al Explorador, al correo o a cualquier app que acepte archivos:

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

- La otra app copia los archivos; `DragFilesMove` le permite moverlos.
- `OnDragFilesEnd` informa de `core.DragCopied`, `DragMoved`, `DragLinked` o `DragCancelled`.
- En iOS y Android el arrastre empieza al mantener la vista pulsada y la otra app siempre copia.
- En macOS, Windows, Linux, iOS y Android, `Desktop.LoadDragFile` escribe un archivo solo cuando la otra app lo pide (en Linux se ejecuta al solicitar `text/uri-list`; los gestores de archivos que precargan las URI al pasar el cursor pueden activarlo antes de soltar).
- En Android se omiten las carpetas y los archivos fuera del almacenamiento propio de la app.
- En la web, `DragFiles` devuelve URL; solo los navegadores Chromium en Windows y macOS guardan un archivo soltado fuera de la página, y solo el primero.

Pruébalo con `app.DragFilesOut("id:recording", core.DragCopied)`.
