//go:build !nsgo_noimagedecode

package imagedecode

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// SplitTextureSourceOps extracts GPUOpCreateTextureFromSource ops from frame,
// returning the remaining frame and the extracted source ops.
func SplitTextureSourceOps(frame driver.GPUFrame) (driver.GPUFrame, []driver.GPUResourceOp) {
	var sources []driver.GPUResourceOp
	for _, op := range frame.Ops {
		if op.Kind == driver.GPUOpCreateTextureFromSource {
			sources = append(sources, op)
		}
	}
	if len(sources) == 0 {
		return frame, nil
	}
	rest := make([]driver.GPUResourceOp, 0, len(frame.Ops)-len(sources))
	for _, op := range frame.Ops {
		if op.Kind != driver.GPUOpCreateTextureFromSource {
			rest = append(rest, op)
		}
	}
	frame.Ops = rest
	return frame, sources
}

// RunTextureSource asynchronously loads, decodes, builds mipmaps, and submits upload ops for op, then emits GPUEventTextureSource.
func RunTextureSource(
	ctx context.Context,
	wg *sync.WaitGroup,
	surfaceID uint32,
	viewID driver.NodeID,
	gen uint32,
	op driver.GPUResourceOp,
	maxDim uint32,
	loadBytes func(context.Context, driver.ImageSource) ([]byte, error),
	submit func(driver.GPUFrame),
	emit func(*driver.GPUEvent),
) {
	if op.TextureSource == nil {
		return
	}
	ts := *op.TextureSource
	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}
		emitErr := func(code driver.GPUErrorCode, imgErr, msg string) {
			if ctx.Err() != nil || ts.RequestID == 0 || emit == nil {
				return
			}
			emit(&driver.GPUEvent{
				Kind:       driver.GPUEventTextureSource,
				Generation: gen,
				RequestID:  ts.RequestID,
				TextureID:  op.ID,
				ErrorCode:  code,
				ImageError: imgErr,
				Message:    msg,
			})
		}
		data, err := loadBytes(ctx, ts.Source)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			imgErr := driver.ImageNetwork
			if strings.HasPrefix(ts.Source.URI, "data:") {
				imgErr = driver.ImageDecode
			}
			emitErr(driver.GPUErrorFailed, imgErr, err.Error())
			return
		}
		doneSlot, err := Wait(ctx)
		if err != nil {
			return
		}
		td, errCode, imgErr, err := DecodeGPUTexture(data, ts.Format, ts.AlphaMode, ts.MipLevels, ts.GenerateMipmaps, maxDim)
		doneSlot()
		if err != nil {
			emitErr(errCode, imgErr, err.Error())
			return
		}
		if ctx.Err() != nil {
			return
		}
		ops := BuildGPUTextureUploadOps(op.ID, ts, td)
		submit(driver.GPUFrame{
			SurfaceID:  surfaceID,
			ViewID:     viewID,
			Generation: gen,
			Ops:        ops,
			OnComplete: func() {
				if ctx.Err() != nil || ts.RequestID == 0 || emit == nil {
					return
				}
				emit(&driver.GPUEvent{
					Kind:       driver.GPUEventTextureSource,
					Generation: gen,
					RequestID:  ts.RequestID,
					TextureID:  op.ID,
					Width:      int(td.Width),
					Height:     int(td.Height),
					MipLevels:  td.MipLevels,
				})
			},
		})
	}()
}

// GPUTextureData holds a decoded image and optional 2x2 box-filtered mip chain ready for GPUOpCreateTexture + GPUOpWriteTexture.
type GPUTextureData struct {
	Width     uint32
	Height    uint32
	MipLevels uint32
	Levels    [][]byte
}

// DecodeGPUTexture decodes encoded image bytes into tightly-packed 4-byte pixels
// matching format (RGBA or BGRA byte order) and alpha mode, validates dimensions
// against maxDim, and builds the requested mipmap chain when generateMipmaps is set.
// It returns errCode == driver.GPUErrorInvalidDescriptor for dimension/mip-level
// validation failures and driver.GPUErrorFailed with driver.ImageDecode for decode errors.
func DecodeGPUTexture(data []byte, format driver.GPUTextureFormat, alpha driver.GPUAlphaMode, mipLevels uint32, generateMipmaps bool, maxDim uint32) (GPUTextureData, driver.GPUErrorCode, string, error) {
	layout := RGBA
	if format.IsBGRA() {
		layout = BGRA
	}
	img, err := Decode(data, Options{
		Layout:   layout,
		Straight: alpha == driver.GPUAlphaStraight,
	})
	if err != nil {
		return GPUTextureData{}, driver.GPUErrorFailed, driver.ImageDecode, err
	}
	if img == nil || len(img.Frames) == 0 || img.Width <= 0 || img.Height <= 0 {
		return GPUTextureData{}, driver.GPUErrorFailed, driver.ImageDecode, fmt.Errorf("imagedecode: decoded image has no pixels")
	}
	w, h := uint32(img.Width), uint32(img.Height)
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		return GPUTextureData{}, driver.GPUErrorInvalidDescriptor, "", fmt.Errorf("decoded texture %dx%d exceeds limit %d", w, h, maxDim)
	}
	fullMips := driver.GPUMipLevels(w, h)
	mips := mipLevels
	if generateMipmaps {
		if mips == 0 {
			mips = fullMips
		} else if mips > fullMips {
			return GPUTextureData{}, driver.GPUErrorInvalidDescriptor, "", fmt.Errorf("texture mip levels %d exceed maximum %d for %dx%d", mips, fullMips, w, h)
		}
	} else {
		if mips == 0 {
			mips = 1
		} else if mips > fullMips {
			return GPUTextureData{}, driver.GPUErrorInvalidDescriptor, "", fmt.Errorf("texture mip levels %d exceed maximum %d for %dx%d", mips, fullMips, w, h)
		}
	}

	levels := make([][]byte, 0, mips)
	cur := img.Frames[0].Pix
	levels = append(levels, cur)
	if generateMipmaps && mips > 1 {
		cw, ch := int(w), int(h)
		for lvl := uint32(1); lvl < mips; lvl++ {
			cur, cw, ch = downsample4x2x(cur, cw, ch)
			levels = append(levels, cur)
		}
	}
	return GPUTextureData{
		Width:     w,
		Height:    h,
		MipLevels: mips,
		Levels:    levels,
	}, 0, "", nil
}

