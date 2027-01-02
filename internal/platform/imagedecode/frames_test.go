//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

// framesOf decodes every frame as core.DecodeImageFrames does, without its scaling and turning.
func framesOf(data []byte) (*Image, error) {
	a, err := imageframes.Parse(data, MaxPixels)
	if err != nil {
		return nil, err
	}
	img := &Image{Width: a.Width, Height: a.Height, Plays: a.Plays}
	player := a.Play()
	for _, delay := range a.Delays() {
		if err := player.Next(func(m *image.RGBA) {
			img.Frames = append(img.Frames, Frame{Pix: bytes.Clone(m.Pix), Delay: delay})
		}); err != nil {
			return img, err
		}
	}
	return img, nil
}

// samePlayed fails when got, one frame at a time, is not what the players show, every frame at once.
func samePlayed(t *testing.T, got, want *Image) {
	t.Helper()
	if got.Width != want.Width || got.Height != want.Height || len(got.Frames) != len(want.Frames) {
		t.Fatalf("%d frames of %dx%d, players show %d of %dx%d", len(got.Frames), got.Width, got.Height, len(want.Frames), want.Width, want.Height)
	}
	if len(got.Frames) > 1 && got.Plays != want.Plays {
		t.Errorf("plays %d times, players %d", got.Plays, want.Plays)
	}
	for i := range got.Frames {
		if got.Frames[i].Delay != want.Frames[i].Delay {
			t.Errorf("frame %d shows for %v, players %v", i, got.Frames[i].Delay, want.Frames[i].Delay)
		}
		if !bytes.Equal(got.Frames[i].Pix, want.Frames[i].Pix) {
			t.Errorf("frame %d's pixels differ from the players'", i)
		}
	}
}

// frameFiles are animations and stills of each format, with every disposal, blend and encoding.
func frameFiles(t testing.TB) map[string][]byte {
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pal := color.Palette{color.RGBA{}, color.RGBA{200, 10, 10, 255}, color.RGBA{10, 200, 10, 255}}
	still := image.NewPaletted(image.Rect(0, 0, 9, 7), pal)
	noise := image.NewNRGBA64(image.Rect(0, 0, 9, 7))
	for i := range still.Pix {
		still.Pix[i] = uint8(i % 3)
	}
	for i := range noise.Pix {
		noise.Pix[i] = uint8(i * i)
	}
	encode := func(m image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, m); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	var one bytes.Buffer
	if err := gif.Encode(&one, still, nil); err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"apng": goldenAPNG(t), "gif": goldenGIF(t), "webp": goldenWebP(t),
		"one-frame gif": one.Bytes(), "interlaced gif": interlacedGIF(t),
		"paletted png": encode(still), "16-bit png": encode(noise),
		"red.webp": read("testdata/red-2x2.webp"), "blue-half.webp": read("testdata/blue-half-2x2.webp"),
		"lossy alpha.webp": read("testdata/green-half-lossy-16x16.webp"), "lossy.webp": read("testdata/patches-lossy-80x16.webp"),
		"animated.webp": read("testdata/animated-8x8.webp"),
		"spinner.webp":  read("../../../examples/gallery/assets/spinner.webp"), "bounce.gif": read("../../../examples/gallery/assets/bounce.gif"),
	}
}

// interlacedGIF is two frames whose rows are stored in GIF's four passes, one of them with a transparent index past its table.
func interlacedGIF(t testing.TB) []byte {
	pal := make(color.Palette, 16)
	for i := range pal {
		pal[i] = color.RGBA{uint8(i * 16), uint8(255 - i*9), 7, 255}
	}
	g := &gif.GIF{Delay: []int{3, 4}, LoopCount: -1, Config: image.Config{ColorModel: pal, Width: 11, Height: 13}}
	for f := range 2 {
		m := image.NewPaletted(image.Rect(0, 0, 11, 13), pal)
		for i := range m.Pix {
			m.Pix[i] = uint8((i/11 + f) % 16)
		}
		g.Image = append(g.Image, m)
	}
	data := encodeGIF(t, g)
	for pos := 13 + 48; data[pos] != 0x3b; {
		if data[pos] == 0x21 {
			if data[pos+1] == 0xf9 {
				data[pos+3], data[pos+6] = 1, 40
			}
			pos = imageframes.SkipSubBlocks(data, pos+2)
			continue
		}
		data[pos+9] |= 0x40
		n := 0
		if data[pos+9]&0x80 != 0 {
			n = 3 << (data[pos+9]&7 + 1)
		}
		pos = imageframes.SkipSubBlocks(data, pos+11+n)
	}
	return data
}

