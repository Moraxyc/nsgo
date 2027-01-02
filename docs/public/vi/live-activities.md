---
title: Live Activity
description: Theo dõi một sự việc theo thời gian thực trên Màn hình khóa, Dynamic Island và dưới dạng Live Update của Android.
group: Tính năng nền tảng
order: 75
---

Live Activity theo dõi một sự việc đang diễn ra, như giao hàng hay đồng hồ hẹn giờ: trên Màn hình khóa và Dynamic Island của iPhone (iOS 16.1+), dưới dạng Live Update trên Android 16, hoặc thông báo liên tục trên Android cũ hơn.

## Bật lên

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Bắt đầu, cập nhật và kết thúc

```go
a, err := widget.StartActivity("delivery", widget.ActivityContent{
	Title: "Your order", Body: "On its way", Symbol: "box.truck.fill",
	Timer: arrival, ShowProgress: true, Progress: 0.4,
	Actions: []widget.ActivityAction{{ID: "pause", Title: "Pause", Symbol: "pause.fill"}},
})
if err != nil {
	return
}
a.Update(widget.ActivityContent{Title: "Your order", Body: "Arrived", Status: "Now"})
a.End(nil, widget.DismissAt(time.Now().Add(2*time.Hour)))
```

- `Update` đổi những gì nó hiển thị; `Alert` cũng báo cho người dùng.
- `End` kết thúc nó; `Dismissal` cho biết khi nào nó rời Màn hình khóa, trong vòng bốn giờ.
- `widget.Activities` liệt kê các activity đang chạy; `widget.ActivitiesEnabled` cho biết người dùng có cho phép không.
- Nội dung tối đa 4 KB, và hệ thống kết thúc activity sau tám giờ.
- Trên Android, xin quyền thông báo trước.

## Hiển thị gì

Cả hai nền tảng hiện tiêu đề, nội dung, trạng thái hoặc đồng hồ, tiến độ, tối đa ba hành động và một màu nhấn. Android hiện biểu tượng ứng dụng thay cho `Symbol`, và không có biểu tượng trên các hành động. Trên iOS, view của `widget` có thể thay các phần của Màn hình khóa và Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` mở ứng dụng khi chạm.

## Nhấn

`widget.OnAction` xử lý việc nhấn hành động mà không mở ứng dụng. Đăng ký nó trong `main`, trước `nsgo.Run`, vì hệ thống có thể khởi động ứng dụng ở nền:

```go
func main() {
	widget.OnAction(func(p widget.ActivityPress) {
		if p.Action == "pause" {
			p.Activity.Update(paused)
		}
	})
	nsgo.Run(Root)
}
```

`widget.Button{Action: "pause"}` trong view của activity làm điều tương tự trên iOS 17 trở lên.

## Cập nhật qua push

Để cập nhật từ server, hãy bắt đầu với `widget.ActivityOptions{Push: true}`, gửi token từ `widget.OnPushToken` tới server, và đẩy các cập nhật APNs `liveactivity` có `content-state` lấy từ:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Push cần entitlement thông báo đẩy. Xem `examples/widgets` để có ứng dụng chạy được.
