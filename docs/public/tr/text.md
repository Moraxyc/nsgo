---
title: Metin
description: Metni parçalar, yazı tipleri, seçim ve belgelerle gösterin.
group: Temel kavramlar
order: 23
---

## Bir metin

`core.Text`, platformun metin motorunun yerleştirdiği tek bir paragraftır. Kutusunun içinde sarılır.

```go
core.Text{Content: "Hello from NSGo", Style: core.Style{
	FontSize:   15,
	LineHeight: 22,
	FontWeight: core.FontWeightSemibold,
}}
```

- `Content` sabittir; `ContentFunc` sinyalleri izler.
- `MaxLines` satırları sınırlar ve `EllipsizeMode` "…" işaretini yerleştirir.
- `AdjustsFontSizeToFit` metni sığana kadar, `MinimumFontScale`'e kadar küçültür.
- Metin, CSS'teki gibi `FontSize`, `Color`, `LineHeight` ve diğer metin alanlarını çevresindeki görünümlerden devralır.

## Parçalar ve bağlantılar

`Spans`, her biri kendi stiline sahip parçalardan bir metin oluşturur. `OnPress` içeren bir parça bir bağlantıdır.

```go
core.Text{Style: core.Style{FontSize: 15}, Spans: []core.Span{
	{Content: "By continuing you agree to the "},
	{Content: "terms", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openTerms},
	{Content: " and the "},
	{Content: "privacy policy", Style: core.Style{TextDecoration: core.TextDecorationUnderline}, OnPress: openPrivacy},
	{Content: "."},
}}
```

- `SpansFunc`, sinyaller değiştikçe parçaları yeniden oluşturur ve yalnızca farklı olanı günceller.
- Bir parçanın `Background` ve `CornerRadius` değerleri sözcüklerinin arkasına bir kutu çizer.
- `Attachment`, bir simge gibi bir görünümü satırın içine koyar:

```go
core.Text{Style: core.Style{FontSize: 17, LineHeight: 24}, Spans: []core.Span{
	{Content: "Search with "},
	{Attachment: core.Icon{SVGFunc: lucide.Search, Style: core.Style{FontSize: 17}}},
	{Content: " NSGo"},
}}
```

## Yazı tipleri

`FontFamily` bir aile veya CSS tarzı bir liste alır; her aile öncekilerde olmayan karakterleri kapsar. `core.FontMonospace` sistemin sabit genişlikli yazı tipidir. `FontAxes` ve `FontFeatures` değişken eksenleri ve OpenType özelliklerini ayarlar.

Yazı tiplerini `resources/` altında dağıtın ve açılışta kaydedin ya da baytları sonra kaydedin:

```go
func main() { nsgo.Run(Root, nsgo.Fonts("fonts/Inter-Regular.ttf", "fonts/Inter-Bold.ttf")) }

families, err := cx.RegisterFont(data) // TrueType, OpenType, koleksiyon, WOFF 1.0 veya WOFF2
```

`Style.FontFamily` için döndürülen adlar dosya adından değil, yazı tipinden okunur. WOFF2 yalnızca tek bir yazı tipini destekler, koleksiyonları desteklemez. Sıkıştırılmış akış, açılan tablolar ve yeniden oluşturulan yazı tipi için ayrı ayrı 64 MiB sınırı vardır. Geçersiz akış, kayıtlı yazı tiplerini değiştirmeden hata döndürür. Web'de tarayıcı yazı tipini yüklediğinde metin güncellenir.

`Language` metnin dilini ayarlar; bu da Japonca kanji gibi bölgesel karakter biçimlerini seçer:

```go
core.Text{Spans: []core.Span{
	{Content: "日本語: "},
	{Content: "直 骨 角", Style: core.Style{Language: "ja"}},
}}
```

Metin, `NoFontScaling` ayarlanmadıkça kullanıcının metin boyutunu izler; `MaxFontSizeMultiplier` onu sınırlar.

`FontSmoothing: core.FontSmoothingAntialiased` ya da `antialiased` sınıfı, CSS'in `-webkit-font-smoothing: antialiased` gibi, macOS'ta (giriş alanları dahil) ve web'de gri tonlamalı kenar yumuşatmayla daha ince glifler çizer; metin ve giriş alanları bunu miras alır ve `FontSmoothingAuto` (`subpixel-antialiased`) platformun çizimine döner.

## Seçim

`SelectableOn`, kullanıcının bir metni seçip kopyalamasına izin verir. `Selectable` içeren bir `View`, bir web sayfası gibi metinlerini birlikte seçer. `OnTextSelection` seçimi metin, Markdown ve HTML olarak bildirir.

`cx.MeasureText` bir dizeyi bir yazı tipinde ölçer.

## Belgeler

`base/textview` Markdown veya HTML gösterir: başlıklar, listeler, tablolar, kod, görseller, formüller ve bağlantılar.

```go
textview.TextView{
	Markdown: "## NSGo\n\nNative views from **Go**.",
	Styles:   ui.TextViewStyles(cx),
	OnLinkPress: func(e textview.LinkPressEvent) {
		if strings.HasPrefix(e.URL, "#") {
			return
		}
		cx.OpenURL(e.URL, nil)
	},
}
```

- **Formüller ve diyagramlar**: TeX ve Mermaid çizmek için [NSGo Rich](https://github.com/nsgo-dev/nsgo-rich) paketini (ikisi için `rich.Plugins()`, bağlantı yalıtımı için ayrı ayrı `nsgo-rich/formula` / `nsgo-rich/diagram`) `Plugins`'e ekleyin. Herhangi bir `textview.Plugin` bir kod dilini çizebilir.
- **Akış**: `Options.Streaming`, sohbet yanıtı gibi parça parça gelen bir belgeyi yarım yazılmış Markdown'u titretmeden gösterir. `FadeIn` yeni karakterleri yavaşça belirtir.
- **Arama**: bir `textview.Search`, metni görünümler arasında bulur ve vurgular:

```go
search := textview.NewSearch(cx)
textview.ProvideSearch(cx, search)
search.SetQuery("readme")
search.Open()
```

## Zengin metin düzenleme

`ui/richeditor.View` zengin metni temanın görünümüyle düzenler; `base/richeditor` stilsiz biçimidir. Telefonlarda uzun basış seçim yapar ve sistemin düzenleme menüsü Kopyala, Kes ve Yapıştır sunar.

Özel bir metin denetimi için `Ref.OpenEditMenu`, odaklanmış bir `core.Input` üzerinde sistemin düzenleme menüsünü açar.
