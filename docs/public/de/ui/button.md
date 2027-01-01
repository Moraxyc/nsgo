---
title: Button
description: Buttons, ihre Varianten und Größen, Icon-Buttons und Links.
group: Komponenten
order: 41
---

`ui.Button` führt beim Drücken `OnPress` aus.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Varianten und Größen

- `Variant`: `ButtonPrimary` (Standard), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` oder `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` oder `SizeLarge`. Touch-Größen aus [`ui.SetAdapt`](../ui.md) machen Buttons höher.
- `Icon` fügt ein führendes Icon hinzu; `Flex` teilt sich die Breite einer Zeile.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` ordnet den Button an, etwa um seinen Container zu füllen:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Icon-Buttons

`ui.IconButton` ist ein Icon allein. Gib ihm ein `Label`: Screenreader lesen es, und Desktops zeigen es als Tooltip.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Zustände

`Disabled` nimmt eine Funktion und folgt so einem Signal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` zeigt einen Spinner und ignoriert Drücke, während eine Aktion läuft. `BusyLabel` zeigt daneben eine Meldung.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` zeigt die Tasten nach dem Text, etwa `⌘↩`. Die App bindet die Tasten selbst.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Links

`ui.Link{Text: "Docs", Href: "/docs"}` ist ein Link in der Akzentfarbe.

## Barrierefreiheit

Ein Button liest sich als Button, benannt nach seinem Text; `Label` ersetzt den Namen. Return und Leertaste drücken einen fokussierten Button.

Brauchst du einen Button mit eigenem Aussehen? Nutze [`base.Button`](../authoring/base.md#button).
