package appcast

import (
	"testing"
	"time"
)

func TestPubDate(t *testing.T) {
	want := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, date := range []string{"Tue, 01 Dec 2026 12:00:00 +0000", "Tue, 1 Dec 2026 13:00:00 +0100", " Tue, 01 Dec 2026 12:00:00 GMT ", "1 Dec 2026 12:00:00 +0000"} {
		if got, ok := PubDate(date); !ok || !got.Equal(want) {
			t.Errorf("PubDate(%q) = %v, %v; want %v", date, got, ok, want)
		}
	}
	if _, ok := PubDate("yesterday"); ok {
		t.Error("pubDate read yesterday")
	}
}

func TestCompareIgnoresBuildMetadata(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.2.0", "1.2.0+20241231", 0},
		{"1.2.0+20241231", "1.2.0", 0},
		{"1.2.0+abc", "1.2.0+def", 0},
		{"1.2.0+b2", "1.2.0+b10", 0},
		{"1.2.0+build.1", "1.2.0", 0},
		{"1.2.0-rc.1+1", "1.2.0-rc.1+2", 0},
		{"1.2.0-rc.1+a", "1.2.0+a", -1},
		{"1.2.0+a", "1.2.0-rc.1+a", 1},
		{"1.2.0-rc.1+z", "1.2.0-rc.2+a", -1},
		{"1.2.0+a", "1.2.1+a", -1},
		{"1.2.1+1", "1.2.0+999", 1},
		{"", "", 0},
		{" ", "", 0},
		{"1..2", "1.2", -1},
		{"1.02.3", "1.2.3", 0},
		{"1.10", "1.2", 1},
		{"1.2.0-alpha", "1.2.0-beta", -1},
		{"1.2.0-α", "1.2.0-β", -1},
		{"1.2", "1.2.0", -1},
		{"1.2.0", "1.2", 1},
	} {
		if got := Compare(tc.a, tc.b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
