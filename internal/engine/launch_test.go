package engine

import (
	"bytes"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLaunchSortsFilesFromLinks(t *testing.T) {
	dir := t.TempDir()
	doc, spaced := filepath.Join(dir, "notes.txt"), filepath.Join(dir, "日本 語.flow")
	folder := filepath.Join(dir, "my project")
	for _, path := range []string{doc, spaced} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	toFileURL := func(p string) string {
		urlPath := filepath.ToSlash(p)
		if filepath.VolumeName(p) != "" {
			urlPath = "/" + urlPath
		}
		return (&url.URL{Scheme: "file", Path: urlPath}).String()
	}
	fileURL := toFileURL(spaced)
	folderURL := toFileURL(folder) + "/"
	otherArgs := []string{`C:\Users\a.txt`, "file://otherhost/a.txt", "words"}
	// A Windows file association passes a path, and a Linux desktop entry
	// can pass a path or a file URL, without a separator. Both regular files
	// and folders (such as folders: true entries) reach OnOpenFiles.
	for _, preferLinks := range []bool{false, true} {
		got, err := parseLaunch(append([]string{doc, fileURL, dir, folderURL}, otherArgs...), nil, nil, preferLinks)
		if err != nil {
			t.Fatalf("document launch error: %v", err)
		}
		if want := []string{doc, spaced, dir, folder}; !slices.Equal(got.Files, want) || len(got.Links) != 0 {
			t.Errorf("document launch = %+v, want files %q and no links", got, want)
		}
	}

	links := []string{"umapp://connect?endpoint=https%3A%2F%2Fexample.com&key=k", "Umapp:settings", "https://example.com/a"}
	args := append([]string{links[0], doc, folder, "--", spaced, fileURL, folderURL, links[1], "--", links[2]}, otherArgs...)
	if got, err := parseLaunch(args, nil, nil, false); err != nil || !slices.Equal(got.Files, []string{doc, folder}) || !slices.Equal(got.Links, links) {
		t.Errorf("launch with separator = (%+v, %v), want only %q and links %q", got, err, []string{doc, folder}, links)
	}
	if got, err := parseLaunch([]string{"--", doc, fileURL, folder}, nil, nil, true); err != nil || len(got.Files) != 0 || len(got.Links) != 0 {
		t.Errorf("launch with only arguments after -- = (%+v, %v), want no files or links", got, err)
	}

	// LaunchLinks is also used independently of file activation.
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	os.Args = append([]string{"app"}, args...)
	if got := LaunchLinks(); !slices.Equal(got, links) {
		t.Errorf("links %q, want %q", got, links)
	}
}

func TestLaunchFilesCustomParser(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"editor", "settings.yaml", "scene.flow"} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"editor", "-config", "settings.yaml", "scene.flow", "--", "editor"}
	absolute := func(name string) string {
		t.Helper()
		path, err := filepath.Abs(name)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	doc := absolute("scene.flow")
	if got, err := parseLaunch(args, nil, nil, false); err != nil || !slices.Equal(got.Files, []string{absolute("editor"), absolute("settings.yaml"), doc}) {
		t.Errorf("default files = (%q, %v), want %q", got.Files, err, []string{absolute("editor"), absolute("settings.yaml"), doc})
	}
	calls := 0
	got, err := parseLaunch(args, func(args []string) []string {
		calls++
		if want := []string{"editor", "-config", "settings.yaml", "scene.flow"}; !slices.Equal(args, want) {
			t.Fatalf("parser arguments = %q, want %q", args, want)
		}
		// The app's CLI owns the subcommand and the flag with its value.
		return []string{absolute(args[3])}
	}, nil, false)
	if err != nil || calls != 1 || !slices.Equal(got.Files, []string{doc}) {
		t.Errorf("custom launch = (%+v, %v) with %d parser calls, want %q with one call", got, err, calls, doc)
	}
	got, err = parseLaunch(args, func([]string) []string { return nil }, nil, false)
	if err != nil || len(got.Files) != 0 || len(got.Links) != 0 {
		t.Errorf("disabled launch = (%+v, %v), want no files or links", got, err)
	}
	// A desktop entry's %U reaches the parser as a path, and a relative result is resolved here, not by the running instance it may be handed to.
	urlPath := filepath.ToSlash(doc)
	if filepath.VolumeName(doc) != "" {
		urlPath = "/" + urlPath
	}
	fileURL := (&url.URL{Scheme: "file", Path: urlPath}).String()
	got, err = parseLaunch([]string{"open", fileURL}, func(args []string) []string {
		if want := []string{"open", doc}; !slices.Equal(args, want) {
			t.Fatalf("parser arguments = %q, want %q", args, want)
		}
		return []string{"settings.yaml", "", args[1]}
	}, nil, false)
	if err != nil || !slices.Equal(got.Files, []string{absolute("settings.yaml"), doc}) {
		t.Errorf("parsed files = (%q, %v), want %q", got.Files, err, []string{absolute("settings.yaml"), doc})
	}
	got, err = parseLaunch([]string{"--", "editor"}, func(args []string) []string {
		t.Fatalf("no file arguments before --, but called parser with %q", args)
		return nil
	}, nil, false)
	if err != nil || len(got.Files) != 0 {
		t.Errorf("separated launch = (%+v, %v), want no files", got, err)
	}
}

