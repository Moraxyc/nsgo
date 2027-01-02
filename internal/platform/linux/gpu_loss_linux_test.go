//go:build linux && !android

package linux

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/glgpu"
)

func TestLinuxGPURenderErrorDrainsFramesAndEmitsDeviceLost(t *testing.T) {
	var emitted []*driver.GPUEvent
	var emittedID driver.NodeID
	prevDispatch := linuxDispatchGPUEvent
	linuxDispatchGPUEvent = func(_ *window, id driver.NodeID, ev *driver.GPUEvent) {
		emittedID = id
		emitted = append(emitted, ev)
	}
	t.Cleanup(func() { linuxDispatchGPUEvent = prevDispatch })

	var completed [3]atomic.Int32
	w := &window{}
	v := &view{id: 42}
	g := &glGPUView{
		ctx:         &glgpu.Context{},
		generation:  3,
		realized:    true,
		hasRendered: true,
		hdrFBO:      7,
		hdrTex:      8,
		hdrW:        64,
		hdrH:        64,
		resetStatus: func() uint32 { return 0 },
		frames: []driver.GPUFrame{
			{Generation: 3, OnComplete: func() { completed[0].Add(1) }},
			{Generation: 3, OnComplete: func() { completed[1].Add(1) }},
			{Generation: 3, OnComplete: func() { completed[2].Add(1) }},
		},
	}

	w.handleGPURenderError(v, g, "GtkGLArea context error")

	for i := range completed {
		if got := completed[i].Load(); got != 1 {
			t.Errorf("frame[%d].OnComplete called %d times, want 1", i, got)
		}
	}
	if g.frames != nil || g.ctx != nil || g.realized || g.hasRendered {
		t.Errorf("post-error state not reset: frames=%d ctx=%v realized=%v hasRendered=%v",
			len(g.frames), g.ctx != nil, g.realized, g.hasRendered)
	}
	if g.hdrFBO != 0 || g.hdrTex != 0 || g.hdrW != 0 || g.hdrH != 0 || g.resetStatus != nil {
		t.Errorf("post-error HDR/reset state not cleared: fbo=%d tex=%d size=%dx%d resetStatus=%v",
			g.hdrFBO, g.hdrTex, g.hdrW, g.hdrH, g.resetStatus != nil)
	}
	if emittedID != 42 || len(emitted) != 1 {
		t.Fatalf("emitted = (id=%d, count=%d), want (42, 1)", emittedID, len(emitted))
	}
	ev := emitted[0]
	if ev.Kind != driver.GPUEventDeviceLost || ev.Generation != 3 || ev.LostReason != driver.GPULostReset || ev.Message != "GtkGLArea context error" {
		t.Errorf("emitted event = %+v, want GPUEventDeviceLost gen=3 GPULostReset", ev)
	}
}

func TestLinuxGPURenderErrorUnrealizedDrainsFramesAndEmitsUnsupported(t *testing.T) {
	var emitted []*driver.GPUEvent
	prevDispatch := linuxDispatchGPUEvent
	linuxDispatchGPUEvent = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		emitted = append(emitted, ev)
	}
	t.Cleanup(func() { linuxDispatchGPUEvent = prevDispatch })

	var completed atomic.Int32
	w := &window{}
	v := &view{id: 11}
	g := &glGPUView{
		generation: 0,
		realized:   false,
		frames:     []driver.GPUFrame{{OnComplete: func() { completed.Add(1) }}},
	}

	w.handleGPURenderError(v, g, "GL context creation failed")

	if completed.Load() != 1 {
		t.Errorf("OnComplete called %d times, want 1", completed.Load())
	}
	if len(emitted) != 1 || emitted[0].Kind != driver.GPUEventError || emitted[0].ErrorCode != driver.GPUErrorUnsupported {
		t.Fatalf("emitted = %+v, want single GPUEventError/GPUErrorUnsupported", emitted)
	}
}

