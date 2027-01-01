package gpu

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// A pass that records what it did in the frame before must not grow its command list step by step, which would leave several times the list's size behind as garbage.
func TestRenderPassReservesItsLastCommandCount(t *testing.T) {
	dev := NewSoftwareRenderer(8, 8, FormatUndefined).Device()
	tex, err := dev.CreateTexture(nil, TextureDesc{Width: 8, Height: 8, Format: FormatRGBA8Unorm, Usage: TextureRenderAttachment})
	if err != nil {
		t.Fatal(err)
	}
	record := func(e *Encoder, commands int) *RenderPass {
		p := e.BeginRenderPass(RenderPassDesc{ColorAttachments: []ColorAttachment{{Texture: tex}}})
		for range commands {
			p.SetViewport(0, 0, 8, 8, 0, 1)
		}
		p.End()
		return p
	}
	frame := func(large, small int) (*RenderPass, *RenderPass) {
		e := dev.BeginEncoder()
		return record(e, large), record(e, small)
	}
	first, _ := frame(1000, 3)
	large, small := frame(1000, 3)
	if got := cap(large.pass.Commands); got != 1125 {
		t.Errorf("the second frame's list holds %d commands, want 1125: 1000 as before and an eighth more", got)
	}
	if got := cap(small.pass.Commands); got > 8 {
		t.Errorf("the second pass to the same texture holds %d commands, want its own 3", got)
	}
	if &first.pass.Commands[0] == &large.pass.Commands[0] {
		t.Error("two frames share a command list, which the backend may still be reading")
	}
	if shrunk, _ := frame(10, 3); len(shrunk.pass.Commands) != 10 {
		t.Errorf("recorded %d commands, want 10", len(shrunk.pass.Commands))
	}
	if after, _ := frame(10, 3); cap(after.pass.Commands) > 16 {
		t.Errorf("a pass that got shorter still reserves %d commands", cap(after.pass.Commands))
	}
}

func TestPassSizesStayBounded(t *testing.T) {
	var s passSizes
	for i := range 10 * maxPassSizes {
		s.note(passKey{color: driver.GPUID(i + 1)}, 5)
	}
	if len(s.last) > maxPassSizes {
		t.Errorf("remembers %d passes, want at most %d", len(s.last), maxPassSizes)
	}
	if got := cap(s.commands(passKey{color: 10 * maxPassSizes})); got != 5 {
		t.Errorf("the latest pass reserves %d commands, want 5", got)
	}
}

func TestRenderPassDynamicOffsetsArena(t *testing.T) {
	dev := NewSoftwareRenderer(8, 8, FormatUndefined).Device()
	tex, err := dev.CreateTexture(nil, TextureDesc{Width: 8, Height: 8, Format: FormatRGBA8Unorm, Usage: TextureRenderAttachment})
	if err != nil {
		t.Fatal(err)
	}
	buf, err := dev.CreateBuffer(nil, BufferDesc{Usage: UsageUniform, Size: 1024})
	if err != nil {
		t.Fatal(err)
	}
	bgl, err := dev.CreateBindGroupLayout(nil, []BindGroupLayoutEntry{{
		Binding:          0,
		Visibility:       StageVertex,
		Type:             BindingUniform,
		HasDynamicOffset: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	bg, err := dev.CreateBindGroup(nil, bgl, []BindGroupEntry{{
		Binding: 0,
		Buffer:  buf,
		Size:    256,
	}})
	if err != nil {
		t.Fatal(err)
	}
	record := func() *RenderPass {
		e := dev.BeginEncoder()
		p := e.BeginRenderPass(RenderPassDesc{ColorAttachments: []ColorAttachment{{Texture: tex}}})
		for i := range uint32(64) {
			p.SetBindGroup(0, bg, i*256)
		}
		p.End()
		return p
	}
	p1 := record()
	p2 := record()
	if got := cap(p2.dynOffsets); got != 72 {
		t.Errorf("second frame dynOffsets cap = %d, want 72 (64 + 64/8)", got)
	}
	if &p1.dynOffsets[0] == &p2.dynOffsets[0] {
		t.Error("two frames share a dynamic-offset slice")
	}
	for i, cmd := range p2.pass.Commands {
		if len(cmd.DynamicOffsets) != 1 || cmd.DynamicOffsets[0] != uint32(i)*256 {
			t.Fatalf("cmd %d DynamicOffsets = %v, want [%d]", i, cmd.DynamicOffsets, uint32(i)*256)
		}
		if cap(cmd.DynamicOffsets) != 1 {
			t.Fatalf("cmd %d DynamicOffsets cap = %d, want 1", i, cap(cmd.DynamicOffsets))
		}
	}
}
