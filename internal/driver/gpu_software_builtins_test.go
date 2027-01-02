package driver

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// callExpr is a call as the front ends emit it, for the interpreter to evaluate.
func callExpr(f shaderir.BuiltinFunc, args ...shaderir.Expr) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.Call, Exprs: append([]shaderir.Expr{{Type: shaderir.BuiltinFuncExpr, BuiltinFunc: f}}, args...)}
}

func numberExpr(v float64) shaderir.Expr {
	return shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeFloat64(v)}
}

func closeEnough(got, want float32) bool {
	if math.IsNaN(float64(want)) {
		return math.IsNaN(float64(got))
	}
	return math.Abs(float64(got-want)) <= 1e-5*(1+math.Abs(float64(want)))
}

// The software device evaluates the builtins the shader front ends emit against Go's math package, so headless tests and offscreen rendering see the same numbers as a native device (#2334).
func TestSoftwareDeviceEvaluatesTheMathBuiltins(t *testing.T) {
	vm := &irVM{}
	cases := []struct {
		name string
		expr shaderir.Expr
		want float32
	}{
		{"asin", callExpr(shaderir.Asin, numberExpr(0.5)), float32(math.Asin(0.5))},
		{"acos", callExpr(shaderir.Acos, numberExpr(0.5)), float32(math.Acos(0.5))},
		{"atan", callExpr(shaderir.Atan, numberExpr(0.5)), float32(math.Atan(0.5))},
		{"atan2", callExpr(shaderir.Atan2, numberExpr(1), numberExpr(2)), float32(math.Atan2(1, 2))},
		{"exp", callExpr(shaderir.Exp, numberExpr(1.5)), float32(math.Exp(1.5))},
		{"exp2", callExpr(shaderir.Exp2, numberExpr(1.5)), float32(math.Exp2(1.5))},
		{"log", callExpr(shaderir.Log, numberExpr(2.5)), float32(math.Log(2.5))},
		{"log2", callExpr(shaderir.Log2, numberExpr(2.5)), float32(math.Log2(2.5))},
		{"sinh", callExpr(shaderir.Sinh, numberExpr(1.5)), float32(math.Sinh(1.5))},
		{"cosh", callExpr(shaderir.Cosh, numberExpr(1.5)), float32(math.Cosh(1.5))},
		{"tanh", callExpr(shaderir.Tanh, numberExpr(1.5)), float32(math.Tanh(1.5))},
		{"trunc", callExpr(shaderir.Trunc, numberExpr(-1.7)), float32(math.Trunc(-1.7))},
		{"round", callExpr(shaderir.RoundEven, numberExpr(2.5)), float32(math.RoundToEven(2.5))},
		{"sign", callExpr(shaderir.Sign, numberExpr(-3)), -1},
		{"sign zero", callExpr(shaderir.Sign, numberExpr(0)), 0},
		{"mod", callExpr(shaderir.Mod, numberExpr(-1.5), numberExpr(1)), -1.5 - 1*float32(math.Floor(-1.5/1))},
		{"radians", callExpr(shaderir.Radians, numberExpr(180)), float32(math.Pi)},
		{"degrees", callExpr(shaderir.Degrees, numberExpr(math.Pi)), 180},
		{"distance", callExpr(shaderir.Distance,
			callExpr(shaderir.Vec3F, numberExpr(1), numberExpr(2), numberExpr(3)),
			callExpr(shaderir.Vec3F, numberExpr(4), numberExpr(6), numberExpr(3))), 5},
		{"faceforward along", callExpr(shaderir.Faceforward,
			callExpr(shaderir.Vec3F, numberExpr(0), numberExpr(0), numberExpr(1)),
			callExpr(shaderir.Vec3F, numberExpr(0), numberExpr(0), numberExpr(-1)),
			callExpr(shaderir.Vec3F, numberExpr(0), numberExpr(0), numberExpr(1))), 1},
		{"refract", callExpr(shaderir.Refract,
			callExpr(shaderir.Vec3F, numberExpr(0), numberExpr(-1), numberExpr(0)),
			callExpr(shaderir.Vec3F, numberExpr(0), numberExpr(1), numberExpr(0)),
			numberExpr(0.5)), -1},
		{"determinant", callExpr(shaderir.Determinant,
			callExpr(shaderir.Mat3F,
				numberExpr(1), numberExpr(2), numberExpr(3),
				numberExpr(0), numberExpr(1), numberExpr(4),
				numberExpr(5), numberExpr(6), numberExpr(0))), 1},
		{"transpose", callExpr(shaderir.Transpose,
			callExpr(shaderir.Mat3x2F,
				numberExpr(1), numberExpr(2),
				numberExpr(3), numberExpr(4),
				numberExpr(5), numberExpr(6))), 3},
		{"intBitsToFloat", callExpr(shaderir.IntBitsToFloat, callExpr(shaderir.FloatBitsToInt, numberExpr(2.5))), 2.5},
		{"floatBitsToUint round trip", callExpr(shaderir.UintBitsToFloat, callExpr(shaderir.FloatBitsToUint, numberExpr(-3.25))), -3.25},
		{"derivative is zero", callExpr(shaderir.Dfdx, numberExpr(7)), 0},
	}
	// A vector result is checked at the lane its value lands in.
	lanes := map[string]int{"faceforward along": 2, "refract": 1, "transpose": 1}
	for _, c := range cases {
		got := vm.evalExpr(c.expr)
		lane := lanes[c.name]
		if !closeEnough(got.f[lane], c.want) {
			t.Errorf("%s lane %d = %v, want %v", c.name, lane, got.f[lane], c.want)
		}
	}
	if got := vm.evalExpr(callExpr(shaderir.FloatBitsToInt, numberExpr(1))); got.i[0] != int32(math.Float32bits(1)) {
		t.Errorf("floatBitsToInt = %d, want %d", got.i[0], int32(math.Float32bits(1)))
	}
	if got := vm.evalExpr(callExpr(shaderir.FloatBitsToUint, numberExpr(-2))); got.u[0] != math.Float32bits(-2) {
		t.Errorf("floatBitsToUint = %d, want %d", got.u[0], math.Float32bits(-2))
	}
}

