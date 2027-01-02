---
title: Widget
description: Mostra le viste dell'app nella schermata Home, nella schermata di blocco, sulla scrivania del Mac e nel launcher di Android.
group: Funzionalità di piattaforma
order: 74
---

I widget mostrano uno sguardo sull'app, che sia in esecuzione o no, su iPhone, iPad, Mac e Android.

## Un tipo di widget

Dichiara ogni tipo in `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` compila l'estensione widget di Apple con il compilatore Swift di Xcode; Android disegna lo stesso contenuto come App Widget. `name` e `description` possono essere chiavi di catalogo, per tradurli. In una build iOS `-embed`, il progetto Xcode dell'host firma l'estensione ([incorporamento](embedding.md#ios-e-tvos)).

Una build per il Mac App Store richiede `apple.app_group` e i profili `sign.macos_profile` e `sign.widgets_profile` ([store](building/stores.md)).

## Una timeline

`widget.Update` imposta cosa mostra un tipo, come voci tra cui il sistema passa alle loro date, senza l'app:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Una `Date` zero significa adesso.
- `Entry.Families` dà a una famiglia la propria vista; `Entry.URL` apre l'app al tocco.
- In background, iOS permette qualche decina di aggiornamenti al giorno.
- `widget.Available` dice se i widget funzionano; può essere eseguito prima di `nsgo.Run`.

## Viste

Le viste dei widget si dispongono come in SwiftUI: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` e `Date`, i cui formati `Timer` e `Relative` contano da sé:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` e `Accent` seguono l'aspetto.

## Pulsanti

`widget.Button` esegue `widget.OnAction` senza aprire l'app, su Android e su iOS 17 e macOS 14 e successivi. Registra il gestore in `main`, prima di `nsgo.Run`, e chiama `widget.Update` prima che ritorni:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Il launcher sceglie una famiglia in base alla dimensione del widget. I link aprono l'app tramite uno schema in `url_schemes`. Le voci future possono arrivare in ritardo in background. Un `Timer` mantiene peso, design e corsivo del suo font, ma Android non ha un design arrotondato e, prima di Android 12, i pesi 200, 600 e 800 appaiono come il più vicino del font di sistema. Apple concede i suoi simboli solo per le proprie piattaforme, quindi dai a ogni `Symbol` un `SVG` da disegnare qui, come `lucide.Droplet()`: il suo `currentColor` prende il colore dello stile e i colori propri restano. Senza, pochi nomi semplici, come `plus`, mostrano un carattere, mentre ogni altro non disegna nulla e registra un avviso. Un AAR `-embed` porta anche i widget, così un host Gradle li ha insieme a Play Billing ([incorporamento](embedding.md#android)). Se l'app non è in esecuzione, la pressione di un pulsante la avvia in background, senza le sue viste. Android può chiuderla poco dopo il ritorno del gestore, quindi salva ciò che modifica in un file, per esempio in `core.AppDirs(id).Data`. Le pressioni possono arrivare in ritardo se l'utente limita l'uso della batteria dell'app e, dopo un arresto forzato, i pulsanti non fanno nulla finché l'app non viene aperta.
