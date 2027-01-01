---
title: Button
description: Pulsanti, le loro varianti e dimensioni, pulsanti icona e link.
group: Componenti
order: 41
---

`ui.Button` esegue `OnPress` quando viene premuto.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Varianti e dimensioni

- `Variant`: `ButtonPrimary` (predefinita), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` o `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` o `SizeLarge`. Le dimensioni touch di [`ui.SetAdapt`](../ui.md) rendono i pulsanti più alti.
- `Icon` aggiunge un'icona iniziale; `Flex` divide la larghezza di una riga.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` dispone il pulsante, per esempio per riempire il contenitore:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Pulsanti icona

`ui.IconButton` è solo un'icona. Dagli una `Label`: gli screen reader la leggono, e i desktop la mostrano come suggerimento.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Stati

`Disabled` accetta una funzione, quindi segue un segnale:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` mostra un indicatore e ignora le pressioni mentre un'azione è in corso. `BusyLabel` mostra un messaggio accanto.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` mostra i tasti dopo il testo, come `⌘↩`. I tasti li collega l'app stessa.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Link

`ui.Link{Text: "Docs", Href: "/docs"}` è un link nel colore d'accento.

## Accessibilità

Un pulsante si legge come pulsante con il nome del suo testo; `Label` sostituisce il nome. Invio e Spazio premono un pulsante con il focus.

Ti serve un pulsante con un aspetto tuo? Usa [`base.Button`](../authoring/base.md#button).
