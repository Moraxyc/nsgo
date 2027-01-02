---
title: Danh sách và cuộn
description: Scroll view native và danh sách chỉ dựng các dòng trên màn hình.
group: Khái niệm cốt lõi
order: 26
---

## Scroll view

`core.Scroll` là scroll view của chính nền tảng: quán tính, nảy và thanh cuộn đều native. Các con xếp thành cột, hoặc thành hàng với `Horizontal`.

```go
core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
	core.VStack(core.Style{Padding: core.All(16), Gap: 12}, rows...),
}}
```

Đặt padding cho nội dung, không đặt quanh scroll view, để thanh cuộn nằm sát mép.

- `Behavior` đặt phân trang, bắt điểm, độ nảy và lúc ẩn bàn phím.
- `OnRefresh` và `Refreshing` thêm kéo để làm mới.
- `OnLoadMore` chạy khi gần cuối, để tải trang tiếp, và không chạy trong lúc `LoadingMore` trả về true.
- `MinZoomScale` và `MaxZoomScale` cho phép phóng to bằng hai ngón.
- `OnScroll` báo độ dịch; `Ref` cuộn từ mã bằng `ScrollTo`, `ScrollToEnd` và `ScrollBy`, và đến dòng của một `core.Each` bằng `RevealKey`.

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

## Danh sách

`core.List` hiển thị bao nhiêu dòng cũng được và chỉ dựng những dòng gần màn hình. `Count` cho biết số dòng, `Row` dựng một dòng, và `Key` giữ mỗi dòng với mục của nó.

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

Dòng được tái sử dụng: đọc `r.Index()` bên trong các hàm như `ContentFunc`, không đọc một lần khi dựng dòng.

- `Header`, `Footer`, `Empty` và `Separator` lấp quanh và giữa các dòng.
- `NumColumns` tạo lưới; `Horizontal` cuộn ngang.
- `StickyHeaderIndices` ghim dòng, như tiêu đề mục.
- `OnLoadMore` chạy khi gần cuối, để tải trang tiếp.
- `Alignment: core.ListAlignEnd` bắt đầu từ cuối và theo dòng mới, như khung chat.
- `Ref.ScrollToIndex` cuộn đến một dòng.

```go
core.List{Ref: list, Count: count, EstimatedSize: 64, Row: row, OnLoadMore: loadMore,
	StickyHeaderIndices: headers(cx), Footer: core.View{Style: core.Style{Height: core.Pt(24)}}}
```

## Danh sách theo nhóm

`ui.FormList` hiển thị các dòng trên thẻ, trong các mục có tiêu đề, như cài đặt hoặc các mục theo ngày, và trên iOS là bảng của chính hệ thống khi bật `ui.Adapt.System`: [trang gồm các dòng](forms.md#trang-gồm-các-dòng).

## Bảng

`base/datatable` hiển thị một triệu dòng với tiêu đề dính, cột cố định, sắp xếp, chọn, và cột đổi kích thước, di chuyển được. `base.Table` là bảng đơn giản cho dữ liệu nhỏ, và `base/plot` vẽ biểu đồ.
