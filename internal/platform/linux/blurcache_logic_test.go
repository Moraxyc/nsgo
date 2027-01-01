package linux

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestHasBlurFilter(t *testing.T) {
	cases := []struct {
		name    string
		filters []driver.Filter
		want    bool
	}{
		{"empty", nil, false},
		{"zero blur", []driver.Filter{{Kind: driver.FilterBlur, Amount: 0}}, false},
		{"negative blur", []driver.Filter{{Kind: driver.FilterBlur, Amount: -2}}, false},
		{"color only", []driver.Filter{{Kind: driver.FilterBrightness, Amount: 1.2}}, false},
		{"drop shadow only", []driver.Filter{{Kind: driver.FilterDropShadow, Shadow: driver.BoxShadow{Blur: 8, Color: driver.RGB(0)}}}, false},
		{"positive blur", []driver.Filter{{Kind: driver.FilterBlur, Amount: 28}}, true},
		{"color and blur", []driver.Filter{{Kind: driver.FilterContrast, Amount: 1.1}, {Kind: driver.FilterBlur, Amount: 4}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasBlurFilter(tc.filters); got != tc.want {
				t.Fatalf("hasBlurFilter(%v) = %v, want %v", tc.filters, got, tc.want)
			}
		})
	}
}

func TestBlurContentStyleChanged(t *testing.T) {
	base := driver.DefaultViewStyle
	base.Background = driver.RGB(0x112233)
	base.CornerRadius = 16
	base.Effects = &driver.Effects{
		Filters: []driver.Filter{{Kind: driver.FilterBlur, Amount: 28}},
		Gradients: []driver.GradientPaint{{
			Kind: driver.GradientRadial,
			Stops: []driver.GradientStop{
				{Offset: 0, Color: driver.RGBA(0xff5fa2, 0.9)},
				{Offset: 0.7, Color: driver.RGBA(0xff5fa2, 0)},
			},
		}},
	}

	outerChanges := []struct {
		name   string
		mutate func(*driver.ViewStyle)
	}{
		{"transform translate", func(s *driver.ViewStyle) { s.Transform.TranslateX = 40; s.Transform.TranslateY = -12 }},
		{"transform scale", func(s *driver.ViewStyle) { s.Transform.Scale = 1.3 }},
		{"transform rotate", func(s *driver.ViewStyle) { s.Transform.Rotate = 35 }},
		{"origin", func(s *driver.ViewStyle) { s.Origin = driver.Point{X: 0.25, Y: 0.75} }},
		{"opacity", func(s *driver.ViewStyle) { s.Opacity = 0.5 }},
		{"blend mode", func(s *driver.ViewStyle) { s.BlendMode = driver.BlendMultiply }},
		{"hidden", func(s *driver.ViewStyle) { s.Hidden = true }},
		{"backface hidden", func(s *driver.ViewStyle) { s.BackfaceHidden = true }},
		{"cursor", func(s *driver.ViewStyle) { s.Cursor = driver.CursorPointer }},
		{"clip path", func(s *driver.ViewStyle) {
			e := *s.Effects
			e.ClipPath = &driver.ClipPath{Insets: driver.All(4)}
			s.Effects = &e
		}},
		{"mask", func(s *driver.ViewStyle) {
			e := *s.Effects
			e.Mask = &driver.GradientPaint{Kind: driver.GradientLinear}
			s.Effects = &e
		}},
	}
	for _, tc := range outerChanges {
		t.Run("outer/"+tc.name, func(t *testing.T) {
			next := base
			tc.mutate(&next)
			if blurContentStyleChanged(&base, &next) {
				t.Fatalf("%s should not invalidate blur content cache", tc.name)
			}
		})
	}

	innerChanges := []struct {
		name   string
		mutate func(*driver.ViewStyle)
	}{
		{"background", func(s *driver.ViewStyle) { s.Background = driver.RGB(0x445566) }},
		{"corner radius", func(s *driver.ViewStyle) { s.CornerRadius = 8 }},
		{"border width", func(s *driver.ViewStyle) { s.BorderWidth = 2 }},
		{"clip", func(s *driver.ViewStyle) { s.Clip = true }},
		{"shadow", func(s *driver.ViewStyle) { s.ShadowRadius = 4; s.ShadowColor = driver.RGB(0) }},
		{"filter amount", func(s *driver.ViewStyle) {
			e := *s.Effects
			e.Filters = []driver.Filter{{Kind: driver.FilterBlur, Amount: 12}}
			s.Effects = &e
		}},
		{"gradient stop", func(s *driver.ViewStyle) {
			e := *s.Effects
			e.Gradients = []driver.GradientPaint{{
				Kind: driver.GradientRadial,
				Stops: []driver.GradientStop{
					{Offset: 0, Color: driver.RGBA(0x38d9ff, 0.9)},
					{Offset: 0.7, Color: driver.RGBA(0x38d9ff, 0)},
				},
			}}
			s.Effects = &e
		}},
		{"effects removed", func(s *driver.ViewStyle) { s.Effects = nil }},
	}
	for _, tc := range innerChanges {
		t.Run("inner/"+tc.name, func(t *testing.T) {
			next := base
			tc.mutate(&next)
			if !blurContentStyleChanged(&base, &next) {
				t.Fatalf("%s must invalidate blur content cache", tc.name)
			}
		})
	}
}