// BuildGPUTextureUploadOps constructs the GPUOpCreateTexture and GPUOpWriteTexture ops for decoded texture data.
func BuildGPUTextureUploadOps(id driver.GPUID, ts driver.GPUTextureSourceDesc, td GPUTextureData) []driver.GPUResourceOp {
	texDesc := driver.GPUTextureDesc{
		Label:       ts.Label,
		Dimension:   driver.GPUDim2D,
		Width:       td.Width,
		Height:      td.Height,
		Layers:      1,
		MipLevels:   td.MipLevels,
		SampleCount: 1,
		Format:      ts.Format,
		Usage:       ts.Usage,
	}
	ops := make([]driver.GPUResourceOp, 0, 1+len(td.Levels))
	ops = append(ops, driver.GPUResourceOp{
		Kind:    driver.GPUOpCreateTexture,
		ID:      id,
		Texture: &texDesc,
	})
	for lvl, pix := range td.Levels {
		mw, mh := driver.GPUMipSize(td.Width, td.Height, uint32(lvl))
		ops = append(ops, driver.GPUResourceOp{
			Kind: driver.GPUOpWriteTexture,
			ID:   id,
			Data: pix,
			TextureDst: driver.GPUTextureCopy{
				Texture:  id,
				MipLevel: uint32(lvl),
			},
			DataLayout: driver.GPUDataLayout{
				BytesPerRow:  mw * 4,
				RowsPerImage: mh,
			},
		})
	}
	return ops
}

func downsample4x2x(src []byte, sw, sh int) ([]byte, int, int) {
	dw := max(sw/2, 1)
	dh := max(sh/2, 1)
	dst := make([]byte, dw*dh*4)
	if sw >= 2 && sh >= 2 {
		srcStride := sw * 4
		dstStride := dw * 4
		for dy := range dh {
			row0 := src[dy*2*srcStride : dy*2*srcStride+dw*8]
			row1 := src[(dy*2+1)*srcStride : (dy*2+1)*srcStride+dw*8]
			dstRow := dst[dy*dstStride : dy*dstStride+dstStride]
			for dx := range dw {
				r0 := row0[dx*8 : dx*8+8 : dx*8+8]
				r1 := row1[dx*8 : dx*8+8 : dx*8+8]
				d := dstRow[dx*4 : dx*4+4 : dx*4+4]
				d[0] = byte((uint32(r0[0]) + uint32(r0[4]) + uint32(r1[0]) + uint32(r1[4]) + 2) >> 2)
				d[1] = byte((uint32(r0[1]) + uint32(r0[5]) + uint32(r1[1]) + uint32(r1[5]) + 2) >> 2)
				d[2] = byte((uint32(r0[2]) + uint32(r0[6]) + uint32(r1[2]) + uint32(r1[6]) + 2) >> 2)
				d[3] = byte((uint32(r0[3]) + uint32(r0[7]) + uint32(r1[3]) + uint32(r1[7]) + 2) >> 2)
			}
		}
		return dst, dw, dh
	}
	for dy := range dh {
		sy0 := min(dy*2, sh-1)
		sy1 := min(sy0+1, sh-1)
		for dx := range dw {
			sx0 := min(dx*2, sw-1)
			sx1 := min(sx0+1, sw-1)
			i00 := (sy0*sw + sx0) * 4
			i10 := (sy0*sw + sx1) * 4
			i01 := (sy1*sw + sx0) * 4
			i11 := (sy1*sw + sx1) * 4
			di := (dy*dw + dx) * 4
			for ch := range 4 {
				sum := int(src[i00+ch]) + int(src[i10+ch]) + int(src[i01+ch]) + int(src[i11+ch])
				dst[di+ch] = byte((sum + 2) / 4)
			}
		}
	}
	return dst, dw, dh
}
