package driver

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"

	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// CompressedFormat identifies the block-compressed layout of a CompressedImage.
// Its numeric values match GPUTextureFormat for the block-compressed formats.
type CompressedFormat uint8

const (
	CompressedUndefined          CompressedFormat = CompressedFormat(GPUFormatUndefined)
	CompressedBC1RGBAUnorm       CompressedFormat = CompressedFormat(GPUFormatBC1RGBAUnorm)
	CompressedBC1RGBAUnormSRGB   CompressedFormat = CompressedFormat(GPUFormatBC1RGBAUnormSRGB)
	CompressedBC3RGBAUnorm       CompressedFormat = CompressedFormat(GPUFormatBC3RGBAUnorm)
	CompressedBC3RGBAUnormSRGB   CompressedFormat = CompressedFormat(GPUFormatBC3RGBAUnormSRGB)
	CompressedBC4RUnorm          CompressedFormat = CompressedFormat(GPUFormatBC4RUnorm)
	CompressedBC5RGUnorm         CompressedFormat = CompressedFormat(GPUFormatBC5RGUnorm)
	CompressedBC6HRGBUfloat      CompressedFormat = CompressedFormat(GPUFormatBC6HRGBUfloat)
	CompressedBC6HRGBFloat       CompressedFormat = CompressedFormat(GPUFormatBC6HRGBFloat)
	CompressedBC7RGBAUnorm       CompressedFormat = CompressedFormat(GPUFormatBC7RGBAUnorm)
	CompressedBC7RGBAUnormSRGB   CompressedFormat = CompressedFormat(GPUFormatBC7RGBAUnormSRGB)
	CompressedETC2RGB8Unorm      CompressedFormat = CompressedFormat(GPUFormatETC2RGB8Unorm)
	CompressedETC2RGB8UnormSRGB  CompressedFormat = CompressedFormat(GPUFormatETC2RGB8UnormSRGB)
	CompressedETC2RGBA8Unorm     CompressedFormat = CompressedFormat(GPUFormatETC2RGBA8Unorm)
	CompressedETC2RGBA8UnormSRGB CompressedFormat = CompressedFormat(GPUFormatETC2RGBA8UnormSRGB)
	CompressedEACR11Unorm        CompressedFormat = CompressedFormat(GPUFormatEACR11Unorm)
	CompressedEACRG11Unorm       CompressedFormat = CompressedFormat(GPUFormatEACRG11Unorm)
	CompressedASTC4x4Unorm       CompressedFormat = CompressedFormat(GPUFormatASTC4x4Unorm)
	CompressedASTC4x4UnormSRGB   CompressedFormat = CompressedFormat(GPUFormatASTC4x4UnormSRGB)
)

// CompressedGPUFormat converts a CompressedFormat to its internal GPUTextureFormat.
// Kept as a package function rather than a method on CompressedFormat so core's
// alias does not expose internal driver.GPUTextureFormat in the public API.
func CompressedGPUFormat(f CompressedFormat) GPUTextureFormat { return GPUTextureFormat(f) }

// Valid reports whether f is a supported block-compressed texture format.
func (f CompressedFormat) Valid() bool { return GPUTextureFormat(f).IsCompressed() }

// IsSRGB reports whether f stores sRGB-encoded RGB channels.
func (f CompressedFormat) IsSRGB() bool { return GPUTextureFormat(f).IsSRGB() }

// BlockSize returns the compression block dimensions (width, height) in texels.
func (f CompressedFormat) BlockSize() (width, height uint32) {
	if !f.Valid() {
		return 0, 0
	}
	return GPUTextureFormat(f).BlockSize()
}

// BytesPerBlock returns the encoded byte size of one texel block.
func (f CompressedFormat) BytesPerBlock() uint32 {
	if !f.Valid() {
		return 0
	}
	return GPUTextureFormat(f).BytesPerBlock()
}

// ByteSize returns the tightly-packed byte size of a width x height level in format f.
func (f CompressedFormat) ByteSize(width, height uint32) uint64 {
	if !f.Valid() {
		return 0
	}
	return GPUTextureFormat(f).ByteSize(width, height)
}

