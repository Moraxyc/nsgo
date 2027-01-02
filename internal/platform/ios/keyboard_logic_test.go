package ios

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestKeyboardAwayFromBottomDoesNotInsetSurface(t *testing.T) {
	ipad := keyboardRect{0, 0, 820, 1180}
	safeArea := keyboardRect{0, 1160, 820, 20}
	floating := keyboardRect{242, 682.5, 334, 334}
	undocked := keyboardRect{0, 682.5, 820, 334}

	if got, ok := keyboardInset(ipad, ipad, floating, 0, safeArea, 20); ok || got != 0 {
		t.Fatalf("floating keyboard = (%v, %v), want (0, false)", got, ok)
	}
	if got, ok := keyboardInset(ipad, ipad, undocked, 250*time.Millisecond, safeArea, 20); ok || got != 0 {
		t.Fatalf("undocked keyboard = (%v, %v), want (0, false)", got, ok)
	}
	settled := (keyboardState{phase: keyboardShown, inset: 497.5}).settle(func() driver.Points {
		return dockedGuideInset(ipad, safeArea, 20)
	})
	if settled.height() != 0 {
		t.Fatalf("settled floating height = %v, want 0", settled.height())
	}
}

func TestDockedKeyboardKeepsEndFrameAndRestoresAccessoryOnDismiss(t *testing.T) {
	iphone := keyboardRect{0, 0, 874, 402}
	keys := keyboardRect{0, 178, 874, 224}
	insetKeys := keyboardRect{0, 178, 874, 204}
	safeArea := keyboardRect{0, 382, 874, 20}
	full := keyboardRect{0, 130, 874, 272}
	insetGuide := keyboardRect{0, 182, 874, 220}

	check := func(name string, frame keyboardRect, dur time.Duration, guide keyboardRect, want driver.Points, wantOK bool) {
		t.Helper()
		got, ok := keyboardInset(iphone, iphone, frame, dur, guide, 20)
		if got != want || ok != wantOK {
			t.Errorf("%s: got (%v, %v), want (%v, %v)", name, got, ok, want, wantOK)
		}
	}
	check("animated with safeArea guide", keys, 250*time.Millisecond, safeArea, 224, true)
	check("animated with full guide keeps target", keys, 250*time.Millisecond, full, 224, true)
	check("zero-duration restores accessory height", keys, 0, full, 272, true)
	check("zero-duration inset keys restores accessory", insetKeys, 0, full, 272, true)
	// UIKit posts this one right after a turn to landscape on iOS 26.
	check("zero-duration above the docked guide", keys, 0, insetGuide, 220, true)
	check("zero-duration with safeArea guide keeps frame", keys, 0, safeArea, 224, true)
	check("off-window frame", keyboardRect{874, 178, 874, 224}, 0, full, 0, false)
}

func TestKeyboardCompletionReconcilesWithDockedGuide(t *testing.T) {
	iphone := keyboardRect{0, 0, 874, 402}
	full := keyboardRect{0, 130, 874, 272}
	keys := keyboardRect{0, 178, 874, 224}

	settle := func(k keyboardState, guide keyboardRect) keyboardState {
		return k.settle(func() driver.Points { return dockedGuideInset(iphone, guide, 20) })
	}
	transition := keyboardState{phase: keyboardTransitioning, inset: 224, until: 250 * time.Millisecond}
	if !transition.shouldReconcile(true, 100*time.Millisecond) {
		t.Fatal("completed notification must reconcile even before transition deadline")
	}
	if transition.shouldReconcile(false, 100*time.Millisecond) {
		t.Fatal("layout resize must not reconcile before transition deadline")
	}
	if !transition.shouldReconcile(false, 250*time.Millisecond) {
		t.Fatal("layout resize must reconcile at transition deadline")
	}
	if got := settle(transition, full); got != (keyboardState{phase: keyboardShown, inset: 272}) {
		t.Fatalf("settle(full) = %+v, want Shown(272)", got)
	}
	if got := settle(transition, keys); got != (keyboardState{phase: keyboardShown, inset: 224}) {
		t.Fatalf("settle(keys) = %+v, want Shown(224)", got)
	}
	if got := settle(keyboardState{phase: keyboardShown, inset: 272}, keys); got.height() != 224 {
		t.Fatalf("settle(Shown 272 -> keys) = %v, want 224", got.height())
	}
}

