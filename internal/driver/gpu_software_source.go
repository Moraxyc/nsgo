package driver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/colorspace"
	"github.com/nsgo-dev/nsgo/internal/exif"
)

// GPUSoftTextureSource holds the completion status of a GPUOpCreateTextureFromSource op on GPUSoftwareDevice.
type GPUSoftTextureSource struct {
	RequestID  uint64
	TextureID  GPUID
	Width      uint32
	Height     uint32
	MipLevels  uint32
	ErrorCode  GPUErrorCode
	ImageError string
	Message    string
}

// SetTextureSourceHandler installs the callback that receives texture-source
// loads when the owner drains the pipelined worker.
func (d *GPUSoftwareDevice) SetTextureSourceHandler(fn func([]GPUSoftTextureSource)) {
	d.mu.Lock()
	d.onTextureSources = fn
	d.mu.Unlock()
}

// LastTextureSources returns the most recent synchronous submission's texture-source completions.
func (d *GPUSoftwareDevice) LastTextureSources() []GPUSoftTextureSource {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.lastTextureSources)
}

func (d *GPUSoftwareDevice) execCreateTextureFromSource(op GPUResourceOp) GPUSoftTextureSource {
	if op.TextureSource == nil {
		return GPUSoftTextureSource{
			TextureID: op.ID,
			ErrorCode: GPUErrorInvalidDescriptor,
			Message:   "missing texture source descriptor",
		}
	}
	ts := op.TextureSource
	res := GPUSoftTextureSource{
		RequestID: ts.RequestID,
		TextureID: op.ID,
	}

	var (
		decoded GPUTextureSourceResult
		imgErr  string
		err     error
	)
	if loader, ok := GPUSoftwareImageLoader.(GPUImageLoader); ok && loader != nil {
		decoded, imgErr, err = loader.LoadGPUTextureImage(ts.Source, ts.Format, ts.AlphaMode)
	} else {
		decoded, imgErr, err = softLoadAndDecodeImage(ts.Source, ts.Format, ts.AlphaMode)
	}
	if err != nil {
		res.ErrorCode = GPUErrorFailed
		res.ImageError = imgErr
		res.Message = err.Error()
		return res
	}
	if decoded.Width == 0 || decoded.Height == 0 {
		res.ErrorCode = GPUErrorFailed
		res.ImageError = ImageDecode
		res.Message = "decoded image has empty dimensions"
		return res
	}
	lim := d.limits
	if decoded.Width > lim.MaxTextureDimension2D || decoded.Height > lim.MaxTextureDimension2D {
		res.ErrorCode = GPUErrorInvalidDescriptor
		res.Message = fmt.Sprintf("decoded texture %dx%d exceeds limit %d", decoded.Width, decoded.Height, lim.MaxTextureDimension2D)
		return res
	}
	fullMips := GPUMipLevels(decoded.Width, decoded.Height)
	mips := ts.MipLevels
	if ts.GenerateMipmaps {
		if mips == 0 {
			mips = fullMips
		} else if mips > fullMips {
			res.ErrorCode = GPUErrorInvalidDescriptor
			res.Message = fmt.Sprintf("texture mip levels %d exceed maximum %d for %dx%d", mips, fullMips, decoded.Width, decoded.Height)
			return res
		}
	} else {
		if mips == 0 {
			mips = 1
		} else if mips > fullMips {
			res.ErrorCode = GPUErrorInvalidDescriptor
			res.Message = fmt.Sprintf("texture mip levels %d exceed maximum %d for %dx%d", mips, fullMips, decoded.Width, decoded.Height)
			return res
		}
	}

	texDesc := GPUTextureDesc{
		Label:       ts.Label,
		Dimension:   GPUDim2D,
		Width:       decoded.Width,
		Height:      decoded.Height,
		Layers:      1,
		MipLevels:   mips,
		SampleCount: 1,
		Format:      ts.Format,
		Usage:       ts.Usage,
	}
	if _, err := d.execOp(GPUResourceOp{
		Kind:    GPUOpCreateTexture,
		ID:      op.ID,
		Texture: &texDesc,
	}); err != nil {
		res.ErrorCode = GPUErrorFailed
		res.Message = err.Error()
		return res
	}
	if _, err := d.execOp(GPUResourceOp{
		Kind: GPUOpWriteTexture,
		ID:   op.ID,
		Data: decoded.Pixels,
		TextureDst: GPUTextureCopy{
			Texture: op.ID,
		},
		DataLayout: GPUDataLayout{
			BytesPerRow:  decoded.Width * 4,
			RowsPerImage: decoded.Height,
		},
	}); err != nil {
		delete(d.textures, op.ID)
		res.ErrorCode = GPUErrorFailed
		res.Message = err.Error()
		return res
	}
	if ts.GenerateMipmaps && mips > 1 {
		if _, err := d.execOp(GPUResourceOp{
			Kind: GPUOpGenerateMipmaps,
			ID:   op.ID,
		}); err != nil {
			delete(d.textures, op.ID)
			res.ErrorCode = GPUErrorFailed
			res.Message = err.Error()
			return res
		}
	}

	res.Width = decoded.Width
	res.Height = decoded.Height
	res.MipLevels = mips
	return res
}

