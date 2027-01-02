//go:build ios

package ios

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

type shaderOps struct {
	newView         func(*view)
	setShader       func(*surface, *view, *driver.Shader)
	setEffect       func(*surface, *view, *driver.Shader)
	startTransition func(*surface, *view)
	shaderInput     func(*surface, *view)
	shadeLater      func(*surface, *view)
	drawShaders     func(*surface)
	staleEffects    func(*surface)
	sizeShader      func(*view)
	attachLayer     func(*view)
	release         func(*surface, *view)
}

type canvasOps struct {
	apply          func(*surface, *view, *driver.Drawing)
	paint          func(*view, uintptr, objc.ID, bool)
	redrawAnimated func(*view)
	releaseView    func(*view)
}

type videoOps struct {
	create     func(*surface, *view)
	configure  func(*view, *driver.VideoConfig)
	seek       func(*view, time.Duration)
	pipCommand func(*view, uint32)
	layout     func(*view)
	close      func(*view)
}

type webViewOps struct {
	create    func(*view)
	configure func(*view, *driver.WebConfig)
	command   func(*view, *driver.MountItem)
	cookies   func(uint32, driver.WebCookiesRequest, func(driver.Event))
	close     func(*view)
}

type nativeOps struct {
	newTable  func(*view)
	configure func(*surface, *view, *driver.NativeConfig)
	command   func(*view, string, any)
	close     func(*view)
	// controlView is the UIKit control of a system control's component, or 0.
	controlView func(driver.NativeComponent) objc.ID
}

type gpuOps struct {
	newView  func(*view, driver.GPUViewConfig)
	sizeView func(*view)
	release  func(*surface, *view)
}

var (
	shaders  atomic.Pointer[shaderOps]
	canvases atomic.Pointer[canvasOps]
	videos   atomic.Pointer[videoOps]
	webViews atomic.Pointer[webViewOps]
	natives  atomic.Pointer[nativeOps]
	gpus     atomic.Pointer[gpuOps]
)

func (*surface) EnableShaders() {
	apple.EnableHTTP(iosCacheDir)
	if shaders.Load() != nil {
		return
	}
	shaders.Store(&shaderOps{
		newView:         (*view).newShader,
		setShader:       (*surface).setShader,
		setEffect:       (*surface).setEffect,
		startTransition: (*surface).startTransition,
		shaderInput:     (*surface).shaderInput,
		shadeLater:      (*surface).shadeLater,
		drawShaders:     (*surface).drawShaders,
		staleEffects:    (*surface).staleEffects,
		sizeShader:      (*view).sizeShader,
		attachLayer: func(v *view) {
			if sl := v.shaderLayer(); sl != nil {
				v.attachContentLayer(sl.Layer)
			}
		},
		release: func(s *surface, v *view) {
			s.endEffect(v)
			if sl := v.shaderLayer(); sl != nil {
				sl.Release()
				v.shader = nil
			}
		},
	})
}

// EnableCanvasShaders implements driver.CanvasShaderEnabler.
func (*surface) EnableCanvasShaders() { apple.EnableCanvasShaders() }

// EnableCanvasVertices implements driver.CanvasVerticesEnabler.
func (*surface) EnableCanvasVertices() { apple.EnableCanvasVertices() }

func (*surface) EnableCanvas() {
	apple.EnableHTTP(iosCacheDir)
	apple.EnableCanvas()
	if canvases.Load() != nil {
		return
	}
	canvases.Store(&canvasOps{
		apply: func(s *surface, v *view, d *driver.Drawing) {
			v.drawMu.Lock()
			was := v.drawing
			v.drawing = d
			v.drawMu.Unlock()
			v.played = v.played[:0] // drawn whole first
			v.restretch(was)
			v.canvasState().Set(d)
			was.Release()
			s.animator.BindCanvas(v.id, d.Slots)
			v.setCanvasNodes(d.Nodes)
			v.redraw()
		},
		paint:          (*view).paintCanvas,
		redrawAnimated: (*view).redrawAnimated,
		releaseView: func(v *view) {
			v.drawMu.Lock()
			was := v.drawing
			v.drawing = nil
			v.drawMu.Unlock()
			if cp, ok := v.canvas.(*apple.CanvasPaint); ok {
				cp.Set(nil)
				v.canvas = nil
			}
			was.Release()
			v.releaseCanvasNodes()
		},
	})
}

