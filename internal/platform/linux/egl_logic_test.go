package linux

import "testing"

func TestEGLHasExtension(t *testing.T) {
	for _, tc := range []struct {
		name string
		ext  string
		want bool
	}{
		{"exact", "EGL_KHR_image_base EGL_EXT_platform_base", true},
		{"only", "EGL_EXT_platform_base", true},
		{"whitespace", "  EGL_EXT_platform_base\n", true},
		{"absent", "EGL_KHR_image_base EGL_MESA_platform_surfaceless", false},
		{"prefix only", "EGL_EXT_platform_base2", false},
		{"empty extension", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := eglHasExtension(tc.ext, eglPlatformBaseExtension); got != tc.want {
				t.Errorf("eglHasExtension(%q, %q) = %v, want %v", tc.ext, eglPlatformBaseExtension, got, tc.want)
			}
		})
	}
	if eglHasExtension("EGL_EXT_platform_base", "") {
		t.Error(`eglHasExtension("EGL_EXT_platform_base", "") = true, want false`)
	}
}

func TestEGLPlatformDisplayAvailable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		bound    bool
		clientEx string
		want     bool
	}{
		{"Mesa provider", true, "EGL_EXT_client_extensions EGL_EXT_platform_base EGL_MESA_platform_surfaceless", true},
		{"no vendor driver", true, "EGL_EXT_client_extensions", false},
		{"no pointer", false, "EGL_EXT_platform_base", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := eglPlatformDisplayAvailable(tc.bound, tc.clientEx); got != tc.want {
				t.Errorf("eglPlatformDisplayAvailable(%v, %q) = %v, want %v", tc.bound, tc.clientEx, got, tc.want)
			}
		})
	}
}
