package watchos

import (
	"encoding/binary"
	"fmt"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func readTestU8(t *testing.T, buf []byte, at *int) byte {
	t.Helper()
	if *at >= len(buf) {
		t.Fatalf("truncated u8 at %d (len %d)", *at, len(buf))
	}
	v := buf[*at]
	*at++
	return v
}

func readTestU32(t *testing.T, buf []byte, at *int) uint32 {
	t.Helper()
	if *at+4 > len(buf) {
		t.Fatalf("truncated u32 at %d (len %d)", *at, len(buf))
	}
	v := binary.LittleEndian.Uint32(buf[*at : *at+4])
	*at += 4
	return v
}

func readTestStr(t *testing.T, buf []byte, at *int) string {
	t.Helper()
	n := int(readTestU32(t, buf, at))
	if n > len(buf)-*at {
		t.Fatalf("truncated string len %d at %d (len %d)", n, *at, len(buf))
	}
	s := string(buf[*at : *at+n])
	*at += n
	return s
}

func TestWatchInputWireFormat(t *testing.T) {
	var w writer
	w.input(42, "Enter PIN", true, false, "1234-日本語")
	w.crown(crownModeDetent)

	at := 0
	if op := readTestU8(t, w.buf, &at); op != opInput {
		t.Fatalf("op = %d, want opInput (%d)", op, opInput)
	}
	if id := readTestU32(t, w.buf, &at); id != 42 {
		t.Fatalf("id = %d, want 42", id)
	}
	if placeholder := readTestStr(t, w.buf, &at); placeholder != "Enter PIN" {
		t.Fatalf("placeholder = %q, want %q", placeholder, "Enter PIN")
	}
	if masked := readTestU8(t, w.buf, &at); masked != 1 {
		t.Fatalf("masked = %d, want 1", masked)
	}
	if disabled := readTestU8(t, w.buf, &at); disabled != 0 {
		t.Fatalf("disabled = %d, want 0", disabled)
	}
	if value := readTestStr(t, w.buf, &at); value != "1234-日本語" {
		t.Fatalf("value = %q, want %q", value, "1234-日本語")
	}
	if op := readTestU8(t, w.buf, &at); op != opCrown {
		t.Fatalf("trailing op = %d, want opCrown (%d)", op, opCrown)
	}
	if mode := readTestU8(t, w.buf, &at); mode != crownModeDetent {
		t.Fatalf("trailing crown mode = %d, want %d", mode, crownModeDetent)
	}
	if at != len(w.buf) {
		t.Fatalf("consumed %d bytes of %d", at, len(w.buf))
	}
}

func TestWatchAlertWireFormatAndLargeActionCount(t *testing.T) {
	roles := []driver.AlertRole{driver.AlertDefault, driver.AlertCancel, driver.AlertDestructive}
	wantRoles := []byte{0, 1, 2}

	for _, count := range []int{0, 3, 255, 256, 300} {
		t.Run(fmt.Sprintf("%d_actions", count), func(t *testing.T) {
			actions := make([]driver.AlertAction, count)
			for i := range actions {
				actions[i] = driver.AlertAction{
					Label: fmt.Sprintf("Action %d", i),
					Role:  roles[i%len(roles)],
				}
			}
			cfg := &driver.AlertConfig{
				ID:      77,
				Title:   "Confirm",
				Message: "Choose an action",
				Actions: actions,
			}

			var w writer
			w.alert(cfg)
			w.crown(crownModeContinuous)

			at := 0
			if op := readTestU8(t, w.buf, &at); op != opAlert {
				t.Fatalf("op = %d, want opAlert (%d)", op, opAlert)
			}
			if id := readTestU32(t, w.buf, &at); id != 77 {
				t.Fatalf("id = %d, want 77", id)
			}
			if title := readTestStr(t, w.buf, &at); title != "Confirm" {
				t.Fatalf("title = %q, want %q", title, "Confirm")
			}
			if msg := readTestStr(t, w.buf, &at); msg != "Choose an action" {
				t.Fatalf("message = %q, want %q", msg, "Choose an action")
			}
			gotCount := int(readTestU32(t, w.buf, &at))
			if gotCount != count {
				t.Fatalf("declared action count = %d, want %d", gotCount, count)
			}
			for i := range gotCount {
				label := readTestStr(t, w.buf, &at)
				role := readTestU8(t, w.buf, &at)
				if want := fmt.Sprintf("Action %d", i); label != want {
					t.Fatalf("action[%d].label = %q, want %q", i, label, want)
				}
				if want := wantRoles[i%len(wantRoles)]; role != want {
					t.Fatalf("action[%d].role = %d, want %d", i, role, want)
				}
			}
			if hasInput := readTestU8(t, w.buf, &at); hasInput != 0 {
				t.Fatalf("hasInput = %d, want 0", hasInput)
			}
			// Trailing op must align with zero stream desync.
			if op := readTestU8(t, w.buf, &at); op != opCrown {
				t.Fatalf("trailing op = %d, want opCrown (%d)", op, opCrown)
			}
			if mode := readTestU8(t, w.buf, &at); mode != crownModeContinuous {
				t.Fatalf("trailing crown mode = %d, want %d", mode, crownModeContinuous)
			}
			if at != len(w.buf) {
				t.Fatalf("consumed %d bytes of %d", at, len(w.buf))
			}
		})
	}
}

func TestWatchAlertInputWireFormat(t *testing.T) {
	cfg := &driver.AlertConfig{
		ID:      88,
		Title:   "Unlock",
		Message: "Enter passcode",
		Input:   &driver.AlertInput{Value: "1234", Placeholder: "Passcode", Required: true, Secure: true},
		Actions: []driver.AlertAction{{Label: "Cancel", Role: driver.AlertCancel}, {Label: "Unlock"}},
	}
	var w writer
	w.alert(cfg)
	w.crown(crownModeDetent)

	at := 0
	if op := readTestU8(t, w.buf, &at); op != opAlert {
		t.Fatalf("op = %d, want opAlert (%d)", op, opAlert)
	}
	if id := readTestU32(t, w.buf, &at); id != 88 {
		t.Fatalf("id = %d, want 88", id)
	}
	if title := readTestStr(t, w.buf, &at); title != "Unlock" {
		t.Fatalf("title = %q", title)
	}
	if msg := readTestStr(t, w.buf, &at); msg != "Enter passcode" {
		t.Fatalf("message = %q", msg)
	}
	if n := readTestU32(t, w.buf, &at); n != 2 {
		t.Fatalf("action count = %d, want 2", n)
	}
	if label, role := readTestStr(t, w.buf, &at), readTestU8(t, w.buf, &at); label != "Cancel" || role != 1 {
		t.Fatalf("action[0] = (%q, %d)", label, role)
	}
	if label, role := readTestStr(t, w.buf, &at), readTestU8(t, w.buf, &at); label != "Unlock" || role != 0 {
		t.Fatalf("action[1] = (%q, %d)", label, role)
	}
	if hasInput := readTestU8(t, w.buf, &at); hasInput != 1 {
		t.Fatalf("hasInput = %d, want 1", hasInput)
	}
	if val := readTestStr(t, w.buf, &at); val != "1234" {
		t.Fatalf("value = %q, want 1234", val)
	}
	if ph := readTestStr(t, w.buf, &at); ph != "Passcode" {
		t.Fatalf("placeholder = %q, want Passcode", ph)
	}
	if req := readTestU8(t, w.buf, &at); req != 1 {
		t.Fatalf("required = %d, want 1", req)
	}
	if sec := readTestU8(t, w.buf, &at); sec != 1 {
		t.Fatalf("secure = %d, want 1", sec)
	}
	if op := readTestU8(t, w.buf, &at); op != opCrown {
		t.Fatalf("trailing op = %d, want opCrown", op)
	}
	if mode := readTestU8(t, w.buf, &at); mode != crownModeDetent {
		t.Fatalf("trailing crown = %d", mode)
	}
	if at != len(w.buf) {
		t.Fatalf("consumed %d bytes of %d", at, len(w.buf))
	}
}

func readTestF64(t *testing.T, buf []byte, at *int) float64 {
	t.Helper()
	if *at+8 > len(buf) {
		t.Fatalf("truncated f64 at %d (len %d)", *at, len(buf))
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(buf[*at : *at+8]))
	*at += 8
	return v
}

// TestWatchSymbolWireFormat pins opSymbol and opPlaySymbol to what
// Host.swift's Store.apply reads, the effects and modes by driver's
// numbers, which its Symbol and SymbolEffects switch on.
func TestWatchSymbolWireFormat(t *testing.T) {
	if driver.SymbolPalette != 2 || driver.SymbolMulticolor != 3 || driver.SymbolScaleLarge != 2 ||
		driver.SymbolBounce != 5 || driver.SymbolWiggle != 6 || driver.SymbolScaleDown != 8 {
		t.Fatal("driver's symbol numbers moved: update Host.swift's Symbol and SymbolEffects")
	}
	c := driver.SymbolConfig{Name: "speaker.wave.3.fill", Mode: driver.SymbolPalette,
		Colors: []driver.Color{driver.RGB(0xff0000), driver.RGB(0x00ff00)}, Size: 17, Weight: driver.FontWeightBold,
		Scale: driver.SymbolScaleLarge, Variable: true, Value: 0.5, Effect: driver.SymbolPulse}
	var w writer
	w.symbol(9, c, driver.Size{Width: 21, Height: 18.5})
	w.playSymbol(9, driver.SymbolBounce)
	w.crown(crownModeDetent)

	at := 0
	if op := readTestU8(t, w.buf, &at); op != opSymbol {
		t.Fatalf("op = %d, want opSymbol (%d)", op, opSymbol)
	}
	if id := readTestU32(t, w.buf, &at); id != 9 {
		t.Fatalf("id = %d, want 9", id)
	}
	if name := readTestStr(t, w.buf, &at); name != c.Name {
		t.Fatalf("name = %q", name)
	}
	if mode := readTestU8(t, w.buf, &at); mode != 2 {
		t.Fatalf("mode = %d, want palette (2)", mode)
	}
	if n := readTestU32(t, w.buf, &at); n != 2 {
		t.Fatalf("%d colors, want 2", n)
	}
	for i, want := range []uint32{0xff0000ff, 0x00ff00ff} {
		if got := readTestU32(t, w.buf, &at); got != want {
			t.Fatalf("color %d = %#x, want %#x", i, got, want)
		}
	}
	if size := readTestF64(t, w.buf, &at); size != 17 {
		t.Fatalf("size = %v", size)
	}
	if weight := readTestU32(t, w.buf, &at); weight != 700 {
		t.Fatalf("weight = %d, want 700", weight)
	}
	if scale := readTestU8(t, w.buf, &at); scale != 2 {
		t.Fatalf("scale = %d, want large (2)", scale)
	}
	if variable := readTestU8(t, w.buf, &at); variable != 1 {
		t.Fatalf("variable = %d", variable)
	}
	if value := readTestF64(t, w.buf, &at); value != 0.5 {
		t.Fatalf("value = %v", value)
	}
	if effect := readTestU8(t, w.buf, &at); effect != 1 {
		t.Fatalf("effect = %d, want pulse (1)", effect)
	}
	if nw, nh := readTestF64(t, w.buf, &at), readTestF64(t, w.buf, &at); nw != 21 || nh != 18.5 {
		t.Fatalf("natural = %vx%v", nw, nh)
	}
	if op := readTestU8(t, w.buf, &at); op != opPlaySymbol {
		t.Fatalf("op = %d, want opPlaySymbol (%d)", op, opPlaySymbol)
	}
	if id, effect := readTestU32(t, w.buf, &at), readTestU8(t, w.buf, &at); id != 9 || effect != 5 {
		t.Fatalf("play = %d %d, want 9 bounce (5)", id, effect)
	}
	if op := readTestU8(t, w.buf, &at); op != opCrown {
		t.Fatalf("trailing op = %d, want opCrown", op)
	}
	if readTestU8(t, w.buf, &at); at != len(w.buf) {
		t.Fatalf("consumed %d bytes of %d", at, len(w.buf))
	}
}

func TestWatchSymbolPlay(t *testing.T) {
	for _, c := range []struct {
		name string
		data any
		ok   bool
	}{
		{"play", driver.SymbolBounce, true},
		{"play", driver.SymbolWiggle, true},
		{"play", driver.SymbolPulse, true},
		{"play", driver.SymbolNoEffect, false},
		{"play", driver.SymbolScaleUp, false},
		{"play", driver.SymbolScaleDown, false},
		{"play", "bounce", false},
		{"stop", driver.SymbolBounce, false},
	} {
		if effect, ok := symbolPlay(c.name, c.data); ok != c.ok || ok && effect != c.data {
			t.Errorf("symbolPlay(%q, %v) = %v, %v", c.name, c.data, effect, ok)
		}
	}
}
