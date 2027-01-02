---
title: Integrazione con il sistema
description: Avvia al login, apri documenti e link, ricevi condivisioni, mostra file in QuickLook e distribuisci App Clip.
group: Compilazione e rilascio
order: 82
---

## Avviare al login

`desktop.SetLaunchAtLogin(cx, on)` avvia l'app al login, e `desktop.LaunchAtLogin(cx, done)` legge l'impostazione. `desktop.LaunchedAtLogin(cx)` dice se questo avvio viene dal login, per partire nascosta. Flatpak chiede all'utente tramite un portale. Uno Snap dichiara da sé il file di avvio automatico:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Per impostazione predefinita un Flatpak non può leggere l'impostazione: `desktop.LaunchAtLogin` restituisce l'ultima risposta del portale in questa esecuzione e, dopo un riavvio, false finché l'app non la imposta di nuovo. Per leggere lo stato del sistema, anche dopo una modifica fuori dall'app, aggiungi la cartella di avvio automatico a `finish-args` nella tua copia di `flatpak/<id>.yml`, perché ogni build riscrive quel file:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

Il `.flatpak` scritto da `nsgo build` non ha questo permesso. Il suo utente può concederlo con `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Tipi di file

`file_types` registra i documenti che l'app apre, su macOS, Windows, Linux, iOS, Android e HarmonyOS:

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

L'app li riceve con `desktop.OnOpenFiles`, anche quando è già in esecuzione:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Su Windows e Linux si aprono i percorsi di file tra gli argomenti di avvio; `nsgo.LaunchFiles(parse)` lascia a un'app da riga di comando decidere quali argomenti sono file.
- iOS, Android e HarmonyOS copiano i documenti in file temporanei; spostali in `cx.DataDir()` per conservarli.
- Android sceglie le app per tipo di contenuto, non per estensione: con un'estensione propria, l'app viene proposta per ogni file di tipo sconosciuto. Indica `platforms` senza `android` per evitarlo.
- `desktop.AddRecentFile` aggiunge a Apri recenti e alla Jump List.
- `desktop.SetDockMenu` imposta azioni sull'icona dell'app nel Dock o nella barra delle applicazioni.
- `desktop.SetAppIcon` cambia l'icona dell'app in esecuzione nel Dock o sui pulsanti della barra delle applicazioni delle sue finestre, e `nil` ripristina quella del pacchetto; dura fino alla chiusura, quindi reimpostala all'avvio, e su Linux `desktop.CanSetAppIcon` è false.

## Link

`url_schemes` dà all'app link come `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Sui telefoni, usa `mobile.OnOpenLinks`.
- Chiunque può scrivere un link così: verificalo e chiedi prima che cambi qualcosa.
- Provane uno con `xcrun simctl openurl booted myapp://settings` o `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, o con `app.OpenLinks` in un test.
- `app_links` elenca gli host HTTPS per i link universali di iOS. Ogni host deve servire un file `apple-app-site-association` che nomina l'app ([guida di Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` legge il link che ha aperto l'app.

## App Links di Android

Lo stesso `app_links` apre i link HTTPS nell'app Android:

```yaml
app_links: [example.com, shop.example.com]
```

Una voce con un percorso prende solo quel percorso o, con `*` alla fine, tutti quelli che iniziano così: `example.com/invite`, `example.com/orders/*`. Su iOS il file `apple-app-site-association` dell'host sceglie i percorsi.

Ogni host serve `/.well-known/assetlinks.json` con l'ID dell'app e l'impronta del certificato ([guida di Android](https://developer.android.com/training/app-links/verify-applinks)).

## Condivisioni in arrivo su Android

Elenca i tipi che l'app accetta dal foglio di condivisione, poi ricevili con [`mobile.OnShared`](../services.md#aprire-link-e-file):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Condivisioni in arrivo su iOS

`build` aggiunge un'estensione di condivisione che salva ciò che viene condiviso, perché l'app lo riceva con `mobile.OnShared` alla prossima apertura:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Per un IPA, dai a `<id>` e `<id>.share` lo stesso App Group nei loro profili.
- iOS non permette a un'estensione di condivisione di aprire la sua app. `share_open_app: true` lo fa comunque, per una via non documentata che la revisione dell'App Store può rifiutare.
- Le parole dell'estensione si possono [tradurre](../localization.md#le-parole-di-nsgo).

## Anteprime QuickLook

Su macOS, il Finder può mostrare anteprime e miniature dei documenti dell'app con viste NSGo:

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

Il package dell'anteprima chiama `nsgo.RunQuickLook(Preview)`, che riceve il percorso del file; quello della miniatura chiama `nsgo.RunQuickLookThumbnail(Thumbnail)`, che riceve percorso e dimensione. Entrambi girano in sandbox, con accesso in lettura solo a quel file. Le miniature non possono disegnare viste GPU, video né pagine web.

## App Clip

Una App Clip è una piccola parte di un'app iOS che si avvia da un link, un codice o un tag NFC senza installazione:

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

- `mobile.OpenedURL` legge il link che l'ha aperta; `mobile.IsAppClip` dice se il codice gira come clip.
- La clip può arrivare a 15 MB (100 MB da iOS 17 quando la aprono solo link); una clip con `ui` è circa 11 MB.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` la esegue da sola.
- Le App Clip richiedono un team Apple Developer a pagamento. Per l'App Store, firma la clip con `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` consiglia l'app completa.

Per passare dati all'app completa, condividi un App Group; entrambe usano allora gli stessi `cx.DataDir()` e `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

Vedi `examples/appclip`.

## Widget e Live Activity

`build` e `dev` compilano l'estensione widget con il compilatore Swift di Xcode. Per un IPA, dai a `<id>` e `<id>.widgets` lo stesso App Group e firma l'estensione con `sign.widgets_profile`. Android non richiede altro. Vedi [Widget](../widgets.md) e [Live Activity](../live-activities.md).
