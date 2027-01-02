package android

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOverlayJava runs on a JVM the runtime's overlays over other apps, their foreground service and the activity that hands their view on, over a fake WindowManager and system of each API level whose rules for them differ: 28 has no frame commit, 29 no insets, 30 no opacity limit, 31 refuses services started in the background, 34 wants the service's type, and 35 refuses one started before the overlay shows.
func TestOverlayJava(t *testing.T) {
	javac, java := androidJDK(t)
	runtime := filepath.Join("java", "dev", "oneo", "nsgo")
	data, err := os.ReadFile(filepath.Join(runtime, "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	view := string(data)
	// What the fixture's view does by hand is what the runtime's does.
	for _, want := range []string{
		"if (primary != null) primary.overlays.visibility(this, visibility);",
		"if (hasFocus && overlays != null) overlays.returned();",
		"if (overlays != null) overlays.closeAll();",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("NsgoView.java has no %q", want)
		}
	}
	var methods strings.Builder
	for _, signature := range []string{
		"boolean keepOffScreen(", "boolean keepForRelaunch(", "private boolean keeps(", "boolean keptOffScreen(", "void keeperEnded(", "public void onProcessEnded(",
	} {
		methods.WriteString("    " + javaMethod(t, view, signature))
	}

	fixture := filepath.Join("testdata", "overlay")
	src, classes := t.TempDir(), t.TempDir()
	args := []string{"-encoding", "UTF-8", "-nowarn", "-d", classes}
	err = filepath.WalkDir(fixture, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".java" {
			return err
		}
		if d.Name() == "NsgoView.java" {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			path = filepath.Join(src, d.Name())
			if err := os.WriteFile(path, []byte(strings.Replace(string(data), "    // METHODS\n", methods.String(), 1)), 0o600); err != nil {
				return err
			}
		}
		args = append(args, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Overlays.java", "OverlayService.java", "NsgoActivity.java", "Protocol.java"} {
		args = append(args, filepath.Join(runtime, name))
	}
	for _, path := range args[5:] {
		// The test cache sees what the test opens, not what javac reads.
		if _, err := os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.CommandContext(t.Context(), javac, args...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}

	for _, scenario := range []string{
		"permission", "setting", "modes", "frame", "refusedWindow",
		"revoked", "revokedOnReturn", "revokedAsHidden", "binder",
		"serviceAfterWindow", "backgroundRule", "serviceRetry", "serviceRefused", "hiddenBeforeRetry", "foregroundRefused", "serviceStopped", "serviceUndeclared",
		"duplicateClose", "closedBeforeService", "activityRecreated", "activityRemoved", "processEnded", "processKilled",
	} {
		t.Run(scenario, func(t *testing.T) {
			for _, sdk := range []int{28, 29, 30, 31, 34, 35} {
				out, err := exec.CommandContext(t.Context(), java, "-Xshare:auto", "-cp", classes, "dev.oneo.nsgo.OverlayCheck", scenario, strconv.Itoa(sdk)).CombinedOutput()
				if err != nil || strings.TrimSpace(string(out)) != "ok" {
					t.Errorf("API %d: %v\n%s", sdk, err, out)
				}
			}
		})
	}
}
