---
title: Biểu mẫu
description: Ô văn bản, focus, bàn phím, lựa chọn và kiểm tra hợp lệ.
group: Khái niệm cốt lõi
order: 28
---

## Ô văn bản

`ui.Input` là ô văn bản của nền tảng. Với `Value` và `OnChange`, ứng dụng giữ văn bản:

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

- `Masked` ẩn ký tự; `Multiline` xuống dòng và giãn ra.
- `Readonly` cho chọn nhưng không cho sửa; `Disabled` vô hiệu hóa nó.
- `KeyboardType` chọn bàn phím điện thoại, như `core.KeyboardEmail`.
- `AutoComplete` cho hệ thống biết cần tự điền gì.
- `MaxLength` giới hạn độ dài.
- `OnKeyPress` và `OnPaste` nghe phím và thao tác dán.
- `Suggest` với `ui.SuggestList` gợi ý sau `@` hoặc ký tự kích hoạt khác.

## Focus và bàn phím

`Ref.Focus()` đưa focus vào ô; `cx.DismissKeyboard()` đóng bàn phím điện thoại. `OnFocus` và `OnBlur` theo dõi focus.

```go
email := &core.Ref{}
ui.Input{Ref: email, Placeholder: "you@example.com"}
email.Focus()
```

Giữ nội dung phía trên bàn phím điện thoại bằng `core.EnvKeyboard`; nó di chuyển theo hoạt ảnh của bàn phím:

```go
core.VStack(core.Style{
	Padding:    core.All(16),
	PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard},
	Gap:        12,
}, form...)
```

Scroll view có thể ẩn bàn phím khi kéo:

```go
core.Scroll{Behavior: core.ScrollBehavior{
	KeyboardDismissMode:       core.KeyboardDismissOnDrag,
	KeyboardShouldPersistTaps: core.KeyboardTapsHandled,
}, Children: []core.Node{form}}
```

## Lựa chọn

- `ui.Switch`: cài đặt có hiệu lực ngay.
- `ui.Checkbox`: đã chọn, chưa chọn hoặc hỗn hợp.
- `ui.RadioGroup` và `ui.Radio`: một trong vài lựa chọn.
- `ui.Select`: một trong nhiều lựa chọn, trong menu thả xuống hoặc sheet.
- `ui.NumberInput`: một số với `Min`, `Max`, `Step` và `Precision`.
- `ui.DatePicker` (`DefaultMonth` là tháng mở ra khi chưa có giá trị), `ui.TimeField`, `ui.ColorPicker`, `ui.TagInput` và `ui.OtpInput` (`Validation: base.OtpInputAlphanumeric` nhận cả chữ cái lẫn chữ số).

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

## Dòng theo nhóm

`ui.FormSection` đặt các dòng lên một thẻ, có tiêu đề phía trên, chân phía dưới và đường phân cách giữa các dòng. `ui.FormRow` là một dòng: tiêu đề, chi tiết, icon hoặc điều khiển.

- `CardStyle` đổi thẻ; `DividerInset` chỉnh đường phân cách.
- `LeadingWidth`, `TileSize` và `MinHeight` định kích thước một dòng.
- `TileColor` và `IconColor` tô màu biểu tượng và ô của nó, `SymbolFunc` và `IconColorFunc` cho biểu tượng đi theo một trạng thái, `TitleMaxLines` và `DetailMaxLines` giới hạn số dòng chữ, `ValueStyle` định kiểu giá trị, còn `Accessory: ui.FormRowAccessoryExternal` kết thúc một dòng rời khỏi ứng dụng bằng mũi tên.
- `IconVariant: ui.FormRowIconPlain` hiện biểu tượng theo màu của nó mà không có ô, như biểu tượng của một trạng thái.
- `Menu` là menu ngữ cảnh của dòng; `SwipeLeading` và `SwipeTrailing` là các hành động hiện ra khi vuốt, trình đọc màn hình cũng cung cấp chúng. Vuốt hết cỡ sẽ chạy hành động đầu tiên khi nó là `ui.SwipeActionDanger`.
- Với lựa chọn đơn, bọc mục trong `base.RadioGroup` và cho các dòng `Role: core.RoleRadio` cùng `Accessory: ui.FormRowAccessoryCheck`, một dấu tích ở dòng đang `Checked`. Trong `ui.FormList`, hãy bỏ nhóm này.

## Trang gồm các dòng

`ui.FormList` là một trang gồm các mục và cuộn được: cài đặt, biểu mẫu hoặc hàng nghìn dòng nhóm theo ngày. Với `ui.Adapt{System: ui.SystemAuto}`, trên iOS nó là bảng của chính hệ thống, một `UITableView`, với ô, thao tác vuốt, menu và chữ lớn của hệ thống. Ở nơi khác, nó có giao diện của `ui` và dựng các dòng của một `core.Each` dài khi chúng cuộn vào.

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

- Con của nó là các `ui.FormSection`, `ui.FormRow`, bất kỳ view nào khác và các vùng thêm và bớt chúng, như `core.Each` và `core.Show`. Một view không phải `ui.FormRow`, như `ui.FormField` hoặc một đoạn trích nhật ký, hiện bên trong một ô trên iOS, rộng bằng thẻ và cao đúng bằng chính nó. Dùng `ui.FormRowMargin(cx)` làm phần đệm hai bên cho hàng của riêng bạn để chữ trong đó bắt đầu và kết thúc cùng chỗ với các hàng khác.
- Đưa `Ref` cho `Scroll` của `ui.NavHeader` để có tiêu đề lớn. `Ref.RevealKey(id, core.RevealOptions{})` cuộn đến dòng của một `core.Each` theo khóa của nó.
- `OnLoadMore` chạy khi gần cuối, và không chạy trong lúc `LoadingMore` trả về true, khi đó một vòng quay hiện ở đấy.
- Nó giữ phần cuối không bị vùng an toàn, thanh nổi của `ui.TabShell` và bàn phím che: đừng thêm padding cho chúng.
- Dòng cần thứ mà ô của hệ thống không có, như `Leading`, `Below` hoặc `Style`, giữ giao diện của `ui` bên trong ô của nó.

## Kiểm tra hợp lệ

Ứng dụng sở hữu quy tắc: giữ lỗi trong một signal, đặt nó trong `OnSubmit` hoặc `OnBlur`, và hiển thị bằng `core.Show`:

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

Gọi `AnimateLayout` trên `Ref` của view bao quanh sẽ tạo hoạt ảnh khi thông báo xuất hiện.
