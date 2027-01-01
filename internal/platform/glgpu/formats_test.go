package glgpu

import (
	"maps"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestFormatUsagesFollowTheContext(t *testing.T) {
	const s, f, r, b = driver.GPUFormatSampled, driver.GPUFormatFilterable, driver.GPUFormatRenderable, driver.GPUFormatBlendable
	for _, tc := range []struct {
		name         string
		exts         []string
		major, minor int32
		es           bool
		want         driver.GPUFormatUsage // of RGBA32Float
	}{
		{"desktop", nil, 3, 3, false, s | f | r | b},
		{"ES 3.0", nil, 3, 0, true, s},
		{"ES 3.0 linear", []string{"GL_OES_texture_float_linear"}, 3, 0, true, s | f},
		{"ES 3.1 render", []string{"GL_EXT_color_buffer_float"}, 3, 1, true, s | r},
		{"ES 3.2", nil, 3, 2, true, s | r},
		{"ES 3.2 blend", []string{"GL_EXT_float_blend"}, 3, 2, true, s | r | b},
		{"ES 3.0 blend without render", []string{"GL_EXT_float_blend"}, 3, 0, true, s},
	} {
		exts := map[string]bool{}
		for _, e := range tc.exts {
			exts[e] = true
		}
		if got := FormatUsages(exts, tc.major, tc.minor, tc.es)[driver.GPUFormatRGBA32Float]; got != tc.want {
			t.Errorf("%s: RGBA32Float = %b, want %b", tc.name, got, tc.want)
		}
	}
}

func TestSixteenBitFormatUsagesFollowTheContext(t *testing.T) {
	const s, f, r, b = driver.GPUFormatSampled, driver.GPUFormatFilterable, driver.GPUFormatRenderable, driver.GPUFormatBlendable
	for _, tc := range []struct {
		name        string
		ext         string
		minor       int32
		es          bool
		unorm, half driver.GPUFormatUsage
	}{
		{"desktop", "", 3, false, s | f | r | b, s | f | r | b},
		{"ES 3.0", "", 0, true, 0, s | f},
		{"ES 3.0 norm16", "GL_EXT_texture_norm16", 0, true, s | f | r | b, s | f},
		{"ES 3.0 render", "GL_EXT_color_buffer_float", 0, true, 0, s | f | r | b},
		{"ES 3.2", "", 2, true, 0, s | f | r | b},
	} {
		got := FormatUsages(map[string]bool{tc.ext: true}, 3, tc.minor, tc.es)
		for _, format := range driver.GPU16BitFormats() {
			want := tc.half
			if format.IsUnorm16() {
				want = tc.unorm
			}
			if got[format] != want {
				t.Errorf("%s: %s = %b, want %b", tc.name, format, got[format], want)
			}
		}
	}
}

func TestIndirectFirstInstance(t *testing.T) {
	for _, tc := range []struct {
		ext          string
		major, minor int32
		es, want     bool
	}{
		{major: 4, minor: 1},
		{major: 4, minor: 2, want: true},
		{major: 4, minor: 1, ext: "GL_ARB_base_instance", want: true},
		{major: 3, minor: 2, es: true},
		{major: 3, minor: 1, es: true, ext: "GL_EXT_base_instance", want: true},
	} {
		if got := IndirectFirstInstance(map[string]bool{tc.ext: true}, tc.major, tc.minor, tc.es); got != tc.want {
			t.Errorf("%+v: got %t", tc, got)
		}
	}
}

// nsgotest.NoGPUCompute shows an app what an OpenGL ES 3.0 context without extensions does, but for what WebGL 2 lacks.
func TestES3WithoutExtensionsIsTheTestedBaseline(t *testing.T) {
	want := driver.BaselineGLES3GPUFeatures()
	if got := FormatUsages(nil, 3, 0, true); !maps.Equal(got, want.FormatUsages) {
		t.Errorf("FormatUsages = %v, want %v", got, want.FormatUsages)
	}
	if got := IndirectFirstInstance(nil, 3, 0, true); got != want.IndirectFirstInstance {
		t.Errorf("IndirectFirstInstance = %t, want %t", got, want.IndirectFirstInstance)
	}
	// ETC2 is core here, but an extension of WebGL 2.
	if bc, etc2, astc, formats := ProbeCompressionFeatures(nil, 3, 0, true); bc || !etc2 || astc || len(formats) != 0 {
		t.Errorf("compression = BC %t, ETC2 %t, ASTC %t, %v; want ETC2 alone", bc, etc2, astc, formats)
	}
	// What the OpenGL ES 3.0 specification requires, on a context without separate blending.
	lim := MergeLimits(2048, 16384, 256, 16)
	lim.MaxTextureDimension3D = 256
	ctx := newGLGPUContext(nil, true, 1, lim, driver.GPUFeatures{})
	if want := driver.BaselineGLES3GPULimits(); ctx.limits != want {
		t.Errorf("limits = %+v\nwant %+v", ctx.limits, want)
	}
}