func softLoadAndDecodeImage(src ImageSource, format GPUTextureFormat, alpha GPUAlphaMode) (GPUTextureSourceResult, string, error) {
	data, imgErr, err := softLoadSourceBytes(src)
	if err != nil {
		return GPUTextureSourceResult{}, imgErr, err
	}
	m, decodedFormat, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return GPUTextureSourceResult{}, ImageDecode, err
	}
	if decodedFormat == "webp" {
		colorspace.ExpandVideoRange(m)
	}
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return GPUTextureSourceResult{}, ImageDecode, fmt.Errorf("gpu: decoded image has no pixels")
	}
	var pix []byte
	if alpha == GPUAlphaStraight {
		pix = softStraightRGBA(m)
	} else {
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Rect, m, b.Min, draw.Src)
		pix = rgba.Pix
	}
	if turn := exif.Orientation(bytes.NewReader(data)); turn > 1 {
		upright := make([]byte, len(pix))
		exif.OrientPixels(upright, pix, w, h, w*4, turn)
		pix = upright
		w, h = exif.UprightSize(w, h, turn)
	}
	if format.IsBGRA() {
		for i := 0; i+3 < len(pix); i += 4 {
			pix[i], pix[i+2] = pix[i+2], pix[i]
		}
	}
	return GPUTextureSourceResult{
		Width:  uint32(w),
		Height: uint32(h),
		Pixels: pix,
	}, "", nil
}

func softLoadSourceBytes(src ImageSource) ([]byte, string, error) {
	if len(src.Data) > 0 {
		return src.Data, "", nil
	}
	uri := src.URI
	if uri == "" {
		return nil, ImageDecode, fmt.Errorf("gpu: empty image source")
	}
	switch {
	case strings.HasPrefix(uri, "data:"):
		data, err := softDecodeDataURI(uri)
		if err != nil {
			return nil, ImageDecode, err
		}
		return data, "", nil
	case HasSchemePrefix(uri, "asset"):
		path, err := ParseAssetURI(uri)
		if err != nil {
			return nil, ImageNetwork, err
		}
		data, err := ReadAssetFile(context.Background(), softResourceRoot(), path)
		if err != nil {
			return nil, ImageNetwork, err
		}
		return data, "", nil
	case HasSchemePrefix(uri, "http"), HasSchemePrefix(uri, "https"):
		return nil, ImageNetwork, fmt.Errorf("gpu: HTTP image source %q requires a platform image loader", uri)
	default:
		path := uri
		if HasSchemePrefix(uri, "file") {
			u, err := url.Parse(uri)
			if err != nil {
				return nil, ImageNetwork, err
			}
			if path, err = FileURLPath(u, runtime.GOOS == "windows"); err != nil {
				return nil, ImageNetwork, err
			}
		}
		if check := ImageSourceCheck(src); check != nil {
			canonPath, err := ResolveLocalMediaPath(uri, runtime.GOOS == "windows")
			if err != nil {
				return nil, ImageNetwork, err
			}
			if err := check(CanonicalFileURL(canonPath, runtime.GOOS == "windows")); err != nil {
				return nil, ImageNetwork, err
			}
			path = canonPath
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, ImageNetwork, err
		}
		return data, "", nil
	}
}

func softResourceRoot() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(filepath.Dir(exe), "..", "Resources")
	}
	return filepath.Dir(exe)
}

func softDecodeDataURI(uri string) ([]byte, error) {
	rest := strings.TrimPrefix(uri, "data:")
	meta, body, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, fmt.Errorf("gpu: malformed data URI")
	}
	if strings.HasSuffix(meta, ";base64") {
		return base64.StdEncoding.DecodeString(body)
	}
	s, err := url.PathUnescape(body)
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// softStraightRGBA converts m to tightly-packed straight (unpremultiplied) RGBA8 bytes, preserving RGB channels even when alpha is zero for *image.NRGBA and *image.NRGBA64 sources.
func softStraightRGBA(m image.Image) []byte {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]byte, w*h*4)
	switch img := m.(type) {
	case *image.NRGBA:
		row := w * 4
		for y := range h {
			off := img.PixOffset(b.Min.X, b.Min.Y+y)
			copy(out[y*row:(y+1)*row], img.Pix[off:off+row])
		}
		return out
	case *image.NRGBA64:
		for y := range h {
			for x := range w {
				off := img.PixOffset(b.Min.X+x, b.Min.Y+y)
				di := (y*w + x) * 4
				out[di+0] = img.Pix[off+0]
				out[di+1] = img.Pix[off+2]
				out[di+2] = img.Pix[off+4]
				out[di+3] = img.Pix[off+6]
			}
		}
		return out
	default:
		for y := range h {
			for x := range w {
				c := color.NRGBAModel.Convert(m.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				di := (y*w + x) * 4
				out[di+0] = c.R
				out[di+1] = c.G
				out[di+2] = c.B
				out[di+3] = c.A
			}
		}
		return out
	}
}
