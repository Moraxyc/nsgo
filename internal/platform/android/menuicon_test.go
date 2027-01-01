//go:build android || nsgoandroidhost

package android

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A vector icon is drawn at its size on the screen, an encoded one goes as it is, and one from the network is left out.
func TestMenuIconEncodes(t *testing.T) {
	svg := []byte(`<svg viewBox="0 0 24 24"><rect width="12" height="24" fill="currentColor"/></svg>`)
	parsed, err := driver.ParseSVG(svg)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	drawn, err := png.Decode(bytes.NewReader(encodeMenuIcon(driver.MenuIcon{SVG: parsed}, 2.625)))
	if err != nil {
		t.Fatal(err)
	}
	if got := drawn.Bounds().Size(); got != image.Pt(63, 63) {
		t.Errorf("a vector icon is %v at 2.625 pixels a point, want 63 by 63", got)
	}
	for x, want := range map[int]color.NRGBA{10: {A: 0xff}, 50: {}} {
		if got := color.NRGBAModel.Convert(drawn.At(x, 30)); got != want {
			t.Errorf("a vector icon is %v at %d, want %v", got, x, want)
		}
	}
	for name, icon := range map[string]driver.MenuIcon{"Data": {Data: buf.Bytes()}, "Source": {Source: driver.ImageSource{Data: buf.Bytes()}}} {
		if got := encodeMenuIcon(icon, 2); !bytes.Equal(got, buf.Bytes()) {
			t.Errorf("a PNG in %s goes as %d bytes, want its own %d", name, len(got), buf.Len())
		}
	}
	if got := encodeMenuIcon(driver.MenuIcon{Data: svg}, 2); driver.SniffImage(got) != "image/png" {
		t.Errorf("SVG bytes go as %q, want a PNG", driver.SniffImage(got))
	}
	for _, icon := range []driver.MenuIcon{{}, {Data: []byte("junk")}, {Source: driver.ImageSource{URI: "HTTPS://example.com/a.png"}}} {
		if got := encodeMenuIcon(icon, 2); len(got) != 0 {
			t.Errorf("%+v goes as %d bytes, want none", icon, len(got))
		}
	}
}
