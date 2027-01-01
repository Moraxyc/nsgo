package driver

import (
	"math"
	"testing"
)

func TestGPUSoftwareSRGBLUTBitExact(t *testing.T) {
	ensureSRGBLUT()

	// 1. Exhaustive check of all 256 byte values for srgbByteToLinearLUT and round-trip idempotency.
	for i := range 256 {
		b := byte(i)
		want := srgbToLinear(float32(b) / 255.0)
		got := srgbByteToLinearLUT[b]
		if math.Float32bits(got) != math.Float32bits(want) {
			t.Fatalf("srgbByteToLinearLUT[%d] = %g (%#x), want %g (%#x)", b, got, math.Float32bits(got), want, math.Float32bits(want))
		}
		if rt := linearToSRGBByteFast(got); rt != b {
			t.Fatalf("linearToSRGBByteFast(srgbByteToLinearLUT[%d]) = %d, want %d", b, rt, b)
		}
	}

	// 2. Verify special and boundary float32 values.
	specials := []float32{
		float32(math.NaN()),
		float32(math.Inf(-1)),
		float32(math.Inf(1)),
		-1.0, -0.001, float32(math.Copysign(0, -1)), 0,
		math.SmallestNonzeroFloat32,
		0.0031307, 0.0031308, 0.0031309,
		math.Float32frombits(0x3f7fffff), // largest float32 < 1.0
		1.0, 1.0001, 2.5,
	}
	for _, c := range specials {
		want := floatToByte(linearToSRGB(c))
		got := linearToSRGBByteFast(c)
		if got != want {
			t.Fatalf("linearToSRGBByteFast(%g) = %d, want %d", c, got, want)
		}
	}

	// 3. Verify ±2 ULPs around every single one of the 255 sRGB threshold boundaries.
	for b := range 255 {
		tb := math.Float32bits(linearToSRGBThresh[b])
		for delta := -2; delta <= 2; delta++ {
			if delta < 0 && uint32(-delta) > tb {
				continue
			}
			c := math.Float32frombits(uint32(int64(tb) + int64(delta)))
			want := floatToByte(linearToSRGB(c))
			got := linearToSRGBByteFast(c)
			if got != want {
				t.Fatalf("around threshold %d (delta=%d, c=%g/%#x): got %d, want %d", b, delta, c, math.Float32bits(c), got, want)
			}
		}
	}

	// 4. Dense sweep across [0, 1] including every bucket edge and midpoint.
	for i := range 65536 {
		c := float32(i) / 65535.0
		want := floatToByte(linearToSRGB(c))
		got := linearToSRGBByteFast(c)
		if got != want {
			t.Fatalf("linearToSRGBByteFast(%g) = %d, want %d", c, got, want)
		}
	}
}

func BenchmarkGPUSoftwareSRGBTextureUpload256x256(b *testing.B) {
	const w, h = 256, 256
	dev := NewGPUSoftwareDevice(w, h, GPUViewConfig{ColorFormat: GPUFormatRGBA8UnormSRGB})
	pixels := make([]byte, w*h*4)
	for i := range pixels {
		pixels[i] = byte(i * 37)
	}
	_, err := dev.execOp(GPUResourceOp{
		Kind: GPUOpCreateTexture,
		ID:   1,
		Texture: &GPUTextureDesc{
			Width:  w,
			Height: h,
			Format: GPUFormatRGBA8UnormSRGB,
			Usage:  GPUTextureCopyDst | GPUTextureSampled,
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	upload := GPUResourceOp{
		Kind:       GPUOpWriteTexture,
		TextureDst: GPUTextureCopy{Texture: 1},
		Data:       pixels,
		DataLayout: GPUDataLayout{BytesPerRow: w * 4, RowsPerImage: h},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := dev.execOp(upload); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGPUSoftwareSRGBFlushSwapchain256x256(b *testing.B) {
	const w, h = 256, 256
	dev := NewGPUSoftwareDevice(w, h, GPUViewConfig{ColorFormat: GPUFormatRGBA8UnormSRGB})
	for i := 0; i < len(dev.swapColor); i += 4 {
		v := float32((i/4)%1024) / 1023.0
		dev.swapColor[i+0] = v
		dev.swapColor[i+1] = 1 - v
		dev.swapColor[i+2] = v * 0.5
		dev.swapColor[i+3] = 1
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		dev.flushSwapchain()
	}
}

func BenchmarkGPUSoftwareSRGBConversion(b *testing.B) {
	ensureSRGBLUT()
	var bytes [256]byte
	var floats [256]float32
	for i := range 256 {
		bytes[i] = byte(i)
		floats[i] = float32(i) / 255.0
	}
	b.Run("ByteToLinear/BaselinePow", func(b *testing.B) {
		var sink float32
		b.ReportAllocs()
		for b.Loop() {
			var acc float32
			for _, v := range bytes {
				acc += srgbToLinear(float32(v) / 255.0)
			}
			sink = acc
		}
		_ = sink
	})
	b.Run("ByteToLinear/LUT", func(b *testing.B) {
		var sink float32
		b.ReportAllocs()
		for b.Loop() {
			var acc float32
			for _, v := range bytes {
				acc += srgbByteToLinearLUT[v]
			}
			sink = acc
		}
		_ = sink
	})
	b.Run("LinearToByte/BaselinePow", func(b *testing.B) {
		var sink uint32
		b.ReportAllocs()
		for b.Loop() {
			var acc uint32
			for _, v := range floats {
				acc += uint32(floatToByte(linearToSRGB(v)))
			}
			sink = acc
		}
		_ = sink
	})
	b.Run("LinearToByte/LUT", func(b *testing.B) {
		var sink uint32
		b.ReportAllocs()
		for b.Loop() {
			var acc uint32
			for _, v := range floats {
				acc += uint32(linearToSRGBByteFast(v))
			}
			sink = acc
		}
		_ = sink
	})
}
