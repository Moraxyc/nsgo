package android

import (
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPixelBuffersStartTheirArrays runs PixelFrame against bitmaps that refuse, as Android 9 does by ending the app, a buffer that starts past its array's first byte (#7054), and holds later versions to wrapping the message as it came.
func TestPixelBuffersStartTheirArrays(t *testing.T) {
	javac, java := androidJDK(t)
	classes := t.TempDir()
	args := []string{"-d", classes, "java/dev/oneo/nsgo/PixelFrame.java"}
	if err := filepath.WalkDir("testdata/pixelframe", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".java") {
			args = append(args, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), java, "-Xmx64m", "-cp", classes, "dev.oneo.nsgo.PixelFrameCheck").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
