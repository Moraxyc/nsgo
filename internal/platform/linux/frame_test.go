//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestOpeningFrame(t *testing.T) {
	saved := driver.WindowFrame{X: 140, Y: 90, Move: true, Width: 320, Height: 240}
	tests := []struct {
		name        string
		frame       driver.WindowFrame
		constraints driver.WindowConstraints
		want        driver.WindowFrame
	}{
		{"saved", saved, driver.WindowConstraints{}, saved},
		{"clamped to constraints", saved, driver.WindowConstraints{MinWidth: 400, MaxHeight: 200}, driver.WindowFrame{X: 140, Y: 90, Move: true, Width: 400, Height: 200}},
		{"size only without Move", driver.WindowFrame{Width: 320, Height: 240}, driver.WindowConstraints{}, driver.WindowFrame{}},
		{"position without size", driver.WindowFrame{X: 140, Y: 90, Move: true}, driver.WindowConstraints{}, driver.WindowFrame{}},
		{"missing height", driver.WindowFrame{X: 140, Y: 90, Move: true, Width: 320}, driver.WindowConstraints{}, driver.WindowFrame{}},
		{"zero", driver.WindowFrame{}, driver.WindowConstraints{}, driver.WindowFrame{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := openingFrame(tt.frame, tt.constraints); got != tt.want {
				t.Errorf("openingFrame(%+v, %+v) = %+v, want %+v", tt.frame, tt.constraints, got, tt.want)
			}
		})
	}
}
