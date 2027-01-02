---
title: Veröffentlichen und Updates
description: Auf GitHub und itch.io veröffentlichen und Apps sich über Kanäle und gestaffelte Rollouts selbst aktualisieren lassen.
group: Erstellen und veröffentlichen
order: 86
---

## Auf GitHub veröffentlichen

Ein Desktop-Build schreibt `install.sh` und `install.ps1` nach `dist/releases`, die aus dem GitHub-Repository in `release.github` oder dem Git-Remote `origin` installieren. Lade die Dateien des Releases hoch:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Nutzer installieren oder aktualisieren dann mit einer Zeile, die der Build ausgibt:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Die Skripte prüfen Prüfsummen und nutzen dann das Disk-Image, den Linux-Paketmanager oder den stillen Windows-Installer. `HELLO_VERSION=1.1.0` (der Name deiner App in Großbuchstaben) wählt ein Release. Die Skripte decken jedes Desktop-System in `build.targets` ab; bauen mehrere Rechner jeweils einen Teil davon mit `-target`, genügen die Skripte von einem davon.

## Auf itch.io veröffentlichen

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Mit gesetztem `BUTLER_API_KEY` baue und lade hoch:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Setze nach dem ersten Web-Upload auf itch.io den Spieltyp auf HTML ([Butler](https://itch.io/docs/butler/pushing.html)).

## Updates

`updates` lässt die App sich selbst aktualisieren, auf die Art jeder Plattform:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Führe `nsgo keygen` (oder `nsgo keygen -hybrid` für ein Post-Quanten-Schlüsselpaar aus ML-DSA-65 und Ed25519) aus. Committe den öffentlichen Schlüssel als `updates.key`; bewahre den geheimen in `NSGO_UPDATES_KEY` dort auf, wo Releases gebaut werden, etwa als CI-Secret.
2. Mit `NSGO_UPDATES_KEY` signiert jeder Direkt-Build seine Installer und schreibt `nsgo-update.yaml`, ein signiertes Manifest der Pakete aller Ziele, das Linux, Windows, macOS und Android lesen. Außerdem schreibt er `appcast-<target>.xml`, den Feed, über den mit NSGo 0.6 gebaute Kopien aktualisieren; setze `legacy_appcasts: false`, sobald deine Nutzer umgestiegen sind. Lade sie mit den Installern hoch. Beim Ersetzen eines Installers oder einer APK werden die alten Feeds und Prüfsummen des Ziels entfernt. Da Windows-Kanäle dieselbe Setup-Datei nutzen, baue sie in getrennten Ausgabeverzeichnissen.
3. `-release-notes notes.md` fügt [Versionshinweise](#versionshinweise) hinzu, die die Update-Abfrage zeigt.

| Plattform | Wie sie aktualisiert |
| --- | --- |
| macOS | Die App lädt das neue Disk-Image herunter, prüft es und, dass die App darin vom selben Team signiert ist, und ersetzt sich beim Beenden; das App-Menü bekommt Nach Updates suchen…. Eine App, die sie nicht ersetzen kann, etwa in einem Ordner ohne Schreibrecht, öffnet die Seite des Releases |
| Windows | Die App lädt das neue Setup, prüft es und führt es beim Neustart still aus; eine portable Kopie ersetzt ihre ausführbare Datei |
| Linux, Android | Die App lädt das Paket herunter, prüft es und installiert es mit Zustimmung des Nutzers |
| iOS | Der App Store aktualisiert sie |
| Web | `updater.Check` bietet an, eine neue Version neu zu laden |

### Eine direkte Veröffentlichung prüfen

Prüfe vor dem Zusammenführen der Feeds oder dem Hochladen der Dateien ein einzelnes `direct`-Release offline. Der Befehl verifiziert die Installationspakete mit `updates.key` und prüft URLs und SHA-256-Prüfsummen. Auch die Signatur von `nsgo-update.yaml` und die Größe jedes Pakets werden geprüft. Fehlende Dateien oder Signaturen führen zu einem Fehler.

Mit `-json` enthält die Standardausgabe auch bei ungültigen Optionen oder Projekteinstellungen einen Bericht mit `passed: false` und `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Übernimm die Optionen aus `nsgo build`, auch `-name`, `-id`, `-output` und `-release-channel`, falls gesetzt. Standardmäßig werden die Appcast-Ziele aus `build.targets` geprüft. Jedes mit `-target` angegebene Ziel ist erforderlich, sofern derselbe Befehl sein System nicht mit `-skip-installers` ausschließt. `skipped` listet übersprungene Ziele auf. Ohne verbleibendes Ziel schlägt die Prüfung fehl. Mit `-previous-build` muss die Buildnummer steigen, bei Builds ohne Nummer die Version.

Prüfen Sie das Intervall mit dem `-phased-rollout` des Builds oder verlangen Sie mit `-phased-rollout 0` eine sofortige Freigabe für alle. `-manifest feed/nsgo-update.yaml` prüft das Release in einem [Feed](#feeds-mehrerer-release-kanäle) statt in seinem eigenen Manifest.

### Anderswo gebaute Pakete signieren

`nsgo sign updates` schreibt und signiert `nsgo-update.yaml` für Pakete, die nicht `nsgo build` gebaut hat, etwa die eines Nix-Builds, mit den Schlüsseln in `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Lege die Pakete in den Ordner des Manifests: Es nennt sie über relative Pfade, sodass ein Spiegel des Ordners alles bereitstellt.
- Der Dateiname bestimmt die Art jedes Pakets; wo er das nicht tut, nenne sie hinter dem Ziel: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` oder `apk`.
- Ein Manifest, das schon unter `-o` liegt, ist die Grundlage: Ein angegebenes Ziel ersetzt dessen Pakete, und ein weiteres Manifest als Argument fügt seine Ziele hinzu, wie es Rechner brauchen, die verschiedene Ziele gebaut haben.
- `-patch-from previous/nsgo-update.yaml` nennt das Manifest einer früheren Version neben deren Paketen: Für jedes AppImage, jede portable ausführbare Datei und jedes APK schreibt es einen Patch vom Paket jener Version neben das neue (`PAKET.from-VERSION.patch`) und listet ihn auf. Lade die Patches mit den Paketen hoch: Eine aus jenem Paket installierte Kopie lädt nur den Patch, jede andere das ganze Paket.
- `NSGO_UPDATES_KEY` kann mehrere geheime Schlüssel durch Leerzeichen getrennt enthalten, und jeder signiert. Läuft der Befehl erneut mit einem anderen Schlüssel, kommt dessen Signatur hinzu, um Schlüssel zu wechseln oder auf einen hybriden umzusteigen.

### Feeds mehrerer Release-Kanäle

Release-Kanäle sind Bausteine: NSGo benennt außer dem Standard-Stream keinen und legt nicht fest, wo sie liegen. `nsgo sign feed` führt Release-Manifeste zu einem signierten Feed zusammen, der das neueste Release jedes Kanals auflistet. So halten Sie auf jedem Host einen Feed für alle Kanäle oder einen pro Kanal:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Ein Release mit gleichem Kanal und gleicher Build-Nummer ersetzt das des Feeds. Jeder Kanal behält sein neuestes Release, oder mit `-keep N` mehrere, und verwirft ältere. Angeboten wird Nutzern nur das neueste.
- Ein Feed, der bereits unter `-o` liegt, ist die Basis. Jedes Manifest muss mit einem Schlüssel aus `NSGO_UPDATES_KEY` signiert sein, der auch das Ergebnis signiert.
- `MANIFEST=URL` gibt an, wo dieses Manifest ausgeliefert wird, damit seine Pakete von dort geladen werden, wenn sie nicht neben dem Feed liegen.

Linux, Windows, macOS und Android lesen den Feed `nsgo-update.yaml` unter `updates.feed` und nehmen das neueste Release des Kanals des Nutzers oder des Standardstroms. Welche Kanäle es gibt und welcher welchen einschließt, legt die App [fest](#zur-laufzeit-konfigurieren).

Ein mögliches Layout auf GitHub, als Beispiel: Legen Sie den Feed neben das neueste stabile Release, das `releases/latest/download/` ausliefert, und verweisen Sie mit absoluten URLs auf die Pakete von Vorabversionen.

```sh
# Eine Beta als Vorabversion: in den Feed des neuesten stabilen Release aufnehmen.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Ein stabiles Release: den bisherigen Feed vor dem Hochladen in das Manifest des neuen Release übernehmen.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Versionshinweise

Versionshinweise sind Markdown. Gib die Standardhinweise an, die jede Sprache ohne eigene zeigt, dann jede Übersetzung mit ihrem [Sprach-Tag](../localization.md), etwa `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Hinweise bis 4 KB bleiben in `nsgo-update.yaml`. Längere kommen in `nsgo-update-notes-<version>.<sprache>.md` daneben, die das signierte Manifest festlegt: Lade sie mit ihm hoch. Die Hinweise einer Sprache dürfen bis 64 KB groß sein.
- `nsgo sign updates` nimmt dasselbe `-release-notes`.
- Ein Feed, der frühere Versionen behält (`nsgo sign feed -keep N`), behält ihre Hinweise, sodass ein Nutzer, der mehrere Versionen zurückliegt, sieht, was sich in jeder geändert hat.
- Die Update-Abfrage zeigt die Hinweise jeder Version seit der des Nutzers als reinen Text in der Sprache, die die App zeigt.

### Release-Kanäle und gestaffelte Rollouts

- `-release-channel beta` bietet ein Release nur Nutzern an, die sich mit `updater.SetChannel(cx, "beta")` angemeldet haben. Pflege einen `feed`, der die Einträge der Kanäle zusammenführt.
- `-phased-rollout 24h` erreicht jeden Tag ein weiteres Siebtel der Nutzer; eine manuelle Prüfung bekommt es sofort.

### Spiegel

Linux, Windows, macOS und Android lesen `nsgo-update.yaml` und seine Pakete zuerst über `updates.mirrors`, jeweils ein https-Präfix vor der vollständigen URL, etwa `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, dann vom Feed selbst.

- Die Quelle, die zuletzt funktioniert hat, kommt zuerst. Eine Prüfung gibt jeder Quelle einen Anteil ihrer Zeit, und ein Download, der bei einer abbricht, setzt bei der nächsten fort.
- Die Signatur des Manifests und die SHA-256 jedes Pakets entscheiden, was installiert wird; ein Spiegel kann also ausfallen, aber kein Update verändern. Ein Manifest, das älter ist als ein bereits akzeptiertes, wird abgelehnt.
- `updater.SetMirrors(cx, list)` ersetzt die Liste, etwa durch vom Nutzer gewählte Quellen; `nil` stellt die aus `nsgo.yaml` wieder her. `updater.Mirrors(cx)` meldet sie.
- `updatehttp.Use(client)` aus `github.com/nsgo-dev/nsgo/updater/updatehttp` schickt diese Anfragen über den eigenen `*http.Client` der App, etwa einen mit dem Proxy des Nutzers. Nur dann linkt die App `net/http`.

### Kanäle

Der Kanal entscheidet, wer die App aktualisiert. `-channel` überschreibt `updates.channel`:

| Kanal | Für | Updates |
| --- | --- | --- |
| `direct` | GitHub, deine Website, Homebrew und winget | Die App aktualisiert sich selbst |
| `store` | App-Stores und Flathub | Der Store ([Store-Pakete](stores.md)) |
| `steam` | Steam | Steam ([Depots](stores.md#steam-depots)) |
| `none` | Linux-Distributionen und Neupaketierer | Nichts |

Lade nie einen Direkt-Build in einen Store hoch. Direkt-Releases schreiben auch einen Homebrew-Cask und ein winget-Manifest nach `dist/releases`. Eine App, die ein Store, Flatpak, Nix, Scoop oder TestFlight installiert hat, überlässt ihm die Updates.

### Linux-Kopien

Unter Linux prüft die App beim Start, woher ihre Kopie stammt, und aktualisiert standardmäßig nur, was NSGo ausgeliefert hat:

| Kopie | Standard |
| --- | --- |
| Ein AppImage in einem Ordner, in den der Nutzer schreiben kann | Ersetzt sich selbst |
| Ein `.deb`- oder Arch-Paket, das `nsgo build` für `direct` gebaut hat | Installiert das nächste über apt (sonst dpkg) oder pacman, oder bietet die Seite an, wo kein polkit-Agent nach dem Passwort fragen kann |
| Eine ausführbare Datei, die nichts installiert hat, oder ein schreibgeschütztes AppImage | Bietet die Release-Seite an |
| Jedes andere Paket: das einer Distribution, eines PPA oder des AUR, rpm, Nix, Guix, Homebrew, Flatpak oder Snap | Überlässt es seinem Paketmanager |

`nsgo build` markiert seine direct-Pakete in ihren Metadaten (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), die ein aus den Dateien des Releases neu gebautes Paket nicht trägt; Paketierer müssen also nichts ändern. Um selbst zu entscheiden, setze vor `nsgo.Run` eine Richtlinie:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // auch AUR-Builds aktualisieren
	}
	return updater.DefaultPolicy(o)
}})
```

Sie gibt `ActionPackage`, `ActionReplace`, `ActionPage` oder `ActionNone` zurück: das Paket installieren, das AppImage ersetzen, die Seite anbieten oder die Kopie in Ruhe lassen.

### Windows-Kopien

Unter Windows führt eine Kopie im Ordner, in den das Setup sie installiert hat, das Setup des nächsten Releases aus. Es installiert still und startet die App neu, sobald die `OnQuitRequest`-Handler der App das Beenden erlauben; bricht einer ab, läuft die App weiter, und das Setup installiert, wenn die App das nächste Mal beendet wird. `windows.portable: true` veröffentlicht zusätzlich die ausführbare Datei allein, `<name>-<version>-windows-<arch>.exe`, für Nutzer, die sie dort starten, wo sie sie abgelegt haben:

| Kopie | Standardmäßig |
| --- | --- |
| Vom Setup installiert, das der Nutzer oder winget ausgeführt hat | Führt das nächste Setup aus |
| Die portable ausführbare Datei in einem beschreibbaren Ordner | Ersetzt sich selbst und behält die alte bis zum nächsten Start als `<name>.exe.old` |
| Beide in einem Ordner, den der Nutzer nicht beschreiben kann | Bietet die Seite des Releases an |
| Von Scoop oder einem MSIX-Paket installiert, oder von winget als portables Paket | Überlässt ihnen die Updates |

Die portable ausführbare Datei trägt ihre Lizenzhinweise in sich, daher darf ihr Paket nichts anderes enthalten: keine Ressourcen, Bibliotheken, Befehle und kein `windows.command_line`. `updater.Origin` meldet das Setup als `Manager: "setup"` und eine portable Kopie als `OriginPortable`, und dieselbe `Policy` entscheidet. `Manager` ist `"winget"`, wenn das von NSGo geschriebene Manifest das Setup ausgeführt oder winget ein portables Paket installiert hat, und `"Scoop"` oder `"MSIX"` bei deren Kopien. Unter macOS ist die von einem Homebrew-Cask installierte App ein `OriginBundle` mit `Manager: "Homebrew"`, das sich wie jedes andere selbst ersetzt, da der Cask `auto_updates true` angibt.

### Aus der App prüfen

- `updater.Check(cx)` prüft jetzt, wie der Menüeintrag; `updater.CheckInBackground(cx)` meldet sich nur bei Neuem; `updater.CheckDaily(cx)` höchstens einmal am Tag.
- `updater.Status(cx)` folgt dem Zustand, einschließlich des Download-Fortschritts unter Linux, Windows, macOS und Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` und `updater.SetChannel` behalten die Wahl des Nutzers.
- Mit automatischen Downloads, `updates.automatic_downloads`, lädt eine Prüfung im Hintergrund eine neue Version ohne Nachfrage: Linux, Windows und macOS installieren sie beim Beenden der App, Android bietet sie nach dem Download an.
- `updater.CapabilityOf(cx)` sagt, wie sich diese Kopie aktualisiert, und unter Linux, Windows und macOS, woher sie stammt (`Origin`), ohne Netzwerkanfrage.

Entwicklungs-Builds aktualisieren sich nie.

### Eigene Update-Oberfläche

`updater.Check` zeigt die Hinweise von NSGo. Für eigene nutze dieselben Schritte wie sie:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// u.Version und die Notizen in u.Releases zeigen: jedes Release seit dem laufenden.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // diese Kopie kann es nicht selbst installieren
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // oder updater.Install(cx, nil), um sofort neu zu starten
		}
	})
})
```

- `true` bei `Find` prüft wie automatische Prüfungen, gestaffelte Verteilung eingeschlossen. Es findet auch eine Version, die der Benutzer im Fenster von NSGo übersprungen hat: Melde `updater.Status(cx).Skipped` nicht.
- Die `Notes` jeder Version sind Markdown in der Sprache, die die App zeigt, sonst die Standardhinweise. Hinweise in einer Datei neben dem Manifest haben ein leeres `Markdown`, bis `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` sie liest. Zeige sie mit `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` folgt dem Download (`Phase`, `Loaded`, `Total`), bis das Update bereit ist (`PhaseReady`).
- `Install` installiert sofort und startet neu. `InstallOnQuit` installiert unter Linux, Windows und macOS beim Beenden der App; unter Android fragt der Installer den Nutzer, nutze dort `Install`.

### Zur Laufzeit konfigurieren

`updater.Configure` vor `nsgo.Run` ersetzt, was `nsgo build` aus `updates` in `nsgo.yaml` nimmt, für Apps, die anders gebaut werden, etwa mit `go build` oder Nix, oder die beim Start entscheiden:

```go
updater.Configure(updater.Config{
	Version:  version, // wie dein Build es setzt
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Jedes gesetzte Feld ersetzt das aus `nsgo.yaml`; ein leeres behält es. Auch `Mirrors`, `Target` und `Policy` gibt es.
- Ein Build, den `nsgo build` nicht gemacht hat, aktualisiert sich selbst, sobald er einen Feed nennt; `nsgo dev` prüft nie.
- `Feeds` gibt einem Kanal ein eigenes Manifest, und `Channels` sagt, welche Kanäle ein Kanal zusätzlich nimmt. Ein Kanal, den es nicht nennt, nimmt seine eigenen und die des Standardstroms.
- Linux, Windows, macOS und Android lesen sie.
