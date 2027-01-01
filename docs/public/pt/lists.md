---
title: Listas e rolagem
description: Scroll views nativas e listas que só constroem as linhas na tela.
group: Conceitos principais
order: 26
---

## Uma scroll view

`core.Scroll` é a scroll view da própria plataforma: inércia, ricochete e barras de rolagem são nativos. Os filhos se empilham em uma coluna, ou em uma linha com `Horizontal`.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Coloque o espaçamento interno no conteúdo, não em volta da scroll view, para a barra de rolagem ficar na borda.

- `Behavior` define paginação, encaixe, ricochete e quando o teclado se esconde.
- `OnRefresh` e `Refreshing` adicionam puxar para atualizar.
- `OnLoadMore` roda perto do fim, para carregar a próxima página, mas não enquanto `LoadingMore` retorna true.
- `MinZoomScale` e `MaxZoomScale` permitem zoom com pinça.
- `OnScroll` informa o deslocamento; `Ref` rola pelo código com `ScrollTo`, `ScrollToEnd` e `ScrollBy`, e até a linha de um `core.Each` com `RevealKey`.

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## Uma lista

`core.List` mostra qualquer número de linhas e só constrói as próximas da tela. `Count` diz quantas, `Row` constrói uma, e `Key` mantém cada linha com seu item.

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

As linhas são recicladas: leia `r.Index()` dentro de funções como `ContentFunc`, não uma vez ao construir a linha.

- `Header`, `Footer`, `Empty` e `Separator` preenchem ao redor e entre as linhas.
- `NumColumns` faz uma grade; `Horizontal` rola na horizontal.
- `StickyHeaderIndices` fixa linhas, como cabeçalhos de seção.
- `OnLoadMore` roda perto do fim, para carregar a próxima página.
- `Alignment: core.ListAlignEnd` começa no fim e segue as novas linhas, como um chat.
- `Ref.ScrollToIndex` rola até uma linha.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Listas agrupadas

`ui.FormList` mostra linhas em cartões, em seções com títulos, como configurações ou itens por dia, e no iOS como a tabela do próprio sistema quando `ui.Adapt.System` está ligado: [uma página de linhas](forms.md#uma-página-de-linhas).

## Tabelas

`base/datatable` mostra um milhão de linhas com cabeçalho fixo, colunas fixas, ordenação, seleção e colunas redimensionáveis e móveis. `base.Table` é uma tabela simples para poucos dados, e `base/plot` desenha gráficos.
