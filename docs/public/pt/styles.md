---
title: Estilos e temas
description: Estilos tipados, classes Tailwind, estilos de estado e temas claro e escuro.
group: Conceitos principais
order: 22
---

## Um estilo

`core.Style` reúne layout, aparência e texto de uma caixa em um valor Go. Campos não definidos continuam não definidos, então estilos se combinam: `Merge` pega só o que o estilo posterior define, e os filhos herdam os campos de texto.

```go
card := core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Padding:      core.All(16),
	Gap:          12,
	BorderWidth:  1,
	BorderColor:  core.ColorBorder,
}
```

- **Cores**: `core.RGB`, `core.RGBA`, `core.ParseColor` (incluindo `currentColor` e `color-mix()`), `core.CurrentColor`; `core.Transparent` limpa uma.
- **Formas**: cantos, bordas, contornos, sombras e gradientes, como no CSS. `BorderCurveContinuous` arredonda cantos como o iOS.
- **Efeitos**: filtros, máscaras, modos de mesclagem, transformações 3D e transições.
- **Fundos**: `BackdropFilters` desfoca o que está atrás de uma view. `GlassEffect` desenha Liquid Glass no macOS e iOS 26, e uma imitação nos demais.
- `core.Zero` zera um comprimento sobre um estilo que define um.

```go
core.View{Style: core.Style{
	CornerRadii: core.Corners{TopLeft: 28, BottomRight: 28},
	BorderCurve: core.BorderCurveContinuous,
	Shadows:     []core.BoxShadow{core.Ring(1, core.RGBA(0x000000, 0.08)), ui.Shadow(0, 8, 24, -6, ui.Black(0.18))},
}}
```

## Estados

`Hover`, `Focus`, `Active`, `Selected`, `Checked`, `Disabled` e outros são estilos que valem enquanto o estado dura.

```go
core.View{
	OnPress: func(core.PressEvent) { open() },
	Style: core.Style{
		Background: core.RGB(0x007aff),
		Active:     &core.Style{Opacity: core.Alpha(0.85)},
		Hover:      &core.Style{Background: core.RGB(0x006be0)},
	},
	Disabled: func() bool { return saving },
}
```

`Active` segue um toque, então a view precisa de um handler de toque. Um estilo de estado sozinho não torna uma view tocável nem focável.

## Classes

`Class` aceita classes do Tailwind CSS 4, com o tema e a paleta padrão do Tailwind. Uma classe se mescla por baixo do estilo, então o estilo vence.

```go
core.View{Class: "flex items-center gap-3 rounded-xl border border-zinc-200 bg-white p-4 shadow-sm dark:border-zinc-800 dark:bg-zinc-900"}
```

- `ClassFunc` segue sinais.
- Variantes de estado funcionam: `hover:`, `checked:`, `group-hover:`, `peer-checked:`, `aria-checked:`, `data-open:`.
- Variantes de ambiente: `dark:`, `rtl:`, `pointer-fine:`, `pointer-coarse:`.
- Consultas de contêiner: `@container` torna uma view um contêiner, e `@md:`, `@max-md:` e `@[480px]:` seguem a largura dele em vez da janela.
- Seletores arbitrários como `[&_svg]:size-4` e `has-[>svg]:px-3` casam com elementos do NSGo.
- Papéis da paleta funcionam como cores: `bg-surface`, `hover:bg-surface-hover`, `bg-accent`, `text-text-muted/70`.

## Temas

Um `core.Theme` tem uma paleta para claro e uma para escuro, um raio de canto e fontes. Os papéis da paleta incluem `Background`, `Surface`, `Text`, `TextMuted`, `Border`, `Accent` e `Danger`.

```go
theme := core.DefaultTheme()
theme.Light.Accent, theme.Dark.Accent = core.RGB(0xbd481b), core.RGB(0xed986e)
theme.Radius = 10
cx.SetTheme(theme)
```

- `cx.SetTheme` aplica um tema a um escopo e tudo abaixo dele, então uma barra lateral pode ter o seu.
- `core.ParseTheme` lê um arquivo de tema YAML, ou as variáveis CSS de um tema shadcn/ui.
- `ui.WarmDuskTheme()` é um tema quente pronto.
- `theme.Dynamic = true` mostra o tema nas cores dinâmicas do sistema onde o dispositivo as tem (Material You no Android 12 ou posterior) e segue um novo papel de parede no lugar; `cx.Env().DynamicColors()` lê os seus papéis do Material 3.
- `theme.Mapped(s)` passa cada cor de um tema por um `core.ColorMap`, para que cores escritas numa paleta apareçam em outra: `core.NewAnchorScheme` leva cores escolhidas às suas correspondentes e interpola o resto, e `core.OKLCHScheme` e `core.HCTScheme` deslocam luminosidade, matiz e croma. `s.Map(c)` transforma uma única cor.
- `cx.SetAppearance` força claro ou escuro; `core.AppearanceSystem` segue o sistema. `cx.Dark()` diz qual está ativo.

## Cores em componentes

Cores semânticas de tema (`core.Color*`, `ui.Color*`, `core.ThemeColor`) são valores `core.Color` colocados diretamente nos campos de `Style` (`Background`, `Color`, `BorderColor`, `Hover`, etc.), para que as views acompanhem mudanças de tema e aparência sem `StyleFunc`:

```go
row := core.Style{
	Gap:          12,
	Padding:      core.Symmetric(12, 16),
	CornerRadius: 8,
	Background:   core.ColorSurface,
	BorderWidth:  1,
	BorderColor:  core.ColorBorder,
	Hover:        &core.Style{Background: core.ColorSurfaceHover},
}

core.HStack(row,
	core.Text{Content: "Hello", Style: core.Style{FontSize: 15, Color: core.ColorText}},
)
```

- `core.Color*` (`ColorBackground`, `ColorSurface`, `ColorText`, `ColorTextMuted`, `ColorBorder`, `ColorAccent`, `ColorDanger` e outros) e `ui.Color*` (`ColorInset`, `ColorRaised`, `ColorLine`, `ColorFaint`, `ColorCode` e outros) são valores `core.Color` colocados diretamente nos campos de `Style`, resolvidos pela paleta do escopo no commit em temas claro, escuro e personalizados sem `StyleFunc`.
- `core.ThemeColor("card")` retorna um `core.Color` para qualquer token de `Palette.Colors` (incluindo nomes shadcn/ui), e `.Faded(0.15)`, `.WithAlpha`, `.Mix` (`ui.Mix`) e `.Over` compõem diretamente sobre cores semânticas.
- Para cores guiadas por sinais ou desenho em canvas, resolva papéis com `cx.ResolveColor` ou leia `ui.ColorsOf(cx)` (e `ui.TintsOf(cx)`) dentro de `StyleFunc` ou `Canvas.Draw`.

## Cursores

Deixe o ponteiro em paz sobre elementos tocáveis: eles mantêm a seta da plataforma. `Style.Cursor` é para o que a seta não consegue dizer, como `core.CursorText` ou `core.CursorColResize`. `Style.CursorImage` aceita uma imagem personalizada em desktops e na web, com `Image2x` e `Image3x` para telas densas. Um PNG, GIF ou WebP animado é reproduzido enquanto o ponteiro está sobre a view no app ativo.
