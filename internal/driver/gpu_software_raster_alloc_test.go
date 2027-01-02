//go:build !race

package driver

import (
	"bytes"
	"testing"
)

// TestGPUSoftwareRasterPoolSteadyStateAllocs checks that a frame drawn on several workers allocates nothing once its scratch is warm. It is left out with the race detector, under which sync.Pool drops a quarter of what is put back at random, so that softStage.acquire makes new registers.
func TestGPUSoftwareRasterPoolSteadyStateAllocs(t *testing.T) {
	ir := buildRasterPoolProgram()
	uniforms := packF32s(0.9, 0.8, 0.7, 1.0)
	layout := []GPUVertexBufferLayout{{Stride: 32, Attributes: []GPUVertexAttribute{
		{Format: GPUVertexFloat32x4, Offset: 0, Location: 0},
		{Format: GPUVertexFloat32x4, Offset: 16, Location: 1},
	}}}
	emit := func(out []float32, x, y, z float32) []float32 {
		return append(out, x, y, z, 1, x*0.5+0.5, y*0.5+0.5, 0.4, 1)
	}
	serialDev, serialFrame := setupRasterTiledDraws(t, 240, 135, 1, 33, ir, uniforms, 32, layout, emit)
	defer serialDev.Close()
	if _, err := serialDev.Submit(serialFrame); err != nil {
		t.Fatal(err)
	}

	dev, frame := setupRasterTiledDraws(t, 240, 135, 4, 33, ir, uniforms, 32, layout, emit)
	defer dev.Close()
	// Warm up the persistent worker pool, batch slices, and pass scratch buffers.
	for range 2 {
		if _, err := dev.Submit(frame); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(dev.SurfaceImage().Pix, serialDev.SurfaceImage().Pix) {
		t.Fatal("parallel 33-draw tiled render differs from serial render")
	}
	allocs := testing.AllocsPerRun(5, func() {
		if _, err := dev.Submit(frame); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("steady-state 33-draw parallel frame allocated %.1f times, want 0", allocs)
	}
}
