---
title: Live Activities
description: Sigue algo mientras ocurre en la pantalla bloqueada, la Dynamic Island y las Live Updates de Android.
group: Funciones de plataforma
order: 75
---

Una Live Activity sigue algo mientras ocurre, como un envío o un temporizador: en la pantalla bloqueada y la Dynamic Island del iPhone (iOS 16.1+), y como Live Update en Android 16, o como notificación permanente en Android anteriores.

## Activarlas

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Empezar, actualizar y terminar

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

- `Update` cambia lo que muestra; `Alert` además avisa al usuario.
- `End` la termina; `Dismissal` dice cuándo sale de la pantalla bloqueada, en un plazo de cuatro horas.
- `widget.Activities` lista las que están en marcha; `widget.ActivitiesEnabled` dice si el usuario las permite.
- El contenido ocupa como mucho 4 KB, y el sistema termina una actividad tras ocho horas.
- En Android, pide primero el permiso de notificaciones.

## Lo que muestra

Ambas plataformas muestran el título, el cuerpo, el estado o un temporizador, el progreso, hasta tres acciones y un tinte. Android muestra el icono de la app en lugar de `Symbol`, y ningún icono en las acciones. En iOS, las vistas de `widget` pueden sustituir partes de la pantalla bloqueada y la Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` abre la app al pulsar.

## Pulsaciones

`widget.OnAction` gestiona las pulsaciones de acciones sin abrir la app. Regístralo en `main`, antes de `nsgo.Run`, ya que el sistema puede iniciar la app en segundo plano:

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

`widget.Button{Action: "pause"}` dentro de las vistas de la actividad hace lo mismo en iOS 17 y posteriores.

## Actualizaciones push

Para actualizar desde tu servidor, empieza con `widget.ActivityOptions{Push: true}`, envía al servidor el token de `widget.OnPushToken` y envía actualizaciones APNs `liveactivity` cuyo `content-state` viene de:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Los push necesitan el entitlement de notificaciones push. Consulta `examples/widgets` para una app que funciona.
