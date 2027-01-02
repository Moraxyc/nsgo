# UI, component, and gallery conventions

Design and layout conventions shared across `base`, `ui`, and `examples/gallery`. Read this before adding or modifying a component or gallery demo.

## Layer split and files

`base` holds unstyled controls modeled on `nsh-base` (behavior, state, accessibility, part-by-part styles); `ui` supplies NSGo's styled look ([components](components.md), [themes](themes.md)).

- Keep behavior, state, and accessibility in `base`: when a `ui` component needs behavior `base` lacks, add it to `base` instead of building a second implementation in `ui`. Components with no reusable behavior live whole in `ui`.
- Keep `ui` product-neutral: demo-only helpers stay in `examples/gallery`.
- Keep one component per file named after it (`iconbutton.go`) with its private types and parts; shared helpers get their own file.
- Give complex components their own subpackage (`base/dock`, `ui/chat`), dropping the component name from exported identifiers (`dock.Area`). Packages under `base` share helpers via `base/internal`.

## Props, states, and copy

- Express visual looks (including color) with a component-specific `Variant` type (`ButtonVariant`) whose zero value is the default, never booleans or a shared color enum.
- Most `ui` components have one size. Multi-size controls use `ui.Size` (`Button`, `Tabs`, `Switch`), never `Small` or `Compact` booleans; single-shape scalable controls take `Size` in points (`Avatar`, `AvatarGroup`, `ProgressRing`, `Spinner`, `IconButton`; [variants and sizes](themes.md#variants-and-sizes)).
- Load component-owned copy from package `locales/` catalogs in English and NSGo's supported languages, never string literals ([languages](languages.md)).
- Lists, trees, tables, and sidebars have two looks—default and selected—with no hover or press styling. Only dropdown popup rows (menus, selects) track the pointer.

## Pointer and scrolling

- Keep the platform arrow cursor on pressables on every backend including web; use `Style.Cursor` only for non-arrow semantics (text, resize, scrub) and `Ref.LockPointer` for pointer capture ([native input and desktop web](../decisions/2026-12-09-native-input-and-desktop-web.md)).
- Place scroll bars flush against their container edge: let the scroll view fill its container and apply padding to its content, never around the scroll view.
- Use `Scroll`, `List`, or native platform scrolling so touchpads and touchscreens glide smoothly with platform edge physics rather than stepping offsets from wheel or pointer events ([scrolling](scrolling.md)).

## Gallery demos

- Center playground forms; give unsized forms a centered column. Downward-listing results (such as a command palette) start at the top and fill the stage (`Start`).
- Render numeric knobs as a value to the left of a 180-point slider.
- Style `base` component demos in their simplest form using text color and grays.
- Put knobs for props shared with `base` in `BaseKnobs` (shown above the divider, driving both forms), and keep `ui`-only options in `Knobs` below it.