// String returns the format's canonical name.
func (f CompressedFormat) String() string { return GPUTextureFormat(f).String() }

// CompressedLevel holds one mipmap level of a CompressedImage.
type CompressedLevel struct {
	// Width and Height are the level's dimensions in texels. When zero on level 0, they default to CompressedImage.Width and Height; on subsequent levels they default to max(prev/2, 1).
	Width, Height uint32
	// BytesPerRow is the byte stride between block rows; zero means tightly packed.
	BytesPerRow uint32
	// Data holds the raw block-compressed bytes for this mip level.
	Data []byte
}

// CompressedImage holds a GPU block-compressed 2D texture (BC1/BC3/BC4/BC5/BC6H/BC7, ETC2, EAC, or ASTC 4x4) for ImageSource.Compressed.
// Backends that draw images on the GPU upload it natively when the device supports Format; other backends and devices without Format decode level 0 to premultiplied RGBA once and cache it.
type CompressedImage struct {
	Format        CompressedFormat
	Width, Height uint32
	// Levels holds mip levels starting at level 0 (base). When Levels is empty, Data is used as a single tightly-packed base level.
	Levels []CompressedLevel
	// Data is shorthand for a single tightly-packed base level when Levels is empty.
	Data []byte
	// Premultiplied reports whether RGB channels are already premultiplied by alpha.
	Premultiplied bool
}

// LevelCount returns the number of mip levels c carries (1 when Data is set and Levels is empty, 0 when empty).
func (c *CompressedImage) LevelCount() int {
	if c == nil {
		return 0
	}
	if len(c.Levels) > 0 {
		return len(c.Levels)
	}
	if len(c.Data) > 0 {
		return 1
	}
	return 0
}

// Level returns mip level i with resolved Width and Height.
func (c *CompressedImage) Level(i int) (CompressedLevel, bool) {
	if c == nil || i < 0 {
		return CompressedLevel{}, false
	}
	if len(c.Levels) > 0 {
		if i >= len(c.Levels) {
			return CompressedLevel{}, false
		}
		lv := c.Levels[i]
		if lv.Width == 0 {
			lv.Width = max(c.Width>>uint(i), 1)
		}
		if lv.Height == 0 {
			lv.Height = max(c.Height>>uint(i), 1)
		}
		return lv, len(lv.Data) > 0 && lv.Width > 0 && lv.Height > 0
	}
	if i != 0 || len(c.Data) == 0 || c.Width == 0 || c.Height == 0 {
		return CompressedLevel{}, false
	}
	return CompressedLevel{Width: c.Width, Height: c.Height, Data: c.Data}, true
}

// BaseLevel returns mip level 0's resolved dimensions, block-row stride, and bytes.
func (c *CompressedImage) BaseLevel() (width, height, bytesPerRow uint32, data []byte, ok bool) {
	lv, ok := c.Level(0)
	if !ok {
		return 0, 0, 0, nil, false
	}
	return lv.Width, lv.Height, lv.BytesPerRow, lv.Data, true
}

// ByteSize returns the total compressed byte size carried by c.
func (c *CompressedImage) ByteSize() int64 {
	if c == nil {
		return 0
	}
	if len(c.Levels) > 0 {
		var total int64
		for _, lv := range c.Levels {
			total += int64(len(lv.Data))
		}
		return total
	}
	return int64(len(c.Data))
}

// Same reports whether c and o describe the same compressed image without hashing their bytes.
func (c *CompressedImage) Same(o *CompressedImage) bool {
	if c == o {
		return true
	}
	if c == nil || o == nil {
		return false
	}
	if c.Format != o.Format || c.Width != o.Width || c.Height != o.Height || c.Premultiplied != o.Premultiplied {
		return false
	}
	if len(c.Data) != len(o.Data) || (len(c.Data) > 0 && &c.Data[0] != &o.Data[0]) {
		return false
	}
	if len(c.Levels) != len(o.Levels) {
		return false
	}
	for i := range c.Levels {
		a, b := c.Levels[i], o.Levels[i]
		if a.Width != b.Width || a.Height != b.Height || a.BytesPerRow != b.BytesPerRow ||
			len(a.Data) != len(b.Data) || (len(a.Data) > 0 && &a.Data[0] != &b.Data[0]) {
			return false
		}
	}
	return true
}