// A builtin the interpreter has no case for is reported when the pipeline is created, instead of drawing a zero where the call is.
func TestUnsupportedBuiltinIsReported(t *testing.T) {
	missing := shaderir.BuiltinFunc("__missing")
	prog := &shaderir.Program{ComputeFunc: shaderir.ComputeFunc{Block: &shaderir.Block{
		Stmts: []shaderir.Stmt{{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{callExpr(missing, numberExpr(1))}}},
	}}}
	if got := unsupportedSoftBuiltin(prog); got != missing {
		t.Fatalf("unsupportedSoftBuiltin = %q, want %q", got, missing)
	}
	if got := unsupportedSoftBuiltin(&shaderir.Program{ComputeFunc: shaderir.ComputeFunc{Block: &shaderir.Block{
		Stmts: []shaderir.Stmt{{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{callExpr(shaderir.Exp, numberExpr(1))}}},
	}}}); got != "" {
		t.Fatalf("unsupportedSoftBuiltin = %q for exp, want none", got)
	}
	for _, fn := range []shaderir.BuiltinFunc{
		shaderir.AtomicLoad, shaderir.AtomicStore, shaderir.AtomicAdd, shaderir.AtomicSub,
		shaderir.AtomicMax, shaderir.AtomicMin, shaderir.AtomicAnd, shaderir.AtomicOr,
		shaderir.AtomicXor, shaderir.AtomicExchange, shaderir.AtomicCompareExchangeWeak,
	} {
		if got := unsupportedSoftBuiltin(&shaderir.Program{ComputeFunc: shaderir.ComputeFunc{Block: &shaderir.Block{
			Stmts: []shaderir.Stmt{{Type: shaderir.ExprStmt, Exprs: []shaderir.Expr{callExpr(fn)}}},
		}}}); got != "" {
			t.Fatalf("unsupportedSoftBuiltin = %q for %s, want none", got, fn)
		}
	}
}

