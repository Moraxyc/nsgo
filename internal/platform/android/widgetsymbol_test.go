//go:build !(js && wasm) || nsgominiprogram || nsgoharmony

package android

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/sysdigest"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func parseSVG(t *testing.T, doc string) *driver.SVG {
	t.Helper()
	svg, err := driver.ParseSVG([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return svg
}

// TestWidgetDrawingFormat holds a widget symbol's drawing to the operations writeDrawing sends CanvasNode, for every one an SVG records, and to the bytes of its version: an updated app's runtime reads the drawings the version before it wrote until the app runs.
func TestWidgetDrawingFormat(t *testing.T) {
	svg := parseSVG(t, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 32" preserveAspectRatio="xMidYMid slice">
<defs><linearGradient id="l"><stop offset="0" stop-color="#f00"/><stop offset="1" stop-color="#00f"/></linearGradient>
<radialGradient id="r" spreadMethod="reflect"><stop offset="0" stop-color="#0f0"/><stop offset="1" stop-color="#fff"/></radialGradient>
<clipPath id="c" clip-rule="evenodd"><path d="M0 0h20v20z"/></clipPath></defs>
<g fill="#123456" stroke="#654321" stroke-width="2" stroke-linecap="round" stroke-linejoin="bevel" stroke-dasharray="3 1" stroke-dashoffset="1">
<path d="M1 1L5 5Q6 6 7 1C8 2 9 3 10 1A3 2 20 0 1 15 5z" fill-rule="evenodd"/><rect x="1" y="1" width="4" height="4"/><rect width="9" height="9" rx="2"/>
<circle cx="9" cy="9" r="3" opacity=".5"/><ellipse cx="9" cy="9" rx="3" ry="2" transform="rotate(30)"/></g>
<rect width="9" height="9" fill="url(#l)" stroke="url(#r)"/><g clip-path="url(#c)"><line x2="9" y2="9" stroke="#000"/></g></svg>`)
	got, err := driver.EncodeWidgetSVG(svg)
	if err != nil {
		t.Fatal(err)
	}
	d := driver.NewDrawing(nil)
	w, h := svg.Size()
	svg.Draw(d, driver.Size{Width: w, Height: h}, driver.RGB(0xff00ff))
	out := &writer{}
	writeDrawing(out, d, false)
	want := out.buf[4 : 4+binary.BigEndian.Uint32(out.buf)]
	if !bytes.Equal(got[9:], want) {
		t.Errorf("a widget's operations differ from CanvasNode's:\n got %x\nwant %x", got[9:], want)
	}
	// A change of these bytes needs a new driver.WidgetDrawingVersion and WidgetSymbol.VERSION.
	sum := sysdigest.Sum256(got)
	if got := hex.EncodeToString(sum[:8]); driver.WidgetDrawingVersion != 1 || got != "60a802aa9cdeee3a" {
		t.Errorf("version %d encodes as %s: raise the version when the encoding changes, then pin it here", driver.WidgetDrawingVersion, got)
	}
}

// TestWidgetSymbolJava plays a symbol's drawing as a widget does: currentColor takes the color it is given, as each appearance has its own, and the drawing's own colors, black included, stay, as core.Icon draws them. The names package widget publishes without a warning are those that have a character.
func TestWidgetSymbolJava(t *testing.T) {
	testhost.RequireSource(t)
	data, err := driver.EncodeWidgetSVG(parseSVG(t, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 10"><text y="9">text</text>
<rect width="10" height="10" fill="currentColor"/><rect x="10" width="10" height="10" fill="#00f"/><rect x="20" width="10" height="10"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../../../widget/symbol.go")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?s)symbolGlyphs = \[\]string\{(.*?)\n\}`).FindSubmatch(src)
	if list == nil {
		t.Fatal("widget/symbol.go lists no symbolGlyphs")
	}
	var names []string
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(list[1], -1) {
		names = append(names, string(m[1]))
	}
	java, err := os.ReadFile("java/dev/oneo/nsgo/WidgetSymbol.java")
	if err != nil {
		t.Fatal(err)
	}
	var javaNames []string
	for _, m := range regexp.MustCompile(`case "([^"]+)"`).FindAllSubmatch(java, -1) {
		javaNames = append(javaNames, string(m[1]))
	}
	if !slices.Equal(names, javaNames) {
		t.Errorf("package widget's characters are %q, the runtime's %q", names, javaNames)
	}
	in := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	in = append(in, data...)
	in = binary.BigEndian.AppendUint32(in, uint32(len(names)+1))
	for _, name := range append(names, "drop.fill") {
		in = append(binary.BigEndian.AppendUint16(in, uint16(len(name))), name...)
	}
	javaBin, classes := compileCanvasText(t)
	cmd := exec.CommandContext(t.Context(), javaBin, "-Djava.awt.headless=true", "-cp", classes, "dev.oneo.nsgo.WidgetSymbolCheck")
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("java: %v\n%s", err, out)
	}
	want := "40.0x10.0\nffff0000 ff0000ff ff000000 00000000\nff00ff00 ff0000ff ff000000 00000000\nno character: drop.fill"
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("drew\n%s\nwant\n%s", got, want)
	}
}
