package android

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestCanvasTextLanguageCapabilitySync(t *testing.T) {
	testhost.RequireSource(t)

	protoBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`static final int CAP_CANVAS_TEXT_LANGUAGE = (\d+);`).FindStringSubmatch(string(protoBytes)); m == nil || m[1] != strconv.Itoa(capCanvasTextLanguage) {
		t.Fatalf("Protocol.java CAP_CANVAS_TEXT_LANGUAGE = %v, want %d", m, capCanvasTextLanguage)
	}

	viewBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`Protocol\.writeString\(d, first\.shortDatePattern\(formatLocale\)\);\s*(?://[^\n]*\n\s*)*d\.writeByte\([^;]*Protocol\.CAP_CANVAS_TEXT_LANGUAGE`).Match(viewBytes) {
		t.Fatal("NsgoView.java must advertise Protocol.CAP_CANVAS_TEXT_LANGUAGE in the eighth capability byte")
	}

	buildEnv := func(includeEighth bool, eighth byte) byte {
		var w writer
		writeBaseEnvironment(&w, "en-US")
		w.byte(1)
		for range 4 {
			w.str("")
		}
		w.byte(capExtendedMessages)
		w.flags(false)
		w.str("")
		w.byte(0)
		w.byte(capWebSnapshot)
		w.byte(0)
		w.byte(0)
		w.byte(0)
		w.byte(0)
		w.byte(0)
		w.byte(dynamicColorsNone)
		w.str("M/d/yy")
		if includeEighth {
			w.byte(eighth)
		}
		r := reader{buf: w.buf}
		_, got := readEnvironmentEighth(&r)
		return got
	}

	if got := buildEnv(false, 0); got&capCanvasTextLanguage != 0 {
		t.Fatalf("legacy runtime without eighth byte set capCanvasTextLanguage (%08b)", got)
	}
	if got := buildEnv(true, capClipboardWriteResult|capAccessibilityCurrent|capTreeOrder); got&capCanvasTextLanguage != 0 {
		t.Fatalf("runtime without capCanvasTextLanguage set bit (%08b)", got)
	}
	if got := buildEnv(true, capClipboardWriteResult|capAccessibilityCurrent|capTreeOrder|capCanvasTextLanguage); got&capCanvasTextLanguage == 0 {
		t.Fatalf("runtime with capCanvasTextLanguage left bit clear (%08b)", got)
	}
}

func TestWriteDrawingLanguageGatesWireBytes(t *testing.T) {
	d := driver.NewDrawing(nil).
		FillText("骨直。", 10, 45, driver.Font{Size: 36, Weight: 400, Language: "ja"}).
		FillText("骨直。", 10, 95, driver.Font{Size: 36, Weight: 400}).
		StrokeText("骨直。", 10, 145, driver.Font{Size: 36, Weight: 400, Language: "zh-Hans"})

	var legacy, capable, stripped writer
	writeDrawing(&legacy, d, false)
	writeDrawing(&capable, d, true)

	dNoLang := driver.NewDrawing(nil).
		FillText("骨直。", 10, 45, driver.Font{Size: 36, Weight: 400}).
		FillText("骨直。", 10, 95, driver.Font{Size: 36, Weight: 400}).
		StrokeText("骨直。", 10, 145, driver.Font{Size: 36, Weight: 400})
	writeDrawing(&stripped, dNoLang, false)

	if !bytes.Equal(legacy.buf, stripped.buf) {
		t.Fatal("writeDrawing(..., false) differed from legacy language-free encoding")
	}
	// Capable adds 4+len("ja") + 4+len("zh-Hans") = 6 + 11 = 17 bytes.
	if len(capable.buf) != len(legacy.buf)+17 {
		t.Fatalf("capable len = %d, want legacy (%d) + 17", len(capable.buf), len(legacy.buf))
	}
}

