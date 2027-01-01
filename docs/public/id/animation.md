---
title: Animasi
description: Transisi, nilai animasi, animasi tata letak, dan preset gerak.
group: Konsep inti
order: 30
---

Animasi berjalan pada jam frame milik platform, sehingga tidak membebani mesin setiap frame. Dengan pengaturan sistem kurangi gerakan, animasi terbatas langsung melompat ke akhir dan yang tak berujung tetap diam.

## Transisi

Animasi paling sederhana: `Transition` menganimasikan gaya view saat berubah.

```go
core.View{Style: core.Style{
	Background:   core.ColorSurface,
	CornerRadius: 12,
	Transition:   core.Transition{Duration: 200 * time.Millisecond, Properties: core.TransitionBackground | core.TransitionTransform},
	Transform:    core.Transform{Scale: 1},
	Hover:        &core.Style{Background: core.ColorSurfaceHover, Transform: core.Transform{Scale: 1.02}},
}}
```

`Properties` menyebut apa yang bergerak; 0 berarti semuanya kecuali ukuran dan posisi.

## Animasi tata letak

`Ref.AnimateLayout` menganimasikan apa yang dipindahkan, disisipkan, dan dihapus perubahan berikutnya di dalam sebuah elemen, serta apa yang terdorong atau berubah ukuran di sekitarnya:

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

Hal lain yang berubah pada saat yang sama langsung berada di tempatnya. Panggilan ini hanya berlaku untuk perubahan berikutnya, jadi lakukan keduanya dalam giliran yang sama. View yang saling mendorong bergerak bersama, dengan `Update` dari panggilan terakhir.

`core.LayoutEaseInEaseOutPreset` dan preset lain mencakup kurva umum.

## Nilai animasi

`AnimatedValue` adalah angka yang digerakkan platform. `Style.Animated` mengikat opasitas, posisi, skala, rotasi, dan warna padanya.

```go
fade := core.NewAnimatedValue(cx, 0)
cx.StartAnimation(core.Timing(fade, 1, core.TimingConfig{
	Duration: 300 * time.Millisecond,
	Easing:   core.EaseOut,
}), nil)

core.View{Style: core.Style{Animated: &core.AnimatedStyle{Opacity: fade}}}
```

- `Timing`, `Spring`, dan `Decay` menggerakkan nilai; `Sequence`, `Parallel`, `Stagger`, dan `Loop` menggabungkannya.
- `cx.StartAnimation` mengembalikan run yang bisa Anda `Stop` atau `Reset`.
- Dengan pengurangan gerakan, animasi terbatas langsung mendarat dan memanggil `done(true)`; run tak berujung tetap diam, dan `Decay` tanpa `Velocity` berhenti di tempatnya. Setel `Animation.KeepTime` jika sebuah run harus mempertahankan waktunya, seperti `ui.HoldToConfirm`.
- `core.Interpolate` memetakan nilai ke rentang lain atau ke warna:

```go
angle := core.Interpolate(scroll, core.Interpolation{
	Input:  []float64{0, 240},
	Output: []float64{0, 90},
	Easing: core.EaseOut,
})
```

Untuk menganimasikan angka dalam teks, `cx.Tween` memanggil fungsi di setiap langkah:

```go
freed := core.NewSignal(cx, 0.0)
cx.Tween(0, 18.7, core.TimingConfig{Duration: 600 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}, freed.Set, nil)

core.Text{ContentFunc: core.Format("%.1f GB can be freed", freed)}
```

`cx.RequestAnimationFrame` menjalankan fungsi di frame berikutnya, untuk loop game; `cx.SetPreferredFrameRate` mengatur iramanya.

## Preset gerak

`core.Motion` memutar efek masuk, keluar, dan penarik perhatian siap pakai, seperti `core.SlideInUp` dan `core.FadeOut`:

```go
enter := core.SlideInUp.Spec()
motion := core.NewMotion(cx, &enter)
motion.Exit(core.FadeOut.Spec())

core.View{Style: core.Style{Animated: motion.Style()}, Children: content}
```

Di dalam `core.Presence`, view memutar efek keluarnya sebelum pergi. `core.MotionPresets()` mendaftar semuanya.

## Keyframe

`KeyframeAnimation` mengulang keyframe, seperti spin, ping, pulse, dan bounce dari Tailwind:

```go
core.View{Style: core.Style{Animation: core.KeyframeAnimation{
	Keyframes: core.KeyframesPulse,
	Duration:  2 * time.Second,
	Iterations: 0, // forever
}}}
```

Animasi sekali jalan menampilkan gaya view itu sendiri selama `Delay` dan setelah iterasi terakhirnya. `Fill` mengubahnya seperti `animation-fill-mode` di CSS: `core.FillForwards` mempertahankan langkah terakhir, `core.FillBackwards` menampilkan langkah pertama selama `Delay`, dan `core.FillBoth` melakukan keduanya.

Gestur juga bisa mengendalikan nilai: `View.PanValues`, `PinchValue`, dan `RotationValue` menggerakkannya mengikuti jari.
