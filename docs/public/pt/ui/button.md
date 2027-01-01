---
title: Button
description: Botões, suas variantes e tamanhos, botões de ícone e links.
group: Componentes
order: 41
---

`ui.Button` executa `OnPress` quando pressionado.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Variantes e tamanhos

- `Variant`: `ButtonPrimary` (padrão), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` ou `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` ou `SizeLarge`. Os tamanhos de toque de [`ui.SetAdapt`](../ui.md) deixam os botões mais altos.
- `Icon` adiciona um ícone à frente; `Flex` divide a largura de uma linha.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` posiciona o botão, por exemplo para preencher seu contêiner:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Botões de ícone

`ui.IconButton` é só um ícone. Dê a ele um `Label`: leitores de tela o leem, e desktops o mostram como dica.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Estados

`Disabled` recebe uma função, então segue um sinal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` mostra um indicador e ignora toques enquanto uma ação roda. `BusyLabel` mostra uma mensagem ao lado.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` mostra as teclas depois do texto, como `⌘↩`. O próprio app associa as teclas.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Links

`ui.Link{Text: "Docs", Href: "/docs"}` é um link na cor de destaque.

## Acessibilidade

Um botão é lido como botão, nomeado pelo seu texto; `Label` substitui o nome. Return e Espaço pressionam um botão focado.

Precisa de um botão com aparência própria? Use [`base.Button`](../authoring/base.md#button).