// Key returns a content-addressed cache key for c, or "" when c is empty.
func (c *CompressedImage) Key() string {
	if c == nil || !c.Format.Valid() || c.Width == 0 || c.Height == 0 || c.LevelCount() == 0 {
		return ""
	}
	h := sysdigest.New()
	var hdr [14]byte
	hdr[0] = byte(c.Format)
	if c.Premultiplied {
		hdr[1] = 1
	}
	binary.LittleEndian.PutUint32(hdr[2:6], c.Width)
	binary.LittleEndian.PutUint32(hdr[6:10], c.Height)
	binary.LittleEndian.PutUint32(hdr[10:14], uint32(c.LevelCount()))
	_, _ = h.Write(hdr[:])
	for i := range c.LevelCount() {
		lv, _ := c.Level(i)
		var lhdr [12]byte
		binary.LittleEndian.PutUint32(lhdr[0:4], lv.Width)
		binary.LittleEndian.PutUint32(lhdr[4:8], lv.Height)
		binary.LittleEndian.PutUint32(lhdr[8:12], lv.BytesPerRow)
		_, _ = h.Write(lhdr[:])
		_, _ = h.Write(lv.Data)
	}
	return fmt.Sprintf("compressed:%x", h.Sum(nil))
}

const maxCompressedDecodePixels = 1 << 26 // 64 Mi pixels, matching imagedecode.MaxBitmapPixels

// DecodeCompressedImageToRGBA decodes level 0 of c into a premultiplied *image.RGBA.
func DecodeCompressedImageToRGBA(c *CompressedImage) (*image.RGBA, error) {
	if c == nil {
		return nil, errors.New("compressed image: nil")
	}
	if !c.Format.Valid() {
		return nil, fmt.Errorf("compressed image: unsupported format %s", c.Format)
	}
	w, h, bpr, data, ok := c.BaseLevel()
	if !ok {
		return nil, errors.New("compressed image: missing level 0 data")
	}
	if uint64(w)*uint64(h) > maxCompressedDecodePixels {
		return nil, fmt.Errorf("compressed image: %dx%d exceeds maximum %d pixels", w, h, maxCompressedDecodePixels)
	}
	out := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if err := decodeCompressedToRGBA(CompressedGPUFormat(c.Format), out.Pix, w, h, 0, 0, w, h, GPUDataLayout{BytesPerRow: bpr}, data); err != nil {
		return nil, err
	}
	if !c.Premultiplied {
		pix := out.Pix
		for i := 0; i+3 < len(pix); i += 4 {
			a := uint32(pix[i+3])
			if a == 255 {
				continue
			}
			if a == 0 {
				pix[i], pix[i+1], pix[i+2] = 0, 0, 0
				continue
			}
			pix[i] = byte((uint32(pix[i])*a + 127) / 255)
			pix[i+1] = byte((uint32(pix[i+1])*a + 127) / 255)
			pix[i+2] = byte((uint32(pix[i+2])*a + 127) / 255)
		}
	}
	return out, nil
}

