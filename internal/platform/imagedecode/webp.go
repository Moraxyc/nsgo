//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"time"

	"golang.org/x/image/webp"

	"github.com/nsgo-dev/nsgo/internal/colorspace"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

var errWebP = errors.New("imagedecode: invalid WebP")

// riffChunks reads the chunks in b, stopping at a truncated one.
func riffChunks(b []byte) []imageframes.RIFFChunk {
	chunks := make([]imageframes.RIFFChunk, 0, 8)
	for pos := 0; ; {
		c, next, ok := imageframes.NextRIFFChunk(b, pos)
		if !ok {
			return chunks
		}
		chunks = append(chunks, c)
		pos = next
	}
}

// riff writes chunks as a WebP file.
func riff(chunks ...imageframes.RIFFChunk) []byte {
	return riffInto(nil, chunks...)
}

// riffInto writes chunks as a WebP file into dst (reusing its backing array
// when large enough).
func riffInto(dst []byte, chunks ...imageframes.RIFFChunk) []byte {
	bodyLen := 4
	for _, c := range chunks {
		bodyLen += 8 + len(c.Data) + (len(c.Data) & 1)
	}
	total := 8 + bodyLen
	var out []byte
	if cap(dst) >= total {
		out = dst[:total]
	} else {
		out = make([]byte, total)
	}
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(bodyLen))
	copy(out[8:12], "WEBP")
	pos := 12
	for _, c := range chunks {
		copy(out[pos:pos+4], c.ID)
		binary.LittleEndian.PutUint32(out[pos+4:pos+8], uint32(len(c.Data)))
		pos += 8
		pos += copy(out[pos:], c.Data)
		if len(c.Data)&1 == 1 {
			out[pos] = 0
			pos++
		}
	}
	return out
}

// WebPAnimation holds a WebP animation's canvas and its encoded ANMF chunks
// within the decode limits.
type WebPAnimation struct {
	Width, Height int
	Plays         int
	Frames        [][]byte
}

// WebPFrame holds a validated static WebP picture and its animation placement.
type WebPFrame struct {
	Data           []byte
	Rect           image.Rectangle
	Delay          time.Duration
	Blend, Dispose bool
}

// ParseWebPAnimation reads an animation's canvas and bounded frame list.
// A static WebP returns nil. Frames borrow data.
func ParseWebPAnimation(data []byte, stillOnly bool) (*WebPAnimation, error) {
	if Sniff(data) != WebP {
		return nil, ErrFormat
	}
	end := len(data)
	if size := uint64(binary.LittleEndian.Uint32(data[4:])) + 8; size < uint64(end) {
		end = int(max(size, 12))
	}
	if end < 12 {
		return nil, errWebP
	}
	body := data[12:end]
	first, pos, ok := imageframes.NextRIFFChunk(body, 0)
	if !ok || first.ID != "VP8X" || len(first.Data) < 10 || first.Data[0]&0x02 == 0 {
		return nil, nil
	}
	w, h, _ := imageframes.WebPCanvas(first.Data)
	if err := checkBitmap(w, h); err != nil {
		return nil, err
	}
	if !stillOnly && int64(w)*int64(h) > MaxPixels {
		return nil, fmt.Errorf("%w: a %d×%d animation", ErrTooLarge, w, h)
	}
	animation := &WebPAnimation{Width: w, Height: h}
	limit := MaxFrames
	if stillOnly {
		limit = 1
	}
	for {
		chunk, next, ok := imageframes.NextRIFFChunk(body, pos)
		if !ok {
			break
		}
		pos = next
		switch chunk.ID {
		case "ANIM":
			if !stillOnly && len(chunk.Data) >= 6 {
				animation.Plays = int(binary.LittleEndian.Uint16(chunk.Data[4:]))
			}
		case "ANMF":
			animation.Frames = append(animation.Frames, chunk.Data)
			if stillOnly {
				goto done
			}
			if len(animation.Frames) == limit {
				return animation, nil
			}
		}
	}
done:
	if len(animation.Frames) == 0 {
		return nil, fmt.Errorf("%w: an animation without frames", errWebP)
	}
	return animation, nil
}

// ParseWebPFrame validates an ANMF chunk and returns its picture as a still
// WebP. Data borrows the chunk.
func ParseWebPFrame(chunk []byte) (WebPFrame, error) {
	var r bytes.Reader
	f, _, err := parseWebPFrameInto(chunk, nil, &r)
	return f, err
}

