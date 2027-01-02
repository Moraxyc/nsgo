---
title: Live Activities
description: Acompanhe algo em tempo real na tela bloqueada, na Dynamic Island e como Live Updates do Android.
group: Recursos de plataforma
order: 75
---

Uma Live Activity acompanha algo enquanto acontece, como uma entrega ou um timer: na tela bloqueada e na Dynamic Island do iPhone (iOS 16.1+), e como Live Update no Android 16, ou uma notificação contínua em Androids mais antigos.

## Ativar

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Iniciar, atualizar e encerrar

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

- `Update` muda o que ela mostra; `Alert` também alerta o usuário.
- `End` a encerra; `Dismissal` diz quando ela sai da tela bloqueada, em até quatro horas.
- `widget.Activities` lista as em andamento; `widget.ActivitiesEnabled` diz se o usuário as permite.
- O conteúdo tem no máximo 4 KB, e o sistema encerra uma atividade após oito horas.
- No Android, peça antes a permissão de notificação.

## O que ela mostra

As duas plataformas mostram título, corpo, status ou timer, progresso, até três ações e uma cor. O Android mostra o ícone do app no lugar de `Symbol`, e nenhum ícone nas ações. No iOS, views de `widget` podem substituir partes da tela bloqueada e da Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` abre o app ao tocar.

## Toques

`widget.OnAction` trata toques nas ações sem abrir o app. Registre-o em `main`, antes do `nsgo.Run`, pois o sistema pode iniciar o app em segundo plano:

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

`widget.Button{Action: "pause"}` dentro das views da atividade faz o mesmo no iOS 17 e posteriores.

## Atualizações por push

Para atualizar a partir do seu servidor, inicie com `widget.ActivityOptions{Push: true}`, envie ao servidor o token de `widget.OnPushToken` e envie atualizações APNs `liveactivity` cujo `content-state` vem de:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Os pushes precisam do entitlement de notificações push. Veja `examples/widgets` para um app funcional.
