package android

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
	"github.com/nsgo-dev/nsgo/internal/platform/gputest"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// viewRenderer is the device of a live GpuView, which gputest's checks draw with outside its frames.
type viewRenderer struct {
	t    *testing.T
	dev  *gpu.Device
	mark *gpu.Texture

	mu  sync.Mutex
	err error
}

func (r *viewRenderer) Device() *gpu.Device { return r.dev }

// WaitIdle returns once GpuView answered a readback, which it does in order, after every earlier one.
func (r *viewRenderer) WaitIdle() {
	r.t.Helper()
	done := make(chan struct{})
	r.dev.ReadTexture(r.mark, gpu.TextureRegion{}, func([]byte, error) { close(done) })
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		r.t.Fatal("GpuView answered no readback in 30 seconds")
	}
}

func (r *viewRenderer) LastError() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// TestGpuViewCopiesEveryLayer holds GpuView to copying every layer, face and slice asked for (#6699).
func TestGpuViewCopiesEveryLayer(t *testing.T) { onGpuView(t, gputest.CheckCopies) }

// TestGpuViewKeepsTheChannelOrder holds GpuView to one order of red and blue in every upload, copy and readback (#5325).
func TestGpuViewKeepsTheChannelOrder(t *testing.T) { onGpuView(t, gputest.CheckChannelOrder) }

func onGpuView(t *testing.T, check func(*testing.T, gputest.Renderer)) {
	if nsgotest.Target() != "android" {
		t.Skip("requires Android's GpuView")
	}
	r := &viewRenderer{t: t}
	ready := make(chan *gpu.Device, 1)
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return gpu.View(cx, gpu.ViewProps{
			TestID:   "gpu",
			Style:    core.Style{Width: core.Pt(64), Height: core.Pt(64)},
			OnDemand: true,
			OnReady: func(dev *gpu.Device) {
				select {
				case ready <- dev:
				default:
				}
			},
			OnError: func(err gpu.Error) {
				r.mu.Lock()
				r.err = errors.Join(r.err, err)
				r.mu.Unlock()
			},
		})
	}, nsgotest.Measure())
	select {
	case r.dev = <-ready:
	case <-time.After(60 * time.Second):
		t.Fatal("GpuView made no device in 60 seconds")
	}
	t.Logf("%+v", r.dev.Adapter())
	if d := r.dev.Adapter().Description; strings.Contains(d, "Translator (Google SwiftShader)") {
		t.Skip("the emulator's old OpenGL ES renderer shows slice 0 of a 3D texture's level in every framebuffer: start it with -gpu swangle")
	}
	var err error
	if r.mark, err = r.dev.CreateTexture(nil, gpu.TextureDesc{Width: 1, Height: 1, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureCopySrc | gpu.TextureCopyDst}); err != nil {
		t.Fatal(err)
	}
	check(t, r)
}

// TestGpuViewWritesFromAnOffset writes texels that follow others in their array, which ended the app on Android 9 (#7054).
func TestGpuViewWritesFromAnOffset(t *testing.T) {
	onGpuView(t, func(t *testing.T, r gputest.Renderer) {
		dev := r.Device()
		tex, err := dev.CreateTexture(nil, gpu.TextureDesc{Width: 2, Height: 2, Format: gpu.FormatRGBA8Unorm, Usage: gpu.TextureCopySrc | gpu.TextureCopyDst})
		if err != nil {
			t.Fatal(err)
		}
		want := []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255}
		dev.WriteTexture(tex, gpu.TextureCopy{Texture: tex}, append(make([]byte, 20), want...), gpu.DataLayout{Offset: 20, BytesPerRow: 8, RowsPerImage: 2})
		var got []byte
		dev.ReadTexture(tex, gpu.TextureRegion{}, func(rgba []byte, e error) { got, err = slices.Clone(rgba), e })
		r.WaitIdle()
		if err := errors.Join(err, r.LastError()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("the texture holds %v, want %v", got, want)
		}
	})
}
