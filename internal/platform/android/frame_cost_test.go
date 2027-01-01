package android

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

type splitTestNode uint32

func (n splitTestNode) AnimatedNodeID() uint32 { return uint32(n) }

// TestAndroidFrameCostJavaWiring checks that the Android Java runtime keeps all
// six frame-cost optimizations wired cleanly (lazy TextNode paints, fresh view
// LayoutParams on insert, keyframe frame-rate pacing, persistent CanvasNode
// player with kept paths/ovals/RenderNode prefix split/cached shadow masks,
// BackdropWatch + Ripple + ImageNode animation gating, and memory-trim clearing).
func TestAndroidFrameCostJavaWiring(t *testing.T) {
	testhost.RequireSource(t)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	textNode := read("TextNode.java")
	// TextNode must not eagerly instantiate Paint, Path, or RectF fields.
	eagerInit := regexp.MustCompile(`private\s+(?:final\s+)?(?:Paint|TextPaint|Path|RectF)\s+\w+\s*=\s*new\s+`)
	if m := eagerInit.FindString(textNode); m != "" {
		t.Errorf("TextNode.java still eagerly allocates %q", m)
	}

	view := read("NsgoView.java")
	for _, want := range []string{
		"new LayoutParams(0, 0, Gravity.LEFT | Gravity.TOP)",
		"Protocol.FEAT_KEYFRAME_FRAME_RATE",
		"shouldUpdate(android.view.animation.AnimationUtils.currentAnimationTimeMillis()",
		"NsgoEngine.memoryTrimHook =",
		"CanvasShadows.clearCaches()",
		"BackdropWatch.any()",
		"BackdropWatch.changed(",
		"new Ripple(",
		"effect.contentDirty()",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java missing %q", want)
		}
	}

	engine := read("NsgoEngine.java")
	if !strings.Contains(engine, "memoryTrimHook") {
		t.Error("NsgoEngine.java missing memoryTrimHook in memory trim callbacks")
	}
	if strings.Contains(engine, "android.os.Looper") || strings.Contains(engine, "CanvasShadows") {
		t.Error("NsgoEngine.java must stay decoupled from android.os.Looper and CanvasShadows so JVM pipe tests compile")
	}

	canvas := read("CanvasNode.java")
	for _, want := range []string{
		"new Player(CanvasShadows.UI)",
		"CanvasSplit.analyze(ops, offsets)",
		"drawSplit(",
		"playPrefix(",
		"playSuffix(",
		"stable(",
		"addOval(",
		"maskShadow(",
		"setUseCompositingLayer(",
	} {
		if !strings.Contains(canvas, want) {
			t.Errorf("CanvasNode.java missing %q", want)
		}
	}

	effect := read("ShaderEffect.java")
	for _, want := range []string{
		"contentStale",
		"BackdropWatch",
		"backdropWatch.due(",
		"backdropWatch.taken(",
		"void contentDirty()",
	} {
		if !strings.Contains(effect, want) {
			t.Errorf("ShaderEffect.java missing %q", want)
		}
	}

	image := read("ImageNode.java")
	if !strings.Contains(image, "boolean playsAnimation()") {
		t.Error("ImageNode.java missing playsAnimation()")
	}
}

// TestCanvasShadowsOnJVM runs CanvasShadows.java on the host JVM to verify
// phase rounding, stretchable straight-side bands, shortening, slices, limits
// and 250 ms in-use LRU eviction.
func TestCanvasShadowsOnJVM(t *testing.T) {
	out := runJavaAlgorithm(t, "canvasshadows", "CanvasShadowsCheck", nil, "CanvasShadows")
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("CanvasShadowsCheck output = %q, want ok", out)
	}
}

// TestBackdropWatchOnJVM runs BackdropWatch.java on the host JVM to verify
// bounded/unbounded invalidations, self/descendant filtering, move/resize/matrix
// tracking, scaled ancestors, ripple/animated-image fallbacks and dialog windows.
func TestBackdropWatchOnJVM(t *testing.T) {
	out := runJavaAlgorithm(t, "backdropwatch", "BackdropWatchCheck", nil, "BackdropWatch")
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("BackdropWatchCheck output = %q, want ok", out)
	}
}

// TestAnimatorFramesOnJVM runs Animator.java on the host JVM to verify that
// runs whose consumers are hidden ask for no frames and end at their deadlines.
func TestAnimatorFramesOnJVM(t *testing.T) {
	out := runJavaAlgorithm(t, "animatorframes", "AnimatorFramesCheck", nil, "Animator", "Protocol")
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("AnimatorFramesCheck output = %q, want ok", out)
	}
}

