//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"
)

func buildTestAPNG(t *testing.T) []byte {
	t.Helper()
	encodeSingle := func(c color.RGBA) ([]byte, []byte) {
		im := image.NewRGBA(image.Rect(0, 0, 2, 2))
		for y := range 2 {
			for x := range 2 {
				im.SetRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatalf("png.Encode: %v", err)
		}
		chunks, ok := readPNGChunks(b.Bytes())
		if !ok {
			t.Fatal("failed to read encoded PNG chunks")
		}
		var ihdr, idat []byte
		for _, ch := range chunks {
			switch ch.Type {
			case "IHDR":
				ihdr = ch.Data
			case "IDAT":
				idat = append(idat, ch.Data...)
			}
		}
		return ihdr, idat
	}
	ihdr, idat0 := encodeSingle(color.RGBA{R: 255, A: 255})
	_, idat1 := encodeSingle(color.RGBA{G: 255, A: 255})

	var buf bytes.Buffer
	buf.Write(pngSig)
	writePNGChunk(&buf, "IHDR", ihdr)

	var actl [8]byte
	binary.BigEndian.PutUint32(actl[0:4], 2) // 2 frames
	binary.BigEndian.PutUint32(actl[4:8], 0) // infinite loop
	writePNGChunk(&buf, "acTL", actl[:])

	makeFCTL := func(seq uint32, delayNum, delayDen uint16) []byte {
		var d [26]byte
		binary.BigEndian.PutUint32(d[0:4], seq)
		binary.BigEndian.PutUint32(d[4:8], 2)
		binary.BigEndian.PutUint32(d[8:12], 2)
		binary.BigEndian.PutUint16(d[20:22], delayNum)
		binary.BigEndian.PutUint16(d[22:24], delayDen)
		return d[:]
	}
	writePNGChunk(&buf, "fcTL", makeFCTL(0, 1, 10)) // 100ms
	writePNGChunk(&buf, "IDAT", idat0)
	writePNGChunk(&buf, "fcTL", makeFCTL(1, 2, 10)) // 200ms
	fdat := make([]byte, 4+len(idat1))
	binary.BigEndian.PutUint32(fdat[0:4], 2)
	copy(fdat[4:], idat1)
	writePNGChunk(&buf, "fdAT", fdat)
	writePNGChunk(&buf, "IEND", nil)
	return buf.Bytes()
}

func TestDecodeAPNG(t *testing.T) {
	raw := buildTestAPNG(t)
	img, err := Decode(raw, Options{Layout: RGBA})
	if err != nil {
		t.Fatalf("Decode APNG: %v", err)
	}
	if img.Width != 2 || img.Height != 2 {
		t.Fatalf("size = %dx%d, want 2x2", img.Width, img.Height)
	}
	if len(img.Frames) != 2 {
		t.Fatalf("frames = %d, want 2", len(img.Frames))
	}
	if img.Frames[0].Delay != 100*time.Millisecond || img.Frames[1].Delay != 200*time.Millisecond {
		t.Fatalf("delays = (%v, %v), want (100ms, 200ms)", img.Frames[0].Delay, img.Frames[1].Delay)
	}
	if got := img.Frames[0].Pix[:4]; !bytes.Equal(got, []byte{255, 0, 0, 255}) {
		t.Fatalf("frame 0 pixel = %v, want red", got)
	}
	if got := img.Frames[1].Pix[:4]; !bytes.Equal(got, []byte{0, 255, 0, 255}) {
		t.Fatalf("frame 1 pixel = %v, want green", got)
	}
}

func writePNGChunk(b *bytes.Buffer, typ string, data []byte) {
	b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
	start := b.Len()
	b.WriteString(typ)
	b.Write(data)
	b.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(b.Bytes()[start:])))
}

