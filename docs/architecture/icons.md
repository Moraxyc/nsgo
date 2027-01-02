# Icons

`core.Icon` draws an SVG as an icon in the text color it inherits, and `icons/lucide` is the bundled Lucide pack. Read this before changing SVG parsing, the icon element or the generated pack.

An icon is a vector element, not an image. On native targets, mini programs, HarmonyOS, and headless `nsgotest`, `core.SVG` turns a document into canvas operations that every backend already replays, avoiding per-platform SVG engines and pixel-density variants.

On the web (`js && wasm && !nsgominiprogram && !nsgoharmony`), `ParseSVG` reads only root `<svg>` metadata without linking `encoding/xml`, and drawing emits a cached `image/svg+xml` blob image (with a `:where(:root)` rule for `currentColor`). SVG files loaded as an `Image` take the image path via `internal/platform/imagedecode` ([images](images.md)).

## SVG documents

`ParseSVG` reads static drawings, icons, logos and illustrations:

| Read | Not read |
| --- | --- |
| `path`, `rect`, `circle`, `ellipse`, `line`, `polyline`, `polygon`, `text` and `tspan` inside `svg`, `g`, `a`, `switch` and `use` (of shapes, groups, text and symbols), root `preserveAspectRatio`, and markers from `marker-start`, `marker-mid`, `marker-end` and, in `style` attributes and style sheets, the `marker` shorthand | A `marker` attribute, which is not a presentation attribute; images, patterns, masks, filters, animations, nested viewports' `viewBox`es |
| `fill`, `stroke`, `stroke-width`, `stroke-linecap`, `stroke-linejoin`, `stroke-dasharray`, `stroke-dashoffset`, `fill-rule`, `clip-rule`, `fill-opacity`, `stroke-opacity`, `color`, `visibility`, `font`, `font-family`, `font-size`, `font-weight`, `font-style`, `font-variant`, `text-anchor`, `dominant-baseline`, `alignment-baseline`, `xml:space`, `white-space`, inherited through groups; `opacity`, `display="none"`, `transform` | `stroke-miterlimit`, `paint-order`, blend modes |
| `none`, `currentColor`, hex, `rgb()`, `rgba()`, `hsl()`, `hsla()`, CSS names, `transparent`; `url(#id)` with a fallback | `var()`, `currentColor` in a gradient stop (black) |
| Linear and radial gradients with `href` inheritance, both units, `gradientTransform` and spread methods; clip paths in user space units | Clip paths in `objectBoundingBox` units; a focal point outside its circle moves onto it, as in SVG 1.1 |
| Presentation attributes, the `style` attribute, and style sheets' type, class and id selectors, a style declaration overriding a presentation attribute, more specific rules overriding less specific ones and the `style` attribute overriding both | Other selectors, at-rules, `!important` |

Parsing reads the document into a tree first so forward references resolve, then records `DrawOp`s in the `viewBox` (color zero for `currentColor`) and `<text>`/`<tspan>` spans in painter's order.

`SVG.Draw`, `Drawing.DrawSVG`, and `Drawing.DrawSVGIn` substitute `currentColor`, fit into the target rectangle by `preserveAspectRatio`, and lay out text spans through the platform `TextEngine` into an immutable `Drawing`. `Icon` and `SVGView` redraw on `FontsChanged` when text is present; `imagedecode` rasterizes paths without text.

- Transforms are baked into coordinates: aligned rects, rounded rects, and circles stay primitives and become curves otherwise; stroke widths scale by the square root of the transform determinant.
- Opacities multiply into each paint's alpha so translucent groups blend overlapping shapes; `currentColor` keeps color zero and fades with `DrawAlpha`.
- Gradients record `DrawFillGradient`/`DrawStrokeGradient` after their mean color fallback so players without gradients still paint the mean color.
- Clip paths record `DrawClip` in a saved state, merging shapes by the nonzero rule.
- Path data supports every SVG 1.1 command; elliptical arcs become cubic curves of at most a quarter turn each.
- Markers draw at start, mid, and end vertices (including inner subpaths and closing segments) using `orient`, `markerUnits`, `refX`/`refY`, `viewBox`, `overflow`, and `context-fill`/`context-stroke` with inherited opacity.
- A rounded `rect` takes elliptical corner radii; only equal radii become one `DrawRoundRect`.
- Unknown elements are skipped, unread paints keep inherited values, and missing gradient references use their fallback or nothing.
- Nesting past 256 elements, rendering over 262,144 (`2^18`) elements from `use`/markers, or recording over two million operations fails; neither `use` nor markers recurse into ancestors.

## Generating assets

