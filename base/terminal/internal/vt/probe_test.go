package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func probeTerminal(t *testing.T, limit uint64) (*Terminal, *bytes.Buffer) {
	t.Helper()
	loadLib(t)
	var out bytes.Buffer
	term, err := NewTerminal(20, 5, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Free)
	term.SetImageLimit(limit)
	// A browser guest has no temp directory to make; the setter's own
	// result there still decides the mediums it claims.
	dir := "/tmp"
	if runtime.GOOS != "js" {
		dir = t.TempDir()
	}
	term.SetImageMediums(dir)
	return term, &out
}

func onePixelPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A probe asks whether its declared image could be stored, its payload
// aside: dummy payloads, a bare probe and a PNG whose dimensions are not
// declared all earn OK, as programs rely on to detect graphics support.
func TestKittyProbe(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)
	png1 := base64.StdEncoding.EncodeToString(onePixelPNG(t))
	zero16 := base64.StdEncoding.EncodeToString(make([]byte, 16))
	for _, c := range []struct {
		name  string
		probe string
		file  bool // needs the file medium
	}{
		{"file dummy", "\x1b_Gi=31,s=32,v=32,a=q,t=f,f=24;AAAA\x1b\\", true},
		{"direct dummy", "\x1b_Gi=31,s=32,v=32,a=q,t=d,f=24;AAAA\x1b\\", false},
		{"zero dummy", "\x1b_Gi=31,s=2,v=2,a=q,f=24;" + zero16 + "\x1b\\", false},
		{"png no dims", "\x1b_Gi=31,a=q,f=32;" + png1 + "\x1b\\", false},
		{"png dims", "\x1b_Gi=31,s=1,v=1,a=q,f=32;" + png1 + "\x1b\\", false},
		{"bare", "\x1b_Gi=31,a=q\x1b\\", false},
		{"docs valid", "\x1b_Gi=31,s=1,v=1,a=q,f=24;AAAA\x1b\\", false},
		{"png f100", "\x1b_Gi=31,a=q,f=100;" + png1 + "\x1b\\", false},
		{"png f100 dims", "\x1b_Gi=31,s=1,v=1,a=q,f=100;" + png1 + "\x1b\\", false},
	} {
		out.Reset()
		term.Write([]byte(c.probe))
		got := out.String()
		if c.file && !term.mediumFile {
			if strings.Contains(got, ";OK\x1b\\") || !strings.Contains(got, "EINVAL") {
				t.Errorf("%s: no file medium here, reply %q, want EINVAL", c.name, got)
			}
			continue
		}
		if !strings.Contains(got, ";OK\x1b\\") {
			t.Errorf("%s: reply %q, want OK", c.name, got)
		}
	}
	// A format the library lacks, conflicting identifiers, and dimensions
	// past its limit keep their refusal.
	for _, c := range []struct{ name, probe string }{
		{"unknown format", "\x1b_Gi=31,s=1,v=1,a=q,f=42;AAAA\x1b\\"},
		{"oversize side", "\x1b_Gi=31,s=10001,v=1,a=q,f=24;AAAA\x1b\\"},
		{"oversize single axis", "\x1b_Gi=31,s=10001,a=q,f=24;AAAA\x1b\\"},
		{"id and number", "\x1b_Gi=31,I=1,s=1,v=1,a=q,f=24;AAAA\x1b\\"},
	} {
		out.Reset()
		term.Write([]byte(c.probe))
		if got := out.String(); strings.Contains(got, ";OK\x1b\\") || !strings.Contains(got, "EINVAL") {
			t.Errorf("%s: reply %q, want an EINVAL", c.name, got)
		}
	}
	// A probe stores nothing: an image already there keeps its pixels.
	sendPNG(term, 7, onePixelPNG(t))
	before, ok := term.Image(7)
	if !ok {
		t.Fatal("stored image 7 missing")
	}
	term.Write([]byte("\x1b_Gi=7,s=2,v=2,a=q,f=24;AAAA\x1b\\"))
	if after, ok := term.Image(7); !ok || after.Generation != before.Generation || !bytes.Equal(after.Pixels, before.Pixels) {
		t.Errorf("probe changed image 7: (%+v, %v), want generation %d", after, ok, before.Generation)
	}
}

