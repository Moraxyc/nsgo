package updatemanifest

import (
	"bytes"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// generic is n as YAML's decoder gives it into an any.
func generic(n *node) any {
	switch n.kind {
	case mappingNode:
		m := map[string]any{}
		for i, k := range n.keys {
			m[k] = generic(n.values[i])
		}
		return m
	case sequenceNode:
		var s []any
		for _, v := range n.values {
			s = append(s, generic(v))
		}
		return s
	}
	if n.plain && plainInt(n.text) {
		v, _ := strconv.Atoi(n.text)
		return v
	}
	return n.text
}

// sameAsYAML fails t unless YAML reads data as parseYAML does.
func sameAsYAML(t *testing.T, data []byte) {
	t.Helper()
	root, err := parseYAML(data)
	if err != nil {
		return
	}
	var want any
	if err := yaml.Unmarshal(data, &want); err != nil {
		t.Fatalf("parseYAML read what YAML refuses (%v):\n%s", err, data)
	}
	if got := generic(root); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseYAML read\n%#v\nYAML reads\n%#v\nfrom\n%q", got, want, data)
	}
}

var yamlSeeds = []string{
	"a: 1\n",
	"a: b\nc: \"d e\"\n",
	"a:\n  b: 1\n  c:\n    - x\n    - \"y\"\n",
	"a:\n  - b: 1\n    c: two\n  - b: 2\n",
	"notes: |-\n  line one\n\n  - item\n    indented\nnext: 1\n",
	"q: \"tab\\there \\u00e9\\u2028 \\\"quoted\\\" back\\\\slash\"\n",
	"s: \"\"\n",
	"k: yes\n",
	"k: 012\n",
	"k: 1.2\n",
	"k: a:b\n",
	"k: |-\n   leading\n",
	"k: |-\n  a\n  \n  b\n",
	"k: |-\n  trailing \n",
	"a: 1\nb:\n  - 1\n  -  2\n",
	"a:\n- b\n",
	"a: \"x\" \n",
	"a: \"\\ud800\"\n",
	"\ufeffa: 1\n",
	"a: 1\r\n",
	"a: \"\u0085\"\n",
	"x: |-\n  a\n\tb\n",
	"zh-Hans: x\nA_b-1:\n  pt-BR: 2\n",
	"No: 1\n",
	"NULL: x\n",
}

func TestParsesAsYAMLDoes(t *testing.T) {
	for _, seed := range yamlSeeds {
		sameAsYAML(t, []byte(seed))
	}
	for _, bad := range []string{"k: yes\n", "k: 012\n", "k: 1.2\n", "k: a:b\n", "k: |-\n   leading\n", "a:\n- b\n", "a: \"x\" \n", "a: \"\\ud800\"\n", "\ufeffa: 1\n", "a: 1\r\n", "a: 1", "a: \"\u0085\"\n", "a: 1\na: 2\n", "a: 1\n\nb: 2\n", "# c\na: 1\n", "a: [1]\n", "a: &x 1\n", "a: !!str 1\n", "---\na: 1\n", "a:\n", "k: |-\n  a\n  \n  b\n", "No: 1\n", "NULL: x\n", "1a: x\n", "_a: x\n"} {
		if _, err := parseYAML([]byte(bad)); err == nil {
			t.Errorf("parseYAML(%q) read it", bad)
		}
	}
}

func TestUnquoteUEscapeRange(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{`"\u0000"`, "\x00"},
		{`"\u00e9"`, "é"},
		{`"\uffff"`, "\uffff"},
	} {
		got, err := unquote(tc.text)
		if err != nil || got != tc.want {
			t.Errorf("unquote(%s) = %q, %v; want %q", tc.text, got, err, tc.want)
		}
	}
}

func FuzzParseYAML(f *testing.F) {
	for _, seed := range yamlSeeds {
		f.Add([]byte(seed))
	}
	for _, m := range []Manifest{sampleManifest(), sampleFeed()} {
		data, _ := m.Marshal()
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		sameAsYAML(t, data)
		// Parse never panics, and what it reads it writes the same.
		file, err := Parse(data)
		if err != nil {
			return
		}
		out, err := file.Marshal()
		if err != nil {
			t.Fatalf("Marshal of what Parse read: %v", err)
		}
		again, err := Parse(out)
		if err != nil || !reflect.DeepEqual(again.Manifest, file.Manifest) {
			t.Fatalf("Parse(Marshal(m)) = %+v, %v; want %+v", again, err, file.Manifest)
		}
	})
}

// Whatever string a manifest holds, written as a scalar or literal block, the parser and YAML read back.
func FuzzWriteString(f *testing.F) {
	for _, s := range []string{"", "plain", "1.2.0", "two words", "a\nb", "a\n\nb", " lead\nx", "trail \nx", "x\n", "\t", "\"\\", "é\u2028\u0085\ufeff", "yes", "Null", "a: b", "# c", "- x", "|-", "x\n  y\n\tz"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		var w writer
		w.value("", "k", s)
		w.open("", "l")
		w.value("  - ", "k", s)
		w.value("    ", "j", s)
		data := w.b
		root, err := parseYAML(data)
		if err != nil {
			t.Fatalf("parseYAML(%q): %v", data, err)
		}
		item := root.get("l").values[0]
		if got := []string{root.get("k").text, item.get("k").text, item.get("j").text}; got[0] != s || got[1] != s || got[2] != s {
			t.Fatalf("wrote %q, read %q", s, got)
		}
		sameAsYAML(t, data)
	})
}

// Apps verify manifests, so the package links no YAML library, nor anything outside the standard library but the module's update keys and version order.
func TestLinksNoYAMLLibrary(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.Bytes())
	}
	for pkg := range strings.FieldsSeq(string(out)) {
		switch pkg {
		case "github.com/nsgo-dev/nsgo/internal/updatemanifest", "github.com/nsgo-dev/nsgo/internal/appcast", "github.com/nsgo-dev/nsgo/updater/updatekey":
		default:
			t.Errorf("links %s", pkg)
		}
	}
}
