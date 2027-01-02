package shaderir

import (
	"math"
	"strconv"
)

// ConstKind is the kind of value a [Const] holds.
type ConstKind uint8

const (
	ConstNone ConstKind = iota
	ConstBool
	ConstInt
	ConstFloat
)

// Const is a constant of a program: a bool, an integer that fits an int64 or a uint64, or a float64. The zero Const is none. Equal constants of a kind are ==.
//
// The compilers in internal/shader fold constants with go/constant and convert them as they emit a program. This package holds its own, as go/constant would link math/big into every app that loads a precompiled shader.
type Const struct {
	kind ConstKind
	// big marks bits as an integer above math.MaxInt64, which only a uint64 holds.
	big  bool
	bits uint64
}

func MakeBool(b bool) Const {
	c := Const{kind: ConstBool}
	if b {
		c.bits = 1
	}
	return c
}

func MakeInt64(v int64) Const { return Const{kind: ConstInt, bits: uint64(v)} }

func MakeUint64(v uint64) Const { return Const{kind: ConstInt, big: v > math.MaxInt64, bits: v} }

// MakeFloat64 returns v as a Const, and -0 as 0, as go/constant does.
func MakeFloat64(v float64) Const {
	if v == 0 {
		v = 0
	}
	return Const{kind: ConstFloat, bits: math.Float64bits(v)}
}

func (c Const) Kind() ConstKind { return c.kind }

// Bool returns a bool's value, and false for other kinds.
func (c Const) Bool() bool { return c.kind == ConstBool && c.bits != 0 }

// Int64 returns an integer's value and whether an int64 holds it, and 0 and false for other kinds.
func (c Const) Int64() (v int64, exact bool) {
	if c.kind != ConstInt {
		return 0, false
	}
	return int64(c.bits), !c.big
}

// Uint64 returns an integer's value and whether a uint64 holds it, and 0 and false for other kinds.
func (c Const) Uint64() (v uint64, exact bool) {
	if c.kind != ConstInt {
		return 0, false
	}
	return c.bits, c.big || int64(c.bits) >= 0
}

// Float64 returns a number's value, rounded for an integer no float64 holds, and 0 for other kinds.
func (c Const) Float64() float64 {
	switch {
	case c.kind == ConstFloat:
		return math.Float64frombits(c.bits)
	case c.kind != ConstInt:
		return 0
	case c.big:
		return float64(c.bits)
	}
	return float64(int64(c.bits))
}

// Neg returns -c, c a number whose negative an int64 or a float64 holds.
func (c Const) Neg() Const {
	if c.kind == ConstFloat {
		return MakeFloat64(-c.Float64())
	}
	return Const{kind: c.kind, bits: -c.bits}
}

func (c Const) String() string {
	switch c.kind {
	case ConstBool:
		return strconv.FormatBool(c.Bool())
	case ConstInt:
		if c.big {
			return strconv.FormatUint(c.bits, 10)
		}
		return strconv.FormatInt(int64(c.bits), 10)
	case ConstFloat:
		return strconv.FormatFloat(c.Float64(), 'g', -1, 64)
	}
	return "unknown"
}
