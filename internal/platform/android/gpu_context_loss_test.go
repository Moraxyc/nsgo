package android

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestAndroidSharedEGLContextLossFanOut compiles and executes the real ShaderNode.java,
// GpuView.java, and Protocol.java against a strict EGL14/GLES30 test harness that enforces
// EGL display/surface lifetime rules (returning EGL_BAD_SURFACE for stale surfaces and
// flagging any surface left undestroyed across eglTerminate). It verifies that EGL_CONTEXT_LOST
// on one GpuView tears down all live GpuView and ShaderNode surfaces before eglTerminate,
// resets ShaderNode.programs / pictureSurface / emptyPicture / shared blitter state,
// notifies every sibling GpuView with EVENT_DEVICE_LOST -> EVENT_DEVICE_READY on the bumped
// shared context generation, and allows all views and ShaderNode to resume rendering cleanly.
func TestAndroidSharedEGLContextLossFanOut(t *testing.T) {
	runGPUJavaCheck(t, "dev.oneo.nsgo.GpuContextLossCheck")
}

// TestAndroidGPUFrameDoneWaitsForFence runs GpuView.java against the same harness, whose fence syncs signal only when the check says the GPU finished, to verify that a frame's done token is answered only after the fence placed after it signals, in order, and at once for a frame that never runs or whose surface goes (#6017).
func TestAndroidGPUFrameDoneWaitsForFence(t *testing.T) {
	runGPUJavaCheck(t, "dev.oneo.nsgo.GpuFrameDoneCheck")
}

// TestAndroidGPUImageLevelProbe runs GpuView.java against OpenGL drivers that bind the mip level of a storage texture and one that keeps the first, as ANGLE did up to Android 14 (#6023).
func TestAndroidGPUImageLevelProbe(t *testing.T) {
	runGPUJavaCheck(t, "dev.oneo.nsgo.GpuImageLevelCheck")
}

// TestAndroidGPUSurfaceSamples runs GpuView.java against the harness to check the 4x buffers of a view that asks for them, through resizes and a lost context, and that its ready event reports 1 sample where it cannot have or present them (#5285).
func TestAndroidGPUSurfaceSamples(t *testing.T) {
	runGPUJavaCheck(t, "dev.oneo.nsgo.GpuSurfaceSamplesCheck")
}

// TestAndroidGPUOutOfMemory runs GpuView.java and ShaderNode.java against the harness with
// GL_OUT_OF_MEMORY injected on buffer, texture, pipeline, pass, and effect picture allocations,
// verifying that GpuView stops drawing and reports ERR_OUT_OF_MEMORY + LOST_OUT_OF_MEMORY, and
// that ShaderNode stays transparent, calls OnError once, and recovers once memory returns (#5506).
func TestAndroidGPUOutOfMemory(t *testing.T) {
	runGPUJavaCheck(t, "dev.oneo.nsgo.GpuOutOfMemoryCheck")
}

// TestAndroidCompressedBlitterOutOfMemory compiles the real CompressedCanvasBlitter.java with
// ShaderNode.java and GpuView.java against the GLES30 harness and verifies that OOM on its
// framebuffer texture, vertex buffer, pipeline, or readback leaves the pass out without
// attaching unallocated storage or drawing, and recovers once memory returns (#5506).
func TestAndroidCompressedBlitterOutOfMemory(t *testing.T) {
	javac, java := androidJDK(t)
	classes := t.TempDir()
	args := []string{
		"-d", classes,
		"java/dev/oneo/nsgo/ShaderNode.java",
		"java/dev/oneo/nsgo/GpuView.java",
		"java/dev/oneo/nsgo/CompressedCanvasBlitter.java",
		"java/dev/oneo/nsgo/Protocol.java",
		"java/dev/oneo/nsgo/Exif.java",
	}
	if err := filepath.WalkDir("testdata/gpuloss", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".java") {
			return err
		}
		if filepath.Base(path) == "CompressedCanvasBlitter.java" || strings.HasSuffix(filepath.Base(path), "Check.java") {
			return nil
		}
		args = append(args, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir("testdata/blitteroom", func(path string, entry fs.DirEntry, err error) error {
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
	if out, err := exec.CommandContext(t.Context(), java, "-Xmx64m", "-cp", classes, "dev.oneo.nsgo.CompressedBlitterOomCheck").CombinedOutput(); err != nil {
		t.Fatalf("CompressedBlitterOomCheck: %v\n%s", err, out)
	}
}

// TestAndroidShaderErrorReporterWired checks that NsgoView constructs every ShaderNode with an
// errorReporter that forwards runtime shader errors (such as OOM) over Protocol.EVENT_ERROR (#5506).
func TestAndroidShaderErrorReporterWired(t *testing.T) {
	testhost.RequireSource(t)
	src, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	if !strings.Contains(s, "shader.errorReporter = message -> report(node, Protocol.EVENT_ERROR, 0, 0, message);") {
		t.Fatal("NsgoView.java does not wire ShaderNode.errorReporter to Protocol.EVENT_ERROR")
	}
	if got := strings.Count(s, "new ShaderNode("); got != 1 {
		t.Fatalf("NsgoView.java constructs ShaderNode in %d places, want 1 (via newShaderNode so every instance reports errors)", got)
	}
}

// runGPUJavaCheck compiles ShaderNode.java, GpuView.java, Protocol.java and Exif.java with the testdata/gpuloss harness and runs class's main.
func runGPUJavaCheck(t *testing.T, class string) {
	javac, java := androidJDK(t)
	classes := t.TempDir()
	args := []string{
		"-d", classes,
		"java/dev/oneo/nsgo/ShaderNode.java",
		"java/dev/oneo/nsgo/GpuView.java",
		"java/dev/oneo/nsgo/Protocol.java",
		"java/dev/oneo/nsgo/Exif.java",
	}
	if err := filepath.WalkDir("testdata/gpuloss", func(path string, entry fs.DirEntry, err error) error {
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
	if out, err := exec.CommandContext(t.Context(), java, "-Xmx64m", "-cp", classes, class).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", class, err, out)
	}
}
