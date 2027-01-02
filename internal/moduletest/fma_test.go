package moduletest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// fusedMultiplyAdd matches arm64's fused multiply-add and multiply-subtract instructions in go tool objdump's output.
var fusedMultiplyAdd = regexp.MustCompile(`\bFN?M(ADD|SUB)[SD]\b`)

// fmaFree lists, by package, functions whose results must match across architectures and that internal/driver's and base/plot's probes do not disassemble: core's color schemes, base's HSB and HSL conversions, the terminal's contrast adjustment and the macOS scroll indicator's grays (#6021), and the colors, alphas and gradient stops of core, internal/geometry, internal/driver, base/textview and the platforms' backends (#6079), and everything in the two CPU rasterizers, svgdecode and canvasmesh, with the geometry internal/driver makes of an SVG's shapes (#6163). Each is compiled for arm64 and goos, the package's own target, or darwin for shared code and for the iOS backend, whose own target needs Xcode's SDK.
var fmaFree = []struct {
	goos, pkg, funcs string
	want             []string
}{
	{"darwin", "core", `OKLCHScheme\.Map|HCTScheme\.Map|\(\*AnchorScheme\)\.(Map|solve)|labDistance|solveLinear|withAlpha|relativeLuminance`, []string{"core.OKLCHScheme.Map", "core.HCTScheme.Map", "core.(*AnchorScheme).Map", "core.labDistance", "core.solveLinear", "core.withAlpha", "core.relativeLuminance"}},
	{"darwin", "base", `hueOf|rgbToHSB|hsbToRGB|rgbToHSL|hslToRGB`, []string{"base.hsbToRGB", "base.rgbToHSL", "base.hslToRGB"}},
	{"darwin", "base/terminal", `compositeColor|minimumContrast`, []string{"terminal.compositeColor", "terminal.minimumContrast"}},
	{"darwin", "base/textview", `hslToRGB|\(\*fader\)\.alpha`, []string{"textview.hslToRGB", "textview.(*fader).alpha"}},
	{"darwin", "internal/geometry", `cssHSL`, []string{"geometry.cssHSL"}},
	{"darwin", "internal/driver", `lerpColor|\(\*CanvasGradient\)\.(At|average)|ColorMatrix\.Then|Filter\.Matrix|repeatStops|bisect|\(\*ScrollEdge\)\.softStops|FadeStops|decodeCompressedBlock|svgAlpha|svgFit|svgMatrix\.(mul|apply)|\(\*svgParser\)\.(gradientWith|length|paint|paintMarker|emitPath)|svgBounds|quadAt|cubicAt|quadExtrema|cubicExtrema|appendCorner|appendSVGArc|appendPathData`, []string{"driver.lerpColor", "driver.(*CanvasGradient).At", "driver.(*CanvasGradient).average", "driver.ColorMatrix.Then", "driver.Filter.Matrix", "driver.repeatStops", "driver.bisect", "driver.(*ScrollEdge).softStops", "driver.FadeStops", "driver.decodeCompressedBlock", "driver.svgAlpha", "driver.svgFit", "driver.svgMatrix.mul", "driver.svgBounds", "driver.(*svgParser).gradientWith", "driver.(*svgParser).paint", "driver.(*svgParser).emitPath", "driver.appendCorner", "driver.appendSVGArc", "driver.appendPathData"}},
	{"darwin", "internal/platform/apple", `FadeImage`, []string{"apple.FadeImage"}},
	{"darwin", "internal/platform/macos", `gray|packSRGBColor|packSRGBOpaque|\(\*surface\)\.pickScreenColor`, []string{"macos.gray", "macos.packSRGBColor", "macos.packSRGBOpaque", "macos.(*surface).pickScreenColor.func1"}},
	{"darwin", "internal/platform/canvasmesh", `.+`, []string{"canvasmesh.tintPixel", "canvasmesh.Visible", "canvasmesh.Fit", "canvasmesh.Target.Pixels", "canvasmesh.spanOf", "canvasmesh.Map", "canvasmesh.unmap", "canvasmesh.setup", "canvasmesh.edge.clipRow", "canvasmesh.(*triangle).draw", "canvasmesh.(*triangle).drawWide"}},
	{"darwin", "internal/platform/svgdecode", `.+`, []string{"svgdecode.FitPremultiplied", "svgdecode.(*rasterizer).fill", "svgdecode.(*rasterizer).stroke", "svgdecode.(*player).flatten", "svgdecode.(*player).ellipseArc", "svgdecode.(*player).cover.func1", "svgdecode.(*source).at", "svgdecode.radialOffset"}},
	{"darwin", "internal/platform/ios", `packTint`, []string{"ios.packTint"}},
	{"android", "internal/platform/android", `tonalPalette\.tone|toLab|fromLab`, []string{"android.tonalPalette.tone", "android.toLab", "android.fromLab"}},
	{"linux", "internal/platform/linux", `portalAccentFromRGB|portalColorFromRGB`, []string{"linux.portalAccentFromRGB", "linux.portalColorFromRGB"}},
}

// TestColorMathEmitsNoFusedMultiplyAdd compiles each package of fmaFree for arm64, disassembles its functions, their closures included, and fails when one holds a fused multiply-add. The Go specification lets a compiler fuse x*y + z unless an explicit conversion rounds the product, and arm64's compiler does, so a fused color channel or lerp rounds differently from amd64 and can flip a rounded channel between architectures. Cross-compiling lets the check run on any machine that builds the target, CI's link tests included.
func TestColorMathEmitsNoFusedMultiplyAdd(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, c := range fmaFree {
		t.Run(c.pkg, func(t *testing.T) {
			if !fullmatrix.Builds(c.goos, "arm64", "") {
				t.Skipf("this run does not build %s/arm64; %s names what it builds", c.goos, fullmatrix.Env)
			}
			archive := filepath.Join(t.TempDir(), "pkg.a")
			build := exec.Command("go", "build", "-buildvcs=false", "-o", archive, "./"+c.pkg)
			build.Dir = moduleRoot
			build.Env = append(os.Environ(), "GOOS="+c.goos, "GOARCH=arm64", "CGO_ENABLED=0")
			if _, err := fullmatrix.Inputs(build.Dir, build.Env, "./"+c.pkg); err != nil {
				t.Fatal(err)
			}
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build ./%s: %v\n%s", c.pkg, err, out)
			}
			pattern := `^github\.com/nsgo-dev/nsgo/` + regexp.QuoteMeta(c.pkg) + `\.(` + c.funcs + `)(\.[\w.]+)?$`
			out, err := exec.Command("go", "tool", "objdump", "-s", pattern, archive).CombinedOutput()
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
				if fusedMultiplyAdd.MatchString(line) {
					t.Errorf("%s: fused multiply-add %s", current, strings.TrimSpace(line))
				}
			}
			for _, s := range c.want {
				if !seen[s] {
					t.Errorf("go tool objdump found no %s in ./%s; found %v", s, c.pkg, seen)
				}
			}
		})
	}
}
