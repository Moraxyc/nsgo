---
title: Styles and themes
description: Typed styles, Tailwind classes, state styles, and light and dark themes.
group: Core concepts
order: 22
---

## A style

`core.Style` holds a box's layout, look and text in one Go value. Unset fields stay unset, so styles combine: `Merge` takes only what the later style sets, and children inherit text fields.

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

- **Colors**: `core.RGB`, `core.RGBA`, `core.ParseColor` (`currentColor` and `color-mix()` included), `core.CurrentColor`; `core.Transparent` clears one.
- **Shapes**: corners, borders, outlines, shadows and gradients, as in CSS. `BorderCurveContinuous` rounds corners as iOS does. `BackgroundClipText` (Tailwind `bg-clip-text`) clips `Background` and `Gradients` to the glyphs of a `Text` view; with `Transparent` text a gradient colors the text. It applies to `Text` views only (on non-`Text` views, the background and gradients draw nothing rather than clipping onto descendant text). The web, mini programs, Apple platforms, Linux, Windows and Android draw the background and every gradient layer inside the glyphs; HarmonyOS and the terminal keep the box.
- **Effects**: filters, masks, blend modes, 3D transforms and transitions.
- **Backdrops**: `BackdropFilters` blurs what is behind a view; `BackdropMaterial` picks an iOS or macOS system material (blending behind transparent windows, panels and anchored overlay panels on macOS); popups shown past their window on Windows 11 (while transparency effects are on and the GPU can draw them) and on Linux compositors that blur behind popups (such as KWin) draw the system's blur of what is behind them for any material but `BackdropUltraThin`, and `Env.PopupMaterials` reports where popups draw one, which `ui`'s menus and popovers follow. `GlassEffect` draws Liquid Glass on macOS and iOS 26 and a refractive shader on Android 13 or later. `GlassRegular` diffuses more of the backdrop than `GlassClear`. Set `GlassInteractive` for press feedback on macOS 27, iOS 26 and Android 13 or later. Supply a blur in `BackdropFilters` for Android 12.
- `core.Zero` sets a length to nothing over a style that gives one.

```go
core.View{Style: core.Style{
	CornerRadii: core.Corners{TopLeft: 28, BottomRight: 28},
	BorderCurve: core.BorderCurveContinuous,
	Shadows:     []core.BoxShadow{core.Ring(1, core.RGBA(0x000000, 0.08)), ui.Shadow(0, 8, 24, -6, ui.Black(0.18))},
}}
```

## States

`Hover`, `Focus`, `Active`, `Selected`, `Checked`, `Disabled` and others are styles that apply while the state holds.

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

`Active` follows a press, so the view needs a press handler. A state style alone does not make a view pressable or focusable.

## Classes

`Class` takes Tailwind CSS 4 classes, with Tailwind's default theme and palette. A class merges under the style, so the style wins.

```go
core.View{Class: "flex items-center gap-3 rounded-xl border border-zinc-200 bg-white p-4 shadow-sm dark:border-zinc-800 dark:bg-zinc-900"}
```

- `ClassFunc` follows signals.
- State variants work: `hover:`, `checked:`, `group-hover:`, `peer-checked:`, `aria-checked:`, `data-open:`.
- Environment variants: `dark:`, `rtl:`, `pointer-fine:`, `pointer-coarse:`.
- Container queries: `@container` makes a view a container, and `@md:`, `@max-md:` and `@[480px]:` follow its width rather than the window's.
- Arbitrary selectors such as `[&_svg]:size-4` and `has-[>svg]:px-3` match NSGo elements.
- Palette roles work as colors: `bg-surface`, `hover:bg-surface-hover`, `bg-accent`, `text-text-muted/70`.
- Theme step tokens override named scales: `radius-<step>` drives `rounded-<step>` (bare `rounded` reads `radius-sm`), `text-<step>` and `text-<step>--line-height` drive `text-<step>` (a unit sets points, a unitless value a multiple), and `font-(number:--font-weight-*)` reads numeric weight tokens.
- Arbitrary transition property lists work: `transition-[transform,box-shadow]`, `transition-[clip-path]`, `transition-[filter]`, `transition-[none]`.

