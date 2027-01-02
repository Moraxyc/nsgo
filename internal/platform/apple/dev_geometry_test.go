//go:build darwin

package apple

import (
	"math"
	"testing"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLayerBoundsIncludeTransforms(t *testing.T) {
	root := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer root.Send(selRelease)
	child := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer child.Send(selRelease)
	root.Send(sel("setBounds:"), Rect(0, 0, 300, 250))
	child.Send(sel("setBounds:"), Rect(0, 0, 40, 20))
	child.Send(sel("setAnchorPoint:"), CGPoint{})
	child.Send(sel("setPosition:"), CGPoint{X: 20, Y: 30})
	root.Send(sel("addSublayer:"), child)
	child.Send(sel("setTransform:"), transform3D{M11: 2, M22: 2, M33: 1, M44: 1, M41: -20, M42: -10})
	want := driver.Bounds{Origin: driver.Point{X: 0, Y: 20}, Size: driver.Size{Width: 80, Height: 40}}
	if got, ok := LayerBounds(child, root); !ok || got != want {
		t.Fatalf("native layer bounds = %v, %v; want %v", got, ok, want)
	}
}

func TestLayerGeometryAnimationIgnoresOpacity(t *testing.T) {
	layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer layer.Send(selRelease)
	animation := func(path string) objc.ID {
		a := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString(path))
		a.Send(sel("setDuration:"), float64(10))
		return a
	}
	layer.Send(selAddAnimation, animation("opacity"), NSString("fade"))
	if LayerGeometryAnimating(layer) {
		t.Fatal("an opacity-only animation keeps the geometry clock running")
	}
	layer.Send(selAddAnimation, animation("transform"), NSString("move"))
	if !LayerGeometryAnimating(layer) {
		t.Fatal("a transform animation was not observed")
	}
}

func TestLayerGeometryEndingLeavesEndlessKeyframesOut(t *testing.T) {
	layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer layer.Send(selRelease)
	animation := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("transform"))
	animation.Send(sel("setDuration:"), float64(10))
	animation.Send(sel("setRepeatCount:"), float32(math.Inf(1)))
	layer.Send(selAddAnimation, animation, NSString("endless"))
	if LayerGeometryEnding(layer) || !LayerGeometryAnimating(layer) {
		t.Fatal("endless geometry must run the display clock but leave app tests settled")
	}
	animation.Send(sel("setRepeatCount:"), float32(0))
	layer.Send(selAddAnimation, animation, NSString("finite"))
	if !LayerGeometryEnding(layer) {
		t.Fatal("finite native transform animation must keep app tests settling")
	}
}

func TestLayerGeometryIgnoresCompletedAnimationRetainedInKeys(t *testing.T) {
	now := 1000.0
	clock := caCurrentMediaTime
	caCurrentMediaTime = func() float64 { return now }
	defer func() { caCurrentMediaTime = clock }()

	layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer layer.Send(selRelease)

	// A completed animation still retained in animationKeys (as Core Animation
	// can leave on occluded or background windows) must not stall settling.
	expired := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("transform"))
	expired.Send(sel("setDuration:"), float64(0.18))
	expired.Send(sel("setBeginTime:"), now-1.0)
	layer.Send(selAddAnimation, expired, NSString("nsgo.transform"))
	if LayerGeometryEnding(layer) {
		t.Fatal("completed finite transform animation kept LayerGeometryEnding true")
	}
	if LayerGeometryAnimating(layer) {
		t.Fatal("completed finite transform animation kept LayerGeometryAnimating true")
	}

	// An active finite animation whose active duration has not yet elapsed must stay true.
	active := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("transform"))
	active.Send(sel("setDuration:"), float64(0.18))
	active.Send(sel("setBeginTime:"), now-0.05)
	layer.Send(selAddAnimation, active, NSString("nsgo.transform"))
	if !LayerGeometryEnding(layer) || !LayerGeometryAnimating(layer) {
		t.Fatal("in-flight finite transform animation was not reported active")
	}

	// Advancing media time past beginTime + duration expires it.
	now += 0.20
	if LayerGeometryEnding(layer) || LayerGeometryAnimating(layer) {
		t.Fatal("finite transform animation remained active after its duration elapsed")
	}

	// A delayed animation (beginTime in the future) is still pending and must stay true.
	delayed := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("transform"))
	delayed.Send(sel("setDuration:"), float64(0.18))
	delayed.Send(sel("setBeginTime:"), now+0.5)
	layer.Send(selAddAnimation, delayed, NSString("nsgo.transform"))
	if !LayerGeometryEnding(layer) || !LayerGeometryAnimating(layer) {
		t.Fatal("delayed transform animation was not reported active")
	}

	// Autoreversing + repeated animation lasts duration * repeatCount * 2 / speed.
	// With duration=0.2, repeatCount=2, autoreverses=true, speed=2: active = 0.4s.
	rev := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("bounds"))
	rev.Send(sel("setDuration:"), float64(0.2))
	rev.Send(sel("setRepeatCount:"), float32(2))
	rev.Send(sel("setAutoreverses:"), true)
	rev.Send(sel("setSpeed:"), float32(2))
	rev.Send(sel("setBeginTime:"), now-0.3)
	layer.Send(selAddAnimation, rev, NSString("nsgo.transform"))
	if !LayerGeometryEnding(layer) {
		t.Fatal("in-flight autoreversing repeated animation was reported finished early")
	}
	now += 0.15 // elapsed 0.45s >= 0.40s
	if LayerGeometryEnding(layer) {
		t.Fatal("completed autoreversing repeated animation remained active")
	}
}

