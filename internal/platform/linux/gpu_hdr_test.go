package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/glgpu"
)

// A GPU view shares its window's wl_surface, so a color space of its own would recolor the views around it (#7663): every request is sRGB.
func TestResolveLinuxGPUSurface(t *testing.T) {
	for _, cs := range []driver.GPUColorSpace{
		driver.GPUColorSpaceDefault, driver.GPUColorSpaceSRGB, driver.GPUColorSpaceExtendedLinearSRGB,
		driver.GPUColorSpaceHDR10PQ, driver.GPUColorSpaceHDR10HLG, driver.GPUColorSpaceDisplayP3,
	} {
		for asked, want := range map[driver.GPUTextureFormat]driver.GPUTextureFormat{
			driver.GPUFormatUndefined:    driver.GPUFormatRGBA8Unorm,
			driver.GPUFormatBGRA8Unorm:   driver.GPUFormatRGBA8Unorm,
			driver.GPUFormatRGBA16Float:  driver.GPUFormatRGBA16Float,
			driver.GPUFormatRGB10A2Unorm: driver.GPUFormatRGB10A2Unorm,
		} {
			f, got := resolveLinuxGPUSurface(driver.GPUViewConfig{ColorFormat: asked, ColorSpace: cs})
			if f != want || got != driver.GPUColorSpaceSRGB {
				t.Errorf("format %v in %v = (%v, %v), want (%v, sRGB)", asked, cs, f, got, want)
			}
		}
	}
}

func TestGLTextureFormatRGB10A2Unorm(t *testing.T) {
	internalFmt, pixelFmt, pixelType, swizzle, ok := glgpu.TextureFormatInfo(driver.GPUFormatRGB10A2Unorm)
	if !ok || internalFmt != glgpu.GLRGB10A2 || pixelFmt != glgpu.GLRGBA || pixelType != glgpu.GLUnsignedInt2101010 || swizzle {
		t.Fatalf("TextureFormatInfo(RGB10A2Unorm) = (%x, %x, %x, %v, %v)", internalFmt, pixelFmt, pixelType, swizzle, ok)
	}
}
