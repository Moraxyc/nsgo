package android

import (
	"bytes"
	"encoding/binary"
	"os/exec"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestCanvasAtlasAsOneJava plays atlases of two sprites in CanvasNode: under an operator that clears around what is drawn they share one layer, and under a shadow or another operator they are drawn as ever (#7134).
func TestCanvasAtlasAsOneJava(t *testing.T) {
	src := driver.ImageSource{URI: "asset:a.png"}
	tile := driver.Bounds{Size: driver.Size{Width: 8, Height: 8}}
	atlas := func(d *driver.Drawing) []byte {
		d.DrawAtlas(src, []driver.AtlasSprite{{Rect: tile, Transform: driver.AtlasTransform{A: 1, D: 1}}, {Rect: tile, Transform: driver.AtlasTransform{A: 1, D: 1, TX: 20}}})
		return imageSizeOps(d, true)
	}
	type play struct {
		name string
		ops  []byte
		want string
	}
	cases := []play{
		{"source-over", atlas(driver.NewDrawing(nil)), "ii"},
		{"multiply", atlas(driver.NewDrawing(nil).SetComposite(driver.CompositeMultiply)), "ii"},
		{"copy with a shadow", atlas(driver.NewDrawing(nil).SetShadow(driver.RGB(0), 2, 2, 2).SetComposite(driver.CompositeCopy)), "(i)(i)"},
	}
	for _, op := range []driver.CompositeOp{driver.CompositeCopy, driver.CompositeSourceIn, driver.CompositeSourceOut, driver.CompositeDestinationIn, driver.CompositeDestinationAtop} {
		cases = append(cases, play{op.Name(), atlas(driver.NewDrawing(nil).SetComposite(op)), "(ii)"})
	}
	var input bytes.Buffer
	str := func(b []byte) {
		binary.Write(&input, binary.BigEndian, uint32(len(b)))
		input.Write(b)
	}
	str([]byte(src.Key()))
	binary.Write(&input, binary.BigEndian, uint32(len(cases)))
	for _, c := range cases {
		str(c.ops)
	}
	java, classes := compileCanvasText(t)
	cmd := exec.CommandContext(t.Context(), java, "-Djava.awt.headless=true", "-cp", classes, "dev.oneo.nsgo.CanvasAtlasAsOneCheck")
	cmd.Stdin = &input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("CanvasAtlasAsOneCheck: %v\n%s", err, &stderr)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("CanvasAtlasAsOneCheck printed %q", lines)
	}
	for i, c := range cases {
		// A mesh of the sprites is as good as an image for each.
		if got := strings.ReplaceAll(lines[i], "m", "ii"); got != c.want {
			t.Errorf("%s: drew %q, want %q", c.name, got, c.want)
		}
	}
}
