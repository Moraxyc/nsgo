//go:build windows

package windows

import (
	"errors"
	"syscall"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cuda"
	"github.com/nsgo-dev/nsgo/internal/platform/gputest"
)

// d3d11Host makes Direct3D 11 devices of one driver type, whatever adapter is asked for, where headlessHost prefers OpenGL on hardware.
type d3d11Host struct{ driverType uintptr }

func (h d3d11Host) NewGPUHeadless(cfg driver.GPUViewConfig, width, height int, _ bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	d3d, err := createD3D(h.driverType)
	if err != nil {
		return nil, err
	}
	g, err := mountGPUDevice(d3d, cfg, width, height, emit)
	if err != nil {
		return nil, err
	}
	return g, nil
}

// TestD3D11KeepsTheChannelOrder holds Direct3D 11, on the machine's adapter and on WARP, to one order of red and blue in every upload, copy and readback (#5325).
func TestD3D11KeepsTheChannelOrder(t *testing.T) { onEveryD3D11(t, gputest.CheckChannelOrder) }

// TestD3D11CopiesEveryLayer holds Direct3D 11, on the machine's adapter and on WARP, to copying every layer, face and slice asked for (#6699).
func TestD3D11CopiesEveryLayer(t *testing.T) { onEveryD3D11(t, gputest.CheckCopies) }

// onEveryD3D11 runs check on Direct3D 11 on the machine's adapter and on WARP.
func onEveryD3D11(t *testing.T, check func(*testing.T, gputest.Renderer)) {
	if err := d3dCompile.Find(); err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		name       string
		driverType uintptr
	}{{"default adapter", d3dDriverHardware}, {"WARP", d3dDriverWARP}} {
		t.Run(tc.name, func(t *testing.T) {
			prev := driver.GPUHeadlessHost
			driver.GPUHeadlessHost = d3d11Host{tc.driverType}
			r, err := gpu.NewHardwareRenderer(1, 1, gpu.FormatUndefined)
			driver.GPUHeadlessHost = prev
			if err != nil {
				t.Skip(err)
			}
			defer r.Close()
			t.Logf("%+v", r.Device().Adapter())
			check(t, r)
		})
	}
}

func TestD3D11HeadlessHardwareAdapter(t *testing.T) {
	t.Run("WARP", func(t *testing.T) {
		// Exercise the software case even on a machine with a real GPU.
		d3d, err := createD3D(d3dDriverWARP)
		if err != nil {
			t.Fatal(err)
		}
		cfg := driver.GPUViewConfig{
			ColorFormat:    driver.GPUFormatRGBA8Unorm,
			SampleCount:    1,
			FramesInFlight: gpu.DefaultFramesInFlight,
		}
		h, err := mountGPUHeadless(d3d, cfg, 1, 1, func(*driver.GPUEvent) {})
		if h != nil {
			defer h.Release()
		}
		if h != nil || !errors.Is(err, errD3D11SoftwareAdapter) {
			t.Fatalf("mountGPUHeadless on WARP: renderer created = %t, error = %v; want software adapter rejection", h != nil, err)
		}
	})

	t.Run("default adapter", func(t *testing.T) {
		// D3D_DRIVER_TYPE_HARDWARE alone does not tell us whether the OS chose WARP.
		var desc dxgiAdapterDesc
		d3d, createErr := createD3D(d3dDriverHardware)
		if createErr == nil {
			err := readD3D11AdapterDesc(d3d, &desc)
			d3d.release()
			if err != nil {
				t.Fatal(err)
			}
		}

		r, err := gpu.NewHardwareRenderer(1, 1, gpu.FormatUndefined)
		if r != nil {
			defer r.Close()
		}
		if createErr != nil || desc.isWARP() || d3dCompile.Find() != nil {
			if r != nil || !errors.Is(err, gpu.ErrUnsupported) {
				t.Fatalf("NewHardwareRenderer without a usable hardware adapter: renderer created = %t, error = %v; want ErrUnsupported", r != nil, err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		adapter := r.Device().Adapter()
		switch adapter.API {
		case gpu.APIOpenGL:
			if adapter.Description == "" {
				t.Errorf("hardware renderer OpenGL adapter missing description: %+v", adapter)
			}
			if !r.Device().SupportsCompute() {
				t.Errorf("hardware renderer OpenGL adapter does not report compute support")
			}
		case gpu.APIDirect3D11:
			if adapter.Vendor != dxgiVendorName(desc.vendorID) || adapter.Description != syscall.UTF16ToString(desc.description[:]) {
				t.Errorf("hardware renderer adapter = %+v; want Direct3D 11 on the default adapter", adapter)
			}
		default:
			t.Errorf("hardware renderer adapter = %+v; want OpenGL or Direct3D 11", adapter)
		}
	})
}

// TestHardwareRendererCUDAImportWithoutLibcuda checks that a WGL or Direct3D 11 device on a machine where nvcuda.dll does not load reports no ExternalCUDA support and rejects the import.
func TestHardwareRendererCUDAImportWithoutLibcuda(t *testing.T) {
	if _, err := cuda.Load(); err == nil {
		t.Skip("nvcuda.dll loads on this machine")
	}
	r, err := gpu.NewHardwareRenderer(8, 8, gpu.FormatDepth24Plus)
	if err != nil {
		t.Skipf("no hardware renderer: %v", err)
	}
	defer r.Close()
	dev := r.Device()
	if dev.SupportsExternalTexture(gpu.ExternalCUDA) {
		t.Fatalf("ExternalCUDA is supported on %s without nvcuda.dll", dev.Adapter().API)
	}
	if _, err := dev.ImportTexture(nil, gpu.ExternalTextureDesc{Kind: gpu.ExternalCUDA, Width: 4, Height: 4, Format: gpu.FormatR8Unorm, CUDAContext: 1, DevicePtr: 1, Pitch: 4}); !errors.Is(err, gpu.ErrUnsupported) {
		t.Fatalf("ImportTexture = %v, want ErrUnsupported", err)
	}
}
