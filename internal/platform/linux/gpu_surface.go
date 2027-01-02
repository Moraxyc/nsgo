package linux

import "github.com/nsgo-dev/nsgo/internal/driver"

// resolveLinuxGPUSurface chooses the swapchain pixel format and color space for cfg on Linux. The color space is sRGB whatever cfg asks for: a Wayland color description covers a whole wl_surface, and a GtkGLArea shares its window's, so any other would recolor the ordinary views around it (#7663).
func resolveLinuxGPUSurface(cfg driver.GPUViewConfig) (driver.GPUTextureFormat, driver.GPUColorSpace) {
	if cfg.ColorFormat == driver.GPUFormatRGBA16Float || cfg.ColorFormat == driver.GPUFormatRGB10A2Unorm {
		return cfg.ColorFormat, driver.GPUColorSpaceSRGB
	}
	return driver.GPUFormatRGBA8Unorm, driver.GPUColorSpaceSRGB
}
