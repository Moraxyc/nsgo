package brotli_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	upstream "github.com/andybalholm/brotli"

	"github.com/nsgo-dev/nsgo/internal/brotli"
)

func compressFixture(b *testing.B, data []byte, level int) []byte {
	b.Helper()
	var buf bytes.Buffer
	w := upstream.NewWriterLevel(&buf, level)
	if _, err := w.Write(data); err != nil {
		b.Fatal(err)
	}
	if err := w.Close(); err != nil {
		b.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkDecodeTextReuse(b *testing.B) {
	raw := []byte(strings.Repeat("function return window document value style font family width height margin padding border ", 256))
	enc := compressFixture(b, raw, 6)
	var src bytes.Reader
	r := brotli.NewReader(&src)
	out := make([]byte, len(raw)+64)
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		src.Reset(enc)
		_ = r.Reset(&src)
		total := 0
		for {
			n, err := r.Read(out[total:])
			total += n
			if err == io.EOF {
				break
			}
			if err != nil {
				b.Fatal(err)
			}
		}
		if total != len(raw) {
			b.Fatalf("got %d bytes, want %d", total, len(raw))
		}
	}
}

func BenchmarkDecodeBinaryNewReader(b *testing.B) {
	raw := make([]byte, 32*1024)
	for i := range raw {
		raw[i] = byte((i*73 + (i>>4)*19) & 0xff)
	}
	enc := compressFixture(b, raw, 6)
	var src bytes.Reader
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		src.Reset(enc)
		r := brotli.NewReader(&src)
		got, err := io.ReadAll(r)
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != len(raw) {
			b.Fatalf("got %d bytes, want %d", len(got), len(raw))
		}
	}
}
