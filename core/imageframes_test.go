package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	goruntime "runtime"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// apngOf is an APNG of whole-canvas frames w by h, of one color each, with EXIF orientation turn unless 0. A frame's top left pixel is white, to tell which way up it is.
func apngOf(t *testing.T, w, h int, turn byte, colors ...color.NRGBA) []byte {
	t.Helper()
	var out bytes.Buffer
	chunk := func(typ string, data []byte) {
		out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
		start := out.Len()
		out.WriteString(typ)
		out.Write(data)
		out.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(out.Bytes()[start:])))
	}
	u32 := func(v ...uint32) (b []byte) {
		for _, v := range v {
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return b
	}
	out.WriteString("\x89PNG\r\n\x1a\n")
	seq := uint32(0)
	for i, c := range colors {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(m, m.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		m.SetNRGBA(0, 0, color.NRGBA{255, 255, 255, 254})
		var one bytes.Buffer
		if err := png.Encode(&one, m); err != nil {
			t.Fatal(err)
		}
		b := one.Bytes()[8:]
		for len(b) > 0 {
			n := binary.BigEndian.Uint32(b)
			typ, data := string(b[4:8]), b[8:8+n]
			b = b[12+n:]
			switch {
			case typ == "IHDR" && i == 0:
				chunk(typ, data)
				chunk("acTL", u32(uint32(len(colors)), 3))
				if turn > 0 {
					chunk("eXIf", append([]byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), turn, 0, 0, 0, 0, 0, 0))
				}
			case typ == "IHDR":
			case typ == "IDAT" && i == 0:
				chunk("fcTL", append(u32(seq, uint32(w), uint32(h), 0, 0), 0, 5, 0, 100, 0, 0))
				seq++
				chunk(typ, data)
			case typ == "IDAT":
				chunk("fcTL", append(u32(seq, uint32(w), uint32(h), 0, 0), 0, 1, 0, 100, 0, 0))
				chunk("fdAT", append(u32(seq+1), data...))
				seq += 2
			}
		}
	}
	chunk("IEND", nil)
	return out.Bytes()
}

var (
	frameRed   = color.NRGBA{255, 0, 0, 254}
	frameGreen = color.NRGBA{0, 255, 0, 254}
	frameHalf  = color.NRGBA{0, 0, 200, 128}
)

func collectFrames(d DecodedFrames) (frames []*image.RGBA, err error) {
	for m, e := range d.Frames {
		if e != nil {
			err = e
			continue
		}
		frames = append(frames, m)
	}
	return frames, err
}

func TestDecodeImageFrames(t *testing.T) {
	withImageDecodeHost(t, nil) // Animations need no backend.
	d, err := DecodeImageFrames(context.Background(), apngOf(t, 4, 2, 0, frameRed, frameGreen, frameHalf), DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Width != 4 || d.Height != 2 || d.Plays != 3 || !slices.Equal(d.Delays, []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 100 * time.Millisecond}) {
		t.Fatalf("frames = %dx%d, %d plays, %v", d.Width, d.Height, d.Plays, d.Delays)
	}
	frames, err := collectFrames(d)
	if err != nil || len(frames) != 3 {
		t.Fatalf("%d frames, %v", len(frames), err)
	}
	for i, want := range []color.RGBA{{254, 0, 0, 254}, {0, 254, 0, 254}, {0, 0, 100, 128}} {
		if got := frames[i].RGBAAt(3, 1); got != want {
			t.Errorf("frame %d = %v, want %v premultiplied", i, got, want)
		}
	}

	// Each frame is an image of its own, and a range starts at the first.
	want := bytes.Clone(frames[0].Pix)
	for _, m := range frames {
		clear(m.Pix)
	}
	again, err := collectFrames(d)
	if err != nil || len(again) != 3 || !bytes.Equal(again[0].Pix, want) {
		t.Fatalf("ranging again: %d frames, %v, first %v, want %v", len(again), err, again[0].Pix, want)
	}
}

