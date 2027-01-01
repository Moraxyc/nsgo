---
title: Erişilebilirlik
description: Ekran okuyucular ve klavyeler için etiketler, roller, değerler, eylemler ve odak.
group: Temel kavramlar
order: 32
---

`ui` bileşenleri zaten erişilebilirdir. Bu sayfa kendi oluşturduğunuz görünümler içindir.

## Ekran okuyucunun okudukları

- `Label`: söylenen. Etiketi olmayan bir metin içeriğini okur.
- `Role`: ne olduğu; örneğin `core.RoleButton`, `RoleHeader`, `RoleCheckbox` veya `RoleAdjustable`.
- `Hint`: etkinleştirmenin ne yaptığı.
- `LabelFunc` ve `HintFunc`, dil değişikliği gibi sinyalleri izler.
- `KeyShortcuts` (`KeyShortcutsFunc`), ekran okuyucuya denetimi hangi tuşların etkinleştirdiğini bildirir; `cx.OnKey` ile aynı biçimde, seçenekler arasında boşlukla yazılır, örneğin `"mod+k"` veya `"3 f5"`. Hiçbir tuşu bağlamaz: `cx.OnKey` işlevini de çağırın. `base.Button`, `base.Toggle`, `base.Checkbox` ve `base.MenuItem` bunu alır; `Shortcut` alanı olan `ui` denetimleri o kısayolu bildirir. macOS, Windows, Linux (GTK 4.18 ve sonrası) ve web bunu bildirir; iOS, Android ve diğer platformlarda bunun için bir özellik yoktur.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` bir grubu tek öğe olarak okur; böylece bir kartın adı ve fiyatı birlikte gelir:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` köşeli ok gibi süslemeleri gizler.
- `AccessibilityValue`, bir kaydırıcının sayısı gibi bir değer verir.
- `AccessibilityOrientation`, dikey bir kaydırıcı gibi bir denetimin yönünü söyler; `base.Slider` bunu ayarlar.
- `Checked`, `Selected`, `Expanded`, `Busy` ve `Invalid` bir denetimin durumunu bildirir.
- `AccessibilityCurrent`, sayfalamanın sayfası veya bir sihirbazın adımı gibi bir kümedeki geçerli öğeyi işaretler; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` ve `ui.Stepper` bunu ayarlar.

## Görünür etiketler

`LabelFor` bir metni bir denetime bağlar: metne basmak denetime odaklanır ve metin onu adlandırır.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` bir denetimi birkaç öğeden adlandırır.

## Eylemler

`AccessibilityActions`, bir ekran okuyucunun bir öğe üzerinde yapabileceklerini, örneğin artırma ve azaltmayı listeler; `OnAccessibilityAction` bunları işler.

```go
core.View{
	Role: core.RoleAdjustable,
	Label: "Quantity",
	AccessibilityValue: func() core.AccessibilityValue {
		return core.AccessibilityValue{Max: 10, Now: float32(n.Get()), Text: fmt.Sprintf("%d items", n.Get())}
	},
	AccessibilityActions: []core.AccessibilityAction{{Name: core.ActionIncrement}, {Name: core.ActionDecrement}},
	OnAccessibilityAction: func(name string) {
		if name == core.ActionIncrement {
			n.Update(func(v int) int { return v + 1 })
		} else {
			n.Update(func(v int) int { return v - 1 })
		}
	},
	Children: quantityControls,
}
```

## Canlı değişiklikler

`LiveRegion`, bir görünümün metni değiştiğinde onu duyurur. `core.LiveRegionPolite` bekler; `LiveRegionAssertive` araya girer. `cx.Announce` tek bir mesaj söyler.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Odak ve klavye

Masaüstünde, web'de ve Apple TV'de basış alan görünümler Tab durağıdır. Return ve Boşluk odaklanmış görünüme basar; ok tuşları sekmeler, radyo grupları ve menüler arasında gezinir.

- `NoFocus` bir durağı kaldırır; `Focusable` ekler.
- `Style.FocusVisible` odak halkasını yalnızca klavye odağında çizer.
- `Ref.Focus()` odağı taşır; `core.FocusedRef(cx)` odağın nerede olduğunu hatırlar, sonra geri yüklemek için.
- Donanım klavyeli telefonlar da basılabilir öğelere odaklanabilir.

## Kullanıcının ayarları

`cx.Env()`, `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` ve `RTL()` bildirir. Metin, `NoFontScaling` ayarlanmadıkça kullanıcının metin boyutunu izler.