`image/svg.Rasterize` takes bytes and exact pixel dimensions so a [Go generator](../public/en/building/configuration.md#generating-png-assets-from-svg) needs neither `core` nor a platform backend. It shares `internal/platform/svgdecode`'s player, size limits, and work budget with `core.RasterizeSVG`.

Unlike `core.RasterizeSVG`, `driver.DrawSVGAsset` validates XML, CSS rules, and styles before recording operations and rejects text and dashed strokes that the rasterizer cannot paint; `core.ParseSVG` remains permissive.

## Icon element

`core.Icon` mounts as a `KindCanvas` view, so no backend knows about icons. It takes the text color of its ancestors and, without a style size, is as high as the inherited font size, as wide as the SVG's aspect ratio makes it. `Measure` sizes it like an image, and `SVG.Draw` fits it into the result.

- Each commit's style resolution writes the inherited color into the icon's signal; a changed color redraws without a relayout.
- `SVGFunc` re-reads a document from a signal, as `Image.SourceFunc` does, so a list's cell follows its row without being rebuilt. A document whose intrinsic size changes marks the icon for layout.
- `SVGView` is the same element sized by the document's `width` and `height`, else its `viewBox`, for an SVG drawn as authored, as NSH's `svg()`.
- `Label` gives the icon the image role and a name for assistive technology; without it the icon is a decoration that technology skips.

## SF Symbols

`Icon.Symbol` (or `SymbolFunc`) shows an SF Symbol natively where the platform implements `driver.Symbols`: macOS's, iOS's (iPadOS and tvOS included) and watchOS's surfaces. Elsewhere, on the web, nothing changes: the icon draws its SVG, and the Apple code is never linked. SF Symbols' license allows them only in apps for Apple platforms, so the fallback is other artwork, never an exported symbol.

- The icon mounts as `KindNative` (`driver.SymbolComponent`) on macOS, iOS, and watchOS with prop `"symbol"` (`driver.SymbolConfig`) and command `"play"` (`Ref.PlaySymbolEffect`), placing inline `Span` attachments on the text baseline.
- Before mounting, `MeasureSymbol` checks system availability and caches results per runtime; missing names fall back to SVG, and `SymbolFunc` switches via `Show`.
- `MeasureSymbol` runs on the engine goroutine using immutable symbol images (`apple.SymbolKit`) inside an autorelease pool, caching natural size and baseline descent by name, size, weight, and scale.
- `apple.SymbolView` (`NSImageView` / `UIImageView`) applies symbol configuration, tint, content transitions, and Symbols framework effects (macOS 14+/iOS 17+, extended on macOS 15+/iOS 18+); older OS versions render static symbols.
- On watchOS, the backend sends `opSymbol` and `opPlaySymbol` to the SwiftUI host, which renders `Image(systemName:variableValue:)` with `withAnimation` transitions and `symbolEffect` modifiers on the watchOS 26 floor.
- An icon's `svg` selector matches a native symbol, so `[&_svg]:size-4` sizes both forms.

## Native tab icons

`mobile.TabBarItem.SVG` records a 24-point drawing (white for `currentColor`) on iOS and Android. On iOS, `UITabBar` tries `Icon` as an SF Symbol first, falling back to a CoreGraphics template `UIImage` (`apple.RasterizeDrawing`). On Android, `TabBar.java` replays canvas ops into a density-scaled `BitmapDrawable` when `Icon` names no drawable.

Platform resource names always take precedence over SVG fallbacks, while `ItemsFunc` and `ShellTab.Icon` keep dynamic icons reactive without recreating unchanged tabs. `TabBarItem.IconColor` keeps an individual tab tinted in its own color (original rendering mode on iOS, `ImageView` tint on Android, canvas on HarmonyOS), extending NSH so standalone cross-platform apps can share one SVG icon set.

## Lucide pack

`icons/lucide` has one accessor per icon of a pinned Lucide release. `upstream.json` records the repository, the full commit and a digest of the license and icons. Each accessor parses its document on first use and returns the same `*core.SVG` afterwards; a zero-value cache keeps unused icons out of package initializers, so a binary carries only the icons it uses.

There is no runtime registry. The exhaustive catalog lives in `icons_gen_test.go`, so the package carries only what an app imports.

Regenerate from the repository root with a clean Lucide checkout at the commit:

```sh
git -C /path/to/lucide checkout <40-character-commit>
go run ./tools/lucidegen -upstream /path/to/lucide -commit <40-character-commit>
```

- The generator requires a clean checkout at exactly that commit, parses every icon with `core.ParseSVG` and rejects any icon that is not 24 by 24.
- It writes `icons/lucide/icons_gen.go`, `icons_gen_test.go`, `LICENSE` and `upstream.json`.
- It reports accessors added and removed. Review removals and renames before accepting an update, since they change the public API.
- `-check` verifies the files without writing them.
- Names are upstream kebab-case in PascalCase; upstream aliases and lab icons are excluded.

The pack keeps Lucide's ISC license and Feather's MIT notice in `icons/lucide/LICENSE`; `NOTICE` records the attribution. Never edit the generated SVG strings: fidelity to upstream is the point.

## Verification

- `go tool nsgo test -run SVG ./internal/driver`, `./internal/platform/imagedecode`, `./image/svg`, and `./icons/lucide` cover parsing, rasterization, asset validation, and the generated Lucide pack.
- `go tool nsgo test -run Symbol ./core` tests symbol layout and fallback; `-target macos`, `ios_simulator`/`tvos_simulator`, and `watchos_simulator` exercise native symbol rendering and gallery inline tests (`TestSymbolInline`, `TestWatchIconPage`).