// Frames holds no decoding slot, goroutine or state between frames: ranges nest past the number of slots, and stop anywhere.
func TestDecodeImageFramesStopsEarly(t *testing.T) {
	d, err := DecodeImageFrames(context.Background(), apngOf(t, 4, 2, 0, frameRed, frameGreen), DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	before := goruntime.NumGoroutine()
	var nest func(depth int)
	nest = func(depth int) {
		for m, err := range d.Frames {
			if err != nil || m.RGBAAt(3, 1).R != 254 {
				t.Fatalf("depth %d: %v, %v", depth, m, err)
			}
			if depth > 0 {
				nest(depth - 1)
			}
			break
		}
	}
	nest(2 * goruntime.NumCPU())
	if after := goruntime.NumGoroutine(); after > before {
		t.Errorf("%d goroutines, %d before", after, before)
	}
}

func TestDecodeImageFramesContext(t *testing.T) {
	data := apngOf(t, 4, 2, 0, frameRed, frameGreen, frameHalf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, err := DecodeImageFrames(ctx, data, DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var errs []error
	for m, err := range d.Frames {
		if (m == nil) == (err == nil) {
			t.Errorf("a pair of %v and %v", m, err)
		}
		errs = append(errs, err)
		cancel()
	}
	if len(errs) != 2 || errs[0] != nil || !errors.Is(errs[1], context.Canceled) {
		t.Fatalf("cancelled after a frame: %v, want one frame, then context.Canceled", errs)
	}
	if _, err := DecodeImageFrames(ctx, data, DecodeImageOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("with an ended context: %v", err)
	}
}

func TestDecodeImageFramesScalesAndTurns(t *testing.T) {
	d, err := DecodeImageFrames(context.Background(), apngOf(t, 40, 20, 6, frameRed, frameGreen), DecodeImageOptions{MaxEdge: 10})
	if err != nil {
		t.Fatal(err)
	}
	frames, err := collectFrames(d)
	if err != nil || d.Width != 20 || d.Height != 40 || len(frames) != 2 || frames[1].Rect != image.Rect(0, 0, 5, 10) {
		t.Fatalf("source %dx%d, frames %v, %v, want 20x40 scaled to 5x10", d.Width, d.Height, frames, err)
	}
	// Orientation 6 turns clockwise: the top left goes to the top right.
	d, err = DecodeImageFrames(context.Background(), apngOf(t, 4, 2, 6, frameRed, frameGreen), DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if frames, err = collectFrames(d); err != nil || frames[0].RGBAAt(1, 0).G != 254 || frames[0].RGBAAt(0, 0).G != 0 {
		t.Fatalf("turned frames = %v, %v", frames, err)
	}
}

// MaxPixels limits one canvas whatever the number of frames, and the call itself refuses it.
func TestDecodeImageFramesMaxPixels(t *testing.T) {
	data := apngOf(t, 4, 2, 0, frameRed, frameGreen, frameHalf)
	if _, err := DecodeImageFrames(context.Background(), data, DecodeImageOptions{MaxPixels: 7}); !errors.Is(err, ErrImageTooLarge) || !errors.Is(err, ImageDecode) {
		t.Errorf("a canvas of 8 pixels under a limit of 7: %v", err)
	}
	d, err := DecodeImageFrames(context.Background(), data, DecodeImageOptions{MaxPixels: 8})
	if err != nil {
		t.Fatal(err)
	}
	if frames, err := collectFrames(d); err != nil || len(frames) != 3 {
		t.Errorf("three canvases of 8 pixels under a limit of 8: %d, %v", len(frames), err)
	}
	// A limit over the cap is the cap, as for DecodeImage: 65535 by 65535 pixels are over it.
	huge := []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x00\x3b")
	if _, err := DecodeImageFrames(context.Background(), huge, DecodeImageOptions{MaxPixels: 1 << 60}); !errors.Is(err, ErrImageTooLarge) {
		t.Errorf("a canvas over the cap: %v", err)
	}
}

func TestDecodeImageFramesDamage(t *testing.T) {
	data := apngOf(t, 4, 2, 0, frameRed, frameGreen, frameHalf)
	if _, err := DecodeImageFrames(context.Background(), data[:len(data)-1], DecodeImageOptions{}); !errors.Is(err, ImageDecode) {
		t.Errorf("a file cut short: %v, want an ImageDecode error from the call", err)
	}
	data[bytes.LastIndex(data, []byte("fdAT"))+12] ^= 0xff
	d, err := DecodeImageFrames(context.Background(), data, DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pairs := 0
	for m, err := range d.Frames {
		if pairs++; pairs == 3 && (m != nil || !errors.Is(err, ImageDecode)) || pairs < 3 && err != nil {
			t.Errorf("pair %d = %v, %v", pairs, m, err)
		}
	}
	if pairs != 3 {
		t.Errorf("%d pairs, want two frames and an error", pairs)
	}
}

func TestDecodeImageFramesOfStills(t *testing.T) {
	still := apngOf(t, 4, 2, 0, frameRed) // An APNG of one frame is a still.
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 4))
	var budget int64
	calls := 0
	withImageDecodeHost(t, &fakeImageDecoder{
		probe: func(context.Context, []byte) (int, int, error) { return 20, 40, nil },
		decode: func(_ context.Context, _ []byte, _ int, maxPixels int64) (driver.DecodedImage, error) {
			budget = maxPixels
			calls++
			return driver.DecodedImage{Image: pixels, Width: 20, Height: 40}, nil
		},
	})
	for _, data := range [][]byte{still, []byte("\xff\xd8\xff a JPEG, or what else the backend reads")} {
		calls = 0
		d, err := DecodeImageFrames(context.Background(), data, DecodeImageOptions{MaxPixels: 900})
		if err != nil || d.Width != 20 || d.Height != 40 || d.Plays != 0 || !slices.Equal(d.Delays, []time.Duration{0}) {
			t.Fatalf("a still = %+v, %v", d, err)
		}
		if calls != 0 {
			t.Error("the call decoded pixels")
		}
		frames, err := collectFrames(d)
		if err != nil || len(frames) != 1 || frames[0] != pixels || budget != 900 {
			t.Errorf("the backend's frame: %v, %v, budget %d", frames, err, budget)
		}
		if _, err := DecodeImageFrames(context.Background(), data, DecodeImageOptions{MaxPixels: 799}); !errors.Is(err, ErrImageTooLarge) {
			t.Errorf("a still of 800 pixels under a limit of 799: %v", err)
		}
	}

	// Without a backend's decoder, what the Go decoders read still decodes.
	withImageDecodeHost(t, nil)
	d, err := DecodeImageFrames(context.Background(), still, DecodeImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if frames, err := collectFrames(d); err != nil || len(frames) != 1 || frames[0].RGBAAt(3, 1) != (color.RGBA{254, 0, 0, 254}) {
		t.Errorf("a still without a backend: %v, %v", frames, err)
	}
	if _, err := DecodeImageFrames(context.Background(), []byte("\xff\xd8\xff"), DecodeImageOptions{}); !errors.Is(err, ErrImageDecodeUnsupported) {
		t.Errorf("a JPEG without a backend: %v", err)
	}
}

func TestDecodeImageFramesRefusesSequences(t *testing.T) {
	withImageDecodeHost(t, &fakeImageDecoder{
		probe: func(context.Context, []byte) (int, int, error) { return 1, 1, nil },
	})
	for data, sequence := range map[string]bool{
		"\x00\x00\x00\x18ftypavis\x00\x00\x00\x00avifavis": true,
		"\x00\x00\x00\x18ftypmsf1\x00\x00\x00\x00hevcmsf1": true,
		"\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1hevc": true,
		"\x00\x00\x00\x18ftypavif\x00\x00\x00\x00mif1miaf": false,
		"\x00\x00\x00\x14ftypheicavisheicavis":             false, // a version, and a box past ftyp
	} {
		_, err := DecodeImageFrames(context.Background(), []byte(data), DecodeImageOptions{})
		if errors.Is(err, ErrImageDecodeUnsupported) != sequence {
			t.Errorf("%q: %v, want unsupported %v", data, err, sequence)
		}
	}
}
