---
title: Botón
description: Botones, sus variantes y tamaños, botones de icono y enlaces.
group: Componentes
order: 41
---

`ui.Button` ejecuta `OnPress` al pulsarlo.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Variantes y tamaños

- `Variant`: `ButtonPrimary` (por defecto), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` o `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` o `SizeLarge`. Los tamaños táctiles de [`ui.SetAdapt`](../ui.md) hacen los botones más altos.
- `Icon` añade un icono delante; `Flex` reparte el ancho de una fila.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` coloca el botón, por ejemplo para llenar su contenedor:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Botones de icono

`ui.IconButton` es solo un icono. Dale un `Label`: los lectores de pantalla lo leen y el escritorio lo muestra como tooltip.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Estados

`Disabled` acepta una función, así que sigue a una señal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` muestra un indicador e ignora las pulsaciones mientras corre una acción. `BusyLabel` muestra un mensaje a su lado.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` muestra las teclas tras el texto, como `⌘↩`. La app vincula las teclas por su cuenta.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Enlaces

`ui.Link{Text: "Docs", Href: "/docs"}` es un enlace en el color de acento.

## Accesibilidad

Un botón se lee como botón con el nombre de su texto; `Label` sustituye el nombre. Retorno y Espacio pulsan un botón enfocado.

¿Necesitas un botón con tu propia apariencia? Usa [`base.Button`](../authoring/base.md#button).
