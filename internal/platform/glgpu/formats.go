package glgpu

import "github.com/nsgo-dev/nsgo/internal/driver"

// FormatUsages is what a context does with the extended formats, by its extensions and version. Stencil8 is left out, because no attachment here is stencil alone, and so are 4x attachments of the float and 16-bit formats, which a context may refuse.
func FormatUsages(exts map[string]bool, major, minor int32, es bool) map[driver.GPUTextureFormat]driver.GPUFormatUsage {
	const all = driver.GPUFormatSampled | driver.GPUFormatFilterable | driver.GPUFormatRenderable | driver.GPUFormatBlendable
	float32, rg11b10 := all, all
	if es {
		float32, rg11b10 = driver.GPUFormatSampled, driver.GPUFormatSampled|driver.GPUFormatFilterable
		if exts["GL_OES_texture_float_linear"] {
			float32 |= driver.GPUFormatFilterable
		}
		if major > 3 || major == 3 && minor >= 2 || exts["GL_EXT_color_buffer_float"] {
			rg11b10 = all
			float32 |= driver.GPUFormatRenderable
			if exts["GL_EXT_float_blend"] {
				float32 |= driver.GPUFormatBlendable
			}
		}
	}
	usages := map[driver.GPUTextureFormat]driver.GPUFormatUsage{
		driver.GPUFormatBGRA8UnormSRGB: all | driver.GPUFormatMultisampled,
		driver.GPUFormatRG11B10Float:   rg11b10,
		driver.GPUFormatR32Float:       float32,
		driver.GPUFormatRGBA32Float:    float32,
		// OpenGL ES draws to half floats where it does to RG11B10Float.
		driver.GPUFormatR16Float:  rg11b10,
		driver.GPUFormatRG16Float: rg11b10,
	}
	if !es || exts["GL_EXT_texture_norm16"] {
		usages[driver.GPUFormatR16Unorm] = all
		usages[driver.GPUFormatRG16Unorm] = all
		usages[driver.GPUFormatRGBA16Unorm] = all
	}
	return usages
}

// IndirectFirstInstance reports whether a context's indirect draws read the first instance from their arguments, by its extensions and version. Elsewhere that word has to be 0.
func IndirectFirstInstance(exts map[string]bool, major, minor int32, es bool) bool {
	if es {
		return exts["GL_EXT_base_instance"]
	}
	return major > 4 || major == 4 && minor >= 2 || exts["GL_ARB_base_instance"]
}