func TestLinuxGPUGraphicsResetStatusTriggersDeviceLost(t *testing.T) {
	var emitted []*driver.GPUEvent
	prevDispatch := linuxDispatchGPUEvent
	linuxDispatchGPUEvent = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) {
		emitted = append(emitted, ev)
	}
	t.Cleanup(func() { linuxDispatchGPUEvent = prevDispatch })

	w := &window{}
	v := &view{id: 7}

	// GL_NO_ERROR (0) must be a no-op.
	gOK := &glGPUView{
		ctx:         &glgpu.Context{},
		generation:  2,
		realized:    true,
		resetStatus: func() uint32 { return 0 },
	}
	if w.checkGPUGraphicsReset(v, gOK) {
		t.Fatal("checkGPUGraphicsReset returned true for GL_NO_ERROR")
	}
	if !gOK.realized || gOK.ctx == nil || len(emitted) != 0 {
		t.Fatalf("GL_NO_ERROR unexpectedly modified state or emitted events: %+v", emitted)
	}

	// Non-zero reset status (GL_GUILTY_CONTEXT_RESET) must drain frames, drop ctx, and emit GPUEventDeviceLost.
	var completed atomic.Int32
	gLost := &glGPUView{
		ctx:         &glgpu.Context{},
		generation:  4,
		realized:    true,
		hasRendered: true,
		resetStatus: func() uint32 { return gpuGLGuiltyContextReset },
		frames:      []driver.GPUFrame{{Generation: 4, OnComplete: func() { completed.Add(1) }}},
	}
	if !w.checkGPUGraphicsReset(v, gLost) {
		t.Fatal("checkGPUGraphicsReset returned false for GL_GUILTY_CONTEXT_RESET")
	}
	if completed.Load() != 1 {
		t.Errorf("OnComplete called %d times, want 1", completed.Load())
	}
	if gLost.realized || gLost.ctx != nil {
		t.Errorf("expected realized=false, ctx=nil after graphics reset")
	}
	if len(emitted) != 1 || emitted[0].Kind != driver.GPUEventDeviceLost || emitted[0].Generation != 4 || emitted[0].LostReason != driver.GPULostReset {
		t.Fatalf("emitted = %+v, want GPUEventDeviceLost gen=4 GPULostReset", emitted)
	}
	if !strings.Contains(emitted[0].Message, "guilty") {
		t.Errorf("reset message = %q, want mention of guilty context reset", emitted[0].Message)
	}
}

// noMemoryGL is an OpenGL whose context has run out of memory. It has only what losing that context calls.
type noMemoryGL struct {
	glgpu.API
	deleted []uint32
}

func (*noMemoryGL) GetError() uint32              { return 0x0505 }
func (*noMemoryGL) GetIntegerv(uint32) int32      { return 0 }
func (g *noMemoryGL) DeleteFramebuffer(id uint32) { g.deleted = append(g.deleted, id) }
func (g *noMemoryGL) DeleteTexture(id uint32)     { g.deleted = append(g.deleted, id) }

// TestLinuxGPUOutOfMemoryLosesTheDevice checks that a view whose OpenGL ran out of memory reports its device lost for that and frees what it held (#5489).
func TestLinuxGPUOutOfMemoryLosesTheDevice(t *testing.T) {
	var emitted []*driver.GPUEvent
	prevDispatch := linuxDispatchGPUEvent
	linuxDispatchGPUEvent = func(_ *window, _ driver.NodeID, ev *driver.GPUEvent) { emitted = append(emitted, ev) }
	t.Cleanup(func() { linuxDispatchGPUEvent = prevDispatch })

	gl := &noMemoryGL{}
	g := &glGPUView{
		ctx:        glgpu.NewContext(gl, true, 5, driver.DefaultGPULimits(), driver.GPUFeatures{}),
		generation: 5,
		realized:   true,
		hdrFBO:     7,
		hdrTex:     8,
	}
	if !(&window{}).checkGPUGraphicsReset(&view{id: 7}, g) {
		t.Fatal("checkGPUGraphicsReset returned false for an OpenGL out of memory")
	}
	if g.realized || g.ctx != nil || len(gl.deleted) != 2 {
		t.Errorf("realized %v, ctx %v, deleted %v, want the context dropped and 7 and 8 deleted", g.realized, g.ctx, gl.deleted)
	}
	if len(emitted) != 1 || emitted[0].Kind != driver.GPUEventDeviceLost || emitted[0].Generation != 5 || emitted[0].LostReason != driver.GPULostOutOfMemory {
		t.Errorf("emitted %+v, want the device of generation 5 lost out of memory", emitted)
	}
}
