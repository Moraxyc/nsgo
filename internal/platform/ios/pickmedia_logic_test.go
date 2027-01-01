package ios

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSelectMediaTypeIdentifier(t *testing.T) {
	cases := []struct {
		name       string
		kind       driver.MediaKind
		present    []string
		registered []string
		want       string
	}{
		{
			name:    "videos picks public.movie",
			kind:    driver.MediaVideos,
			present: []string{"public.movie"},
			want:    "public.movie",
		},
		{
			name:    "images picks public.image",
			kind:    driver.MediaImages,
			present: []string{"public.image"},
			want:    "public.image",
		},
		{
			name:    "mixed prefers movie for video item",
			kind:    driver.MediaAll,
			present: []string{"public.movie", "public.item"},
			want:    "public.movie",
		},
		{
			name:    "mixed picks image for photo item",
			kind:    driver.MediaAll,
			present: []string{"public.image", "public.item"},
			want:    "public.image",
		},
		{
			name:       "HEIC photo loads as JPEG",
			kind:       driver.MediaAll,
			present:    []string{"public.image", "public.item"},
			registered: []string{"public.heic", "public.jpeg"},
			want:       "public.jpeg",
		},
		{
			name:       "GIF stays a GIF",
			kind:       driver.MediaImages,
			present:    []string{"public.image", "public.item"},
			registered: []string{"com.compuserve.gif"},
			want:       "public.image",
		},
		{
			name:       "falls back to first registered UTI",
			kind:       driver.MediaAll,
			registered: []string{"com.apple.quicktime-movie"},
			want:       "com.apple.quicktime-movie",
		},
		{
			name: "falls back to public.item when empty",
			kind: driver.MediaAll,
			want: "public.item",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := selectMediaTypeIdentifier(tc.kind, func(uti string) bool {
				return slices.Contains(tc.present, uti)
			}, tc.registered)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStagePickedMediaFile(t *testing.T) {
	srcDir := t.TempDir()
	stageDir := filepath.Join(t.TempDir(), "batch-1")

	videoBytes := []byte("fake-mp4-stream-payload")
	src1 := filepath.Join(srcDir, "IMG_0001.MOV")
	if err := os.WriteFile(src1, videoBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	src2 := filepath.Join(srcDir, "IMG_0002.MOV")
	if err := os.WriteFile(src2, []byte("second-clip"), 0o600); err != nil {
		t.Fatal(err)
	}

	used := map[string]bool{}
	var mu sync.Mutex

	// Suggested name without extension inherits source extension.
	staged1, name1, err := stagePickedMediaFile(stageDir, src1, "clip", 0, used, &mu)
	if err != nil {
		t.Fatalf("stage 1: %v", err)
	}
	if name1 != "clip.MOV" {
		t.Fatalf("name1 = %q, want clip.MOV", name1)
	}
	if filepath.Base(staged1) != "clip.MOV" {
		t.Fatalf("staged1 base = %q, want clip.MOV", filepath.Base(staged1))
	}
	gotBytes, err := os.ReadFile(staged1)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(videoBytes) {
		t.Fatalf("staged1 bytes = %q, want %q", gotBytes, videoBytes)
	}

	// Duplicate suggested name is deduplicated on disk without overwriting.
	staged2, name2, err := stagePickedMediaFile(stageDir, src2, "clip", 1, used, &mu)
	if err != nil {
		t.Fatalf("stage 2: %v", err)
	}
	if name2 != "clip.MOV" {
		t.Fatalf("name2 = %q, want clip.MOV", name2)
	}
	if filepath.Base(staged2) != "clip-2.MOV" {
		t.Fatalf("staged2 base = %q, want clip-2.MOV", filepath.Base(staged2))
	}
	got2, err := os.ReadFile(staged2)
	if err != nil {
		t.Fatal(err)
	}
	if string(got2) != "second-clip" {
		t.Fatalf("staged2 bytes = %q, want second-clip", got2)
	}
}

func TestStagePickedMediaFileCaseInsensitiveCollision(t *testing.T) {
	srcDir := t.TempDir()
	stageDir := filepath.Join(t.TempDir(), "batch-case")

	inputs := []struct {
		srcName   string
		suggested string
		body      string
		wantBase  string
	}{
		{"a.mov", "Clip.MOV", "first", "Clip.MOV"},
		{"b.mov", "clip.mov", "second", "clip-2.mov"},
		{"c.mov", "CLIP-2.mov", "third", "CLIP-2-2.mov"},
		{"d.mov", "CLIP.MOV", "fourth", "CLIP-3.MOV"},
	}

	used := map[string]bool{}
	var mu sync.Mutex
	var paths []string
	for i, in := range inputs {
		src := filepath.Join(srcDir, in.srcName)
		if err := os.WriteFile(src, []byte(in.body), 0o600); err != nil {
			t.Fatal(err)
		}
		staged, _, err := stagePickedMediaFile(stageDir, src, in.suggested, i, used, &mu)
		if err != nil {
			t.Fatalf("stage %d (%q): %v", i, in.suggested, err)
		}
		if got := filepath.Base(staged); got != in.wantBase {
			t.Fatalf("staged %d base = %q, want %q", i, got, in.wantBase)
		}
		paths = append(paths, staged)
	}

	for i, in := range inputs {
		got, err := os.ReadFile(paths[i])
		if err != nil {
			t.Fatalf("read staged %d (%s): %v", i, paths[i], err)
		}
		if string(got) != in.body {
			t.Fatalf("staged %d (%s) bytes = %q, want %q", i, paths[i], got, in.body)
		}
	}
	entries, err := os.ReadDir(stageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(inputs) {
		t.Fatalf("batch dir has %d files, want %d", len(entries), len(inputs))
	}
}

func TestCompactPickedMediaPreservesOrder(t *testing.T) {
	in := []driver.File{
		{Name: "a.jpg", Path: "/tmp/a.jpg", Temporary: true},
		{},
		{Name: "b.mov", Path: "/tmp/b.mov", Temporary: true},
	}
	got := compactPickedMedia(in)
	if len(got) != 2 || got[0].Name != "a.jpg" || got[1].Name != "b.mov" {
		t.Fatalf("got %+v, want [a.jpg b.mov]", got)
	}
}

func TestPickedMediaEvent(t *testing.T) {
	photo := driver.File{Name: "IMG_0001.jpeg", Path: "/tmp/pick/IMG_0001.jpeg"}
	offline := errors.New("The Internet connection appears to be offline.")
	cases := []struct {
		name  string
		files []driver.File
		errs  []error
		want  []driver.File
		text  string
	}{
		{name: "all loaded", files: []driver.File{photo}, errs: []error{nil}, want: []driver.File{photo}},
		{name: "some loaded", files: []driver.File{{}, photo}, errs: []error{offline, nil}, want: []driver.File{photo}},
		{name: "none loaded", files: []driver.File{{}, {}}, errs: []error{errors.New(""), offline}, text: offline.Error()},
		{name: "none loaded without a reason", files: []driver.File{{}}, errs: []error{errors.New("")}, text: "the picked media did not load"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := pickedMediaEvent(7, tc.files, tc.errs)
			if ev.Kind != driver.EventFiles || ev.Count != 7 {
				t.Fatalf("answers %v for %d, want %v for 7", ev.Kind, ev.Count, driver.EventFiles)
			}
			got, _ := ev.Data.([]driver.File)
			if !slices.EqualFunc(got, tc.want, func(a, b driver.File) bool { return a.Name == b.Name && a.Path == b.Path }) || ev.Text != tc.text {
				t.Fatalf("answers %v and %q, want %v and %q", got, ev.Text, tc.want, tc.text)
			}
		})
	}
}

func TestMediaStageNamePreservesSourceExtensionWithDots(t *testing.T) {
	tests := []struct {
		name      string
		srcPath   string
		suggested string
		want      string
	}{
		{
			name:      "ios screenshot timestamp keeps heic extension",
			srcPath:   "/tmp/UUID.HEIC",
			suggested: "Screenshot 2026-12-26 at 23.21.01",
			want:      "Screenshot 2026-12-26 at 23.21.01.HEIC",
		},
		{
			name:      "jpeg alias does not duplicate extension",
			srcPath:   "/tmp/UUID.jpg",
			suggested: "Photo 2026.12.26.jpeg",
			want:      "Photo 2026.12.26.jpeg",
		},
		{
			name:      "dotted video name keeps mov extension",
			srcPath:   "/tmp/UUID.MOV",
			suggested: "Screen Recording 2026.12.26",
			want:      "Screen Recording 2026.12.26.MOV",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := mediaStageName(tc.srcPath, tc.suggested, 0); got != tc.want {
				t.Fatalf("mediaStageName(%q, %q) = %q, want %q", tc.srcPath, tc.suggested, got, tc.want)
			}
		})
	}
}
