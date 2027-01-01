package macos

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestScrollWheelSteps(t *testing.T) {
	cases := []struct {
		name  string
		delta driver.Point
		steps int
		wantX driver.Points
		wantY driver.Points
	}{
		{name: "zero", delta: driver.Point{}, steps: 1},
		{name: "small", delta: driver.Point{X: 10, Y: -5}, steps: 1, wantX: 10, wantY: -5},
		{name: "fractional whole rounds", delta: driver.Point{X: 12.5, Y: -12.5}, steps: 1, wantX: 13, wantY: -13},
		{name: "long vertical", delta: driver.Point{Y: 2400}, steps: 121, wantY: 2400},
		{name: "negative vertical", delta: driver.Point{Y: -300}, steps: 16, wantY: -300},
		{name: "diagonal", delta: driver.Point{X: -123.5, Y: 215.25}, steps: 11, wantX: -124, wantY: 215},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			steps := scrollWheelSteps(tc.delta)
			if len(steps) != tc.steps {
				t.Fatalf("len(scrollWheelSteps(%v)) = %d, want %d", tc.delta, len(steps), tc.steps)
			}
			var sum driver.Point
			for i, step := range steps {
				if step.X != driver.Points(int32(step.X)) || step.Y != driver.Points(int32(step.Y)) {
					t.Fatalf("step %d = %v is not whole points", i, step)
				}
				if math.Abs(float64(step.X)) > 20 || math.Abs(float64(step.Y)) > 20 {
					t.Fatalf("step %d = %v exceeds 20 points", i, step)
				}
				sum.X += step.X
				sum.Y += step.Y
			}
			if sum.X != tc.wantX || sum.Y != tc.wantY {
				t.Fatalf("sum of steps = %v, want {%v %v}", sum, tc.wantX, tc.wantY)
			}
		})
	}
}
