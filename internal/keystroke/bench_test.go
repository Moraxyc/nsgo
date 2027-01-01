package keystroke

import "testing"

func BenchmarkSplit(b *testing.B) {
	inputs := []string{
		"a",
		"Enter",
		"+",
		"mod++",
		"Mod + +",
		"ctrl+shift+left",
		"Ctrl + Shift + Alt + K",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, in := range inputs {
			_, _ = Split(in)
		}
	}
}
