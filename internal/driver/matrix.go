package driver

import "math"

// Matrix3D is a 4×4 transform of column vectors, stored column by column
// as CSS's matrix3d() lists it and Core Animation's CATransform3D lays it
// out: a point (x, y, z) maps to (M[0]x + M[4]y + M[8]z + M[12], ...)
// divided by M[3]x + M[7]y + M[11]z + M[15].
type Matrix3D [16]float64

// Identity3D changes nothing.
var Identity3D = Matrix3D{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}

// Mul returns m · n: n applied first, then m.
func (m Matrix3D) Mul(n Matrix3D) Matrix3D {
	return Matrix3D{
		m[0]*n[0] + m[4]*n[1] + m[8]*n[2] + m[12]*n[3],
		m[1]*n[0] + m[5]*n[1] + m[9]*n[2] + m[13]*n[3],
		m[2]*n[0] + m[6]*n[1] + m[10]*n[2] + m[14]*n[3],
		m[3]*n[0] + m[7]*n[1] + m[11]*n[2] + m[15]*n[3],

		m[0]*n[4] + m[4]*n[5] + m[8]*n[6] + m[12]*n[7],
		m[1]*n[4] + m[5]*n[5] + m[9]*n[6] + m[13]*n[7],
		m[2]*n[4] + m[6]*n[5] + m[10]*n[6] + m[14]*n[7],
		m[3]*n[4] + m[7]*n[5] + m[11]*n[6] + m[15]*n[7],

		m[0]*n[8] + m[4]*n[9] + m[8]*n[10] + m[12]*n[11],
		m[1]*n[8] + m[5]*n[9] + m[9]*n[10] + m[13]*n[11],
		m[2]*n[8] + m[6]*n[9] + m[10]*n[10] + m[14]*n[11],
		m[3]*n[8] + m[7]*n[9] + m[11]*n[10] + m[15]*n[11],

		m[0]*n[12] + m[4]*n[13] + m[8]*n[14] + m[12]*n[15],
		m[1]*n[12] + m[5]*n[13] + m[9]*n[14] + m[13]*n[15],
		m[2]*n[12] + m[6]*n[13] + m[10]*n[14] + m[14]*n[15],
		m[3]*n[12] + m[7]*n[13] + m[11]*n[14] + m[15]*n[15],
	}
}

// Translate3D moves by x, y and z.
func Translate3D(x, y, z float64) Matrix3D {
	m := Identity3D
	m[12], m[13], m[14] = x, y, z
	return m
}

// Perspective3D sees the plane z = 0 from d away, as CSS's perspective().
func Perspective3D(d float64) Matrix3D {
	m := Identity3D
	if d > 0 {
		m[11] = -1 / d
	}
	return m
}

// Affine reports whether m is a 2D transform, and its a, b, c, d, e, f as
// SVG's matrix() lists them.
func (m Matrix3D) Affine() (a, b, c, d, e, f float64, ok bool) {
	ok = m[2] == 0 && m[3] == 0 && m[6] == 0 && m[7] == 0 && m[8] == 0 && m[9] == 0 &&
		m[10] == 1 && m[11] == 0 && m[14] == 0 && m[15] == 1
	return m[0], m[1], m[4], m[5], m[12], m[13], ok
}

// Apply maps a point of the plane through m, with perspective.
func (m Matrix3D) Apply(x, y float64) (float64, float64) {
	w := m[3]*x + m[7]*y + m[15]
	if w == 0 {
		w = 1e-9
	}
	return (m[0]*x + m[4]*y + m[12]) / w, (m[1]*x + m[5]*y + m[13]) / w
}

