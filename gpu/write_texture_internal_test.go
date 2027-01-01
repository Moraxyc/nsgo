package gpu

import (
	"image"
	"runtime"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// allocatedBytes reports how many bytes fn allocates on the heap.
func allocatedBytes(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func lastWriteTextureOp(t *testing.T, dev *Device) driver.GPUResourceOp {
	t.Helper()
	dev.opMu.Lock()
	defer dev.opMu.Unlock()
	for _, op := range slices.Backward(dev.pendingOps) {
		if op.Kind == driver.GPUOpWriteTexture {
			return op
		}
	}
	t.Fatal("no texture write was queued")
	return driver.GPUResourceOp{}
}

// TestWriteTextureTakesDataOver checks that WriteTexture queues the caller's bytes without copying them, so a frame streamed each display frame costs no copy before the backend's (#4870).
func TestWriteTextureTakesDataOver(t *testing.T) {
	dev := NewSoftwareRenderer(8, 8, FormatUndefined).Device()
	const w, h = 1024, 512
	tex, err := dev.CreateTexture(nil, TextureDesc{Width: w, Height: h, Format: FormatR8Unorm, Usage: TextureSampled | TextureCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, w*h)
	n := allocatedBytes(func() {
		dev.WriteTexture(tex, TextureCopy{Texture: tex}, data, DataLayout{BytesPerRow: w, RowsPerImage: h})
	})
	if n >= uint64(len(data))/2 {
		t.Errorf("WriteTexture of %d bytes allocated %d bytes", len(data), n)
	}
	if op := lastWriteTextureOp(t, dev); len(op.Data) != len(data) || &op.Data[0] != &data[0] {
		t.Error("WriteTexture queued a copy of the caller's bytes")
	}
}

// TestWriteTextureRegionCopiesOnce checks that WriteTextureRegion, which lets the caller reuse its bytes, copies them once rather than repacking and then copying again.
func TestWriteTextureRegionCopiesOnce(t *testing.T) {
	dev := NewSoftwareRenderer(8, 8, FormatUndefined).Device()
	const w, h = 1024, 512
	tex, err := dev.CreateTexture(nil, TextureDesc{Width: w, Height: h, Format: FormatR8Unorm, Usage: TextureSampled | TextureCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, w*h)
	n := allocatedBytes(func() {
		dev.WriteTextureRegion(TextureWrite{Texture: tex}, data, DataLayout{BytesPerRow: w, RowsPerImage: h})
	})
	if n >= uint64(len(data))*3/2 {
		t.Errorf("WriteTextureRegion of %d bytes allocated %d bytes, want one copy", len(data), n)
	}
	op := lastWriteTextureOp(t, dev)
	if &op.Data[0] == &data[0] {
		t.Fatal("WriteTextureRegion queued the caller's bytes")
	}
	data[0] = 9
	if op.Data[0] != 0 {
		t.Error("changing the caller's bytes changed the queued write")
	}
}

// TestWriteTextureRGBABGRACopiesOnce verifies that uploading an image.RGBA into
// a BGRA texture repacks and swaps R/B in a single pass with one allocation.
func TestWriteTextureRGBABGRACopiesOnce(t *testing.T) {
	dev := NewSoftwareRenderer(8, 8, FormatUndefined).Device()
	const w, h = 512, 256
	tex, err := dev.CreateTexture(nil, TextureDesc{Width: w, Height: h, Format: FormatBGRA8Unorm, Usage: TextureSampled | TextureCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3] = 10, 20, 30, 255
	n := allocatedBytes(func() {
		dev.WriteTextureRGBA(tex, 0, 0, img)
	})
	if n >= uint64(len(img.Pix))*3/2 {
		t.Errorf("WriteTextureRGBA(BGRA) of %d bytes allocated %d bytes, want one copy", len(img.Pix), n)
	}
	op := lastWriteTextureOp(t, dev)
	if op.Data[0] != 30 || op.Data[1] != 20 || op.Data[2] != 10 || op.Data[3] != 255 {
		t.Errorf("got first BGRA pixel %v, want [30 20 10 255]", op.Data[:4])
	}
}
