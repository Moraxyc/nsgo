//go:build !nsgo_noimagedecode

package imagedecode

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"runtime"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/imageframes"
)

// goldenHash sums what a player is given: the frames' size, delays, pixels and play count.
func goldenHash(img *Image) string {
	h := sha256.New()
	fmt.Fprintln(h, img.Format, img.Width, img.Height, img.Size, img.Plays, len(img.Frames))
	for _, f := range img.Frames {
		fmt.Fprintln(h, f.Delay)
		h.Write(f.Pix)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// goldenAPNG disposes and blends every way, from an IDAT outside the animation.
func goldenAPNG(t testing.TB) []byte {
	ihdr, still := encodeSolidPNG(t, 6, 5, color.NRGBA{R: 10, G: 10, B: 10, A: 254})
	var b bytes.Buffer
	b.Write(pngSig)
	writePNGChunk(&b, "IHDR", ihdr)
	writePNGChunk(&b, "acTL", binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, 7), 4))
	writePNGChunk(&b, "IDAT", still)
	seq := uint32(0)
	for i := range uint32(7) {
		w, h, x, y := 6-i%3, 5-i%4, i%3, i%4
		if i == 0 {
			w, h, x, y = 6, 5, 0, 0
		}
		_, data := encodeSolidPNG(t, int(w), int(h), color.NRGBA{R: uint8(40 * i), G: uint8(255 - 30*i), B: 90, A: uint8(250 - 30*i)})
		writePNGChunk(&b, "fcTL", makeAPNGFCTL(seq, w, h, x, y, uint16(i), []uint16{100, 0}[i%2], byte(i%3), byte(i/3%2)))
		writePNGChunk(&b, "fdAT", makeAPNGFDAT(seq+1, data))
		seq += 2
	}
	writePNGChunk(&b, "IEND", nil)
	return b.Bytes()
}

func goldenGIF(t testing.TB) []byte {
	return encodeGIF(t, &gif.GIF{
		Image: []*image.Paletted{
			gifFrame(image.Rect(0, 0, 5, 4), 1, 2, 3),
			gifFrame(image.Rect(1, 1, 4, 3), 0, 2),
			gifFrame(image.Rect(2, 0, 5, 4), 3, 0, 0),
			gifFrame(image.Rect(0, 2, 2, 4), 2, 1),
		},
		Delay:     []int{0, 1, 2, 70},
		Disposal:  []byte{gif.DisposalNone, gif.DisposalBackground, gif.DisposalPrevious, gif.DisposalNone},
		LoopCount: 2,
		Config:    image.Config{Width: 5, Height: 4},
	})
}

func goldenWebP(t testing.TB) []byte {
	header := make([]byte, 10)
	header[0], header[4], header[7] = 0x12, 19, 17
	red, blue, green := readFixture(t, "red-2x2.webp"), readFixture(t, "blue-half-2x2.webp"), readFixture(t, "green-half-lossy-16x16.webp")
	return riff(imageframes.RIFFChunk{ID: "VP8X", Data: header}, imageframes.RIFFChunk{ID: "ANIM", Data: []byte{0, 0, 0, 0, 3, 0}},
		anmf(t, green, 2, 2, 16, 16, 10, 0), anmf(t, blue, 4, 4, 2, 2, 11, 1), anmf(t, blue, 4, 4, 2, 2, 0, 2),
		anmf(t, green, 0, 0, 16, 16, 40, 3), anmf(t, red, 18, 16, 2, 2, 5000, 0))
}

