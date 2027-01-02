package ops

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestWriterAndAppendParity(t *testing.T) {
	var w Writer
	w.Op("set", 1).Num(12.345).Num(-0.004).Num(100).Str("hello \"world\"\nline\u2028sep").Bool(true).Null()
	var obj Object
	obj.Str("k", "v").Num("n", 3.5).Bool("b", false)
	w.Raw(obj.Bytes())
	w.Op("move", 2).Pt(42.5).Pt(-7.25)

	data := w.Bytes()
	var decoded []any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("invalid json %q: %v", data, err)
	}
	if len(decoded) != 2 {
		t.Fatalf("got %d ops, want 2", len(decoded))
	}

	// Verify AppendNum matches strconv.AppendFloat(math.Round(v*100)/100) across edge cases.
	vals := []float64{
		0, math.Copysign(0, -1), 0.001, -0.001, -0.004, -0.005, 0.005, 0.01, -0.01,
		0.1, -0.1, 0.15, -0.15, 0.999, -0.999, 1, -1, 1.25, -1.25, 12.345, -12.345,
		100, -100, 123456.78, -123456.78, 1e12, -1e12, 1e15, -1e15, 1e20,
		math.NaN(), math.Inf(1), math.Inf(-1),
	}
	for _, v := range vals {
		got := string(AppendNum(nil, v))
		ref := v
		if math.IsNaN(ref) || math.IsInf(ref, 0) {
			ref = 0
		}
		want := string(strconv.AppendFloat(nil, math.Round(ref*100)/100, 'f', -1, 64))
		if got != want {
			t.Errorf("AppendNum(%g) = %q, want %q", v, got, want)
		}
	}
}

func BenchmarkWriterBatch(b *testing.B) {
	var w Writer
	b.ReportAllocs()
	for b.Loop() {
		w.Reset()
		for i := range 50 {
			w.Op("frame", driver.NodeID(i+1)).
				Pt(driver.Points(i) * 12.5).
				Pt(driver.Points(i) * 24.25).
				Pt(320).
				Pt(44.5).
				Str("Localized message item label text").
				Bool(i%2 == 0)
		}
		_ = w.Bytes()
	}
}
