package logging

import "testing"

func BenchmarkOutputWithObserver(b *testing.B) {
	b.Cleanup(func() { SetLevel(Info); SetSink(nil) })
	SetLevel(Debug)
	SetSink(func(Level, string) {})
	remove := AddObserver(func(Level, string) {})
	defer remove()

	b.Run("Plain", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			Infof("engine frame committed")
		}
	})
	b.Run("Formatted", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			Infof("frame %d took %d us", 42, 120)
		}
	})
}
