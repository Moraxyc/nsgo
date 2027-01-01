package macos

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scrollWheelSteps splits a trackpad scroll of delta into whole-point steps of
// at most 20 points, as Scroll sends them. Each step is the rounded difference
// between the distance due after it and what has been sent, so the steps add
// up to delta rounded to a whole point on both axes.
func scrollWheelSteps(delta driver.Point) []driver.Point {
	n := int(max(math.Abs(float64(delta.X)), math.Abs(float64(delta.Y)))/20) + 1
	steps := make([]driver.Point, n)
	var sent driver.Point
	for i := range steps {
		f := float64(i+1) / float64(n)
		due := driver.Point{
			X: driver.Points(math.Round(float64(delta.X) * f)),
			Y: driver.Points(math.Round(float64(delta.Y) * f)),
		}
		steps[i] = driver.Point{X: due.X - sent.X, Y: due.Y - sent.Y}
		sent = due
	}
	return steps
}
