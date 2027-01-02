package harmony

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"
	"github.com/nsgo-dev/nsgo/cmd/nsgo/internal/jsvm"
)

func hapFile(t *testing.T, hap, name string) []byte {
	t.Helper()
	z, err := zip.OpenReader(hap)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	return nil
}

// TestPackageRegistersFileTypes checks that a HAP opens documents by the system's types, by its own declared for an extension the system has none for, under the bundle it installs as, and by media types.
func TestPackageRegistersFileTypes(t *testing.T) {
	site := t.TempDir()
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	pack := func(types ...FileType) (string, error) {
		return Package(t.TempDir(), site, "Flow", "dev.example.flow", "1.0.0", 1, Options{Orientation: "portrait", FileTypes: types})
	}
	hap, err := pack(
		FileType{Type: "flow", Name: "Flow & File", Extensions: []string{"Flow", "flowx"}, MIME: []string{"application/x-flow"}},
		FileType{Type: "imported.pdf", Name: "PDF", Extensions: []string{"PDF"}})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := BundleOf(hap)
	if err != nil {
		t.Fatal(err)
	}
	var module struct {
		Module struct {
			Abilities []struct {
				Orientation string
				Skills      []struct {
					Actions []string
					URIs    []struct{ Scheme, Type, LinkFeature string }
				}
			}
		}
	}
	if err := json.Unmarshal(hapFile(t, hap, "module.json"), &module); err != nil {
		t.Fatal(err)
	}
	ability := module.Module.Abilities[0]
	if ability.Orientation != "portrait" || len(ability.Skills) != 3 {
		t.Fatalf("the ability lost what it had: %+v", ability)
	}
	skill := ability.Skills[2]
	var types []string
	for _, u := range skill.URIs {
		if u.Scheme != "file" || u.LinkFeature != "FileOpen" {
			t.Errorf("the skill takes %+v, want a file to open", u)
		}
		types = append(types, u.Type)
	}
	if !slices.Equal(skill.Actions, []string{"ohos.want.action.viewData"}) ||
		!slices.Equal(types, []string{bundle + ".flow", "application/x-flow", "com.adobe.pdf"}) {
		t.Errorf("the skill opens %q with %q", types, skill.Actions)
	}
	var utd struct {
		UniformDataTypeDeclarations []struct {
			TypeId, Description                  string
			BelongingToTypes, FilenameExtensions []string
		}
	}
	if err := json.Unmarshal(hapFile(t, hap, "resources/rawfile/arkdata/utd/utd.json5"), &utd); err != nil {
		t.Fatal(err)
	}
	if d := utd.UniformDataTypeDeclarations; len(d) != 1 || d[0].TypeId != bundle+".flow" || d[0].Description != "Flow & File" ||
		!slices.Equal(d[0].BelongingToTypes, []string{"general.file"}) || !slices.Equal(d[0].FilenameExtensions, []string{".flow", ".flowx"}) {
		t.Errorf("the HAP declares %+v", d)
	}

	for _, types := range [][]FileType{nil, {{Type: "imported.pdf", Extensions: []string{"pdf"}}}} {
		if hap, err = pack(types...); err != nil {
			t.Fatal(err)
		}
		if data := hapFile(t, hap, "resources/rawfile/arkdata/utd/utd.json5"); data != nil {
			t.Errorf("a HAP without types of its own declares %s", data)
		}
	}
	if _, err := pack(FileType{Type: strings.Repeat("a", 100), Extensions: []string{"flow"}}); err == nil {
		t.Error("a type longer than the system takes was packaged")
	}
}

// TestOpenedFilesLogic runs OpenedFiles.ets: which URIs a Want opens as documents, their names, and that they are imported in order past one that fails.
func TestOpenedFilesLogic(t *testing.T) {
	source, err := templates.ReadFile("templates/entry/src/main/ets/pages/OpenedFiles.ets")
	if err != nil {
		t.Fatal(err)
	}
	js := api.Transform(string(source), api.TransformOptions{Loader: api.LoaderTS, Format: api.FormatIIFE, GlobalName: "openedfiles"})
	if len(js.Errors) > 0 {
		t.Fatal(js.Errors)
	}
	vm := jsvm.New()
	run := func(code string) string {
		t.Helper()
		v, err := vm.RunString(code)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return v.String()
	}
	run(string(js.Code))
	for _, tc := range []struct{ uri, want string }{
		{`'file://docs/storage/Users/a.flow'`, "file://docs/storage/Users/a.flow"},
		{`'FILE://media/Photo/1/a.jpg'`, "FILE://media/Photo/1/a.jpg"},
		{`'file://com.example.app/data/storage/el2/base/files/secret'`, ""},
		{`'file:///data/storage/el2/base/files/secret'`, ""},
		{`'nsgo://settings'`, ""},
		{`undefined`, ""},
	} {
		if got := run(`openedfiles.openedFile(` + tc.uri + `, 'com.example.app')`); got != tc.want {
			t.Errorf("openedFile(%s) = %q, want %q", tc.uri, got, tc.want)
		}
	}
	if got := run(`['计划 1.flow', '../a', '..', ' ', 'a\nb'].map(openedfiles.openedName).join('|')`); got != "计划 1.flow|.._a|file|file|a_b" {
		t.Errorf("the names are %q", got)
	}
	run(`
		var log = [], waiting = [];
		var files = new openedfiles.OpenedFiles(
			uri => new Promise((resolve, reject) => { log.push('copy ' + uri); waiting.push({ resolve, reject }); }),
			path => log.push('open ' + path), e => log.push('failed ' + e.message));
		files.open(['a', 'b']);
		files.open(['c']);
	`)
	run(`waiting.shift().resolve('/a')`)
	run(`waiting.shift().reject(new Error('b'))`)
	run(`waiting.shift().resolve('/c')`)
	run(`files.open(['d'])`)
	if got, want := run(`log.join(',')`), "copy a,open /a,copy b,failed b,copy c,open /c,copy d"; got != want {
		t.Errorf("the imports ran %q, want %q", got, want)
	}
}

// TestHostOpensFiles checks the wiring a Want's document takes to the engine, which only a device runs.
func TestHostOpensFiles(t *testing.T) {
	for path, wants := range map[string][]string{
		"templates/entry/src/main/ets/entryability/EntryAbility.ets": {"openedFile(want.uri, this.context.abilityInfo.bundleName)", "isFileURI(want.uri) ? ''", "'nsgoFiles'"},
		"templates/entry/src/main/ets/pages/Index.ets":               {"'nsgoFiles'", "this.host.openFiles()", "this.send('openedfiles'"},
	} {
		source, err := templates.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(source), want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}
