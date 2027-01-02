//go:build android

package android

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/vkgpu"
)

// init gives gpu.NewComputeRenderer the Android headless Vulkan compute device. No device of no view draws here, so gpu.NewHardwareRenderer returns ErrUnsupported.
// Only a renderer calls headlessHost's method, so a program without one links none of it.
func init() { driver.GPUHeadlessHost = headlessHost{} }

type headlessHost struct{}

func (headlessHost) NewGPUHeadlessCompute(cfg driver.GPUViewConfig, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	return vkgpu.NewHeadless(cfg, 1, 1, software, emit)
}