// Converting a runtime bool to u32, i32, f32, or a numeric vector produces 1 for true and 0 for false (#6785).
func TestSoftwareDeviceConvertsBoolToNumericScalarsAndVectors(t *testing.T) {
	vm := &irVM{}
	boolTrue := shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeBool(true)}
	boolFalse := shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeBool(false)}

	if got := vm.evalExpr(callExpr(shaderir.UintF, boolTrue)); got.u[0] != 1 {
		t.Errorf("u32(true) = %d, want 1", got.u[0])
	}
	if got := vm.evalExpr(callExpr(shaderir.UintF, boolFalse)); got.u[0] != 0 {
		t.Errorf("u32(false) = %d, want 0", got.u[0])
	}
	if got := vm.evalExpr(callExpr(shaderir.IntF, boolTrue)); got.i[0] != 1 {
		t.Errorf("i32(true) = %d, want 1", got.i[0])
	}
	if got := vm.evalExpr(callExpr(shaderir.IntF, boolFalse)); got.i[0] != 0 {
		t.Errorf("i32(false) = %d, want 0", got.i[0])
	}
	if got := vm.evalExpr(callExpr(shaderir.FloatF, boolTrue)); got.f[0] != 1 {
		t.Errorf("f32(true) = %v, want 1", got.f[0])
	}
	if got := vm.evalExpr(callExpr(shaderir.FloatF, boolFalse)); got.f[0] != 0 {
		t.Errorf("f32(false) = %v, want 0", got.f[0])
	}

	if got := vm.evalExpr(callExpr(shaderir.UVec2F, boolTrue, boolFalse)); got.u[0] != 1 || got.u[1] != 0 {
		t.Errorf("vec2<u32>(true, false) = (%d, %d), want (1, 0)", got.u[0], got.u[1])
	}
	if got := vm.evalExpr(callExpr(shaderir.UVec2F, boolTrue)); got.u[0] != 1 || got.u[1] != 1 {
		t.Errorf("vec2<u32>(true) = (%d, %d), want (1, 1)", got.u[0], got.u[1])
	}
	if got := vm.evalExpr(callExpr(shaderir.IVec2F, boolTrue, boolFalse)); got.i[0] != 1 || got.i[1] != 0 {
		t.Errorf("vec2<i32>(true, false) = (%d, %d), want (1, 0)", got.i[0], got.i[1])
	}
	if got := vm.evalExpr(callExpr(shaderir.Vec2F, boolTrue, boolFalse)); got.f[0] != 1 || got.f[1] != 0 {
		t.Errorf("vec2<f32>(true, false) = (%v, %v), want (1, 0)", got.f[0], got.f[1])
	}
	if got := vm.evalExpr(callExpr(shaderir.Vec2F, boolTrue)); got.f[0] != 1 || got.f[1] != 1 {
		t.Errorf("vec2<f32>(true) = (%v, %v), want (1, 1)", got.f[0], got.f[1])
	}
}

// A sum or difference of matrices has every entry, not only the first.
func TestSoftwareDeviceAddsWholeMatrices(t *testing.T) {
	for _, typ := range []shaderir.BasicType{shaderir.Mat2, shaderir.Mat3x2, shaderir.Mat4} {
		a, b := irVal{typ: shaderir.Type{Main: typ}}, irVal{typ: shaderir.Type{Main: typ}}
		n := a.typ.MatrixCols() * a.typ.MatrixRows()
		for k := range n {
			a.f[k], b.f[k] = float32(k+1), float32(10*k)
		}
		sum, diff := (&irVM{}).evalBinary(shaderir.Add, a, b), (&irVM{}).evalBinary(shaderir.Sub, a, b)
		if !sum.typ.Equal(&a.typ) || !diff.typ.Equal(&a.typ) {
			t.Fatalf("%v: got %v and %v", a.typ, sum.typ, diff.typ)
		}
		for k := range n {
			if sum.f[k] != float32(11*k+1) || diff.f[k] != float32(1-9*k) {
				t.Errorf("%v entry %d: got %v and %v", a.typ, k, sum.f[k], diff.f[k])
			}
		}
	}
}

// Shifts take a u32 amount whatever they shift, and abs and sign take integers.
func TestSoftwareDeviceShiftsAndMeasuresIntegers(t *testing.T) {
	num := func(v int64, unsigned bool) shaderir.Expr {
		return shaderir.Expr{Type: shaderir.NumberExpr, Const: shaderir.MakeInt64(v), Unsigned: unsigned}
	}
	shift := func(op shaderir.Op, a, b shaderir.Expr) shaderir.Expr {
		return shaderir.Expr{Type: shaderir.Binary, Op: op, Exprs: []shaderir.Expr{a, b}}
	}
	for name, c := range map[string]struct {
		expr shaderir.Expr
		want float32
	}{
		"i32 << u32":      {shift(shaderir.LeftShift, num(-3, false), num(2, true)), -12},
		"i32 >> u32":      {shift(shaderir.RightShift, num(-12, false), num(2, true)), -3},
		"u32 << i32":      {shift(shaderir.LeftShift, num(3, true), num(2, false)), 12},
		"u32 >> u32":      {shift(shaderir.RightShift, num(12, true), num(2, true)), 3},
		"abs(i32)":        {callExpr(shaderir.Abs, num(-7, false)), 7},
		"abs(u32)":        {callExpr(shaderir.Abs, num(7, true)), 7},
		"sign(i32)":       {callExpr(shaderir.Sign, num(-7, false)), -1},
		"abs(lowest i32)": {callExpr(shaderir.Abs, num(math.MinInt32, false)), math.MinInt32},
	} {
		if got := (&irVM{}).evalExpr(callExpr(shaderir.FloatF, c.expr)).f[0]; got != c.want {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}
