package android

import (
	"slices"
	"testing"
)

// TestOpenedFilesJava runs which VIEW intents the runtime takes documents from: those the manifest declares, whose sender granted the document, each copied in turn.
func TestOpenedFilesJava(t *testing.T) {
	runJavaAlgorithm(t, "openedfiles", "OpenedFilesCheck", nil, "OpenedFiles")
}

// TestReadOpened checks that only a copy Java made of an opened document passes for one.
func TestReadOpened(t *testing.T) {
	const cacheDir = "/data/user/0/com.example.app/cache"
	opened := cacheDir + "/nsgo-files/open12/计划 1.flow"
	if got := readOpened(opened, cacheDir); !slices.Equal(got, []string{opened}) {
		t.Errorf("the copy's path is %q, want %q", got, opened)
	}
	for _, path := range []string{"", cacheDir + "/nsgo-files/pick12/a", cacheDir + "/nsgo-files/open12/../../../databases/app.db",
		"/sdcard/a.flow", opened + "\n/data/x"} {
		if got := readOpened(path, cacheDir); got != nil {
			t.Errorf("%q passed for a copy: %q", path, got)
		}
	}
}
