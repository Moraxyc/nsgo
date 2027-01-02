---
title: Animation
description: Transitions, animated values, layout animation and motion presets.
group: Core concepts
order: 30
---

Animations run on the platform's own frame clock, so they cost the engine nothing per frame. Under the system's reduced motion setting, finite animations jump to their end and endless ones stay still.

## Transitions

The simplest animation: a `Transition` animates a view's style when it changes.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` says what moves; 0 means everything but size and position.

## Layout animation

`Ref.AnimateLayout` animates what the next change moves, inserts and removes in an element, and what that pushes or resizes around it:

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

Anything else that changes at the same time lands at once. The call is for the next change alone, so make both in the same turn. Views that push each other move together, on the last call's `Update`.

`core.LayoutEaseInEaseOutPreset` and the other presets cover the common curves. Set `OnEnd` on `LayoutAnimation` to run a callback once the longest configured phase completes (delays, durations and spring settling times included). Each call's `OnEnd` runs once, at once when its change moves nothing.

Use `ref.TransitionTime()` to query the longest style transition or finite keyframe animation duration on a mounted element (`View.OnTransitionEnd` waits for the same duration).

## Animated values

An `AnimatedValue` is a number the platform moves. `Style.Animated` binds opacity, position, scale, rotation and colors to it.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` and `Decay` move a value; `Sequence`, `Parallel`, `Stagger` and `Loop` combine them.
- `cx.StartAnimation` returns a run you can `Stop` or `Reset`.
- Under reduced motion, finite animations land at once and call `done(true)`; an endless run stays still, and a `Decay` without `Velocity` stops where it is. Set `Animation.KeepTime` when a run must keep its time, as `ui.HoldToConfirm` does.
- `core.Interpolate` maps a value to another range or a color:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

To animate a number in text, `cx.Tween` calls a function with each step:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` runs a function at the next frame, for game loops; `cx.SetPreferredFrameRate` sets the pace.

## Motion presets

`core.Motion` plays ready-made entrances, exits and attention effects, such as `core.SlideInUp` and `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Inside a `core.Presence`, a view plays its exit before it leaves. `core.MotionPresets()` lists them all.

## Keyframes

`KeyframeAnimation` repeats keyframes on the platform's frame clock, using Tailwind's built-in `KeyframesSpin`, `KeyframesPing`, `KeyframesPulse` and `KeyframesBounce` or custom stops built with `core.CustomKeyframes`:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.CustomKeyframes(
		core.KeyframeStep{Offset: 0, Opacity: core.Alpha(1)},
		core.KeyframeStep{Offset: 0.5, Opacity: core.Alpha(0.35)},
		core.KeyframeStep{Offset: 1, Opacity: core.Alpha(1)},
	),
	Duration:   1200 * time.Millisecond,
	Iterations: 0, // forever
}}}
```

Each `KeyframeStep` animates `Opacity` (`core.Alpha`, unset is `1`), `Scale` (unset is `1`), `Rotate` (degrees), `TranslateX` (fraction of width) and `TranslateY` (fraction of height), with an optional per-step `Easing` that overrides `KeyframeAnimation.Easing`. Under reduced motion, keyframe animations do not run; endless ones resume when the setting turns off.

A one-shot animation shows the view's own style during `Delay` and after its last iteration. `Fill` changes that as CSS's `animation-fill-mode` does: `core.FillForwards` keeps the last step, `core.FillBackwards` shows the first step during `Delay`, and `core.FillBoth` does both.

Gestures can drive values too: `View.PanValues`, `PinchValue` and `RotationValue` move them as the finger moves.
