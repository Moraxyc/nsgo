---
title: Webansichten, Video und Kamera
description: Webseiten anzeigen, Video abspielen und die Kamera in der App als Vorschau zeigen.
group: Kernkonzepte
order: 25
---

## Webansichten

`core.WebView` zeigt eine Webseite oder HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Hänge eine `core.Ref` an, um `Load`, `Reload`, `GoBack`, `GoForward` und `Evaluate` aufzurufen.
- `OnNavigationStateChange` meldet URL, Titel und Verlauf.
- `UserAgent` ersetzt den User-Agent; `UserAgentSuffix` hängt etwas an.
- `InjectedJavaScriptBeforeContent` führt ein Skript vor den Skripten der Seite aus.
- Eine Ansicht, die ab dem ersten Frame unter `DisplayNone` liegt, wird nicht erstellt und lädt nichts, bis sie zum ersten Mal erscheint; nie geöffnete Tabs kosten so keinen Webprozess. Um die Seite früher zu laden, rufe `Reload` auf ihrer `Ref` auf. Später ausgeblendet läuft sie weiter. Unter Linux wartet die Seite immer auf die Anzeige.
- `RunInBackground` lässt eine Seite unter macOS 14 und iOS 17 oder neuer weiterlaufen, während ihre Ansicht nicht zu sehen ist, etwa in einem verborgenen Fenster. Sonst hält WebKit die Seite samt Timern Minuten nach der letzten Anzeige an, oder Sekunden nach dem Laden, wenn sie nie zu sehen war. Ihre Timer werden trotzdem langsamer, wie in einem Hintergrund-Tab des Browsers, und iOS hält weiterhin die ganze App im Hintergrund an. Windows, Linux, Android und das Web halten eine Seite nicht an, nur weil sie nicht zu sehen ist.

tvOS und Miniprogramme haben keine Webansicht: `cx.Env().HasWebView()` ist dort false, und die View meldet einen Fehler über `OnError`. Zeige auf diesen Zielen etwas anderes.

### Berechtigungen und Grenzen

- **Kamera und Mikrofon**: Setze `Media` auf `core.WebCamera`, `core.WebMicrophone` oder beides und deklariere die Berechtigungen in `nsgo.yaml` ([Berechtigungen](permissions.md)). Im Web kann nur eine Seite einer anderen Website aufnehmen, kein HTML, das ohne Ursprung lädt.
- **Zeigersperre**: Unter macOS, Windows, Linux und im Web kann eine Seite wie im Browser nach einem Klick den Zeiger sperren, etwa für ein Spiel oder einen 3D-Betrachter; Escape gibt ihn frei. Builds für den Mac App Store (`nsgo build -channel store`) und iOS lehnen es ab: WebKit erlaubt es nur über private API, die App Review zurückweisen kann. Auch Androids Webansicht lehnt es ab.
- **Was eine Seite laden darf**: `Subresources` beschränkt Skripte, Bilder und Anfragen, etwa `&core.WebSubresources{Schemes: []string{"data"}}` für HTML, das du nicht geschrieben hast.
- **Wohin eine Seite darf**: `AllowNavigation` hält eine Ansicht auf Hosts wie `[]string{"example.com", "*.example.com"}`: ihre Quelle, `Ref.Load` und die Seiten, zu denen sie auf oberster Ebene navigiert. In einem Bereich mit `Access` schränkt es die Hosts ein, die der Bereich gewährt, und erweitert sie nie; eine leere Liste verweigert jede Webseite. HTML verliert eine Basis-URL, die die Liste auslässt, und wo `WebViewCapabilities().FilterNavigation` false ist (im Web), schlägt eine URL-Quelle mit `core.ErrWebRestrictionUnsupported` sicher fehl, außer die Liste ist `"*"`.
- **Popups**: `OnOpenWindow` erhält Anfragen nach neuen Fenstern; öffne die URL selbst oder ignoriere sie.
- **Vollbild**: Eine Seite oder ein Frame mit `allow="fullscreen"` kann wie im Browser ein Element im Vollbild zeigen, und `OnFullScreenChange` meldet der App Beginn und Ende. macOS und iOS zeigen das Element in einem eigenen Fenster. Unter Windows und Linux wechselt das Fenster der App ins Vollbild, das Element füllt aber nur die Ansicht; lass die Ansicht daher bis zum Ende das Fenster füllen. Unter Android bedeckt das Element das Fenster der Activity bei ausgeblendeten Systemleisten, und „Zurück“ oder das Ausblenden der Ansicht beendet es; eine App, die deine einbettet, braucht dafür keinen Code.
- **Downloads**: `OnDownload` speichert Dateien im Datenordner der App; ohne es werden Downloads abgebrochen.
- **Ton**: `Muted` schaltet die Seite stumm.
- **Telefon-Layout**: `Mobile` zeigt eine Seite auf Desktops so, wie ein Telefon es täte.
- **Entwicklertools**: Außer in Release-Builds von `nsgo build` lassen sich Seiten in den Entwicklertools der Engine öffnen: über Safaris Menü „Entwickler“ ab macOS 13.3 und iOS 16.4, über „Untersuchen“ im Kontextmenü der Seite unter Windows und Linux und über `chrome://inspect` für Android. Setze `Inspectable`, um es auch in einem Release-Build zu erlauben, etwa für Tester.

## Video

`core.Video` spielt eine Datei oder URL im Player der Plattform ab.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` und `Muted` steuern die Wiedergabe; ihre `Func`-Formen folgen Signalen. `OnPlay` und `OnPause` melden die eingebauten Bedienelemente, also halte deinen Zustand synchron.
- `OnLoad` liefert `VideoInfo`, etwa ob sich die Geschwindigkeit ändern lässt.
- `Headers` sendet HTTP-Header wie `Referer`, auf Android, Apple-Plattformen und Linux.
- `AudioSource` spielt auf Apple-Plattformen Ton aus einer separaten Datei.
- Transparentes Video funktioniert mit HEVC-Alpha auf Apple-Plattformen, VP9-Alpha-WebM unter Linux und in unterstützenden Browsern. Wo Alpha nicht erhalten bleibt, bekommt `OnError` einen `*core.MediaError` mit `core.MediaErrorAlphaUnsupported`.

Unter Linux braucht Video die Plug-ins von GStreamer, darunter `scaletempo` für Geschwindigkeitsänderungen und `souphttpsrc` für HTTP.

## Kameravorschau

`core.CameraPreview` zeigt die Live-Kamera in deinem Layout, auf macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` wählt eine der `cx.Env().Cameras()`; leer bedeutet die Standardkamera.
- Sie fragt beim ersten Mal nach der Kameraberechtigung, was `NSCameraUsageDescription` in `apple.info` braucht. Eine Ablehnung erreicht `OnError` mit `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` sagt, ob die Plattform es unterstützt.
