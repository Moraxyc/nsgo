---
title: Menu
description: Menu, menu ngữ cảnh và các mục của chúng.
group: Thành phần
order: 52
---

`ui.Menu` mở các mục từ một nút, hoặc dạng sheet từ dưới lên trong cửa sổ nhỏ với [`ui.SetAdapt`](../ui.md).

```go preview=menu/basic height=280
ui.Menu{Trigger: ui.Button{Text: "Actions", Variant: ui.ButtonSecondary}, Children: []core.Node{
	ui.MenuItem{Text: "Rename", Icon: lucide.Pencil, OnSelect: rename},
	ui.MenuItem{Text: "Duplicate", Shortcut: "mod+d", OnSelect: duplicate},
	ui.MenuSeparator{},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Menu tự mở và đóng; `Open` và `OnOpenChange` cho ứng dụng điều khiển nó.

## Mục

- `ui.MenuItem`: `Text`, `Icon`, `Shortcut` và `OnSelect`. `Checked` hiện dấu tích; `Disabled` vô hiệu hóa; `ui.MenuItemDanger` đánh dấu nó là thao tác hủy hoại.
- `ui.MenuLabel` làm tiêu đề cho nhóm; `ui.MenuSeparator` ngăn các nhóm.
- `ui.Submenu` chứa thêm mục. `TextFunc` đổi chữ của nó tại chỗ; `Key` giữ nó mở khi hàng chứa nó được vẽ lại.

```go preview=menu/checked height=320
ui.Menu{Trigger: ui.Button{Text: "View", Variant: ui.ButtonGhost}, Children: []core.Node{
	ui.MenuLabel{Text: "Sort by"},
	ui.MenuItem{Text: "Name", Checked: func() bool { return sort.Get() == "name" }, OnSelect: func() { sort.Set("name") }},
	ui.MenuItem{Text: "Date", Checked: func() bool { return sort.Get() == "date" }, OnSelect: func() { sort.Set("date") }},
	ui.MenuSeparator{},
	ui.Submenu{Text: "Share", Children: []core.Node{
		ui.MenuItem{Text: "Copy link", OnSelect: copyLink},
		ui.MenuItem{Text: "Email", OnSelect: emailLink},
	}},
}}
```

## Menu ngữ cảnh

`ui.ContextMenu` mở các mục khi nhấp chuột phải, hoặc nhấn giữ trên màn hình cảm ứng:

```go preview=menu/context height=220
ui.ContextMenu{Trigger: fileRow, Children: []core.Node{
	ui.MenuItem{Text: "Open", OnSelect: open},
	ui.MenuItem{Text: "Delete", Variant: ui.MenuItemDanger, OnSelect: remove},
}}
```

Với `System` trong [`ui.SetAdapt`](../ui.md), iOS hiển thị menu ngữ cảnh của chính hệ thống: nút kích hoạt được nhấc lên, bo góc theo `Style.CornerRadius` của menu, và các mục cùng menu con hiện bên cạnh. Hệ thống không báo khi menu mở hay đóng, nên menu đặt `Open`, `OnOpenChange`, `OnCancel` hoặc `NoLongPress`, hay có mục iOS không vẽ được, giữ giao diện của ui.

## Bàn phím

Escape hoặc nhấn ra ngoài đóng menu. Phím mũi tên di chuyển qua các mục, mũi tên phải mở menu con, và Return chọn.

Cần giao diện riêng? Dùng [`base.Menu`](../authoring/base.md#menu).
