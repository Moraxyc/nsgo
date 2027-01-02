---
title: Анимация
description: Переходы, анимированные значения, анимация раскладки и готовые движения.
group: Основные концепции
order: 30
---

Анимации идут по собственным часам кадров платформы, поэтому ничего не стоят движку на каждом кадре. При системной настройке «уменьшить движение» конечные анимации сразу переходят к концу, а бесконечные остаются на месте.

## Переходы

Простейшая анимация: `Transition` анимирует стиль представления, когда он меняется.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` указывает, что движется; 0 означает всё, кроме размера и позиции.

## Анимация раскладки

`Ref.AnimateLayout` анимирует то, что следующее изменение перемещает, вставляет и удаляет внутри элемента, и то, что оно при этом сдвигает или меняет в размере вокруг него:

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

Всё остальное, что меняется одновременно, сразу встаёт на место. Вызов действует только на следующее изменение, поэтому делайте и то и другое в одном такте. Представления, которые сдвигают друг друга, движутся вместе, с `Update` последнего вызова.

`core.LayoutEaseInEaseOutPreset` и другие предустановки покрывают обычные кривые.

## Анимированные значения

`AnimatedValue` — число, которое двигает платформа. `Style.Animated` привязывает к нему прозрачность, позицию, масштаб, поворот и цвета.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` и `Decay` двигают значение; `Sequence`, `Parallel`, `Stagger` и `Loop` их комбинируют.
- `cx.StartAnimation` возвращает запуск, который можно `Stop` или `Reset`.
- При уменьшенном движении конечные анимации сразу достигают конца и вызывают `done(true)`; бесконечный запуск остаётся на месте, а `Decay` без `Velocity` останавливается там, где был. Установите `Animation.KeepTime`, если запуск должен сохранить время, как `ui.HoldToConfirm`.
- `core.Interpolate` отображает значение в другой диапазон или цвет:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Чтобы анимировать число в тексте, `cx.Tween` вызывает функцию на каждом шаге:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` выполняет функцию на следующем кадре, для игровых циклов; `cx.SetPreferredFrameRate` задаёт темп.

## Готовые движения

`core.Motion` проигрывает готовые появления, исчезновения и эффекты внимания, например `core.SlideInUp` и `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Внутри `core.Presence` представление проигрывает исчезновение перед уходом. `core.MotionPresets()` перечисляет их все.

## Ключевые кадры

`KeyframeAnimation` повторяет ключевые кадры, например spin, ping, pulse и bounce из Tailwind:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Однократная анимация показывает собственный стиль представления во время `Delay` и после последней итерации. `Fill` меняет это, как `animation-fill-mode` в CSS: `core.FillForwards` сохраняет последний шаг, `core.FillBackwards` показывает первый шаг во время `Delay`, а `core.FillBoth` делает и то и другое.

Значения могут вести и жесты: `View.PanValues`, `PinchValue` и `RotationValue` двигают их вместе с пальцем.