// TestBackdropShareOnJVM holds BackdropShare.java's clusters and cuts to
// driver's over random areas, then counts the captures ShaderEffect.java takes
// for readers that can share one and readers that cannot.
func TestBackdropShareOnJVM(t *testing.T) {
	rnd := rand.New(rand.NewPCG(5411, 1))
	var input writer
	var want []string
	shared := 0
	const cases = 400
	input.u32(cases)
	for range cases {
		scale, maxSide := []float64{1, 1.5, 2, 3}[rnd.IntN(4)], []int{0, 600, 4096}[rnd.IntN(3)]
		areas := make([]driver.BackdropArea, rnd.IntN(7))
		for i := range areas {
			// Mostly whole pixels, some off by a fraction.
			at := func(n int) float64 { return float64(rnd.IntN(n)) / scale }
			r := driver.BackdropRect{X: at(500), Y: at(200), W: at(200), H: at(200)}
			if rnd.IntN(8) == 0 {
				r.X += 0.3
			}
			areas[i] = driver.BackdropArea{Rect: r, PW: int(math.Ceil(r.W * scale)), PH: int(math.Ceil(r.H * scale))}
		}
		input.u64(math.Float64bits(scale))
		input.u32(uint32(maxSide))
		input.u32(uint32(len(areas)))
		for _, a := range areas {
			for _, v := range []float64{a.Rect.X, a.Rect.Y, a.Rect.W, a.Rect.H} {
				input.u64(math.Float64bits(v))
			}
			input.u32(uint32(a.PW))
			input.u32(uint32(a.PH))
		}
		line := "clusters"
		for _, c := range driver.ClusterBackdrops(areas, scale, maxSide) {
			line += fmt.Sprintf(" %v", c)
			shared++
		}
		line += " cut"
		if cut, ok := driver.CutBackdrops(areas, scale, maxSide); ok {
			line += fmt.Sprintf(" %d %d %v", cut.PW, cut.PH, driver.FitsBackdropSlack(areas, cut.PW, cut.PH))
			for _, o := range cut.Offsets {
				line += fmt.Sprintf(" %d %d", o[0], o[1])
			}
		}
		want = append(want, line)
	}
	if shared < cases/8 {
		t.Fatalf("only %d clusters over %d cases", shared, cases)
	}
	want = append(want, "ok")
	got := strings.Split(strings.TrimSpace(string(runJavaAlgorithm(t, "backdropshare", "BackdropShareCheck", input.buf, "BackdropShare", "ShaderEffect"))), "\n")
	if len(got) != len(want) {
		t.Fatalf("Java printed %d lines, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("case %d: Java %q, driver %q", i, got[i], want[i])
		}
	}
}

