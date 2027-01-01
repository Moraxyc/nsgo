//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

var (
	errAPNG = errors.New("imagedecode: invalid APNG")
	pngSig  = []byte("\x89PNG\r\n\x1a\n")
)

func readPNGChunks(data []byte) ([]imageframes.PNGChunk, bool) {
	if !bytes.HasPrefix(data, pngSig) {
		return nil, false
	}
	chunks := make([]imageframes.PNGChunk, 0, 16)
	for pos := len(pngSig); ; {
		c, next, ok := imageframes.NextPNGChunk(data, pos)
		if !ok {
			break
		}
		chunks = append(chunks, c)
		pos = next
		if c.Type == "IEND" {
			break
		}
	}
	return chunks, len(chunks) > 0
}

type apngFrameSpec struct {
	imageframes.FrameControl
	usesIDAT bool
	idats    [][]byte
}

// decodePNG decodes a standard still PNG or an animated PNG (APNG) composited
// onto its canvas (or only frame 0 when still is set).
func decodePNG(data []byte, straight, still bool) (*Image, error) {
	if !bytes.HasPrefix(data, pngSig) {
		return decodeStill(data, PNG, straight)
	}
	var ihdr []byte
	var numFrames, numPlays uint32
	hasACTL := false
	pos := len(pngSig)
	for {
		c, next, ok := imageframes.NextPNGChunk(data, pos)
		if !ok {
			break
		}
		pos = next
		switch c.Type {
		case "IHDR":
			if ihdr == nil && len(c.Data) >= 13 {
				ihdr = c.Data
			}
		case "acTL":
			if len(c.Data) >= 8 {
				numFrames = binary.BigEndian.Uint32(c.Data[0:4])
				numPlays = binary.BigEndian.Uint32(c.Data[4:8])
				hasACTL = true
			}
		case "IDAT", "IEND":
			// acTL must appear before the first IDAT.
			goto parsedHeader
		}
	}
parsedHeader:
	if !hasACTL || numFrames <= 1 || len(ihdr) < 13 {
		return decodeStill(data, PNG, straight)
	}

	cw32 := binary.BigEndian.Uint32(ihdr[0:4])
	ch32 := binary.BigEndian.Uint32(ihdr[4:8])
	if cw32 == 0 || ch32 == 0 {
		return nil, errAPNG
	}
	maxFramePixels := uint64(MaxPixels)
	if still {
		maxFramePixels = MaxBitmapPixels
	}
	if uint64(cw32)*uint64(ch32) > maxFramePixels {
		return nil, ErrTooLarge
	}
	cw, ch := int(cw32), int(ch32)

	var shared []imageframes.PNGChunk
	capFrames := min(int(numFrames), MaxFrames)
	if still {
		capFrames = 1
	}
	frames := make([]apngFrameSpec, 0, capFrames)
	var cur *apngFrameSpec
	seenIDAT := false
	var expectSeq uint32
	pos = len(pngSig)
scan:
	for {
		c, next, ok := imageframes.NextPNGChunk(data, pos)
		if !ok {
			break
		}
		pos = next
		switch c.Type {
		case "PLTE", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP":
			if !seenIDAT {
				shared = append(shared, c)
			}
		case "fcTL":
			if still && len(frames) >= 1 {
				break scan
			}
			control, err := imageframes.ParseFrameControl(c.Data)
			if err != nil {
				return nil, errAPNG
			}
			spec := apngFrameSpec{FrameControl: control}
			if spec.Seq != expectSeq {
				return nil, errAPNG
			}
			expectSeq++
			if uint64(spec.W)*uint64(spec.H) > maxFramePixels {
				return nil, ErrTooLarge
			}
			if !spec.Fits(cw32, ch32) {
				return nil, errAPNG
			}
			if !seenIDAT {
				// Frame 0 uses IDAT and must match the full IHDR canvas at (0, 0).
				if len(frames) > 0 || spec.X != 0 || spec.Y != 0 || spec.W != cw32 || spec.H != ch32 {
					return nil, errAPNG
				}
				spec.usesIDAT = true
			}
			frames = append(frames, spec)
			cur = &frames[len(frames)-1]
		case "IDAT":
			seenIDAT = true
			if cur != nil && cur.usesIDAT {
				cur.idats = append(cur.idats, c.Data)
			}
		case "fdAT":
			if !seenIDAT || cur == nil || cur.usesIDAT || len(c.Data) < 4 {
				return nil, errAPNG
			}
			seq := binary.BigEndian.Uint32(c.Data[0:4])
			if seq != expectSeq {
				return nil, errAPNG
			}
			expectSeq++
			cur.idats = append(cur.idats, c.Data[4:])
		case "IEND":
			break scan
		}
	}
	if len(frames) == 0 {
		return decodeStill(data, PNG, straight)
	}

	keep := min(len(frames), MaxFrames)
	if still {
		keep = min(len(frames), 1)
	}
	outW, outH := AnimationOutputSize(cw, ch, keep)

	plays := imageframes.PlayCount(numPlays)
	if still {
		plays = 0
	}
	img := &Image{
		Width:  outW,
		Height: outH,
		Plays:  plays,
		Size:   driver.Size{Width: driver.Points(cw), Height: driver.Points(ch)},
		Frames: make([]Frame, 0, keep),
	}
	canvas := imageframes.NewCanvas(cw, ch)
	decoder := imageframes.PNGFrames{Header: ihdr, Shared: shared}
	for i, f := range frames[:keep] {
		if len(f.idats) == 0 {
			continue
		}
		m, err := decoder.Decode(f.W, f.H, f.idats)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break
		}
		canvas.Draw(imageframes.Picture{Image: m, At: image.Pt(int(f.X), int(f.Y)), Replace: f.Replace, Dispose: f.Dispose}, func() {
			img.Frames = append(img.Frames, Frame{Pix: snapshotFrame(canvas.RGBA, outW, outH), Delay: FrameDelay(f.Delay)})
		})
	}
	if len(img.Frames) == 0 {
		return nil, fmt.Errorf("%w: an animation without frames", errAPNG)
	}
	if len(img.Frames) == 1 {
		img.Frames[0].Delay = 0
	}
	if straight {
		unpremultiplyFrames(img.Frames)
	}
	return img, nil
}
