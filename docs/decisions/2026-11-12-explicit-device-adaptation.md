# Never change control size or presentation implicitly by device

Decided by: ONEO

## Problem

Cross-platform UI controls often use different sizes or presentations on phones versus desktops, such as turning popup menus into bottom sheets or enlarging touch targets. NSH switches some component presentations automatically on touch devices, which makes layout and behavior vary unexpectedly across form factors and embedded hosts.

## Decision

`core` and `base` never change a control's size or presentation by device: `base`'s `Menu`, `ContextMenu`, `Select`, `Combobox`, and `DatePicker` stay popups unless `Presentation` is set to `PresentSheet`, and `dock.Area` stays docked unless `Compact` is set.

All device-responsive sizes, compact sheet forms, and system controls in `ui` are opt-in through `ui.SetAdapt` (`Touch`, `Compact`, `System`), whose zero value keeps one uniform size and form everywhere ([device differences](../architecture/device-differences.md), [themes](../architecture/themes.md#adapting)). Framework code branches automatically only for capabilities an input device lacks—such as fine-pointer hover (`Env.Pointer() == core.PointerFine`), hardware keyboard shortcut hints (`Env.HardwareKeyboard()`), or finger hit slop on 3-point resize handles—and never uses `Env.OS` to exclude the web.

## Alternatives considered

- **Adapt automatically by OS or idiom inside `base` and `ui`.** Reduces one line of root setup for mobile apps, but breaks predictability on tablets with keyboards, Mac-idiom runs, TVs, kiosks, and apps that want desktop density across platforms.
- **Add per-component adaptive flags.** Avoids a subtree context key, but duplicates policy across every control and lets controls drift out of sync when one component grows on touch while another does not.

## Consequences

- Components behave identically across every platform unless the app explicitly enables adaptation, keeping layouts predictable and testable.
- Apps that want mobile touch sizing, compact sheets, or native system controls must opt in via `ui.SetAdapt` (`nsgo init` templates enable `TouchAuto` and `CompactAuto` at the root).
- Reopen if real multi-platform apps show unacceptable boilerplate from `ui.SetAdapt`, or if an open question such as TV control sizing ([ARCHITECTURE.md](../../ARCHITECTURE.md#open-questions)) settles on a new adaptation mode.
