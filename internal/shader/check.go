// Copyright 2023 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Modified by the MyGo contributors: uint and uvecN.

package shader

import (
	gconstant "go/constant"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

func ResolveUntypedConstsForBinaryOp(op shaderir.Op, lhs, rhs gconstant.Value, lhst, rhst shaderir.Type) (newLhs, newRhs gconstant.Value, ok bool) {
	if lhst.Main == shaderir.None && rhst.Main == shaderir.None {
		if op == shaderir.LeftShift || op == shaderir.RightShift {
			newLhs = gconstant.ToInt(lhs)
			newRhs = gconstant.ToInt(rhs)

			if newLhs.Kind() == gconstant.Unknown {
				return nil, nil, false
			}
			if newRhs.Kind() == gconstant.Unknown {
				return nil, nil, false
			}
			return newLhs, newRhs, true
		}

		if lhs.Kind() == rhs.Kind() {
			return lhs, rhs, true
		}
		if lhs.Kind() == gconstant.Float && gconstant.ToFloat(rhs).Kind() != gconstant.Unknown {
			return lhs, gconstant.ToFloat(rhs), true
		}
		if rhs.Kind() == gconstant.Float && gconstant.ToFloat(lhs).Kind() != gconstant.Unknown {
			return gconstant.ToFloat(lhs), rhs, true
		}
		if lhs.Kind() == gconstant.Int && gconstant.ToInt(rhs).Kind() != gconstant.Unknown {
			return lhs, gconstant.ToInt(rhs), true
		}
		if rhs.Kind() == gconstant.Int && gconstant.ToInt(lhs).Kind() != gconstant.Unknown {
			return gconstant.ToInt(lhs), rhs, true
		}
		return nil, nil, false
	}

	if lhst.Main == shaderir.None {
		if (rhst.Main == shaderir.Float || rhst.IsFloatVector() || rhst.IsMatrix()) && gconstant.ToFloat(lhs).Kind() != gconstant.Unknown {
			return gconstant.ToFloat(lhs), rhs, true
		}
		if rhst.IsInteger() && gconstant.ToInt(lhs).Kind() != gconstant.Unknown {
			return gconstant.ToInt(lhs), rhs, true
		}
		if rhst.Main == shaderir.Bool && lhs.Kind() == gconstant.Bool {
			return lhs, rhs, true
		}
		return nil, nil, false
	}

	if rhst.Main == shaderir.None {
		if (lhst.Main == shaderir.Float || lhst.IsFloatVector() || lhst.IsMatrix()) && gconstant.ToFloat(rhs).Kind() != gconstant.Unknown {
			return lhs, gconstant.ToFloat(rhs), true
		}
		if lhst.IsInteger() && gconstant.ToInt(rhs).Kind() != gconstant.Unknown {
			return lhs, gconstant.ToInt(rhs), true
		}
		if lhst.Main == shaderir.Bool && rhs.Kind() == gconstant.Bool {
			return lhs, rhs, true
		}
		return nil, nil, false
	}

	// lhst and rhst might not match, but this has nothing to do with resolving untyped consts.
	return lhs, rhs, true
}

func TypeFromBinaryOp(op shaderir.Op, lhst, rhst shaderir.Type, lhsConst, rhsConst gconstant.Value) (shaderir.Type, bool) {
	switch op {
	case shaderir.Add, shaderir.Sub, shaderir.ComponentWiseMul, shaderir.MatrixMul, shaderir.Div:
		if lhst.Main == shaderir.Bool || rhst.Main == shaderir.Bool {
			return shaderir.Type{}, false
		}
		if lhst.Main == shaderir.Array || rhst.Main == shaderir.Array {
			return shaderir.Type{}, false
		}
		if lhst.IsTexture() || rhst.IsTexture() || lhst.IsSampler() || rhst.IsSampler() {
			return shaderir.Type{}, false
		}
		if (lhsConst != nil && lhsConst.Kind() == gconstant.Bool) || (rhsConst != nil && rhsConst.Kind() == gconstant.Bool) {
			return shaderir.Type{}, false
		}
	}

	// If both are untyped consts, compare the constants and try to truncate them if necessary.
	if lhst.Main == shaderir.None && rhst.Main == shaderir.None {
		// Assume that the constant types are already adjusted.
		if lhsConst.Kind() != rhsConst.Kind() {
			panic("shaderir: const types for a binary op must be adjusted")
		}

		if op == shaderir.AndAnd || op == shaderir.OrOr {
			if lhsConst.Kind() == gconstant.Bool && rhsConst.Kind() == gconstant.Bool {
				return shaderir.Type{Main: shaderir.Bool}, true
			}
			return shaderir.Type{}, false
		}

		// For %, both operands must be integers if both are constants. Truncatable to an integer is not enough.
		if op == shaderir.ModOp {
			if lhsConst.Kind() == gconstant.Int && rhsConst.Kind() == gconstant.Int {
				return shaderir.Type{}, true
			}
			return shaderir.Type{}, false
		}

		if op == shaderir.And || op == shaderir.AndNot || op == shaderir.Or || op == shaderir.Xor {
			if lhsConst.Kind() == gconstant.Int && rhsConst.Kind() == gconstant.Int {
				return shaderir.Type{}, true
			}
			return shaderir.Type{}, false
		}

		if op == shaderir.LeftShift || op == shaderir.RightShift {
			if lhsConst.Kind() == gconstant.Int && rhsConst.Kind() == gconstant.Int {
				return shaderir.Type{}, true
			}
			return shaderir.Type{}, false
		}

		if op == shaderir.EqualOp || op == shaderir.NotEqualOp || op == shaderir.LessThanOp || op == shaderir.LessThanEqualOp || op == shaderir.GreaterThanOp || op == shaderir.GreaterThanEqualOp {
			return shaderir.Type{Main: shaderir.Bool}, true
		}

		if lhst.Main == shaderir.Float || rhst.Main == shaderir.Float {
			return shaderir.Type{Main: shaderir.Float}, true
		}
		if lhst.Main == shaderir.Int || rhst.Main == shaderir.Int {
			return shaderir.Type{Main: shaderir.Int}, true
		}
		if lhst.Main == shaderir.Bool || rhst.Main == shaderir.Bool {
			return shaderir.Type{Main: shaderir.Bool}, true
		}

		// If both operands are untyped, keep untyped.
		return shaderir.Type{}, true
	}

	// Both types must not be untyped.
	if lhst.Main == shaderir.None || rhst.Main == shaderir.None {
		panic("shaderir: cannot resolve untyped values")
	}

	if op == shaderir.AndAnd || op == shaderir.OrOr {
		if lhst.Main == shaderir.Bool && rhst.Main == shaderir.Bool {
			return shaderir.Type{Main: shaderir.Bool}, true
		}
		return shaderir.Type{}, false
	}

	if op == shaderir.VectorEqualOp || op == shaderir.VectorNotEqualOp {
		if (lhst.IsFloatVector() || lhst.IsIntegerVector()) && lhst.Equal(&rhst) {
			return shaderir.Type{Main: shaderir.Bool}, true
		}
		return shaderir.Type{}, false
	}

	if op == shaderir.LessThanOp || op == shaderir.LessThanEqualOp || op == shaderir.GreaterThanOp || op == shaderir.GreaterThanEqualOp {
		if (lhst.Main == shaderir.Int && rhst.Main == shaderir.Int) || (lhst.Main == shaderir.Uint && rhst.Main == shaderir.Uint) || (lhst.Main == shaderir.Float && rhst.Main == shaderir.Float) {
			return shaderir.Type{Main: shaderir.Bool}, true
		}
		return shaderir.Type{}, false
	}

	// Comparing matrices is forbidden (#2187).
	// Comparing arrays is forbidden as well, as most of the shading languages don't have the
	// operation (#3535).
	// Comparing textures is forbidden as well, as a texture is an opaque handle.
	if op == shaderir.EqualOp || op == shaderir.NotEqualOp {
		if lhst.IsMatrix() || rhst.IsMatrix() {
			return shaderir.Type{}, false
		}
		if lhst.Main == shaderir.Array || rhst.Main == shaderir.Array {
			return shaderir.Type{}, false
		}
		if lhst.IsTexture() || rhst.IsTexture() || lhst.IsSampler() || rhst.IsSampler() {
			return shaderir.Type{}, false
		}
		if lhst.Equal(&rhst) {
			return shaderir.Type{Main: shaderir.Bool}, true
		}
		return shaderir.Type{}, false
	}

	if op == shaderir.Div && rhst.IsMatrix() {
		return shaderir.Type{}, false
	}

	// The operands of %, &, &^, |, ^ are integers of one kind: int and ivecN,
	// or uint and uvecN (MyGo's), a vector with a vector of its size or a
	// scalar (on either side, but for %).
	if op == shaderir.ModOp || op == shaderir.And || op == shaderir.AndNot || op == shaderir.Or || op == shaderir.Xor {
		if !lhst.IsInteger() || !rhst.IsInteger() || lhst.Scalar() != rhst.Scalar() {
			return shaderir.Type{}, false
		}
		if lhst.Equal(&rhst) {
			return lhst, true
		}
		if lhst.IsIntegerVector() && !rhst.IsIntegerVector() {
			return lhst, true
		}
		if op != shaderir.ModOp && !lhst.IsIntegerVector() && rhst.IsIntegerVector() {
			return rhst, true
		}
		return shaderir.Type{}, false
	}

	// A shift's count may be of either kind of integer, as in Go: a scalar,
	// or a vector of the shifted vector's size.
	if op == shaderir.LeftShift || op == shaderir.RightShift {
		if !lhst.IsInteger() || !rhst.IsInteger() {
			return shaderir.Type{}, false
		}
		if !rhst.IsIntegerVector() {
			return lhst, true
		}
		if lhst.IsIntegerVector() && lhst.VectorElementCount() == rhst.VectorElementCount() {
			return lhst, true
		}
		return shaderir.Type{}, false
	}

	if op == shaderir.MatrixMul {
		if lhst.IsMatrix() && rhst.IsMatrix() && lhst.MatrixCols() == rhst.MatrixRows() {
			return shaderir.Type{Main: shaderir.MatrixOf(rhst.MatrixCols(), lhst.MatrixRows())}, true
		}
		if lhst.IsMatrix() && rhst.Main == shaderir.Float {
			return lhst, true
		}
		if lhst.IsMatrix() && rhst.IsFloatVector() && lhst.MatrixCols() == rhst.VectorElementCount() {
			return shaderir.Type{Main: shaderir.VectorOf(shaderir.Float, lhst.MatrixRows())}, true
		}
		if lhst.Main == shaderir.Float && rhst.IsMatrix() {
			return rhst, true
		}
		if lhst.IsFloatVector() && rhst.IsMatrix() && lhst.VectorElementCount() == rhst.MatrixRows() {
			return shaderir.Type{Main: shaderir.VectorOf(shaderir.Float, rhst.MatrixCols())}, true
		}
		return shaderir.Type{}, false
	}

	if lhst.Equal(&rhst) {
		if lhst.Main == shaderir.None {
			return rhst, true
		}
		return lhst, true
	}

	if op == shaderir.Div {
		if lhst.IsMatrix() && rhst.Main == shaderir.Float {
			return lhst, true
		}
		// fallback
	}

	if lhst.IsFloatVector() && rhst.Main == shaderir.Float {
		return lhst, true
	}
	if lhst.Main == shaderir.Float && rhst.IsFloatVector() {
		return rhst, true
	}
	if lhst.IsIntVector() && rhst.Main == shaderir.Int {
		return lhst, true
	}
	if lhst.Main == shaderir.Int && rhst.IsIntVector() {
		return rhst, true
	}
	if lhst.IsUintVector() && rhst.Main == shaderir.Uint {
		return lhst, true
	}
	if lhst.Main == shaderir.Uint && rhst.IsUintVector() {
		return rhst, true
	}

	return shaderir.Type{}, false
}
