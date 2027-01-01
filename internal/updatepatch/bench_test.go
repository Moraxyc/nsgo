package updatepatch

import (
	"bytes"
	"io"
	"math/rand/v2"
	"testing"
)

func BenchmarkMakeAndApply(b *testing.B) {
	r := rand.New(rand.NewPCG(42, 99))
	base := random(r, 256<<10)
	result := edit(r, base)

	var patchBuf bytes.Buffer
	if err := Make(base, result, &patchBuf); err != nil {
		b.Fatal(err)
	}
	patch := patchBuf.Bytes()

	b.Run("Make", func(b *testing.B) {
		b.SetBytes(int64(len(result)))
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if err := Make(base, result, io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Apply", func(b *testing.B) {
		br := bytes.NewReader(base)
		pr := bytes.NewReader(patch)
		b.SetBytes(int64(len(result)))
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			pr.Reset(patch)
			if _, err := Apply(br, int64(len(base)), pr, io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
}
