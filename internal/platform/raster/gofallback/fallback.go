// Package gofallback decodes raster images with Go codecs when a native reader declines or fails.
package gofallback

import (
	"bytes"
	"context"
	"image"
	"io"
	"os"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/picked"
	"github.com/nsgo-dev/nsgo/internal/platform/raster"
)

// Reader adapts Read to raster.Host's fallback interface so minimal apps
// that never call core.DecodeImage or ProbeImage drop the fallback codecs.
type Reader struct{}

func (Reader) ReadFallback(ctx context.Context, r raster.Request, nativeErr error) (driver.DecodedImage, error) {
	return Read(ctx, r, nativeErr)
}

// Read decodes or probes r with imagedecode and applies JPEG EXIF orientation.
func Read(ctx context.Context, r raster.Request, nativeErr error) (driver.DecodedImage, error) {
	var d driver.DecodedImage
	format := imagedecode.Sniff(r.Header)
	if format == imagedecode.Unknown {
		return d, nativeErr
	}
	var src io.ReadSeeker = bytes.NewReader(r.Data)
	if r.Path != "" {
		// A file's size is checked from its header before it is read whole, so a file too large is refused without reading it into memory.
		file, err := os.Open(r.Path)
		if err != nil {
			return d, err
		}
		defer file.Close()
		if _, err := checkSize(r, file); err != nil {
			return d, err
		}
		if r.Probe {
			src = file
		} else {
			data, err := (imageload.LocalFile{Path: r.Path}).Read(ctx, nil)
			if err != nil {
				return d, err
			}
			r.Data = data
			src = bytes.NewReader(data)
		}
	}
	// Decode from the same bytes we check, even if the file changed since its header was read.
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return d, err
	}
	cfg, err := checkSize(r, src)
	if err != nil {
		return d, err
	}
	d.Width, d.Height = cfg.Width, cfg.Height
	turn := 1
	if format == imagedecode.JPEG {
		turn = picked.JPEGOrientation(src.(io.ReaderAt))
		if turn >= 5 {
			d.Width, d.Height = d.Height, d.Width
		}
	}
	if r.Probe || ctx.Err() != nil {
		return d, ctx.Err()
	}
	img, err := imagedecode.Decode(r.Data, imagedecode.Options{Layout: imagedecode.RGBA, Still: true})
	if err != nil {
		return driver.DecodedImage{}, err
	}
	if len(img.Frames) == 0 {
		return driver.DecodedImage{}, image.ErrFormat
	}
	d.Image = &image.RGBA{Pix: img.Frames[0].Pix, Stride: 4 * img.Width, Rect: image.Rect(0, 0, img.Width, img.Height)}
	if turn > 1 {
		d.Image = picked.Orient(d.Image, turn)
	}
	return d, nil
}

// checkSize reads src's header and refuses an image r's size limits refuse.
func checkSize(r raster.Request, src io.Reader) (image.Config, error) {
	cfg, _, err := image.DecodeConfig(src)
	if err != nil {
		return cfg, err
	}
	return cfg, r.CheckSize(cfg.Width, cfg.Height)
}
