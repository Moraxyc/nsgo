package vkgpu

import (
	"testing"

	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/gputest"
)

// vulkanHost computes on Vulkan alone, where the hosts of the platforms fall back to OpenGL and Direct3D 11.
type vulkanHost struct{}

func (vulkanHost) NewGPUHeadlessCompute(cfg driver.GPUViewConfig, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	h, err := NewHeadless(cfg, 1, 1, software, emit)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// onEveryVulkan runs check on the machine's Vulkan GPU and on a software implementation, such as lavapipe, where it has them.
func onEveryVulkan(t *testing.T, check func(*testing.T, *gpu.HardwareRenderer)) {
	for _, tc := range []struct {
		name    string
		adapter gpu.AdapterChoice
	}{{"hardware", gpu.AdapterHardware}, {"software", gpu.AdapterSoftware}} {
		t.Run(tc.name, func(t *testing.T) {
			prev := driver.GPUHeadlessHost
			driver.GPUHeadlessHost = vulkanHost{}
			r, err := gpu.NewComputeRendererFromConfig(gpu.ComputeRendererConfig{Adapter: tc.adapter})
			driver.GPUHeadlessHost = prev
			if err != nil {
				t.Skip(err)
			}
			t.Cleanup(r.Close)
			adapter := r.Device().Adapter()
			t.Logf("%+v", adapter)
			if adapter.Software != (tc.adapter == gpu.AdapterSoftware) {
				t.Errorf("Adapter().Software = %v", adapter.Software)
			}
			if adapter.Software && r.Device().SupportsHardwareRayQuery() {
				t.Error("a software adapter reports ray-tracing hardware")
			}
			check(t, r)
		})
	}
}

// TestVulkanBarriersInHelpers runs helper functions that wait at barriers on Vulkan (#5453).
func TestVulkanBarriersInHelpers(t *testing.T) {
	onEveryVulkan(t, func(t *testing.T, r *gpu.HardwareRenderer) { gputest.CheckBarrierHelpers(t, r) })
}

// TestVulkanCallEffects calls helpers that write memory within expressions on Vulkan (#6726).
func TestVulkanCallEffects(t *testing.T) {
	onEveryVulkan(t, func(t *testing.T, r *gpu.HardwareRenderer) { gputest.CheckCallEffects(t, r) })
}