// DecodeCompressedImageToFloats decodes level 0 of c, whose format DecodesToFloats, into the linear RGBA floats of its width by height texels in raster order, alpha 1, keeping what DecodeCompressedImageToRGBA clamps or rounds to 8 bits.
func DecodeCompressedImageToFloats(c *CompressedImage) (texels []float32, width, height uint32, err error) {
	if c == nil || !CompressedGPUFormat(c.Format).DecodesToFloats() {
		return nil, 0, 0, errors.New("compressed image: not a format that decodes to floats")
	}
	w, h, bpr, data, ok := c.BaseLevel()
	if !ok {
		return nil, 0, 0, errors.New("compressed image: missing level 0 data")
	}
	if uint64(w)*uint64(h) > maxCompressedDecodePixels {
		return nil, 0, 0, fmt.Errorf("compressed image: %dx%d exceeds maximum %d pixels", w, h, maxCompressedDecodePixels)
	}
	texels = make([]float32, uint64(w)*uint64(h)*4)
	if err := decodeCompressedToFloats(CompressedGPUFormat(c.Format), texels, w, h, 0, 0, w, h, GPUDataLayout{BytesPerRow: bpr}, data); err != nil {
		return nil, 0, 0, err
	}
	return texels, w, h, nil
}

// KTX2 container parsing (Khronos KTX File Format Specification 2.0).

var ktx2Identifier = [12]byte{0xAB, 'K', 'T', 'X', ' ', '2', '0', 0xBB, '\r', '\n', 0x1A, '\n'}

const (
	ktx2HeaderSize = 80
	ktx2LevelEntry = 24

	ktx2SupercompressionNone    = 0
	ktx2SupercompressionBasisLZ = 1
	ktx2SupercompressionZstd    = 2
	ktx2SupercompressionZlib    = 3

	// Vulkan VkFormat constants for supported block-compressed formats.
	vkFormatBC1RGBUnorm   = 131
	vkFormatBC1RGBSRGB    = 132
	vkFormatBC1RGBAUnorm  = 133
	vkFormatBC1RGBASRGB   = 134
	vkFormatBC3Unorm      = 137
	vkFormatBC3SRGB       = 138
	vkFormatBC4Unorm      = 139
	vkFormatBC5Unorm      = 141
	vkFormatBC6HUfloat    = 143
	vkFormatBC6HSfloat    = 144
	vkFormatBC7Unorm      = 145
	vkFormatBC7SRGB       = 146
	vkFormatETC2RGB8Unorm = 147
	vkFormatETC2RGB8SRGB  = 148
	vkFormatETC2RGBAUnorm = 151
	vkFormatETC2RGBASRGB  = 152
	vkFormatEACR11Unorm   = 153
	vkFormatEACRG11Unorm  = 155
	vkFormatASTC4x4Unorm  = 157
	vkFormatASTC4x4SRGB   = 158
)

// IsKTX2 reports whether data starts with the 12-byte KTX 2.0 file identifier.
func IsKTX2(data []byte) bool {
	return len(data) >= len(ktx2Identifier) && bytes.Equal(data[:len(ktx2Identifier)], ktx2Identifier[:])
}

// KTX2Size returns the pixel dimensions from a KTX2 header without decoding or inflating its levels.
func KTX2Size(data []byte) (Size, error) {
	if !IsKTX2(data) || len(data) < ktx2HeaderSize {
		return Size{}, errors.New("ktx2: invalid or truncated header")
	}
	w := binary.LittleEndian.Uint32(data[20:24])
	h := binary.LittleEndian.Uint32(data[24:28])
	if w == 0 || h == 0 {
		return Size{}, fmt.Errorf("ktx2: invalid dimensions %dx%d", w, h)
	}
	return Size{Width: Points(w), Height: Points(h)}, nil
}

