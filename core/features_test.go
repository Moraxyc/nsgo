package core

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type spyFeatures struct {
	ApproxTextEngine
	shaders, canvas, video, web, native, gpu, gpuSubmit int
}

func (s *spyFeatures) EnableShaders()            { s.shaders++ }
func (s *spyFeatures) EnableCanvas()             { s.canvas++ }
func (s *spyFeatures) EnableVideo()              { s.video++ }
func (s *spyFeatures) EnableWebView()            { s.web++ }
func (s *spyFeatures) EnableNative()             { s.native++ }
func (s *spyFeatures) EnableGPU()                { s.gpu++ }
func (s *spyFeatures) SubmitGPU(driver.GPUFrame) { s.gpuSubmit++ }

type wrappedFeatures struct {
	driver.TextEngine
}

func (w wrappedFeatures) UnwrapPlatform() any { return w.TextEngine }

func TestFeatureEnablersCalledOnDemand(t *testing.T) {
	run := func(t *testing.T, wrap bool, build func(*Scope) Node) *spyFeatures {
		t.Helper()
		spy := &spyFeatures{}
		var te driver.TextEngine = spy
		if wrap {
			te = wrappedFeatures{spy}
		}
		root := testRoot(RootOptions{})
		defer root.Dispose()
		tree := NewTree(root, te)
		tree.Resize(Size{Width: 320, Height: 240}, Geometry{})
		tree.Mount(build)
		tree.Commit()
		return spy
	}

	t.Run("minimal enables none", func(t *testing.T) {
		spy := run(t, true, func(*Scope) Node { return Text{Content: "hi"} })
		if spy.shaders+spy.canvas+spy.video+spy.web+spy.native+spy.gpu+spy.gpuSubmit != 0 {
			t.Fatalf("enabled = %+v, want all zero", spy)
		}
	})

	t.Run("shader", func(t *testing.T) {
		prog := MustCompileShader("package shader\nfunc Fragment(pos vec4) vec4 { return vec4(1, 0, 0, 1) }\n")
		spy := run(t, true, func(*Scope) Node { return Shader{Program: prog} })
		if spy.shaders == 0 || spy.canvas != 0 || spy.video != 0 || spy.web != 0 || spy.native != 0 {
			t.Fatalf("enabled = %+v, want shaders only", spy)
		}
	})

	t.Run("canvas", func(t *testing.T) {
		spy := run(t, true, func(*Scope) Node {
			return Canvas{Draw: func(d *Drawing, _ Size) { d.FillRect(0, 0, 10, 10) }}
		})
		if spy.canvas == 0 || spy.shaders != 0 || spy.video != 0 || spy.web != 0 || spy.native != 0 {
			t.Fatalf("enabled = %+v, want canvas only", spy)
		}
	})

	t.Run("offscreen image enables canvas", func(t *testing.T) {
		spy := run(t, true, func(cx *Scope) Node {
			img := cx.NewOffscreenImage(Size{Width: 10, Height: 10}, 1, func(d *Drawing) { d.FillRect(0, 0, 10, 10) })
			return Image{Source: img.Source()}
		})
		if spy.canvas == 0 {
			t.Fatalf("enabled = %+v, want canvas enabled for offscreen image", spy)
		}
	})

	t.Run("video", func(t *testing.T) {
		spy := run(t, true, func(*Scope) Node { return Video{Source: "https://example.test/v.mp4"} })
		if spy.video == 0 || spy.shaders != 0 || spy.canvas != 0 || spy.web != 0 || spy.native != 0 {
			t.Fatalf("enabled = %+v, want video only", spy)
		}
	})

	t.Run("webview", func(t *testing.T) {
		spy := run(t, true, func(*Scope) Node { return WebView{Source: WebSource{HTML: "<p>x</p>"}} })
		if spy.web == 0 || spy.shaders != 0 || spy.canvas != 0 || spy.video != 0 || spy.native != 0 {
			t.Fatalf("enabled = %+v, want web only", spy)
		}
	})

	t.Run("gpu submitter connects on mount", func(t *testing.T) {
		spy := &spyFeatures{}
		var text driver.TextEngine = spy
		root := testRoot(RootOptions{})
		defer root.Dispose()
		tree := NewTree(root, text)
		tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
		tree.Mount(func(*Scope) Node { return GPUView{} })
		tree.Commit()
		if tree.gpuSubmit == nil {
			t.Fatal("the GPU submitter did not connect when a GPU view mounted")
		}
		tree.gpuSubmit(driver.GPUFrame{})
		if spy.gpuSubmit != 1 {
			t.Fatalf("gpuSubmit calls = %d, want 1", spy.gpuSubmit)
		}
	})

	t.Run("gpu submitter preserves existing hook", func(t *testing.T) {
		spy := &spyFeatures{}
		root := testRoot(RootOptions{})
		defer root.Dispose()
		tree := NewTree(root, spy)
		custom := 0
		tree.SetGPUSubmitter(func(driver.GPUFrame) { custom++ })
		tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
		tree.Mount(func(*Scope) Node { return GPUView{} })
		tree.Commit()
		tree.gpuSubmit(driver.GPUFrame{})
		if custom != 1 || spy.gpuSubmit != 0 {
			t.Fatalf("custom=%d spy=%d, want custom=1 spy=0", custom, spy.gpuSubmit)
		}
	})

	t.Run("gpu submitter follows the surface the engine attaches", func(t *testing.T) {
		// A window's tree shares the first surface's text engine and mounts before the engine attaches its own surface, whose layers its frames draw (#2760).
		shared, own := &spyFeatures{}, &spyFeatures{}
		root := testRoot(RootOptions{})
		defer root.Dispose()
		tree := NewTree(root, shared)
		tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
		tree.Mount(func(*Scope) Node { return GPUView{} })
		tree.Commit()
		tree.SetPlatform(own)
		tree.gpuSubmit(driver.GPUFrame{})
		if own.gpuSubmit != 1 || shared.gpuSubmit != 0 {
			t.Fatalf("own=%d shared=%d, want own=1 shared=0", own.gpuSubmit, shared.gpuSubmit)
		}
		custom := 0
		tree.SetGPUSubmitter(func(driver.GPUFrame) { custom++ })
		tree.SetPlatform(shared)
		tree.gpuSubmit(driver.GPUFrame{})
		if custom != 1 || shared.gpuSubmit != 0 {
			t.Fatalf("custom=%d shared=%d, want a set submitter kept", custom, shared.gpuSubmit)
		}
	})

	t.Run("gpu view", func(t *testing.T) {
		spy := run(t, true, func(*Scope) Node { return GPUView{} })
		if spy.gpu == 0 || spy.shaders != 0 || spy.canvas != 0 || spy.video != 0 || spy.web != 0 || spy.native != 0 {
			t.Fatalf("enabled = %+v, want the GPU enabler and submitter only", spy)
		}
	})

	t.Run("native", func(t *testing.T) {
		spy := run(t, false, func(*Scope) Node { return Native{Component: "custom"} })
		if spy.native == 0 || spy.shaders != 0 || spy.canvas != 0 || spy.video != 0 || spy.web != 0 {
			t.Fatalf("enabled = %+v, want native only", spy)
		}
	})
}

