---
title: Viste web, video e fotocamera
description: Mostra pagine web, riproduci video e visualizza la fotocamera dentro l'app.
group: Concetti chiave
order: 25
---

## Viste web

`core.WebView` mostra una pagina web o dell'HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Collega un `core.Ref` per chiamare `Load`, `Reload`, `GoBack`, `GoForward` ed `Evaluate`.
- `OnNavigationStateChange` riporta URL, titolo e cronologia.
- `UserAgent` sostituisce lo user agent; `UserAgentSuffix` vi aggiunge del testo.
- `InjectedJavaScriptBeforeContent` esegue uno script prima di quelli della pagina.
- Una vista che è sotto `DisplayNone` dal primo fotogramma non viene creata e non carica nulla finché non appare per la prima volta, così le schede mai aperte non costano un processo web; chiama `Reload` sulla sua `Ref` per caricare prima la pagina. Se nascosta dopo, continua a funzionare. Su Linux la pagina aspetta sempre di essere mostrata.
- `RunInBackground` mantiene in esecuzione una pagina mentre la sua vista non è visibile, come in una finestra nascosta, su macOS 14 e iOS 17 o successivi. Altrimenti WebKit sospende la pagina, timer compresi, alcuni minuti dopo l'ultima volta che è apparsa, o pochi secondi dopo il caricamento se non è mai apparsa. I suoi timer rallentano comunque, come in una scheda in background del browser, e iOS sospende comunque l'intera app in background. Windows, Linux, Android e il web non sospendono una pagina perché non è visibile.

tvOS e i miniprogrammi non hanno viste web: lì `cx.Env().HasWebView()` è false, e la vista segnala un errore tramite `OnError`. Mostra altro su questi target.

### Permessi e limiti

- **Fotocamera e microfono**: imposta `Media` su `core.WebCamera`, `core.WebMicrophone` o entrambi, e dichiara i permessi in `nsgo.yaml` ([permessi](permissions.md)). Sul web può acquisire solo una pagina di un altro sito, non l’HTML, che si carica senza origine.
- **Blocco del puntatore**: su macOS, Windows, Linux e sul web una pagina può bloccare il puntatore dopo un clic, come in un browser, per un gioco o un visualizzatore 3D, ed Esc lo rilascia. Le build per il Mac App Store (`nsgo build -channel store`) e iOS lo rifiutano: WebKit lo consente solo tramite un'API privata, che App Review può respingere. Anche la vista web di Android lo rifiuta.
- **Cosa può caricare una pagina**: `Subresources` limita script, immagini e richieste, come `&core.WebSubresources{Schemes: []string{"data"}}` per HTML che non hai scritto tu.
- **Dove può andare una pagina**: `AllowNavigation` limita una vista a host come `[]string{"example.com", "*.example.com"}`: la sua sorgente, `Ref.Load` e le pagine a cui naviga al livello superiore. In un ambito con `Access` restringe gli host che l'ambito concede e non li amplia mai; una lista vuota rifiuta ogni pagina web. L'HTML perde un URL di base che la lista esclude, e dove `WebViewCapabilities().FilterNavigation` è false (il web) una sorgente URL fallisce in modo chiuso con `core.ErrWebRestrictionUnsupported`, a meno che la lista non sia `"*"`.
- **Popup**: `OnOpenWindow` riceve le richieste di nuove finestre; apri l'URL tu stesso o ignorala.
- **Schermo intero**: una pagina, o un frame con `allow="fullscreen"`, può mostrare un elemento a schermo intero come in un browser, e `OnFullScreenChange` avvisa l'app quando inizia e finisce. macOS e iOS mostrano l'elemento in una finestra propria. Su Windows e Linux la finestra dell'app passa a schermo intero, ma l'elemento riempie solo la vista, quindi fai riempire la finestra alla vista finché non finisce. Su Android l'elemento copre la finestra dell'activity con le barre di sistema nascoste, e Indietro o nascondere la vista lo termina; un'app che incorpora la tua non richiede codice per questo.
- **Download**: `OnDownload` salva i file nella cartella dati dell'app; senza, i download vengono annullati.
- **Audio**: `Muted` silenzia la pagina.
- **Layout da telefono**: `Mobile` mostra una pagina come la vedrebbe un telefono, su desktop.
- **Strumenti di sviluppo**: tranne che nelle build di rilascio di `nsgo build`, gli strumenti di sviluppo del motore possono aprire una pagina: il menu Sviluppo di Safari per macOS 13.3 e iOS 16.4 o successivi, Ispeziona nel menu contestuale della pagina su Windows e Linux e `chrome://inspect` per Android. Imposta `Inspectable` per consentirlo anche in una build di rilascio, ad esempio per i tester.

## Video

`core.Video` riproduce un file o un URL nel player della piattaforma.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` e `Muted` controllano la riproduzione; le loro forme `Func` seguono i segnali. `OnPlay` e `OnPause` riportano i controlli integrati, quindi mantieni sincronizzato il tuo stato.
- `OnLoad` dà `VideoInfo`, per esempio se la velocità può cambiare.
- `Headers` invia intestazioni HTTP, come `Referer`, su Android, piattaforme Apple e Linux.
- `AudioSource` riproduce l'audio da un file separato sulle piattaforme Apple.
- Il video trasparente funziona con HEVC alpha sulle piattaforme Apple, WebM VP9 alpha su Linux e nei browser che lo supportano. Dove l'alpha non si può mantenere, `OnError` riceve un `*core.MediaError` con `core.MediaErrorAlphaUnsupported`.

Su Linux, il video richiede i plug-in di GStreamer, tra cui `scaletempo` per cambiare velocità e `souphttpsrc` per HTTP.

## Anteprima della fotocamera

`core.CameraPreview` mostra la fotocamera dal vivo dentro il tuo layout, su macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` sceglie una delle `cx.Env().Cameras()`; vuoto significa la fotocamera predefinita.
- La prima volta chiede il permesso della fotocamera, che richiede `NSCameraUsageDescription` in `apple.info`. Un rifiuto arriva a `OnError` con `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` dice se la piattaforma lo supporta.
