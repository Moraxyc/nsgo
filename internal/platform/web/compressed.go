//go:build js && wasm

package web

import (
	goimage "image"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// resolveCompressed returns the CompressedImage carried by src (either directly
// in src.Compressed or parsed from a KTX2 container in src.Data).
func resolveCompressed(src driver.ImageSource) (*driver.CompressedImage, error) {
	if src.Compressed != nil {
		return src.Compressed, nil
	}
	if driver.IsKTX2(src.Data) {
		return driver.ParseKTX2(src.Data)
	}
	return nil, nil
}

// webglCompressedFormat checks whether the WebGL 2 context gl supports f and
// returns its GL internal format enum.
func webglCompressedFormat(gl js.Value, f driver.CompressedFormat) (uint32, bool) {
	if !f.Valid() || gl.IsNull() || gl.IsUndefined() {
		return 0, false
	}
	switch f {
	case driver.CompressedBC1RGBAUnorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_s3tc").Truthy() {
			return 0x83F1, true
		}
	case driver.CompressedBC1RGBAUnormSRGB:
		if gl.Call("getExtension", "WEBGL_compressed_texture_s3tc_srgb").Truthy() {
			return 0x8C4D, true
		}
	case driver.CompressedBC3RGBAUnorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_s3tc").Truthy() {
			return 0x83F3, true
		}
	case driver.CompressedBC3RGBAUnormSRGB:
		if gl.Call("getExtension", "WEBGL_compressed_texture_s3tc_srgb").Truthy() {
			return 0x8C4F, true
		}
	case driver.CompressedBC4RUnorm:
		if gl.Call("getExtension", "EXT_texture_compression_rgtc").Truthy() {
			return 0x8DBB, true
		}
	case driver.CompressedBC5RGUnorm:
		if gl.Call("getExtension", "EXT_texture_compression_rgtc").Truthy() {
			return 0x8DBD, true
		}
	case driver.CompressedBC7RGBAUnorm:
		if gl.Call("getExtension", "EXT_texture_compression_bptc").Truthy() {
			return 0x8E8C, true
		}
	case driver.CompressedBC7RGBAUnormSRGB:
		if gl.Call("getExtension", "EXT_texture_compression_bptc").Truthy() {
			return 0x8E8D, true
		}
	case driver.CompressedETC2RGB8Unorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9274, true
		}
	case driver.CompressedETC2RGB8UnormSRGB:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9275, true
		}
	case driver.CompressedETC2RGBA8Unorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9278, true
		}
	case driver.CompressedETC2RGBA8UnormSRGB:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9279, true
		}
	case driver.CompressedEACR11Unorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9270, true
		}
	case driver.CompressedEACRG11Unorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_etc").Truthy() {
			return 0x9272, true
		}
	case driver.CompressedASTC4x4Unorm:
		if gl.Call("getExtension", "WEBGL_compressed_texture_astc").Truthy() {
			return 0x93B0, true
		}
	case driver.CompressedASTC4x4UnormSRGB:
		if gl.Call("getExtension", "WEBGL_compressed_texture_astc").Truthy() {
			return 0x93D0, true
		}
	}
	return 0, false
}

// uploadCompressedGL uploads c directly to a WebGL 2 texture using compressedTexImage2D
// when the context supports c.Format, avoiding CPU RGBA decode. When the format is not
// supported by WebGL 2, it decodes level 0 once and uploads RGBA8.
func uploadCompressedGL(gl js.Value, c *driver.CompressedImage) (glTexture, int64, bool) {
	if c == nil || !c.Format.Valid() {
		return glTexture{}, 0, false
	}
	w, h, bpr, raw, ok := c.BaseLevel()
	if !ok {
		return glTexture{}, 0, false
	}
	if internalFmt, supported := webglCompressedFormat(gl, c.Format); supported {
		packed, err := driver.PackCompressedBlocks(driver.CompressedGPUFormat(c.Format), w, h, driver.GPUDataLayout{BytesPerRow: bpr}, raw)
		if err == nil && len(packed) > 0 {
			arr := js.Global().Get("Uint8Array").New(len(packed))
			js.CopyBytesToJS(arr, packed)
			tex := gl.Call("createTexture")
			gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tex)
			gl.Call("compressedTexImage2D", gl.Get("TEXTURE_2D"), 0, int(internalFmt), int(w), int(h), 0, arr)
			nearest(gl)
			return glTexture{tex: tex, w: float64(w), h: float64(h)}, int64(len(packed)), true
		}
	}
	rgba, err := driver.DecodeCompressedImageToRGBA(c)
	if err != nil {
		return glTexture{}, 0, false
	}
	n := 4 * int(w) * int(h)
	arr := js.Global().Get("Uint8Array").New(n)
	js.CopyBytesToJS(arr, rgba.Pix[:n])
	tex := gl.Call("createTexture")
	gl.Call("bindTexture", gl.Get("TEXTURE_2D"), tex)
	gl.Call("pixelStorei", gl.Get("UNPACK_PREMULTIPLY_ALPHA_WEBGL"), false)
	gl.Call("texImage2D", gl.Get("TEXTURE_2D"), 0, gl.Get("RGBA"), int(w), int(h), 0, gl.Get("RGBA"), gl.Get("UNSIGNED_BYTE"), arr)
	nearest(gl)
	return glTexture{tex: tex, w: float64(w), h: float64(h)}, int64(n), true
}

// decodeCompressedCanvas decodes c once on the CPU into an HTMLCanvasElement
// backed by premultiplied RGBA pixels.
func decodeCompressedCanvas(doc js.Value, c *driver.CompressedImage) (js.Value, *goimage.RGBA, bool) {
	rgba, err := driver.DecodeCompressedImageToRGBA(c)
	if err != nil {
		return js.Undefined(), nil, false
	}
	el := doc.Call("createElement", "canvas")
	pc := newPixelCanvas(el)
	pc.put(rgba, 0)
	return el, rgba, true
}