func TestCanvasTextLanguageDrawsAndResetsOnJVM(t *testing.T) {
	testhost.RequireSource(t)
	const sample = "骨直。"
	encodeOps := func(d *driver.Drawing) []byte {
		var w writer
		writeDrawing(&w, d, true)
		n := int(binary.BigEndian.Uint32(w.buf[:4]))
		return append([]byte(nil), w.buf[4:4+n]...)
	}
	encodePrepare := func(text, lang string, size driver.Points) []byte {
		var w writer
		at := driver.AttributedText{
			Text:  text,
			Style: driver.TextStyle{Font: driver.Font{Size: size, Weight: 400, Language: lang}, Color: driver.RGB(0x111111)},
		}
		writeTextPrepare(&w, &at, 0)
		return w.buf
	}

	var input writer
	for _, prep := range [][]byte{
		encodePrepare(sample, "ja", 36),
		encodePrepare(sample, "zh-Hans", 36),
		encodePrepare("한국어 텍스트", "ko_KR", 24),
	} {
		input.u32(uint32(len(prep)))
		input.buf = append(input.buf, prep...)
	}

	// 1. Combined drawing: "ja", "" (empty reset immediately after "ja"), "zh-Hans" + end markers.
	combined := driver.NewDrawing(nil).
		SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, 220, 200).
		SetFillColor(driver.RGB(0x111111)).
		FillText(sample, 10, 45, driver.Font{Size: 36, Weight: 400, Language: "ja"}).
		FillText(sample, 10, 105, driver.Font{Size: 36, Weight: 400}).
		FillText(sample, 10, 165, driver.Font{Size: 36, Weight: 400, Language: "zh-Hans"}).
		SetFillColor(driver.RGB(0x00aa44)).
		FillRect(122, 12, 2, 40).
		FillRect(122, 132, 2, 40)
	combinedOps := encodeOps(combined)
	input.u32(220)
	input.u32(200)
	input.u32(uint32(len(combinedOps)))
	input.buf = append(input.buf, combinedOps...)

	// 2. Per-mode drawings covering filled, stroked, gradient (fill & stroke), shadowed,
	// geometric-precision outlines, and those beside color glyphs.
	grad := driver.CanvasLinear(10, 0, 130, 0,
		driver.GradientStop{Offset: 0, Color: driver.RGB(0x1133bb)},
		driver.GradientStop{Offset: 1, Color: driver.RGB(0xdd2244)},
	)
	type modeSpec struct {
		name                   string
		stroke, gradient, shad bool
		outline, emoji         bool
		build                  func() *driver.Drawing
	}
	threeLines := func(text string, setup func(*driver.Drawing), drawLine func(*driver.Drawing, string, float32, driver.Font)) *driver.Drawing {
		d := driver.NewDrawing(nil)
		setup(d)
		drawLine(d, text, 45, driver.Font{Size: 36, Weight: 400, Language: "ja"})
		drawLine(d, text, 105, driver.Font{Size: 36, Weight: 400})
		drawLine(d, text, 165, driver.Font{Size: 36, Weight: 400, Language: "zh-Hans"})
		return d
	}
	modes := []modeSpec{
		{
			name: "filled",
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) { d.SetFillColor(driver.RGB(0x111111)) },
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.FillText(s, 10, y, f) })
			},
		},
		{
			name: "stroked", stroke: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) { d.SetStrokeColor(driver.RGB(0x111111)).SetLineWidth(1.5) },
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.StrokeText(s, 10, y, f) })
			},
		},
		{
			name: "gradient_fill", gradient: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) { d.SetFillGradient(grad) },
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.FillText(s, 10, y, f) })
			},
		},
		{
			name: "gradient_stroke", stroke: true, gradient: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) { d.SetStrokeGradient(grad).SetLineWidth(1.5) },
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.StrokeText(s, 10, y, f) })
			},
		},
		{
			name: "shadowed", shad: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) {
						d.SetFillColor(driver.RGB(0x111111)).SetShadow(driver.RGBA(0x2266cc, 0.8), 4, 4, 6)
					},
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.FillText(s, 10, y, f) })
			},
		},
		{
			name: "geometric_outline", outline: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) {
						d.SetFillColor(driver.RGB(0x111111)).SetTextRendering(driver.TextRenderingGeometricPrecision)
					},
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.FillText(s, 10, y, f) })
			},
		},
		{
			name: "geometric_outline_stroked_gradient_shadow", stroke: true, gradient: true, shad: true, outline: true,
			build: func() *driver.Drawing {
				return threeLines(sample,
					func(d *driver.Drawing) {
						d.SetStrokeGradient(grad).SetLineWidth(1.5).
							SetShadow(driver.RGBA(0x2266cc, 0.8), 3, 3, 5).
							SetTextRendering(driver.TextRenderingGeometricPrecision)
					},
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.StrokeText(s, 10, y, f) })
			},
		},
		{
			name: "geometric_beside_emoji_stroked_gradient_shadow", stroke: true, gradient: true, shad: true, outline: true, emoji: true,
			build: func() *driver.Drawing {
				return threeLines(sample+"😀",
					func(d *driver.Drawing) {
						d.SetStrokeGradient(grad).SetLineWidth(1.5).
							SetShadow(driver.RGBA(0x2266cc, 0.8), 3, 3, 5).
							SetTextRendering(driver.TextRenderingGeometricPrecision)
					},
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.StrokeText(s, 10, y, f) })
			},
		},
		{
			name: "geometric_beside_emoji", outline: true, emoji: true,
			build: func() *driver.Drawing {
				return threeLines(sample+"😀",
					func(d *driver.Drawing) {
						d.SetFillColor(driver.RGB(0x111111)).SetTextRendering(driver.TextRenderingGeometricPrecision)
					},
					func(d *driver.Drawing, s string, y float32, f driver.Font) { d.FillText(s, 10, y, f) })
			},
		},
	}

	input.u32(uint32(len(modes)))
	for _, m := range modes {
		input.str(m.name)
		b2u8 := func(v bool) byte {
			if v {
				return 1
			}
			return 0
		}
		input.byte(b2u8(m.stroke))
		input.byte(b2u8(m.gradient))
		input.byte(b2u8(m.shad))
		input.byte(b2u8(m.outline))
		input.byte(b2u8(m.emoji))
		ops := encodeOps(m.build())
		input.u32(uint32(len(ops)))
		input.buf = append(input.buf, ops...)
	}

	// 3. Korean keep-all op (with underscore tag normalized to ko-KR-u-lw-keepall).
	koOps := encodeOps(driver.NewDrawing(nil).
		FillText("한국어 텍스트", 10, 40, driver.Font{Size: 24, Weight: 400, Language: "ko_KR"}))
	input.u32(uint32(len(koOps)))
	input.buf = append(input.buf, koOps...)

	// 4. Splittable animated drawing with Font.Language text in static prefix and animated suffix.
	splitD := driver.NewDrawing(nil).
		SetFillColor(driver.RGB(0x111111)).
		FillText(sample, 10, 40, driver.Font{Size: 28, Weight: 400, Language: "ja"}).
		FillText(sample, 10, 80, driver.Font{Size: 28, Weight: 400, Language: "zh-Hans"}).
		Bind(driver.ArgX, splitTestNode(1))
	var splitW writer
	writeDrawing(&splitW, splitD, true)
	splitOpsLen := int(binary.BigEndian.Uint32(splitW.buf[:4]))
	splitOps := splitW.buf[4 : 4+splitOpsLen]
	slotR := reader{buf: splitW.buf[4+splitOpsLen:]}
	if slots := slotR.u32(); slots != 1 {
		t.Fatalf("split slots = %d, want 1", slots)
	}
	animOffset := slotR.u32()
	input.u32(uint32(len(splitOps)))
	input.buf = append(input.buf, splitOps...)
	input.u32(animOffset)

	java, classes := compileCanvasText(t)
	cmd := exec.CommandContext(t.Context(), java, "-Djava.awt.headless=true", "-cp", classes, "dev.oneo.nsgo.CanvasTextLanguageCheck")
	cmd.Stdin = bytes.NewReader(input.buf)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("CanvasTextLanguageCheck: %v\n%s", err, &stderr)
	}
	if len(out) != 1 {
		t.Fatalf("unexpected JVM output len = %d", len(out))
	}
	if out[0] == 0 {
		t.Log("host JVM lacks distinct ja and zh-Hans CJK fonts; verified Paint.setTextLocale, reset, modes, MeasureText parity and CanvasSplit")
	}
}

