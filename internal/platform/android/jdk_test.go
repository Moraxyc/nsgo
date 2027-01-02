package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// androidJDK finds the tools used by source-based JVM tests. CI supplies
// a JDK explicitly so a missing compiler fails the job.
func androidJDK(t *testing.T) (javac, java string) {
	t.Helper()
	testhost.RequireSource(t)
	find := func(name string) string {
		t.Helper()
		path, err := exec.LookPath(name)
		if err == nil {
			err = exec.CommandContext(t.Context(), path, "-version").Run()
		}
		if err != nil {
			if os.Getenv("NSGO_REQUIRE_JDK") == "1" {
				t.Fatalf("JDK required: %s: %v", name, err)
			}
			t.Skipf("JDK unavailable: %s: %v", name, err)
		}
		return path
	}
	return find("javac"), find("java")
}

// runJava compiles harness, the source of dev.oneo.nsgo's class main
// beside the runtime's sources, and runs it on a JVM, which must print
// ok.
func runJava(t *testing.T, main, harness string, sources ...string) {
	t.Helper()
	javac, java := androidJDK(t)
	src, classes := t.TempDir(), t.TempDir()
	path := filepath.Join(src, main+".java")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-encoding", "UTF-8", "-d", classes, path}
	for _, s := range sources {
		args = append(args, filepath.Join("java", "dev", "oneo", "nsgo", s))
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), java, "-cp", classes, "dev.oneo.nsgo."+main).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("java: %v\n%s", err, out)
	}
}

// TestRuntimeCompiles compiles all of the runtime's Java, as runtime/build.sh
// does for a release: the other JVM tests compile only the classes they name,
// so a file that no longer compiles passes them. It needs the Android SDK
// build.sh needs, and is skipped without one.
func TestRuntimeCompiles(t *testing.T) {
	javac, _ := androidJDK(t)
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip(err)
		}
		sdk = filepath.Join(home, "Android")
	}
	jar := filepath.Join(sdk, "platforms", "android-36", "android.jar")
	if _, err := os.Stat(jar); err != nil {
		t.Skipf("no Android SDK platform: %v", err)
	}
	sources, err := filepath.Glob(filepath.Join("java", "dev", "oneo", "nsgo", "*.java"))
	if err != nil || len(sources) == 0 {
		t.Fatalf("no runtime sources: %v", err)
	}
	args := append([]string{"-encoding", "UTF-8", "-nowarn", "-Xlint:-options", "--release", "17", "-classpath", jar, "-d", t.TempDir()}, sources...)
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
}