// Storing is bounded by the limit: a declared image over it, and any
// image at a zero limit, earn no OK.
func TestKittyProbeLimits(t *testing.T) {
	term, out := probeTerminal(t, 100)
	term.Write([]byte("\x1b_Gi=31,s=10,v=10,a=q,f=24;AAAA\x1b\\"))
	if got := out.String(); strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("over-limit reply %q, want no OK", got)
	}

	term, out = probeTerminal(t, 0)
	term.Write([]byte("\x1b_Gi=31,s=1,v=1,a=q,f=24;AAAA\x1b\\"))
	if got := out.String(); strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("disabled-storage reply %q, want no OK", got)
	}

	// Large unsigned limits must not overflow signed comparisons.
	term, out = probeTerminal(t, math.MaxUint64)
	term.Write([]byte("\x1b_Gi=31,s=32,v=32,a=q,f=24;AAAA\x1b\\"))
	if got := out.String(); !strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("max-uint64 limit reply %q, want OK", got)
	}
}

// Probes split across Writes, and several in one Write with other
// replies between them, are each answered once, in order, without
// affecting neighboring non-probe replies that share an image ID.
func TestKittyProbeSplitAndOrder(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)
	for _, probe := range []string{
		"\x1b_Gi=31,s=32,v=32,a=q,f=24;AAAA\x1b\\",
		"\x1b_Gi=31,a=q\x1b\\",
	} {
		out.Reset()
		for i := range len(probe) {
			term.Write([]byte(probe[i : i+1]))
		}
		if got := out.String(); strings.Count(got, ";OK\x1b\\") != 1 {
			t.Fatalf("byte-by-byte probe %q: replies %q, want one OK", probe, got)
		}
	}

	out.Reset()
	term.Write([]byte(
		"\x1b_Gi=31,a=q\x1b\\" +
			"\x1b[c" +
			"\x1b_Gi=32,a=q\x1b\\"))
	got := out.String()
	first := strings.Index(got, "i=31;OK")
	da := strings.Index(got, "\x1b[?")
	second := strings.Index(got, "i=32;OK")
	if first < 0 || da < first || second < da {
		t.Errorf("replies out of order: %q (probe %d, DA %d, probe %d)", got, first, da, second)
	}

	// A failing real transmission and a probe with the same ID in one
	// Write: only the probe is rewritten to OK.
	out.Reset()
	term.Write([]byte(
		"\x1b_Ga=t,i=31,s=2,v=2,f=24;AAAA\x1b\\" +
			"\x1b_Ga=q,i=31,s=2,v=2,f=24;AAAA\x1b\\"))
	got = out.String()
	bad := strings.Index(got, "i=31;EINVAL")
	okPos := strings.Index(got, "i=31;OK")
	if bad < 0 || okPos < bad {
		t.Errorf("same-id transmit+probe corrupted: %q (EINVAL %d, OK %d)", got, bad, okPos)
	}

	// An aborted probe leaves no stale decision for a later failing
	// transmission with the same ID.
	out.Reset()
	term.Write([]byte(
		"\x1b_Ga=q,i=31,s=1,v=1,f=24;AAAA\x18" +
			"\x1b_Ga=t,i=31,s=2,v=2,f=24;AAAA\x1b\\"))
	if got := out.String(); strings.Contains(got, ";OK\x1b\\") || !strings.Contains(got, "i=31;EINVAL") {
		t.Errorf("aborted probe leaked into transmit reply: %q", got)
	}
}

