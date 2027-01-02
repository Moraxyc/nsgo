//go:build darwin

package apple

import (
	"errors"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// headlessGPU is a Metal device of no view, which gpu.HardwareRenderer draws with. It runs frames as a GPU view's layer does, on a render goroutine and a command queue of its own, into a surface texture it never presents.
type headlessGPU struct {
	render *gpuRender
	ready  *driver.GPUEvent
}

var _ driver.GPUHeadless = (*headlessGPU)(nil)

// init gives gpu.HardwareRenderer the host's device. Only a renderer calls headlessHost's method, so a program without one links none of it.
func init() { driver.GPUHeadlessHost = headlessHost{} }

type headlessHost struct{}

func (headlessHost) NewGPUHeadless(cfg driver.GPUViewConfig, width, height int, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	if software {
		return nil, errors.New("Metal has no software device")
	}
	h, err := newGPUHeadless(cfg, width, height, emit)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// NewGPUHeadlessCompute makes the same device as NewGPUHeadless: Metal computes and draws alike.
func (h headlessHost) NewGPUHeadlessCompute(cfg driver.GPUViewConfig, software bool, emit func(*driver.GPUEvent)) (driver.GPUHeadless, error) {
	return h.NewGPUHeadless(cfg, 1, 1, software, emit)
}

// newGPUHeadless makes a Metal device of no view whose surface is width by height pixels of cfg's depth and sample count, from any goroutine. emit reports its events from any goroutine. It fails where the machine has no Metal device.
func newGPUHeadless(cfg driver.GPUViewConfig, width, height int, emit func(*driver.GPUEvent)) (*headlessGPU, error) {
	dev, devGen := retainMetalDevice()
	if dev == 0 {
		return nil, errors.New("this machine has no Metal device")
	}
	ownShaderCache(dev)
	queue := dev.Send(sel("newCommandQueue"))
	if queue == 0 {
		dev.Send(selRelease)
		return nil, errors.New("Metal could not make a command queue")
	}
	if cfg.SampleCount != 4 {
		cfg.SampleCount = 1
	}
	r := newGPURender(dev, devGen, 0, queue, cfg, driver.GPUFormatRGBA8Unorm, driver.GPUColorSpaceSRGB, emit)
	r.width, r.height = width, height
	go r.loop()
	return &headlessGPU{render: r, ready: r.readyEvent(width, height)}, nil
}

// Ready returns the device's GPUEventDeviceReady.
func (h *headlessGPU) Ready() *driver.GPUEvent { return h.ready }

// Submit queues frame for the render goroutine.
func (h *headlessGPU) Submit(frame driver.GPUFrame) { h.render.submit(frame) }

// Wait blocks until the GPU has finished every frame submitted before it, including any asynchronous texture-source decodes.
func (h *headlessGPU) Wait() {
	done := make(chan struct{})
	if h.render.enqueue(gpuWork{done: done}) {
		<-done
	}
	h.render.sourceWG.Wait()
	done2 := make(chan struct{})
	if h.render.enqueue(gpuWork{done: done2}) {
		<-done2
	}
}

// Release runs the frames submitted, then lets every Metal resource go.
func (h *headlessGPU) Release() {
	h.Wait()
	h.render.close()
	<-h.render.done
}