func (*surface) EnableVideo() {
	if videos.Load() != nil {
		return
	}
	videos.Store(&videoOps{
		create: func(s *surface, v *view) {
			av := apple.NewVideo(v.native)
			av.Dispatch = v.report
			av.Parent = s.viewController()
			v.video = av
			v.native.Send(sel("setClipsToBounds:"), true)
			s.videos = append(s.videos, v)
		},
		configure: func(v *view, c *driver.VideoConfig) {
			if v.video != nil {
				v.video.Configure(c)
			}
		},
		seek: func(v *view, d time.Duration) {
			if v.video != nil {
				v.video.Seek(d)
			}
		},
		pipCommand: func(v *view, cmd uint32) {
			if v.video != nil {
				v.video.PictureInPictureCommand(cmd)
			}
		},
		layout: func(v *view) {
			if v.video != nil {
				v.video.Layout()
			}
		},
		close: func(v *view) {
			if v.video != nil {
				v.video.Close()
				v.surface.videos = slices.DeleteFunc(v.surface.videos, func(video *view) bool { return video == v })
			}
		},
	})
}

func (*surface) EnableWebView() {
	if webViews.Load() != nil {
		return
	}
	webViews.Store(&webViewOps{
		create: func(v *view) {
			v.web = apple.NewWeb(v.native)
			v.web.Dispatch = v.report
			v.web.ShowDialog = func(d apple.WebDialog, answer func(bool, string)) func() { return v.surface.showWebDialog(d, answer) }
		},
		configure: func(v *view, c *driver.WebConfig) {
			if v.web != nil {
				v.web.Configure(c)
			}
		},
		command: func(v *view, it *driver.MountItem) {
			if it.WebCommand == driver.WebSnapshotPage {
				v.snapshotWeb(it)
				return
			}
			if it.WebCommand == driver.WebFindText {
				v.findWeb(it)
				return
			}
			if v.web == nil {
				return
			}
			if in, ok := it.Data().(*driver.WebInput); ok && it.WebCommand == driver.WebSendInput {
				if web := v.web.View(); web != 0 {
					sendWebInput(web, *in)
				}
				return
			}
			v.web.Command(it.WebCommand, it.Value, it.Data())
		},
		cookies: apple.WebCookies,
		close: func(v *view) {
			if v.web != nil {
				if web := v.web.View(); web != 0 {
					cancelWebDrag(web)
				}
				v.web.Close()
			}
		},
	})
}

func (*surface) EnableNative() {
	if natives.Load() != nil {
		return
	}
	natives.Store(&nativeOps{
		newTable: newTable,
		configure: func(s *surface, v *view, c *driver.NativeConfig) {
			if v.table != nil {
				v.table.configure(c)
				return
			}
			s.configureNative(v, c)
		},
		command: func(v *view, name string, data any) {
			if v.table != nil {
				v.table.command(name, data)
			}
			if v.component != nil {
				v.component.Command(name, data)
			}
		},
		close: func(v *view) {
			if v.component != nil {
				v.surface.nativeGone(v)
				v.component.Close()
				v.component = nil
			}
		},
		controlView: func(c driver.NativeComponent) objc.ID {
			if ctl, ok := c.(uiControl); ok {
				return ctl.control()
			}
			return 0
		},
	})
}

// controlViewOf is the UIKit control of c, a system control's component (uiControl), which assistive technology reads in its element's place, or 0.
func controlViewOf(c driver.NativeComponent) objc.ID {
	if c == nil {
		return 0
	}
	if nh := natives.Load(); nh != nil {
		return nh.controlView(c)
	}
	return 0
}

// nsgo:allow-duplicate the two Apple backends install the same GPU table.
func (*surface) EnableGPU() {
	if gpus.Load() != nil {
		return
	}
	gpus.Store(&gpuOps{
		newView:  (*view).newGPU,
		sizeView: (*view).sizeGPU,
		release:  (*surface).releaseGPU,
	})
}