func TestFramesMatchThePlayers(t *testing.T) {
	for name, data := range frameFiles(t) {
		t.Run(name, func(t *testing.T) {
			want, err := Decode(data, Options{Layout: RGBA})
			if err != nil {
				t.Fatal(err)
			}
			got, err := framesOf(data)
			if err != nil {
				t.Fatal(err)
			}
			samePlayed(t, got, want)
		})
	}
}

// Where a file is cut, Parse says so, but for a GIF that lost nothing but its trailer; the last frame before a GIF's end is whole there.
func TestFramesRefuseCutFiles(t *testing.T) {
	for name, data := range frameFiles(t) {
		if name == "spinner.webp" || name == "bounce.gif" {
			continue // thousands of bytes the smaller ones already stand for
		}
		whole, err := framesOf(data)
		if err != nil {
			t.Fatal(name, err)
		}
		for n := range data {
			a, err := imageframes.Parse(data[:n], MaxPixels)
			if err != nil {
				continue
			}
			if Sniff(data) != GIF {
				t.Errorf("%s cut to %d of %d bytes parses", name, n, len(data))
				continue
			}
			// Between two blocks a GIF cut short cannot be told from one without a trailer.
			got, err := framesOf(data[:n])
			if err != nil || len(got.Frames) != len(a.Delays()) {
				t.Errorf("%s cut to %d bytes: %d of %d frames, %v", name, n, len(got.Frames), len(a.Delays()), err)
			}
			if n == len(data)-1 {
				samePlayed(t, got, whole)
			}
		}
	}
}

// Damage inside a frame's compressed data comes with the frame, after those before it.
func TestFramesReportDamageInAFrame(t *testing.T) {
	apng, webp, gifFile := goldenAPNG(t), goldenWebP(t), goldenGIF(t)
	last := bytes.LastIndex(apng, []byte("fdAT"))
	apng[last+12] ^= 0xff
	last = bytes.LastIndex(webp, []byte("VP8L"))
	webp[last+8] ^= 0xff
	// The last frame's code size, two bytes of block and the trailer from the end.
	last = len(gifFile) - 1
	for gifFile[last] != 0x2c {
		last--
	}
	gifFile[last+10+3<<(gifFile[last+9]&7+1)*int(gifFile[last+9]>>7)] = 1
	for name, c := range map[string]struct {
		data []byte
		good int
	}{"apng": {apng, 6}, "webp": {webp, 4}, "gif": {gifFile, 3}} {
		img, err := framesOf(c.data)
		if err == nil || img == nil || len(img.Frames) != c.good {
			t.Errorf("%s: %v, err = %v, want %d frames, then an error", name, img, err, c.good)
		}
	}
}