func compressedFormatFromVkFormat(vk uint32) (CompressedFormat, bool) {
	switch vk {
	case vkFormatBC1RGBUnorm, vkFormatBC1RGBAUnorm:
		return CompressedBC1RGBAUnorm, true
	case vkFormatBC1RGBSRGB, vkFormatBC1RGBASRGB:
		return CompressedBC1RGBAUnormSRGB, true
	case vkFormatBC3Unorm:
		return CompressedBC3RGBAUnorm, true
	case vkFormatBC3SRGB:
		return CompressedBC3RGBAUnormSRGB, true
	case vkFormatBC4Unorm:
		return CompressedBC4RUnorm, true
	case vkFormatBC5Unorm:
		return CompressedBC5RGUnorm, true
	case vkFormatBC6HUfloat:
		return CompressedBC6HRGBUfloat, true
	case vkFormatBC6HSfloat:
		return CompressedBC6HRGBFloat, true
	case vkFormatBC7Unorm:
		return CompressedBC7RGBAUnorm, true
	case vkFormatBC7SRGB:
		return CompressedBC7RGBAUnormSRGB, true
	case vkFormatETC2RGB8Unorm:
		return CompressedETC2RGB8Unorm, true
	case vkFormatETC2RGB8SRGB:
		return CompressedETC2RGB8UnormSRGB, true
	case vkFormatETC2RGBAUnorm:
		return CompressedETC2RGBA8Unorm, true
	case vkFormatETC2RGBASRGB:
		return CompressedETC2RGBA8UnormSRGB, true
	case vkFormatEACR11Unorm:
		return CompressedEACR11Unorm, true
	case vkFormatEACRG11Unorm:
		return CompressedEACRG11Unorm, true
	case vkFormatASTC4x4Unorm:
		return CompressedASTC4x4Unorm, true
	case vkFormatASTC4x4SRGB:
		return CompressedASTC4x4UnormSRGB, true
	default:
		return CompressedUndefined, false
	}
}

func vkFormatFromCompressedFormat(f CompressedFormat) (uint32, bool) {
	switch f {
	case CompressedBC1RGBAUnorm:
		return vkFormatBC1RGBAUnorm, true
	case CompressedBC1RGBAUnormSRGB:
		return vkFormatBC1RGBASRGB, true
	case CompressedBC3RGBAUnorm:
		return vkFormatBC3Unorm, true
	case CompressedBC3RGBAUnormSRGB:
		return vkFormatBC3SRGB, true
	case CompressedBC4RUnorm:
		return vkFormatBC4Unorm, true
	case CompressedBC5RGUnorm:
		return vkFormatBC5Unorm, true
	case CompressedBC6HRGBUfloat:
		return vkFormatBC6HUfloat, true
	case CompressedBC6HRGBFloat:
		return vkFormatBC6HSfloat, true
	case CompressedBC7RGBAUnorm:
		return vkFormatBC7Unorm, true
	case CompressedBC7RGBAUnormSRGB:
		return vkFormatBC7SRGB, true
	case CompressedETC2RGB8Unorm:
		return vkFormatETC2RGB8Unorm, true
	case CompressedETC2RGB8UnormSRGB:
		return vkFormatETC2RGB8SRGB, true
	case CompressedETC2RGBA8Unorm:
		return vkFormatETC2RGBAUnorm, true
	case CompressedETC2RGBA8UnormSRGB:
		return vkFormatETC2RGBASRGB, true
	case CompressedEACR11Unorm:
		return vkFormatEACR11Unorm, true
	case CompressedEACRG11Unorm:
		return vkFormatEACRG11Unorm, true
	case CompressedASTC4x4Unorm:
		return vkFormatASTC4x4Unorm, true
	case CompressedASTC4x4UnormSRGB:
		return vkFormatASTC4x4SRGB, true
	default:
		return 0, false
	}
}

