---
title: Pubblicazione e aggiornamenti
description: Pubblica su GitHub e itch.io, e lascia che le app si aggiornino da sé tramite canali e rilasci graduali.
group: Compilazione e rilascio
order: 86
---

## Pubblicare su GitHub

Una build desktop scrive `install.sh` e `install.ps1` in `dist/releases`, che installano dal repository GitHub di `release.github`, o dal remote Git `origin`. Carica i file della release:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Gli utenti installano o aggiornano con una riga, che la build stampa:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Gli script verificano i checksum, poi usano l'immagine disco, il gestore di pacchetti Linux o l'installer Windows silenzioso. `HELLO_VERSION=1.1.0` (il nome della tua app in maiuscolo) sceglie una release. Gli script coprono ogni sistema desktop in `build.targets`; se più macchine ne compilano ciascuna una parte con `-target`, basta caricare gli script di una qualsiasi.

## Pubblicare su itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Con `BUTLER_API_KEY` impostato, compila e carica:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Dopo il primo caricamento web, imposta il tipo di gioco su HTML su itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Aggiornamenti

`updates` fa sì che l'app si aggiorni da sé, alla maniera di ogni piattaforma:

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

1. Esegui `nsgo keygen` (o `nsgo keygen -hybrid` per una coppia post-quantistica ML-DSA-65 ed Ed25519). Fai commit della chiave pubblica come `updates.key`; tieni quella segreta in `NSGO_UPDATES_KEY` dove si compilano le release, come un secret della CI.
2. Con `NSGO_UPDATES_KEY` ogni build diretta firma i suoi installer e scrive `nsgo-update.yaml`, un manifesto firmato dei pacchetti di tutte le destinazioni, che leggono Linux, Windows, macOS e Android. Scrive anche `appcast-<target>.xml`, il feed con cui si aggiornano le copie compilate con NSGo 0.6; imposta `legacy_appcasts: false` quando i tuoi utenti sono passati alla nuova versione. Caricali con gli installer. Sostituire un installer o un APK rimuove i vecchi feed e i relativi checksum per quella destinazione. I canali Windows condividono lo stesso installer, quindi usa una directory di output per ciascun canale.
3. `-release-notes notes.md` aggiunge [note di rilascio](#note-di-rilascio), che la richiesta di aggiornamento mostra.

| Piattaforma | Come si aggiorna |
| --- | --- |
| macOS | L'app scarica e verifica la nuova immagine disco, controlla che l'app al suo interno sia firmata dallo stesso team e si sostituisce all'uscita; il menu dell'app riceve Verifica aggiornamenti…. Un'app che non può sostituire, come una in una cartella non scrivibile, apre la pagina della versione |
| Windows | L'app scarica e verifica il nuovo setup e lo esegue in silenzio al riavvio; una copia portatile sostituisce il proprio eseguibile |
| Linux, Android | L'app scarica e verifica il pacchetto, poi lo installa con il consenso dell'utente |
| iOS | La aggiorna l'App Store |
| Web | `updater.Check` propone di ricaricare una nuova versione |

### Verificare un rilascio diretto

Prima di unire i feed o caricare i file, verifica offline un singolo rilascio `direct`. Il comando verifica le firme degli installer con `updates.key`, gli URL e i checksum SHA-256. Verifica anche la firma di `nsgo-update.yaml` e la dimensione di ogni pacchetto. La verifica fallisce se mancano file o firme.

Con `-json`, anche opzioni o impostazioni del progetto non valide producono un rapporto su stdout con `passed: false` ed `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Riutilizza i valori specificati per `nsgo build`, compresi `-name`, `-id`, `-output` e `-release-channel` se impostati. Per impostazione predefinita vengono controllate le destinazioni di `build.targets` che generano appcast. Ogni destinazione indicata con `-target` è obbligatoria, a meno che lo stesso comando non ne escluda il sistema con `-skip-installers`. `skipped` elenca le destinazioni ignorate. Se non ne rimane nessuna, la verifica fallisce. Con `-previous-build` il numero di build deve aumentare o, se assente, deve aumentare la versione.

Usa lo stesso `-phased-rollout` della build per verificare l’intervallo. `-phased-rollout 0` richiede un rilascio immediato per tutti. `-manifest feed/nsgo-update.yaml` verifica il rilascio all’interno di un [feed](#feed-di-più-canali-di-rilascio) invece che nel suo manifesto.

### Firmare pacchetti compilati altrove

`nsgo sign updates` scrive e firma `nsgo-update.yaml` per pacchetti che `nsgo build` non ha prodotto, come quelli di una build Nix, con le chiavi in `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Tieni i pacchetti nella cartella del manifesto: li elenca con percorsi relativi, quindi un mirror della cartella serve tutto.
- Il nome del file indica il tipo di ogni pacchetto; se non basta, scrivilo dopo la destinazione: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` o `apk`.
- Un manifesto già presente in `-o` fa da base: una destinazione indicata ne sostituisce i pacchetti, e un altro manifesto passato come argomento aggiunge le sue destinazioni, come serve a macchine che hanno compilato destinazioni diverse.
- `-patch-from previous/nsgo-update.yaml` indica il manifesto di una versione precedente, accanto ai suoi pacchetti: per ogni AppImage, eseguibile portatile e APK scrive una patch dal pacchetto di quella versione accanto al nuovo (`PACCHETTO.from-VERSIONE.patch`) e la elenca. Carica le patch con i pacchetti: una copia installata da quel pacchetto scarica solo la patch, ogni altra il pacchetto intero.
- `NSGO_UPDATES_KEY` può contenere più chiavi segrete separate da spazi, e ognuna firma. Eseguire di nuovo il comando con un’altra chiave aggiunge la sua firma, per ruotare le chiavi o passare a una ibrida.

### Feed di più canali di rilascio

I canali di rilascio sono mattoni: NSGo non ne nomina nessuno oltre al flusso predefinito e non decide dove ospitarli. `nsgo sign feed` unisce i manifesti dei rilasci in un unico feed firmato che elenca il rilascio più recente di ogni canale, così puoi tenere un feed di tutti i canali, o uno per canale, su qualsiasi host:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Un rilascio con lo stesso canale e numero di build sostituisce quello del feed. Ogni canale tiene il suo rilascio più recente, o `-keep N`, e scarta i più vecchi. Agli utenti viene offerto solo il più recente.
- Un feed già presente in `-o` fa da base. Ogni manifesto deve essere firmato da una chiave in `NSGO_UPDATES_KEY`, che firma il risultato.
- `MANIFEST=URL` indica dove viene servito quel manifesto, così i suoi pacchetti si scaricano da lì quando non stanno accanto al feed.

Linux, Windows, macOS e Android leggono il feed `nsgo-update.yaml` sotto `updates.feed` e prendono il rilascio più recente del canale dell’utente o del flusso predefinito. Quali canali esistono e quale include quale lo [configura](#configurare-in-esecuzione) l’app.

Una disposizione possibile su GitHub, come esempio: tieni il feed accanto all’ultimo rilascio stabile, servito da `releases/latest/download/`, e indica i pacchetti delle prerelease con URL assoluti.

```sh
# Una beta pubblicata come prerelease: aggiungila al feed dell’ultimo rilascio stabile.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Un rilascio stabile: porta il feed precedente nel manifesto del nuovo rilascio prima di caricarlo.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Note di rilascio

Le note di rilascio sono in Markdown. Indica le note predefinite, che ogni lingua senza le proprie mostra, poi ogni traduzione con il suo [tag di lingua](../localization.md), come `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Le note fino a 4 KB restano in `nsgo-update.yaml`. Quelle più lunghe vanno in `nsgo-update-notes-<versione>.<lingua>.md` accanto, che il manifesto firmato fissa: caricale con esso. Le note di ogni lingua possono arrivare a 64 KB.
- `nsgo sign updates` accetta lo stesso `-release-notes`.
- Un feed che conserva i rilasci precedenti (`nsgo sign feed -keep N`) ne conserva le note, così un utente indietro di più rilasci vede cosa è cambiato in ciascuno.
- La richiesta di aggiornamento mostra le note di ogni rilascio dalla versione dell'utente, come testo semplice, nella lingua che l'app mostra.

### Canali di rilascio e rilasci graduali

- `-release-channel beta` offre una release solo agli utenti che hanno aderito con `updater.SetChannel(cx, "beta")`. Mantieni un `feed` che unisce le voci dei canali.
- `-phased-rollout 24h` raggiunge ogni giorno un settimo di utenti in più; una verifica manuale la ottiene subito.

### Mirror

Linux, Windows, macOS e Android leggono `nsgo-update.yaml` e i suoi pacchetti prima tramite `updates.mirrors`, ciascuno un prefisso https messo davanti all’URL completo, come `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, poi dal feed stesso.

- La fonte che ha funzionato l’ultima volta viene provata per prima. Un controllo dà a ogni fonte una parte del suo tempo, e un download che si ferma su una riprende dalla successiva.
- La firma del manifesto e lo SHA-256 di ogni pacchetto decidono cosa si installa, quindi un mirror può fallire ma non alterare un aggiornamento. Un manifesto più vecchio di uno già accettato dall’app viene rifiutato.
- `updater.SetMirrors(cx, list)` sostituisce l’elenco, per esempio con fonti scelte dall’utente; `nil` ripristina quello di `nsgo.yaml`. `updater.Mirrors(cx)` lo riporta.
- `updatehttp.Use(client)`, da `github.com/nsgo-dev/nsgo/updater/updatehttp`, invia queste richieste tramite il `*http.Client` dell’app, per esempio uno con il proxy dell’utente. Solo allora l’app collega `net/http`.

### Canali

Il canale decide chi aggiorna l'app. `-channel` sostituisce `updates.channel`:

| Canale | Per | Aggiornamenti |
| --- | --- | --- |
| `direct` | GitHub, il tuo sito, Homebrew e winget | L'app si aggiorna da sé |
| `store` | Store di app e Flathub | Lo store ([pacchetti per gli store](stores.md)) |
| `steam` | Steam | Steam ([depot](stores.md#depot-di-steam)) |
| `none` | Distribuzioni Linux e reimpacchettatori | Nulla |

Non caricare mai una build diretta su uno store. Le release dirette scrivono anche un cask Homebrew e un manifest winget in `dist/releases`. Un'app installata da uno store, Flatpak, Nix, Scoop o TestFlight lascia a loro gli aggiornamenti.

### Copie su Linux

Su Linux l'app guarda all'avvio da dove viene la sua copia e, per impostazione predefinita, aggiorna solo ciò che NSGo ha distribuito:

| Copia | Predefinito |
| --- | --- |
| Un AppImage in una cartella in cui l'utente può scrivere | Si sostituisce da solo |
| Un pacchetto `.deb` o Arch che `nsgo build` ha creato per `direct` | Installa il successivo tramite apt (altrimenti dpkg) o pacman, o offre la pagina dove nessun agente polkit può chiedere la password |
| Un eseguibile che nulla ha installato, o un AppImage in sola lettura | Offre la pagina della versione |
| Qualsiasi altro pacchetto: di una distribuzione, di un PPA o dell'AUR, rpm, Nix, Guix, Homebrew, Flatpak o Snap | Lo lascia al suo gestore di pacchetti |

`nsgo build` contrassegna i suoi pacchetti direct nei metadati (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), che un pacchetto ricostruito dai file della versione non porta, quindi chi impacchetta non deve cambiare nulla. Per decidere tu, imposta una policy prima di `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // aggiorna anche le build dell'AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Restituisce `ActionPackage`, `ActionReplace`, `ActionPage` o `ActionNone`: installare il pacchetto, sostituire l'AppImage, offrire la pagina o lasciare la copia com'è.

### Copie su Windows

Su Windows, una copia nella cartella in cui il setup l'ha installata esegue il setup del rilascio successivo, che installa in silenzio e riapre l'app quando i suoi handler `OnQuitRequest` la lasciano uscire; se uno annulla, l'app resta in esecuzione e il setup installa alla successiva chiusura dell'app. `windows.portable: true` pubblica anche il solo eseguibile, `<name>-<version>-windows-<arch>.exe`, per chi lo esegue dove l'ha messo:

| Copia | Per impostazione predefinita |
| --- | --- |
| Installata dal setup, eseguito dall'utente o da winget | Esegue il setup successivo |
| L'eseguibile portatile, in una cartella in cui l'utente può scrivere | Si sostituisce e tiene il vecchio come `<name>.exe.old` fino all'avvio successivo |
| L'una o l'altra, in una cartella in cui l'utente non può scrivere | Offre la pagina del rilascio |
| Installata da Scoop o da un pacchetto MSIX, o da winget come pacchetto portatile | Lascia a loro gli aggiornamenti |

L'eseguibile portatile porta al suo interno gli avvisi di licenza, quindi il suo pacchetto non deve contenere altro: niente risorse, librerie, comandi né `windows.command_line`. `updater.Origin` riporta il setup come `Manager: "setup"` e una copia portatile come `OriginPortable`, e decide la stessa `Policy`. `Manager` è `"winget"` quando il manifest scritto da NSGo ha eseguito il setup o winget ha installato un pacchetto portatile, e `"Scoop"` o `"MSIX"` per le loro copie. Su macOS, l'app installata da un cask Homebrew è un `OriginBundle` con `Manager: "Homebrew"`, che si sostituisce come ogni altro, poiché il cask indica `auto_updates true`.

### Verificare dall'app

- `updater.Check(cx)` verifica ora, come la voce di menu; `updater.CheckInBackground(cx)` parla solo se c'è qualcosa di nuovo; `updater.CheckDaily(cx)` al massimo una volta al giorno.
- `updater.Status(cx)` segue lo stato, compreso l'avanzamento del download su Linux, Windows, macOS e Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` e `updater.SetChannel` conservano le scelte dell'utente.
- Con i download automatici, `updates.automatic_downloads`, un controllo in background scarica una nuova versione senza chiedere: Linux, Windows e macOS la installano quando l’app si chiude e Android la propone una volta scaricata.
- `updater.CapabilityOf(cx)` dice come si aggiorna questa copia e, su Linux, Windows e macOS, da dove viene (`Origin`), senza richieste di rete.

Le build di sviluppo non si aggiornano mai.

### La tua interfaccia di aggiornamento

`updater.Check` mostra gli avvisi di NSGo. Per mostrare i tuoi, usa gli stessi passi:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Mostra u.Version e le note di u.Releases: ogni rilascio da quello in esecuzione.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // questa copia non può installarlo da sola
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // oppure updater.Install(cx, nil) per riavviare subito
		}
	})
})
```

- `true` in `Find` controlla come i controlli automatici, distribuzioni graduali comprese. Trova anche una versione che l'utente ha saltato nella finestra di NSGo: non segnalare `updater.Status(cx).Skipped`.
- Le `Notes` di ogni rilascio sono Markdown nella lingua che l'app mostra, altrimenti quelle predefinite. Le note tenute in un file accanto al manifesto hanno `Markdown` vuoto finché `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` non le legge. Mostrale con `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` segue il download (`Phase`, `Loaded`, `Total`) finché l’aggiornamento è pronto (`PhaseReady`).
- `Install` installa subito e riavvia. `InstallOnQuit` installa quando l’app si chiude, su Linux, Windows e macOS; l’installer di Android chiede all’utente, quindi lì usa `Install`.

### Configurare in esecuzione

`updater.Configure`, prima di `nsgo.Run`, sostituisce ciò che `nsgo build` prende da `updates` in `nsgo.yaml`, per app compilate in altro modo, come con `go build` o Nix, o che decidono all’avvio:

```go
updater.Configure(updater.Config{
	Version:  version, // come la imposta la tua build
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Ogni campo impostato sostituisce quello di `nsgo.yaml`; uno vuoto lo mantiene. Ci sono anche `Mirrors`, `Target` e `Policy`.
- Una build non fatta da `nsgo build` si aggiorna da sola appena nomina un feed; `nsgo dev` non controlla mai.
- `Feeds` dà a un canale il suo manifesto, e `Channels` dice quali canali un canale prende in più. Un canale che non nomina prende i propri e quelli del flusso predefinito.
- Linux, Windows, macOS e Android la leggono.