// TestPlayedFramesUnchanged holds what the players show to recorded hashes, so code they share with core.DecodeImageFrames cannot move a pixel, delay or limit of theirs.
func TestPlayedFramesUnchanged(t *testing.T) {
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cut := func(b []byte, percent int) []byte { return b[:len(b)*percent/100] }
	wide := func() []byte {
		g := &gif.GIF{Config: image.Config{Width: 2000, Height: 2000}}
		for i := range 4 {
			g.Image = append(g.Image, gifFrame(image.Rect(i*300, i*200, i*300+900, i*200+700), 1, 2, 3, 0))
			g.Delay = append(g.Delay, 3)
		}
		return encodeGIF(t, g)
	}
	var still bytes.Buffer
	if err := png.Encode(&still, gifFrame(image.Rect(0, 0, 3, 3), 1, 0, 2)); err != nil {
		t.Fatal(err)
	}
	files := []struct {
		name string
		data []byte
	}{
		{"red-2x2.webp", readFixture(t, "red-2x2.webp")},
		{"blue-half-2x2.webp", readFixture(t, "blue-half-2x2.webp")},
		{"green-half-lossy-16x16.webp", readFixture(t, "green-half-lossy-16x16.webp")},
		{"patches-lossy-80x16.webp", readFixture(t, "patches-lossy-80x16.webp")},
		{"animated-8x8.webp", readFixture(t, "animated-8x8.webp")},
		{"spinner.webp", read("../../../examples/gallery/assets/spinner.webp")},
		{"bounce.gif", read("../../../examples/gallery/assets/bounce.gif")},
		{"still.png", still.Bytes()},
		{"apng", goldenAPNG(t)}, {"apng cut", cut(goldenAPNG(t), 70)},
		{"gif", goldenGIF(t)}, {"gif cut", cut(goldenGIF(t), 70)},
		{"webp", goldenWebP(t)}, {"webp cut", cut(goldenWebP(t), 70)},
		{"wide.gif", wide()},
	}
	for _, f := range files {
		if f.name == "wide.gif" && runtime.GOARCH != "amd64" {
			continue // Scaling rounds differently where the compiler fuses multiplications and additions.
		}
		for mode, opts := range map[string]Options{"": {Layout: RGBA}, " straight": {Straight: true}, " still": {Still: true}} {
			got := ""
			if img, err := Decode(f.data, opts); err != nil {
				got = "error: " + err.Error()
			} else {
				got = goldenHash(img)
			}
			if want := goldenFrames[f.name+mode]; got != want {
				t.Errorf("\t%q: %q, // want %q", f.name+mode, got, want)
			}
		}
	}
}

var goldenFrames = map[string]string{
	"animated-8x8.webp":                    "2b35f679200cefbe",
	"animated-8x8.webp still":              "69a7ba45fa907b87",
	"animated-8x8.webp straight":           "c3607a2cf60458dd",
	"apng":                                 "bb22552dcc96a681",
	"apng cut":                             "6a6e01c2f7c2fbb7",
	"apng cut still":                       "509a15480471b7ab",
	"apng cut straight":                    "eb8819bd03545ba6",
	"apng still":                           "509a15480471b7ab",
	"apng straight":                        "f0d5f50012667603",
	"blue-half-2x2.webp":                   "444e3a7e8cc9c076",
	"blue-half-2x2.webp still":             "b8bfe90608bb311d",
	"blue-half-2x2.webp straight":          "cdc1a835a0049a80",
	"bounce.gif":                           "ce7ee5150423bb91",
	"bounce.gif still":                     "c4ed60ecd594759c",
	"bounce.gif straight":                  "7c22af8d8a8be9d7",
	"gif":                                  "003f8d0086c624d3",
	"gif cut":                              "error: gif: reading color table: unexpected EOF",
	"gif cut still":                        "325e7ca4d208b5b4",
	"gif cut straight":                     "error: gif: reading color table: unexpected EOF",
	"gif still":                            "325e7ca4d208b5b4",
	"gif straight":                         "42fa4ae80bdfed8d",
	"green-half-lossy-16x16.webp":          "84e13d5ec0c97ea7",
	"green-half-lossy-16x16.webp still":    "84e13d5ec0c97ea7",
	"green-half-lossy-16x16.webp straight": "377ed2677c0a7988",
	"patches-lossy-80x16.webp":             "f88c8d53ab3582af",
	"patches-lossy-80x16.webp still":       "1726eb1c9e869a48",
	"patches-lossy-80x16.webp straight":    "1726eb1c9e869a48",
	"red-2x2.webp":                         "b73f01dd03ea22b2",
	"red-2x2.webp still":                   "4c04987a4de5591d",
	"red-2x2.webp straight":                "4c04987a4de5591d",
	"spinner.webp":                         "c81661cd8dd4d25f",
	"spinner.webp still":                   "6d383b859f917520",
	"spinner.webp straight":                "d9d2a050729d682f",
	"still.png":                            "8e9d544e28eefb0f",
	"still.png still":                      "cb1b1701855155b6",
	"still.png straight":                   "cb1b1701855155b6",
	"webp":                                 "919b9179fabad625",
	"webp cut":                             "a9dc424e349f5f9d",
	"webp cut still":                       "ab53b5b6a52786ea",
	"webp cut straight":                    "f521492433f8efdf",
	"webp still":                           "ab53b5b6a52786ea",
	"webp straight":                        "f25493c6e9fa82d4",
	"wide.gif":                             "afcc990c9e690322",
	"wide.gif still":                       "2b381de440fe985b",
	"wide.gif straight":                    "b7fe3f59b0788a37",
}

// BenchmarkPlayedFrames decodes animations as the players do, every frame at once.
func BenchmarkPlayedFrames(b *testing.B) {
	for _, name := range []string{"spinner.webp", "bounce.gif"} {
		data, err := os.ReadFile("../../../examples/gallery/assets/" + name)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Decode(data, Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
