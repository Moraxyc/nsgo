package shaderir_test

import (
	"bytes"
	"math"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/shader"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

func TestConst(t *testing.T) {
	type values struct {
		b      bool
		i      int64
		iExact bool
		u      uint64
		uExact bool
		f      float64
		s      string
	}
	for _, c := range []struct {
		c    shaderir.Const
		kind shaderir.ConstKind
		want values
	}{
		{shaderir.Const{}, shaderir.ConstNone, values{s: "unknown"}},
		{shaderir.MakeBool(true), shaderir.ConstBool, values{b: true, s: "true"}},
		{shaderir.MakeBool(false), shaderir.ConstBool, values{s: "false"}},
		{shaderir.MakeInt64(-42), shaderir.ConstInt, values{i: -42, iExact: true, u: math.MaxUint64 - 41, f: -42, s: "-42"}},
		{shaderir.MakeUint64(7), shaderir.ConstInt, values{i: 7, iExact: true, u: 7, uExact: true, f: 7, s: "7"}},
		{shaderir.MakeUint64(math.MaxUint64), shaderir.ConstInt, values{i: -1, u: math.MaxUint64, uExact: true, f: 1 << 64, s: "18446744073709551615"}},
		{shaderir.MakeFloat64(0.1), shaderir.ConstFloat, values{f: 0.1, s: "0.1"}},
	} {
		got := values{b: c.c.Bool(), f: c.c.Float64(), s: c.c.String()}
		got.i, got.iExact = c.c.Int64()
		got.u, got.uExact = c.c.Uint64()
		if c.c.Kind() != c.kind || got != c.want {
			t.Errorf("%v: kind %d, %+v, want kind %d, %+v", c.c, c.c.Kind(), got, c.kind, c.want)
		}
	}
	if shaderir.MakeUint64(7) != shaderir.MakeInt64(7) || shaderir.MakeFloat64(math.Copysign(0, -1)) != shaderir.MakeFloat64(0) {
		t.Error("equal constants are not ==")
	}
	if got := shaderir.MakeInt64(3).Neg(); got != shaderir.MakeInt64(-3) {
		t.Errorf("-3 = %v", got)
	}
	if got := shaderir.MakeFloat64(0.5).Neg(); got != shaderir.MakeFloat64(-0.5) {
		t.Errorf("-0.5 = %v", got)
	}
}

// TestPrecompiledShadersStayTheSame loads artifacts nsgo shader wrote when programs held go/constant values, and checks that they encode, and their sources compile, to the same bytes. Write them again only for a new version of the format.
func TestPrecompiledShadersStayTheSame(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	kage, err := shader.CompileFragment(read("constants.kage"))
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := wgsl.CompilePipeline(string(read("constants.wgsl")))
	if err != nil {
		t.Fatal(err)
	}
	for name, compiled := range map[string]*shaderir.Program{"constants.kage": kage, "constants.wgsl": pipeline.IR} {
		artifact := read(name + ".nsgoir")
		loaded, err := shaderir.UnmarshalShader(artifact)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if data, err := shaderir.MarshalShader(loaded); err != nil || !bytes.Equal(data, artifact) {
			t.Errorf("%s: a loaded artifact encodes to other bytes (%v)", name, err)
		}
		loaded.Program = compiled
		if data, err := shaderir.MarshalShader(loaded); err != nil || !bytes.Equal(data, artifact) {
			t.Errorf("%s: the source compiles to other bytes (%v)", name, err)
		}
	}

	// The artifact of testdata/shaderir is of the format's first version.
	old, err := os.ReadFile("../../testdata/shaderir/custom.nsgoir")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shaderir.UnmarshalShader(old); err != nil {
		t.Errorf("an artifact of version 1: %v", err)
	}
}
