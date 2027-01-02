---
title: Live Activity
description: Segui qualcosa in tempo reale nella schermata di blocco, nella Dynamic Island e come Live Update di Android.
group: Funzionalità di piattaforma
order: 75
---

Una Live Activity segue qualcosa mentre accade, come una consegna o un timer: nella schermata di blocco e nella Dynamic Island dell'iPhone (iOS 16.1+), e come Live Update su Android 16, o come notifica continua sugli Android più vecchi.

## Attivarle

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Avviare, aggiornare e terminare

```go
a, err := widget.StartActivity("delivery", widget.ActivityContent{
	Title: "Your order", Body: "On its way", Symbol: "box.truck.fill",
	Timer: arrival, ShowProgress: true, Progress: 0.4,
	Actions: []widget.ActivityAction{{ID: "pause", Title: "Pause", Symbol: "pause.fill"}},
})
if err != nil {
	return
}
a.Update(widget.ActivityContent{Title: "Your order", Body: "Arrived", Status: "Now"})
a.End(nil, widget.DismissAt(time.Now().Add(2*time.Hour)))
```

- `Update` cambia ciò che mostra; `Alert` avvisa anche l'utente.
- `End` la termina; `Dismissal` dice quando lascia la schermata di blocco, entro quattro ore.
- `widget.Activities` elenca quelle in corso; `widget.ActivitiesEnabled` dice se l'utente le permette.
- Il contenuto è al massimo 4 KB, e il sistema termina un'attività dopo otto ore.
- Su Android, chiedi prima il permesso per le notifiche.

## Cosa mostra

Entrambe le piattaforme mostrano titolo, corpo, stato o timer, avanzamento, fino a tre azioni e una tinta. Android mostra l'icona dell'app al posto di `Symbol` e nessuna icona sulle azioni. Su iOS, le viste di `widget` possono sostituire parti della schermata di blocco e della Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` apre l'app al tocco.

## Pressioni

`widget.OnAction` gestisce le pressioni sulle azioni senza aprire l'app. Registralo in `main`, prima di `nsgo.Run`, perché il sistema può avviare l'app in background:

```go
func main() {
	widget.OnAction(func(p widget.ActivityPress) {
		if p.Action == "pause" {
			p.Activity.Update(paused)
		}
	})
	nsgo.Run(Root)
}
```

`widget.Button{Action: "pause"}` nelle viste dell'attività fa lo stesso su iOS 17 e successivi.

## Aggiornamenti push

Per aggiornare dal tuo server, avvia con `widget.ActivityOptions{Push: true}`, invia al server il token di `widget.OnPushToken` e manda aggiornamenti APNs `liveactivity` il cui `content-state` viene da:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

I push richiedono l'entitlement delle notifiche push. Vedi `examples/widgets` per un'app funzionante.
