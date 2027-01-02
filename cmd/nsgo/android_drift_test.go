package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

func makeRuntimeJar(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeSyntheticNSGoTree(t *testing.T, javaContent string) (root, appDir, javaHash string) {
	t.Helper()
	root = t.TempDir()
	javaFile := filepath.Join(root, "internal", "platform", "android", "java", "dev", "oneo", "nsgo", "Main.java")
	if err := os.MkdirAll(filepath.Dir(javaFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(javaFile, []byte(javaContent), 0o644); err != nil {
		t.Fatal(err)
	}
	rtDir := filepath.Join(root, "internal", "platform", "android", "runtime")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appDir = filepath.Join(root, "examples", "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var err error
	javaHash, err = androidruntime.SourceHash(filepath.Join(root, "internal", "platform", "android", "java"))
	if err != nil {
		t.Fatal(err)
	}
	return root, appDir, javaHash
}

func TestAndroidRuntimeDriftDetection(t *testing.T) {
	dex := []byte("dex\n035 synthetic-runtime")
	dexShort := androidruntime.ShortHash(androidruntime.DexHash(dex))

	t.Run("matching hash emits no warning", func(t *testing.T) {
		_, appDir, hash := makeSyntheticNSGoTree(t, "class Main {}\n")
		jar := makeRuntimeJar(t, map[string]string{
			"dev/oneo/nsgo/Main.class":        "bytecode",
			androidruntime.JarSourceHashEntry: hash + "\n",
		})

		drift, ok, err := checkAndroidRuntimeDriftWith(t.Context(), appDir, jar, dex)
		if err != nil {
			t.Fatalf("checkAndroidRuntimeDriftWith: %v", err)
		}
		if !ok {
			t.Fatal("expected ok=true for app inside NSGo checkout")
		}
		if drift.Drifted() {
			t.Fatalf("expected no drift, got %+v", drift)
		}
		stderr := captureStderr(t, func() {
			warnAndroidRuntimeDriftWith(t.Context(), appDir, jar, dex)
		})
		if strings.TrimSpace(stderr) != "" {
			t.Fatalf("expected zero warning on matching hash, got %q", stderr)
		}
	})

	t.Run("drifted Java source emits warning naming both hashes", func(t *testing.T) {
		_, appDir, currentHash := makeSyntheticNSGoTree(t, "class Main { int updated = 1; }\n")
		staleHash := strings.Repeat("ab", 32)
		jar := makeRuntimeJar(t, map[string]string{
			"dev/oneo/nsgo/Main.class":        "bytecode",
			androidruntime.JarSourceHashEntry: staleHash + "\n",
		})

		drift, ok, err := checkAndroidRuntimeDriftWith(t.Context(), appDir, jar, dex)
		if err != nil {
			t.Fatalf("checkAndroidRuntimeDriftWith: %v", err)
		}
		if !ok || !drift.Drifted() || drift.Status != androidruntime.DriftMismatch {
			t.Fatalf("got (ok=%v, status=%q), want (true, mismatch)", ok, drift.Status)
		}
		stderr := captureStderr(t, func() {
			warnAndroidRuntimeDriftWith(t.Context(), appDir, jar, dex)
		})
		for _, want := range []string{
			"warn",
			"Android runtime drift",
			androidruntime.ShortHash(currentHash),
			androidruntime.ShortHash(staleHash),
			androidruntime.RebuildCommand,
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr %q missing %q", stderr, want)
			}
		}
	})

	t.Run("legacy untagged runtime emits clear diagnostic", func(t *testing.T) {
		_, appDir, currentHash := makeSyntheticNSGoTree(t, "class Main {}\n")
		legacyJar := makeRuntimeJar(t, map[string]string{
			"dev/oneo/nsgo/Main.class": "bytecode",
		})

		drift, ok, err := checkAndroidRuntimeDriftWith(t.Context(), appDir, legacyJar, dex)
		if err != nil {
			t.Fatalf("checkAndroidRuntimeDriftWith: %v", err)
		}
		if !ok || !drift.Drifted() || drift.Status != androidruntime.DriftUntagged {
			t.Fatalf("got (ok=%v, status=%q), want (true, untagged)", ok, drift.Status)
		}
		stderr := captureStderr(t, func() {
			warnAndroidRuntimeDriftWith(t.Context(), appDir, legacyJar, dex)
		})
		for _, want := range []string{
			"warn",
			"Android runtime drift",
			androidruntime.ShortHash(currentHash),
			"untagged",
			dexShort,
			androidruntime.RebuildCommand,
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr %q missing %q", stderr, want)
			}
		}
	})

	t.Run("outside NSGo tree skips silently", func(t *testing.T) {
		isolated := t.TempDir()
		jar := makeRuntimeJar(t, map[string]string{"dev/oneo/nsgo/Main.class": "bytecode"})

		drift, ok, err := checkAndroidRuntimeDriftWith(t.Context(), isolated, jar, dex)
		if err != nil {
			t.Fatalf("checkAndroidRuntimeDriftWith: %v", err)
		}
		if ok || drift.Drifted() {
			t.Fatalf("expected (ok=false, drifted=false), got (ok=%v, drift=%+v)", ok, drift)
		}
		stderr := captureStderr(t, func() {
			warnAndroidRuntimeDriftWith(t.Context(), isolated, jar, dex)
		})
		if strings.TrimSpace(stderr) != "" {
			t.Fatalf("expected no stderr outside NSGo tree, got %q", stderr)
		}
	})

	t.Run("external app with replace directive resolves NSGo module", func(t *testing.T) {
		nsgoRoot, _, currentHash := makeSyntheticNSGoTree(t, "class Main { int v = 2; }\n")
		if err := os.WriteFile(filepath.Join(nsgoRoot, "go.mod"), []byte("module "+nsgoModule+"\n\ngo 1.26\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		extApp := t.TempDir()
		goMod := "module example.com/extapp\n\ngo 1.26\n\nrequire " + nsgoModule + " v0.0.0\n\nreplace " + nsgoModule + " => " + filepath.ToSlash(nsgoRoot) + "\n"
		if err := os.WriteFile(filepath.Join(extApp, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatal(err)
		}
		jar := makeRuntimeJar(t, map[string]string{
			androidruntime.JarSourceHashEntry: currentHash + "\n",
		})
		drift, ok, err := checkAndroidRuntimeDriftWith(t.Context(), extApp, jar, dex)
		if err != nil {
			t.Fatalf("checkAndroidRuntimeDriftWith: %v", err)
		}
		if !ok {
			t.Fatal("expected external app with replace to locate NSGo module dir")
		}
		if drift.Drifted() {
			t.Fatalf("expected matching drift for external app, got %+v", drift)
		}
	})
}