func TestBlurAnimatedContentChanged(t *testing.T) {
	var old driver.AnimatedValues
	old.Set = 1<<driver.PropTranslateX | 1<<driver.PropScale | 1<<driver.PropOpacity
	old.TranslateX, old.Scale, old.Opacity = 10, 1.0, 1.0

	outer := old
	outer.Set |= 1<<driver.PropTranslateY | 1<<driver.PropRotate
	outer.TranslateX, outer.TranslateY, outer.Scale, outer.Rotate, outer.Opacity = 50, -20, 1.3, 40, 0.6
	if blurAnimatedContentChanged(old, outer) {
		t.Fatal("transform + opacity animated change should not invalidate blur content")
	}

	bg := outer
	bg.Set |= 1 << driver.PropBackground
	bg.Background = driver.RGB(0xff0000)
	if !blurAnimatedContentChanged(outer, bg) {
		t.Fatal("animated background change must invalidate blur content")
	}
	bg2 := bg
	bg2.Background = driver.RGB(0x00ff00)
	if !blurAnimatedContentChanged(bg, bg2) {
		t.Fatal("updated animated background color must invalidate blur content")
	}
}

func TestBlurTextureRect(t *testing.T) {
	px0, py0, pw, ph, dest, ok := blurTextureRect([4]float32{-84, -84, 418, 418}, 1)
	if !ok || px0 != -84 || py0 != -84 || pw != 418 || ph != 418 || dest != [4]float32{-84, -84, 418, 418} {
		t.Fatalf("1x rect = (%v,%v,%v,%v) dest=%v ok=%v", px0, py0, pw, ph, dest, ok)
	}

	px0, py0, pw, ph, dest, ok = blurTextureRect([4]float32{-10.2, -5.1, 100.4, 50.3}, 1.25)
	if !ok {
		t.Fatal("1.25x rect unexpectedly rejected")
	}
	if px0 != -13 || py0 != -7 || pw != 126 || ph != 64 {
		t.Fatalf("1.25x pixels = (%v,%v,%v,%v), want (-13,-7,126,64)", px0, py0, pw, ph)
	}
	if math.Abs(float64(dest[0]*1.25-px0)) > 1e-4 || math.Abs(float64(dest[2]*1.25-pw)) > 1e-4 {
		t.Fatalf("1.25x dest %v not aligned to pixels (%v,%v)", dest, px0, pw)
	}

	// Oversized blurred container falls back cleanly.
	if _, _, _, _, _, ok := blurTextureRect([4]float32{0, 0, 1500, 1500}, 2); ok {
		t.Fatal("3000px texture should exceed maxBlurCacheEdge and return ok=false")
	}
	if _, _, _, _, _, ok := blurTextureRect([4]float32{0, 0, 0, 10}, 1); ok {
		t.Fatal("empty rect should return ok=false")
	}
	if _, _, _, _, _, ok := blurTextureRect([4]float32{0, 0, 10, 10}, 0); ok {
		t.Fatal("zero scale should return ok=false")
	}
}

func TestBlurCachePoolLRUEviction(t *testing.T) {
	pool := blurCachePool{limit: 1000}
	var evicted []string
	pool.put("a", 400, func() { evicted = append(evicted, "a") })
	pool.put("b", 400, func() { evicted = append(evicted, "b") })
	pool.touch("a") // b is now LRU
	pool.put("c", 400, func() { evicted = append(evicted, "c") })
	if len(evicted) != 1 || evicted[0] != "b" {
		t.Fatalf("evicted = %v, want [b]", evicted)
	}
	if pool.bytes != 800 || pool.len() != 2 {
		t.Fatalf("bytes=%d len=%d, want 800, 2", pool.bytes, pool.len())
	}
	pool.remove("a")
	if pool.bytes != 400 || pool.len() != 1 {
		t.Fatalf("after remove: bytes=%d len=%d, want 400, 1", pool.bytes, pool.len())
	}
	pool.clear()
	if pool.bytes != 0 || pool.len() != 0 || len(evicted) != 2 || evicted[1] != "c" {
		t.Fatalf("after clear: bytes=%d len=%d evicted=%v", pool.bytes, pool.len(), evicted)
	}
}