## Themes

A `core.Theme` has a palette for light and one for dark, a corner radius and fonts. The palette's roles include `Background`, `Surface`, `Text`, `TextMuted`, `Border`, `Accent` and `Danger`.

```go
theme := core.DefaultTheme()
theme.Light.Accent, theme.Dark.Accent = core.RGB(0xbd481b), core.RGB(0xed986e)
theme.Radius = 10
cx.SetTheme(theme)
```

- `cx.SetTheme` themes a scope and everything under it, so a sidebar can have its own.
- `core.ParseTheme` reads a YAML theme file or a shadcn/ui theme's CSS variables, including `calc()`, `min()`, `max()`, `clamp()`, `font-weight-*` numbers and a `syntax` group (`comment`, `keyword`, `string`, `number`, `title`, `attribute`, `type`, `operator`) that colors `TextView` code blocks, `Editor` and `DiffView`.
- `ui.WarmDuskTheme()` is a ready-made warm theme.
- `core.SystemFonts()` lists the installed font families with whether each is monospace and has Latin letters on Apple platforms, Linux and Windows; elsewhere it returns nil.
- Without an explicit `cx.SetTheme`, `core.DefaultTheme` adopts the system accent on Linux, macOS, Windows, iOS, Android 12 and later, HarmonyOS, and browsers that expose CSS `AccentColor`. `cx.Env().AccentColor()` reports the color, or `0` when unavailable. The default theme keeps its blue in that case.
- `theme.Dynamic = true` shows the theme in the system's dynamic colors where the device has them, Material You's on Android 12 and later, and follows a new wallpaper in place; `cx.Env().DynamicColors()` reads their Material 3 roles.
- `theme.Mapped(s)` passes every color of a theme through a `core.ColorMap`, so colors written in one palette show in another: `core.NewAnchorScheme` maps chosen colors onto their counterparts and blends the rest, while `core.OKLCHScheme` and `core.HCTScheme` shift lightness, hue and chroma. `s.Map(c)` maps one color.
- `cx.SetAppearance` forces light or dark; `core.AppearanceSystem` follows the system. `cx.Dark()` says which shows.

## Colors in components

Semantic theme colors (`core.Color*`, `ui.Color*`, `core.ThemeColor`) are `core.Color` values placed directly in `Style` fields (`Background`, `Color`, `BorderColor`, `Hover`, etc.), so views follow theme and appearance changes without `StyleFunc`:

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

- `core.Color*` (`ColorBackground`, `ColorSurface`, `ColorText`, `ColorTextMuted`, `ColorBorder`, `ColorAccent`, `ColorDanger` and others) and `ui.Color*` (`ColorInset`, `ColorRaised`, `ColorLine`, `ColorFaint`, `ColorCode` and others) are `core.Color` values placed directly in `Style` fields, resolving from the scope's palette at commit time across light, dark and custom themes without `StyleFunc`.
- `core.ThemeColor("card")` returns a `core.Color` for any `Palette.Colors` token (including shadcn/ui names), and `.Faded(0.15)`, `.WithAlpha`, `.Mix` (`ui.Mix`) and `.Over` compose directly on semantic colors.
- For signal-driven colors or canvas drawing, resolve roles with `cx.ResolveColor` or read `ui.ColorsOf(cx)` (and `ui.TintsOf(cx)`) inside `StyleFunc` or `Canvas.Draw`.

## Cursors

Leave the pointer alone on pressables: they keep the platform's arrow. `Style.Cursor` is for what the arrow cannot say, such as `core.CursorText` or `core.CursorColResize`. `Style.CursorImage` takes a custom image on desktops and the web, with `Image2x` and `Image3x` for dense displays. An animated PNG, GIF or WebP plays while the pointer rests on the view in the active app.
