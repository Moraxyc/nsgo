---
title: Ausführen und Debuggen
description: Eine App überall mit Hot Reload ausführen und ihre Fehler, Updates, ihr Layout und ihre Geschwindigkeit untersuchen.
group: Toolchain
order: 55
---

## Ausführen

```sh
nsgo dev
```

`dev` baut und öffnet die App und baut sie bei jedem Speichern neu und startet sie neu. Innerhalb einer Sitzung behält das Fenster Größe, Vollbild und, außer unter Wayland, seinen Platz, und Navigationsstapel behalten ihre Seiten; `core.DevKeep` behält anderen Zustand über Neustarts hinweg.

Starte sie anderswo mit `-target` und wähle ein Gerät mit `-device`:

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # in the browser, at the address it prints, on -port (8080 by default)
nsgo dev -target ios_simulator      # in the iOS simulator
nsgo dev -target ios                # on the connected iPhone, signed by Xcode
nsgo dev -target tvos_simulator     # in the Apple TV simulator
nsgo dev -target watchos_simulator  # in the Apple Watch simulator
nsgo dev -target android            # on a connected device or emulator, over adb
nsgo dev -target miniprogram_wechat # in WeChat DevTools (also _qq, _alipay, _douyin)
```

`-h` listet jedes Flag. `-host 127.0.0.1` hält den Dev-Server aus dem Netzwerk heraus. Argumente nach `--` erhält eine Desktop- oder Terminal-App bei jedem Start nach den Flags der Engine: `nsgo dev -- notes.md --port 42`.

Für schnellere Schleifen: Ein Neubau für den iOS-Simulator ersetzt nur die ausführbare Datei, und `-target android -android-host` führt Go auf deinem Rechner aus, während die UI auf dem Telefon läuft.

### Dienste

`dev.services` startet Prozesse neben der App, etwa eine Datenbank und deinen Server, wartet, bis jeder bereit ist, und stoppt sie, wenn `dev` endet:

```yaml
dev:
  services:
    - name: db
      run: docker compose up db              # sh -c, or cmd /C on Windows, in the project's directory
      ready: 127.0.0.1:5432                  # a host:port that accepts TCP, or an http(s) URL answering below 400
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [api, server, cmd/server]       # restarts this service alone when their Go or YAML files change
  env:
    SERVER_URL: http://localhost:8080
```

- `watch` startet einen Dienst neu, wenn sich seine Dateien ändern.
- `dev.env` wird auf diesem Rechner der Umgebung der App hinzugefügt.
- `-services=false` überspringt sie.

## Go-Debugger

Lege [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) als `dlv` in den `PATH`, dann:

```sh
nsgo dev -target native -debug
```

Verbinde deinen Editor mit dem Port, den Delve ausgibt. In VS Code:

```json
{
  "name": "Attach to NSGo",
  "type": "go",
  "request": "attach",
  "mode": "remote",
  "debugAdapter": "dlv-dap",
  "host": "127.0.0.1",
  "port": 40000
}
```

In GoLand nutze eine **Go Remote**-Konfiguration. Verbinde dich nach jedem Neubau erneut. Funktioniert auf Desktops.

## Komponentenvorschauen

Schreibe `PreviewXxx`-Funktionen hinter dem Build-Tag `nsgopreview`:

```go
//go:build nsgopreview

package components

import "github.com/nsgo-dev/nsgo/core"

func PreviewEmpty(cx *core.Scope) core.Node {
    return core.Text{Content: "No items"}
}
```

```sh
nsgo dev -preview ./components
nsgo dev -target web -preview ./components
```

Wähle Testdaten, eine Sprache, hell oder dunkel, eine Größe und eine Richtung. Speichern behält deine Wahl. Das Tag hält Vorschauen aus Release-Builds heraus.

## Fehler

Ein fehlgeschlagener Build oder ein Panic beim Rendern erscheint über der App, mit Buttons zum Kopieren und erneuten Bauen. Befehl+R (anderswo Strg+R) baut jederzeit neu. Die Ausgabe von `log.Print` erscheint im Terminal.

`nsgo check` prüft die App, überprüft Kataloge, warnt vor unbekannten statischen Tailwind-Klassen und warnt, wenn Code eine ungeschützte NSGo-API verwendet, die auf einem in `nsgo.yaml` deklarierten (oder an `-target` übergebenen) Ziel als nicht unterstützt oder teilweise unterstützt markiert ist; sichere beabsichtigte Verwendungen mit Go-Build-Tags, Laufzeitprüfungen (etwa `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` oder `core.Show`) oder einem Kommentar `// nsgo:allow-capability` ab. Mehrere Pfade vor seinen Flags (jeweils ein Verzeichnis oder ein `dir/...`-Baum) werden gemeinsam geprüft, wenn sie ein Modul teilen, andernfalls nacheinander. `-target all` prüft jede Plattform von einem Mac aus, und `-format json` gibt alle Fehler und Warnungen als ein einzelnes JSON-Dokument auf stdout aus (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`), während Fortschrittszeilen auf stderr bleiben.

### Logs paketierter Apple-Apps