// Invert returns m's inverse, and false when it has none.
func (m Matrix3D) Invert() (Matrix3D, bool) {
	var inv Matrix3D
	inv[0] = m[5]*m[10]*m[15] - m[5]*m[11]*m[14] - m[9]*m[6]*m[15] + m[9]*m[7]*m[14] + m[13]*m[6]*m[11] - m[13]*m[7]*m[10]
	inv[4] = -m[4]*m[10]*m[15] + m[4]*m[11]*m[14] + m[8]*m[6]*m[15] - m[8]*m[7]*m[14] - m[12]*m[6]*m[11] + m[12]*m[7]*m[10]
	inv[8] = m[4]*m[9]*m[15] - m[4]*m[11]*m[13] - m[8]*m[5]*m[15] + m[8]*m[7]*m[13] + m[12]*m[5]*m[11] - m[12]*m[7]*m[9]
	inv[12] = -m[4]*m[9]*m[14] + m[4]*m[10]*m[13] + m[8]*m[5]*m[14] - m[8]*m[6]*m[13] - m[12]*m[5]*m[10] + m[12]*m[6]*m[9]
	inv[1] = -m[1]*m[10]*m[15] + m[1]*m[11]*m[14] + m[9]*m[2]*m[15] - m[9]*m[3]*m[14] - m[13]*m[2]*m[11] + m[13]*m[3]*m[10]
	inv[5] = m[0]*m[10]*m[15] - m[0]*m[11]*m[14] - m[8]*m[2]*m[15] + m[8]*m[3]*m[14] + m[12]*m[2]*m[11] - m[12]*m[3]*m[10]
	inv[9] = -m[0]*m[9]*m[15] + m[0]*m[11]*m[13] + m[8]*m[1]*m[15] - m[8]*m[3]*m[13] - m[12]*m[1]*m[11] + m[12]*m[3]*m[9]
	inv[13] = m[0]*m[9]*m[14] - m[0]*m[10]*m[13] - m[8]*m[1]*m[14] + m[8]*m[2]*m[13] + m[12]*m[1]*m[10] - m[12]*m[2]*m[9]
	inv[2] = m[1]*m[6]*m[15] - m[1]*m[7]*m[14] - m[5]*m[2]*m[15] + m[5]*m[3]*m[14] + m[13]*m[2]*m[7] - m[13]*m[3]*m[6]
	inv[6] = -m[0]*m[6]*m[15] + m[0]*m[7]*m[14] + m[4]*m[2]*m[15] - m[4]*m[3]*m[14] - m[12]*m[2]*m[7] + m[12]*m[3]*m[6]
	inv[10] = m[0]*m[5]*m[15] - m[0]*m[7]*m[13] - m[4]*m[1]*m[15] + m[4]*m[3]*m[13] + m[12]*m[1]*m[7] - m[12]*m[3]*m[5]
	inv[14] = -m[0]*m[5]*m[14] + m[0]*m[6]*m[13] + m[4]*m[1]*m[14] - m[4]*m[2]*m[13] - m[12]*m[1]*m[6] + m[12]*m[2]*m[5]
	inv[3] = -m[1]*m[6]*m[11] + m[1]*m[7]*m[10] + m[5]*m[2]*m[11] - m[5]*m[3]*m[10] - m[9]*m[2]*m[7] + m[9]*m[3]*m[6]
	inv[7] = m[0]*m[6]*m[11] - m[0]*m[7]*m[10] - m[4]*m[2]*m[11] + m[4]*m[3]*m[10] + m[8]*m[2]*m[7] - m[8]*m[3]*m[6]
	inv[11] = -m[0]*m[5]*m[11] + m[0]*m[7]*m[9] + m[4]*m[1]*m[11] - m[4]*m[3]*m[9] - m[8]*m[1]*m[7] + m[8]*m[3]*m[5]
	inv[15] = m[0]*m[5]*m[10] - m[0]*m[6]*m[9] - m[4]*m[1]*m[10] + m[4]*m[2]*m[9] + m[8]*m[1]*m[6] - m[8]*m[2]*m[5]
	det := m[0]*inv[0] + m[1]*inv[4] + m[2]*inv[8] + m[3]*inv[12]
	if det == 0 || math.IsNaN(det) {
		return Matrix3D{}, false
	}
	for i := range inv {
		inv[i] /= det
	}
	return inv, true
}

// mulTranslate2D returns m · Translate3D(tx, ty, 0) without a full 4×4 multiply.
func mulTranslate2D(m Matrix3D, tx, ty float64) Matrix3D {
	m[12] += m[0]*tx + m[4]*ty
	m[13] += m[1]*tx + m[5]*ty
	m[14] += m[2]*tx + m[6]*ty
	m[15] += m[3]*tx + m[7]*ty
	return m
}

// mulScale2D returns m · Scale(sx, sy, 1) without a full 4×4 multiply.
func mulScale2D(m Matrix3D, sx, sy float64) Matrix3D {
	m[0] *= sx
	m[1] *= sx
	m[2] *= sx
	m[3] *= sx
	m[4] *= sy
	m[5] *= sy
	m[6] *= sy
	m[7] *= sy
	return m
}