func encodeSolidPNG(t testing.TB, w, h int, c color.NRGBA) ([]byte, []byte) {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	chunks, ok := readPNGChunks(b.Bytes())
	if !ok {
		t.Fatal("failed to read encoded PNG chunks")
	}
	var ihdr, idat []byte
	for _, ch := range chunks {
		switch ch.Type {
		case "IHDR":
			ihdr = ch.Data
		case "IDAT":
			idat = append(idat, ch.Data...)
		}
	}
	return ihdr, idat
}

func makeAPNGFCTL(seq, w, h, x, y uint32, delayNum, delayDen uint16, disposeOp, blendOp byte) []byte {
	var d [26]byte
	binary.BigEndian.PutUint32(d[0:4], seq)
	binary.BigEndian.PutUint32(d[4:8], w)
	binary.BigEndian.PutUint32(d[8:12], h)
	binary.BigEndian.PutUint32(d[12:16], x)
	binary.BigEndian.PutUint32(d[16:20], y)
	binary.BigEndian.PutUint16(d[20:22], delayNum)
	binary.BigEndian.PutUint16(d[22:24], delayDen)
	d[24] = disposeOp
	d[25] = blendOp
	return d[:]
}

func makeAPNGFDAT(seq uint32, idat []byte) []byte {
	out := make([]byte, 4+len(idat))
	binary.BigEndian.PutUint32(out[0:4], seq)
	copy(out[4:], idat)
	return out
}

func TestDecodeAPNGCompositingAndDisposeAndLayouts(t *testing.T) {
	// 2x2 RGBA (ColorType 6) canvas, default image excluded from animation (IDAT before first fcTL).
	// Use non-255 alpha on at least one pixel (or A=254) so Go's png.Encode writes ColorType 6 for every frame, matching APNG's single-IHDR contract.
	ihdr, defaultIDAT := encodeSolidPNG(t, 2, 2, color.NRGBA{R: 10, G: 10, B: 10, A: 254})
	_, redFull := encodeSolidPNG(t, 2, 2, color.NRGBA{R: 255, A: 254})
	_, halfGreen1x1 := encodeSolidPNG(t, 1, 1, color.NRGBA{G: 200, A: 128})
	_, blue1x1 := encodeSolidPNG(t, 1, 1, color.NRGBA{B: 255, A: 254})

	var buf bytes.Buffer
	buf.Write(pngSig)
	writePNGChunk(&buf, "IHDR", ihdr)
	var actl [8]byte
	binary.BigEndian.PutUint32(actl[0:4], 3)
	binary.BigEndian.PutUint32(actl[4:8], 2)
	writePNGChunk(&buf, "acTL", actl[:])
	// Default image NOT part of animation.
	writePNGChunk(&buf, "IDAT", defaultIDAT)

	// Frame 0: full red, dispose=NONE(0), blend=SOURCE(0)
	writePNGChunk(&buf, "fcTL", makeAPNGFCTL(0, 2, 2, 0, 0, 1, 10, 0, 0))
	writePNGChunk(&buf, "fdAT", makeAPNGFDAT(1, redFull))
	// Frame 1: 1x1 semi-transparent green at (1, 0), dispose=PREVIOUS(2), blend=OVER(1)
	writePNGChunk(&buf, "fcTL", makeAPNGFCTL(2, 1, 1, 1, 0, 1, 10, 2, 1))
	writePNGChunk(&buf, "fdAT", makeAPNGFDAT(3, halfGreen1x1))
	// Frame 2: 1x1 blue at (0, 1), dispose=BACKGROUND(1), blend=SOURCE(0)
	// Because frame 1 had dispose=PREVIOUS, (1, 0) must revert to red.
	writePNGChunk(&buf, "fcTL", makeAPNGFCTL(4, 1, 1, 0, 1, 1, 10, 1, 0))
	writePNGChunk(&buf, "fdAT", makeAPNGFDAT(5, blue1x1))
	writePNGChunk(&buf, "IEND", nil)

	img, err := Decode(buf.Bytes(), Options{Layout: BGRA, Straight: true})
	if err != nil {
		t.Fatalf("Decode APNG: %v", err)
	}
	if img.Plays != 2 || len(img.Frames) != 3 {
		t.Fatalf("plays=%d frames=%d, want 2 and 3", img.Plays, len(img.Frames))
	}
	// Pixel (1,0) is byte offset 4..8. In BGRA, red is {0, 0, 255, 254}.
	if got := img.Frames[0].Pix[4:8]; !bytes.Equal(got, []byte{0, 0, 255, 254}) {
		t.Fatalf("frame 0 (1,0) BGRA = %v, want red", got)
	}
	// Frame 1 blends semi-transparent green OVER red at (1,0): both G and R must be non-zero.
	f1 := img.Frames[1].Pix[4:8]
	if f1[1] == 0 || f1[2] == 0 || f1[3] < 254 {
		t.Fatalf("frame 1 (1,0) BGRA = %v, want red+green over-blend", f1)
	}
	// Frame 2: (1,0) restored to pure red after PREVIOUS dispose, (0,1) at offset 8..12 is pure blue {255, 0, 0, 254}.
	if got := img.Frames[2].Pix[4:8]; !bytes.Equal(got, []byte{0, 0, 255, 254}) {
		t.Fatalf("frame 2 (1,0) BGRA = %v, want restored red", got)
	}
	if got := img.Frames[2].Pix[8:12]; !bytes.Equal(got, []byte{255, 0, 0, 254}) {
		t.Fatalf("frame 2 (0,1) BGRA = %v, want blue", got)
	}
}

