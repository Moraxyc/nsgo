---
title: Animation
description: Transitions, valeurs animées, animation de mise en page et préréglages de mouvement.
group: Concepts clés
order: 30
---

Les animations tournent sur l'horloge d'images de la plateforme, donc elles ne coûtent rien au moteur à chaque image. Avec le réglage système de mouvement réduit, les animations finies sautent à leur fin et les infinies restent immobiles.

## Transitions

L'animation la plus simple : une `Transition` anime le style d'une vue quand il change.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` dit ce qui bouge ; 0 signifie tout sauf la taille et la position.

## Animation de mise en page

`Ref.AnimateLayout` anime ce que le prochain changement déplace, insère et supprime dans un élément, et ce que cela pousse ou redimensionne autour de lui :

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

Tout ce qui change en même temps ailleurs prend place aussitôt. L'appel ne vaut que pour le prochain changement : faites les deux dans le même tour. Les vues qui se poussent bougent ensemble, avec l'`Update` du dernier appel.

`core.LayoutEaseInEaseOutPreset` et les autres préréglages couvrent les courbes courantes.

## Valeurs animées

Une `AnimatedValue` est un nombre que la plateforme fait varier. `Style.Animated` y lie l'opacité, la position, l'échelle, la rotation et les couleurs.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring` et `Decay` font varier une valeur ; `Sequence`, `Parallel`, `Stagger` et `Loop` les combinent.
- `cx.StartAnimation` renvoie une exécution que vous pouvez `Stop` ou `Reset`.
- Avec le mouvement réduit, les animations finies arrivent immédiatement et appellent `done(true)` ; une exécution sans fin reste immobile, et un `Decay` sans `Velocity` s'arrête là où il est. Définissez `Animation.KeepTime` quand une exécution doit garder sa durée, comme le fait `ui.HoldToConfirm`.
- `core.Interpolate` transpose une valeur vers une autre plage ou une couleur :

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Pour animer un nombre dans un texte, `cx.Tween` appelle une fonction à chaque étape :

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` exécute une fonction à l'image suivante, pour les boucles de jeu ; `cx.SetPreferredFrameRate` fixe la cadence.

## Préréglages de mouvement

`core.Motion` joue des entrées, sorties et effets d'attention tout faits, comme `core.SlideInUp` et `core.FadeOut` :

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Dans une `core.Presence`, une vue joue sa sortie avant de partir. `core.MotionPresets()` les liste tous.

## Images clés

`KeyframeAnimation` répète des images clés, comme spin, ping, pulse et bounce de Tailwind :

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Une animation jouée une fois montre le style propre de la vue pendant `Delay` et après sa dernière itération. `Fill` change cela comme `animation-fill-mode` en CSS : `core.FillForwards` garde la dernière étape, `core.FillBackwards` montre la première pendant `Delay`, et `core.FillBoth` fait les deux.

Les gestes peuvent aussi piloter des valeurs : `View.PanValues`, `PinchValue` et `RotationValue` les font varier avec le doigt.