func TestResizingSurfaceReconcilesOpenDockedKeyboard(t *testing.T) {
	iphone := keyboardRect{0, 0, 874, 402}
	guide := keyboardRect{0, 130, 874, 272}
	resize := func(k keyboardState, bounds keyboardRect) keyboardState {
		return k.settle(func() driver.Points { return dockedGuideInset(bounds, guide, 20) })
	}
	inset, ok := keyboardInset(iphone, iphone, guide, 0, guide, 20)
	if !ok || inset != 272 {
		t.Fatalf("initial inset = (%v, %v), want (272, true)", inset, ok)
	}
	shown := keyboardState{phase: keyboardShown, inset: inset}

	short := keyboardRect{0, 0, 874, 115}
	disjoint := resize(shown, short)
	if disjoint.phase != keyboardShown || disjoint.height() != 0 {
		t.Fatalf("disjoint = %+v, want Shown(0)", disjoint)
	}
	if back := resize(disjoint, iphone); back.height() != 272 {
		t.Fatalf("resized back = %v, want 272", back.height())
	}
	if got, ok := keyboardInset(iphone, short, guide, 0, guide, 20); !ok || got != 0 {
		t.Fatalf("docked outside surface = (%v, %v), want (0, true)", got, ok)
	}
	if got := resize(shown, keyboardRect{0, 0, 874, 342}).height(); got != 212 {
		t.Fatalf("shorter surface = %v, want 212", got)
	}
	if got := resize(shown, keyboardRect{874, 0, 874, 342}).height(); got != 0 {
		t.Fatalf("side surface = %v, want 0", got)
	}
	if got := resize(shown, keyboardRect{0, 160, 874, 160}).height(); got != 160 {
		t.Fatalf("clamped surface = %v, want 160", got)
	}
}

func TestHiddenKeyboardStaysHiddenOnResizeAndLateCompletion(t *testing.T) {
	iphone := keyboardRect{0, 0, 874, 402}
	staleGuide := keyboardRect{0, 130, 874, 272}
	hiddenFrame := keyboardRect{0, 402, 874, 224}

	if got, ok := keyboardInset(iphone, iphone, hiddenFrame, 250*time.Millisecond, staleGuide, 20); ok || got != 0 {
		t.Fatalf("hidden frame = (%v, %v), want (0, false)", got, ok)
	}
	var hidden keyboardState
	if hidden.shouldReconcile(true, time.Second) || hidden.shouldReconcile(false, time.Second) {
		t.Fatal("hidden keyboard must not reconcile")
	}
	resized := hidden.settle(func() driver.Points { return dockedGuideInset(iphone, staleGuide, 20) })
	late := resized.settle(func() driver.Points { return dockedGuideInset(iphone, staleGuide, 20) })
	if resized.height() != 0 || late != (keyboardState{}) {
		t.Fatalf("hidden settled to resized=%+v late=%+v, want Hidden", resized, late)
	}
}

// The frames and guides are those UIKit reports on an iPhone 18 Pro (iOS 27) while it turns to landscape and back.
func TestTurnTakesOnlyTheKeyboardOfTheNewSize(t *testing.T) {
	portrait, landscape := keyboardRect{0, 0, 402, 874}, keyboardRect{0, 0, 874, 402}
	toLandscape, toPortrait := keyboardTurn{id: 1, width: 874, height: 402}, keyboardTurn{id: 2, width: 402, height: 874}
	for _, c := range []struct {
		name          string
		turn          keyboardTurn
		bounds, frame keyboardRect
		want          bool
	}{
		{"the old keyboard in the new size", toLandscape, landscape, keyboardRect{0, 73, 402, 329}, false},
		{"a frame partway", toLandscape, landscape, keyboardRect{0, 33.6, 402, 368.4}, false},
		{"an empty frame of the new size", toLandscape, landscape, keyboardRect{0, 402, 874, 0}, false},
		{"the new frame before the new size", toLandscape, portrait, keyboardRect{0, 178, 874, 224}, false},
		{"the new frame", toLandscape, landscape, keyboardRect{0, 178, 874, 224}, true},
		{"the old safe area in the new size", toPortrait, portrait, keyboardRect{0, 840, 874, 34}, false},
		{"the new frame in portrait", toPortrait, portrait, keyboardRect{0, 545, 402, 329}, true},
		{"a floating keyboard", toPortrait, portrait, keyboardRect{40, 400, 320, 260}, false},
		{"any frame between turns", keyboardTurn{}, portrait, keyboardRect{0, 178, 874, 224}, true},
	} {
		if got := c.turn.takes(c.bounds, c.frame); got != c.want {
			t.Errorf("%s: takes = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMapKeyboardTraits(t *testing.T) {
	got := mapKeyboardTraits(7, 7, 2, 1, true, true, true)
	want := driver.KeyboardTraits{
		Kind:                    driver.KeyboardInputEmail,
		ReturnKey:               driver.KeyboardReturnSend,
		Autocapitalization:      driver.KeyboardAutocapSentences,
		Secure:                  true,
		DarkAppearance:          true,
		HasFullAccess:           true,
		NeedsInputModeSwitchKey: true,
	}
	if got != want {
		t.Fatalf("mapKeyboardTraits = %+v, want %+v", got, want)
	}

	gotNum := mapKeyboardTraits(11, 6, 3, 2, false, false, false)
	if gotNum.Kind != driver.KeyboardInputNumberPad || gotNum.ReturnKey != driver.KeyboardReturnSearch || gotNum.Autocapitalization != driver.KeyboardAutocapAllCharacters || gotNum.DarkAppearance {
		t.Fatalf("mapKeyboardTraits numeric = %+v", gotNum)
	}
}
