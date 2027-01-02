package prebuiltrelease

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

// fakeGitHub keeps releases in memory and fails a test that publishes one twice.
type fakeGitHub struct {
	t        *testing.T
	releases map[string]map[string]string
	created  []string
	notes    string
	// drop loses an asset of each upload.
	drop string
	err  error
}

func (f *fakeGitHub) Assets(tag string) (map[string]string, bool, error) {
	assets, ok := f.releases[tag]
	return maps.Clone(assets), ok, f.err
}

func (f *fakeGitHub) Create(tag, title, notes, target string, files []string) error {
	if _, ok := f.releases[tag]; ok {
		f.t.Errorf("published %s again", tag)
	}
	assets := map[string]string{}
	for _, path := range files {
		s, err := sumFile(path)
		if err != nil {
			f.t.Fatal(err)
		}
		if name := filepath.Base(path); name != f.drop {
			assets[name] = s.sha256
		}
	}
	f.releases[tag] = assets
	f.created, f.notes = append(f.created, tag), notes
	return nil
}

func testRelease(t *testing.T, data string) Release {
	t.Helper()
	dir := t.TempDir()
	write := func(name, data string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return Release{
		Name: "thing", Title: "thing", Version: "0123456789ab", Notes: "What it is.", Comment: "The thing.",
		Files: []File{
			{Key: "linux-amd64", Asset: func(v string) string { return "thing-" + v + "-linux.so" }, Path: write("a", data)},
			{Asset: func(string) string { return "LICENSE" }, Path: write("b", "license")},
		},
	}
}

func TestPublish(t *testing.T) {
	gh := &fakeGitHub{t: t, releases: map[string]map[string]string{}}
	first := testRelease(t, "one")
	if _, err := first.Published(gh); err == nil || !strings.Contains(err.Error(), "prebuilt-thing-0123456789ab") {
		t.Fatalf("Published before publishing: %v", err)
	}
	manifest, err := first.Publish(gh)
	if err != nil {
		t.Fatal(err)
	}
	files, err := prebuilt.Parse(manifest)
	if err != nil || len(files) != 1 {
		t.Fatalf("manifest %q: %v, %v", manifest, files, err)
	}
	want := prebuilt.File{
		Key: "linux-amd64", Name: "thing-0123456789ab-linux.so", Size: 3,
		URL:    "https://github.com/nsgo-dev/nsgo/releases/download/prebuilt-thing-0123456789ab/thing-0123456789ab-linux.so",
		SHA256: gh.releases["prebuilt-thing-0123456789ab"]["thing-0123456789ab-linux.so"],
	}
	if files[0] != want {
		t.Errorf("pinned %+v, want %+v", files[0], want)
	}
	if !strings.Contains(gh.notes, "What it is.") || !strings.Contains(gh.notes, "never replace") {
		t.Errorf("notes: %s", gh.notes)
	}

	// The same files take the release there is, and others a new one.
	if again, err := testRelease(t, "one").Publish(gh); err != nil || again != manifest {
		t.Errorf("publishing again: %q, %v", again, err)
	}
	second := testRelease(t, "two")
	if _, err := second.Published(gh); err == nil {
		t.Error("found a release of files never published")
	}
	next, err := second.Publish(gh)
	if err != nil || !strings.Contains(next, "version 0123456789ab-2\n") || !strings.Contains(next, "/prebuilt-thing-0123456789ab-2\n") {
		t.Errorf("publishing another build: %q, %v", next, err)
	}
	if got, err := second.Published(gh); err != nil || got != next {
		t.Errorf("Published after publishing: %q, %v", got, err)
	}
	if got, err := first.Published(gh); err != nil || got != manifest {
		t.Errorf("the first release changed: %q, %v", got, err)
	}
	if want := []string{"prebuilt-thing-0123456789ab", "prebuilt-thing-0123456789ab-2"}; !slices.Equal(gh.created, want) {
		t.Errorf("published %v, want %v", gh.created, want)
	}
}

func TestPublishFails(t *testing.T) {
	gh := &fakeGitHub{t: t, releases: map[string]map[string]string{}, drop: "LICENSE"}
	if _, err := testRelease(t, "one").Publish(gh); err == nil || !strings.Contains(err.Error(), "does not hold") {
		t.Errorf("an upload that lost a file: %v", err)
	}
	// A lookup that fails is not a release that is missing.
	gh = &fakeGitHub{t: t, releases: map[string]map[string]string{}, err: errors.New("offline")}
	if _, err := testRelease(t, "one").Publish(gh); err == nil || len(gh.created) != 0 {
		t.Errorf("published without knowing what exists: %v", err)
	}
	r := testRelease(t, "one")
	r.Files[0].Path += ".missing"
	if _, err := r.Publish(&fakeGitHub{t: t, releases: map[string]map[string]string{}}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
}

func TestCreateArgs(t *testing.T) {
	args := createArgs("prebuilt-x-1", "title", "notes", "abc", []string{"file"})
	for _, want := range []string{"--prerelease", "--latest=false"} {
		if !slices.Contains(args, want) {
			t.Errorf("gh %v lacks %s", args, want)
		}
	}
	if i := slices.Index(args, "--target"); i < 0 || args[i+1] != "abc" || args[len(args)-1] != "file" {
		t.Errorf("gh %v", args)
	}
	if slices.Contains(createArgs("prebuilt-x-1", "title", "notes", "", nil), "--target") {
		t.Error("an empty target is passed on")
	}
}

func TestParseAssets(t *testing.T) {
	got, err := parseAssets([]byte(`{"assets":[{"name":"a","digest":"sha256:12"}]}`))
	if err != nil || got["a"] != "12" || len(got) != 1 {
		t.Errorf("%v, %v", got, err)
	}
	if _, err := parseAssets([]byte(`{"assets":[{"name":"a","digest":null}]}`)); err == nil {
		t.Error("took an asset without a digest")
	}
}
