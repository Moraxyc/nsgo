package core

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	// ErrImageDecodeUnsupported means the linked backend provides no image decoder.
	ErrImageDecodeUnsupported = driver.ErrImageDecodeUnsupported
	// ErrImageTooLarge means the source exceeds the pixel budget.
	ErrImageTooLarge = driver.ErrImageTooLarge
)

// DecodeImageOptions bounds a raster decode.
type DecodeImageOptions struct {
	// MaxEdge bounds the longer side in pixels. Zero or less keeps the source size.
	MaxEdge int
	// MaxPixels limits source pixels before scaling, to at most 12032 × 9024 on every platform: zero, less or more uses that limit.
	MaxPixels int64
}

// DecodedImage holds the upright first frame in premultiplied sRGB and its
// original pixel dimensions before scaling.
type DecodedImage struct {
	Image         *image.RGBA
	Width, Height int
}

// DecodeImage reads a raster image with the linked backend's native decoder.
// It needs no view and may be called from any goroutine. Apple uses ImageIO,
// Linux uses glycin and Windows uses WIC. Linux and Windows also try Go codecs.
// A failure to decode wraps ImageDecode, and one to read a file ImageNetwork, as image loading's errors do; ErrImageDecodeUnsupported and ErrImageTooLarge still match with errors.Is.
func DecodeImage(ctx context.Context, data []byte, opts DecodeImageOptions) (DecodedImage, error) {
	host, err := imageDecoder(ctx)
	if err != nil {
		return DecodedImage{}, decodeError(err)
	}
	opts = opts.normalized()
	d, err := host.DecodeImage(ctx, data, opts.MaxEdge, opts.MaxPixels)
	return opts.result(d, err)
}

// DecodeImageFile is DecodeImage for a local file, without reading the whole
// file into Go memory when the native decoder can open it directly.
func DecodeImageFile(ctx context.Context, path string, opts DecodeImageOptions) (DecodedImage, error) {
	host, abs, err := imageFileDecoder(ctx, path)
	if err != nil {
		return DecodedImage{}, decodeError(err)
	}
	opts = opts.normalized()
	d, err := host.DecodeImageFile(ctx, abs, opts.MaxEdge, opts.MaxPixels)
	return opts.result(d, err)
}

// ProbeImage reads the original upright dimensions in pixels without requesting
// a frame. Like DecodeImage it needs no view and may run on any goroutine.
func ProbeImage(ctx context.Context, data []byte) (width, height int, err error) {
	host, err := imageDecoder(ctx)
	if err != nil {
		return 0, 0, decodeError(err)
	}
	width, height, err = host.ProbeImage(ctx, data)
	return width, height, decodeError(err)
}

// ProbeImageFile is ProbeImage for a local file.
func ProbeImageFile(ctx context.Context, path string) (width, height int, err error) {
	host, abs, err := imageFileDecoder(ctx, path)
	if err != nil {
		return 0, 0, decodeError(err)
	}
	width, height, err = host.ProbeImageFile(ctx, abs)
	return width, height, decodeError(err)
}

// decodeError classifies a headless decode's failure as ImageError does for image loading: a file that could not be read wraps ImageNetwork, any other failure ImageDecode, keeping the error it wraps. A cancelled context and an error already classified come back as they are.
func decodeError(err error) error {
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded),
		errors.Is(err, ImageDecode), errors.Is(err, ImageNetwork):
		return err
	case errors.As(err, new(*fs.PathError)):
		return fmt.Errorf("%w: %w", ImageNetwork, err)
	}
	return fmt.Errorf("%w: %w", ImageDecode, err)
}

func imageDecoder(ctx context.Context) (driver.ImageByteDecoder, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host, ok := driver.ImageDecodeHost.(driver.ImageByteDecoder)
	if !ok {
		return nil, ErrImageDecodeUnsupported
	}
	return host, nil
}

func imageFileDecoder(ctx context.Context, path string) (driver.ImageByteDecoder, string, error) {
	host, err := imageDecoder(ctx)
	if err != nil {
		return nil, "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, "", &fs.PathError{Op: "image decode", Path: abs, Err: errors.New("not a non-empty regular file")}
	}
	return host, abs, nil
}

func (opts DecodeImageOptions) normalized() DecodeImageOptions {
	opts.MaxEdge = max(opts.MaxEdge, 0)
	if opts.MaxPixels <= 0 || opts.MaxPixels > maxDecodePixels {
		opts.MaxPixels = maxDecodePixels
	}
	return opts
}

// maxDecodePixels is the most source pixels a headless decode takes on any platform, the bitmap limit of the Go decoders that back the native ones (imagedecode.MaxBitmapPixels).
const maxDecodePixels = 12032 * 9024

func (opts DecodeImageOptions) result(d driver.DecodedImage, err error) (DecodedImage, error) {
	if err != nil {
		return DecodedImage{}, decodeError(err)
	}
	if d.Image == nil || d.Image.Rect.Empty() {
		return DecodedImage{}, decodeError(errors.New("image decode: image has no pixels"))
	}
	if d.Width <= 0 || d.Height <= 0 {
		d.Width, d.Height = d.Image.Rect.Dx(), d.Image.Rect.Dy()
	}
	return DecodedImage{Image: fitRGBA(d.Image, opts.MaxEdge), Width: d.Width, Height: d.Height}, nil
}
