package gpu_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// adapterHost has a hardware adapter, a software one, both or neither, and records which kinds it is asked for.
type adapterHost struct {
	has      map[bool]bool // by whether the adapter is software
	computes map[bool]bool
	asked    []bool
	released int
}

func (h *adapterHost) NewGPUHeadless(cfg driver.GPUViewConfig, width, height int, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	h.asked = append(h.asked, software)
	if !h.has[software] {
		return nil, errors.New("none here")
	}
	return &adapterDevice{host: h, software: software}, nil
}

func (h *adapterHost) NewGPUHeadlessCompute(cfg driver.GPUViewConfig, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	return h.NewGPUHeadless(cfg, 1, 1, software, emit)
}

type adapterDevice struct {
	failingHeadless
	host     *adapterHost
	software bool
}

func (d *adapterDevice) Ready() *driver.GPUEvent {
	ev := d.failingHeadless.Ready()
	ev.Adapter = driver.GPUAdapterInfo{API: driver.GPUAPIOpenGL, Software: d.software}
	ev.Features.Compute = d.host.computes[d.software]
	return ev
}

func (d *adapterDevice) Release() { d.host.released++ }

// TestAdapterChoice holds both renderers to the adapters each choice allows, and to the order they are tried in (#5360).
func TestAdapterChoice(t *testing.T) {
	saved := driver.GPUHeadlessHost
	t.Cleanup(func() { driver.GPUHeadlessHost = saved })
	hardware, software, both, none := map[bool]bool{false: true}, map[bool]bool{true: true}, map[bool]bool{false: true, true: true}, map[bool]bool{}
	for _, tc := range []struct {
		name   string
		choice gpu.AdapterChoice
		has    map[bool]bool
		asked  []bool
		fails  bool
	}{
		{"hardware beside software", gpu.AdapterHardware, both, []bool{false}, false},
		{"hardware refuses software", gpu.AdapterHardware, software, []bool{false}, true},
		{"hardware first beside software", gpu.AdapterHardwareFirst, both, []bool{false}, false},
		{"hardware first without hardware", gpu.AdapterHardwareFirst, software, []bool{false, true}, false},
		{"hardware first without any", gpu.AdapterHardwareFirst, none, []bool{false, true}, true},
		{"software beside hardware", gpu.AdapterSoftware, both, []bool{true}, false},
		{"software refuses hardware", gpu.AdapterSoftware, hardware, []bool{true}, true},
		{"unknown", gpu.AdapterSoftware + 1, both, nil, true},
	} {
		makers := map[string]func() (*gpu.HardwareRenderer, error){
			"draws": func() (*gpu.HardwareRenderer, error) {
				return gpu.NewHardwareRendererFromConfig(4, 4, gpu.HardwareRendererConfig{Adapter: tc.choice})
			},
			"computes": func() (*gpu.HardwareRenderer, error) {
				return gpu.NewComputeRendererFromConfig(gpu.ComputeRendererConfig{Adapter: tc.choice})
			},
		}
		if tc.choice == gpu.AdapterHardware {
			makers["draws by default"] = func() (*gpu.HardwareRenderer, error) { return gpu.NewHardwareRenderer(4, 4, gpu.FormatUndefined) }
			makers["computes by default"] = gpu.NewComputeRenderer
		}
		for name, make := range makers {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				host := &adapterHost{has: tc.has, computes: both}
				driver.GPUHeadlessHost = host
				r, err := make()
				if !slices.Equal(host.asked, tc.asked) {
					t.Errorf("asked for software adapters %v, want %v", host.asked, tc.asked)
				}
				if tc.fails {
					want := gpu.ErrUnsupported
					if tc.asked == nil {
						want = gpu.ErrInvalidDescriptor
					}
					if r != nil || !errors.Is(err, want) {
						t.Fatalf("made %v with error %v, want %v", r, err, want)
					}
					if tc.asked != nil && strings.Count(err.Error(), "none here") != len(tc.asked) {
						t.Errorf("error = %q, want why each kind of adapter failed", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				if got, want := r.Device().Adapter().Software, tc.asked[len(tc.asked)-1]; got != want {
					t.Errorf("Adapter().Software = %v, want %v", got, want)
				}
			})
		}
	}
}

// TestComputeRendererPassesOverHardwareWithoutCompute takes the software adapter where the hardware one runs no compute passes, letting that one go.
func TestComputeRendererPassesOverHardwareWithoutCompute(t *testing.T) {
	saved := driver.GPUHeadlessHost
	t.Cleanup(func() { driver.GPUHeadlessHost = saved })
	host := &adapterHost{has: map[bool]bool{false: true, true: true}, computes: map[bool]bool{true: true}}
	driver.GPUHeadlessHost = host
	r, err := gpu.NewComputeRendererFromConfig(gpu.ComputeRendererConfig{Adapter: gpu.AdapterHardwareFirst})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !r.Device().Adapter().Software || host.released != 1 {
		t.Errorf("got software %v with %d devices released, want true and 1", r.Device().Adapter().Software, host.released)
	}
}

func TestSoftwareRendererAdapterIsSoftware(t *testing.T) {
	if a := gpu.NewSoftwareRenderer(1, 1, gpu.FormatUndefined).Device().Adapter(); !a.Software {
		t.Errorf("Adapter() = %+v, want Software", a)
	}
}