func TestAnimationEndingHandlesGroupsAndEndless(t *testing.T) {
	now := 2000.0
	clock := caCurrentMediaTime
	caCurrentMediaTime = func() float64 { return now }
	defer func() { caCurrentMediaTime = clock }()

	layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer layer.Send(selRelease)

	child := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("position"))
	child.Send(sel("setDuration:"), float64(0.2))
	arr := objc.ID(Class("NSArray")).Send(sel("arrayWithObject:"), child)
	group := objc.ID(Class("CAAnimationGroup")).Send(sel("animation"))
	group.Send(sel("setAnimations:"), arr)
	group.Send(sel("setDuration:"), float64(0.2))
	group.Send(sel("setBeginTime:"), now-0.5)
	layer.Send(selAddAnimation, group, NSString("nsgo.group"))

	if AnimationEnding(layer, group) {
		t.Fatal("expired CAAnimationGroup kept AnimationEnding true")
	}
	if LayerGeometryEnding(layer) {
		t.Fatal("expired CAAnimationGroup kept LayerGeometryEnding true")
	}

	endless := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("transform"))
	endless.Send(sel("setDuration:"), float64(1.0))
	endless.Send(sel("setRepeatCount:"), float32(math.Inf(1)))
	endless.Send(sel("setBeginTime:"), now-10.0)
	layer.Send(selAddAnimation, endless, NSString("nsgo.group"))
	if AnimationEnding(layer, endless) {
		t.Fatal("endless animation kept AnimationEnding true")
	}
	if !LayerGeometryAnimating(layer) || LayerGeometryEnding(layer) {
		t.Fatal("endless animation must keep LayerGeometryAnimating true and LayerGeometryEnding false")
	}
}

// UIRefreshControl keeps finite animations that never begin on a layer whose time stands still, which kept each step on a page with pull to refresh waiting for five seconds.
func TestAnimationOnAStoppedLayerIsNotEnding(t *testing.T) {
	layer := objc.ID(objc.GetClass("CALayer")).Send(selNew)
	defer layer.Send(selRelease)
	fade := objc.ID(Class("CABasicAnimation")).Send(sel("animationWithKeyPath:"), NSString("opacity"))
	fade.Send(sel("setDuration:"), 1.0)
	layer.Send(selAddAnimation, fade, NSString("opacity"))
	held := layer.Send(sel("animationForKey:"), NSString("opacity"))
	if !AnimationEnding(layer, held) {
		t.Fatal("an animation that is to begin was reported finished")
	}
	layer.Send(sel("setSpeed:"), float32(0))
	if AnimationEnding(layer, held) {
		t.Error("an animation on a stopped layer counts as playing")
	}
}
