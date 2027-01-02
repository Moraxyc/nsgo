---
title: Stili e temi
description: Stili tipizzati, classi Tailwind, stili di stato e temi chiaro e scuro.
group: Concetti chiave
order: 22
---

## Uno stile

`core.Style` riunisce layout, aspetto e testo di un riquadro in un valore Go. I campi non impostati restano tali, quindi gli stili si combinano: `Merge` prende solo ciò che imposta lo stile successivo, e i figli ereditano i campi di testo.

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

- **Colori**: `core.RGB`, `core.RGBA`, `core.ParseColor` (inclusi `currentColor` e `color-mix()`), `core.CurrentColor`; `core.Transparent` ne azzera uno.
- **Forme**: angoli, bordi, contorni, ombre e sfumature, come in CSS. `BorderCurveContinuous` arrotonda gli angoli come iOS.
- **Effetti**: filtri, maschere, modalità di fusione, trasformazioni 3D e transizioni.
- **Sfondi**: `BackdropFilters` sfoca ciò che sta dietro una vista. `GlassEffect` disegna il Liquid Glass su macOS e iOS 26, e un'imitazione altrove.
- `core.Zero` azzera una lunghezza sopra uno stile che ne imposta una.

```go
core.View{Style: core.Style{
	CornerRadii: core.Corners{TopLeft: 28, BottomRight: 28},
	BorderCurve: core.BorderCurveContinuous,
	Shadows:     []core.BoxShadow{core.Ring(1, core.RGBA(0x000000, 0.08)), ui.Shadow(0, 8, 24, -6, ui.Black(0.18))},
}}
```

## Stati

`Hover`, `Focus`, `Active`, `Selected`, `Checked`, `Disabled` e altri sono stili che valgono finché dura lo stato.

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

`Active` segue una pressione, quindi la vista ha bisogno di un gestore di pressione. Uno stile di stato da solo non rende una vista premibile né focalizzabile.

## Classi

`Class` accetta classi Tailwind CSS 4, con il tema e la palette predefiniti di Tailwind. Una classe si fonde sotto lo stile, quindi vince lo stile.

```go
core.View{Class: "flex items-center gap-3 rounded-xl border border-zinc-200 bg-white p-4 shadow-sm dark:border-zinc-800 dark:bg-zinc-900"}
```

- `ClassFunc` segue i segnali.
- Le varianti di stato funzionano: `hover:`, `checked:`, `group-hover:`, `peer-checked:`, `aria-checked:`, `data-open:`.
- Varianti di ambiente: `dark:`, `rtl:`, `pointer-fine:`, `pointer-coarse:`.
- Container query: `@container` rende una vista un contenitore, e `@md:`, `@max-md:` e `@[480px]:` ne seguono la larghezza anziché quella della finestra.
- Selettori arbitrari come `[&_svg]:size-4` e `has-[>svg]:px-3` corrispondono agli elementi NSGo.
- I ruoli della palette funzionano come colori: `bg-surface`, `hover:bg-surface-hover`, `bg-accent`, `text-text-muted/70`.

## Temi

Un `core.Theme` ha una palette chiara e una scura, un raggio degli angoli e dei font. I ruoli della palette includono `Background`, `Surface`, `Text`, `TextMuted`, `Border`, `Accent` e `Danger`.

```go
theme := core.DefaultTheme()
theme.Light.Accent, theme.Dark.Accent = core.RGB(0xbd481b), core.RGB(0xed986e)
theme.Radius = 10
cx.SetTheme(theme)
```

- `cx.SetTheme` applica un tema a uno scope e a tutto ciò che contiene, così una barra laterale può averne uno suo.
- `core.ParseTheme` legge un file di tema YAML, o le variabili CSS di un tema shadcn/ui.
- `ui.WarmDuskTheme()` è un tema caldo pronto all'uso.
- `theme.Dynamic = true` mostra il tema nei colori dinamici del sistema dove il dispositivo li ha (Material You da Android 12) e segue un nuovo sfondo sul posto; `cx.Env().DynamicColors()` ne legge i ruoli Material 3.
- `theme.Mapped(s)` fa passare ogni colore di un tema per un `core.ColorMap`, così i colori scritti in una palette appaiono in un'altra: `core.NewAnchorScheme` porta i colori scelti sui loro corrispondenti e interpola il resto, mentre `core.OKLCHScheme` e `core.HCTScheme` spostano luminosità, tonalità e croma. `s.Map(c)` trasforma un solo colore.
- `cx.SetAppearance` forza chiaro o scuro; `core.AppearanceSystem` segue il sistema. `cx.Dark()` dice quale è attivo.

## Colori nei componenti

I colori semantici del tema (`core.Color*`, `ui.Color*`, `core.ThemeColor`) sono valori `core.Color` assegnati direttamente ai campi di `Style` (`Background`, `Color`, `BorderColor`, `Hover`, ecc.), così le viste seguono i cambi di tema e aspetto senza `StyleFunc`:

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

- `core.Color*` (`ColorBackground`, `ColorSurface`, `ColorText`, `ColorTextMuted`, `ColorBorder`, `ColorAccent`, `ColorDanger` e altri) e `ui.Color*` (`ColorInset`, `ColorRaised`, `ColorLine`, `ColorFaint`, `ColorCode` e altri) sono valori `core.Color` assegnati direttamente ai campi di `Style`, risolti dalla tavolozza dello scope al commit per temi chiari, scuri e personalizzati senza `StyleFunc`.
- `core.ThemeColor("card")` restituisce un `core.Color` per qualsiasi token in `Palette.Colors` (inclusi i nomi shadcn/ui), e `.Faded(0.15)`, `.WithAlpha`, `.Mix` (`ui.Mix`) e `.Over` si compongono direttamente sui colori semantici.
- Per colori guidati da segnali o disegno su canvas, risolvi i ruoli con `cx.ResolveColor` o leggi `ui.ColorsOf(cx)` (e `ui.TintsOf(cx)`) dentro `StyleFunc` o `Canvas.Draw`.

## Cursori

Lascia stare il puntatore sugli elementi premibili: mantengono la freccia della piattaforma. `Style.Cursor` serve per ciò che la freccia non sa dire, come `core.CursorText` o `core.CursorColResize`. `Style.CursorImage` accetta un'immagine personalizzata su desktop e web, con `Image2x` e `Image3x` per gli schermi ad alta densità. Un PNG, GIF o WebP animato viene riprodotto finché il puntatore resta sulla vista nell'app attiva.