// ParseKTX2 parses a 2D block-compressed KTX 2.0 container (supercompressionScheme 0 = None, or 3 = ZLIB) into a CompressedImage.
func ParseKTX2(data []byte) (*CompressedImage, error) {
	if !IsKTX2(data) || len(data) < ktx2HeaderSize {
		return nil, errors.New("ktx2: invalid or truncated header")
	}
	vkFmt := binary.LittleEndian.Uint32(data[12:16])
	format, ok := compressedFormatFromVkFormat(vkFmt)
	if !ok {
		return nil, fmt.Errorf("ktx2: unsupported VkFormat %d", vkFmt)
	}
	width := binary.LittleEndian.Uint32(data[20:24])
	height := binary.LittleEndian.Uint32(data[24:28])
	depth := binary.LittleEndian.Uint32(data[28:32])
	layers := binary.LittleEndian.Uint32(data[32:36])
	faces := binary.LittleEndian.Uint32(data[36:40])
	levelCount := binary.LittleEndian.Uint32(data[40:44])
	supercomp := binary.LittleEndian.Uint32(data[44:48])

	if width == 0 || height == 0 {
		return nil, fmt.Errorf("ktx2: invalid dimensions %dx%d", width, height)
	}
	if uint64(width)*uint64(height) > maxCompressedDecodePixels {
		return nil, fmt.Errorf("ktx2: %dx%d exceeds maximum %d pixels", width, height, maxCompressedDecodePixels)
	}
	if depth > 1 || layers > 1 || (faces != 0 && faces != 1) {
		return nil, fmt.Errorf("ktx2: only 2D single-layer textures are supported (depth=%d layers=%d faces=%d)", depth, layers, faces)
	}
	if supercomp != ktx2SupercompressionNone && supercomp != ktx2SupercompressionZlib {
		return nil, fmt.Errorf("ktx2: unsupported supercompression scheme %d", supercomp)
	}
	if levelCount == 0 {
		levelCount = 1
	}
	maxLevels := GPUMipLevels(width, height)
	if levelCount > maxLevels {
		return nil, fmt.Errorf("ktx2: levelCount %d exceeds maximum %d for %dx%d", levelCount, maxLevels, width, height)
	}
	indexEnd := uint64(ktx2HeaderSize) + uint64(levelCount)*ktx2LevelEntry
	if indexEnd > uint64(len(data)) {
		return nil, errors.New("ktx2: truncated level index")
	}

	// Read DFD basic block flags bit 0 (KTX_DF_FLAG_ALPHA_PREMULTIPLIED) when present.
	var premultiplied bool
	dfdOff := uint64(binary.LittleEndian.Uint32(data[48:52]))
	dfdLen := uint64(binary.LittleEndian.Uint32(data[52:56]))
	if dfdOff > 0 && dfdLen >= 28 && dfdOff+dfdLen <= uint64(len(data)) {
		// DFD starts with totalSize (4 bytes), followed by basic descriptor block:
		// vendorId(2)+descriptorType(2)+versionNumber(2)+descriptorBlockSize(2)+colorModel(1)+colorPrimaries(1)+transferFunction(1)+flags(1) -> offset 15 from dfdOff.
		premultiplied = data[dfdOff+15]&1 != 0
	}

	levels := make([]CompressedLevel, levelCount)
	for i := range levelCount {
		entOff := ktx2HeaderSize + int(i)*ktx2LevelEntry
		byteOff := binary.LittleEndian.Uint64(data[entOff : entOff+8])
		byteLen := binary.LittleEndian.Uint64(data[entOff+8 : entOff+16])
		uncompLen := binary.LittleEndian.Uint64(data[entOff+16 : entOff+24])
		if byteOff > uint64(len(data)) || byteLen > uint64(len(data))-byteOff {
			return nil, fmt.Errorf("ktx2: level %d out of bounds", i)
		}
		lw, lh := GPUMipSize(width, height, i)
		need := format.ByteSize(lw, lh)
		raw := data[byteOff : byteOff+byteLen]
		var levelBytes []byte
		switch supercomp {
		case ktx2SupercompressionNone:
			if uint64(len(raw)) < need {
				return nil, fmt.Errorf("ktx2: level %d too small (%d < %d bytes)", i, len(raw), need)
			}
			levelBytes = raw[:need]
		case ktx2SupercompressionZlib:
			limit := max(uncompLen, need)
			if limit > uint64(maxCompressedDecodePixels)*4 {
				return nil, fmt.Errorf("ktx2: level %d uncompressed size %d exceeds limit", i, limit)
			}
			zr, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				return nil, fmt.Errorf("ktx2: level %d zlib open: %w", i, err)
			}
			inflated, err := io.ReadAll(io.LimitReader(zr, int64(limit)+1))
			_ = zr.Close()
			if err != nil {
				return nil, fmt.Errorf("ktx2: level %d zlib decode: %w", i, err)
			}
			if uint64(len(inflated)) < need {
				return nil, fmt.Errorf("ktx2: level %d inflated size %d < %d", i, len(inflated), need)
			}
			levelBytes = inflated[:need]
		}
		levels[i] = CompressedLevel{
			Width:  lw,
			Height: lh,
			Data:   levelBytes,
		}
	}

	img := &CompressedImage{
		Format:        format,
		Width:         width,
		Height:        height,
		Premultiplied: premultiplied,
	}
	if len(levels) == 1 {
		img.Data = levels[0].Data
	} else {
		img.Levels = levels
	}
	return img, nil
}

