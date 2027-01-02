package screencapture

import (
	"bytes"
	"image"
	"testing"
)

func TestCopyAndScaleBGRAParity(t *testing.T) {
	const srcW, srcH = 23, 17
	srcStride := srcW*4 + 12 // padded stride
	src := make([]byte, srcStride*srcH)
	for y := range srcH {
		for x := range srcW {
			off := y*srcStride + x*4
			src[off+0] = byte(x * 7)
			src[off+1] = byte(y * 11)
			src[off+2] = byte((x + y) * 5)
			src[off+3] = 0xff
		}
	}
	ref := func(crop image.Rectangle, dstW, dstH int) []byte {
		if crop == (image.Rectangle{}) {
			crop = image.Rect(0, 0, srcW, srcH)
		}
		cw, ch := crop.Dx(), crop.Dy()
		dst := make([]byte, dstW*dstH*4)
		for dy := range dstH {
			sy := crop.Min.Y + (dy*ch)/dstH
			sRow := src[sy*srcStride:]
			dRow := dst[dy*dstW*4:]
			for dx := range dstW {
				sx := (crop.Min.X + (dx*cw)/dstW) * 4
				do := dx * 4
				copy(dRow[do:do+4], sRow[sx:sx+4])
			}
		}
		return dst
	}
	for _, tc := range []struct {
		name       string
		crop       image.Rectangle
		dstW, dstH int
	}{
		{"downscale_odd", image.Rectangle{}, 11, 9},
		{"upscale_odd", image.Rectangle{}, 37, 29},
		{"crop_downscale", image.Rect(3, 2, 20, 15), 10, 7},
		{"crop_upscale", image.Rect(2, 3, 12, 11), 25, 19},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, stride, w, h := copyAndScaleBGRA(src, srcStride, srcW, srcH, tc.crop, tc.dstW, tc.dstH)
			if w != tc.dstW || h != tc.dstH || stride != tc.dstW*4 {
				t.Fatalf("dims = %dx%d stride=%d", w, h, stride)
			}
			want := ref(tc.crop, tc.dstW, tc.dstH)
			if !bytes.Equal(got, want) {
				t.Fatalf("pixel mismatch")
			}
		})
	}
}

func BenchmarkRGBAToBGRA1080p(b *testing.B) {
	pix := make([]byte, 1920*1080*4)
	for i := range pix {
		pix[i] = byte(i)
	}
	b.SetBytes(int64(len(pix)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		rgbaToBGRA(pix)
	}
}

func BenchmarkCopyAndScaleBGRA(b *testing.B) {
	const srcW, srcH = 1920, 1080
	srcStride := srcW * 4
	src := make([]byte, srcStride*srcH)
	for i := range src {
		src[i] = byte(i * 13)
	}
	b.Run("Downscale1080pTo720p", func(b *testing.B) {
		b.SetBytes(1280 * 720 * 4)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			dst, _, _, _ := copyAndScaleBGRA(src, srcStride, srcW, srcH, image.Rectangle{}, 1280, 720)
			if len(dst) == 0 {
				b.Fatal("empty dst")
			}
		}
	})
	b.Run("Upscale720pTo1080p", func(b *testing.B) {
		small := src[:1280*720*4]
		b.SetBytes(1920 * 1080 * 4)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			dst, _, _, _ := copyAndScaleBGRA(small, 1280*4, 1280, 720, image.Rectangle{}, 1920, 1080)
			if len(dst) == 0 {
				b.Fatal("empty dst")
			}
		}
	})
}
