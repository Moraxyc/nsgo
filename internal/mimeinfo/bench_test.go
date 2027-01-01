package mimeinfo

import (
	"slices"
	"testing"
)

func TestExtensions(t *testing.T) {
	if got := Extensions("image/jpeg"); !slices.Equal(got, []string{"jpe", "jpeg", "jpg"}) {
		t.Fatalf("Extensions(image/jpeg) = %v", got)
	}
	if got := Extensions("image/*"); !slices.Contains(got, "png") || !slices.Contains(got, "svg") {
		t.Fatalf("Extensions(image/*) = %v", got)
	}
	if got := Extensions("unknown/*"); got != nil {
		t.Fatalf("Extensions(unknown/*) = %v, want nil", got)
	}
}

func BenchmarkExtensions(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	var sink int
	for range b.N {
		sink += len(Extensions("image/*"))
		sink += len(Extensions("video/*"))
		sink += len(Extensions("application/pdf"))
	}
	if sink == 0 {
		b.Fatal("zero")
	}
}