// TestCanvasSplitAndPathKeyOnJVM encodes real Go driver.Drawings through
// writeDrawing and verifies CanvasSplit.analyze on the host JVM.
func TestCanvasSplitAndPathKeyOnJVM(t *testing.T) {
	type splitCase struct {
		name             string
		drawing          *driver.Drawing
		wantNeedsLayer   bool
		wantPrefixLayer  bool
		wantHasShadow    bool
		wantMaskShadows  bool
		wantSplits       bool
		wantAllowSmall   bool
		wantAllowOversiz bool
	}

	// 1. Plain static drawing: no layer, no shadow, no split.
	plain := driver.NewDrawing(nil)
	plain.SetFillColor(driver.RGB(0x224466)).FillRect(0, 0, 100, 50)

	// 2. Sparkline pattern: static curve + Save + DestinationOut fade + Restore,
	// then animated pulsing dot (splittable, prefixLayered, small allowed, 2048x2048 > 1M px disallowed).
	spark := driver.NewDrawing(nil)
	spark.SetStrokeColor(driver.RGB(0x00aa55)).SetLineWidth(2).
		BeginPath().MoveTo(0, 40).LineTo(40, 20).LineTo(80, 30).Stroke()
	spark.Save().SetComposite(driver.CompositeDestinationOut).
		SetFillColor(driver.RGBA(0, 0.5)).FillRect(0, 0, 20, 50).Restore()
	spark.SetFillColor(driver.RGB(0x00ff88)).BeginPath().
		Arc(80, 30, 4, 0, 2*math.Pi, false).Bind(driver.ArgR, splitTestNode(1)).Fill()

	// 3. Splittable drawing with no composite ops (unlayered prefix -> even 2048x2048 allowed).
	unlayeredSplit := driver.NewDrawing(nil)
	unlayeredSplit.SetFillColor(driver.RGB(0xeeeeee)).FillRect(0, 0, 200, 100)
	unlayeredSplit.SetFillColor(driver.RGB(0xff0000)).BeginPath().
		Arc(50, 50, 8, 0, 2*math.Pi, false).Bind(driver.ArgX, splitTestNode(2)).Fill()

	// 4. Open Save before animated value -> must NOT split.
	openSave := driver.NewDrawing(nil)
	openSave.Save().Translate(10, 10)
	openSave.SetFillColor(driver.RGB(0x112233)).BeginPath().
		Arc(20, 20, 6, 0, 2*math.Pi, false).Bind(driver.ArgX, splitTestNode(3)).Fill()
	openSave.Restore()

	// 5. Unsaved Clip before animated value -> must NOT split.
	unsavedClip := driver.NewDrawing(nil)
	unsavedClip.BeginPath().Rect(0, 0, 100, 100).Clip()
	unsavedClip.SetFillColor(driver.RGB(0x112233)).BeginPath().
		Arc(20, 20, 6, 0, 2*math.Pi, false).Bind(driver.ArgX, splitTestNode(4)).Fill()

	// 6. Suffix has Clear -> must NOT split.
	suffixClear := driver.NewDrawing(nil)
	suffixClear.SetFillColor(driver.RGB(0x112233)).FillRect(0, 0, 100, 100)
	suffixClear.SetFillColor(driver.RGB(0xff0000)).BeginPath().
		Arc(20, 20, 6, 0, 2*math.Pi, false).Bind(driver.ArgX, splitTestNode(5)).Fill()
	suffixClear.Clear(0, 0, 10, 10)

	// 7. Shadowed solid fill only -> hasShadow=true, shadowsFromMasks=true, no split.
	solidShadow := driver.NewDrawing(nil)
	solidShadow.SetShadow(driver.RGBA(0x00ff88, 0.9), 0, 4, 12).
		SetFillColor(driver.RGB(0x00ff88)).BeginPath().RoundRect(10, 10, 30, 80, 6).Fill()

	// 8. Shadowed stroke -> hasShadow=true, shadowsFromMasks=false.
	strokeShadow := driver.NewDrawing(nil)
	strokeShadow.SetShadow(driver.RGBA(0x000000, 0.8), 2, 2, 8).
		SetStrokeColor(driver.RGB(0xffffff)).BeginPath().MoveTo(0, 0).LineTo(50, 50).Stroke()

	// 9. Images that declare a Size before the animated value.
	sizedImages := imageSizeDrawing(driver.Size{Width: 64, Height: 24})
	sizedImages.SetFillColor(driver.RGB(0xff0000)).BeginPath().
		Arc(50, 50, 8, 0, 2*math.Pi, false).Bind(driver.ArgX, splitTestNode(6)).Fill()

	cases := []splitCase{
		{"plain", plain, false, false, false, true, false, false, false},
		{"sparkline", spark, true, true, false, false, true, true, false},
		{"unlayered_split", unlayeredSplit, false, false, false, true, true, true, true},
		{"open_save", openSave, false, false, false, true, false, false, false},
		{"unsaved_clip", unsavedClip, false, false, false, true, false, false, false},
		{"suffix_clear", suffixClear, true, false, false, true, false, false, false},
		{"solid_shadow", solidShadow, false, false, true, true, false, false, false},
		{"stroke_shadow", strokeShadow, false, false, true, false, false, false, false},
		{"sized_images", sizedImages, false, false, false, false, true, true, true},
	}

	var input writer
	input.u32(uint32(len(cases)))
	for _, tc := range cases {
		dw := writer{imageSize: true}
		writeDrawing(&dw, tc.drawing, true)
		opsLen := int(binary.BigEndian.Uint32(dw.buf[:4]))
		ops := dw.buf[4 : 4+opsLen]
		r := reader{buf: dw.buf[4+opsLen:]}
		slotCount := int(r.u32())
		offsets := make([]int32, slotCount)
		for i := range slotCount {
			offsets[i] = int32(r.u32())
			_ = r.byte() // isColor
			_ = r.u32()  // node ID
		}
		input.u32(uint32(len(ops)))
		input.buf = append(input.buf, ops...)
		input.u32(uint32(len(offsets)))
		for _, off := range offsets {
			input.u32(uint32(off))
		}
	}

	out := runJavaAlgorithm(t, "canvassplit", "CanvasSplitCheck", input.buf, "Protocol", "CanvasShadows", "CanvasSplit")
	r := reader{buf: out}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			needsLayer := r.byte() != 0
			prefixLayer := r.byte() != 0
			hasShadow := r.byte() != 0
			maskShadows := r.byte() != 0
			split := int32(r.u32())
			allowSmall := r.byte() != 0
			allowOversize := r.byte() != 0
			if needsLayer != tc.wantNeedsLayer {
				t.Errorf("needsLayer = %v, want %v", needsLayer, tc.wantNeedsLayer)
			}
			if prefixLayer != tc.wantPrefixLayer {
				t.Errorf("prefixLayered = %v, want %v", prefixLayer, tc.wantPrefixLayer)
			}
			if hasShadow != tc.wantHasShadow {
				t.Errorf("hasShadow = %v, want %v", hasShadow, tc.wantHasShadow)
			}
			if maskShadows != tc.wantMaskShadows {
				t.Errorf("shadowsFromMasks = %v, want %v", maskShadows, tc.wantMaskShadows)
			}
			if (split > 0) != tc.wantSplits {
				t.Errorf("split = %d (splits=%v), want splits=%v", split, split > 0, tc.wantSplits)
			}
			if allowSmall != tc.wantAllowSmall {
				t.Errorf("allowsSplit(200,100) = %v, want %v", allowSmall, tc.wantAllowSmall)
			}
			if allowOversize != tc.wantAllowOversiz {
				t.Errorf("allowsSplit(2048,2048) = %v, want %v", allowOversize, tc.wantAllowOversiz)
			}
		})
	}
	if len(r.buf) != 0 {
		t.Fatalf("%d unread bytes in CanvasSplitCheck output", len(r.buf))
	}
}
