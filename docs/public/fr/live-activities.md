---
title: Live Activities
description: Suivre un événement en direct sur l'écran verrouillé, dans la Dynamic Island et en Live Updates d'Android.
group: Fonctionnalités plateforme
order: 75
---

Une Live Activity suit un événement en direct, comme une livraison ou un minuteur : sur l'écran verrouillé et la Dynamic Island de l'iPhone (iOS 16.1+), et en Live Update sur Android 16, ou en notification persistante sur les Android plus anciens.

## Les activer

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS : plus de mises à jour que le quota du système, si l’utilisateur l’autorise
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Démarrer, mettre à jour et terminer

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

- `Update` change ce qu'elle affiche ; `Alert` alerte aussi l'utilisateur.
- `End` la termine ; `Dismissal` dit quand elle quitte l'écran verrouillé, dans les quatre heures.
- `widget.Activities` liste celles en cours ; `widget.ActivitiesEnabled` dit si l'utilisateur les autorise.
- Le contenu fait au plus 4 Ko, et le système termine une activité après huit heures.
- Sur Android, demandez d'abord l'autorisation de notification.

## Ce qu'elle affiche

Les deux plateformes affichent le titre, le corps, le statut ou le minuteur, la progression, jusqu'à trois actions et une teinte. Android affiche l'icône de l'application au lieu de `Symbol`, et aucune icône sur les actions. Sur iOS, les vues de `widget` peuvent remplacer des parties de l'écran verrouillé et de la Dynamic Island :

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` ouvre l'application au toucher.

## Appuis

`widget.OnAction` gère les appuis sur les actions sans ouvrir l'application. Enregistrez-le dans `main`, avant `nsgo.Run`, car le système peut démarrer l'application en arrière-plan :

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

`widget.Button{Action: "pause"}` dans les vues de l'activité fait de même sur iOS 17 et plus récent.

## Mises à jour push

Pour mettre à jour depuis votre serveur, démarrez avec `widget.ActivityOptions{Push: true}`, envoyez au serveur le jeton de `widget.OnPushToken`, et poussez des mises à jour APNs `liveactivity` dont le `content-state` vient de :

```go
state, err := widget.ActivityState(content)  // le content-state du push
```

Les push demandent l'entitlement des notifications push. Voir `examples/widgets` pour une application fonctionnelle.
