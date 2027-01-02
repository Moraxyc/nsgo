package core

import (
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// unwrapPlatform unwraps platform wrappers (such as engine's observed) without the wrapper referencing any optional feature enabler interface.
func unwrapPlatform(p any) any {
	for {
		u, ok := p.(driver.PlatformUnwrapper)
		if !ok {
			return p
		}
		p = u.UnwrapPlatform()
	}
}

// surfaceText prepares text for the one surface that shows it, and unwraps to the first surface's platform, which has the app's features and services.
type surfaceText struct {
	driver.TextEngine
	app driver.TextEngine
}

// UnwrapPlatform implements driver.PlatformUnwrapper.
func (s surfaceText) UnwrapPlatform() any { return s.app }

// useSurfaceText has t prepare its text with p, the surface it mounts on, where each surface keeps its own (driver.SurfaceTextEngine). What t prepared before, with the first surface's, it prepares again.
func (t *Tree) useSurfaceText(p any) {
	own, ok := unwrapPlatform(p).(driver.SurfaceTextEngine)
	if !ok {
		return
	}
	app := t.text
	if s, ok := app.(surfaceText); ok {
		app = s.app
	}
	t.text = surfaceText{TextEngine: own, app: app}
	for _, n := range t.nodes {
		if n != nil && n.canvas != nil {
			// Its drawings measure with the engine they were made with.
			n.canvas.pool = nil
		}
	}
	t.FontsChanged()
}

func (t *Tree) enableShaders() {
	if p, ok := unwrapPlatform(t.text).(driver.ShaderEnabler); ok {
		p.EnableShaders()
	}
}

func (t *Tree) enableCanvas() {
	if p, ok := unwrapPlatform(t.text).(driver.CanvasEnabler); ok {
		p.EnableCanvas()
	}
}

// shadeCanvases holds enableCanvasShaders once an app has made a ShaderPaint, the only way a drawing shades (Drawing.Shaded): until then a shaded drawing cannot be, and the backend's canvas shading stays unlinked.
var shadeCanvases atomic.Pointer[func(*Tree)]

var enableCanvasShaders = func(t *Tree) {
	if p, ok := unwrapPlatform(t.text).(driver.CanvasShaderEnabler); ok {
		p.EnableCanvasShaders()
	}
}

// enableCanvasShaders links the backend's canvas shading for a drawing that shades.
func (t *Tree) enableCanvasShaders() {
	if enable := shadeCanvases.Load(); enable != nil {
		(*enable)(t)
	}
}

func (t *Tree) enableVideo() {
	if p, ok := unwrapPlatform(t.text).(driver.VideoEnabler); ok {
		p.EnableVideo()
	}
}

func (t *Tree) enableWebView() {
	if p, ok := unwrapPlatform(t.text).(driver.WebViewEnabler); ok {
		p.EnableWebView()
	}
}

func (t *Tree) enableNative() {
	if p, ok := unwrapPlatform(t.text).(driver.NativeEnabler); ok {
		p.EnableNative()
	}
}

// enableGPU links the backend's GPU views and connects t's frames to its surface.
func (t *Tree) enableGPU() {
	if e, ok := unwrapPlatform(t.text).(driver.GPUEnabler); ok {
		e.EnableGPU()
	}
	// SetPlatform reconnects through this hook, so an app with no GPU view links no submitter.
	t.reconnectGPU = t.connectGPU
	t.connectGPU()
}

// connectGPU sends t's GPU frames to the surface t mounts on, once the engine names it (SetPlatform), or else to the text engine's: a window's frames must reach its own surface, which holds its views' layers, not the first window's (#2760). A submitter set with SetGPUSubmitter stays.
func (t *Tree) connectGPU() {
	if t.gpuSubmit != nil && !t.gpuAuto {
		return
	}
	p := t.platform
	if p == nil {
		p = unwrapPlatform(t.text)
	}
	if s, ok := p.(driver.GPUSubmitter); ok {
		t.gpuSubmit, t.gpuAuto = s.SubmitGPU, true
	}
}

// enableService type-asserts t's platform to the service enabler E and calls enable, which names E's method, so the backend links the service only into apps reaching the call (driver/features.go).
func enableService[E any](t *Tree, enable func(E)) {
	if e, ok := unwrapPlatform(t.text).(E); ok {
		enable(e)
	}
}
