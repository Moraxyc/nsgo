---
title: Stile und Themes
description: Typisierte Stile, Tailwind-Klassen, Zustandsstile sowie helle und dunkle Themes.
group: Kernkonzepte
order: 22
---

## Ein Stil

`core.Style` hält Layout, Aussehen und Text einer Box in einem Go-Wert. Nicht gesetzte Felder bleiben ungesetzt, also lassen sich Stile kombinieren: `Merge` übernimmt nur, was der spätere Stil setzt, und Kinder erben Textfelder.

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

- **Farben**: `core.RGB`, `core.RGBA`, `core.ParseColor` (`currentColor` und `color-mix()` eingeschlossen), `core.CurrentColor`; `core.Transparent` löscht eine.
- **Formen**: Ecken, Rahmen, Umrisse, Schatten und Verläufe, wie in CSS. `BorderCurveContinuous` rundet Ecken wie iOS.
- **Effekte**: Filter, Masken, Mischmodi, 3D-Transformationen und Übergänge.
- **Hintergründe**: `BackdropFilters` macht unscharf, was hinter einer View liegt. `GlassEffect` zeichnet Liquid Glass auf macOS und iOS 26 und eine Nachahmung anderswo.
- `core.Zero` setzt eine Länge auf nichts, über einem Stil, der eine vorgibt.

```go
core.View{Style: core.Style{
	CornerRadii: core.Corners{TopLeft: 28, BottomRight: 28},
	BorderCurve: core.BorderCurveContinuous,
	Shadows:     []core.BoxShadow{core.Ring(1, core.RGBA(0x000000, 0.08)), ui.Shadow(0, 8, 24, -6, ui.Black(0.18))},
}}
```

## Zustände

`Hover`, `Focus`, `Active`, `Selected`, `Checked`, `Disabled` und andere sind Stile, die gelten, solange der Zustand besteht.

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

`Active` folgt einem Druck, also braucht die View einen Druck-Handler. Ein Zustandsstil allein macht eine View weder drückbar noch fokussierbar.

## Klassen

`Class` nimmt Tailwind-CSS-4-Klassen, mit Tailwinds Standard-Theme und -Palette. Eine Klasse wird unter dem Stil zusammengeführt, also gewinnt der Stil.

```go
core.View{Class: "flex items-center gap-3 rounded-xl border border-zinc-200 bg-white p-4 shadow-sm dark:border-zinc-800 dark:bg-zinc-900"}
```

- `ClassFunc` folgt Signalen.
- Zustandsvarianten funktionieren: `hover:`, `checked:`, `group-hover:`, `peer-checked:`, `aria-checked:`, `data-open:`.
- Umgebungsvarianten: `dark:`, `rtl:`, `pointer-fine:`, `pointer-coarse:`.
- Container-Queries: `@container` macht eine View zum Container, und `@md:`, `@max-md:` und `@[480px]:` folgen seiner Breite statt der des Fensters.
- Beliebige Selektoren wie `[&_svg]:size-4` und `has-[>svg]:px-3` treffen NSGo-Elemente.
- Paletten-Rollen funktionieren als Farben: `bg-surface`, `hover:bg-surface-hover`, `bg-accent`, `text-text-muted/70`.

## Themes

Ein `core.Theme` hat eine Palette für hell und eine für dunkel, einen Eckenradius und Schriften. Zu den Rollen der Palette gehören `Background`, `Surface`, `Text`, `TextMuted`, `Border`, `Accent` und `Danger`.

```go
theme := core.DefaultTheme()
theme.Light.Accent, theme.Dark.Accent = core.RGB(0xbd481b), core.RGB(0xed986e)
theme.Radius = 10
cx.SetTheme(theme)
```

- `cx.SetTheme` gibt einem Scope und allem darunter ein Theme, sodass eine Seitenleiste ihr eigenes haben kann.
- `core.ParseTheme` liest eine YAML-Theme-Datei oder die CSS-Variablen eines shadcn/ui-Themes.
- `ui.WarmDuskTheme()` ist ein fertiges warmes Theme.
- `theme.Dynamic = true` zeigt das Theme in den dynamischen Farben des Systems, wo das Gerät sie hat (Material You ab Android 12), und folgt einem neuen Hintergrundbild an Ort und Stelle; `cx.Env().DynamicColors()` liest ihre Material-3-Rollen.
- `theme.Mapped(s)` führt jede Farbe eines Themes durch ein `core.ColorMap`, sodass in einer Palette geschriebene Farben in einer anderen erscheinen: `core.NewAnchorScheme` bildet gewählte Farben auf ihre Gegenstücke ab und interpoliert den Rest, `core.OKLCHScheme` und `core.HCTScheme` verschieben Helligkeit, Farbton und Chroma. `s.Map(c)` bildet eine einzelne Farbe ab.
- `cx.SetAppearance` erzwingt hell oder dunkel; `core.AppearanceSystem` folgt dem System. `cx.Dark()` sagt, welches angezeigt wird.

## Farben in Komponenten

Semantische Theme-Farben (`core.Color*`, `ui.Color*`, `core.ThemeColor`) sind `core.Color`-Werte, die direkt in `Style`-Feldern (`Background`, `Color`, `BorderColor`, `Hover` usw.) stehen, damit Views Theme- und Erscheinungsbildwechseln ohne `StyleFunc` folgen:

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

- `core.Color*` (`ColorBackground`, `ColorSurface`, `ColorText`, `ColorTextMuted`, `ColorBorder`, `ColorAccent`, `ColorDanger` und weitere) sowie `ui.Color*` (`ColorInset`, `ColorRaised`, `ColorLine`, `ColorFaint`, `ColorCode` und weitere) sind `core.Color`-Werte, die direkt in `Style`-Feldern stehen und beim Commit aus der Palette des Scopes für helle, dunkle und eigene Themes ohne `StyleFunc` aufgelöst werden.
- `core.ThemeColor("card")` gibt ein `core.Color` für jedes `Palette.Colors`-Token zurück (einschließlich shadcn/ui-Namen), und `.Faded(0.15)`, `.WithAlpha`, `.Mix` (`ui.Mix`) sowie `.Over` lassen sich direkt auf semantischen Farben kombinieren.
- Für signalgesteuerte Farben oder das Zeichnen auf einer Canvas löse Rollen mit `cx.ResolveColor` auf oder lies `ui.ColorsOf(cx)` (und `ui.TintsOf(cx)`) in `StyleFunc` oder `Canvas.Draw`.

## Zeiger

Lass den Zeiger auf drückbaren Elementen in Ruhe: Sie behalten den Pfeil der Plattform. `Style.Cursor` ist für das, was der Pfeil nicht ausdrücken kann, etwa `core.CursorText` oder `core.CursorColResize`. `Style.CursorImage` nimmt auf Desktops und im Web ein eigenes Bild, mit `Image2x` und `Image3x` für hochauflösende Displays. Ein animiertes PNG, GIF oder WebP läuft, solange der Zeiger in der aktiven App auf der View steht.
