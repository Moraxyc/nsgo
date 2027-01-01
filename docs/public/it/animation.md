---
title: Animazione
description: Transizioni, valori animati, animazione del layout e movimenti predefiniti.
group: Concetti chiave
order: 30
---

Le animazioni girano sull'orologio dei frame della piattaforma, quindi non costano nulla al motore a ogni frame. Con l'impostazione di sistema per ridurre il movimento, le animazioni finite saltano alla fine e quelle infinite restano ferme.

## Transizioni

L'animazione più semplice: una `Transition` anima lo stile di una vista quando cambia.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` dice cosa si muove; 0 significa tutto tranne dimensione e posizione.

## Animazione del layout

`Ref.AnimateLayout` anima ciò che la prossima modifica sposta, inserisce e rimuove in un elemento, e ciò che questo spinge o ridimensiona intorno:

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

Tutto il resto che cambia nello stesso momento va subito al suo posto. La chiamata vale solo per la prossima modifica, quindi fai entrambe nello stesso turno. Le viste che si spingono a vicenda si muovono insieme, con l'`Update` dell'ultima chiamata.

`core.LayoutEaseInEaseOutPreset` e gli altri preset coprono le curve comuni.

## Valori animati

Un `AnimatedValue` è un numero che la piattaforma muove. `Style.Animated` vi lega opacità, posizione, scala, rotazione e colori.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` e `Decay` muovono un valore; `Sequence`, `Parallel`, `Stagger` e `Loop` li combinano.
- `cx.StartAnimation` restituisce un'esecuzione che puoi `Stop` o `Reset`.
- Con movimento ridotto, le animazioni finite arrivano subito e chiamano `done(true)`; un'esecuzione senza fine resta ferma, e un `Decay` senza `Velocity` si ferma dove si trova. Imposta `Animation.KeepTime` quando un'esecuzione deve mantenere il proprio tempo, come `ui.HoldToConfirm`.
- `core.Interpolate` mappa un valore su un altro intervallo o un colore:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Per animare un numero in un testo, `cx.Tween` chiama una funzione a ogni passo:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` esegue una funzione al frame successivo, per i loop di gioco; `cx.SetPreferredFrameRate` imposta il ritmo.

## Movimenti predefiniti

`core.Motion` riproduce entrate, uscite ed effetti di richiamo pronti, come `core.SlideInUp` e `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Dentro una `core.Presence`, una vista riproduce la sua uscita prima di andarsene. `core.MotionPresets()` li elenca tutti.

## Keyframe

`KeyframeAnimation` ripete dei keyframe, come spin, ping, pulse e bounce di Tailwind:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Un'animazione eseguita una volta mostra lo stile proprio della vista durante `Delay` e dopo l'ultima iterazione. `Fill` lo cambia come `animation-fill-mode` di CSS: `core.FillForwards` mantiene l'ultimo passo, `core.FillBackwards` mostra il primo durante `Delay` e `core.FillBoth` fa entrambe le cose.

Anche i gesti possono guidare i valori: `View.PanValues`, `PinchValue` e `RotationValue` li muovono insieme al dito.
