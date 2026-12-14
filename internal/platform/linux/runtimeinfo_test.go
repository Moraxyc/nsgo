//go:build linux && !android

package linux

import (
	"slices"
	"testing"
)

func TestFontconfigVersion(t *testing.T) {
	if got := fontconfigVersion(21501); got != "2.15.1" {
		t.Fatalf("fontconfigVersion(21501) = %q, want 2.15.1", got)
	}
}

func TestRuntimeInfoReportsGlycinAndItsFallback(t *testing.T) {
	needGlycin(t)
	got := RuntimeInfo()
	if len(got.Images) != 2 || got.Images[0].Name != "glycin" || got.Images[1].Name != "imagedecode" {
		t.Fatalf("Images = %+v, want glycin then imagedecode", got.Images)
	}
	if !slices.Contains(got.Images[0].MIMETypes, "image/png") || got.Images[0].Off != "" {
		t.Fatalf("glycin = %+v, want it on and reading PNG", got.Images[0])
	}
	if got.Fonts.Fontconfig == "" || got.Fonts.HarfBuzz == "" || got.Fonts.SansSerif == "" {
		t.Fatalf("Fonts = %+v, want fontconfig and HarfBuzz versions and a sans-serif family", got.Fonts)
	}
}

func TestImageDecodersWhenGlycinOff(t *testing.T) {
	// Ensure glycinOnce has run before temporarily overriding its state.
	_ = glycinAvailable()
	savedMimes, savedOff := glycinMimes, glycinOff
	t.Cleanup(func() {
		glycinMimes, glycinOff = savedMimes, savedOff
	})
	glycinMimes = nil
	glycinOff = "NSGO_GLYCIN=0"

	got := imageDecoders()
	if len(got) != 2 || got[0].Name != "glycin" || got[1].Name != "imagedecode" {
		t.Fatalf("imageDecoders() = %+v, want glycin then imagedecode", got)
	}
	if got[0].Off != "NSGO_GLYCIN=0" || len(got[0].MIMETypes) != 0 {
		t.Fatalf("glycin = %+v, want Off=NSGO_GLYCIN=0 and empty MIMETypes", got[0])
	}
	if !slices.Contains(got[1].MIMETypes, "image/png") || got[1].Off != "" {
		t.Fatalf("imagedecode = %+v, want active with image/png", got[1])
	}
}
