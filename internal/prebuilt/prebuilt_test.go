package prebuilt

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	files, err := Parse("# a comment\nversion 1\nurl https://example.com/r/\n\nfile linux-amd64 lib.so 12 " + sum + "\n")
	want := File{Key: "linux-amd64", Name: "lib.so", URL: "https://example.com/r/lib.so", Size: 12, SHA256: sum}
	if err != nil || len(files) != 1 || files[0] != want {
		t.Fatalf("Parse = %+v, %v; want %+v", files, err, want)
	}
	for _, bad := range []string{
		"file linux-amd64 lib.so 12 " + sum,
		"url https://example.com\nfile linux-amd64 ../lib.so 12 " + sum,
		"url https://example.com\nfile linux-amd64 lib.so 0 " + sum,
		"url https://example.com\nfile linux-amd64 lib.so 12 abc",
		"mirror https://example.com",
	} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) took it", bad)
		}
	}
}

func TestVersion(t *testing.T) {
	if v, err := Version("# c\nversion 12-2\nurl x\n"); err != nil || v != "12-2" {
		t.Errorf("%q, %v", v, err)
	}
	if _, err := Version("url x\n"); err == nil {
		t.Error("found a version where there is none")
	}
}
