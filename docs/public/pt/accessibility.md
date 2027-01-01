---
title: Acessibilidade
description: Rótulos, papéis, valores, ações e foco para leitores de tela e teclados.
group: Conceitos principais
order: 32
---

Os componentes de `ui` já são acessíveis. Esta página é para as views que você mesmo constrói.

## O que um leitor de tela lê

- `Label`: o que ele diz. Um texto sem rótulo lê seu conteúdo.
- `Role`: o que é, como `core.RoleButton`, `RoleHeader`, `RoleCheckbox` ou `RoleAdjustable`.
- `Hint`: o que ativá-lo faz.
- `LabelFunc` e `HintFunc` seguem sinais, como uma troca de idioma.
- `KeyShortcuts` (`KeyShortcutsFunc`) informa ao leitor de tela quais teclas ativam o controle, escritas como em `cx.OnKey` e com um espaço entre alternativas, como `"mod+k"` ou `"3 f5"`. Ele não associa nenhuma tecla: chame também `cx.OnKey`. `base.Button`, `base.Toggle`, `base.Checkbox` e `base.MenuItem` o aceitam, e os controles de `ui` com `Shortcut` informam esse atalho. macOS, Windows, Linux (GTK 4.18 ou posterior) e a web o informam; iOS, Android e as demais plataformas não têm uma propriedade para isso.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` lê um grupo como um elemento só, para o nome e o preço de um cartão virem juntos:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` oculta decoração, como uma seta.
- `AccessibilityValue` dá um valor, como o número de um controle deslizante.
- `AccessibilityOrientation` diz a direção de um controle, como um controle deslizante vertical; `base.Slider` a define.
- `Checked`, `Selected`, `Expanded`, `Busy` e `Invalid` informam o estado de um controle.
- `AccessibilityCurrent` marca o item atual de um conjunto, como a página de uma paginação ou a etapa de um assistente; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` e `ui.Stepper` o definem.

## Rótulos visíveis

`LabelFor` liga um texto a um controle: tocar no texto foca o controle, e o texto o nomeia.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` nomeia um controle a partir de vários elementos.

## Ações

`AccessibilityActions` lista o que um leitor de tela pode fazer em um elemento, como aumentar e diminuir; `OnAccessibilityAction` as trata.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Mudanças ao vivo

`LiveRegion` anuncia o texto de uma view quando ele muda. `core.LiveRegionPolite` espera; `LiveRegionAssertive` interrompe. `cx.Announce` fala uma mensagem.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Foco e teclado

Em desktops, na web e na Apple TV, views que aceitam toques são paradas de Tab. Return e Espaço pressionam a view focada, e as setas percorrem abas, grupos de rádio e menus.

- `NoFocus` remove uma parada; `Focusable` adiciona uma.
- `Style.FocusVisible` desenha um anel de foco só para foco por teclado.
- `Ref.Focus()` move o foco; `core.FocusedRef(cx)` lembra onde ele estava, para restaurá-lo depois.
- Celulares com teclado físico também podem focar elementos tocáveis.

## As configurações do usuário

`cx.Env()` informa `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` e `RTL()`. O texto segue o tamanho de texto do usuário, a menos que `NoFontScaling` esteja definido.