// compileCanvasText compiles CanvasNode and what it uses with
// testdata/canvastextlang, which takes the stand-ins it does not override
// from testdata/hiddenspan, and returns the java to run its checks with and
// their class path.
func compileCanvasText(t *testing.T) (java, classes string) {
	t.Helper()
	javac, java := androidJDK(t)
	classes = t.TempDir()
	args := []string{"-encoding", "UTF-8", "-d", classes}
	for _, src := range []string{
		"Protocol", "FontFallback", "Text", "VerticalText", "LineBoxes", "LineWrap", "CanvasNode", "CanvasSplit",
		"CanvasPart", "CanvasShadows", "CanvasDamage", "CanvasImages",
		"Accessibility", "RasterScale", "WidgetSymbol",
	} {
		args = append(args, filepath.Join("java", "dev", "oneo", "nsgo", src+".java"))
	}
	overridden := map[string]bool{}
	fixtureDir := filepath.Join("testdata", "canvastextlang")
	if err := filepath.WalkDir(fixtureDir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".java") {
			rel, rerr := filepath.Rel(fixtureDir, path)
			if rerr != nil {
				return rerr
			}
			overridden[filepath.ToSlash(rel)] = true
			args = append(args, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	baseDir := filepath.Join("testdata", "hiddenspan")
	if err := filepath.WalkDir(baseDir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".java") {
			rel, rerr := filepath.Rel(baseDir, path)
			if rerr != nil {
				return rerr
			}
			slash := filepath.ToSlash(rel)
			if overridden[slash] || strings.HasPrefix(slash, "dev/oneo/nsgo/") && slash != "dev/oneo/nsgo/BrokenText.java" {
				return nil
			}
			args = append(args, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	return java, classes
}
