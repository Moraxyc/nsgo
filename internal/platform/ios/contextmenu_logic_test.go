package ios

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLinkPreviewLayout(t *testing.T) {
	t.Run("empty or degenerate", func(t *testing.T) {
		if _, _, _, _, _, ok := linkPreviewLayout(nil); ok {
			t.Fatal("expected ok=false for nil rects")
		}
		if _, _, _, _, _, ok := linkPreviewLayout([]contextMenuPreviewRect{{X: 10, Y: 20, W: 0, H: 18}, {X: 10, Y: 20, W: 50, H: -1}}); ok {
			t.Fatal("expected ok=false for degenerate rects")
		}
	})

	t.Run("single line at left edge", func(t *testing.T) {
		union, local, clip, cx, cy, ok := linkPreviewLayout([]contextMenuPreviewRect{
			{X: 0, Y: 48, W: 180, H: 20},
		})
		if !ok {
			t.Fatal("expected ok=true")
		}
		wantUnion := contextMenuPreviewRect{X: -6, Y: 45, W: 192, H: 26}
		if union != wantUnion {
			t.Fatalf("union = %+v, want %+v", union, wantUnion)
		}
		wantLocal := []contextMenuPreviewRect{{X: 0, Y: 0, W: 192, H: 26}}
		if !slices.Equal(local, wantLocal) {
			t.Fatalf("local = %+v, want %+v", local, wantLocal)
		}
		wantClip := []contextMenuPreviewRect{{X: 6, Y: 3, W: 180, H: 20}}
		if !slices.Equal(clip, wantClip) {
			t.Fatalf("clip = %+v, want %+v", clip, wantClip)
		}
		if cx != 90 || cy != 58 {
			t.Fatalf("center = (%g, %g), want (90, 58)", cx, cy)
		}
	})

	t.Run("multi-line wrapped link", func(t *testing.T) {
		union, local, clip, cx, cy, ok := linkPreviewLayout([]contextMenuPreviewRect{
			{X: 0, Y: 0, W: 0, H: 20}, // ignored
			{X: 210, Y: 24, W: 90, H: 20},
			{X: 0, Y: 48, W: 300, H: 20},
			{X: 0, Y: 72, W: 140, H: 20},
		})
		if !ok {
			t.Fatal("expected ok=true")
		}
		wantUnion := contextMenuPreviewRect{X: -6, Y: 21, W: 312, H: 74}
		if union != wantUnion {
			t.Fatalf("union = %+v, want %+v", union, wantUnion)
		}
		wantLocal := []contextMenuPreviewRect{
			{X: 210, Y: 0, W: 102, H: 26},
			{X: 0, Y: 24, W: 312, H: 26},
			{X: 0, Y: 48, W: 152, H: 26},
		}
		if !slices.Equal(local, wantLocal) {
			t.Fatalf("local = %+v, want %+v", local, wantLocal)
		}
		wantClip := []contextMenuPreviewRect{
			{X: 216, Y: 3, W: 90, H: 20},
			{X: 6, Y: 27, W: 300, H: 20},
			{X: 6, Y: 51, W: 140, H: 20},
		}
		if !slices.Equal(clip, wantClip) {
			t.Fatalf("clip = %+v, want %+v", clip, wantClip)
		}
		if cx != 150 || cy != 58 {
			t.Fatalf("center = (%g, %g), want (150, 58)", cx, cy)
		}
	})
}

func TestLinkPreviewCornerRadiusFor(t *testing.T) {
	if got := linkPreviewCornerRadiusFor(contextMenuPreviewRect{W: 100, H: 26}); got != linkPreviewCornerRadius {
		t.Fatalf("normal rect radius = %g, want %g", got, linkPreviewCornerRadius)
	}
	if got := linkPreviewCornerRadiusFor(contextMenuPreviewRect{W: 8, H: 26}); got != 4 {
		t.Fatalf("narrow rect radius = %g, want 4", got)
	}
	if got := linkPreviewCornerRadiusFor(contextMenuPreviewRect{W: 20, H: 10}); got != 5 {
		t.Fatalf("short rect radius = %g, want 5", got)
	}
}

func TestLinkPreviewBackground(t *testing.T) {
	t.Run("light ancestor stays exact opaque color", func(t *testing.T) {
		got := linkPreviewBackground([]driver.Color{0, driver.RGB(0xFFFFFF)}, driver.RGB(0x1C1C1E))
		if got != driver.RGB(0xFFFFFF) {
			t.Fatalf("got %#08x, want %#08x", uint32(got), uint32(driver.RGB(0xFFFFFF)))
		}
	})

	t.Run("dark ancestor gently elevates transparent text view", func(t *testing.T) {
		dark := driver.RGB(0x0D0F14)
		got := linkPreviewBackground([]driver.Color{0, dark}, driver.RGB(0xFFFFFF))
		want := dark.Mix(driver.RGB(0xFFFFFF), 0.08) | 0xff
		if got != want {
			t.Fatalf("got %#08x, want %#08x", uint32(got), uint32(want))
		}
		if got&0xff != 0xff {
			t.Fatalf("expected opaque color, got alpha %#02x", uint32(got)&0xff)
		}
	})

	t.Run("text view with own opaque dark background keeps exact color", func(t *testing.T) {
		own := driver.RGB(0x1E293B)
		got := linkPreviewBackground([]driver.Color{own, driver.RGB(0x0D0F14)}, driver.RGB(0xFFFFFF))
		if got != own {
			t.Fatalf("got %#08x, want %#08x", uint32(got), uint32(own))
		}
	})

	t.Run("translucent ancestor composites over first opaque ancestor", func(t *testing.T) {
		tint := driver.RGBA(0xFFFFFF, 0.25)
		page := driver.RGB(0x102030)
		got := linkPreviewBackground([]driver.Color{0, tint, page}, driver.RGB(0xFFFFFF))
		composited := tint.Over(page)
		want := composited.Mix(driver.RGB(0xFFFFFF), 0.08) | 0xff
		if got != want {
			t.Fatalf("got %#08x, want %#08x", uint32(got), uint32(want))
		}
	})

	t.Run("falls back when no ancestor is opaque", func(t *testing.T) {
		got := linkPreviewBackground([]driver.Color{0, 0}, 0)
		if got != driver.RGB(0xFFFFFF) {
			t.Fatalf("zero fallback got %#08x, want white", uint32(got))
		}
		darkFallback := driver.RGB(0x1C1C1E)
		gotDark := linkPreviewBackground([]driver.Color{0}, darkFallback)
		wantDark := darkFallback.Mix(driver.RGB(0xFFFFFF), 0.08) | 0xff
		if gotDark != wantDark {
			t.Fatalf("dark fallback got %#08x, want %#08x", uint32(gotDark), uint32(wantDark))
		}
	})
}
