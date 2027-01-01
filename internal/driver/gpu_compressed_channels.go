package driver

import (
	"encoding/binary"
	"fmt"
)

// DecodesToFloats reports whether f is a compressed format whose texels 8-bit RGBA cannot hold: BC6H, with values outside [0, 1], and the one- and two-channel formats, which interpolate to more than 8 bits.
func (f GPUTextureFormat) DecodesToFloats() bool {
	switch f {
	case GPUFormatBC4RUnorm, GPUFormatBC5RGUnorm, GPUFormatEACR11Unorm, GPUFormatEACRG11Unorm:
		return true
	default:
		return f.IsBC6H()
	}
}

// decodeFloatTexels decodes one block of format, which DecodesToFloats, into the linear RGBA floats of its 16 texels in raster order. Channels the format lacks are 0, and alpha is 1.
func decodeFloatTexels(format GPUTextureFormat, block []byte, out *[16][4]float32) {
	if format.IsBC6H() {
		decodeBC6HTexels(format, block, out)
		return
	}
	*out = [16][4]float32{}
	for i := range out {
		out[i][3] = 1
	}
	switch format {
	case GPUFormatBC4RUnorm:
		decodeBC4Channel(block, out, 0)
	case GPUFormatBC5RGUnorm:
		decodeBC4Channel(block[:8], out, 0)
		decodeBC4Channel(block[8:], out, 1)
	case GPUFormatEACR11Unorm:
		decodeEAC11Channel(block, out, 0)
	case GPUFormatEACRG11Unorm:
		decodeEAC11Channel(block[:8], out, 0)
		decodeEAC11Channel(block[8:], out, 1)
	}
}

// decodeBC4Channel decodes an 8-byte unsigned BC4 (RGTC) block into channel ch: two 8-bit endpoints and sixteen 3-bit indices in raster order, least significant first, into a palette of 8 interpolated values, or of 6 with 0 and 1 when the first endpoint is not the larger.
func decodeBC4Channel(block []byte, out *[16][4]float32, ch int) {
	r0, r1 := int(block[0]), int(block[1])
	pal := [8]float32{float32(r0) / 255, float32(r1) / 255, 6: 0, 7: 1}
	n := 5
	if r0 > r1 {
		n = 7
	}
	for i := 1; i < n; i++ {
		pal[i+1] = float32((n-i)*r0+i*r1) / float32(n*255)
	}
	indices := binary.LittleEndian.Uint64(block) >> 16
	for i := range out {
		out[i][ch] = pal[indices>>(3*i)&7]
	}
}

// decodeEAC11Channel decodes an 8-byte unsigned EAC R11 block into channel ch: an 8-bit base, a 4-bit multiplier, a 4-bit modifier table and sixteen 3-bit indices in column order, most significant first.
func decodeEAC11Channel(block []byte, out *[16][4]float32, ch int) {
	bits := binary.BigEndian.Uint64(block)
	base := int(block[0])*8 + 4
	mul := int(block[1]>>4) * 8
	if mul == 0 {
		mul = 1
	}
	table := &eacModifierTable[block[1]&0x0F]
	for i := range out {
		x, y := i%4, i/4
		v := base + int(table[bits>>(45-3*(x*4+y))&7])*mul
		out[i][ch] = float32(min(max(v, 0), 2047)) / 2047
	}
}

// decodeCompressedToFloats validates and decodes the blocks in src, of a 4x4 format that DecodesToFloats, into dst (texW x texH linear RGBA floats) at (originX, originY) covering regionW x regionH.
func decodeCompressedToFloats(format GPUTextureFormat, dst []float32, texW, texH, originX, originY, regionW, regionH uint32, layout GPUDataLayout, src []byte) error {
	if err := ValidateCompressedTextureUpload(format, regionW, regionH, originX, originY, layout, len(src)); err != nil {
		return err
	}
	if originX+regionW > texW || originY+regionH > texH {
		return fmt.Errorf("gpu: compressed texture write (%d,%d)+(%d,%d) exceeds texture size %dx%d", originX, originY, regionW, regionH, texW, texH)
	}
	bpb := format.BytesPerBlock()
	blocksX, blocksY := (regionW+3)/4, (regionH+3)/4
	rowBytes := layout.BytesPerRow
	if rowBytes == 0 {
		rowBytes = blocksX * bpb
	}
	data := src[layout.Offset:]
	var texels [16][4]float32
	for by := range blocksY {
		for bx := range blocksX {
			off := by*rowBytes + bx*bpb
			decodeFloatTexels(format, data[off:off+bpb], &texels)
			for py := range uint32(4) {
				dy := originY + by*4 + py
				if dy >= originY+regionH {
					continue
				}
				for px := range uint32(4) {
					dx := originX + bx*4 + px
					if dx >= originX+regionW {
						continue
					}
					copy(dst[(dy*texW+dx)*4:], texels[py*4+px][:])
				}
			}
		}
	}
	return nil
}
