package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
)

func mobileFileTypes(t *testing.T) *project {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"nsgo.yaml": `name: Flow
id: me.oneo.flow
file_types:
  - name: Flow File
    extensions: [flow]
  - name: Table
    id: public.comma-separated-values-text
    extensions: [CSV]
    mime: [text/csv, text/x-table]
  - name: Film
    id: public.mpeg-4
    extensions: [mp4]
    platforms: [macos]
  - name: Project Folder
    folders: true
`})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestFileTypesRegisterInTheAndroidManifest checks the types Android opens documents by: an extension's as Android itself names it, which is no known type for the app's own.
func TestFileTypesRegisterInTheAndroidManifest(t *testing.T) {
	p := mobileFileTypes(t)
	m, err := androidBaseManifest(p, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"application/octet-stream", "text/csv", "text/x-table", "text/comma-separated-values"}
	if !slices.Equal(m.FileTypes, want) {
		t.Errorf("the package opens %q, want %q", m.FileTypes, want)
	}
	// The host app's activity, not the library, opens documents.
	if aar := aarManifest(false, nil, false, false, false, false, false, false, apk.FCM{}, ""); strings.Contains(aar, "android.intent.action.VIEW") {
		t.Error("an embedded library registers documents")
	}
}

func TestFileTypesRegisterInTheHAP(t *testing.T) {
	types := mobileFileTypes(t).harmonyFileTypes()
	if len(types) != 2 || types[0].Type != "flow" || types[1].Type != "imported.public.comma-separated-values-text" ||
		!slices.Equal(types[0].Extensions, []string{"flow"}) || !slices.Equal(types[1].MIME, []string{"text/csv", "text/x-table"}) {
		t.Errorf("the HAP's types are %+v", types)
	}
}