// What a file claims allocates nothing: only its length does.
func TestParseAllocatesByTheFilesLength(t *testing.T) {
	apng := func(frames uint32) []byte {
		ihdr, idat := encodeSolidPNG(t, 4000, 4000, color.NRGBA{A: 254})
		var b bytes.Buffer
		b.Write(pngSig)
		writePNGChunk(&b, "IHDR", ihdr)
		writePNGChunk(&b, "acTL", binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, frames), 0))
		writePNGChunk(&b, "fcTL", makeAPNGFCTL(0, 4000, 4000, 0, 0, 1, 10, 0, 0))
		writePNGChunk(&b, "IDAT", idat[:min(len(idat), 100)])
		writePNGChunk(&b, "IEND", nil)
		return b.Bytes()
	}
	// The smallest frames a GIF can hold, 12 bytes each.
	many := append([]byte("GIF89a\xff\x0f\xff\x0f\x80\x00\x00"), make([]byte, 6)...)
	for range 100_000 {
		many = append(many, 0x2c, 0, 0, 0, 0, 1, 0, 1, 0, 0, 2, 0)
	}
	many = append(many, 0x3b)
	webp := goldenWebP(t)
	copy(webp[24:30], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	for name, c := range map[string]struct {
		data []byte
		ok   bool
	}{
		"acTL of 4 billion": {apng(1<<32 - 1), false},
		"16 Mpx still":      {apng(1), true},
		"100,000 frames":    {many, true},
		"16M wide WebP":     {webp, false},
		"GIF of no frames":  {[]byte("GIF89a\xff\xff\xff\xff\xf7\x00\x00"), false},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		a, err := imageframes.Parse(c.data, MaxBitmapPixels)
		runtime.ReadMemStats(&after)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
		if a != nil && name == "100,000 frames" && len(a.Delays()) != 100_000 {
			t.Errorf("%s: %d", name, len(a.Delays()))
		}
		if used, most := after.TotalAlloc-before.TotalAlloc, uint64(64<<10+32*len(c.data)); used > most {
			t.Errorf("%s: parsing %d bytes allocated %d, want at most %d", name, len(c.data), used, most)
		}
	}
}

// repairChecksums gives a PNG's chunks the checksums their data has, so that fuzzing reaches what reads them.
func repairChecksums(data []byte) []byte {
	if !bytes.HasPrefix(data, pngSig) {
		return data
	}
	data = bytes.Clone(data)
	for pos := len(pngSig); ; {
		c, next, ok := imageframes.NextPNGChunk(data, pos)
		if !ok {
			return data
		}
		binary.BigEndian.PutUint32(data[next-4:], crc32.ChecksumIEEE(data[pos+4:pos+8+len(c.Data)]))
		pos = next
	}
}

// FuzzFrames feeds damaged files: decoding a frame at a time neither panics nor allocates more than the file and its canvas ask for, and what it accepts it shows as the players do.
func FuzzFrames(f *testing.F) {
	const canvas = 1 << 16
	for _, data := range frameFiles(f) {
		if len(data) < 4096 {
			f.Add(data)
			f.Add(data[:len(data)*2/3])
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		data = repairChecksums(data)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		a, err := imageframes.Parse(data, canvas)
		runtime.ReadMemStats(&after)
		if used, most := after.TotalAlloc-before.TotalAlloc, uint64(256<<10+32*len(data)); used > most {
			t.Fatalf("parsing %d bytes allocated %d", len(data), used)
		}
		if err != nil {
			return
		}
		if a.Width*a.Height > canvas {
			t.Fatalf("a canvas of %dx%d", a.Width, a.Height)
		}
		if len(a.Delays()) > 50 {
			return
		}
		got, err := framesOf(data)
		if err != nil {
			return
		}
		want, err := Decode(data, Options{Layout: RGBA})
		if err != nil {
			t.Skip("the players refuse it") // They are stricter about what only one codec's container checks.
		}
		if Sniff(data) == GIF && bytes.Contains(data, []byte("ANIMEXTS1.0")) {
			want.Plays = got.Plays // image/gif reads only NETSCAPE2.0's count, Plays both.
		}
		samePlayed(t, got, want)
	})
}

