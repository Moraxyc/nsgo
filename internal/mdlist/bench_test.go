package mdlist

import "testing"

func BenchmarkBreak(b *testing.B) {
	cases := []struct {
		text       string
		start, end int
	}{
		{"- one", 5, 5},
		{"9. one", 6, 6},
		{"123. [x] item text", 18, 18},
		{"- one\n\t- two", 12, 12},
		{"- one\n- ", 8, 8},
		{"plain paragraph line", 20, 20},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, tc := range cases {
			_, _, _, _ = Break(tc.text, tc.start, tc.end)
		}
	}
}
