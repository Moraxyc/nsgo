package linux

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestKeyWaitStateLifecycle(t *testing.T) {
	t0 := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	t.Run("value then selection held and taken", func(t *testing.T) {
		var k keyWaitState
		if k.press(t0) {
			t.Fatal("first press should not report existing waiting items")
		}
		held, arm := k.holdValue("X", 2, t0.Add(5*time.Millisecond))
		if !held || arm != keyWaitTime-5*time.Millisecond {
			t.Fatalf("holdValue = (%v, %v), want (true, %v)", held, arm, keyWaitTime-5*time.Millisecond)
		}
		held, arm = k.holdSelection(driver.TextRange{Start: 1, End: 1}, 0, 2, t0.Add(6*time.Millisecond))
		if !held || arm != 0 {
			t.Fatalf("holdSelection = (%v, %v), want (true, 0)", held, arm)
		}
		// A second key extends the window while preserving what waited.
		if !k.press(t0.Add(10 * time.Millisecond)) {
			t.Fatal("second press should report existing waiting items")
		}
		rem, ok := k.active(t0.Add(keyWaitTime + 5*time.Millisecond))
		if !ok || rem != 5*time.Millisecond {
			t.Fatalf("active after extend = (%v, %v), want (5ms, true)", rem, ok)
		}
		val, sel := k.take()
		if val == nil || val.text != "X" || val.count != 2 {
			t.Fatalf("val = %+v, want {X 2}", val)
		}
		if sel == nil || sel.r != (driver.TextRange{Start: 1, End: 1}) || sel.count != 3 {
			t.Fatalf("sel = %+v, want {{1 1} 3}", sel)
		}
		if !k.empty() || k.pending {
			t.Fatal("take did not reset state")
		}
	})

	t.Run("value drops earlier waiting selection", func(t *testing.T) {
		var k keyWaitState
		k.press(t0)
		held, arm := k.holdSelection(driver.TextRange{Start: 1, End: 2}, 0, 0, t0.Add(2*time.Millisecond))
		if !held || arm <= 0 {
			t.Fatalf("holdSelection = (%v, %v), want held with positive arm", held, arm)
		}
		held, arm = k.holdValue("Y", 0, t0.Add(3*time.Millisecond))
		if !held || arm != 0 {
			t.Fatalf("holdValue = (%v, %v), want (true, 0)", held, arm)
		}
		val, sel := k.take()
		if val == nil || val.text != "Y" || sel != nil {
			t.Fatalf("take = (%+v, %+v), want ({Y 0}, nil)", val, sel)
		}
	})

	t.Run("expired window refuses hold", func(t *testing.T) {
		var k keyWaitState
		k.press(t0)
		if held, arm := k.holdValue("X", 0, t0.Add(keyWaitTime)); held || arm != 0 {
			t.Fatalf("holdValue at deadline = (%v, %v), want (false, 0)", held, arm)
		}
		if held, arm := k.holdSelection(driver.TextRange{Start: 1, End: 1}, 0, 0, t0.Add(keyWaitTime+time.Millisecond)); held || arm != 0 {
			t.Fatalf("holdSelection past deadline = (%v, %v), want (false, 0)", held, arm)
		}
	})
}

func TestMayStartComposition(t *testing.T) {
	const (
		shift   = 1 << 0
		control = 1 << 2
		alt     = 1 << 3
		super   = 1 << 26
	)
	toRune := func(kv uint32) rune {
		if kv == 0x06c6 { // Cyrillic ef
			return 'ф'
		}
		return 0
	}
	for _, tc := range []struct {
		name   string
		keyval uint32
		state  uint32
		want   bool
	}{
		{"letter", 'a', 0, true},
		{"shifted letter", 'A', shift, true},
		{"space", ' ', 0, true},
		{"cyrillic keysym", 0x06c6, 0, true},
		{"unicode keysym", 0x010000e9, 0, true},
		{"keypad digit", 0xffb1, 0, true},
		{"dead acute", 0xfe51, 0, true},
		{"compose multi_key", 0xff20, 0, true},
		{"ctrl+shift+u", 'U', control | shift, true},
		{"ctrl+u without shift", 'u', control, false},
		{"ctrl+c", 'c', control, false},
		{"alt+a", 'a', alt, false},
		{"super+a", 'a', super, false},
		{"shift alone", 0xffe1, 0, false},
		{"control alone", 0xffe3, 0, false},
		{"left arrow", 0xff51, 0, false},
		{"backspace", 0xff08, 0, false},
		{"return", 0xff0d, 0, false},
		{"escape", 0xff1b, 0, false},
		{"tab", 0xff09, 0, false},
		{"f1", 0xffbe, 0, false},
	} {
		if got := mayStartComposition(tc.keyval, tc.state, toRune); got != tc.want {
			t.Errorf("%s: mayStartComposition(%#x, %#x) = %v, want %v", tc.name, tc.keyval, tc.state, got, tc.want)
		}
	}
}