// surfaceFeatures is a surface that keeps its own text, and records what it prepares.
type surfaceFeatures struct {
	spyFeatures
	prepared []string
}

func (s *surfaceFeatures) Prepare(t *driver.AttributedText) driver.PreparedText {
	s.prepared = append(s.prepared, t.Text)
	return s.ApproxTextEngine.Prepare(t)
}

func (s *surfaceFeatures) PreparesForSurface() {}

// TestOpenedSurfacePreparesItsOwnText attaches a tree that mounted with the first surface's text engine to a surface that keeps its own text, as an Android overlay's.
func TestOpenedSurfacePreparesItsOwnText(t *testing.T) {
	shared, own := &surfaceFeatures{}, &surfaceFeatures{}
	root := testRoot(RootOptions{})
	defer root.Dispose()
	tree := NewTree(root, wrappedFeatures{shared})
	tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
	label := NewSignal(root, "before")
	tree.Mount(func(*Scope) Node {
		return View{Children: []Node{
			Text{ContentFunc: label.Get},
			Canvas{Style: Style{Width: Pt(10), Height: Pt(10)}, Draw: func(d *Drawing, _ Size) { d.MeasureText("drawn", Font{Size: 12}) }},
		}}
	})
	tree.Commit()
	shared.prepared = nil
	tree.SetPlatform(wrappedFeatures{own})
	tree.Commit()
	for _, want := range []string{"before", "drawn"} {
		if !slices.Contains(own.prepared, want) {
			t.Errorf("the surface never prepared %q: %q", want, own.prepared)
		}
	}
	label.Set("after")
	tree.Commit()
	if !slices.Contains(own.prepared, "after") {
		t.Errorf("the surface never prepared the text's change: %q", own.prepared)
	}
	if len(shared.prepared) != 0 {
		t.Errorf("the first surface prepared %q once the tree had its own", shared.prepared)
	}
	// What an app links and asks for stays the first surface's.
	tree.enableVideo()
	if shared.video != 1 || own.video != 0 {
		t.Errorf("video enabled shared=%d own=%d, want the first surface's", shared.video, own.video)
	}
}