func parseWebPFrameInto(chunk, buf []byte, r *bytes.Reader) (WebPFrame, []byte, error) {
	f, err := imageframes.ParseWebPFrame(chunk)
	if err != nil {
		return WebPFrame{}, buf, errWebP
	}
	w, h := f.Rect.Dx(), f.Rect.Dy()
	if int64(w)*int64(h) > MaxPixels {
		return WebPFrame{}, buf, ErrTooLarge
	}
	var data []byte
	switch {
	case f.VP8L != nil:
		data = riffInto(buf[:0], imageframes.RIFFChunk{ID: "VP8L", Data: f.VP8L})
	case f.VP8 != nil && f.ALPH != nil:
		var header [10]byte
		header[0] = 0x10 // alpha
		header[4], header[5], header[6] = byte(w-1), byte((w-1)>>8), byte((w-1)>>16)
		header[7], header[8], header[9] = byte(h-1), byte((h-1)>>8), byte((h-1)>>16)
		data = riffInto(buf[:0], imageframes.RIFFChunk{ID: "VP8X", Data: header[:]}, imageframes.RIFFChunk{ID: "ALPH", Data: f.ALPH}, imageframes.RIFFChunk{ID: "VP8 ", Data: f.VP8})
	case f.VP8 != nil:
		data = riffInto(buf[:0], imageframes.RIFFChunk{ID: "VP8 ", Data: f.VP8})
	default:
		return WebPFrame{}, buf, fmt.Errorf("%w: a frame without a picture", errWebP)
	}
	r.Reset(data)
	cfg, err := webp.DecodeConfig(r)
	if err != nil {
		return WebPFrame{}, data, err
	}
	if cfg.Width != w || cfg.Height != h {
		return WebPFrame{}, data, fmt.Errorf("%w: a %d×%d frame holds a %d×%d picture", errWebP, w, h, cfg.Width, cfg.Height)
	}
	return WebPFrame{
		Data:    data,
		Rect:    f.Rect,
		Delay:   f.Delay,
		Blend:   !f.Replace,
		Dispose: f.Dispose == imageframes.Clear,
	}, data, nil
}

// DecodeWebP decodes a still WebP, expanding lossy VP8's video-range planes
// for Go's full-range YCbCr conversion.
func DecodeWebP(data []byte) (image.Image, error) {
	m, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	colorspace.ExpandVideoRange(m)
	return m, nil
}

// decodeWebP decodes a still WebP with x/image/webp, or the frames of an
// animated one composited on its canvas (or only frame 0 when stillOnly is set).
// x/image/webp reads still images only, so each frame of an animation becomes
// a still WebP of its own.
func decodeWebP(data []byte, straight, stillOnly bool) (*Image, error) {
	end := len(data)
	if size := uint64(binary.LittleEndian.Uint32(data[4:])) + 8; size < uint64(end) {
		end = int(max(size, 12))
	}
	body := data[12:end]
	first, pos, ok := imageframes.NextRIFFChunk(body, 0)
	if !ok || first.ID != "VP8X" || len(first.Data) < 10 || first.Data[0]&0x02 == 0 {
		if ok && first.ID == "VP8X" && len(first.Data) >= 10 {
			cw, ch, _ := imageframes.WebPCanvas(first.Data)
			if err := checkBitmap(cw, ch); err != nil {
				return nil, err
			}
		}
		var r bytes.Reader
		r.Reset(data)
		cfg, err := webp.DecodeConfig(&r)
		if err != nil {
			return nil, err
		}
		if err := checkBitmap(cfg.Width, cfg.Height); err != nil {
			return nil, err
		}
		r.Reset(data)
		m, err := webp.Decode(&r)
		if err != nil {
			return nil, err
		}
		colorspace.ExpandVideoRange(m)
		return still(m, straight), nil
	}
	cw, ch, _ := imageframes.WebPCanvas(first.Data)
	if stillOnly {
		if err := checkBitmap(cw, ch); err != nil {
			return nil, err
		}
	} else if int64(cw)*int64(ch) > MaxPixels {
		return nil, fmt.Errorf("%w: a %d×%d animation", ErrTooLarge, cw, ch)
	}
	img := &Image{
		Width:  cw,
		Height: ch,
		Size:   driver.Size{Width: driver.Points(cw), Height: driver.Points(ch)},
	}
	var frames [][]byte
	for {
		c, next, ok := imageframes.NextRIFFChunk(body, pos)
		if !ok {
			break
		}
		pos = next
		switch c.ID {
		case "ANIM":
			// The background color is a hint browsers ignore, as this does.
			if !stillOnly && len(c.Data) >= 6 {
				img.Plays = int(binary.LittleEndian.Uint16(c.Data[4:]))
			}
		case "ANMF":
			frames = append(frames, c.Data)
			if stillOnly {
				goto scanned
			}
		}
	}
scanned:
	keep := min(len(frames), MaxFrames)
	if stillOnly {
		keep = min(len(frames), 1)
	}
	outW, outH := AnimationOutputSize(cw, ch, keep)
	img.Width, img.Height = outW, outH
	img.Frames = make([]Frame, 0, keep)
	canvas := imageframes.NewCanvas(cw, ch)
	var frameBuf []byte
	var reader bytes.Reader
	for i, chunk := range frames[:keep] {
		var f WebPFrame
		var err error
		f, frameBuf, err = parseWebPFrameInto(chunk, frameBuf, &reader)
		var m image.Image
		if err == nil {
			reader.Reset(f.Data)
			m, err = webp.Decode(&reader)
			if err == nil {
				colorspace.ExpandVideoRange(m)
			}
		}
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break // a damaged frame ends the animation; what decoded plays
		}
		p := imageframes.Picture{Image: m, At: f.Rect.Min, Replace: !f.Blend}
		if f.Dispose {
			p.Dispose = imageframes.Clear
		}
		canvas.Draw(p, func() {
			img.Frames = append(img.Frames, Frame{Pix: snapshotFrame(canvas.RGBA, outW, outH), Delay: FrameDelay(f.Delay)})
		})
	}
	if len(img.Frames) == 0 {
		return nil, fmt.Errorf("%w: an animation without frames", errWebP)
	}
	if len(img.Frames) == 1 {
		img.Frames[0].Delay = 0
	}
	if straight {
		unpremultiplyFrames(img.Frames)
	}
	return img, nil
}
