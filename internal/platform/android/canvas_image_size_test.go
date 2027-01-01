package android

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os/exec"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// imageSizeDrawing draws an image through each op that takes one, whole and in part, then a rectangle.
func imageSizeDrawing(size driver.Size) *driver.Drawing {
	src := driver.ImageSource{URI: "asset:a.png", Size: size}
	at := func(u, v driver.Points) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: u, Y: v}, TexCoord: driver.Point{X: u, Y: v}}
	}
	return driver.NewDrawing(nil).
		DrawImage(src, 4, 4).
		DrawTintedImageFrom(src, driver.RGB(0xff0000), 16, 12, 32, 9, 4, 40, 64, 27).
		DrawVertices(src, []driver.CanvasVertex{at(16, 12), at(48, 12), at(16, 21)}).
		DrawAtlas(src, []driver.AtlasSprite{{
			Rect:      driver.Bounds{Origin: driver.Point{X: 16, Y: 12}, Size: driver.Size{Width: 32, Height: 9}},
			Transform: driver.AtlasTransform{A: 1, D: 1},
		}}).
		FillRect(0, 0, 10, 10)
}

func imageSizeOps(d *driver.Drawing, sized bool) []byte {
	w := writer{imageSize: sized}
	writeDrawing(&w, d, true)
	return w.buf[4 : 4+binary.BigEndian.Uint32(w.buf)]
}

// The bytes imageSizeDrawing wrote before featImageSize, whatever size its image declared.
const imageSizeLegacyOps = "250000000b61737365743a612e706e673f800000408000004080000000000000000000000000000000000000000000000000000000250000000b61737365743a612e706e673f80000040800000422000004280000041d800004180000041400000420000004110000002ff0000ff280000000b61737365743a612e706e670000000003418000004140000041800000414000000000000042400000414000004240000041400000000000004180000041a800004180000041a8000000000000290000000b61737365743a612e706e670000000001418000004140000042000000411000003f80000000000000000000003f800000000000000000000000000000060c00000000000000004120000041200000100006"

// TestCanvasImageSizeWire checks that an image without a Size, or any image for a runtime built before featImageSize, is written as it was before the feature, and that a Size follows the flags of each op otherwise.
func TestCanvasImageSizeWire(t *testing.T) {
	size := driver.Size{Width: 64, Height: 24}
	legacy, err := hex.DecodeString(imageSizeLegacyOps)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		size  driver.Size
		sized bool
	}{
		{"no Size, old runtime", driver.Size{}, false},
		{"no Size, new runtime", driver.Size{}, true},
		{"invalid Size, new runtime", driver.Size{Width: 64}, true},
		{"Size, old runtime", size, false},
	} {
		if got := imageSizeOps(imageSizeDrawing(c.size), c.sized); !bytes.Equal(got, legacy) {
			t.Errorf("%s: wrote\n%x, want\n%x", c.name, got, legacy)
		}
	}
	if got := len(imageSizeOps(imageSizeDrawing(size), true)); got != len(legacy)+4*8 {
		t.Errorf("four sized images wrote %d bytes, want %d and 8 more each", got, len(legacy))
	}
	off := driver.ImageSource{Size: size, Offscreen: &driver.OffscreenCanvas{ID: 1, Version: 1, Size: size, Scale: 1}}
	d := driver.NewDrawing(nil).DrawImage(off, 0, 0)
	if !bytes.Equal(imageSizeOps(d, true), imageSizeOps(d, false)) {
		t.Error("an offscreen drawing's own size was written")
	}
}

// TestCanvasImageSizeNegotiates checks that Go writes sizes only when both sides know them.
func TestCanvasImageSizeNegotiates(t *testing.T) {
	const before = supportedProtocolFeatures &^ featImageSize
	for _, c := range []struct {
		name     string
		goes     uint64
		java     uint64
		version  uint32
		wantSize bool
	}{
		{"both new", supportedProtocolFeatures, supportedProtocolFeatures, 2, true},
		{"old runtime, new Go", supportedProtocolFeatures, before, 2, false},
		{"new runtime, old Go", before, supportedProtocolFeatures, 2, false},
		{"version 1 runtime", supportedProtocolFeatures, supportedProtocolFeatures, 1, false},
	} {
		reply, err := negotiateHandshake(2, 1, c.goes, handshakeRequest{ProtocolVersion: c.version, MinSupportedVersion: 1, Features: c.java})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := reply.NegotiatedFeatures&featImageSize != 0; got != c.wantSize {
			t.Errorf("%s: sizes negotiated %v, want %v", c.name, got, c.wantSize)
		}
		if got, want := reply.NegotiatedFeatures&before, c.goes&c.java&before; c.version == 2 && got != want {
			t.Errorf("%s: the other features are %#x, want %#x", c.name, got, want)
		}
	}
}

// TestCanvasImageSizeJava plays the drawing in CanvasNode: a Size scales each side by its own axis, and the bytes an older Go writes play by the image's pixels.
func TestCanvasImageSizeJava(t *testing.T) {
	var input bytes.Buffer
	str := func(b []byte) {
		binary.Write(&input, binary.BigEndian, uint32(len(b)))
		input.Write(b)
	}
	src := driver.ImageSource{URI: "asset:a.png"}
	str([]byte(src.Key()))
	legacy, err := hex.DecodeString(imageSizeLegacyOps)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		ops  []byte
		want string
	}{
		{"old Go", legacy, "whole>8x8;16,12,48,21>64x27;16 12 48 12 16 21 ;16,12,48,21>32x9;"},
		{"Size", imageSizeOps(imageSizeDrawing(driver.Size{Width: 64, Height: 24}), true), "whole>64x24;2,4,6,7>64x27;2 4 6 4 2 7 ;2,4,6,7>32x9;"},
	}
	binary.Write(&input, binary.BigEndian, uint32(len(cases)))
	for _, c := range cases {
		str(c.ops)
	}
	java, classes := compileCanvasText(t)
	cmd := exec.CommandContext(t.Context(), java, "-Djava.awt.headless=true", "-cp", classes, "dev.oneo.nsgo.CanvasImageSizeCheck")
	cmd.Stdin = &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("CanvasImageSizeCheck: %v\n%s", err, &stderr)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("CanvasImageSizeCheck printed %q", lines)
	}
	for i, c := range cases {
		if want := c.want + "1"; lines[i] != want {
			t.Errorf("%s: drew %q, want %q", c.name, lines[i], want)
		}
	}
}
