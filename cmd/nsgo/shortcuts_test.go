package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	proj "github.com/nsgo-dev/nsgo/project"
)

func TestIOSShortcutsPlist(t *testing.T) {
	p := &project{
		Name: "Notes",
		ID:   "com.example.notes",
		Shortcuts: []proj.Shortcut{
			{ID: "new_note", Title: "New Note", Subtitle: "Blank document", Icon: "square.and.pencil", Link: "notes://new?mode=blank&src=quick"},
			{ID: "search", Title: "Search", Link: "notes://search"},
		},
	}

	got := p.iosShortcutsPlist(iOS)
	for _, want := range []string{
		"<key>UIApplicationShortcutItems</key>",
		"<key>UIApplicationShortcutItemType</key><string>new_note</string>",
		"<key>UIApplicationShortcutItemTitle</key><string>New Note</string>",
		"<key>UIApplicationShortcutItemSubtitle</key><string>Blank document</string>",
		"<key>UIApplicationShortcutItemIconSymbolName</key><string>square.and.pencil</string>",
		"<key>nsgo.link</key><string>notes://new?mode=blank&amp;src=quick</string>",
		"<key>UIApplicationShortcutItemType</key><string>search</string>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("iosShortcutsPlist missing %s:\n%s", want, got)
		}
	}

	if tv := p.iosShortcutsPlist(tvOS); tv != "" {
		t.Errorf("tvOS should omit shortcuts plist, got:\n%s", tv)
	}
	clip := &project{Config: p.Config, clipParent: p.ID}
	if c := clip.iosShortcutsPlist(iOS); c != "" {
		t.Errorf("App Clip should omit shortcuts plist, got:\n%s", c)
	}

	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := writePlist(path, p, iosPlist, got); err != nil {
		t.Fatalf("writePlist: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "UIApplicationShortcutItems") {
		t.Fatalf("Info.plist missing UIApplicationShortcutItems:\n%s", data)
	}
}

func TestDesktopShortcutsLdflagsAndLinuxDesktopActions(t *testing.T) {
	p := &project{
		Name:    "Notes",
		ID:      "dev.example.notes",
		Version: "1.0.0",
		Shortcuts: []proj.Shortcut{
			{ID: "shortcut_1", Title: `Bob's "New" Note`, Subtitle: "Blank document", Icon: "document-new", Link: "notes://new?title=hello%20world&blank=1"},
			{ID: "notes.new", Title: "New Draft", Link: "notes://draft"},
			{ID: "notes_new", Title: "New Copy", Link: "notes://copy"},
		},
	}

	// Verify -ldflags -X staticShortcuts encoding has no spaces or quotes and round-trips cleanly.
	flags := p.ldflags()
	const prefix = "-X github.com/nsgo-dev/nsgo/internal/backend.staticShortcuts="
	_, after, ok := strings.Cut(flags, prefix)
	if !ok {
		t.Fatalf("ldflags missing %s:\n%s", prefix, flags)
	}
	encoded := after
	if end := strings.IndexByte(encoded, ' '); end >= 0 {
		encoded = encoded[:end]
	}
	rawJSON, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode staticShortcuts base64: %v", err)
	}
	var gotWire []staticShortcutWire
	if err := json.Unmarshal(rawJSON, &gotWire); err != nil {
		t.Fatalf("unmarshal staticShortcuts JSON: %v", err)
	}
	if len(gotWire) != 3 || gotWire[0].Title != `Bob's "New" Note` || gotWire[0].Subtitle != "Blank document" {
		t.Fatalf("decoded staticShortcuts = %+v", gotWire)
	}

	// Verify Linux .desktop Actions= and [Desktop Action <id>] sections across packaged and staged forms.
	entryBytes, err := p.linuxDesktopEntry("/opt/notes/Notes", nil)
	if err != nil {
		t.Fatalf("linuxDesktopEntry: %v", err)
	}
	entry := string(entryBytes)
	for _, want := range []string{
		"Actions=shortcut-1;notes-new;notes-new-2;\n",
		"[Desktop Action shortcut-1]\nName=Bob's \"New\" Note\nIcon=document-new\nExec=\"/opt/notes/Notes\" \"--nsgo-shortcut=notes://new?title=hello%%20world&blank=1\"\n",
		"[Desktop Action notes-new]\nName=New Draft\nExec=\"/opt/notes/Notes\" \"--nsgo-shortcut=notes://draft\"\n",
		"[Desktop Action notes-new-2]\nName=New Copy\nExec=\"/opt/notes/Notes\" \"--nsgo-shortcut=notes://copy\"\n",
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("Linux .desktop entry missing %q:\n%s", want, entry)
		}
	}

	stagedBytes, err := p.linuxDesktopEntry("Notes", nil)
	if err != nil {
		t.Fatalf("staged linuxDesktopEntry: %v", err)
	}
	if validate, err := exec.LookPath("desktop-file-validate"); err == nil {
		for name, content := range map[string]string{"deb": entry, "staged": string(stagedBytes)} {
			path := filepath.Join(t.TempDir(), p.ID+".desktop")
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.CommandContext(t.Context(), validate, path).CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("%s desktop-file-validate: %v\n%s\n%s", name, err, out, content)
			}
		}
	}
}
