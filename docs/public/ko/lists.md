---
title: 리스트와 스크롤
description: 네이티브 스크롤 뷰와, 화면의 행만 만드는 리스트.
group: 핵심 개념
order: 26
---

## 스크롤 뷰

`core.Scroll`은 플랫폼의 스크롤 뷰로, 관성, 바운스, 스크롤바가 네이티브입니다. 자식은 세로로, `Horizontal`이면 가로로 쌓입니다.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

패딩은 스크롤 뷰 바깥이 아니라 내용에 두어 스크롤바를 가장자리에 붙이세요.

- `Behavior`는 페이징, 스냅, 바운스, 키보드를 닫는 시점을 설정합니다.
- `OnRefresh`와 `Refreshing`으로 당겨서 새로고침합니다.
- `OnLoadMore`는 끝에 가까워지면 실행되어 다음 페이지를 불러오며, `LoadingMore`가 true를 반환하는 동안에는 실행되지 않습니다.
- `MinZoomScale`과 `MaxZoomScale`로 핀치 줌을 허용합니다.
- `OnScroll`은 오프셋을 보고하고, `Ref`의 `ScrollTo`, `ScrollToEnd`, `ScrollBy`로 코드에서 스크롤하며, `RevealKey`로 `core.Each`의 행까지 스크롤합니다.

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

## 리스트

`core.List`는 원하는 수의 행을 보여 주며, 화면 근처의 행만 만듭니다. `Count`가 행 수, `Row`가 행 하나를 만들고, `Key`가 각 행을 항목에 묶습니다.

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

행은 재사용되므로, 행을 만들 때 한 번 읽지 말고 `ContentFunc` 같은 함수 안에서 `r.Index()`를 읽으세요.

- `Header`, `Footer`, `Empty`, `Separator`가 행 앞뒤와 사이를 채웁니다.
- `NumColumns`는 그리드를, `Horizontal`은 가로 스크롤을 만듭니다.
- `StickyHeaderIndices`는 섹션 제목 같은 행을 고정합니다.
- `OnLoadMore`는 끝에 가까워지면 실행되어 다음 페이지를 불러옵니다.
- `Alignment: core.ListAlignEnd`는 채팅처럼 끝에서 시작해 새 행을 따라갑니다.
- `Ref.ScrollToIndex`는 행으로 스크롤합니다.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## 그룹으로 묶은 리스트

`ui.FormList`는 설정이나 날짜별 항목 같은 행을 제목이 있는 섹션으로 나누어 카드에 보여 주고, `ui.Adapt.System`이 켜져 있으면 iOS에서는 시스템 자체의 테이블이 됩니다. [행으로 된 페이지](forms.md#행으로-된-페이지)를 보세요.

## 표

`base/datatable`은 고정 헤더, 고정 열, 정렬, 선택, 열 크기 조절과 이동과 함께 백만 행을 보여 줍니다. `base.Table`은 적은 데이터용 일반 표이고, `base/plot`은 차트를 그립니다.