// BenchmarkFrames decodes 100 frames of 512 by 512 pixels one at a time, and reports the heap in use after the last, over the files themselves.
func BenchmarkFrames(b *testing.B) {
	files := map[string][]byte{"apng": bigAPNG(b), "gif": bigGIF(b), "webp": bigWebP(b)}
	for _, name := range []string{"apng", "gif", "webp"} {
		for _, keep := range []bool{false, true} {
			run := name + "/one at a time"
			if keep {
				run = name + "/every frame kept"
			}
			b.Run(run, func(b *testing.B) {
				b.ReportAllocs()
				live := func() uint64 {
					runtime.GC()
					var m runtime.MemStats
					runtime.ReadMemStats(&m)
					return m.HeapAlloc
				}
				before, most := live(), uint64(0)
				for b.Loop() {
					a, err := imageframes.Parse(files[name], MaxPixels)
					if err != nil {
						b.Fatal(err)
					}
					var kept [][]byte
					player, n := a.Play(), len(a.Delays())
					for i := range n {
						var pix []byte
						if err := player.Next(func(m *image.RGBA) { pix = bytes.Clone(m.Pix) }); err != nil {
							b.Fatal(err)
						}
						if keep {
							kept = append(kept, pix)
						}
						if i == n-1 {
							b.StopTimer()
							most = max(most, live()-before)
							b.StartTimer()
						}
						runtime.KeepAlive(pix)
					}
					runtime.KeepAlive(kept)
					runtime.KeepAlive(player)
				}
				b.ReportMetric(float64(most)/1e6, "live-MB")
			})
		}
	}
}

func bigFrame(i int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for p := 0; p < len(m.Pix); p += 4 {
		x, y := p/4%512, p/4/512
		m.Pix[p], m.Pix[p+1], m.Pix[p+2], m.Pix[p+3] = uint8(x+3*i), uint8(y+i), uint8(x^y), uint8(128+(x+i)%128)
	}
	return m
}

func bigAPNG(t testing.TB) []byte {
	var b bytes.Buffer
	b.Write(pngSig)
	seq := uint32(0)
	for i := range 100 {
		var one bytes.Buffer
		if err := png.Encode(&one, bigFrame(i)); err != nil {
			t.Fatal(err)
		}
		chunks, _ := readPNGChunks(one.Bytes())
		if i == 0 {
			writePNGChunk(&b, "IHDR", chunks[0].Data)
			writePNGChunk(&b, "acTL", []byte{0, 0, 0, 100, 0, 0, 0, 0})
		}
		writePNGChunk(&b, "fcTL", makeAPNGFCTL(seq, 512, 512, 0, 0, 40, 1000, 0, 0))
		seq++
		for _, c := range chunks {
			switch {
			case c.Type != "IDAT":
			case i == 0:
				writePNGChunk(&b, "IDAT", c.Data)
			default:
				writePNGChunk(&b, "fdAT", makeAPNGFDAT(seq, c.Data))
				seq++
			}
		}
	}
	writePNGChunk(&b, "IEND", nil)
	return b.Bytes()
}

func bigGIF(t testing.TB) []byte {
	pal := make(color.Palette, 256)
	for i := range pal {
		pal[i] = color.RGBA{uint8(i), uint8(i * 3), uint8(255 - i), 255}
	}
	g := &gif.GIF{}
	for i := range 100 {
		m := image.NewPaletted(image.Rect(0, 0, 512, 512), pal)
		for p := range m.Pix {
			m.Pix[p] = uint8((p%512 + 3*i) ^ (p / 512))
		}
		g.Image, g.Delay = append(g.Image, m), append(g.Delay, 4)
	}
	return encodeGIF(t, g)
}

// bigWebP repeats a lossy picture with alpha over a 512 by 512 canvas, as no Go encoder writes WebP: compositing costs what it does for whole frames, decoding less.
func bigWebP(t testing.TB) []byte {
	header := make([]byte, 10)
	header[0], header[4], header[5], header[7], header[8] = 0x12, 0xff, 1, 0xff, 1
	still, err := os.ReadFile("testdata/green-half-lossy-16x16.webp")
	if err != nil {
		t.Fatal(err)
	}
	chunks := []imageframes.RIFFChunk{{ID: "VP8X", Data: header}, {ID: "ANIM", Data: make([]byte, 6)}}
	for i := range 100 {
		chunks = append(chunks, anmf(t, still, i%31*16, i/31*16, 16, 16, 40, 0))
	}
	return riff(chunks...)
}

func TestFrameDelaysOfAStill(t *testing.T) {
	a, err := imageframes.Parse(frameFiles(t)["one-frame gif"], MaxPixels)
	if err != nil || len(a.Delays()) != 1 || a.Delays()[0] != time.Duration(0) || a.Plays != 0 {
		t.Fatalf("a still = %+v, %v, want one frame without a delay", a, err)
	}
}
