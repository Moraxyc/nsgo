//go:build linux && !android

package linux

import (
	"fmt"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// glObject is an OpenGL object and the context it was made in.
type glObject struct {
	kind string
	id   uint32
	ctx  uintptr
}

// trackGLObjects follows the OpenGL objects views make and delete, while no window is open as the test starts or ends. A deletion outside the object's own context, which without any aborts the process, is reported rather than run.
func trackGLObjects(t *testing.T) (live map[glObject]bool) {
	t.Helper()
	if !loadGPU() {
		t.Skip("no OpenGL here")
	}
	var current func() uintptr
	purego.RegisterLibFunc(&current, gtkLib, "gdk_gl_context_get_current")
	live = map[glObject]bool{}
	drop := func(kind string, id uint32) bool {
		o := glObject{kind, id, current()}
		if id != 0 && !live[o] {
			t.Errorf("%s %d deleted in context %#x, which did not make it", kind, id, o.ctx)
			return false
		}
		delete(live, o)
		return true
	}
	for _, f := range []struct {
		kind     string
		gen, del *func(int32, *uint32)
	}{
		{"buffer", &glGenBuffers, &glDeleteBuffers},
		{"vertex array", &glGenVertexArrays, &glDeleteVertexArrays},
		{"texture", &glGenTextures, &glDeleteTextures},
		{"sampler", &glGenSamplers, &glDeleteSamplers},
		{"framebuffer", &glGenFramebuffers, &glDeleteFramebuffers},
		{"renderbuffer", &glGenRenderbuffers, &glDeleteRenderbuffers},
	} {
		gen, del := *f.gen, *f.del
		if gen == nil || del == nil {
			continue
		}
		*f.gen = func(n int32, out *uint32) {
			gen(n, out)
			for _, id := range unsafe.Slice(out, n) {
				live[glObject{f.kind, id, current()}] = true
			}
		}
		*f.del = func(n int32, ids *uint32) {
			for i := range unsafe.Slice(ids, n) {
				if id := &unsafe.Slice(ids, n)[i]; drop(f.kind, *id) {
					del(1, id)
				}
			}
		}
		t.Cleanup(func() { *f.gen, *f.del = gen, del })
	}
	create, del := glCreateProgram, glDeleteProgram
	glCreateProgram = func() uint32 {
		id := create()
		live[glObject{"program", id, current()}] = true
		return id
	}
	glDeleteProgram = func(id uint32) {
		if drop("program", id) {
			del(id)
		}
	}
	makeCurrent := gtkGLAreaMakeCurrent
	bindWindowLimits()
	gtkGLAreaMakeCurrent = func(area uintptr) {
		if gtkWidgetGetRealized(area) == 0 {
			t.Error("made the context of an unrealized area current")
			return
		}
		makeCurrent(area)
	}
	t.Cleanup(func() { glCreateProgram, glDeleteProgram, gtkGLAreaMakeCurrent = create, del, makeCurrent })
	return live
}

// TestNestedGLViewsFreeTheirObjects closes the window of a GPU view and of a shader inside another view, by itself and with the app, and removes the view holding them: GTK unrealizes their areas before the backend deletes the views, and what they made goes while its context lives (#6558).
func TestNestedGLViewsFreeTheirObjects(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	mod := gpu.MustCompileWGSL(testhost.GPUSurfaceSamplesWGSL)
	prog := core.MustCompileShader(`package main

func Fragment(dst vec4, pos vec2) vec4 {
	return vec4(0, 0, 1, 1)
}
`)
	size := core.Style{Width: driver.Pt(100), Height: driver.Pt(80)}
	gpuView := func(cx *core.Scope) core.Node {
		var pipe *gpu.Pipeline
		return gpu.View(cx, gpu.ViewProps{
			Style: size, SampleCount: 4, DepthFormat: gpu.FormatDepth24Plus,
			OnError: func(err gpu.Error) { t.Errorf("OnError: %v", err) },
			OnReady: func(dev *gpu.Device) {
				var err error
				if pipe, err = dev.CreatePipeline(cx, gpu.PipelineDesc{
					Vertex:       gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
					Fragment:     gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
					DepthStencil: &gpu.DepthStencilState{Format: gpu.FormatDepth24Plus, DepthWrite: true, DepthCompare: gpu.CompareLess},
					Targets:      []gpu.ColorTargetState{{Format: dev.SurfaceFormat()}},
					SampleCount:  dev.SurfaceSampleCount(),
				}); err != nil {
					t.Error(err)
				}
			},
			OnFrame: func(f *gpu.Frame) {
				pass := f.BeginRenderPass(gpu.RenderPassDesc{
					ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, ClearColor: core.RGB(0)}},
					DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, ClearDepth: 1},
				})
				pass.SetPipeline(pipe)
				pass.Draw(3, 0)
				pass.End()
				f.Submit()
			},
		})
	}
	shader := func(*core.Scope) core.Node { return core.Shader{Program: prog, Style: size} }
	effect := func(*core.Scope) core.Node {
		return core.ShaderEffect{Program: prog, Style: size, Children: []core.Node{core.View{Style: size}}}
	}
	for _, kind := range []struct {
		name  string
		node  func(*core.Scope) core.Node
		drawn func(v *view) bool
	}{
		{"gpu", gpuView, func(v *view) bool { return v.gpu != nil && v.gpu.hasRendered }},
		{"shader", shader, func(v *view) bool { return v.shader != nil && v.shader.prog != 0 }},
		{"effect", effect, func(v *view) bool { return v.fx != nil && v.fx.gl != nil && v.fx.gl.prog != 0 }},
	} {
		for _, how := range []string{"the app quits", "the window closes", "it goes", "the view around it goes", "a view around it fading out goes"} {
			t.Run(kind.name+"/"+how, func(t *testing.T) {
				live := trackGLObjects(t)
				var post func(func())
				var shown, inner, self *core.Signal[bool]
				var opened *core.Window
				var anim func()
				content := func(cx *core.Scope) core.Node {
					shown, inner, self = core.NewSignal(cx, true), core.NewSignal(cx, true), core.NewSignal(cx, true)
					all := &core.Ref{}
					anim = func() {
						all.AnimateLayout(core.LayoutAnimation{Delete: &core.LayoutTransition{Duration: 10 * time.Second}})
					}
					return core.View{Ref: all, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
						if !shown.Get() {
							return nil
						}
						return core.View{Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
							if !inner.Get() {
								return nil
							}
							return core.View{Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
								if !self.Get() {
									return nil
								}
								return kind.node(cx)
							})}}
						})}}
					})}}
				}
				title := fmt.Sprintf("nsgo-6558-%s", kind.name)
				own, closeApp := openTestWindow(t, core.AppRoot(func(cx *core.Scope) {
					cx.SetShutdownMode(core.ShutdownOnExplicit)
					post = cx.Post
					opened = cx.OpenWindow(core.WindowOptions{Title: title, Width: 200, Height: 160}, content)
				}), Options{Title: title + "-app", Width: 200, Height: 100, Hidden: true})
				defer closeApp()
				var second *window
				waitFrameCondition(t, "the view is drawn", func() (ok bool) {
					own.onLoop(t, func() {
						windowHandles.Range(func(_, value any) bool {
							if w := value.(*window); w.opener == own {
								second = w
							}
							return true
						})
						if second != nil {
							for _, v := range second.views {
								ok = ok || v != nil && kind.drawn(v)
							}
						}
					})
					return ok
				})
				count := func() (n int) {
					own.onLoop(t, func() { n = len(live) })
					return n
				}
				if count() == 0 {
					t.Fatal("the view made no objects")
				}
				gone := func() {
					t.Helper()
					waitFrameCondition(t, "the view's objects go", func() bool { return count() == 0 })
				}
				switch how {
				case "it goes":
					post(func() { self.Set(false) })
					gone()
				case "the window closes":
					post(func() { opened.Close() })
					gone()
				case "the view around it goes":
					post(func() { shown.Set(false) })
					gone()
				case "a view around it fading out goes":
					post(func() { anim(); inner.Set(false) })
					waitFrameCondition(t, "the view fades out", func() (ok bool) {
						own.onLoop(t, func() { ok = len(second.layouts) > 0 && second.layouts[0].dying })
						return ok
					})
					post(func() { shown.Set(false) })
					time.Sleep(200 * time.Millisecond)
				}
				closeApp()
				if len(live) != 0 {
					t.Errorf("%d objects outlived the app: %v", len(live), live)
				}
			})
		}
	}
}