func TestLaunchDataParser(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(doc, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Valid payload, preserving "--" and everything after it, coexisting with Files and Links.
	args := []string{"--new-tab", "--working-directory=/tmp/my folder/日本語", doc, "xtty://open", "--", "vim", "file.txt"}
	rawPayload := []byte("tab:/tmp/my folder/日本語")
	got, err := parseLaunch(args, nil, func(in []string) ([]byte, error) {
		if !slices.Equal(in, args) {
			t.Fatalf("parseData args = %q, want %q", in, args)
		}
		// Mutating in must not affect file scanning.
		in[2] = "mutated"
		return rawPayload, nil
	}, false)
	if err != nil {
		t.Fatalf("parseLaunch error: %v", err)
	}
	// Mutating returned slice later must not affect launch.Data.
	rawPayload[0] = 'X'
	if !bytes.Equal(got.Data, []byte("tab:/tmp/my folder/日本語")) {
		t.Errorf("got.Data = %q, want %q", got.Data, "tab:/tmp/my folder/日本語")
	}
	if !slices.Equal(got.Files, []string{doc}) {
		t.Errorf("got.Files = %q, want [%q]", got.Files, doc)
	}
	if !slices.Equal(got.Links, []string{"xtty://open"}) {
		t.Errorf("got.Links = %q, want [xtty://open]", got.Links)
	}

	// 2. Empty non-nil slice and nil slice both produce nil Data.
	for _, ret := range [][]byte{nil, {}} {
		got, err := parseLaunch([]string{"--noop"}, nil, func([]string) ([]byte, error) {
			return ret, nil
		}, false)
		if err != nil || got.Data != nil {
			t.Errorf("empty return %#v => (%+v, %v), want nil Data", ret, got, err)
		}
	}

	// 3. No arguments does not invoke parseData.
	got, err = parseLaunch(nil, nil, func(in []string) ([]byte, error) {
		t.Fatalf("empty launch called parseData with %q", in)
		return nil, nil
	}, false)
	if err != nil || got.Data != nil {
		t.Errorf("empty launch = (%+v, %v), want zero", got, err)
	}

	// 4. Parse error aborts launch without invoking parseFiles.
	wantErr := errors.New("unknown flag: --bogus")
	_, err = parseLaunch([]string{"--bogus", doc}, func(in []string) []string {
		t.Fatalf("parseFiles called after parseData error with %q", in)
		return nil
	}, func([]string) ([]byte, error) {
		return nil, wantErr
	}, false)
	if !errors.Is(err, wantErr) {
		t.Fatalf("parseData error = %v, want %v", err, wantErr)
	}
}

func TestLaunchWindowsLinkPrecedence(t *testing.T) {
	doc := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(doc, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := "umapp://settings"
	args := []string{doc, "--", link, doc}
	for _, parse := range []func([]string) []string{
		nil,
		func(args []string) []string {
			t.Fatalf("Windows link launch called the file parser with %q", args)
			return nil
		},
	} {
		parseData := func(args []string) ([]byte, error) {
			t.Fatalf("Windows link launch called the data parser with %q", args)
			return nil, nil
		}
		if got, err := parseLaunch(args, parse, parseData, true); err != nil || len(got.Files) != 0 || len(got.Data) != 0 || !slices.Equal(got.Links, []string{link}) {
			t.Errorf("Windows link launch = (%+v, %v), want only link %q", got, err, link)
		}
	}
}

func TestLoginLaunchHandoff(t *testing.T) {
	// The backend strips its login flag before the app's parsers run.
	original := os.Args
	defer func() { os.Args = original }()
	os.Args = []string{"app"}
	unexpected := func(args []string) ([]byte, error) {
		t.Fatalf("login marker reached the app parser: %q", args)
		return nil, nil
	}
	for _, login := range []bool{false, true} {
		launch, err := Launched(nil, unexpected, login)
		if err != nil {
			t.Fatal(err)
		}
		raw := MarshalLaunchJSON(launch, "")
		got, _, err := UnmarshalLaunchJSON(raw)
		if err != nil || got.LoginOnly() != login {
			t.Fatalf("at login %v: handoff %s decoded as %+v, %v", login, raw, got, err)
		}
		if !login && string(raw) != "{}" {
			t.Errorf("ordinary reopen = %s, want {}", raw)
		}
	}
}
