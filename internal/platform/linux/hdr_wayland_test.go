//go:build linux && !android

package linux

import "testing"

// The transfer functions are color-management-v1's numbers, as compositors send them.
func TestWaylandOutputHDR(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		tf, ref, peak, target uint32
		hdr                   bool
		headroom              float32
	}{
		{"srgb", 9, 80, 80, 80, false, 1},
		{"gamma22", 2, 80, 80, 80, false, 1},
		{"st2084_pq", 11, 203, 10000, 1015, true, 10000.0 / 203},
		{"hlg", 13, 203, 1000, 1000, true, 1000.0 / 203},
		{"ext_linear", 5, 80, 80, 800, true, 10},
	} {
		got := interpretWaylandHDRInfo(tc.tf, tc.ref, tc.peak, tc.target)
		if got.hdr != tc.hdr || got.sdrWhiteLevel != float32(tc.ref) || got.headroom != tc.headroom {
			t.Errorf("%s: %+v, want HDR %v, headroom %v", tc.name, got, tc.hdr, tc.headroom)
		}
	}
}
