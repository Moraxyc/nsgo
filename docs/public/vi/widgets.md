---
title: Widget
description: Hiển thị view của ứng dụng trên Màn hình chính, Màn hình khóa, desktop của Mac và launcher Android.
group: Tính năng nền tảng
order: 74
---

Widget cho xem nhanh ứng dụng, dù nó đang chạy hay không, trên iPhone, iPad, Mac và Android.

## Một loại widget

Khai báo từng loại trong `nsgo.yaml`:

```yaml
widgets:
  - kind: counter
    name: Counter                 # shown in the system's gallery of widgets
    description: Shows the count.
    families: [small, medium, circular]  # also large, extra_large, rectangular and inline
    # platforms: [ios, android]   # the platforms that have the kind, of ios, macos and android; all by default
# apple: { app_group: group.dev.example.hello }  # the shared App Group, group.<id> by default
```

`build` biên dịch phần mở rộng widget của Apple bằng trình biên dịch Swift của Xcode; Android vẽ cùng nội dung dưới dạng App Widget. `name` và `description` có thể là khóa catalog, để dịch chúng. Với bản build `-embed` cho iOS, dự án Xcode của host ký phần mở rộng ([nhúng](embedding.md#ios-và-tvos)).

Bản build cho Mac App Store cần `apple.app_group` và các profile `sign.macos_profile` và `sign.widgets_profile` ([cửa hàng](building/stores.md)).

## Dòng thời gian

`widget.Update` đặt những gì một loại hiển thị, dưới dạng các mục mà hệ thống chuyển đổi theo ngày giờ của chúng, không cần ứng dụng:

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- `Date` bằng zero nghĩa là bây giờ.
- `Entry.Families` cho một họ view riêng; `Entry.URL` mở ứng dụng khi chạm.
- Ở nền, iOS cho phép vài chục lần cập nhật mỗi ngày.
- `widget.Available` cho biết widget có hoạt động không; nó có thể chạy trước `nsgo.Run`.

## View

View của widget bố cục như SwiftUI: `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` và `Date`, với các định dạng `Timer` và `Relative` tự đếm:

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` và `Accent` theo chế độ hiển thị.

## Nút

`widget.Button` chạy `widget.OnAction` mà không mở ứng dụng, trên Android và trên iOS 17, macOS 14 trở lên. Đăng ký trình xử lý trong `main`, trước `nsgo.Run`, và gọi `widget.Update` trước khi nó trả về:

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Launcher chọn họ theo kích thước widget. Liên kết mở ứng dụng qua một scheme trong `url_schemes`. Các mục tương lai có thể đến trễ khi ở nền. `Timer` giữ độ đậm, kiểu thiết kế và chữ nghiêng của phông, nhưng Android không có kiểu bo tròn, và trước Android 12 các độ đậm 200, 600 và 800 hiển thị bằng độ đậm gần nhất của phông hệ thống. Apple chỉ cấp phép ký hiệu của mình cho các nền tảng của hãng, nên hãy đặt cho mỗi `Symbol` một `SVG` để vẽ ở đây, như `lucide.Droplet()`: `currentColor` của nó lấy màu của kiểu, còn màu riêng giữ nguyên. Nếu không có, vài tên đơn giản như `plus` hiện thành ký tự, các tên khác không vẽ gì và ghi một cảnh báo. AAR của `-embed` cũng mang theo widget, nên host Gradle có chúng cùng Play Billing ([nhúng](embedding.md#android)). Khi ứng dụng không chạy, nhấn nút sẽ khởi động nó ở nền, không có giao diện. Android có thể kết thúc ứng dụng ngay sau khi trình xử lý trả về, nên hãy lưu những gì nó thay đổi vào tệp, chẳng hạn trong `core.AppDirs(id).Data`. Lượt nhấn có thể đến trễ nếu người dùng hạn chế mức dùng pin của ứng dụng, và sau khi buộc dừng, các nút không hoạt động cho đến khi mở ứng dụng.
