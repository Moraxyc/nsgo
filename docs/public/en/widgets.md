---
title: Widgets
description: Show the app's views on the Home Screen, the Lock Screen, the Mac's desktop and Android's launcher.
group: Platform features
order: 74
---

Widgets show a glance of the app, whether it runs or not, on iPhone, iPad, Mac and Android.

## A kind of widget

Declare each kind in `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` compiles the Apple widget extension with Xcode's Swift compiler; Android draws the same content as App Widgets. `name` and `description` can be catalog keys, to translate them. An iOS `-embed` build leaves the extension for the host's Xcode project to sign ([embedding](embedding.md#ios-and-tvos)).

A Mac App Store build needs `apple.app_group` and the profiles `sign.macos_profile` and `sign.widgets_profile` ([stores](building/stores.md)).

## A timeline

`widget.Update` sets what a kind shows, as entries the system switches between at their dates, without the app:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- A zero `Date` means now.
- `Entry.Families` gives a family its own view, `Entry.FamilyBackgrounds` gives a family its own background in place of `Entry.Background`, and `Entry.URL` opens the app on a tap.
- In the background, iOS allows a few dozen updates a day.
- `widget.Available` says whether widgets work; it can run before `nsgo.Run`.

## Configurable widgets

A kind with `parameters` lets the user pick, for each widget, what it shows, such as one account of several, as they add or edit it:

```yaml
widgets:
  - kind: account
    name: Account
    parameters:
      - name: account
        title: Account   # a catalog key or text; the name when empty
```

The app sets each parameter's options, and publishes a timeline for each configuration a widget may show:

```go
var options []widget.Option
for _, a := range accounts {
	options = append(options, widget.Option{ID: a.ID, Title: a.Name})
	widget.UpdateConfigured("account", widget.Configuration{"account": a.ID}, entryFor(a))
}
err := widget.SetOptions("account", "account", options...)
```

- The system's editor lists the options set last, without the app; a new widget shows the first.
- A widget shows its configuration's timeline, else the kind's from `widget.Update`.
- `UpdateConfigured` without entries removes a configuration's timeline.
- iOS 17 and macOS 14 configure widgets; on earlier systems they show the kind's timeline. Android's launcher asks as the widget is added, and from Android 12 when it is reconfigured.
- Before Android 12 a placed widget cannot be reconfigured: when no parameter has options yet, the widget is not added and the app opens, so set options at launch.
- On iOS 15-16 and macOS 11-13 a kind with parameters registers under another name. Adding `parameters` to a kind that is already shipping removes the widgets users placed there, and widgets placed there must be added again after the upgrade to iOS 17 or macOS 14.

With many options, publish only the configurations in use. `widget.Placements` asks the system for the widgets the user has placed, each with its kind and configuration:

```go
go func() {
	placed, err := widget.Placements(ctx)
	if err != nil {
		return // no widgets here, or the system did not answer
	}
	for _, p := range placed {
		if p.Kind == "account" && p.Configuration != nil {
			widget.UpdateConfigured(p.Kind, p.Configuration, entryForID(p.Configuration["account"]))
		}
	}
}()
```

- It waits for the system, so call it from a goroutine of its own, as the app starts and as it comes back to the foreground: nothing tells the app when the user places or edits a widget.
- On Apple platforms a new widget has the first option, and reports it. Keep that option's timeline published too, for widgets added before the app asks again.
- After an edit, Apple platforms also list the widget's earlier configuration for a while, up to a minute or more.
- Elsewhere than macOS, iOS and Android it reports `widget.ErrUnsupported`.

## Views

Widget views lay out as SwiftUI does: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` and `Date`, whose `Timer` and `Relative` formats count by themselves:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` and `Accent` follow the appearance. Give `Image` a `DarkData` or `DarkFile` for a second picture in dark mode, switched automatically without the app running. On iOS 18 and macOS 15 and later, set `Image.AccentedRendering` to `widget.Accented`, `widget.Desaturated`, `widget.AccentedDesaturated` or `widget.FullColor` to control how it renders on tinted and clear Home Screens; Android and earlier Apple systems ignore it.

On iOS 17 and macOS 14 and later, set `Symbol.Effect` to `widget.Pulse`, `widget.VariableColor`, `widget.Bounce` or `widget.Replace`. Bounce and Replace act when the symbol name changes. The system decides when to animate.

Set `Text.Transition` or `Date.Transition` to `widget.NumericText` for changing digits. Use `widget.Interpolate` for changes in color or size when the displayed string stays the same. If the string changes, SwiftUI uses an opacity transition instead.

To fill a bar or ring as time passes, give `Progress` or `Gauge` a `Start` and an `End` (`time.Time`). On iOS 16.1 and macOS 13 and later, the system advances it without new entries. Android, older systems and missing or reversed intervals use `Value`.

## Buttons

`widget.Button` runs `widget.OnAction` without opening the app, on Android and on iOS 17 and macOS 14 and later. Register the handler in `main`, before `nsgo.Run`, and call `widget.Update` before it returns:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

The launcher picks a family from the widget's size. Links open the app through a scheme in `url_schemes`. Future entries may arrive late in the background. A `Timer` keeps its font's weight, design and italics, but Android has no rounded design, and before Android 12 weights 200, 600 and 800 show as the nearest one its font has. Apple licenses its symbols for its own platforms alone, so give each `Symbol` an `SVG` to draw here, such as `lucide.Droplet()`: its `currentColor` takes the style's color, and its own colors stay. Without one, a few simple names, such as `plus`, show a character, and any other draws nothing and logs a warning. An `-embed` AAR carries the widgets too, so a Gradle host gets them with Play Billing ([embedding](embedding.md#android)). A button's press starts the app in the background, without its views, when it does not run. Android may end it soon after the handler returns, so keep what the handler changes in a file, such as under `core.AppDirs(id).Data`. Presses can arrive late while the user restricts the app's battery use, and after a force stop buttons do nothing until the app is opened.
