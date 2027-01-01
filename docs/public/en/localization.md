---
title: Localization
description: Translate an app's messages and follow the language it shows.
group: Core concepts
order: 33
---

## Messages

Put a YAML file per language in `locales/` beside `nsgo.yaml`, in ICU MessageFormat:

```yaml
greeting: Hello, {name}!
appName:
  message: Hello
  description: The app's name, for translators.
```

`dev`, `build` and `test` turn each message into a Go function, such as `locales.Greeting(cx, "Ada")`, which follows the app's language as it changes. `nsgo i18n` does only that step.

- Messages format plurals, numbers and dates: `{d, date, medium}`.
- A `description` helps translators.
- `appName` names the app in each language; a key such as `NSCameraUsageDescription` translates that permission text ([permissions](permissions.md#usage-descriptions)).

## The language

`cx.SetLocale("de")` picks a language, and right-to-left languages flip the layout. `cx.SetLocale("")` follows the system again.

To find untranslated or cut-off text, run a pseudo-locale:

```sh
nsgo dev -lang en-XA
```

Any build takes `--nsgo-lang=en-XA` too.

## Before the app runs

`core.SystemLocale()` returns the user's locale without a `Scope`, the tag `cx.Env().Locale()` starts with, so a command line handled in `main` or an error shown when starting fails speaks the same language as the window:

```go
func main() {
	if len(os.Args) > 1 {
		fmt.Println(locales.In(core.SystemLocale()).Usage())
		return
	}
	nsgo.Run(app)
}
```

- It opens no window, and works in a process that never calls `nsgo.Run`.
- On macOS it follows the language the user chose for this app in System Settings when the command runs from the app's bundle, as `MyApp.app/Contents/MacOS/myapp` does.
- It is empty on Android, HarmonyOS and mini programs, whose runtime tells the locale once the app runs. `In("")` gives the messages of the catalog's source language.
- It ignores `cx.SetLocale` and `--nsgo-lang`; in a running app, read `cx.Env().Locale()`.

## Loading translations at runtime

To merge a downloaded language pack or partial override into one running window without affecting other windows or remounting views, call `Catalog.Merge` with that window's `cx`:

```go
err := locales.Catalog.Merge(cx, "fr", map[string]string{
	"greeting": "Salut, {name} !",
})
```

- Existing keys update in place while unaffected messages and form state stay intact.
- Validation is atomic: an unknown key, invalid ICU MessageFormat syntax, or incompatible placeholder returns an error without applying any entry.
- Read `locales.Catalog.LanguagesFor(cx)` to build a reactive language picker that includes newly loaded locales immediately, and `locales.For(cx).In(lang)` to look up a language's messages with that surface's runtime overrides and CLDR fallback order.

## Weeks, times and measures

`i18n.Regional(cx)` gives the user's first day of the week, short date pattern, 12- or 24-hour clock, and units. Date pickers and time fields follow the week and clock settings. `cx.Env().LocaleSettings().ShortDatePattern` is a Unicode date pattern such as `M/d/yy`, or empty when unavailable. `i18n.Regional(cx).ShortDatePattern` falls back to the locale's CLDR pattern. `i18n.RegionalOf(lang)` gives a language's defaults. `i18n.FormatNumberWith` formats numbers with explicit fraction or significant digits, rounding priority, `StripIfInteger`, and `SignDisplay`. `i18n.FormatUnit(lang, 3, "hour", i18n.LongWidth)` writes "3 hours" in the language's words, `i18n.FormatRelativeTime(lang, -1, i18n.Days, i18n.RelativeOptions{Named: true})` writes "yesterday", and `i18n.FormatList(lang, items, i18n.Conjunction, i18n.ShortWidth)` joins a list, each in long, short or narrow words. An app links the data of only the formats it uses. `slices.SortFunc(names, i18n.NewCollator(lang, i18n.CollateOptions{Numeric: true}).Compare)` sorts strings as the language does: accents and case after letters, Swedish å ä ö after z, "file 2" before "file 10".

## NSGo's own words

NSGo's own catalogs ship English (`en`), Japanese (`ja`), Simplified Chinese (`zh-Hans`) and Traditional Chinese (`zh-Hant`). For another language, add a key naming the package, such as `github.com/nsgo-dev/nsgo/base/locales`, with its messages in your file. `nsgo` warns when a dependency lacks one of your languages; `i18n: { coverage: off }` in `nsgo.yaml` turns that off.
