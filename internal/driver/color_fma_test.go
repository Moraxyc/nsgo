package driver

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// fmaInstruction matches arm64's fused multiply-add and multiply-subtract instructions in go tool objdump's output.
var fmaInstruction = regexp.MustCompile(`\bFN?M(ADD|SUB)[SD]\b`)

// TestColorHelpersEmitNoFusedMultiplyAdd builds testdata/fmaprobe on arm64 and fails when a color helper, a color-space conversion of internal/colorspace (#5914), a keyframe animation's step or an easing curve (#6021), or a function RGBA, Faded, WithAlpha, Mix or a conversion is inlined into, holds a fused multiply-add. The Go specification lets a compiler fuse x*y + z unless an explicit conversion rounds the product, and arm64's compiler does, so a fused helper can round differently from amd64 and puts the instruction into every caller it is inlined into, which packages that guard their own code against fused multiply-adds for cross-architecture determinism then fail on (#5297).
func TestColorHelpersEmitNoFusedMultiplyAdd(t *testing.T) {
	if runtime.GOARCH != "arm64" {
		t.Skip("fused multiply-adds are checked in arm64 code")
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		t.Skip("the go tool is not on the device")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on PATH")
	}
	exe := filepath.Join(t.TempDir(), "fmaprobe")
	if _, err := fullmatrix.Inputs("", nil, "./testdata/fmaprobe"); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(goTool, "build", "-o", exe, "./testdata/fmaprobe").CombinedOutput(); err != nil {
		t.Fatalf("go build ./testdata/fmaprobe: %v\n%s", err, out)
	}
	out, err := exec.Command(goTool, "tool", "objdump", "-s", `^main\.probe|/internal/geometry\.(RGBA|Color\.Faded|ColorWithAlpha|MixColors|ResolveColor|fadeColor|PackColor|mixScaled)$|/internal/driver\.(KeyframeAnimation\.At(\.func\d+)?|Curve\.At(\.func\d+)?)$|/internal/colorspace\.`, exe).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool objdump: %v\n%s", err, out)
	}
	seen := map[string]bool{}
	var current string
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(line, "TEXT "); ok {
			current, _, _ = strings.Cut(name, " ")
			current = strings.TrimSuffix(current[strings.LastIndex(current, "/")+1:], "(SB)")
			seen[current] = true
			continue
		}
		if fmaInstruction.MatchString(line) {
			t.Errorf("%s: fused multiply-add %s", current, strings.TrimSpace(line))
		}
	}
	for _, s := range []string{"main.probeRGBA", "main.probeFaded", "main.probeWithAlpha", "main.probeMix", "geometry.MixColors", "geometry.ResolveColor",
		"main.probeLinearize", "main.probeDelinearize", "main.probeLuminance", "main.probeOKLab", "main.probeLabRGB", "main.probeLCh", "main.probeLChLab", "main.probeLChRGB", "main.probeHCT", "main.probeHCTRGB", "main.probeLstar",
		"colorspace.newViewingConditions", "colorspace.findByJ", "colorspace.bisectToLimit",
		"main.probeKeyframe", "main.probeCurve", "driver.KeyframeAnimation.At", "driver.Curve.At"} {
		if !seen[s] {
			t.Errorf("go tool objdump found no %s in the probe; found %v", s, seen)
		}
	}
}