// EncodeKTX2 serializes c as an uncompressed KTX 2.0 container (supercompressionScheme 0).
func EncodeKTX2(c *CompressedImage) ([]byte, error) {
	if c == nil || !c.Format.Valid() || c.Width == 0 || c.Height == 0 || c.LevelCount() == 0 {
		return nil, errors.New("ktx2: invalid compressed image")
	}
	vkFmt, ok := vkFormatFromCompressedFormat(c.Format)
	if !ok {
		return nil, fmt.Errorf("ktx2: unsupported format %s", c.Format)
	}
	nLevels := c.LevelCount()
	packed := make([][]byte, nLevels)
	for i := range nLevels {
		lv, ok := c.Level(i)
		if !ok {
			return nil, fmt.Errorf("ktx2: invalid level %d", i)
		}
		p, err := PackCompressedBlocks(CompressedGPUFormat(c.Format), lv.Width, lv.Height, GPUDataLayout{BytesPerRow: lv.BytesPerRow}, lv.Data)
		if err != nil {
			return nil, err
		}
		packed[i] = p
	}
	// Minimal 28-byte DFD carrying premultiplied flag.
	const dfdSize = 28
	dfdOff := uint32(ktx2HeaderSize + nLevels*ktx2LevelEntry)
	// Align first level to 16 bytes.
	dataStart := (uint64(dfdOff) + dfdSize + 15) &^ 15
	total := dataStart
	offsets := make([]uint64, nLevels)
	// KTX2 stores mip levels smallest-first in the data section, while the level index is 0..N-1.
	for i := nLevels - 1; i >= 0; i-- {
		total = (total + 15) &^ 15
		offsets[i] = total
		total += uint64(len(packed[i]))
	}
	out := make([]byte, total)
	copy(out[0:12], ktx2Identifier[:])
	binary.LittleEndian.PutUint32(out[12:16], vkFmt)
	binary.LittleEndian.PutUint32(out[16:20], 1) // typeSize = 1 for block-compressed formats
	binary.LittleEndian.PutUint32(out[20:24], c.Width)
	binary.LittleEndian.PutUint32(out[24:28], c.Height)
	binary.LittleEndian.PutUint32(out[36:40], 1) // faceCount = 1
	binary.LittleEndian.PutUint32(out[40:44], uint32(nLevels))
	binary.LittleEndian.PutUint32(out[48:52], dfdOff)
	binary.LittleEndian.PutUint32(out[52:56], dfdSize)
	for i := range nLevels {
		ent := ktx2HeaderSize + i*ktx2LevelEntry
		binary.LittleEndian.PutUint64(out[ent:ent+8], offsets[i])
		binary.LittleEndian.PutUint64(out[ent+8:ent+16], uint64(len(packed[i])))
		binary.LittleEndian.PutUint64(out[ent+16:ent+24], uint64(len(packed[i])))
		copy(out[offsets[i]:], packed[i])
	}
	// Write minimal DFD header.
	binary.LittleEndian.PutUint32(out[dfdOff:dfdOff+4], dfdSize)
	binary.LittleEndian.PutUint16(out[dfdOff+8:dfdOff+10], 2)   // versionNumber = 2
	binary.LittleEndian.PutUint16(out[dfdOff+10:dfdOff+12], 24) // descriptorBlockSize = 24
	if c.Premultiplied {
		out[dfdOff+15] = 1
	}
	return out, nil
}
