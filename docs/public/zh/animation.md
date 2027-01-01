---
title: 动画
description: 过渡、动画值、布局动画和动效预设。
group: 核心概念
order: 30
---

动画运行在平台自己的帧时钟上，引擎每帧不需要做任何工作。系统开启减弱动态效果时，有限动画直接跳到终点，无限动画不会移动。

## 过渡

最简单的动画：`Transition` 在视图样式变化时做动画。

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` 指定哪些属性动；0 表示除尺寸和位置外的所有属性。

## 布局动画

`Ref.AnimateLayout` 让下一次变化在一个元素里引起的移动、插入和删除带上动画，被它推开或改变大小的周围视图也一起动：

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

同时发生的其他变化直接到位。这次调用只对紧接着的一次变化有效，所以两者要写在同一轮里。互相推动的视图一起移动，用最后一次调用的 `Update`。

`core.LayoutEaseInEaseOutPreset` 等预设覆盖常用的曲线。

## 动画值

`AnimatedValue` 是由平台推动的数值。`Style.Animated` 把不透明度、位置、缩放、旋转和颜色绑定到它。

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`、`Spring` 和 `Decay` 推动一个值；`Sequence`、`Parallel`、`Stagger` 和 `Loop` 组合它们。
- `cx.StartAnimation` 返回一次运行，可以 `Stop` 或 `Reset`。
- 开启减弱动态效果时，有限动画会立即到达终点并调用 `done(true)`；无限运行不会移动，没有 `Velocity` 的 `Decay` 会停在原地。如果运行需要保留时间，请设置 `Animation.KeepTime`，如同 `ui.HoldToConfirm`。
- `core.Interpolate` 把一个值映射到另一个范围或颜色：

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

要让文本中的数字动起来，`cx.Tween` 会用每一步的值调用函数：

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB 可释放", freed)}
```

`cx.RequestAnimationFrame` 在下一帧运行函数，用于游戏循环；`cx.SetPreferredFrameRate` 设置帧率。

## 动效预设

`core.Motion` 播放现成的入场、出场和强调效果，比如 `core.SlideInUp` 和 `core.FadeOut`：

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

在 `core.Presence` 中，视图会先播放出场动画再离开。`core.MotionPresets()` 列出全部预设。

## 关键帧

`KeyframeAnimation` 重复播放关键帧，比如 Tailwind 的 spin、ping、pulse 和 bounce：

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes:  core.KeyframesPulse,
	Duration:   2 * time.Second,
	Iterations: 0, // 永远
}}}
```

只播放有限次的动画在 `Delay` 期间和最后一次迭代之后显示视图自己的样式。`Fill` 像 CSS 的 `animation-fill-mode` 一样改变这一点：`core.FillForwards` 保持最后一步，`core.FillBackwards` 在 `Delay` 期间显示第一步，`core.FillBoth` 两者兼有。

手势也能推动数值：`View.PanValues`、`PinchValue` 和 `RotationValue` 随手指移动它们。
