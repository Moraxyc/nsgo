package updatemanifest

import "testing"

func BenchmarkParse(b *testing.B) {
	data := []byte(sampleYAML)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMarshal(b *testing.B) {
	m := sampleManifest()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := m.Marshal(); err != nil {
			b.Fatal(err)
		}
	}
}
