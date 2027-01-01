---
title: Trợ năng
description: Nhãn, vai trò, giá trị, hành động và focus cho trình đọc màn hình và bàn phím.
group: Khái niệm cốt lõi
order: 32
---

Các thành phần của `ui` đã có trợ năng. Trang này dành cho các view bạn tự dựng.

## Trình đọc màn hình đọc gì

- `Label`: nội dung được đọc. Văn bản không có nhãn sẽ đọc nội dung của nó.
- `Role`: nó là gì, như `core.RoleButton`, `RoleHeader`, `RoleCheckbox` hay `RoleAdjustable`.
- `Hint`: kích hoạt nó sẽ làm gì.
- `LabelFunc` và `HintFunc` theo signal, như khi đổi ngôn ngữ.
- `KeyShortcuts` (`KeyShortcutsFunc`) cho trình đọc màn hình biết phím nào kích hoạt điều khiển, viết như trong `cx.OnKey` và ngăn cách các lựa chọn bằng dấu cách, như `"mod+k"` hoặc `"3 f5"`. Nó không gán phím nào: hãy gọi cả `cx.OnKey`. `base.Button`, `base.Toggle`, `base.Checkbox` và `base.MenuItem` nhận nó, còn các điều khiển của `ui` có `Shortcut` sẽ báo phím tắt đó. macOS, Windows, Linux (GTK 4.18 trở lên) và web báo nó; iOS, Android và các nền tảng khác không có thuộc tính cho việc này.

```go
core.View{
	Role:  core.RoleButton,
	Label: "Add to cart",
	Hint:  "Adds the item and opens the cart",
	OnPress: add,
	Children: []core.Node{core.Icon{SVGFunc: lucide.ShoppingCart}},
}
```

`Accessible` đọc một nhóm như một phần tử, để tên và giá của một thẻ được đọc cùng nhau:

```go
core.View{Accessible: true, Label: "Apples, $1.20 a kilo", Children: []core.Node{
	core.Text{Content: "Apples"},
	core.Text{Content: "$1.20 a kilo"},
}}
```

- `AccessibilityElementsHidden` ẩn phần trang trí, như mũi tên.
- `AccessibilityValue` cho một giá trị, như số của thanh trượt.
- `AccessibilityOrientation` cho biết hướng của một điều khiển, như thanh trượt dọc; `base.Slider` tự đặt nó.
- `Checked`, `Selected`, `Expanded`, `Busy` và `Invalid` báo trạng thái của điều khiển.
- `AccessibilityCurrent` đánh dấu mục hiện tại của một tập hợp, như trang của phân trang hoặc bước của trình hướng dẫn; `base.Pagination`, `base.Link`, `ui.Breadcrumbs` và `ui.Stepper` tự đặt nó.

## Nhãn hiển thị

`LabelFor` gắn văn bản với một điều khiển: nhấn vào văn bản sẽ đưa focus vào điều khiển, và văn bản đặt tên cho nó.

```go
field := new(core.Ref)
return core.View{Children: []core.Node{
	core.Text{Content: "Email", LabelFor: field},
	base.Input{Ref: field},
}}
```

`LabelledBy` đặt tên cho điều khiển từ nhiều phần tử.

## Hành động

`AccessibilityActions` liệt kê những gì trình đọc màn hình làm được trên một phần tử, như tăng và giảm; `OnAccessibilityAction` xử lý chúng.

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

## Thay đổi trực tiếp

`LiveRegion` thông báo văn bản của view khi nó đổi. `core.LiveRegionPolite` chờ; `LiveRegionAssertive` ngắt lời. `cx.Announce` đọc một thông báo.

```go
core.Text{ContentFunc: func() string { return fmt.Sprintf("%d items in the basket", count.Get()) },
	LiveRegion: core.LiveRegionPolite}
```

## Focus và bàn phím

Trên máy tính, web và Apple TV, các view nhận nhấn là điểm dừng Tab. Return và Space nhấn view đang focus, và phím mũi tên di chuyển qua tab, nhóm radio và menu.

- `NoFocus` bỏ một điểm dừng; `Focusable` thêm một điểm dừng.
- `Style.FocusVisible` vẽ vòng focus chỉ khi focus bằng bàn phím.
- `Ref.Focus()` chuyển focus; `core.FocusedRef(cx)` nhớ focus đang ở đâu, để khôi phục sau.
- Điện thoại có bàn phím vật lý cũng focus được phần tử nhấn được.

## Cài đặt của người dùng

`cx.Env()` báo `ScreenReader()`, `ReduceMotion()`, `IncreaseContrast()`, `FontScale()` và `RTL()`. Văn bản theo cỡ chữ của người dùng trừ khi đặt `NoFontScaling`.
