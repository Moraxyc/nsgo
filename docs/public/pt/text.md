---
title: Texto
description: Mostre texto com trechos, fontes, seleção e documentos.
group: Conceitos principais
order: 23
---

## Um texto

`core.Text` é um parágrafo, organizado pelo motor de texto da plataforma. Ele quebra dentro da sua caixa.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` é fixo; `ContentFunc` segue sinais.
- `MaxLines` limita as linhas, e `EllipsizeMode` posiciona o "…".
- `AdjustsFontSizeToFit` reduz o texto até caber, até `MinimumFontScale`.
- O texto herda `FontSize`, `Color`, `LineHeight` e outros campos de texto das views ao redor, como no CSS.

## Trechos e links

`Spans` monta um texto a partir de trechos, cada um com seu estilo. Um trecho com `OnPress` é um link.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc` reconstrói os trechos quando sinais mudam, atualizando só o que difere.
- `Background` e `CornerRadius` de um trecho desenham uma caixa atrás das suas palavras.
- `Attachment` coloca uma view, como um ícone, dentro da linha:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Fontes

`FontFamily` aceita uma família ou uma lista no estilo CSS, cada família cobrindo caracteres que faltam às anteriores. `core.FontMonospace` é a fonte monoespaçada do sistema. `FontAxes` e `FontFeatures` definem eixos variáveis e recursos OpenType.

Inclua fontes em `resources/` e registre-as ao iniciar, ou registre bytes depois:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, coleção, WOFF 1.0 ou WOFF2
```

Os nomes retornados para `Style.FontFamily` vêm da fonte, não do nome do arquivo. WOFF2 aceita uma única fonte, não coleções. O fluxo compactado, as tabelas descompactadas e a fonte reconstruída têm limite de 64 MiB cada. Um fluxo inválido retorna um erro sem substituir as fontes registradas. Na web, o texto é atualizado quando o navegador termina de carregar a fonte.

`Language` define o idioma de um texto, o que escolhe formas regionais de caracteres, como kanji japoneses:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

O texto segue o tamanho de texto do usuário, a menos que `NoFontScaling` esteja definido; `MaxFontSizeMultiplier` o limita.

`FontSmoothing: core.FontSmoothingAntialiased`, ou a classe `antialiased`, desenha glifos mais leves com antialiasing em tons de cinza no macOS (incluindo as entradas de texto) e na web, como `-webkit-font-smoothing: antialiased` do CSS; o texto e as entradas herdam, e `FontSmoothingAuto` (`subpixel-antialiased`) restaura a renderização da plataforma.

## Seleção

`SelectableOn` permite ao usuário selecionar e copiar um texto. Uma `View` com `Selectable` seleciona seus textos juntos, como uma página web. `OnTextSelection` informa a seleção como texto, Markdown e HTML.

`cx.MeasureText` mede uma string em uma fonte.

## Documentos

`base/textview` mostra Markdown ou HTML: títulos, listas, tabelas, código, imagens, fórmulas e links.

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

- **Fórmulas e diagramas**: adicione o [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) (`rich.Plugins()` para ambos, ou `nsgo-rich/formula` / `nsgo-rich/diagram` separadamente para isolamento de vinculação) a `Plugins` para desenhar TeX e Mermaid. Qualquer `textview.Plugin` pode desenhar uma linguagem de código.
- **Streaming**: `Options.Streaming` mostra um documento que chega em partes, como uma resposta de chat, sem piscar Markdown pela metade. `FadeIn` faz os novos caracteres aparecerem aos poucos.
- **Busca**: um `textview.Search` encontra e destaca texto entre views:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Edição de texto rico

`ui/richeditor.View` edita texto rico com a aparência do tema; `base/richeditor` tem a forma sem estilo. Em celulares, um toque longo seleciona e o menu de edição do sistema oferece Copiar, Recortar e Colar.

Para um controle de texto próprio, `Ref.OpenEditMenu` abre o menu de edição do sistema sobre um `core.Input` em foco.
