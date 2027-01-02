//go:build linux && !android

package linux

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestLinuxOpenGLStepRate(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUStepRateWGSL)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		forceES bool
	}{{"opengl", false}, {"opengles", true}} {
		t.Run(tc.name, func(t *testing.T) {
			var events []*driver.GPUEvent
			h, err := newAnyGPUHeadless(driver.GPUViewConfig{SampleCount: 1}, 4, 4, func(ev *driver.GPUEvent) { events = append(events, ev) }, tc.forceES)
			if err != nil {
				t.Skipf("EGL context unavailable: %v", err)
			}
			defer h.Release()
			ready := h.Ready()
			t.Log(ready.Adapter.Description)
			if !ready.Features.InstanceStepRate {
				t.Error("the device reports no InstanceStepRate")
			}
			h.Submit(testhost.StepRateFrame(ready.Generation, driver.GPUShaderStage{IR: prog.IR}))
			h.Wait()
			if err := testhost.CheckStepRate(events); err != nil {
				t.Error(err)
			}
		})
	}
}
