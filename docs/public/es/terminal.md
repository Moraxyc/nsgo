---
title: Terminal
description: Ejecuta un programa o muestra una sesión remota en una terminal.
group: Conceptos básicos
order: 35
---

## Una sesión

`base/terminal` ejecuta una sesión de terminal y la muestra; `ui/terminal` añade la apariencia de `ui`, un menú contextual y una barra de teclas táctil. La app crea la sesión y la cierra.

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

- En escritorio ejecuta un programa local; elige cuál con `Command`.
- Teléfonos y navegadores se conectan a un programa remoto mediante `Options.Conn`, un `io.ReadWriteCloser` como un adaptador de WebSocket.
- La versión para navegador incluye libghostty-vt como WebAssembly, sin nada que instalar.

## Apariencia

- `Font`, `Theme` y `DarkTheme` fijan la fuente y los colores.
- `MinimumContrast: 4.5` mantiene el texto legible sobre cualquier fondo.
- `Padding` y `PaddingColor` fijan el espacio alrededor de la cuadrícula.
- `Options.Cursor` y `CursorBlink` fijan el cursor.

## Búsqueda

`Search(text)` resalta las coincidencias, `SearchNext` y `SearchPrevious` las recorren, y `EndSearch` las borra.

## Teclas y zoom

`Keybinds` cambia los atajos. Por defecto `mod+=` y `mod+-` hacen zoom y `mod+0` lo restablece.

```go
ref := &terminal.Ref{}
view := terminal.View{
	Terminal: session, Ref: ref,
	Keybinds: []terminal.Keybind{
		{Key: "ctrl+shift+k", Action: terminal.ClearScreen},
		{Key: "mod+=", Action: terminal.IncreaseFontSize, Amount: 2},
	},
}
```

`Ref.SetFontSize` y `Ref.Perform` ejecutan acciones desde los controles de la app.

## Ratón y menús

- Los programas que piden el ratón reciben clics y arrastres; Mayús sigue seleccionando salvo que el programa la pida; `MouseShiftCapture` cambia ese comportamiento. Si `MouseReporting` devuelve false, el ratón se usa para seleccionar.
- `ReadOnly: true` muestra la salida del programa sin enviarle teclas, pegados, el ratón ni el foco; seleccionar, copiar, buscar y desplazarse siguen funcionando.
- El clic derecho abre Copiar, Pegar, Seleccionar todo y Borrar. `RightClickAction` lo cambia.
- Los programas pueden mostrar imágenes con el protocolo Kitty; `Options.ImageLimit` limita su memoria.

## Enlaces y portapapeles

- Comando-clic (Control-clic en Windows y Linux) abre URLs y rutas de archivos locales.
- Los programas no pueden leer ni escribir el portapapeles salvo que `AllowClipboardRead` y `AllowClipboardWrite` lo permitan.