Auf Apple-Plattformen schreibt der Go-Logger ins vereinheitlichte Log. Filtere in der Konsole nach der Bundle-ID, oder:

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Halte Geheimnisse aus Logs heraus: Sie sind öffentlich.

### Webansichten unter Linux

Unter Ubuntu 24.04 und neuer kann AppArmor die Sandbox von WebKitGTK stoppen, und Webansichten zeigen einen Platzhalter. Nutze das bubblewrap-Profil deiner Distribution, etwa `bwrap-userns-restrict`, oder lass einen Administrator eines laden ([ein Beispiel](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Für lokale Entwicklung mit ausschließlich vertrauenswürdigen Seiten schaltet `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` die Sandbox ab.

## DevTools

```sh
nsgo dev -devtools
```

DevTools öffnen sich im Browser, für jedes Ziel, auch Telefone:

- **Elements**: der View-Baum, mit Komponente, Quellzeile, Test-Selektor, Stil und Box jeder View. **Pick** findet eine View, indem man sie drückt.
- **State**: deine Signale und ihre Werte, bearbeitbar.
- **Profiler**: die Zeit jedes Updates und die Zeilen, die es auslösten.
- **Causal**: welche Schreibvorgänge welche Berechnungen ausführten.
- **Recorder**: macht aus deinen Aktionen einen `nsgotest`-Test.
- **Highlight updates** und **Layout**: wie `-highlight` und `-layout` unten.

DevTools brauchen das Token in der Adresse, die `nsgo dev` ausgibt, damit andere in deinem Netzwerk sie nicht erreichen.

## Updates

```sh
nsgo dev -highlight
```

`-highlight` umrandet jede View, die ein Update ändert, sodass zu weite Neuzeichnungen auffallen.

```sh
nsgo dev -trace
```

`-trace` gibt jedes Update aus: die geänderten Views und die Zeilen deines Codes, die es auslösten.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Viele Schreibvorgänge aus einer Zeile? Bündle sie mit `cx.Batch`. `nsgo test -trace` gibt dasselbe in Tests aus.

## Laufzeitprofile

Erfasse CPU, Heap oder einen Ausführungs-Trace der laufenden App:

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` und `-profile trace` funktionieren genauso; öffne die Dateien mit `go tool pprof` oder `go tool trace`.

## Layout

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` umrandet Rahmen, Innen- und Außenabstand jeder View, und `grid` zeichnet ein Raster. Eine Anzeige zeigt die Fenstergröße, und ihr Lineal misst zwischen zwei Punkten. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) schaltet es um.

## Geschwindigkeit

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` zeigt Frame- und Update-Zeiten. Miss mit `-release`, das wie `nsgo build` baut.

Für die Startzeit ziehe `core.ProcessStart()` vom Zeitpunkt ab, an dem dein erster Frame erscheint.

## Sprachen und Erscheinungsbild

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Siehe [Lokalisierung](localization.md).

## Agenten

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` lässt einen KI-Agenten die laufende App wie ein Mensch bedienen: Fenster auflisten, lesen, was angezeigt wird, drücken, tippen, scrollen, ziehen und Screenshots machen. Agenten verbinden sich über MCP mit `nsgo mcp`:

```sh
claude mcp add nsgo -- nsgo mcp
```

Views werden mit [Test-Selektoren](testing.md#ein-test) benannt. Nur Tools auf diesem Rechner mit dem Token in `.nsgo/automation.yaml` können sich verbinden.

### Einen Test aufzeichnen

Ein Agent kann seine Aktionen in einen Test verwandeln: `record` auf dem ersten Bildschirm, die Schritte ausführen, dann `export` in eine `_test.go`-Datei. `nsgo test` spielt ihn ohne den Agenten ab:

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Von der App definierte MCP-Tools

`automation.Register` gibt Agenten ein Tool deiner App:

```go
import (
    "context"
    "encoding/json"

    "github.com/nsgo-dev/nsgo/automation"
    "github.com/nsgo-dev/nsgo/core"
)

func registerSceneTool(cx *core.Scope, sceneID *core.Signal[string]) error {
    return automation.Register(cx, automation.Tool{
        Name:        "current_scene",
        Description: "Read the ID of the active scene",
        InputSchema: json.RawMessage(`{"type":"object"}`),
        Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
            return map[string]string{"id": sceneID.Get()}, nil
        },
    })
}
```

Für ein Ergebnis, das später kommt, nutze `Start` und rufe `reply` einmal auf:

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Tools gibt es nur in `dev -automation` und in Tests. In Tests rufe sie mit `automation.Call` auf.

## Flags jedes Builds

Jeder Build, auch paketierte, nimmt diese Flags:

| Flag | Wirkung |
| --- | --- |
| `--nsgo-fps` | Zeigt den Leistungsmonitor |
| `--nsgo-lang=zh-Hans` | Startet in einer Sprache |
| `--nsgo-appearance=dark` | Startet `light`, `dark` oder `system` |
| `--nsgo-os=ios` | Führt einen Web-Build als andere Plattform aus, um ihr Layout vorab zu sehen |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Im Web stehen sie in der Query: `?nsgo-fps&nsgo-lang=de`.
