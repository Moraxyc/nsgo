package colorspace

import "math"

// HCT is a color in Material's HCT: CAM16's hue in degrees from 0 to 360
// and chroma, and CIELAB's L* as its tone from 0 to 100.
type HCT struct{ H, C, T float64 }

// yFromLinrgb weighs linear sRGB into relative luminance, as Luminance
// does.
var yFromLinrgb = [3]float64{0.2126, 0.7152, 0.0722}

// HCT returns c in HCT; c is clamped to the gamut first.
func (c RGB) HCT() HCT {
	c = c.Clamped()
	lr, lg, lb := Linearize(c[0]), Linearize(c[1]), Linearize(c[2])
	_, chroma, hue := cam16([3]float64{lr * 100, lg * 100, lb * 100})
	return HCT{H: hue, C: chroma, T: LstarFromY(LuminanceFromLinear(lr, lg, lb) * 100)}
}

// RGB returns c in sRGB. A color past the gamut becomes the one of its
// hue and tone with the most chroma inside it.
func (c HCT) RGB() RGB {
	if c.C < 0.0001 || c.T < 0.0001 || c.T > 99.9999 {
		v := Delinearize(YFromLstar(c.T) / 100)
		return RGB{v, v, v}.Clamped()
	}
	hue := math.Mod(c.H, 360)
	if hue < 0 {
		hue += 360
	}
	radians := hue * math.Pi / 180
	hSin, hCos := math.Sincos(radians)
	y := YFromLstar(c.T)
	lin, ok := findByJ(radians, hSin, hCos, c.C, y)
	if !ok {
		lin = bisectToLimit(y, [2]float64{hCos, hSin})
	}
	return RGB{Delinearize(lin[0] / 100), Delinearize(lin[1] / 100), Delinearize(lin[2] / 100)}.Clamped()
}

// findByJ finds the linear sRGB, from 0 to 100, of a hue, chroma and
// luminance by Newton's method on CAM16's J, and reports false when the
// color lies past the gamut.
func findByJ(hue, hSin, hCos, chroma, y float64) ([3]float64, bool) {
	vc := defaultViewing
	j := math.Sqrt(y) * 11
	tInner := vc.tInner
	eHue := 0.25 * (math.Cos(hue+2) + 3.8)
	p1 := eHue * (50000.0 / 13) * vc.nc * vc.ncb
	p1_23 := float64(23 * p1)
	for round := range 5 {
		jn := j / 100
		var alpha float64
		if chroma != 0 && j != 0 {
			alpha = chroma / math.Sqrt(jn)
		}
		t := math.Pow(alpha*tInner, 1/0.9)
		p2 := vc.aw * math.Pow(jn, vc.invCZ) / vc.nbb
		gamma := 23 * (p2 + 0.305) * t / (p1_23 + float64(11*t*hCos) + float64(108*t*hSin))
		a, b := gamma*hCos, gamma*hSin
		p2_460 := float64(460 * p2)
		rA := (p2_460 + float64(451*a) + float64(288*b)) / 1403
		gA := (p2_460 - float64(891*a) - float64(261*b)) / 1403
		bA := (p2_460 - float64(220*a) - float64(6300*b)) / 1403
		lin := mul3(linrgbFromScaledDiscount, [3]float64{
			inverseChromaticAdaptation(rA), inverseChromaticAdaptation(gA), inverseChromaticAdaptation(bA),
		})
		if lin[0] < 0 || lin[1] < 0 || lin[2] < 0 {
			return lin, false
		}
		fnj := float64(yFromLinrgb[0]*lin[0]) + float64(yFromLinrgb[1]*lin[1]) + float64(yFromLinrgb[2]*lin[2])
		if fnj <= 0 {
			return lin, false
		}
		if round == 4 || math.Abs(fnj-y) < 0.002 {
			return lin, lin[0] <= 100.01 && lin[1] <= 100.01 && lin[2] <= 100.01
		}
		// fn(j) grows about as j², so 2·fn(j)/j stands in for fn'(j).
		j -= (fnj - y) * j / (2 * fnj)
	}
	return [3]float64{}, false
}

// criticalPlanes are the linear channel values, from 0 to 100, halfway
// between consecutive 8-bit sRGB values.
var criticalPlanes = func() (p [255]float64) {
	for i := range p {
		p[i] = Linearize((float64(i)+0.5)/255) * 100
	}
	return p
}()

