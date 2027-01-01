---
title: Texto
description: Muestra texto con spans, fuentes, selección y documentos.
group: Conceptos básicos
order: 23
---

## Un texto

`core.Text` es un párrafo, compuesto por el motor de texto de la plataforma. Se ajusta dentro de su caja.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` es fijo; `ContentFunc` sigue a señales.
- `MaxLines` limita las líneas, y `EllipsizeMode` coloca los puntos suspensivos.
- `AdjustsFontSizeToFit` reduce el texto hasta que cabe, hasta `MinimumFontScale`.
- El texto hereda `FontSize`, `Color`, `LineHeight` y otros campos de las vistas que lo rodean, como en CSS.

## Spans y enlaces

`Spans` construye un texto a partir de tramos, cada uno con su estilo. Un span con `OnPress` es un enlace.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` reconstruye los spans al cambiar las señales, actualizando solo lo que difiere.
- El `Background` y el `CornerRadius` de un span dibujan una caja detrás de sus palabras.
- `Attachment` pone una vista, como un icono, dentro de la línea:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Fuentes

`FontFamily` acepta una familia o una lista al estilo CSS, en la que cada familia cubre los caracteres que faltan a las anteriores. `core.FontMonospace` es la fuente monoespaciada del sistema. `FontAxes` y `FontFeatures` establecen ejes variables y funciones OpenType.

Incluye fuentes en `resources/` y regístralas al inicio, o registra bytes después:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, colección, WOFF 1.0 o WOFF2
```

Los nombres devueltos para `Style.FontFamily` se leen de la fuente, no del nombre del archivo. WOFF2 admite una sola fuente, no colecciones. El flujo comprimido, las tablas descomprimidas y la fuente reconstruida tienen un límite de 64 MiB cada uno. Un flujo no válido devuelve un error sin reemplazar las fuentes registradas. En la web, el texto se actualiza cuando el navegador termina de cargar la fuente.

`Language` establece el idioma de un texto, que elige formas regionales de los caracteres, como el kanji japonés:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

El texto sigue el tamaño de texto del usuario salvo que se establezca `NoFontScaling`; `MaxFontSizeMultiplier` lo limita.

`FontSmoothing: core.FontSmoothingAntialiased`, o la clase `antialiased`, dibuja glifos más ligeros con antialiasing en escala de grises en macOS (incluidas las entradas de texto) y la web, como `-webkit-font-smoothing: antialiased` de CSS; el texto y las entradas lo heredan, y `FontSmoothingAuto` (`subpixel-antialiased`) restaura el renderizado de la plataforma.

## Selección

`SelectableOn` permite seleccionar y copiar un texto. Una `View` con `Selectable` selecciona sus textos juntos, como una página web. `OnTextSelection` informa de la selección como texto, Markdown y HTML.

`cx.MeasureText` mide una cadena en una fuente.

## Documentos

`base/textview` muestra Markdown o HTML: encabezados, listas, tablas, código, imágenes, fórmulas y enlaces.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **Fórmulas y diagramas**: añade [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` para ambos, o `nsgo-rich/formula` / `nsgo-rich/diagram` por separado para aislar el enlazado) a `Plugins` para dibujar TeX y Mermaid. Cualquier `textview.Plugin` puede dibujar un lenguaje de código.
- **Streaming**: `Options.Streaming` muestra un documento que llega a trozos, como la respuesta de un chat, sin mostrar Markdown a medio escribir. `FadeIn` hace aparecer los caracteres nuevos.
- **Búsqueda**: un `textview.Search` busca y resalta texto en varias vistas:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Edición de texto enriquecido

`ui/richeditor.View` edita texto enriquecido con la apariencia del tema; `base/richeditor` tiene la forma sin estilo. En teléfonos, una pulsación larga selecciona y el menú de edición del sistema ofrece Copiar, Cortar y Pegar.

Para un control de texto propio, `Ref.OpenEditMenu` abre el menú de edición del sistema sobre un `core.Input` enfocado.
