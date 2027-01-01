package android

import (
	"image"
	"image/color"
	"testing"
)

// bandColorTolerance ignores small subpixel resampling bleed (up to ~7/255 under
// software GLES compositing while a stretch shader runs) along stationary 1px
// band edges, while still detecting real band shifts (255 per channel).
const bandColorTolerance = 32

func channelDiff(a, b uint32) int {
	diff := func(shift uint) int {
		d := int(a>>shift&0xff) - int(b>>shift&0xff)
		if d < 0 {
			return -d
		}
		return d
	}
	return max(diff(16), diff(8), diff(0))
}

// changed is the share of the pixels of colors a and b in rest that shifted to another color in now.
func changed(rest, now image.Image, a, b uint32) float64 {
	var all, other int
	hex := func(img image.Image, x, y int) uint32 {
		r, g, b, _ := img.At(x, y).RGBA()
		return r>>8<<16 | g>>8<<8 | b>>8
	}
	for y := rest.Bounds().Min.Y; y < rest.Bounds().Max.Y; y += 2 {
		for x := rest.Bounds().Min.X; x < rest.Bounds().Max.X; x += 5 {
			if c := hex(rest, x, y); channelDiff(c, a) <= bandColorTolerance || channelDiff(c, b) <= bandColorTolerance {
				all++
				if channelDiff(hex(now, x, y), c) > bandColorTolerance {
					other++
				}
			}
		}
	}
	return float64(other) / float64(max(all, 1))
}

func TestScrollBandChangedIgnoresResamplingBleedAndDetectsStretch(t *testing.T) {
	const green, yellow = 0x00ff00, 0xffff00
	rgb := func(hex uint32) color.RGBA {
		return color.RGBA{R: uint8(hex >> 16), G: uint8(hex >> 8), B: uint8(hex), A: 0xff}
	}
	makeBands := func(shift int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 50, 200))
		for y := range 200 {
			c := rgb(green)
			if ((y + shift) / 20 % 2) == 1 {
				c = rgb(yellow)
			}
			for x := range 50 {
				img.SetRGBA(x, y, c)
			}
		}
		return img
	}

	rest := makeBands(0)
	bleed := makeBands(0)
	// Simulate 3..7/255 linear-resampling bleed along stationary band edges,
	// as observed on 1080x1920@420dpi under SwiftShader during EdgeEffect stretch.
	for _, y := range []int{18, 38, 58, 78, 98, 118, 138, 158, 178} {
		edge := rgb(0x07ff00)
		if (y/20)%2 == 1 {
			edge = rgb(0xfbff00)
		}
		for x := range 50 {
			bleed.SetRGBA(x, y, edge)
		}
	}
	if got := changed(rest, bleed, green, yellow); got != 0 {
		t.Errorf("subpixel resampling bleed reported %.3f changed, want 0", got)
	}

	// A real stretch shifts bands across each other (255/255 channel change),
	// even when rest itself already carries slight edge bleed.
	stretched := makeBands(6)
	if got := changed(bleed, stretched, green, yellow); got < 0.25 {
		t.Errorf("real band shift reported only %.3f changed, want >= 0.25", got)
	}
}