// bisectToLimit finds the most chromatic color in the gamut of a hue and
// luminance, in linear sRGB from 0 to 100: it narrows the edge of the
// gamut's slice at y to the segment that crosses the hue, then bisects
// that segment along each channel's critical planes.
func bisectToLimit(y float64, target [2]float64) [3]float64 {
	left, right, leftHue := bisectToSegment(y, target)
	for axis := range 3 {
		if left[axis] == right[axis] {
			continue
		}
		var lPlane, rPlane int
		if left[axis] < right[axis] {
			lPlane, rPlane = planeBelow(trueDelinearized(left[axis])), planeAbove(trueDelinearized(right[axis]))
		} else {
			lPlane, rPlane = planeAbove(trueDelinearized(left[axis])), planeBelow(trueDelinearized(right[axis]))
		}
		for range 8 {
			if abs(rPlane-lPlane) <= 1 {
				break
			}
			mPlane := (lPlane + rPlane) / 2
			mid := setCoordinate(left, criticalPlanes[mPlane], right, axis)
			midHue := hueVec(mid)
			if vecInCyclicOrder(leftHue, target, midHue) {
				right, rPlane = mid, mPlane
			} else {
				left, leftHue, lPlane = mid, midHue, mPlane
			}
		}
	}
	return [3]float64{(left[0] + right[0]) / 2, (left[1] + right[1]) / 2, (left[2] + right[2]) / 2}
}

// bisectToSegment returns the two vertices of the gamut's slice at y
// whose hues enclose target, along with the CAM16 hue vector of left.
func bisectToSegment(y float64, target [2]float64) (left, right [3]float64, leftHue [2]float64) {
	var rightHue [2]float64
	initialized, uncut := false, true
	for n := range 12 {
		mid, ok := nthVertex(y, n)
		if !ok {
			continue
		}
		midHue := hueVec(mid)
		if !initialized {
			left, right, leftHue, rightHue = mid, mid, midHue, midHue
			initialized = true
			continue
		}
		if uncut || vecInCyclicOrder(leftHue, midHue, rightHue) {
			uncut = false
			if vecInCyclicOrder(leftHue, target, midHue) {
				right, rightHue = mid, midHue
			} else {
				left, leftHue = mid, midHue
			}
		}
	}
	return left, right, leftHue
}

// nthVertex returns the nth of the 12 points where the plane of
// luminance y may cross an edge of the linear sRGB cube, and whether it
// does.
func nthVertex(y float64, n int) ([3]float64, bool) {
	kR, kG, kB := yFromLinrgb[0], yFromLinrgb[1], yFromLinrgb[2]
	coordA, coordB := 0.0, 0.0
	if n%4 > 1 {
		coordA = 100
	}
	if n%2 != 0 {
		coordB = 100
	}
	var v [3]float64
	var free float64
	switch {
	case n < 4:
		free = (y - float64(coordA*kG) - float64(coordB*kB)) / kR
		v = [3]float64{free, coordA, coordB}
	case n < 8:
		free = (y - float64(coordB*kR) - float64(coordA*kB)) / kG
		v = [3]float64{coordB, free, coordA}
	default:
		free = (y - float64(coordA*kR) - float64(coordB*kG)) / kB
		v = [3]float64{coordA, coordB, free}
	}
	return v, free >= 0 && free <= 100
}

// hueVec returns the CAM16 (a, b) opponent vector of linear sRGB from 0 to 100,
// whose polar angle is the CAM16 hue.
func hueVec(linrgb [3]float64) [2]float64 {
	sd := mul3(scaledDiscount, linrgb)
	rA, gA, bA := chromaticAdaptation(sd[0]), chromaticAdaptation(sd[1]), chromaticAdaptation(sd[2])
	return [2]float64{(float64(11*rA) - float64(12*gA) + bA) / 11, (rA + gA - float64(2*bA)) / 9}
}

// vecInCyclicOrder reports whether non-zero vectors a, b and c appear in
// counterclockwise order without invoking math.Atan2 or math.Mod.
func vecInCyclicOrder(a, b, c [2]float64) bool {
	by := cross(a[0], b[1], a[1], b[0])
	bLower := by < 0 || (by == 0 && (float64(a[0]*b[0])+float64(a[1]*b[1])) < 0)
	cy := cross(a[0], c[1], a[1], c[0])
	cLower := cy < 0 || (cy == 0 && (float64(a[0]*c[0])+float64(a[1]*c[1])) < 0)
	if bLower != cLower {
		return !bLower
	}
	return cross(b[0], c[1], b[1], c[0]) > 0
}

// setCoordinate returns the point on the segment from source to target
// whose axis channel is coordinate.
func setCoordinate(source [3]float64, coordinate float64, target [3]float64, axis int) [3]float64 {
	t := (coordinate - source[axis]) / (target[axis] - source[axis])
	return [3]float64{
		source[0] + float64((target[0]-source[0])*t),
		source[1] + float64((target[1]-source[1])*t),
		source[2] + float64((target[2]-source[2])*t),
	}
}

// trueDelinearized returns a linear channel from 0 to 100 as an
// unrounded 8-bit sRGB value.
func trueDelinearized(c float64) float64 { return Delinearize(c/100) * 255 }

func planeBelow(x float64) int { return int(math.Floor(x - 0.5)) }
func planeAbove(x float64) int { return int(math.Ceil(x - 0.5)) }

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
