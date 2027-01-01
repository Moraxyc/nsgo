//go:build linux && !android

package linux

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestLinuxOpenGLColorTargetsKeepTheirOwnState(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUColorTargetsWGSL)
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
			t.Logf("%s, %d color attachments", ready.Adapter.Description, ready.Limits.MaxColorAttachments)
			if ready.Limits.MaxColorAttachments < 3 {
				t.Skip("this context shares one blend state between draw buffers")
			}
			h.Submit(testhost.ColorTargetsFrame(ready.Generation, driver.GPUShaderStage{IR: prog.IR}))
			h.Wait()
			if err := testhost.CheckColorTargets(events); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestLinuxOpenGLFloatTexturesKeepTheirBits(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUFloatCopyWGSL)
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
			t.Logf("%s, %v", ready.Adapter.Description, ready.Features.FormatUsages)
			h.Submit(testhost.FloatCopyFrame(ready.Generation, ready.Features, driver.GPUShaderStage{IR: prog.IR}))
			h.Wait()
			if err := testhost.CheckFloatCopies(ready.Features, events); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestLinuxOpenGLSamplesTexels(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUTexelsWGSL)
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
			cases := testhost.SupportedGPUTexels(t.Logf, ready.Features, slices.Concat(testhost.GPUChannelBlocks(), testhost.GPU16BitTexels()))
			t.Logf("%s, %d formats", ready.Adapter.Description, len(cases))
			h.Submit(testhost.GPUTexelsFrame(ready.Generation, cases, driver.GPUShaderStage{IR: prog.IR}))
			h.Wait()
			if err := testhost.CheckGPUTexels(cases, events); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestLinuxOpenGLDrawsAddTheirBases(t *testing.T) {
	prog, err := wgsl.CompilePipeline(testhost.GPUDrawBasesWGSL)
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
			f, err := testhost.DrawBasesFrame(ready.Generation, func(vertex string) (driver.GPUShaderStage, error) {
				ir, err := prog.SelectEntries(vertex, "fs_main", "")
				return driver.GPUShaderStage{IR: ir}, err
			})
			if err != nil {
				t.Fatal(err)
			}
			h.Submit(f)
			h.Wait()
			if err := testhost.CheckDrawBases(events); err != nil {
				t.Error(err)
			}
		})
	}
}
