---
title: Button
description: Nút bấm, biến thể và kích thước, nút icon và liên kết.
group: Thành phần
order: 41
---

`ui.Button` chạy `OnPress` khi được nhấn.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Biến thể và kích thước

- `Variant`: `ButtonPrimary` (mặc định), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` hoặc `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` hoặc `SizeLarge`. Kích thước cảm ứng của [`ui.SetAdapt`](../ui.md) làm nút cao hơn.
- `Icon` thêm icon phía trước; `Flex` chia chiều rộng của một hàng.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` bố cục nút, ví dụ để lấp đầy vùng chứa:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Nút icon

`ui.IconButton` chỉ là một icon. Hãy cho nó một `Label`: trình đọc màn hình đọc nó, và máy tính hiện nó dạng tooltip.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Trạng thái

`Disabled` nhận một hàm, nên theo được signal:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy` hiện vòng quay và bỏ qua lần nhấn khi hành động đang chạy. `BusyLabel` hiện thông báo bên cạnh.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut` hiện phím sau văn bản, như `⌘↩`. Ứng dụng tự gắn phím.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Liên kết

`ui.Link{Text: "Docs", Href: "/docs"}` là liên kết màu nhấn.

## Trợ năng

Nút được đọc là nút, tên theo văn bản của nó; `Label` thay tên. Return và Space nhấn nút đang focus.

Cần nút với giao diện riêng? Dùng [`base.Button`](../authoring/base.md#button).
