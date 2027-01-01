---
title: 애니메이션
description: 트랜지션, 애니메이션 값, 레이아웃 애니메이션, 모션 프리셋.
group: 핵심 개념
order: 30
---

애니메이션은 플랫폼의 프레임 클록에서 돌아가므로 엔진에는 프레임마다 부담이 없습니다. 시스템의 동작 줄이기 설정이 켜져 있으면 유한 애니메이션은 끝 상태로 바로 가고, 끝없는 애니메이션은 움직이지 않습니다.

## 트랜지션

가장 간단한 애니메이션입니다. `Transition`은 뷰의 스타일이 바뀔 때 애니메이션합니다.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties`로 움직일 것을 정하며, 0은 크기와 위치를 뺀 전부입니다.

## 레이아웃 애니메이션

`Ref.AnimateLayout`은 다음 변경이 요소 안에서 일으키는 이동, 삽입, 삭제와, 그 때문에 주변에서 밀리거나 크기가 바뀌는 것을 애니메이션합니다.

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

동시에 일어나는 다른 변경은 바로 적용됩니다. 호출은 바로 다음 변경에만 적용되므로 둘을 같은 턴에서 하세요. 서로 미는 뷰는 마지막 호출의 `Update`로 함께 움직입니다.

`core.LayoutEaseInEaseOutPreset` 등의 프리셋이 흔한 곡선을 다룹니다.

## 애니메이션 값

`AnimatedValue`는 플랫폼이 움직이는 숫자입니다. `Style.Animated`로 불투명도, 위치, 크기, 회전, 색을 거기에 묶습니다.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring`, `Decay`가 값을 움직이고, `Sequence`, `Parallel`, `Stagger`, `Loop`로 조합합니다.
- `cx.StartAnimation`은 `Stop`이나 `Reset`할 수 있는 실행을 반환합니다.
- 동작 줄이기가 켜져 있으면 유한 애니메이션은 즉시 끝에 도달해 `done(true)`를 호출합니다. 끝없는 실행은 움직이지 않고, `Velocity`가 없는 `Decay`는 제자리에 멈춥니다. 시간을 유지해야 하는 실행에는 `Animation.KeepTime`을 설정하세요(`ui.HoldToConfirm`처럼).
- `core.Interpolate`는 값을 다른 범위나 색으로 바꿉니다.

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

텍스트의 숫자를 애니메이션하려면 `cx.Tween`이 각 단계의 값으로 함수를 호출합니다.

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame`은 다음 프레임에 함수를 실행해 게임 루프에 쓰이고, `cx.SetPreferredFrameRate`는 속도를 정합니다.

## 모션 프리셋

`core.Motion`은 `core.SlideInUp`, `core.FadeOut` 같은 미리 만든 등장, 퇴장, 강조 효과를 재생합니다.

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

`core.Presence` 안에서는 뷰가 퇴장 애니메이션을 재생한 뒤 사라집니다. `core.MotionPresets()`로 모두 볼 수 있습니다.

## 키프레임

`KeyframeAnimation`은 Tailwind의 spin, ping, pulse, bounce 같은 키프레임을 반복합니다.

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

한 번만 재생되는 애니메이션은 `Delay` 동안과 마지막 반복이 끝난 뒤 뷰 자신의 스타일을 보여 줍니다. `Fill`은 CSS의 `animation-fill-mode`처럼 이를 바꿉니다. `core.FillForwards`는 마지막 단계를 유지하고, `core.FillBackwards`는 `Delay` 동안 첫 단계를 보여 주며, `core.FillBoth`는 둘 다 합니다.

제스처로도 값을 움직일 수 있습니다. `View.PanValues`, `PinchValue`, `RotationValue`는 손가락 움직임에 따라 값을 움직입니다.