// Without SetImageMediums, local file, temp-file and shared-memory
// probes are refused while direct probes still succeed.
func TestKittyProbeMediumsDisabled(t *testing.T) {
	loadLib(t)
	var out bytes.Buffer
	term, err := NewTerminal(20, 5, Effects{
		WritePTY: func(p []byte) { out.Write(p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(term.Free)
	term.SetImageLimit(64 << 20)

	for _, medium := range []string{"f", "t", "s"} {
		out.Reset()
		term.Write([]byte("\x1b_Gi=31,s=1,v=1,a=q,t=" + medium + ",f=24;AAAA\x1b\\"))
		if got := out.String(); strings.Contains(got, ";OK\x1b\\") || !strings.Contains(got, "EINVAL") {
			t.Errorf("disabled medium t=%s: reply %q, want EINVAL", medium, got)
		}
	}
	out.Reset()
	term.Write([]byte("\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\"))
	if got := out.String(); !strings.Contains(got, ";OK\x1b\\") {
		t.Errorf("direct medium with locals disabled: reply %q, want OK", got)
	}
}

// A real transmission by file path stores its image, as Ghostty's app
// accepts it.
func TestKittyImageByFile(t *testing.T) {
	if runtime.GOOS == "js" {
		t.Skip("a browser guest has no files to transmit")
	}
	term, out := probeTerminal(t, 64<<20)
	if !term.mediumFile {
		t.Skip("no file medium here")
	}
	path := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(path, onePixelPNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	enc := base64.StdEncoding.EncodeToString([]byte(path))
	term.Write([]byte("\x1b_Ga=t,f=100,t=f,i=9;" + enc + "\x1b\\"))
	if got := out.String(); !strings.Contains(got, ";OK\x1b\\") {
		t.Fatalf("file transmission reply %q, want OK", got)
	}
	if _, ok := term.Image(9); !ok {
		t.Error("image sent by file path was not stored")
	}
}

func TestKittyFeatureQuerySupportedAndUnsupported(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)
	for _, c := range []struct {
		query string
		keys  string
	}{
		// Unicode placeholders and placement options.
		{"a=q,i=31,e=T,U=1", ",e=T,U=1"},
		{"a=q,i=31,e=T,s=1,v=1,f=24,U=1", ",e=T,f=24,s=1,v=1,U=1"},
		{"a=q,i=31,e=T,s=1,v=1,f=32,t=d,C=1,z=-3,N=1", ",e=T,f=32,s=1,t=d,v=1,z=-3,C=1,N=1"},
		{"a=q,i=31,e=T,f=100,o=z,S=10,O=2", ",e=T,f=100,o=z,O=2,S=10"},
		{"a=q,i=31,e=T,p=4,x=1,y=2,w=3,h=5,X=6,Y=7,c=8,r=9", ",e=T,c=8,h=5,p=4,r=9,w=3,x=1,y=2,X=6,Y=7"},
		{"a=q,i=31,e=T,P=1,Q=2,H=-1,V=4,z=-2147483648", ",e=T,z=-2147483648,H=-1,P=1,Q=2,V=4"},
		{"a=q,i=31,e=T,p=4294967295,x=2147483648,P=4294967295,X=2147483648", ",e=T,p=4294967295,x=2147483648,P=4294967295,X=2147483648"},

		// Keys are interpreted according to the queried action.
		{"a=q,i=31,e=t,o=z,S=10,O=2,s=10000,v=10000", ",e=t,o=z,s=10000,v=10000,O=2,S=10"},
		{"a=q,i=31,e=t,s=1,v=1,f=8,f=16,c=2,p=5,U=1", ",e=t,s=1,v=1"},
		{"a=q,i=31,e=q,t=d,f=100,o=z,s=5,v=6,S=7,O=8,N=1,U=1", ",e=q,f=100,o=z,s=5,t=d,v=6,N=1,O=8,S=7"},
		{"a=q,i=31,e=p,c=2,r=3,U=1,C=1,s=1,f=24", ",e=p,c=2,r=3,C=1,U=1"},
		{"a=q,i=31,e=f,x=1,y=2,c=2,r=3,z=40,X=1,Y=255,f=8,s=1,U=1", ",e=f,c=2,r=3,s=1,x=1,y=2,z=40,X=1,Y=255"},
		{"a=q,i=31,e=a,s=3,v=1,r=2,c=1,z=-1,U=1", ",e=a,c=1,r=2,s=3,v=1,z=-1"},
		{"a=q,i=31,e=c,r=1,c=2,x=3,y=4,w=5,h=6,X=7,Y=8,C=1,U=1", ",e=c,c=2,h=6,r=1,w=5,x=3,y=4,C=1,X=7,Y=8"},
		{"a=q,i=31,e=d,d=F,p=2,r=1,s=1", ",e=d,d=F,p=2,r=1"},
		{"a=q,i=31,e=d,d=f,r=3", ",e=d,d=f,r=3"},
		{"a=q,i=31,e=d,d=a,r=1,x=2,y=3,z=-4", ",e=d,d=a,x=2,y=3,z=-4"},
		{"a=q,i=31,e=d,p=2,z=1,r=5", ",e=d,p=2,z=1"},

		// Default values (0), control keys (a, i, I, m, q), unknown keys and
		// unsupported flag values are omitted.
		{"e=T,a=q,i=31,m=1,q=0,s=0,v=0,f=0,c=0,r=0,z=0,C=0,U=0,N=0,S=0,O=0", ",e=T"},
		{"a=q,i=31,e=T,s=1,v=1,f=24,C=7,N=6,U=2,W=1,B=r", ",e=T,f=24,s=1,v=1"},
		{"a=q,i=31,e=t,f=42,s=10001,v=100000,t=x,t=100,o=b,o=122", ",e=t"},
		{"a=q,i=31,e=f,X=2", ",e=f"},
		{"a=q,i=31,e=c,C=2", ",e=c"},
		{"a=q,i=31,e=a,s=4", ",e=a"},
		{"a=q,i=31,e=d,d=w,p=2", ",e=d"},
		{"a=q,i=31,e=d,d=1,p=2", ",e=d"},
		{"a=q,i=31,e=T,U=1,U=0", ",e=T"},
		{"a=q,i=31,e=T,U=0,U=1", ",e=T,U=1"},

		// A feature query checks protocol limits (maxImageSide), not current
		// byte quota; storeability probes check the quota instead.
		{"a=q,i=31,e=t,s=9000,v=9000,f=32", ",e=t,f=32,s=9000,v=9000"},

		// Unknown action letters earn a plain OK without e=.
		{"a=q,i=31,e=x,s=1,v=1,f=24,U=1", ""},
		{"a=q,i=31,e=Z,U=1", ""},
	} {
		out.Reset()
		term.Write([]byte("\x1b_G" + c.query + "\x1b\\"))
		want := "\x1b_Gi=31" + c.keys + ";OK\x1b\\"
		if got := out.String(); got != want {
			t.Errorf("query %q:\n got %q\nwant %q", c.query, got, want)
		}
	}
}

func TestKittyFeatureQueryMediumsAndLimits(t *testing.T) {
	// With SetImageMediums enabled (probeTerminal), reported mediums match
	// what the platform and library actually enabled.
	term, out := probeTerminal(t, 64<<20)
	for _, m := range []struct {
		flag    string
		enabled bool
	}{
		{"d", true},
		{"f", term.mediumFile},
		{"t", term.mediumTemp},
		{"s", term.mediumShared},
	} {
		out.Reset()
		term.Write([]byte("\x1b_Ga=q,i=31,e=t,t=" + m.flag + "\x1b\\"))
		want := "\x1b_Gi=31,e=t;OK\x1b\\"
		if m.enabled {
			want = "\x1b_Gi=31,e=t,t=" + m.flag + ";OK\x1b\\"
		}
		if got := out.String(); got != want {
			t.Errorf("enabled mediums t=%s: got %q, want %q", m.flag, got, want)
		}
	}

	// Without SetImageMediums (as on remote Conn sessions), only t=d is reported.
	loadLib(t)
	var directOut bytes.Buffer
	directTerm, err := NewTerminal(20, 5, Effects{
		WritePTY: func(p []byte) { directOut.Write(p) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(directTerm.Free)
	directTerm.SetImageLimit(64 << 20)
	for _, flag := range []string{"f", "t", "s"} {
		directOut.Reset()
		directTerm.Write([]byte("\x1b_Ga=q,i=31,e=T,t=" + flag + ",U=1\x1b\\"))
		if got, want := directOut.String(), "\x1b_Gi=31,e=T,U=1;OK\x1b\\"; got != want {
			t.Errorf("direct-only t=%s: got %q, want %q", flag, got, want)
		}
	}
	directOut.Reset()
	directTerm.Write([]byte("\x1b_Ga=q,i=31,e=T,t=d,U=1\x1b\\"))
	if got, want := directOut.String(), "\x1b_Gi=31,e=T,t=d,U=1;OK\x1b\\"; got != want {
		t.Errorf("direct-only t=d: got %q, want %q", got, want)
	}

	// With graphics storage disabled (limit 0), feature queries get no reply.
	disabled, disabledOut := probeTerminal(t, 0)
	disabled.Write([]byte("\x1b_Ga=q,i=31,e=T,U=1\x1b\\"))
	if got := disabledOut.String(); got != "" {
		t.Errorf("disabled storage feature query reply %q, want empty", got)
	}
}

func TestKittyFeatureQueryMalformedAndSuppressed(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)

	// Malformed e= values, malformed control pairs, missing image IDs, and
	// quiet-suppressed queries must produce no reply -- even when carrying
	// valid dimensions/payload that libghostty-vt would otherwise answer OK
	// as a storeability probe.
	for _, c := range []struct{ name, seq string }{
		{"empty e", "\x1b_Ga=q,i=31,s=1,v=1,f=24,e=;AAAA\x1b\\"},
		{"digit e", "\x1b_Ga=q,i=31,s=1,v=1,f=24,e=5;AAAA\x1b\\"},
		{"ascii-code e", "\x1b_Ga=q,i=31,s=1,v=1,f=24,e=65;AAAA\x1b\\"},
		{"multi-char e", "\x1b_Ga=q,i=31,s=1,v=1,f=24,e=TT;AAAA\x1b\\"},
		{"symbol e", "\x1b_Ga=q,i=31,s=1,v=1,f=24,e=?;AAAA\x1b\\"},
		{"negative e", "\x1b_Ga=q,i=31,e=-1\x1b\\"},
		{"empty other value", "\x1b_Ga=q,i=31,e=T,U=\x1b\\"},
		{"empty value before e", "\x1b_Ga=q,i=31,U=,e=T\x1b\\"},
		{"trailing bare key", "\x1b_Ga=q,i=31,e=T,U\x1b\\"},
		{"trailing comma", "\x1b_Ga=q,i=31,e=T,\x1b\\"},
		{"empty key", "\x1b_Ga=q,=1,i=31,e=T\x1b\\"},
		{"multi-char value", "\x1b_Ga=q,i=31,e=T,U=abc\x1b\\"},
		{"bare minus", "\x1b_Ga=q,i=31,e=T,z=-\x1b\\"},
		{"i32 overflow", "\x1b_Ga=q,i=31,e=T,z=-9999999999\x1b\\"},
		{"u32 overflow", "\x1b_Ga=q,i=31,e=T,s=10000000000\x1b\\"},
		{"negative uint", "\x1b_Ga=q,i=31,e=T,s=-1\x1b\\"},
		{"id overflow", "\x1b_Ga=q,i=10000000000,e=T,U=1\x1b\\"},
		{"letter id", "\x1b_Ga=q,i=x,e=T,U=1\x1b\\"},
		{"missing id", "\x1b_Ga=q,e=T,U=1\x1b\\"},
		{"zero id", "\x1b_Ga=q,i=0,e=T,U=1\x1b\\"},
		{"number without id", "\x1b_Ga=q,I=2,e=T,U=1\x1b\\"},
		{"quiet 1", "\x1b_Ga=q,i=31,e=T,U=1,q=1\x1b\\"},
		{"quiet 2", "\x1b_Ga=q,i=31,e=T,U=1,q=2\x1b\\"},
		{"quiet 3", "\x1b_Ga=q,i=31,e=T,U=1,q=3\x1b\\"},
		{"id+number quiet 2", "\x1b_Ga=q,i=31,I=2,e=T,U=1,q=2\x1b\\"},
		{"aborted by CAN", "\x1b_Ga=q,i=31,e=T,U=1\x18"},
		{"aborted by SUB", "\x1b_Ga=q,i=31,e=T,U=1\x1a"},
	} {
		out.Reset()
		term.Write([]byte(c.seq))
		if got := out.String(); got != "" {
			t.Errorf("%s (%q): reply %q, want empty", c.name, c.seq, got)
		}
	}

	// Mutually exclusive i and I still report EINVAL when errors are not suppressed.
	for _, q := range []string{"", ",q=1"} {
		out.Reset()
		term.Write([]byte("\x1b_Ga=q,i=31,I=2,e=T,U=1" + q + "\x1b\\"))
		want := "\x1b_Gi=31,I=2;EINVAL: image ID and number are mutually exclusive\x1b\\"
		if got := out.String(); got != want {
			t.Errorf("i+I%s: got %q, want %q", q, got, want)
		}
	}
}

func TestKittyFeatureQuerySideEffectsAndProbeInteraction(t *testing.T) {
	term, out := probeTerminal(t, 64<<20)

	// Invalid base64 payload is ignored without error.
	term.Write([]byte("\x1b_Ga=q,i=31,e=d,t=x;!!!!\x1b\\"))
	if got, want := out.String(), "\x1b_Gi=31,e=d;OK\x1b\\"; got != want {
		t.Fatalf("invalid payload reply %q, want %q", got, want)
	}

	// Existing stored image with the same ID is untouched.
	sendPNG(term, 31, onePixelPNG(t))
	before, ok := term.Image(31)
	if !ok {
		t.Fatal("stored image 31 missing")
	}
	out.Reset()
	term.Write([]byte("\x1b_Ga=q,i=31,e=T,U=1;!!!!\x1b\\"))
	if got, want := out.String(), "\x1b_Gi=31,e=T,U=1;OK\x1b\\"; got != want {
		t.Fatalf("same-id feature query reply %q, want %q", got, want)
	}
	if after, ok := term.Image(31); !ok || after.Generation != before.Generation || !bytes.Equal(after.Pixels, before.Pixels) {
		t.Fatalf("feature query modified stored image 31: (%+v, %v)", after, ok)
	}

	// On native targets, a feature query with t=t and a real temp-file path
	// in its payload must NOT read or unlink the temp file.
	if runtime.GOOS != "js" {
		tmpFile := filepath.Join(t.TempDir(), "tty-graphics-protocol-keep.png")
		if err := os.WriteFile(tmpFile, onePixelPNG(t), 0o600); err != nil {
			t.Fatal(err)
		}
		enc := base64.StdEncoding.EncodeToString([]byte(tmpFile))
		out.Reset()
		term.Write([]byte("\x1b_Ga=q,i=31,e=t,t=t,f=100;" + enc + "\x1b\\"))
		if _, err := os.Stat(tmpFile); err != nil {
			t.Fatalf("feature query unlinked temp file: %v", err)
		}
	}

	// Neither a valid nor a malformed feature query disturbs a chunked
	// transmission in progress.
	out.Reset()
	term.Write([]byte("\x1b_Ga=t,i=99,f=24,s=1,v=1,m=1;AAA=\x1b\\"))
	if got := out.String(); got != "" {
		t.Fatalf("first chunk replied early: %q", got)
	}
	term.Write([]byte("\x1b_Ga=q,i=31,e=T,U=1\x1b\\"))
	if got, want := out.String(), "\x1b_Gi=31,e=T,U=1;OK\x1b\\"; got != want {
		t.Fatalf("mid-chunk feature query reply %q, want %q", got, want)
	}
	out.Reset()
	term.Write([]byte("\x1b_Ga=q,i=32,e=5\x1b\\"))
	if got := out.String(); got != "" {
		t.Fatalf("mid-chunk malformed feature query reply %q, want empty", got)
	}
	term.Write([]byte("\x1b_Gm=0;AA==\x1b\\"))
	if got := out.String(); !strings.Contains(got, "i=99;OK\x1b\\") {
		t.Fatalf("final chunk reply %q, want i=99;OK", got)
	}
	if _, ok := term.Image(99); !ok {
		t.Fatal("chunked image 99 was not stored")
	}

	// Canonical Kitty detection sequence: storeability probe + feature
	// queries + DA1 in one Write, and split byte-by-byte, plus 8-bit ST.
	seq := "\x1b_Gi=41,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\" +
		"\x1b_Ga=q,i=42,e=T,U=1\x1b\\" +
		"\x1b_Ga=q,i=43,e=f\x9c" +
		"\x1b[c"
	for _, split := range []bool{false, true} {
		out.Reset()
		if split {
			for i := range len(seq) {
				term.Write([]byte(seq[i : i+1]))
			}
		} else {
			term.Write([]byte(seq))
		}
		got := out.String()
		p1 := strings.Index(got, "\x1b_Gi=41;OK\x1b\\")
		p2 := strings.Index(got, "\x1b_Gi=42,e=T,U=1;OK\x1b\\")
		p3 := strings.Index(got, "\x1b_Gi=43,e=f;OK\x1b\\")
		da := strings.Index(got, "\x1b[?")
		if p1 < 0 || p2 <= p1 || p3 <= p2 || da <= p3 {
			t.Errorf("split=%v combined detection replies out of order: %q (%d, %d, %d, %d)", split, got, p1, p2, p3, da)
		}
	}
}
