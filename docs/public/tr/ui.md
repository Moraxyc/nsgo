---
title: Bileşen başvurusu
description: En çok kullanılan bileşenler, varyantları, durumları ve erişilebilirlikleri.
group: Bileşenler
order: 40
---

Bunlar `ui` bileşenleridir: stilli, temalı ve erişilebilir. Her sayfa en kısa örnekle başlar. [Galeri](https://nsgo.dev/gallery/) her bileşeni tarayıcıda gösterir.

## Cihazlara ve pencerelere uyum

Bileşenler her cihazda aynı boyutta, biçimde ve görünümdedir. Kökte `ui.SetAdapt` onları her yönden ayrı ayrı uyarlar:

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch` düğmeleri 40, 44 ve 48 nokta, alanları varsayılan bir düğme kadar, form satırlarını en az 48 nokta yüksek yapar. `ui.TouchAuto` bunu dokunmatik ekranlarda, telefon tarayıcısında da uygular.
- `Compact` iletişim kutularını, menüleri ve seçicileri alttan sayfa olarak açar. `ui.CompactAuto` bunu pencere 600 noktadan dar olduğu sürece uygular.
- `System` platformun kendi anahtarını gösterir. `ui.SystemAuto` bunu macOS ve iOS'ta uygular; `ui.SystemOn` Android'i de ekler. iOS'ta düğmeler, menüler, seçim kutuları, bölmeli sekmeler, ilerleme çubukları, göstergeler ve dönen yükleme göstergeleri de UIKit'in kendi denetimleridir (iOS 26'dan itibaren Liquid Glass), `ui.FormList` onun tablosudur ([satırlardan oluşan bir sayfa](forms.md#satırlardan-oluşan-bir-sayfa)) ve başka yerlerdeki form bölümleri sistemin ölçülerini alır; aranabilir seçim kutusu gibi UIKit'te olmayanı isteyen denetim ui görünümünü korur. `Icon` yanındaki `Symbol`, orada onun yerine gösterilen SF Symbol'ü belirtir, örneğin `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- Her yön ayarlanana kadar kapalıdır; `ui.TouchOn` ve `ui.CompactOn` onu her cihazda uygular. Daha derindeki bir `SetAdapt` kendi alt ağacında geçerlidir; tek bir yönü değiştirmek için `ui.AdaptOf(cx)` değerini değiştirin.

## Eylemler

- [Button](ui/button.md): düğmeler, simge düğmeleri ve bağlantılar.

## Metin ve giriş

- [Text](ui/text.md): paragraflar, parçalar ve bağlantılar.
- [Input](ui/input.md): metin alanları.
- [Checkbox](ui/checkbox.md), [Switch](ui/switch.md), [Select](ui/select.md) ve [Slider](ui/slider.md).

## Koleksiyonlar

- [List](ui/list.md): seçimli, istenen sayıda satır.
- [Scroll](ui/scroll.md): sayfalama, yapışma, yakınlaştırma ve yenilemeli kaydırma görünümleri.

## Gezinme

- [Tabs](ui/tabs.md): sekme listeleri, bölümlü denetimler ve sistem sekme çubuğu.

## Katmanlar

- [Dialog](ui/dialog.md): modallar, sayfalar ve uyarılar.
- [Menu](ui/menu.md): menüler ve bağlam menüleri.

## Bildirim balonları

`ui.Toaster`, kendiliğinden kaybolan kısa mesajlar gösterir. `Limit` onları sıraya koyar, `ToastContent.Action` bir düğme ekler, `Toasts.Style` hepsinin stilini değiştirir.

## Galeride daha fazlası

Tablolar, grafikler, kod düzenleyici, zengin metin, terminal, dock, komut paleti ve renk, tarih ve emoji seçicileri.

Bazı büyük bileşenler düzenlemek için uygulamanıza kopyalanabilir: sohbet, kod düzenleyici, commit grafiği, diff görünümü, dosya seçici, akış diyagramı, zengin düzenleyici ve terminal. [Bileşen kopyalama](copying-components.md) bölümüne bakın.
