---
title: Списки и прокрутка
description: Нативные прокручиваемые представления и списки, строящие только строки на экране.
group: Основные концепции
order: 26
---

## Прокручиваемое представление

`core.Scroll` — собственное прокручиваемое представление платформы: инерция, отскок и полосы прокрутки нативные. Дети укладываются в колонку или, с `Horizontal`, в строку.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Ставьте отступы на содержимое, а не вокруг прокручиваемого представления, чтобы полоса прокрутки оставалась у края.

- `Behavior` задаёт постраничную прокрутку, привязку, отскок и момент скрытия клавиатуры.
- `OnRefresh` и `Refreshing` добавляют «потянуть для обновления».
- `OnLoadMore` срабатывает у конца, чтобы загрузить следующую страницу, но не пока `LoadingMore` возвращает true.
- `MinZoomScale` и `MaxZoomScale` разрешают масштабирование щипком.
- `OnScroll` сообщает смещение; `Ref` прокручивает из кода через `ScrollTo`, `ScrollToEnd` и `ScrollBy`, а к строке `core.Each` — через `RevealKey`.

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

## Список

`core.List` показывает любое число строк и строит только те, что рядом с экраном. `Count` говорит, сколько их, `Row` строит одну, а `Key` держит каждую строку при своём элементе.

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

Строки переиспользуются: читайте `r.Index()` внутри функций вроде `ContentFunc`, а не один раз при построении строки.

- `Header`, `Footer`, `Empty` и `Separator` заполняют пространство вокруг и между строками.
- `NumColumns` делает сетку; `Horizontal` прокручивает горизонтально.
- `StickyHeaderIndices` закрепляет строки, например заголовки разделов.
- `OnLoadMore` срабатывает у конца, чтобы загрузить следующую страницу.
- `Alignment: core.ListAlignEnd` начинает с конца и следует за новыми строками, как чат.
- `Ref.ScrollToIndex` прокручивает к строке.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Группированные списки

`ui.FormList` показывает строки на карточках, в разделах с заголовками, например настройки или элементы по дням, а на iOS — как собственную таблицу системы, когда включён `ui.Adapt.System`: [страница строк](forms.md#страница-строк).

## Таблицы

`base/datatable` показывает миллион строк с закреплённым заголовком, фиксированными колонками, сортировкой, выделением и колонками, которые можно растягивать и перемещать. `base.Table` — простая таблица для небольших данных, а `base/plot` рисует графики.
