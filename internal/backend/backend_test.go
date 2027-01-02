package backend

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestResolveSize(t *testing.T) {
	tests := []struct {
		name string
		o    Options
		want core.Size
	}{
		{"size kept", Options{Width: 480, Height: 640}, core.Size{Width: 480, Height: 640}},
		{"frame replaces both sides", Options{Width: 480, Height: 640, Frame: core.WindowFrame{Width: 800, Height: 600}}, core.Size{Width: 800, Height: 600}},
		{"frame with one side keeps the size", Options{Width: 480, Height: 640, Frame: core.WindowFrame{Width: 800}}, core.Size{Width: 480, Height: 640}},
		{"minimum", Options{Width: 480, Height: 640, Constraints: core.WindowConstraints{MinWidth: 600, MinHeight: 700}}, core.Size{Width: 600, Height: 700}},
		{"maximum", Options{Width: 480, Height: 640, Constraints: core.WindowConstraints{MaxWidth: 400, MaxHeight: 300}}, core.Size{Width: 400, Height: 300}},
		{"maximum under the minimum", Options{Width: 480, Height: 640, Constraints: core.WindowConstraints{MinWidth: 600, MaxWidth: 400}}, core.Size{Width: 600, Height: 640}},
		{"negative minimum", Options{Width: 480, Height: 640, Constraints: core.WindowConstraints{MinWidth: -10, MinHeight: -10}}, core.Size{Width: 480, Height: 640}},
		{"frame under the minimum", Options{Frame: core.WindowFrame{Width: 300, Height: 200}, Constraints: core.WindowConstraints{MinWidth: 400, MinHeight: 400}}, core.Size{Width: 400, Height: 400}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := tt.o
			resolveSize(&o)
			if got := (core.Size{Width: o.Width, Height: o.Height}); got != tt.want {
				t.Errorf("size = %v, want %v", got, tt.want)
			}
		})
	}
}

func sameFunc(a, b any) bool {
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	if av.IsValid() != bv.IsValid() {
		return false
	}
	if !av.IsValid() {
		return true
	}
	return av.Pointer() == bv.Pointer()
}

func TestHiddenMain(t *testing.T) {
	root := func(*core.Scope) core.Node { return core.View{} }
	app := func(*core.Scope) {}

	t.Run("visible with a root view", func(t *testing.T) {
		gotRoot, gotApp := hiddenMain(root, nil, Options{})
		if !sameFunc(gotRoot, root) || gotApp != nil {
			t.Errorf("root kept = %v, app nil = %v", sameFunc(gotRoot, root), gotApp == nil)
		}
	})
	t.Run("visible with the app's function", func(t *testing.T) {
		gotRoot, gotApp := hiddenMain(root, app, Options{})
		if !sameFunc(gotRoot, root) || !sameFunc(gotApp, app) {
			t.Errorf("root kept = %v, app kept = %v", sameFunc(gotRoot, root), sameFunc(gotApp, app))
		}
	})
	t.Run("hidden with a root view", func(t *testing.T) {
		gotRoot, gotApp := hiddenMain(root, nil, Options{Hidden: true})
		if gotRoot != nil || gotApp == nil {
			t.Errorf("root nil = %v, app nil = %v", gotRoot == nil, gotApp == nil)
		}
	})
	t.Run("hidden with the app's function", func(t *testing.T) {
		gotRoot, gotApp := hiddenMain(root, app, Options{Hidden: true})
		if !sameFunc(gotRoot, root) || !sameFunc(gotApp, app) {
			t.Errorf("root kept = %v, app kept = %v", sameFunc(gotRoot, root), sameFunc(gotApp, app))
		}
	})
}

func TestDesktopBackendsSkipSingleInstanceInDev(t *testing.T) {
	for _, file := range []string{"run_macos.go", "run_linux.go", "run_windows.go"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !strings.Contains(string(data), "SkipSingleInstance: dev.Build") {
			t.Errorf("%s does not pass SkipSingleInstance: dev.Build", file)
		}
		if !strings.Contains(string(data), "StrictSingleInstance: strictInstance()") {
			t.Errorf("%s does not pass StrictSingleInstance: strictInstance()", file)
		}
	}
	data, err := os.ReadFile("run_androidruntime.go")
	if err != nil {
		t.Fatalf("read run_androidruntime.go: %v", err)
	}
	if !strings.Contains(string(data), "StrictSingleInstance: strictInstance()") {
		t.Error("run_androidruntime.go does not pass StrictSingleInstance: strictInstance()")
	}
}

func TestDesktopBackendsPassWindowFrame(t *testing.T) {
	for _, file := range []string{"run_macos.go", "run_linux.go", "run_windows.go"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !strings.Contains(string(data), "Frame: o.Frame") {
			t.Errorf("%s does not pass Frame: o.Frame", file)
		}
	}
}
