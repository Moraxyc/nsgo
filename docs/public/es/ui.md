---
title: Referencia de componentes
description: Los componentes más usados, sus variantes, estados y accesibilidad.
group: Componentes
order: 40
---

Estos son los componentes de `ui`: con estilo, con tema y accesibles. Cada página empieza con el ejemplo más corto. La [galería](https://nsgo.dev/gallery/) muestra una demo de cada componente en el navegador.

## Adaptar a dispositivos y ventanas

Los componentes tienen el mismo tamaño, forma y aspecto en todos los dispositivos. `ui.SetAdapt` en la raíz los adapta, cada aspecto por separado:

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch` hace los botones de 40, 44 y 48 puntos de alto, los campos tan altos como un botón predeterminado y las filas de formulario de al menos 48 puntos. `ui.TouchAuto` lo aplica en pantallas táctiles, también en el navegador de un teléfono.
- `Compact` abre diálogos, menús y selectores como hojas desde abajo. `ui.CompactAuto` lo aplica mientras la ventana mide menos de 600 puntos de ancho.
- `System` muestra el interruptor propio de la plataforma. `ui.SystemAuto` lo aplica en macOS e iOS; `ui.SystemOn` añade Android. En iOS, los botones, menús, selectores, pestañas segmentadas, barras de progreso, medidores e indicadores de carga también son los de UIKit, de Liquid Glass desde iOS 26, una `ui.FormList` es su tabla ([una página de filas](forms.md#una-página-de-filas)) y las secciones de formulario en otros lugares tienen las medidas del sistema; un control que pide algo que UIKit no tiene, como un selector con búsqueda, conserva la apariencia de ui. `Symbol`, junto a `Icon`, indica el SF Symbol que muestran allí en su lugar, como `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- Cada aspecto está desactivado si no se establece; `ui.TouchOn` y `ui.CompactOn` lo aplican en todos los dispositivos. Un `SetAdapt` más profundo vale para su subárbol; para cambiar un aspecto, cambia `ui.AdaptOf(cx)`.

## Acciones

- [Botón](ui/button.md): botones, botones de icono y enlaces.

## Texto y entrada

- [Texto](ui/text.md): párrafos, spans y enlaces.
- [Entrada](ui/input.md): campos de texto.
- [Casilla](ui/checkbox.md), [Interruptor](ui/switch.md), [Selector](ui/select.md) y [Deslizador](ui/slider.md).

## Colecciones

- [Lista](ui/list.md): cualquier número de filas, con selección.
- [Desplazamiento](ui/scroll.md): vistas de desplazamiento con paginación, ajuste, zoom y actualización.

## Navegación

- [Pestañas](ui/tabs.md): listas de pestañas, controles segmentados y la barra de pestañas del sistema.

## Superposiciones

- [Diálogo](ui/dialog.md): modales, hojas y alertas.
- [Menú](ui/menu.md): menús y menús contextuales.

## Avisos

`ui.Toaster` muestra mensajes breves que se van solos. `Limit` los pone en cola, `ToastContent.Action` añade un botón y `Toasts.Style` les cambia el estilo a todos.

## Más en la galería

Tablas, gráficos, un editor de código, texto enriquecido, una terminal, un dock, una paleta de comandos y selectores de color, fecha y emoji.

Algunos componentes grandes se pueden copiar en tu app para editarlos: chat, editor de código, grafo de commits, vista de diferencias, selector de archivos, diagrama de flujo, editor enriquecido y terminal. Consulta [Copiar componentes](copying-components.md).
