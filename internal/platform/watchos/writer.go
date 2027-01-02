package watchos

import (
	"encoding/binary"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The ops the host's Store.apply reads, in Host.swift's order.
const (
	opCreate byte = iota + 1
	opInsert
	opRemove
	opDelete
	opFrame
	opLook
	opInk
	opRedraw
	opScroll
	opScrollTo
	opInput
	opFocus
	opBlur
	opAlert
	opRoot
	opLock
	opDismiss
	opCull
	opAccess
	opAuthSession
	opPermission
	opStickyCells
	opRetire
	opCrown
	opSymbol
	opPlaySymbol
)

// writer writes ops as the host's Reader reads them: little-endian
// numbers and length-prefixed UTF-8.
type writer struct{ buf []byte }

// op writes an op and its node IDs.
func (w *writer) op(op byte, ids ...driver.NodeID) {
	w.buf = append(w.buf, op)
	for _, id := range ids {
		w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(id))
	}
}

func (w *writer) byte(b byte) { w.buf = append(w.buf, b) }

func (w *writer) u32(v uint32) { w.buf = binary.LittleEndian.AppendUint32(w.buf, v) }

func (w *writer) flag(b bool) {
	if b {
		w.byte(1)
	} else {
		w.byte(0)
	}
}

func (w *writer) f64(vs ...float64) {
	for _, v := range vs {
		w.buf = binary.LittleEndian.AppendUint64(w.buf, math.Float64bits(v))
	}
}

func (w *writer) str(s string) {
	w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(len(s)))
	w.buf = append(w.buf, s...)
}

func (w *writer) crown(mode uint8) {
	w.byte(opCrown)
	w.byte(mode)
}

// input encodes opInput for host node id: placeholder (str), masked (flag),
// disabled (flag), and value (str), matching Host.swift's Store.apply(.input).
func (w *writer) input(id driver.NodeID, placeholder string, masked, disabled bool, value string) {
	w.op(opInput, id)
	w.str(placeholder)
	w.flag(masked)
	w.flag(disabled)
	w.str(value)
}

// alert encodes opAlert: id (u32), title (str), message (str), action count
// (u32), each action's label (str) and role (u8), and hasInput (flag) followed
// when set by value (str), placeholder (str), required (flag) and secure (flag),
// matching Host.swift's Store.apply(.alert).
func (w *writer) alert(a *driver.AlertConfig) {
	w.op(opAlert, driver.NodeID(a.ID))
	w.str(a.Title)
	w.str(a.Message)
	w.u32(uint32(len(a.Actions)))
	for _, act := range a.Actions {
		w.str(act.Label)
		var role byte
		switch act.Role {
		case driver.AlertCancel:
			role = 1
		case driver.AlertDestructive:
			role = 2
		}
		w.byte(role)
	}
	w.flag(a.Input != nil)
	if a.Input != nil {
		w.str(a.Input.Value)
		w.str(a.Input.Placeholder)
		w.flag(a.Input.Required)
		w.flag(a.Input.Secure)
	}
}

// symbol encodes opSymbol for host node id, the SF Symbol c shows at its
// natural size (the image UIKit measured): name (str), mode (u8), colors
// (u32 count, each 0xRRGGBBAA u32), point size (f64), weight (u32),
// scale (u8), variable (flag), value (f64), effect (u8) and the natural
// width and height (f64), matching Host.swift's Store.apply(.symbol). The
// mode, scale and effect are driver's numbers.
func (w *writer) symbol(id driver.NodeID, c driver.SymbolConfig, natural driver.Size) {
	w.op(opSymbol, id)
	w.str(c.Name)
	w.byte(byte(c.Mode))
	w.u32(uint32(len(c.Colors)))
	for _, col := range c.Colors {
		w.u32(uint32(col))
	}
	w.f64(float64(c.Size))
	w.u32(uint32(c.Weight))
	w.byte(byte(c.Scale))
	w.flag(c.Variable)
	w.f64(c.Value)
	w.byte(byte(c.Effect))
	w.f64(float64(natural.Width), float64(natural.Height))
}

// playSymbol encodes opPlaySymbol: host node id plays effect (u8) once.
func (w *writer) playSymbol(id driver.NodeID, effect driver.SymbolEffect) {
	w.op(opPlaySymbol, id)
	w.byte(byte(effect))
}

// symbolPlay is the effect a SymbolComponent's command plays once: "play"
// with a SymbolEffect, but the scales, which only hold through the config.
func symbolPlay(name string, data any) (driver.SymbolEffect, bool) {
	effect, ok := data.(driver.SymbolEffect)
	if name != "play" || !ok || effect == driver.SymbolNoEffect || effect == driver.SymbolScaleUp ||
		effect == driver.SymbolScaleDown || effect > driver.SymbolScaleDown {
		return 0, false
	}
	return effect, true
}
