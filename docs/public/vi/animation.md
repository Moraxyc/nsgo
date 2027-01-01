---
title: Hoạt ảnh
description: Chuyển tiếp, giá trị hoạt ảnh, hoạt ảnh bố cục và chuyển động dựng sẵn.
group: Khái niệm cốt lõi
order: 30
---

Hoạt ảnh chạy trên đồng hồ khung hình của chính nền tảng, nên không tốn gì cho engine mỗi khung hình. Khi bật cài đặt giảm chuyển động của hệ thống, hoạt ảnh hữu hạn nhảy thẳng đến cuối, còn hoạt ảnh vô hạn đứng yên.

## Chuyển tiếp

Hoạt ảnh đơn giản nhất: `Transition` tạo hoạt ảnh cho kiểu dáng của view khi nó thay đổi.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` cho biết gì sẽ chuyển động; 0 nghĩa là mọi thứ trừ kích thước và vị trí.

## Hoạt ảnh bố cục

`Ref.AnimateLayout` tạo hoạt ảnh cho những gì thay đổi kế tiếp di chuyển, chèn và xóa trong một phần tử, cùng những gì nó đẩy hoặc làm đổi kích thước xung quanh:

```go
panel := &core.Ref{} // core.View{Ref: panel, …}
panel.AnimateLayout(core.LayoutAnimation{
	Update: &core.LayoutTransition{
		Curve:        core.LayoutSpring,
		Response:     280 * time.Millisecond,
		DampingRatio: 0.85,
	},
})
open.Set(!open.Get())
```

Mọi thứ khác thay đổi cùng lúc sẽ vào chỗ ngay. Lệnh gọi chỉ áp dụng cho thay đổi kế tiếp, nên hãy làm cả hai trong cùng một lượt. Các view đẩy nhau sẽ di chuyển cùng nhau, theo `Update` của lệnh gọi cuối cùng.

`core.LayoutEaseInEaseOutPreset` và các preset khác phủ các đường cong thông dụng.

## Giá trị hoạt ảnh

`AnimatedValue` là một con số do nền tảng điều khiển. `Style.Animated` gắn độ mờ, vị trí, tỉ lệ, góc xoay và màu vào nó.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` và `Decay` di chuyển một giá trị; `Sequence`, `Parallel`, `Stagger` và `Loop` kết hợp chúng.
- `cx.StartAnimation` trả về một lần chạy mà bạn có thể `Stop` hoặc `Reset`.
- Khi giảm chuyển động, hoạt ảnh hữu hạn đến cuối ngay và gọi `done(true)`; lần chạy vô hạn đứng yên, và `Decay` không có `Velocity` dừng tại chỗ. Đặt `Animation.KeepTime` khi một lần chạy phải giữ thời gian, như `ui.HoldToConfirm`.
- `core.Interpolate` ánh xạ giá trị sang khoảng khác hoặc sang màu:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Để tạo hoạt ảnh cho số trong văn bản, `cx.Tween` gọi một hàm ở mỗi bước:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` chạy hàm ở khung hình kế tiếp, cho vòng lặp game; `cx.SetPreferredFrameRate` đặt nhịp.

## Chuyển động dựng sẵn

`core.Motion` phát các hiệu ứng xuất hiện, biến mất và gây chú ý dựng sẵn, như `core.SlideInUp` và `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Trong `core.Presence`, view phát hiệu ứng biến mất trước khi rời đi. `core.MotionPresets()` liệt kê tất cả.

## Keyframe

`KeyframeAnimation` lặp lại keyframe, như spin, ping, pulse và bounce của Tailwind:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Hoạt ảnh chạy một lần hiển thị kiểu riêng của view trong `Delay` và sau lần lặp cuối. `Fill` thay đổi điều đó như `animation-fill-mode` của CSS: `core.FillForwards` giữ bước cuối, `core.FillBackwards` hiển thị bước đầu trong `Delay`, và `core.FillBoth` làm cả hai.

Cử chỉ cũng điều khiển được giá trị: `View.PanValues`, `PinchValue` và `RotationValue` di chuyển chúng theo ngón tay.
