package imageframes

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func TestUnfilterAlphaParity(t *testing.T) {
	const w, h = 19, 13
	ref := func(alpha []byte, w int, filter byte) {
		if filter == 0 {
			return
		}
		for i := 1; i < w; i++ {
			alpha[i] += alpha[i-1]
		}
		for y := w; y < len(alpha); y += w {
			row, above := alpha[y:y+w], alpha[y-w:y]
			row[0] += above[0]
			for x := 1; x < w; x++ {
				switch filter {
				case 1:
					row[x] += row[x-1]
				case 2:
					row[x] += above[x]
				case 3:
					row[x] += uint8(min(max(int(row[x-1])+int(above[x])-int(above[x-1]), 0), 255))
				}
			}
		}
	}
	src := make([]byte, w*h)
	for i := range src {
		src[i] = byte((i*37 + 11) & 0xff)
	}
	for filter := byte(0); filter <= 3; filter++ {
		got := bytes.Clone(src)
		want := bytes.Clone(src)
		unfilterAlpha(got, w, filter)
		ref(want, w, filter)
		if !bytes.Equal(got, want) {
			t.Fatalf("filter %d mismatch", filter)
		}
	}
}

func TestCanvasClearParity(t *testing.T) {
	c := NewCanvas(16, 12)
	for i := range c.Pix {
		c.Pix[i] = 0xaa
	}
	frame := image.NewRGBA(image.Rect(0, 0, 6, 4))
	for i := range frame.Pix {
		frame.Pix[i] = 0xff
	}
	var seenDuringShow byte
	c.Draw(Picture{Image: frame, At: image.Pt(3, 2), Replace: true, Dispose: Clear}, func() {
		seenDuringShow = c.RGBAAt(4, 3).R
	})
	if seenDuringShow != 0xff {
		t.Fatalf("pixel during show = %d, want 255", seenDuringShow)
	}
	for y := range 12 {
		for x := range 16 {
			got := c.RGBAAt(x, y)
			inCleared := x >= 3 && x < 9 && y >= 2 && y < 6
			if inCleared && got != (color.RGBA{}) {
				t.Fatalf("(%d,%d) = %v after Clear, want transparent", x, y, got)
			}
			if !inCleared && got != (color.RGBA{0xaa, 0xaa, 0xaa, 0xaa}) {
				t.Fatalf("(%d,%d) = %v outside cleared rect, want 0xaa", x, y, got)
			}
		}
	}
}

func makeBenchAPNG(b *testing.B, w, h, frames int) []byte {
	b.Helper()
	var framePNGs [][]byte
	for f := range frames {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				m.SetNRGBA(x, y, color.NRGBA{
					R: uint8((x + f*17) & 0xff),
					G: uint8((y + f*31) & 0xff),
					B: uint8((x ^ y) & 0xff),
					A: 0xff,
				})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, m); err != nil {
			b.Fatal(err)
		}
		framePNGs = append(framePNGs, buf.Bytes())
	}

	var out bytes.Buffer
	out.Write(pngSignature)
	writeChunk := func(typ string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		out.Write(lenBuf[:])
		out.WriteString(typ)
		out.Write(data)
		crc := crc32.Update(crc32.ChecksumIEEE([]byte(typ)), crc32.IEEETable, data)
		binary.BigEndian.PutUint32(lenBuf[:], crc)
		out.Write(lenBuf[:])
	}

	// Copy IHDR from frame 0.
	c, _, _ := NextPNGChunk(framePNGs[0], len(pngSignature))
	writeChunk("IHDR", c.Data)

	var actl [8]byte
	binary.BigEndian.PutUint32(actl[0:4], uint32(frames))
	binary.BigEndian.PutUint32(actl[4:8], 0)
	writeChunk("acTL", actl[:])

	var seq uint32
	for f, raw := range framePNGs {
		var fctl [26]byte
		binary.BigEndian.PutUint32(fctl[0:4], seq)
		seq++
		binary.BigEndian.PutUint32(fctl[4:8], uint32(w))
		binary.BigEndian.PutUint32(fctl[8:12], uint32(h))
		binary.BigEndian.PutUint16(fctl[20:22], 1)
		binary.BigEndian.PutUint16(fctl[22:24], 30)
		fctl[24] = byte(Clear)
		fctl[25] = 0
		writeChunk("fcTL", fctl[:])

		for pos := len(pngSignature); ; {
			ch, next, ok := NextPNGChunk(raw, pos)
			if !ok {
				break
			}
			pos = next
			if ch.Type == "IDAT" {
				if f == 0 {
					writeChunk("IDAT", ch.Data)
				} else {
					fdat := make([]byte, 4+len(ch.Data))
					binary.BigEndian.PutUint32(fdat[0:4], seq)
					seq++
					copy(fdat[4:], ch.Data)
					writeChunk("fdAT", fdat)
				}
			}
		}
	}
	writeChunk("IEND", nil)
	return out.Bytes()
}

func BenchmarkAPNGParseAndPlay(b *testing.B) {
	data := makeBenchAPNG(b, 64, 64, 8)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		a, err := Parse(data, 1<<20)
		if err != nil {
			b.Fatal(err)
		}
		p := a.Play()
		for range a.Delays() {
			if err := p.Next(func(*image.RGBA) {}); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkCanvasDrawClear(b *testing.B) {
	c := NewCanvas(640, 480)
	frame := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for i := range frame.Pix {
		frame.Pix[i] = 0x80
	}
	p := Picture{Image: frame, At: image.Pt(100, 80), Replace: true, Dispose: Clear}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		c.Draw(p, func() {})
	}
}

func BenchmarkUnfilterAlpha(b *testing.B) {
	const w, h = 512, 512
	src := make([]byte, w*h)
	for i := range src {
		src[i] = byte(i*31 + 7)
	}
	buf := make([]byte, len(src))
	for _, tc := range []struct {
		name   string
		filter byte
	}{
		{"Horizontal", 1},
		{"Vertical", 2},
		{"Gradient", 3},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(buf)))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				copy(buf, src)
				unfilterAlpha(buf, w, tc.filter)
			}
		})
	}
}

func BenchmarkWebPDecodeLossy(b *testing.B) {
	for _, tc := range []struct {
		name string
		path string
	}{
		{"Opaque", "../platform/imagedecode/testdata/patches-lossy-80x16.webp"},
		{"Alpha", "../platform/imagedecode/testdata/green-half-lossy-16x16.webp"},
	} {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			b.Fatalf("read %s: %v", tc.path, err)
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				a, err := Parse(data, 1<<20)
				if err != nil {
					b.Fatal(err)
				}
				p := a.Play()
				if err := p.Next(func(*image.RGBA) {}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
