package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestAllowFile checks which graphics commands ask before their file is read,
// however the output is split, and that a refused one reads nothing.
func TestAllowFile(t *testing.T) {
	loadLib(t)
	if runtime.GOOS == "js" {
		t.Skip("the browser reads no files")
	}
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "tty-graphics-protocol-good.png"), filepath.Join(dir, "tty-graphics-protocol-bad.png")
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	const ok, refused = "\x1b_Gi=1;OK\x1b\\", "\x1b_Gi=1;EINVAL: unsupported medium\x1b\\"
	for _, c := range []struct {
		name, out string
		asks      []string
		reply     string
	}{
		{"file", "\x1b_Ga=t,i=1,f=100,t=f;" + enc(good) + "\x1b\\", []string{good}, ok},
		{"refused", "\x1b_Ga=t,i=1,f=100,t=f;" + enc(bad) + "\x1b\\", []string{bad}, refused},
		{"temporary", "\x1b_Ga=T,i=1,f=100,t=t;" + enc(good) + "\x1b\\", []string{good}, ok},
		{"temporary refused", "\x1b_Ga=T,i=1,f=100,t=t;" + enc(bad) + "\x1b\\", []string{bad}, refused},
		{"no padding", "\x1b_Ga=t,i=1,f=100,t=f;" + strings.TrimRight(enc(bad), "=") + "\x1b\\", []string{bad}, refused},
		{"more chunks to come", "\x1b_Ga=t,i=1,f=100,t=f,m=1;" + enc(bad) + "\x1b\\\x1b_Gm=0;\x1b\\", []string{bad}, ""},
		{"probe", "\x1b_Ga=q,i=1,f=100,t=t;" + enc(bad) + "\x1b\\", nil, ok},
		{"last medium", "\x1b_Ga=t,i=1,t=d,f=100,t=f;" + enc(bad) + "\x1b\\", []string{bad}, refused},
		{"no base64", "\x1b_Ga=t,i=1,f=100,t=f;!" + enc(bad) + "\x1b\\", nil, ""},
		{"other introducers", "\x9fGa=t,i=1,f=100,t=t;" + enc(bad) + "\x1b\\\x1b\xc2_Ga=t,i=1,f=100,t=t;" + enc(bad) + "\x1b\\", nil, ""},
		{"long control data", "\x1b_Ga=t,i=1,f=100,t=f" + strings.Repeat(",z=1", 1200) + ";" + enc(bad) + "\x1b\\", nil, ""},
		{"quiet", "\x1b_Ga=t,i=1,f=100,t=f,q=2;" + enc(bad) + "\x1b\\", []string{bad}, ""},
		{"no answer asked for", "\x1b_Ga=T,f=100,t=f;" + enc(bad) + "\x1b\\", []string{bad}, ""},
		{"direct", "\x1b_Ga=t,i=1,f=100,t=d;" + base64.StdEncoding.EncodeToString(picture.Bytes()) + "\x1b\\", nil, ok},
		{"default", "\x1b_Ga=t,i=1,f=100;" + base64.StdEncoding.EncodeToString(picture.Bytes()) + "\x1b\\", nil, ok},
	} {
		for _, size := range []int{1, 7, 1 << 20} {
			for _, f := range []string{good, bad} {
				if err := os.WriteFile(f, picture.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var asks []string
			var reply strings.Builder
			term, err := NewTerminal(80, 24, Effects{
				WritePTY:  func(p []byte) { reply.Write(p) },
				AllowFile: func(path string) bool { asks = append(asks, path); return path == good },
			})
			if err != nil {
				t.Fatal(err)
			}
			term.SetImageLimit(1 << 20)
			term.SetImageMediums(dir)
			for chunk := range slices.Chunk([]byte(c.out+"after"), size) {
				term.Write(chunk)
			}
			if !slices.Equal(asks, c.asks) {
				t.Errorf("%s by %d: asked for %q, want %q", c.name, size, asks, c.asks)
			}
			if c.reply != "" && reply.String() != c.reply || c.reply == "" && strings.Contains(reply.String(), "OK") {
				t.Errorf("%s by %d: the answer is %q, want %q", c.name, size, reply.String(), c.reply)
			}
			if text, _ := term.RowText(0); !strings.HasPrefix(string(text), "after") && c.reply == refused {
				t.Errorf("%s by %d: the text after it is %q", c.name, size, string(text))
			}
			if _, err := os.Stat(bad); err != nil {
				t.Errorf("%s by %d: the refused file is gone: %v", c.name, size, err)
			}
			term.Free()
		}
	}
}

// TestAllowedFileMovesRows checks that a picture sent by file reports the rows
// it scrolls, as one sent directly does.
func TestAllowedFileMovesRows(t *testing.T) {
	loadLib(t)
	if runtime.GOOS == "js" {
		t.Skip("the browser reads no files")
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(file, picture.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	for medium, payload := range map[string][]byte{"d": picture.Bytes(), "f": []byte(file)} {
		moves := 0
		term, err := NewTerminal(20, 5, Effects{
			AllowFile: func(string) bool { return true },
			MoveRows:  func(_ RowMove, write func()) { moves++; write() },
		})
		if err != nil {
			t.Fatal(err)
		}
		term.SetImageLimit(1 << 20)
		term.SetImageMediums("")
		term.SetScrollback(0)
		term.Write([]byte("top\x1b[5;1H"))
		ref := term.TrackScreenRow(0)
		term.Write([]byte("\x1b_Ga=T,i=1,f=100,r=3,c=3,t=" + medium + ";" + base64.StdEncoding.EncodeToString(payload) + "\x1b\\"))
		if text, _ := term.RowText(0); strings.HasPrefix(string(text), "top") {
			t.Errorf("t=%s: the picture did not scroll the screen", medium)
		}
		if moves != 1 {
			t.Errorf("t=%s: rows moved %d times, want 1", medium, moves)
		}
		term.UntrackRow(ref)
		term.Free()
	}
}
