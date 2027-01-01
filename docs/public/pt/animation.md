---
title: Animação
description: Transições, valores animados, animação de layout e predefinições de movimento.
group: Conceitos principais
order: 30
---

As animações rodam no relógio de quadros da própria plataforma, então não custam nada ao motor a cada quadro. Com a configuração de movimento reduzido do sistema, animações finitas saltam para o fim e as infinitas ficam paradas.

## Transições

A animação mais simples: uma `Transition` anima o estilo de uma view quando ele muda.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` diz o que se move; 0 significa tudo menos tamanho e posição.

## Animação de layout

`Ref.AnimateLayout` anima o que a próxima mudança move, insere e remove em um elemento, e o que isso empurra ou redimensiona ao redor:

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

O resto que muda ao mesmo tempo vai direto para o lugar. A chamada vale só para a próxima mudança, então faça as duas no mesmo turno. Views que se empurram se movem juntas, com o `Update` da última chamada.

`core.LayoutEaseInEaseOutPreset` e as outras predefinições cobrem as curvas comuns.

## Valores animados

Um `AnimatedValue` é um número que a plataforma move. `Style.Animated` liga a ele opacidade, posição, escala, rotação e cores.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` e `Decay` movem um valor; `Sequence`, `Parallel`, `Stagger` e `Loop` os combinam.
- `cx.StartAnimation` retorna uma execução que você pode `Stop` ou `Reset`.
- Com movimento reduzido, animações finitas chegam ao fim na hora e chamam `done(true)`; uma execução sem fim fica parada, e um `Decay` sem `Velocity` para onde está. Defina `Animation.KeepTime` quando uma execução precisar manter seu tempo, como `ui.HoldToConfirm`.
- `core.Interpolate` mapeia um valor para outra faixa ou uma cor:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Para animar um número em um texto, `cx.Tween` chama uma função a cada passo:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` roda uma função no próximo quadro, para loops de jogo; `cx.SetPreferredFrameRate` define o ritmo.

## Predefinições de movimento

`core.Motion` reproduz entradas, saídas e efeitos de atenção prontos, como `core.SlideInUp` e `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Dentro de uma `core.Presence`, uma view reproduz sua saída antes de sair. `core.MotionPresets()` lista todas.

## Keyframes

`KeyframeAnimation` repete keyframes, como spin, ping, pulse e bounce do Tailwind:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Uma animação de uma só vez mostra o estilo próprio da view durante `Delay` e depois da última iteração. `Fill` muda isso como o `animation-fill-mode` do CSS: `core.FillForwards` mantém o último passo, `core.FillBackwards` mostra o primeiro durante `Delay` e `core.FillBoth` faz os dois.

Gestos também podem conduzir valores: `View.PanValues`, `PinchValue` e `RotationValue` os movem junto com o dedo.
