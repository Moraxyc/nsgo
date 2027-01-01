//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/gif"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

// decodeGIF decodes a GIF's frames composited as browsers show them: on a
// transparent canvas, each frame drawn over what the ones before left, then
// disposed of as it asks.
func decodeGIF(data []byte, still bool) (*Image, error) {
	data, err := LimitGIF(data, still)
	if err != nil {
		return nil, err
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := g.Config.Width, g.Config.Height
	if err := checkBitmap(w, h); err != nil {
		return nil, err
	}
	outW, outH := AnimationOutputSize(w, h, len(g.Image))
	canvas := imageframes.NewCanvas(w, h)
	plays := imageframes.GIFPlays(g.LoopCount)
	if still {
		plays = 0
	}
	img := &Image{
		Width:  outW,
		Height: outH,
		Size:   driver.Size{Width: driver.Points(w), Height: driver.Points(h)},
		Plays:  plays,
		Frames: make([]Frame, 0, len(g.Image)),
	}
	for i, m := range g.Image {
		p := imageframes.Picture{Image: m, At: m.Rect.Min}
		if i < len(g.Disposal) {
			switch g.Disposal[i] {
			case gif.DisposalBackground:
				p.Dispose = imageframes.Clear
			case gif.DisposalPrevious:
				p.Dispose = imageframes.Restore
			}
		}
		var delay time.Duration
		if i < len(g.Delay) {
			delay = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		canvas.Draw(p, func() {
			img.Frames = append(img.Frames, Frame{Pix: snapshotFrame(canvas.RGBA, outW, outH), Delay: FrameDelay(delay)})
		})
	}
	if len(img.Frames) == 1 {
		img.Frames[0].Delay = 0
	}
	return img, nil
}

// LimitGIF validates a GIF's screen and frame dimensions before image/gif
// allocates pixel buffers and cuts it after the frames decodeGIF keeps, since
// image/gif decodes all frames at once: 1 when still is set, else MaxFrames or
// fewer when the full-size canvases would exceed MaxAnimationBytes between them;
// decodeGIF downscales what it keeps to fit that budget. It refuses a canvas or
// frame over MaxBitmapPixels, an animation's canvas over MaxPixels, and leaves
// bytes it cannot follow to image/gif to report.
func LimitGIF(data []byte, still bool) ([]byte, error) {
	if len(data) < 13 {
		return data, nil
	}
	w := int(binary.LittleEndian.Uint16(data[6:]))
	h := int(binary.LittleEndian.Uint16(data[8:]))
	if err := checkBitmap(w, h); err != nil {
		return nil, err
	}
	pos := 13
	if data[10]&0x80 != 0 {
		pos += 3 << (data[10]&7 + 1)
	}
	var ends []int // where each complete frame ends
	frames := 0    // image descriptors seen, including a truncated trailing one
	var maxFramePixels int64
scan:
	for pos < len(data) {
		switch data[pos] {
		case 0x21: // an extension: a label and sub-blocks
			pos = imageframes.SkipSubBlocks(data, pos+2)
		case 0x2c: // an image: a descriptor, a color table and sub-blocks
			if pos+10 > len(data) {
				break scan
			}
			fw := int(binary.LittleEndian.Uint16(data[pos+5:]))
			fh := int(binary.LittleEndian.Uint16(data[pos+7:]))
			fp := int64(fw) * int64(fh)
			if fp > MaxBitmapPixels {
				return nil, fmt.Errorf("%w: %d×%d pixels", ErrTooLarge, fw, fh)
			}
			if fp > maxFramePixels {
				maxFramePixels = fp
			}
			frames++
			if pos+11 > len(data) {
				break scan
			}
			packed := data[pos+9]
			pos += 10
			if packed&0x80 != 0 {
				pos += 3 << (packed&7 + 1)
			}
			pos = imageframes.SkipSubBlocks(data, pos+1) // after the LZW code size
			if pos > 0 {
				ends = append(ends, pos)
				if still {
					break scan
				}
			}
		default: // the trailer, or bytes that are no block
			break scan
		}
		if pos < 0 {
			break
		}
	}
	if still && len(ends) >= 1 {
		end := ends[0]
		if end >= len(data) {
			return data, nil
		}
		if data[end] == 0x3b {
			return data[:end+1], nil
		}
		return append(data[:end:end], 0x3b), nil
	}
	pixels := int64(w) * int64(h)
	if !still && frames > 1 && pixels > MaxPixels {
		return nil, fmt.Errorf("%w: a %d×%d animation", ErrTooLarge, w, h)
	}
	keep := min(frames, MaxFrames)
	framePixels := max(pixels, maxFramePixels)
	if framePixels > 0 && int64(keep)*framePixels > MaxAnimationBytes {
		keep = max(1, int(MaxAnimationBytes/framePixels))
	}
	if keep == 0 || keep >= frames || keep > len(ends) {
		return data, nil
	}
	end := ends[keep-1]
	return append(data[:end:end], 0x3b), nil
}