// Matrix returns t as a matrix acting around origin, a point in the
// view's own coordinates (its top left at 0, 0).
func (t Transform) Matrix(origin Point) Matrix3D {
	ox, oy := float64(origin.X), float64(origin.Y)
	tx, ty := float64(t.TranslateX), float64(t.TranslateY)
	sx, sy := t.Scales()
	// Fast path for flat 2D transforms without perspective, 3D rotation, or Then.
	if t.Perspective <= 0 && t.RotateX == 0 && t.RotateY == 0 && t.Then == (Matrix3D{}) {
		if t.Rotate == 0 && t.RotateZ == 0 && t.SkewX == 0 && t.SkewY == 0 {
			if sx == 1 && sy == 1 {
				return Matrix3D{
					1, 0, 0, 0,
					0, 1, 0, 0,
					0, 0, 1, 0,
					tx, ty, 0, 1,
				}
			}
			fsx, fsy := float64(sx), float64(sy)
			return Matrix3D{
				fsx, 0, 0, 0,
				0, fsy, 0, 0,
				0, 0, 1, 0,
				ox + tx - fsx*ox, oy + ty - fsy*oy, 0, 1,
			}
		}
		a, b, c, d := 1.0, 0.0, 0.0, 1.0
		if t.Rotate != 0 {
			s, cs := math.Sincos(float64(t.Rotate) * math.Pi / 180)
			a, b, c, d = cs, s, -s, cs
		}
		if t.RotateZ != 0 {
			s, cs := math.Sincos(float64(t.RotateZ) * math.Pi / 180)
			a, b, c, d = a*cs+c*s, b*cs+d*s, -a*s+c*cs, -b*s+d*cs
		}
		if t.SkewX != 0 || t.SkewY != 0 {
			ky := math.Tan(float64(t.SkewY) * math.Pi / 180)
			kx := math.Tan(float64(t.SkewX) * math.Pi / 180)
			a, b, c, d = a+c*ky, b+d*ky, a*kx+c, b*kx+d
		}
		if sx != 1 || sy != 1 {
			fsx, fsy := float64(sx), float64(sy)
			a, b, c, d = a*fsx, b*fsx, c*fsy, d*fsy
		}
		return Matrix3D{
			a, b, 0, 0,
			c, d, 0, 0,
			0, 0, 1, 0,
			ox + tx - (a*ox + c*oy), oy + ty - (b*ox + d*oy), 0, 1,
		}
	}

	m := Translate3D(ox, oy, 0)
	if t.Perspective > 0 {
		m = m.Mul(Perspective3D(float64(t.Perspective)))
	}
	if tx != 0 || ty != 0 {
		m = mulTranslate2D(m, tx, ty)
	}
	if t.Rotate != 0 {
		s, c := math.Sincos(float64(t.Rotate) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, s, 0, 0, -s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if t.RotateX != 0 {
		s, c := math.Sincos(float64(t.RotateX) * math.Pi / 180)
		m = m.Mul(Matrix3D{1, 0, 0, 0, 0, c, s, 0, 0, -s, c, 0, 0, 0, 0, 1})
	}
	if t.RotateY != 0 {
		s, c := math.Sincos(float64(t.RotateY) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, 0, -s, 0, 0, 1, 0, 0, s, 0, c, 0, 0, 0, 0, 1})
	}
	if t.RotateZ != 0 {
		s, c := math.Sincos(float64(t.RotateZ) * math.Pi / 180)
		m = m.Mul(Matrix3D{c, s, 0, 0, -s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if t.SkewX != 0 || t.SkewY != 0 {
		m = m.Mul(Matrix3D{1, math.Tan(float64(t.SkewY) * math.Pi / 180), 0, 0,
			math.Tan(float64(t.SkewX) * math.Pi / 180), 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1})
	}
	if sx != 1 || sy != 1 {
		m = mulScale2D(m, float64(sx), float64(sy))
	}
	if t.Then != (Matrix3D{}) {
		m = m.Mul(t.Then)
	}
	if ox != 0 || oy != 0 {
		m = mulTranslate2D(m, -ox, -oy)
	}
	return m
}

// ChildPerspective returns the matrix a parent's perspective of depth d
// puts before the transform of a child whose top left is at offset from
// the parent's, seen from the parent's center of size: CSS's perspective
// with its default origin.
func ChildPerspective(d Points, parent Size, offset Point) Matrix3D {
	if d <= 0 {
		return Identity3D
	}
	cx, cy := float64(parent.Width/2-offset.X), float64(parent.Height/2-offset.Y)
	return Translate3D(cx, cy, 0).Mul(Perspective3D(float64(d))).Mul(Translate3D(-cx, -cy, 0))
}
