package core

import (
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestNativeRuntime(t *testing.T) {
	prev := driver.RuntimeReporter
	t.Cleanup(func() { driver.RuntimeReporter = prev })

	driver.RuntimeReporter = nil
	if got := NativeRuntime(); !reflect.DeepEqual(got, NativeRuntimeInfo{}) {
		t.Fatalf("NativeRuntime() with nil reporter = %+v, want zero value", got)
	}

	want := NativeRuntimeInfo{
		Fonts: FontRuntime{
			UI:         "Inter",
			SansSerif:  "Noto Sans",
			Serif:      "Noto Serif",
			Monospace:  "JetBrains Mono",
			Fontconfig: "2.15.1",
			HarfBuzz:   "10.2.0",
		},
		Images: []ImageDecoder{
			{Name: "glycin", MIMETypes: []string{"image/avif", "image/png"}},
			{Name: "imagedecode", MIMETypes: []string{"image/png"}},
		},
	}
	driver.RuntimeReporter = func() driver.RuntimeInfo { return want }
	if got := NativeRuntime(); !reflect.DeepEqual(got, want) {
		t.Fatalf("NativeRuntime() = %+v, want %+v", got, want)
	}
}
