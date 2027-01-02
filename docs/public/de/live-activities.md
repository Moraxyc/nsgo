---
title: Live Activities
description: Etwas live auf dem Sperrbildschirm, in der Dynamic Island und als Live Updates von Android verfolgen.
group: Plattformfunktionen
order: 75
---

Eine Live Activity verfolgt etwas, während es geschieht, etwa eine Lieferung oder einen Timer: auf dem Sperrbildschirm und in der Dynamic Island des iPhone (iOS 16.1+) und als Live Update auf Android 16, oder als laufende Benachrichtigung auf älteren Androids.

## Einschalten

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Starten, aktualisieren und beenden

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

- `Update` ändert, was sie zeigt; `Alert` benachrichtigt den Nutzer zusätzlich.
- `End` beendet sie; `Dismissal` sagt, wann sie den Sperrbildschirm verlässt, innerhalb von vier Stunden.
- `widget.Activities` listet laufende; `widget.ActivitiesEnabled` sagt, ob der Nutzer sie erlaubt.
- Der Inhalt ist höchstens 4 KB groß, und das System beendet eine Aktivität nach acht Stunden.
- Auf Android frage zuerst nach der Benachrichtigungsberechtigung.

## Was sie zeigt

Beide Plattformen zeigen Titel, Text, Status oder Timer, Fortschritt, bis zu drei Aktionen und eine Tönung. Android zeigt statt `Symbol` das App-Icon und an Aktionen keine Icons. Auf iOS können Views von `widget` Teile des Sperrbildschirms und der Dynamic Island ersetzen:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` öffnet die App beim Tippen.

## Drücke

`widget.OnAction` verarbeitet Aktions-Drücke, ohne die App zu öffnen. Registriere es in `main`, vor `nsgo.Run`, da das System die App im Hintergrund starten kann:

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

`widget.Button{Action: "pause"}` in den Views der Aktivität tut auf iOS 17 und neuer dasselbe.

## Push-Updates

Um von deinem Server zu aktualisieren, starte mit `widget.ActivityOptions{Push: true}`, sende das Token aus `widget.OnPushToken` an den Server und pushe APNs-Updates vom Typ `liveactivity`, deren `content-state` hiervon kommt:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Pushes brauchen das Entitlement für Push-Benachrichtigungen. Siehe `examples/widgets` für eine funktionierende App.
