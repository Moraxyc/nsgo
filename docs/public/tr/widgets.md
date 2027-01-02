---
title: Widget'lar
description: Uygulamanın görünümlerini Ana Ekranda, Kilit Ekranında, Mac masaüstünde ve Android başlatıcısında gösterin.
group: Platform özellikleri
order: 74
---

Widget'lar, uygulama çalışsın ya da çalışmasın, iPhone, iPad, Mac ve Android'de uygulamaya bir bakış sunar.

## Bir widget türü

Her türü `nsgo.yaml`'da bildirin:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build`, Apple widget uzantısını Xcode'un Swift derleyicisiyle derler; Android aynı içeriği App Widget olarak çizer. `name` ve `description`, çevrilmeleri için katalog anahtarı olabilir. iOS `-embed` derlemesinde uzantıyı ana makinenin Xcode projesi imzalar ([gömme](embedding.md#ios-ve-tvos)).

Bir Mac App Store derlemesi `apple.app_group` ile `sign.macos_profile` ve `sign.widgets_profile` profillerini gerektirir ([mağazalar](building/stores.md)).

## Bir zaman çizelgesi

`widget.Update`, bir türün ne göstereceğini, sistemin uygulama olmadan tarihlerinde geçiş yaptığı girdiler olarak ayarlar:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Sıfır bir `Date` şimdi anlamına gelir.
- `Entry.Families` bir aileye kendi görünümünü verir; `Entry.URL` dokununca uygulamayı açar.
- Arka planda iOS günde birkaç düzine güncellemeye izin verir.
- `widget.Available` widget'ların çalışıp çalışmadığını söyler; `nsgo.Run`'dan önce çalışabilir.

## Görünümler

Widget görünümleri SwiftUI gibi yerleşir: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` ve `Timer` ile `Relative` biçimleri kendiliğinden sayan `Date`:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` ve `Accent` görünümü izler.

## Düğmeler

`widget.Button`, Android'de ve iOS 17 ile macOS 14 ve sonrasında uygulamayı açmadan `widget.OnAction`'ı çalıştırır. İşleyiciyi `main` içinde, `nsgo.Run`'dan önce kaydedin ve dönmeden önce `widget.Update`'i çağırın:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Başlatıcı, widget'ın boyutuna göre bir aile seçer. Bağlantılar uygulamayı `url_schemes` içindeki bir şemayla açar. Gelecek girdiler arka planda gecikebilir. `Timer` yazı tipinin kalınlığını, tasarımını ve italiğini korur; ancak Android'de yuvarlak tasarım yoktur ve Android 12'den önce 200, 600 ve 800 kalınlıkları sistem yazı tipindeki en yakın kalınlıkla gösterilir. Apple simgelerini yalnızca kendi platformları için lisanslar; bu yüzden her `Symbol`'e burada çizilecek bir `SVG` verin, örneğin `lucide.Droplet()`: `currentColor` stilin rengini alır, kendi renkleri kalır. Olmazsa `plus` gibi birkaç basit ad bir karakter gösterir; diğerleri hiçbir şey çizmez ve bir uyarı kaydeder. `-embed` AAR'ı widget'ları da taşır; böylece bir Gradle ana makinesi onları Play Billing ile birlikte alır ([gömme](embedding.md#android)). Uygulama çalışmıyorsa bir düğmeye basmak onu arka planda, görünümleri olmadan başlatır. Android, işleyici döndükten kısa süre sonra uygulamayı sonlandırabilir; bu yüzden değiştirdiklerini bir dosyada, örneğin `core.AppDirs(id).Data` altında saklayın. Kullanıcı uygulamanın pil kullanımını kısıtlarsa basışlar geç ulaşabilir; zorla durdurmadan sonra uygulama açılana kadar düğmeler çalışmaz.
