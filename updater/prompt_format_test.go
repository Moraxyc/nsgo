//go:build !nsgo_steam

package updater

import "testing"

func TestByteCount(t *testing.T) {
	for _, tc := range []struct {
		n    int64
		want string
	}{
		{n: -1, want: "0 B"},
		{n: 0, want: "0 B"},
		{n: 999, want: "999 B"},
		{n: 1000, want: "1 KB"},
		{n: 400_000, want: "400 KB"},
		{n: 999_999, want: "1.0 MB"},
		{n: 1_000_000, want: "1.0 MB"},
		{n: 52_428_800, want: "52.4 MB"},
		{n: 999_999_999, want: "1.00 GB"},
		{n: 1_000_000_000, want: "1.00 GB"},
		{n: 1_234_567_890, want: "1.23 GB"},
		{n: 1_234_567_890_123, want: "1.23 TB"},
	} {
		if got := byteCount(tc.n); got != tc.want {
			t.Errorf("byteCount(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}
