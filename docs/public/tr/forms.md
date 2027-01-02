---
title: Formlar
description: Metin alanları, odak, klavye, seçimler ve doğrulama.
group: Temel kavramlar
order: 28
---

## Metin alanları

`ui.Input` platformun metin alanıdır. `Value` ve `OnChange` ile metni uygulama tutar:

```go
name, email := core.NewSignal(cx, ""), &core.Ref{}

ui.Input{
	Value:         name.Get,
	OnChange:      name.Set,
	Placeholder:   "Your name",
	ReturnKeyType: core.ReturnKeyNext,
	OnSubmit:      func(string) { email.Focus() },
}
```

- `Masked` karakterleri gizler; `Multiline` sarar ve büyür.
- `Readonly` seçmeye izin verir ama düzenlemeye izin vermez; `Disabled` onu kapatır.
- `KeyboardType`, `core.KeyboardEmail` gibi telefon klavyesini seçer.
- `AutoComplete` sisteme neyi otomatik dolduracağını söyler.
- `MaxLength` uzunluğu sınırlar.
- `OnKeyPress` ve `OnPaste` tuşları ve yapıştırmaları dinler.
- `Suggest`, bir `ui.SuggestList` ile `@` veya başka bir tetikleyiciden sonra tamamlamalar önerir.

## Odak ve klavye

`Ref.Focus()` bir alana odaklanır; `cx.DismissKeyboard()` telefon klavyesini kapatır. `OnFocus` ve `OnBlur` odağı izler.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

İçeriği `core.EnvKeyboard` ile telefon klavyesinin üstünde tutun; klavyenin animasyonuyla birlikte hareket eder:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Bir kaydırma görünümü sürüklerken klavyeyi gizleyebilir:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Seçimler

- `ui.Switch`: hemen uygulanan bir ayar.
- `ui.Checkbox`: işaretli, işaretsiz veya karışık.
- `ui.RadioGroup` ve `ui.Radio`: birkaç seçenekten biri.
- `ui.Select`: açılır menüde veya sayfada birçok seçenekten biri.
- `ui.NumberInput`: `Min`, `Max`, `Step` ve `Precision` içeren bir sayı.
- `ui.DatePicker` (`DefaultMonth` boşken açıldığı aydır), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` ve `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` rakamların yanında harfleri de alır).

```go
notifications := core.NewSignal(cx, true)
ui.Switch{Checked: notifications.Get, OnChange: notifications.Set, Label: "Notifications"}

