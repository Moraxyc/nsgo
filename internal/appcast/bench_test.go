package appcast

import "testing"

func BenchmarkCompare(b *testing.B) {
	pairs := [][2]string{
		{"1.2.0", "1.2.1"},
		{"1.2.0+20261201", "1.2.0+20261230"},
		{"1.2.0-rc.1+abc", "1.2.0-rc.2+def"},
		{"1.10.3-beta.12", "1.2.9-alpha.4"},
		{"2026.12.30.1045", "2026.12.30.1044"},
		{"001.002.003", "1.2.3"},
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for range b.N {
		for _, p := range pairs {
			sink += Compare(p[0], p[1])
		}
	}
	if sink == 1<<30 {
		b.Fatal(sink)
	}
}
