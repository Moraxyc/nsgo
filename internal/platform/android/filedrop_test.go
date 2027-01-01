package android

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestFileDrop checks which drags from other apps the surface takes, the enters, leaves and drops its views hear, and that a drop's files are copied off the UI thread while its permissions last.
func TestFileDrop(t *testing.T) {
	runJavaAlgorithm(t, "filedrop", "FileDropCheck", nil, "Protocol", "FileDrop")
}

// TestReadDropped checks that the copies of a drop open as files from the URLs the app hears, and that no other path passes for one.
func TestReadDropped(t *testing.T) {
	cacheDir := filepath.ToSlash(t.TempDir())
	dir := cacheDir + "/nsgo-files/drop12/"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"a b#1?%.txt", "文.png"}
	data := dir + "../../../databases/app.db\n" + dir + "../pick1/x\n" + cacheDir + "/nsgo-files/share1/x\n"
	for _, name := range names {
		if err := os.WriteFile(dir+name, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		data += dir + name + "\n"
	}
	var got []string
	for _, uri := range readDropped(data, cacheDir) {
		f, err := core.FileFromURL(uri)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, f.Name)
	}
	if !slices.Equal(got, names) {
		t.Errorf("the drop's files are %q, want %q", got, names)
	}
}