func TestDecodeAPNGRejectsOverflowAndMalformedChunks(t *testing.T) {
	ihdr, idat := encodeSolidPNG(t, 2, 2, color.NRGBA{R: 255, A: 255})

	// 1. Canvas exceeding MaxPixels (5000x5000 = 25M > 16M).
	t.Run("oversized IHDR canvas", func(t *testing.T) {
		badIHDR := bytes.Clone(ihdr)
		binary.BigEndian.PutUint32(badIHDR[0:4], 5000)
		binary.BigEndian.PutUint32(badIHDR[4:8], 5000)
		var buf bytes.Buffer
		buf.Write(pngSig)
		writePNGChunk(&buf, "IHDR", badIHDR)
		var actl [8]byte
		binary.BigEndian.PutUint32(actl[0:4], 2)
		writePNGChunk(&buf, "acTL", actl[:])
		writePNGChunk(&buf, "IDAT", idat)
		writePNGChunk(&buf, "IEND", nil)
		if _, err := Decode(buf.Bytes(), Options{Layout: RGBA}); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("got %v, want ErrTooLarge", err)
		}
	})

	// 2. Signed-int64 overflow in fcTL dimensions (0xffffffff * 0xffffffff).
	t.Run("overflowing fcTL dimensions", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(pngSig)
		writePNGChunk(&buf, "IHDR", ihdr)
		var actl [8]byte
		binary.BigEndian.PutUint32(actl[0:4], 2)
		writePNGChunk(&buf, "acTL", actl[:])
		writePNGChunk(&buf, "IDAT", idat)
		writePNGChunk(&buf, "fcTL", makeAPNGFCTL(0, 0xffffffff, 0xffffffff, 0, 0, 1, 10, 0, 0))
		writePNGChunk(&buf, "fdAT", makeAPNGFDAT(1, idat))
		writePNGChunk(&buf, "IEND", nil)
		if _, err := Decode(buf.Bytes(), Options{Layout: RGBA}); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("got %v, want ErrTooLarge", err)
		}
	})

	// 3. Out-of-bounds fcTL offset+size and invalid dispose/blend op.
	t.Run("out of bounds fcTL", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(pngSig)
		writePNGChunk(&buf, "IHDR", ihdr)
		var actl [8]byte
		binary.BigEndian.PutUint32(actl[0:4], 2)
		writePNGChunk(&buf, "acTL", actl[:])
		writePNGChunk(&buf, "IDAT", idat)
		writePNGChunk(&buf, "fcTL", makeAPNGFCTL(0, 2, 2, 1, 0, 1, 10, 0, 0))
		writePNGChunk(&buf, "fdAT", makeAPNGFDAT(1, idat))
		writePNGChunk(&buf, "IEND", nil)
		if _, err := Decode(buf.Bytes(), Options{Layout: RGBA}); !errors.Is(err, errAPNG) {
			t.Fatalf("got %v, want errAPNG", err)
		}
	})
}

