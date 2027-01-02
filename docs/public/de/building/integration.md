---
title: Systemintegration
description: Beim Anmelden starten, Dokumente und Links öffnen, Freigaben empfangen, Dateien in QuickLook zeigen und App Clips ausliefern.
group: Erstellen und veröffentlichen
order: 82
---

## Beim Anmelden starten

`desktop.SetLaunchAtLogin(cx, on)` startet die App beim Anmelden, und `desktop.LaunchAtLogin(cx, done)` liest die Einstellung. `desktop.LaunchedAtLogin(cx)` sagt, ob dieser Start vom Anmelden kam, um verborgen zu starten. Flatpak fragt den Nutzer über ein Portal. Ein Snap deklariert die Autostart-Datei selbst:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Ein Flatpak kann die Einstellung standardmäßig nicht lesen: `desktop.LaunchAtLogin` liefert die letzte Antwort des Portals in diesem Lauf und nach einem Neustart false, bis die App sie erneut setzt. Um den Stand des Systems zu lesen, auch nach einer Änderung außerhalb der App, ergänze den Autostart-Ordner in `finish-args` deiner Kopie von `flatpak/<id>.yml`, denn jeder Build schreibt diese Datei neu:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

Das `.flatpak`, das `nsgo build` schreibt, hat diese Berechtigung nicht. Sein Nutzer kann sie mit `flatpak override --user --filesystem=xdg-config/autostart:ro <id>` erteilen.

## Dateitypen

`file_types` registriert die Dokumente, die die App öffnet, auf macOS, Windows, Linux, iOS, Android und HarmonyOS:

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

Die App hört sie mit `desktop.OnOpenFiles`, auch wenn sie schon läuft:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Unter Windows und Linux öffnen sich Dateipfade unter den Startargumenten; `nsgo.LaunchFiles(parse)` lässt eine Kommandozeilen-App entscheiden, welche Argumente Dateien sind.
- iOS, Android und HarmonyOS kopieren Dokumente in temporäre Dateien; verschiebe sie nach `cx.DataDir()`, um sie zu behalten.
- Android wählt Apps nach Medientyp statt nach Endung: Mit einer eigenen Endung wird die App für jede Datei unbekannten Typs angeboten. Nenne `platforms` ohne `android`, um das zu vermeiden.
- `desktop.AddRecentFile` fügt zu Zuletzt geöffnet und der Jump List hinzu.
- `desktop.SetDockMenu` setzt Aktionen auf dem Dock- oder Taskleisten-Icon der App.
- `desktop.SetAppIcon` ändert das Icon der laufenden App im Dock oder auf den Taskleisten-Schaltflächen ihrer Fenster, `nil` stellt das mitgelieferte wieder her; es gilt bis zum Beenden, also beim Start erneut setzen, und unter Linux ist `desktop.CanSetAppIcon` false.

## Links

`url_schemes` gibt der App Links wie `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Auf Telefonen nutze `mobile.OnOpenLinks`.
- Jeder kann einen solchen Link schreiben: Prüfe ihn und frage nach, bevor er etwas ändert.
- Probiere einen mit `xcrun simctl openurl booted myapp://settings` oder `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, oder `app.OpenLinks` in einem Test.
- `app_links` listet HTTPS-Hosts für universelle Links von iOS. Jeder Host muss eine Datei `apple-app-site-association` ausliefern, die die App nennt ([Anleitung von Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` liest den Link, der die App geöffnet hat.

## Android App Links

Dasselbe `app_links` öffnet HTTPS-Links in der Android-App:

```yaml
app_links: [example.com, shop.example.com]
```

Ein Eintrag mit Pfad übernimmt nur diesen Pfad, mit `*` am Ende jeden Pfad, der so beginnt: `example.com/invite`, `example.com/orders/*`. Unter iOS bestimmt die Datei `apple-app-site-association` des Hosts die Pfade.

Jeder Host liefert `/.well-known/assetlinks.json` mit der ID der App und dem Fingerabdruck des Zertifikats aus ([Anleitung von Android](https://developer.android.com/training/app-links/verify-applinks)).

## Eingehende Freigaben unter Android

Liste die Typen, die die App aus dem Teilen-Menü annimmt, und empfange sie dann mit [`mobile.OnShared`](../services.md#links-und-dateien-öffnen):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Eingehende Freigaben unter iOS

`build` fügt eine Share-Erweiterung hinzu, die Geteiltes speichert, damit die App es beim nächsten Öffnen mit `mobile.OnShared` empfängt:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Für eine IPA gib `<id>` und `<id>.share` in ihren Profilen dieselbe App Group.
- iOS erlaubt einer Share-Erweiterung nicht, ihre App zu öffnen. `share_open_app: true` tut es trotzdem, über einen undokumentierten Weg, den die App-Prüfung ablehnen kann.
- Die Wörter der Erweiterung lassen sich [übersetzen](../localization.md#nsgos-eigene-wörter).

## QuickLook-Vorschauen

Auf macOS kann der Finder die Dokumente der App mit NSGo-Views in der Vorschau und als Miniatur zeigen:

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

Das Paket der Vorschau ruft `nsgo.RunQuickLook(Preview)` auf, das den Pfad der Datei bekommt; das der Miniatur ruft `nsgo.RunQuickLookThumbnail(Thumbnail)` auf, das Pfad und Größe bekommt. Beide laufen in der Sandbox, mit Lesezugriff nur auf diese Datei. Miniaturen können keine GPU-Views, Videos oder Webseiten zeichnen.

## App Clips

Ein App Clip ist ein kleiner Teil einer iOS-App, der ohne Installation über einen Link, Code oder NFC-Tag läuft:

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` liest den Link, der ihn geöffnet hat; `mobile.IsAppClip` sagt, ob Code als Clip läuft.
- Der Clip darf bis zu 15 MB groß sein (100 MB ab iOS 17, wenn ihn nur Links öffnen); ein Clip mit `ui` ist etwa 11 MB groß.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` führt ihn allein aus.
- App Clips brauchen ein bezahltes Apple-Developer-Team. Für den App Store signiere den Clip mit `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` empfiehlt die vollständige App.

Um Daten an die vollständige App zu übergeben, teile eine App Group; beide nutzen dann dasselbe `cx.DataDir()` und `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

Siehe `examples/appclip`.

## Widgets und Live Activities

`build` und `dev` kompilieren die Widget-Erweiterung mit dem Swift-Compiler von Xcode. Für eine IPA gib `<id>` und `<id>.widgets` dieselbe App Group und signiere die Erweiterung mit `sign.widgets_profile`. Android braucht nichts weiter. Siehe [Widgets](../widgets.md) und [Live Activities](../live-activities.md).
