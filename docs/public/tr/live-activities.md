---
title: Live Activity'ler
description: Bir şeyi Kilit Ekranında, Dynamic Island'da ve Android'in Live Update'leri olarak canlı izleyin.
group: Platform özellikleri
order: 75
---

Bir Live Activity, teslimat veya zamanlayıcı gibi süren bir şeyi izler: iPhone'un Kilit Ekranında ve Dynamic Island'ında (iOS 16.1+), Android 16'da Live Update olarak veya daha eski Android'lerde süren bir bildirim olarak.

## Açmak

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Başlatmak, güncellemek ve bitirmek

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

- `Update` gösterdiğini değiştirir; `Alert` ayrıca kullanıcıyı uyarır.
- `End` onu bitirir; `Dismissal`, dört saat içinde Kilit Ekranından ne zaman ayrılacağını söyler.
- `widget.Activities` çalışanları listeler; `widget.ActivitiesEnabled` kullanıcının bunlara izin verip vermediğini söyler.
- İçerik en fazla 4 KB'tır ve sistem bir etkinliği sekiz saat sonra bitirir.
- Android'de önce bildirim izni isteyin.

## Ne gösterir

İki platform da başlık, gövde, durum veya zamanlayıcı, ilerleme, en fazla üç eylem ve bir renk tonu gösterir. Android, `Symbol` yerine uygulamanın simgesini gösterir; eylemlerde simge yoktur. iOS'ta `widget` görünümleri Kilit Ekranının ve Dynamic Island'ın bölümlerinin yerini alabilir:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` dokununca uygulamayı açar.

## Basışlar

`widget.OnAction` eylem basışlarını uygulamayı açmadan işler. Sistem uygulamayı arka planda başlatabileceği için onu `main` içinde, `nsgo.Run`'dan önce kaydedin:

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

Etkinliğin görünümlerindeki `widget.Button{Action: "pause"}`, iOS 17 ve sonrasında aynısını yapar.

## Push güncellemeleri

Sunucunuzdan güncellemek için `widget.ActivityOptions{Push: true}` ile başlatın, `widget.OnPushToken`'dan gelen belirteci sunucuya gönderin ve `content-state`'i şundan gelen APNs `liveactivity` güncellemeleri gönderin:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Push'lar push bildirimleri yetkisini gerektirir. Çalışan bir uygulama için `examples/widgets` bölümüne bakın.
