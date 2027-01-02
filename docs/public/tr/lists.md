---
title: Listeler ve kaydırma
description: Yerel kaydırma görünümleri ve yalnızca ekrandaki satırları oluşturan listeler.
group: Temel kavramlar
order: 26
---

## Bir kaydırma görünümü

`core.Scroll` platformun kendi kaydırma görünümüdür: savurma, sekme ve kaydırma çubukları yereldir. Çocuklar bir sütunda, `Horizontal` ile bir satırda dizilir.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Kaydırma çubuğunun kenarda kalması için iç boşluğu kaydırma görünümünün çevresine değil, içeriğe koyun.

- `Behavior` sayfalama, yapışma, sekme ve klavyenin ne zaman gizleneceğini ayarlar.
- `OnRefresh` ve `Refreshing` yenilemek için çekmeyi ekler.
- `OnLoadMore`, sonraki sayfayı yüklemek için sona yakın çalışır; `LoadingMore` true döndürürken çalışmaz.
- `MinZoomScale` ve `MaxZoomScale` iki parmakla yakınlaştırmaya izin verir.
- `OnScroll` kaymayı bildirir; `Ref`, `ScrollTo`, `ScrollToEnd` ve `ScrollBy` ile koddan, `RevealKey` ile de bir `core.Each`'in satırına kaydırır.

```go
page := core.Scroll{
	OnScroll: func(e core.ScrollEvent) { y.Set(e.Offset.Y) },
	Behavior: core.ScrollBehavior{
		Paging:                    true,
		KeyboardDismissMode:       core.KeyboardDismissOnDrag,
		KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
	},
	Children: []core.Node{...},
}
```

## Bir liste

`core.List` istenen sayıda satır gösterir ve yalnızca ekrana yakın olanları oluşturur. `Count` kaç tane olduğunu söyler, `Row` birini oluşturur ve `Key` her satırı öğesiyle birlikte tutar.

```go
core.List{
	Count:         func() int { return len(items.Get()) },
	Key:           func(i int) any { return items.Get()[i].ID },
	EstimatedSize: 56,
	Row: func(cx *core.Scope, r core.ListRow) core.Node {
		return core.VStack(core.Style{Padding: core.All(12)},
			core.Text{ContentFunc: func() string { return items.Get()[r.Index()].Title }},
		)
	},
}
```

Satırlar yeniden kullanılır: `r.Index()`'i satırı oluştururken bir kez değil, `ContentFunc` gibi fonksiyonların içinde okuyun.

- `Header`, `Footer`, `Empty` ve `Separator` satırların çevresini ve arasını doldurur.
- `NumColumns` bir ızgara yapar; `Horizontal` yatay kaydırır.
- `StickyHeaderIndices`, bölüm başlıkları gibi satırları sabitler.
- `OnLoadMore`, sonraki sayfayı yüklemek için sona yakın çalışır.
- `Alignment: core.ListAlignEnd` sondan başlar ve bir sohbet gibi yeni satırları izler.
- `Ref.ScrollToIndex` bir satıra kaydırır.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Gruplanmış listeler

`ui.FormList`, ayarlar veya güne göre öğeler gibi satırları kartlar üzerinde, başlıklı bölümler halinde gösterir; `ui.Adapt.System` açıkken iOS'ta sistemin kendi tablosudur: [satırlardan oluşan bir sayfa](forms.md#satırlardan-oluşan-bir-sayfa).

## Tablolar

`base/datatable`, yapışkan başlık, sabit sütunlar, sıralama, seçim ve yeniden boyutlandırılabilen, taşınabilen sütunlarla bir milyon satır gösterir. `base.Table` küçük veriler için basit bir tablodur; `base/plot` grafik çizer.
