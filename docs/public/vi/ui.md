---
title: Tham chiếu thành phần
description: Các thành phần dùng nhiều nhất, biến thể, trạng thái và trợ năng của chúng.
group: Thành phần
order: 40
---

Đây là các thành phần của `ui`: có kiểu dáng, theo chủ đề và có trợ năng. Mỗi trang bắt đầu bằng ví dụ ngắn nhất. [Gallery](https://nsgo.dev/gallery/) trình diễn mọi thành phần trong trình duyệt.

## Thích ứng với thiết bị và cửa sổ

Thành phần có cùng kích thước, dạng và diện mạo trên mọi thiết bị. `ui.SetAdapt` ở gốc thích ứng chúng, từng cách riêng biệt:

```go
func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto, System: ui.SystemAuto})
	// ...
}
```

- `Touch` làm nút cao 40, 44 và 48 điểm, trường nhập cao bằng nút mặc định và hàng biểu mẫu cao ít nhất 48 điểm. `ui.TouchAuto` áp dụng trên màn hình cảm ứng, cả trong trình duyệt điện thoại.
- `Compact` mở hộp thoại, menu và bộ chọn dạng sheet từ dưới lên. `ui.CompactAuto` áp dụng khi cửa sổ hẹp hơn 600 điểm.
- `System` hiển thị công tắc của chính nền tảng. `ui.SystemAuto` áp dụng trên macOS và iOS; `ui.SystemOn` thêm Android. Trên iOS, nút, menu, ô chọn, tab phân đoạn, thanh tiến trình, thước đo và vòng quay cũng là của UIKit, bằng Liquid Glass từ iOS 26, `ui.FormList` là bảng của nó ([trang gồm các dòng](forms.md#trang-gồm-các-dòng)), và các phần biểu mẫu ở nơi khác theo kích thước của hệ thống; điều khiển cần thứ UIKit không có, như ô chọn có tìm kiếm, giữ giao diện của ui. `Symbol` bên cạnh `Icon` nêu SF Symbol hiển thị thay cho nó ở đó, như `ui.Button{Icon: lucide.Share, Symbol: "square.and.arrow.up"}`.
- Mỗi cách đều tắt cho đến khi được đặt; `ui.TouchOn` và `ui.CompactOn` áp dụng trên mọi thiết bị. `SetAdapt` sâu hơn áp dụng cho cây con của nó; để đổi một cách, hãy đổi `ui.AdaptOf(cx)`.

## Hành động

- [Button](ui/button.md): nút bấm, nút icon và liên kết.

## Văn bản và nhập liệu

- [Text](ui/text.md): đoạn văn, đoạn con và liên kết.
- [Input](ui/input.md): ô văn bản.
- [Checkbox](ui/checkbox.md), [Switch](ui/switch.md), [Select](ui/select.md) và [Slider](ui/slider.md).

## Tập hợp

- [List](ui/list.md): bao nhiêu dòng cũng được, có chọn.
- [Scroll](ui/scroll.md): scroll view có phân trang, bắt điểm, thu phóng và làm mới.

## Điều hướng

- [Tabs](ui/tabs.md): danh sách tab, điều khiển phân đoạn và thanh tab của hệ thống.

## Lớp phủ

- [Dialog](ui/dialog.md): modal, sheet và cảnh báo.
- [Menu](ui/menu.md): menu và menu ngữ cảnh.

## Toast

`ui.Toaster` hiển thị thông báo ngắn tự biến mất. `Limit` xếp hàng chúng, `ToastContent.Action` thêm nút, và `Toasts.Style` đổi kiểu dáng cho tất cả.

## Thêm trong gallery

Bảng, biểu đồ, trình soạn mã, văn bản định dạng, terminal, dock, bảng lệnh, và bộ chọn màu, ngày, emoji.

Một số thành phần lớn có thể sao chép vào ứng dụng để sửa: chat, trình soạn mã, đồ thị commit, xem diff, chọn tệp, sơ đồ luồng, trình soạn định dạng và terminal. Xem [Sao chép thành phần](copying-components.md).
