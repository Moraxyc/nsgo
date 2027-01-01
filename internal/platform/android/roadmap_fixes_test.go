package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestAndroidRoadmapFixesJavaWiring verifies that all twelve 0.10.0 Android
// roadmap fixes remain wired across the Java runtime sources while keeping
// NsgoEngine.java free of Android UI imports so JVM pipe harnesses compile.
func TestAndroidRoadmapFixesJavaWiring(t *testing.T) {
	testhost.RequireSource(t)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// 1. Border pixel snapping.
	look := read("Look.java")
	if !strings.Contains(look, "static float snapWidth(float px)") {
		t.Error("Look.java missing snapWidth")
	}

	// 2. Mask image across decorated views.
	box := read("Box.java")
	for _, want := range []string{"box.look.mask", "PorterDuff.Mode.DST_IN", "drawMask(", "getDrawingRect("} {
		if !strings.Contains(box, want) {
			t.Errorf("Box.java missing %q", want)
		}
	}

	// 3. PointerEvents on scroll views, leaf views, modals, and covered hit slop.
	edges := read("ScrollEdges.java")
	for _, want := range []string{"POINTER_EVENTS_NONE", "POINTER_EVENTS_BOX_ONLY", "POINTER_EVENTS_BOX_NONE"} {
		if !strings.Contains(edges, want) {
			t.Errorf("ScrollEdges.java missing %q", want)
		}
	}
	scrolling := read("Scrolling.java")
	for _, want := range []string{"boolean boxNone()", "void scrollTouch(MotionEvent e, boolean scrolled)", "ownDown"} {
		if !strings.Contains(scrolling, want) {
			t.Errorf("Scrolling.java missing %q", want)
		}
	}

	// 4. HeaderBackgroundOnScroll.
	header := read("Header.java")
	for _, want := range []string{"backgroundOnScroll", "Protocol.flag(flags2, 2)", "boolean followsScroll()", "void detach()"} {
		if !strings.Contains(header, want) {
			t.Errorf("Header.java missing %q", want)
		}
	}

	// 5. Numeric keyboard locale decimal comma.
	inputField := read("InputField.java")
	for _, want := range []string{"applyInputType(", "new NumberKeys("} {
		if !strings.Contains(inputField, want) {
			t.Errorf("InputField.java missing %q", want)
		}
	}

	// 6. WebView HTML fullscreen.
	webNode := read("WebNode.java")
	for _, want := range []string{"onShowCustomView(", "onHideCustomView(", "void leaveFullScreen(", "void fullScreen(boolean active)", "boolean hasFullScreenWeb()"} {
		if !strings.Contains(webNode, want) {
			t.Errorf("WebNode.java missing %q", want)
		}
	}

	// 7. Variable fonts.
	text := read("Text.java")
	for _, want := range []string{"minWeight", "maxWeight", "FontFallback.mergeWeightVariation(", "f.variable()"} {
		if !strings.Contains(text, want) {
			t.Errorf("Text.java missing %q", want)
		}
	}

	// 8. Incoming share subject + history-relaunch guard.
	share := read("IncomingShare.java")
	for _, want := range []string{"FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY", "Intent.EXTRA_SUBJECT", "cleanSubject(", `"Subject"`} {
		if !strings.Contains(share, want) {
			t.Errorf("IncomingShare.java missing %q", want)
		}
	}

	// 9. NsgoView wiring across all features.
	view := read("NsgoView.java")
	for _, want := range []string{
		"Look.snapWidth(",
		"Protocol.FEAT_MASK_IMAGE",
		"Protocol.FEAT_MODAL_BACK_PREVIEW",
		"SoundEffectConstants.CLICK",
		"childTakesTouch(",
		"fullScreenWeb",
		"leaveWebFullScreen()",
		"previewModal(",
		"readAssetWeightRange(",
		"handleScrollTouch(",
		"drawNavDepth(",
		"NavDepth.amount(",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java missing %q", want)
		}
	}

	// Keep NsgoEngine.java free of Android UI imports.
	engine := read("NsgoEngine.java")
	if strings.Contains(engine, "import android.view.") || strings.Contains(engine, "import android.widget.") {
		t.Error("NsgoEngine.java must not import android.view.* or android.widget.*")
	}
}

// TestAndroidRoadmapFixesJVM runs pure-Java checks for NumericChars,
// ModalBackPreview, NavDepth, HeaderLayout (5-arg backgroundColor + isScrolled),
// and FontFallback (readWeightRange + mergeWeightVariation) on the host JVM.
func TestAndroidRoadmapFixesJVM(t *testing.T) {
	javac, java := androidJDK(t)
	dir := t.TempDir()
	args := []string{
		"-d", dir,
		filepath.Join("java", "dev", "oneo", "nsgo", "NumericChars.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "ModalBackPreview.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "NavDepth.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "HeaderLayout.java"),
		filepath.Join("java", "dev", "oneo", "nsgo", "FontFallback.java"),
		filepath.Join("testdata", "RoadmapFixesCheck.java"),
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), java, "-cp", dir, "dev.oneo.nsgo.RoadmapFixesCheck").CombinedOutput(); err != nil {
		t.Fatalf("RoadmapFixesCheck: %v\n%s", err, out)
	}
}

// TestBoxMaskAndSnapWidthJava verifies Look.snapWidth and Box.begin/end
// maskImage DST_IN compositing against the testdata/box JVM stubs.
func TestBoxMaskAndSnapWidthJava(t *testing.T) {
	out := runJavaAlgorithm(t, "box", "BoxMaskCheck", nil, "Protocol", "Animator", "Shape", "Look", "Box", "BackgroundClipText")
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("BoxMaskCheck output = %q, want ok", out)
	}
}

// TestWebNodeFullScreenJava verifies WebNode HTML fullscreen enter, duplicate
// refusal, Back exit, page-initiated hide, system bar restoration, and renderer
// death cleanup on the JVM against testdata/weberror stubs.
func TestWebNodeFullScreenJava(t *testing.T) {
	out := runJavaAlgorithm(t, "weberror", "WebFullScreenCheck", nil, "WebNode", "WebMedia", "WebDownload", "Protocol", "NativeStateStore")
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("WebFullScreenCheck output = %q, want ok", out)
	}
}
