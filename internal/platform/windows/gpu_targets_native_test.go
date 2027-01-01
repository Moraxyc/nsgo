//go:build windows

package windows

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/shader/wgsl"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestD3D11ColorTargetsKeepTheirOwnState(t *testing.T) {
	if !gpuAvailable() {
		t.Skip("Direct3D 11 or D3DCompile unavailable")
	}
	prog, err := wgsl.CompilePipeline(testhost.GPUColorTargetsWGSL)
	if err != nil {
		t.Fatal(err)
	}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(&d3d11NativeOps{scaleFn: func() float32 { return 1 }}, func(ev *driver.GPUEvent) { events = append(events, ev) })
	defer ctrl.Release()
	ctrl.Configure(driver.GPUViewConfig{ColorFormat: driver.GPUFormatBGRA8Unorm, SampleCount: 1})
	if !ctrl.MountOrResize(4, 4) {
		t.Fatal("MountOrResize failed")
	}
	var ready *driver.GPUEvent
	for _, ev := range events {
		if ev.Kind == driver.GPUEventDeviceReady {
			ready = ev
		}
	}
	if ready == nil {
		t.Fatal("no GPUEventDeviceReady")
	}
	if ready.Limits.MaxColorAttachments < 3 {
		t.Skipf("this device reports MaxColorAttachments %d", ready.Limits.MaxColorAttachments)
	}
	ctrl.Submit(testhost.ColorTargetsFrame(ready.Generation, driver.GPUShaderStage{IR: prog.IR}))
	if err := testhost.CheckColorTargets(events); err != nil {
		t.Error(err)
	}
}

func TestD3D11FloatTexturesKeepTheirBits(t *testing.T) {
	if !gpuAvailable() {
		t.Skip("Direct3D 11 or D3DCompile unavailable")
	}
	prog, err := wgsl.CompilePipeline(testhost.GPUFloatCopyWGSL)
	if err != nil {
		t.Fatal(err)
	}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(&d3d11NativeOps{scaleFn: func() float32 { return 1 }}, func(ev *driver.GPUEvent) { events = append(events, ev) })
	defer ctrl.Release()
	ctrl.Configure(driver.GPUViewConfig{ColorFormat: driver.GPUFormatBGRA8Unorm, SampleCount: 1})
	if !ctrl.MountOrResize(4, 4) {
		t.Fatal("MountOrResize failed")
	}
	var ready *driver.GPUEvent
	for _, ev := range events {
		if ev.Kind == driver.GPUEventDeviceReady {
			ready = ev
		}
	}
	if ready == nil {
		t.Fatal("no GPUEventDeviceReady")
	}
	ctrl.Submit(testhost.FloatCopyFrame(ready.Generation, ready.Features, driver.GPUShaderStage{IR: prog.IR}))
	if err := testhost.CheckFloatCopies(ready.Features, events); err != nil {
		t.Error(err)
	}
}

func TestD3D11SamplesTexels(t *testing.T) {
	if !gpuAvailable() {
		t.Skip("Direct3D 11 or D3DCompile unavailable")
	}
	prog, err := wgsl.CompilePipeline(testhost.GPUTexelsWGSL)
	if err != nil {
		t.Fatal(err)
	}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(&d3d11NativeOps{scaleFn: func() float32 { return 1 }}, func(ev *driver.GPUEvent) { events = append(events, ev) })
	defer ctrl.Release()
	ctrl.Configure(driver.GPUViewConfig{ColorFormat: driver.GPUFormatBGRA8Unorm, SampleCount: 1})
	if !ctrl.MountOrResize(4, 4) {
		t.Fatal("MountOrResize failed")
	}
	var ready *driver.GPUEvent
	for _, ev := range events {
		if ev.Kind == driver.GPUEventDeviceReady {
			ready = ev
		}
	}
	if ready == nil {
		t.Fatal("no GPUEventDeviceReady")
	}
	cases := testhost.SupportedGPUTexels(t.Logf, ready.Features, slices.Concat(testhost.GPUChannelBlocks(), testhost.GPU16BitTexels()))
	t.Logf("%s, %d formats", ready.Adapter.Description, len(cases))
	ctrl.Submit(testhost.GPUTexelsFrame(ready.Generation, cases, driver.GPUShaderStage{IR: prog.IR}))
	if err := testhost.CheckGPUTexels(cases, events); err != nil {
		t.Error(err)
	}
}

func TestD3D11DrawsAddTheirBases(t *testing.T) {
	if !gpuAvailable() {
		t.Skip("Direct3D 11 or D3DCompile unavailable")
	}
	prog, err := wgsl.CompilePipeline(testhost.GPUDrawBasesWGSL)
	if err != nil {
		t.Fatal(err)
	}
	var events []*driver.GPUEvent
	ctrl := newD3DGPUController(&d3d11NativeOps{scaleFn: func() float32 { return 1 }}, func(ev *driver.GPUEvent) { events = append(events, ev) })
	defer ctrl.Release()
	ctrl.Configure(driver.GPUViewConfig{ColorFormat: driver.GPUFormatBGRA8Unorm, SampleCount: 1})
	if !ctrl.MountOrResize(4, 4) {
		t.Fatal("MountOrResize failed")
	}
	for _, ev := range events {
		if ev.Kind == driver.GPUEventDeviceReady {
			f, err := testhost.DrawBasesFrame(ev.Generation, func(vertex string) (driver.GPUShaderStage, error) {
				ir, err := prog.SelectEntries(vertex, "fs_main", "")
				return driver.GPUShaderStage{IR: ir}, err
			})
			if err != nil {
				t.Fatal(err)
			}
			ctrl.Submit(f)
			break
		}
	}
	if err := testhost.CheckDrawBases(events); err != nil {
		t.Error(err)
	}
}
