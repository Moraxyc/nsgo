package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFileTypesRegisterInThePlist(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": `name: Flow
id: me.oneo.flow
file_types:
  - name: Flow File
    extensions: [flow]
    mime: [application/x-me.oneo.flow.flow]
  - name: Markdown
    id: net.daringfireball.markdown
    extensions: [md, markdown]
    role: viewer
    conforms: [public.plain-text]
`})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.FileTypes[0].ID; got != "me.oneo.flow.flow" {
		t.Errorf("the default type is %q", got)
	}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := writePlist(path, p, macPlist, p.fileTypesPlist()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	plist := string(data)
	exported, imported, _ := strings.Cut(plist[strings.Index(plist, "UTExportedTypeDeclarations"):], "UTImportedTypeDeclarations")
	for _, want := range []string{
		"<key>CFBundleTypeRole</key><string>Editor</string>",
		"<key>LSHandlerRank</key><string>Owner</string>",
		"<key>CFBundleTypeRole</key><string>Viewer</string>",
		"<key>LSHandlerRank</key><string>Alternate</string>",
		"<key>public.mime-type</key><array><string>application/x-me.oneo.flow.flow</string></array>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("Info.plist lacks %q:\n%s", want, plist)
		}
	}
	if !strings.Contains(exported, "<string>me.oneo.flow.flow</string>") || !strings.Contains(exported, "<string>public.data</string>") {
		t.Errorf("the app's own type is not exported:\n%s", exported)
	}
	if !strings.Contains(imported, "<array><string>md</string><string>markdown</string></array>") ||
		strings.Contains(imported, "me.oneo.flow.flow") {
		t.Errorf("another's type is not imported:\n%s", imported)
	}
	if lint, err := exec.LookPath("plutil"); err == nil {
		if out, err := exec.Command(lint, "-lint", path).CombinedOutput(); err != nil {
			t.Errorf("plutil: %s", out)
		}
	}
}

func TestFileTypesAreChecked(t *testing.T) {
	for yaml, want := range map[string]string{
		"- name: Flow\n  extensions: [.flow]":                               "not .flow",
		"- name: Flow":                                                      "extensions is required",
		"- extensions: [flow]":                                              "name is required",
		"- name: Flow\n  extensions: [flow]\n  role: owner":                 "role is \"owner\"",
		"- name: Flow\n  extensions: [flow]\n  icon: flow.gif":              "neither an .icns, a .png nor an .svg",
		"- name: A\n  extensions: [flow]\n- name: B\n  extensions: [flow]":  "listed twice",
		"- name: Flow\n  extensions: [flow]\n  mime: [video/*]":             "not a media type",
		"- name: Flow\n  extensions: [flow]\n  mime: ['video/mp4;foo=bar']": "not a media type",
		"- name: Flow\n  extensions: [flow]\n  mime: [video/mp4/extra]":     "not a media type",
		"- name: Folder\n  folders: true\n  extensions: [flow]":             "cannot also list extensions",
		"- name: Folder\n  folders: true\n  conforms: [public.data]":        "cannot set conforms",
		"- name: Folder\n  folders: true\n  id: com.example.folder":         "folders uses public.folder",
		"- folders: true\n- name: Project\n  folders: true":                 "listed twice",
		"- name: Flow\n  extensions: [flow]\n  platforms: []":               "list at least one of macos, ios, windows, linux, android, harmonyos",
		"- name: Flow\n  extensions: [flow]\n  platforms: [mac]":            "\"mac\" is not one of macos, ios, windows, linux, android, harmonyos",
		"- name: Flow\n  extensions: [flow]\n  platforms: [macos, macos]":   "\"macos\" is listed twice",
	} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"nsgo.yaml": "name: Flow\nfile_types:\n" + yamlItems(yaml)})
		if _, err := load(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", yaml, err, want)
		}
	}
}

func yamlItems(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ") + "\n"
}

func TestFileTypesRegisterInTheIOSPlist(t *testing.T) {
	p := &project{Name: "Documents", ID: "dev.nsgo.documents", FileTypes: []fileType{
		{Name: "Document & Notes", ID: "dev.nsgo.documents.note", Extensions: []string{"note"}, MIME: []string{"application/x-nsgo-note"}, Icon: "note.icns"},
		{Name: "Plain text", ID: "public.plain-text", Extensions: []string{"txt"}, Role: "viewer", Conforms: []string{"public.text"}},
	}}
	extra := p.iosFileTypesPlist(iOS)
	for _, want := range []string{
		"<key>CFBundleDocumentTypes</key>",
		"<key>UTExportedTypeDeclarations</key>",
		"<key>UTImportedTypeDeclarations</key>",
		"<key>LSItemContentTypes</key><array><string>dev.nsgo.documents.note</string></array>",
		"<key>CFBundleTypeName</key><string>Document &amp; Notes</string>",
		"<key>CFBundleTypeRole</key><string>Viewer</string>",
		"<key>public.mime-type</key><array><string>application/x-nsgo-note</string></array>",
		"<key>LSSupportsOpeningDocumentsInPlace</key><false/>",
	} {
		if !strings.Contains(extra, want) {
			t.Errorf("iOS document declaration lacks %q", want)
		}
	}
	if strings.Contains(extra, ".icns") || strings.Contains(extra, "CFBundleTypeIconFile") || strings.Contains(extra, "UTTypeIconFile") {
		t.Fatal("the iOS bundle declared macOS document icons")
	}
	if !strings.Contains(p.fileTypesPlist(), "dev.nsgo.documents.note.icns") {
		t.Fatal("the macOS document icon was lost")
	}
	if got := p.iosFileTypesPlist(tvOS); got != "" {
		t.Fatalf("an Apple TV declared documents: %s", got)
	}
	p.clipParent = "dev.nsgo.parent"
	if got := p.iosFileTypesPlist(iOS); got != "" {
		t.Fatalf("an App Clip declared documents: %s", got)
	}
	if got := (&project{}).iosFileTypesPlist(iOS); got != "" {
		t.Fatalf("an app without file types declared documents: %s", got)
	}
}

func TestFileTypesFolders(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": `name: Flow
id: me.oneo.flow
file_types:
  - name: Project Folder
    folders: true
`})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.FileTypes) != 1 || !p.FileTypes[0].Folders || p.FileTypes[0].ID != "public.folder" {
		t.Fatalf("loaded folder file type = %+v", p.FileTypes)
	}

	// macOS Info.plist lists public.folder with Alternate rank and no UTI declaration.
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := writePlist(path, p, macPlist, p.fileTypesPlist()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	plist := string(data)
	for _, want := range []string{
		"<key>CFBundleDocumentTypes</key>",
		"<key>CFBundleTypeName</key><string>Project Folder</string>",
		"<key>CFBundleTypeRole</key><string>Editor</string>",
		"<key>LSHandlerRank</key><string>Alternate</string>",
		"<key>LSItemContentTypes</key><array><string>public.folder</string></array>",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("macOS Info.plist lacks %q:\n%s", want, plist)
		}
	}
	if strings.Contains(plist, "UTExportedTypeDeclarations") || strings.Contains(plist, "UTImportedTypeDeclarations") {
		t.Errorf("macOS Info.plist declared a UTI for public.folder:\n%s", plist)
	}
	if lint, err := exec.LookPath("plutil"); err == nil {
		if out, err := exec.Command(lint, "-lint", path).CombinedOutput(); err != nil {
			t.Errorf("plutil: %s", out)
		}
	}

	// iOS omits folder-only entries.
	if got := p.iosFileTypesPlist(iOS); got != "" {
		t.Errorf("iOS Info.plist included folders entry: %s", got)
	}

	// Linux adds inode/directory with no shared-mime-info XML.
	types, defs, err := p.linuxFileTypes()
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 1 || types[0] != "inode/directory" || len(defs) != 0 {
		t.Errorf("linuxFileTypes = (%v, %q), want ([inode/directory], empty)", types, defs)
	}

	// The Windows installer gives Explorer's folders a verb for the app instead of a ProgID.
	plan, err := windowsInstallerPlan(t.Context(), p, t.TempDir(), "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.FileTypes) != 0 || !plan.Folders {
		t.Errorf("windows installer FileTypes = %+v, Folders = %v; want no ProgID and the folder verb", plan.FileTypes, plan.Folders)
	}
	p.FileTypes[0].Platforms = []string{"macos", "linux"}
	if plan, err := windowsInstallerPlan(t.Context(), p, t.TempDir(), "amd64"); err != nil || plan.Folders {
		t.Errorf("a folder type for macOS and Linux alone gave Windows the folder verb: %v", err)
	}
}

func TestFileTypesRegisterOnTheirPlatforms(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": `name: Viewer
id: dev.example.viewer
file_types:
  - name: JPEG image
    id: public.jpeg
    extensions: [jpg]
    mime: [image/jpeg]
    role: viewer
  - name: MPEG-4 movie
    id: public.mpeg-4
    extensions: [mp4]
    mime: [video/mp4]
    role: viewer
    platforms: [macos]
  - name: Notes
    extensions: [note]
    icon: note.icns
    platforms: [windows, linux]
quicklook:
  main: ./cmd/quicklook
`, "note.icns": "icns"})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.FileTypes[0].On("web") {
		t.Error("default platforms matched non-file-type platform web")
	}
	if !slices.Equal(p.QuickLook.Types, []string{"public.jpeg", "public.mpeg-4"}) {
		t.Errorf("QuickLook previews %v, not the types macOS registers", p.QuickLook.Types)
	}
	if strings.Contains(macConfigInputs(p), "note.icns") {
		t.Error("macConfigInputs fingerprinted the icon of a type macOS does not register")
	}

	mac := p.fileTypesPlist()
	for _, want := range []string{"<string>public.jpeg</string>", "<string>public.mpeg-4</string>"} {
		if !strings.Contains(mac, want) {
			t.Errorf("macOS lacks %s:\n%s", want, mac)
		}
	}
	if strings.Contains(mac, "dev.example.viewer.note") || strings.Contains(mac, "UTExportedTypeDeclarations") {
		t.Errorf("macOS registers the Windows and Linux type:\n%s", mac)
	}
	resources := t.TempDir()
	if err := p.writeFileTypeIcons(resources); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(resources); len(entries) != 0 {
		t.Errorf("macOS carries the icon of a type it does not register: %v", entries)
	}

	ios := p.iosFileTypesPlist(iOS)
	if !strings.Contains(ios, "<string>public.jpeg</string>") || strings.Contains(ios, "public.mpeg-4") || strings.Contains(ios, "dev.example.viewer.note") {
		t.Errorf("iOS registers other platforms' types:\n%s", ios)
	}

	types, definitions, err := p.linuxFileTypes()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"image/jpeg", "application/x-dev.example.viewer.note"}; !slices.Equal(types, want) {
		t.Errorf("Linux registers %v; want %v", types, want)
	}
	if !strings.Contains(string(definitions), "*.note") {
		t.Errorf("Linux lacks the note definition:\n%s", definitions)
	}

	plan, err := windowsInstallerPlan(t.Context(), p, t.TempDir(), "x64")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range plan.FileTypes {
		names = append(names, f.Name)
	}
	if want := []string{"JPEG image", "Notes"}; !slices.Equal(names, want) {
		t.Errorf("the Windows setup registers %v; want %v", names, want)
	}
	manifest, err := msixManifest(p, "x64")
	if err != nil {
		t.Fatal(err)
	}
	if m := string(manifest); !strings.Contains(m, ">.jpg<") || !strings.Contains(m, ">.note<") || strings.Contains(m, ".mp4") {
		t.Errorf("the MSIX registers other platforms' types:\n%s", m)
	}

	p.FileTypes = p.FileTypes[1:2]
	if p.iosFileTypesPlist(iOS) != "" {
		t.Error("iOS declares documents when no type is registered there")
	}
	if p.linuxRegisters() {
		t.Error("Linux refreshes its caches when no type is registered there")
	}
	if types, _, _ := p.linuxFileTypes(); len(types) != 0 {
		t.Errorf("Linux registers %v", types)
	}
}
