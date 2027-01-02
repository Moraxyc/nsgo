package sysdigest

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

func TestCommonCryptoDigest(t *testing.T) {
	h := newDigest()
	if h.Size() != sha256.Size || h.BlockSize() != sha256.BlockSize {
		t.Fatal("unexpected SHA-256 sizes")
	}
	for _, n := range []int{0, 1, 55, 56, 63, 64, 65, 8193} {
		h.Reset()
		p := bytes.Repeat([]byte{byte(n)}, n)
		for _, part := range [][]byte{p[:n/2], nil, p[n/2:]} {
			if written, err := h.Write(part); written != len(part) || err != nil {
				t.Fatalf("Write = %d, %v", written, err)
			}
			h.Sum(nil)
		}
		want := sha256.Sum256(p)
		if got := h.Sum([]byte{42}); !bytes.Equal(got, append([]byte{42}, want[:]...)) {
			t.Errorf("length %d: %x, want prefix and %x", n, got, want)
		}
	}
}
