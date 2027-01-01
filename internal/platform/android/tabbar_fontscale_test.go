package android

import (
	"strings"
	"testing"
)

// TestTabBarFontScaleJava compiles and runs TabBar.java on the host JVM to
// verify that the bar stays 80 dp at font scale 1.0, grows to fit scaled
// labels at font scale 2.0, resizes labels and reports the new height on live
// configuration changes, keeps the same height with TabLabelHidden, and
// preserves navigation-bar insets alongside scaled heights.
func TestTabBarFontScaleJava(t *testing.T) {
	out := strings.TrimSpace(string(runJavaAlgorithm(t, "tabbar", "TabBarCheck", nil, "TabBar")))
	if out != "ok" {
		t.Fatalf("TabBarCheck output = %q, want ok", out)
	}
}
