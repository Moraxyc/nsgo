---
title: Live Activities
description: Следите за событием в реальном времени на экране блокировки, в Dynamic Island и через Live Updates в Android.
group: Возможности платформ
order: 75
---

Live Activity следит за событием по ходу дела, например за доставкой или таймером: на экране блокировки и в Dynamic Island iPhone (iOS 16.1+), как Live Update на Android 16 или как постоянное уведомление на старых Android.

## Включить

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Запуск, обновление и завершение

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

- `Update` меняет то, что она показывает; `Alert` дополнительно оповещает пользователя.
- `End` завершает её; `Dismissal` говорит, когда она уйдёт с экрана блокировки, в пределах четырёх часов.
- `widget.Activities` перечисляет запущенные; `widget.ActivitiesEnabled` сообщает, разрешил ли их пользователь.
- Содержимое не больше 4 КБ, и система завершает активность через восемь часов.
- На Android сначала запросите разрешение на уведомления.

## Что она показывает

Обе платформы показывают заголовок, текст, статус или таймер, прогресс, до трёх действий и оттенок. Android показывает вместо `Symbol` значок приложения, а у действий значков нет. На iOS представления из `widget` могут заменять части экрана блокировки и Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` открывает приложение по касанию.

## Нажатия

`widget.OnAction` обрабатывает нажатия действий, не открывая приложение. Зарегистрируйте его в `main` до `nsgo.Run`, так как система может запустить приложение в фоне:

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

`widget.Button{Action: "pause"}` в представлениях активности делает то же на iOS 17 и новее.

## Push-обновления

Чтобы обновлять со своего сервера, запускайте с `widget.ActivityOptions{Push: true}`, отправьте серверу токен из `widget.OnPushToken` и шлите APNs-обновления `liveactivity`, чей `content-state` берётся из:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Для push нужен entitlement push-уведомлений. Рабочее приложение — в `examples/widgets`.
