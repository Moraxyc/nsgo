package ios

import (
	"slices"
	"testing"
)

func TestLinkPreviewLayout(t *testing.T) {
	t.Run("empty or degenerate", func(t *testing.T) {
		if _, _, _, _, ok := linkPreviewLayout(nil); ok {
			t.Fatal("expected ok=false for nil rects")
		}
		if _, _, _, _, ok := linkPreviewLayout([]contextMenuPreviewRect{{X: 10, Y: 20, W: 0, H: 18}, {X: 10, Y: 20, W: 50, H: -1}}); ok {
			t.Fatal("expected ok=false for degenerate rects")
		}
	})

	t.Run("single line at left edge", func(t *testing.T) {
		union, local, cx, cy, ok := linkPreviewLayout([]contextMenuPreviewRect{
			{X: 0, Y: 48, W: 180, H: 20},
		})
		if !ok {
			t.Fatal("expected ok=true")
		}
		wantUnion := contextMenuPreviewRect{X: -2, Y: 47, W: 184, H: 22}
		if union != wantUnion {
			t.Fatalf("union = %+v, want %+v", union, wantUnion)
		}
		wantLocal := []contextMenuPreviewRect{{X: 0, Y: 0, W: 184, H: 22}}
		if !slices.Equal(local, wantLocal) {
			t.Fatalf("local = %+v, want %+v", local, wantLocal)
		}
		if cx != 90 || cy != 58 {
			t.Fatalf("center = (%g, %g), want (90, 58)", cx, cy)
		}
	})

	t.Run("multi-line wrapped link", func(t *testing.T) {
		union, local, cx, cy, ok := linkPreviewLayout([]contextMenuPreviewRect{
			{X: 0, Y: 0, W: 0, H: 20}, // ignored
			{X: 210, Y: 24, W: 90, H: 20},
			{X: 0, Y: 48, W: 300, H: 20},
			{X: 0, Y: 72, W: 140, H: 20},
		})
		if !ok {
			t.Fatal("expected ok=true")
		}
		wantUnion := contextMenuPreviewRect{X: -2, Y: 23, W: 304, H: 70}
		if union != wantUnion {
			t.Fatalf("union = %+v, want %+v", union, wantUnion)
		}
		wantLocal := []contextMenuPreviewRect{
			{X: 210, Y: 0, W: 94, H: 22},
			{X: 0, Y: 24, W: 304, H: 22},
			{X: 0, Y: 48, W: 144, H: 22},
		}
		if !slices.Equal(local, wantLocal) {
			t.Fatalf("local = %+v, want %+v", local, wantLocal)
		}
		if cx != 150 || cy != 58 {
			t.Fatalf("center = (%g, %g), want (150, 58)", cx, cy)
		}
	})
}
