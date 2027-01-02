package runtime

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func makeTestJar(t *testing.T, entries map[string]string) []byte {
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

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSourceHashDeterministic(t *testing.T) {
	dir1 := t.TempDir()
	writeTestFiles(t, dir1, map[string]string{
		"dev/oneo/nsgo/B.java": "class B {}\n",
		"dev/oneo/nsgo/A.java": "class A {}", // intentionally no trailing newline
		"dev/oneo/nsgo/README": "ignored non-java file\n",
	})
	dir2 := t.TempDir()
	writeTestFiles(t, dir2, map[string]string{
		"dev/oneo/nsgo/A.java": "class A {}",
		"dev/oneo/nsgo/B.java": "class B {}\n",
	})

	h1, err := SourceHash(dir1)
	if err != nil {
		t.Fatalf("SourceHash(dir1): %v", err)
	}
	h2, err := SourceHash(dir2)
	if err != nil {
		t.Fatalf("SourceHash(dir2): %v", err)
	}
	if h1 != h2 {
		t.Fatalf("SourceHash differed for identical Java sets: %s vs %s", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("SourceHash length = %d, want 64", len(h1))
	}

	// Changing file content must change the hash.
	writeTestFiles(t, dir2, map[string]string{
		"dev/oneo/nsgo/B.java": "class B { int x; }\n",
	})
	h3, err := SourceHash(dir2)
	if err != nil {
		t.Fatalf("SourceHash(dir2 modified): %v", err)
	}
	if h3 == h1 {
		t.Fatal("SourceHash did not change after Java edit")
	}

	// Empty directory without .java files must error.
	empty := t.TempDir()
	writeTestFiles(t, empty, map[string]string{"note.txt": "hello\n"})
	if _, err := SourceHash(empty); err == nil {
		t.Fatal("SourceHash(empty) = nil, want error")
	}
}

func TestBuildScriptSourceHashParity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("build.sh requires a POSIX shell")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}

	runBuildHash := func(dir string) string {
		t.Helper()
		args := []string{"build.sh", "--print-source-hash"}
		if dir != "" {
			args = append(args, dir)
		}
		cmd := exec.Command("sh", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("sh %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	t.Run("synthetic tree", func(t *testing.T) {
		javaDir := t.TempDir()
		writeTestFiles(t, javaDir, map[string]string{
			"dev/oneo/nsgo/Z.java":       "class Z {}\n",
			"dev/oneo/nsgo/A.java":       "class A {}",
			"dev/oneo/nsgo/sub/Sub.java": "package dev.oneo.nsgo.sub;\nclass Sub {}\n",
			"dev/oneo/nsgo/notes.txt":    "not java\n",
		})
		goHash, err := SourceHash(javaDir)
		if err != nil {
			t.Fatalf("SourceHash: %v", err)
		}
		shHash := runBuildHash(javaDir)
		if shHash != goHash {
			t.Fatalf("build.sh hash %q != Go SourceHash %q", shHash, goHash)
		}
	})

	t.Run("repository java tree", func(t *testing.T) {
		goHash, err := SourceHash(filepath.Join("..", "java"))
		if err != nil {
			t.Fatalf("SourceHash(../java): %v", err)
		}
		shHash := runBuildHash("")
		if shHash != goHash {
			t.Fatalf("build.sh default hash %q != Go SourceHash(../java) %q", shHash, goHash)
		}
	})
}

func TestJarSourceHash(t *testing.T) {
	validHash := strings.Repeat("a1", 32)
	jar := makeTestJar(t, map[string]string{
		"dev/oneo/nsgo/Main.class": "bytecode",
		JarSourceHashEntry:         validHash + "\n",
	})
	got, err := JarSourceHash(jar)
	if err != nil {
		t.Fatalf("JarSourceHash: %v", err)
	}
	if got != validHash {
		t.Fatalf("JarSourceHash = %q, want %q", got, validHash)
	}

	legacyJar := makeTestJar(t, map[string]string{
		"dev/oneo/nsgo/Main.class": "bytecode",
	})
	got, err = JarSourceHash(legacyJar)
	if err != nil {
		t.Fatalf("JarSourceHash(legacy): %v", err)
	}
	if got != "" {
		t.Fatalf("JarSourceHash(legacy) = %q, want empty", got)
	}

	badJar := makeTestJar(t, map[string]string{
		JarSourceHashEntry: "not-a-hash\n",
	})
	if _, err := JarSourceHash(badJar); err == nil {
		t.Fatal("JarSourceHash(malformed) = nil, want error")
	}

	if _, err := JarSourceHash([]byte("not a zip")); err == nil {
		t.Fatal("JarSourceHash(corrupt) = nil, want error")
	}
}

func TestCheckDrift(t *testing.T) {
	javaDir := t.TempDir()
	writeTestFiles(t, javaDir, map[string]string{
		"dev/oneo/nsgo/Main.java": "class Main {}\n",
	})
	currentHash, err := SourceHash(javaDir)
	if err != nil {
		t.Fatal(err)
	}
	staleHash := strings.Repeat("0f", 32)
	dex := []byte("dex\n035 fake-dex-bytes")
	dexShort := ShortHash(DexHash(dex))

	t.Run("zero value is not drifted", func(t *testing.T) {
		var d Drift
		if d.Drifted() || d.Summary() != "" {
			t.Fatalf("zero Drift = (drifted=%v, summary=%q), want (false, empty)", d.Drifted(), d.Summary())
		}
	})

	t.Run("matching jar", func(t *testing.T) {
		jar := makeTestJar(t, map[string]string{JarSourceHashEntry: currentHash + "\n"})

		d, err := CheckDrift(javaDir, jar, dex)
		if err != nil {
			t.Fatalf("CheckDrift: %v", err)
		}
		if d.Drifted() || d.Status != DriftNone {
			t.Fatalf("got status %q (drifted=%v), want match", d.Status, d.Drifted())
		}
		if s := d.Summary(); s != "" {
			t.Fatalf("Summary() = %q, want empty", s)
		}
	})

	t.Run("drifted java source vs jar hash", func(t *testing.T) {
		jar := makeTestJar(t, map[string]string{JarSourceHashEntry: staleHash + "\n"})

		d, err := CheckDrift(javaDir, jar, dex)
		if err != nil {
			t.Fatalf("CheckDrift: %v", err)
		}
		if !d.Drifted() || d.Status != DriftMismatch {
			t.Fatalf("got status %q, want mismatch", d.Status)
		}
		s := d.Summary()
		for _, want := range []string{ShortHash(currentHash), ShortHash(staleHash), RebuildCommand} {
			if !strings.Contains(s, want) {
				t.Errorf("Summary %q missing %q", s, want)
			}
		}
	})

	t.Run("legacy untagged jar", func(t *testing.T) {
		jar := makeTestJar(t, map[string]string{"dev/oneo/nsgo/Main.class": "bytecode"})

		d, err := CheckDrift(javaDir, jar, dex)
		if err != nil {
			t.Fatalf("CheckDrift: %v", err)
		}
		if !d.Drifted() || d.Status != DriftUntagged {
			t.Fatalf("got status %q, want untagged", d.Status)
		}
		s := d.Summary()
		for _, want := range []string{ShortHash(currentHash), "untagged", dexShort, RebuildCommand} {
			if !strings.Contains(s, want) {
				t.Errorf("Summary %q missing %q", s, want)
			}
		}
	})
}