func TestDecodeAPNGStill(t *testing.T) {
	t.Run("IDAT as frame 0", func(t *testing.T) {
		raw := buildTestAPNG(t)
		anim, err := Decode(raw, Options{Layout: RGBA})
		if err != nil {
			t.Fatalf("Decode animated APNG: %v", err)
		}
		if len(anim.Frames) != 2 {
			t.Fatalf("animated frames = %d, want 2", len(anim.Frames))
		}
		stillImg, err := Decode(raw, Options{Layout: RGBA, Still: true})
		if err != nil {
			t.Fatalf("Decode still APNG: %v", err)
		}
		if len(stillImg.Frames) != 1 {
			t.Fatalf("still APNG frames = %d, want 1", len(stillImg.Frames))
		}
		if stillImg.Frames[0].Delay != 0 || stillImg.Plays != 0 {
			t.Fatalf("still APNG delay=%v plays=%d, want 0 and 0", stillImg.Frames[0].Delay, stillImg.Plays)
		}
		if !bytes.Equal(stillImg.Frames[0].Pix, anim.Frames[0].Pix) {
			t.Fatal("still APNG pixels differ from animated frame 0")
		}
	})

	t.Run("separate default IDAT skips later fcTL frames", func(t *testing.T) {
		ihdr, defaultIDAT := encodeSolidPNG(t, 2, 2, color.NRGBA{R: 10, G: 10, B: 10, A: 254})
		_, redFull := encodeSolidPNG(t, 2, 2, color.NRGBA{R: 255, A: 254})
		_, greenFull := encodeSolidPNG(t, 2, 2, color.NRGBA{G: 255, A: 254})

		var buf bytes.Buffer
		buf.Write(pngSig)
		writePNGChunk(&buf, "IHDR", ihdr)
		var actl [8]byte
		binary.BigEndian.PutUint32(actl[0:4], 2)
		binary.BigEndian.PutUint32(actl[4:8], 3)
		writePNGChunk(&buf, "acTL", actl[:])
		writePNGChunk(&buf, "IDAT", defaultIDAT)
		writePNGChunk(&buf, "fcTL", makeAPNGFCTL(0, 2, 2, 0, 0, 1, 10, 0, 0))
		writePNGChunk(&buf, "fdAT", makeAPNGFDAT(1, redFull))
		writePNGChunk(&buf, "fcTL", makeAPNGFCTL(2, 2, 2, 0, 0, 1, 10, 0, 0))
		writePNGChunk(&buf, "fdAT", makeAPNGFDAT(3, greenFull))
		writePNGChunk(&buf, "IEND", nil)

		anim, err := Decode(buf.Bytes(), Options{Layout: RGBA})
		if err != nil {
			t.Fatalf("Decode animated APNG: %v", err)
		}
		stillImg, err := Decode(buf.Bytes(), Options{Layout: RGBA, Still: true})
		if err != nil {
			t.Fatalf("Decode still APNG: %v", err)
		}
		if len(stillImg.Frames) != 1 {
			t.Fatalf("still APNG frames = %d, want 1", len(stillImg.Frames))
		}
		if stillImg.Frames[0].Delay != 0 || stillImg.Plays != 0 {
			t.Fatalf("still APNG delay=%v plays=%d, want 0 and 0", stillImg.Frames[0].Delay, stillImg.Plays)
		}
		if !bytes.Equal(stillImg.Frames[0].Pix, anim.Frames[0].Pix) {
			t.Fatal("still APNG pixels differ from animated frame 0")
		}
	})
}
