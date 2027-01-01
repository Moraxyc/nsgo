package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestImageFadeZeroSkipsAnimation(t *testing.T) {
	testhost.RequireSource(t)
	src, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "ImageNode.java"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	if strings.Contains(text, "DEFAULT_FADE") {
		t.Fatal("ImageNode.java still falls back to DEFAULT_FADE when fadeMillis is 0")
	}
	if !strings.Contains(text, "fade = Math.max(fadeMillis, 0);") {
		t.Fatal("ImageNode.java does not clamp fadeMillis with Math.max(fadeMillis, 0)")
	}
	_, rest, ok := strings.Cut(text, "void showSource(")
	if !ok {
		t.Fatal("ImageNode.java missing showSource")
	}
	body, _, ok := strings.Cut(rest, "\n    }\n")
	if !ok {
		t.Fatal("ImageNode.java showSource body not terminated")
	}
	for _, want := range []string{
		"source.animate().cancel();",
		"if (fade <= 0)",
		"source.setAlpha(1f);",
		"show(placeholder, null);",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("ImageNode.showSource missing %q", want)
		}
	}
}