size := core.NewSignal(cx, "m")
ui.Select[string]{
	Options:  []ui.Option[string]{{Value: "s", Label: "Small"}, {Value: "m", Label: "Medium"}, {Value: "l", Label: "Large"}},
	Value:    size.Get,
	OnChange: size.Set,
	Label:    "Size",
}
```

```go
gravity := core.NewSignal(cx, 9.81)
ui.NumberInput{Value: gravity.Get, OnChange: gravity.Set, Min: 0, Max: 100, Step: 0.1, Precision: 0.01, Label: "Gravity"}
```

## Gruplanmış satırlar

`ui.FormSection` satırları bir kartın üzerine, üstte başlık, altta dipnot ve satırlar arasında ayırıcıyla koyar. `ui.FormRow` bir satırdır: bir başlık, bir ayrıntı, bir simge veya bir denetim.

- `CardStyle` kartı değiştirir; `DividerInset` ayırıcıları ayarlar.
- `LeadingWidth`, `TileSize` ve `MinHeight` bir satırı boyutlandırır.
- `TileColor` ve `IconColor` bir simgeyi ve karosunu renklendirir, `SymbolFunc` ve `IconColorFunc` simgenin bir durumu izlemesini sağlar, `TitleMaxLines` ve `DetailMaxLines` metin satırlarını sınırlar, `ValueStyle` değeri biçimlendirir, `Accessory: ui.FormRowAccessoryExternal` ise uygulamadan çıkan bir satırı okla bitirir.
- `IconVariant: ui.FormRowIconPlain`, bir durumun simgesi gibi, simgeyi karosuz ve kendi renginde gösterir.
- `Menu` satırın bağlam menüsüdür; `SwipeLeading` ve `SwipeTrailing` ise yana kaydırınca ortaya çıkan eylemlerdir ve ekran okuyucular da bunları sunar. Sonuna kadar kaydırmak, ilk eylem `ui.SwipeActionDanger` ise onu çalıştırır.
- Tek seçim için bölümü `base.RadioGroup` ile sarın ve satırlara `Role: core.RoleRadio` ile `Checked` olan satırda onay işareti gösteren `Accessory: ui.FormRowAccessoryCheck` verin. `ui.FormList` içinde grubu kullanmayın.

## Satırlardan oluşan bir sayfa

`ui.FormList` kayan bir bölümler sayfasıdır: ayarlar, bir form veya güne göre gruplanmış binlerce satır. `ui.Adapt{System: ui.SystemAuto}` ile iOS'ta sistemin kendi tablosudur; hücreleri, kaydırma eylemleri, menüleri ve büyük metniyle bir `UITableView`. Başka yerlerde `ui` görünümündedir ve uzun bir `core.Each`'in satırlarını ekrana girdikçe oluşturur.

```go
ui.FormList{
	OnRefresh: reload, Refreshing: refreshing.Get,
	OnLoadMore: nextPage, LoadingMore: loading.Get,
	Children: []core.Node{
		core.Each(days.Get, func(d Day) string { return d.Name }, func(cx *core.Scope, day func() Day, _ func() int) core.Node {
			return ui.FormSection{TitleFunc: func() string { return day().Name }, Children: []core.Node{
				core.Each(func() []Build { return day().Builds }, func(b Build) int { return b.ID }, func(cx *core.Scope, build func() Build, _ func() int) core.Node {
					return ui.FormRow{
						Icon: lucide.CircleCheck, Symbol: "checkmark.circle.fill", IconVariant: ui.FormRowIconPlain, IconColor: core.ColorSuccess,
						TitleFunc: func() string { return build().Title }, DetailFunc: func() string { return build().Branch },
						Value:         func() string { return build().Took },
						OnPress:       func() { open(build().ID) },
						Menu:          []core.Node{ui.MenuItem{Text: "Copy link", Symbol: "link", OnSelect: func() { copyLink(build()) }}},
						SwipeTrailing: []ui.SwipeAction{{Label: "Delete", Symbol: "trash", Variant: ui.SwipeActionDanger, OnPress: func() { remove(build().ID) }}},
					}
				}),
			}}
		}),
	},
}
```

- Çocukları `ui.FormSection`'lar, `ui.FormRow`'lar, diğer tüm görünümler ve bunları ekleyip kaldıran `core.Each` ve `core.Show` gibi bölgelerdir. `ui.FormField` veya bir günlük alıntısı gibi `ui.FormRow` olmayan bir görünüm, iOS'ta bir hücrenin içinde, kart genişliğinde ve kendi yüksekliğinde gösterilir. Kendi satırınızın yan iç boşluğu olarak `ui.FormRowMargin(cx)` kullanın; böylece metinleri diğer satırlarınkiyle aynı yerde başlar ve biter.
- Büyük başlık için `Ref`'i bir `ui.NavHeader`'ın `Scroll` alanına verin. `Ref.RevealKey(id, core.RevealOptions{})`, bir `core.Each`'in satırına anahtarıyla kaydırır.
- `OnLoadMore` sona yakın çalışır; `LoadingMore` true döndürürken çalışmaz ve orada dönen bir gösterge görünür.
- Sonunu güvenli alandan, `ui.TabShell`'in yüzen çubuğundan ve klavyeden uzak tutar: bunlar için iç boşluk eklemeyin.
- `Leading`, `Below` veya `Style` gibi sistem hücresinde olmayanı isteyen bir satır, hücresinin içinde `ui` görünümünü korur.

## Doğrulama

Kurallar uygulamaya aittir: hatayı bir sinyalde tutun, `OnSubmit` veya `OnBlur` içinde ayarlayın ve `core.Show` ile gösterin:

```go
address := core.NewSignal(cx, "")
err := core.NewSignal(cx, "")
core.VStack(core.Style{Gap: 4},
	ui.Input{
		Value:    address.Get,
		OnChange: func(v string) { address.Set(v); err.Set("") },
		Label:    "Email",
		OnSubmit: func(string) {
			if !strings.Contains(address.Get(), "@") {
				err.Set("Enter an email address.")
			}
		},
	},
	core.Show{
		When: func() bool { return err.Get() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: err.Get, Style: core.Style{FontSize: 12, Color: core.ColorDanger}}
		},
	},
)
```

Çevreleyen görünümün `Ref`'inde `AnimateLayout` çağırmak mesajın girişini canlandırır.
