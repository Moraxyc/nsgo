---
title: Widgets
description: Die Views der App auf dem Home-Bildschirm, dem Sperrbildschirm, dem Mac-Schreibtisch und dem Android-Launcher zeigen.
group: Plattformfunktionen
order: 74
---

Widgets zeigen einen Blick auf die App, ob sie läuft oder nicht, auf iPhone, iPad, Mac und Android.

## Eine Widget-Art

Deklariere jede Art in `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` kompiliert die Apple-Widget-Erweiterung mit dem Swift-Compiler von Xcode; Android zeichnet denselben Inhalt als App Widgets. `name` und `description` können Katalogschlüssel sein, um sie zu übersetzen. Bei einem iOS-`-embed`-Build signiert das Xcode-Projekt des Hosts die Erweiterung ([Einbetten](embedding.md#ios-und-tvos)).

Ein Mac-App-Store-Build braucht `apple.app_group` und die Profile `sign.macos_profile` und `sign.widgets_profile` ([Stores](building/stores.md)).

## Eine Zeitleiste

`widget.Update` legt fest, was eine Art zeigt, als Einträge, zwischen denen das System zu ihren Daten wechselt, ohne die App:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Ein `Date` mit Nullwert bedeutet jetzt.
- `Entry.Families` gibt einer Familie eine eigene View; `Entry.URL` öffnet die App beim Tippen.
- Im Hintergrund erlaubt iOS einige Dutzend Updates pro Tag.
- `widget.Available` sagt, ob Widgets funktionieren; es kann vor `nsgo.Run` laufen.

## Views

Widget-Views ordnen sich wie in SwiftUI an: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` und `Date`, dessen Formate `Timer` und `Relative` von selbst zählen:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` und `Accent` folgen dem Erscheinungsbild.

## Buttons

`widget.Button` führt `widget.OnAction` aus, ohne die App zu öffnen, auf Android sowie auf iOS 17 und macOS 14 und neuer. Registriere den Handler in `main`, vor `nsgo.Run`, und rufe `widget.Update` auf, bevor er zurückkehrt:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Der Launcher wählt eine Familie nach der Größe des Widgets. Links öffnen die App über ein Schema in `url_schemes`. Künftige Einträge können im Hintergrund verspätet ankommen. Ein `Timer` behält Stärke, Design und Kursivschrift seiner Schrift; Android hat aber kein gerundetes Design, und vor Android 12 erscheinen die Stärken 200, 600 und 800 als die nächstliegende der Systemschrift. Apple lizenziert seine Symbole nur für die eigenen Plattformen, also gib jedem `Symbol` ein `SVG`, das hier gezeichnet wird, etwa `lucide.Droplet()`: Sein `currentColor` nimmt die Farbe des Stils an, eigene Farben bleiben. Ohne `SVG` zeigen einige einfache Namen wie `plus` ein Zeichen; jeder andere zeichnet nichts und protokolliert eine Warnung. Ein `-embed`-AAR bringt die Widgets mit, sodass ein Gradle-Host sie neben Play Billing bekommt ([Einbetten](embedding.md#android)). Läuft die App nicht, startet ein Tippen auf einen Button sie im Hintergrund, ohne ihre Views. Android kann sie bald nach dem Ende des Handlers beenden, also sichere dessen Änderungen in einer Datei, etwa unter `core.AppDirs(id).Data`. Schränkt der Nutzer den Akkuverbrauch der App ein, kann das Tippen verspätet ankommen, und nach einem erzwungenen Beenden tun Buttons nichts, bis die App geöffnet wird.
