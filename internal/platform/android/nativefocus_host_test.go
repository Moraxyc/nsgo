//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type stubFocusComponent struct {
	mu      sync.Mutex
	ctx     *driver.NativeContext
	view    string
	ret     bool
	events  []string
	onFocus func(driver.NativeFocusDirection)
}

func (c *stubFocusComponent) View() any           { return c.view }
func (c *stubFocusComponent) SetProp(string, any) {}
func (c *stubFocusComponent) Command(string, any) {}
func (c *stubFocusComponent) Close() {
	c.mu.Lock()
	c.events = append(c.events, "close")
	c.mu.Unlock()
}
func (c *stubFocusComponent) Focus(d driver.NativeFocusDirection) bool {
	c.mu.Lock()
	c.events = append(c.events, "focus "+d.String())
	ret := c.ret
	fn := c.onFocus
	c.mu.Unlock()
	if fn != nil {
		fn(d)
	}
	return ret
}
func (c *stubFocusComponent) Blur() {
	c.mu.Lock()
	c.events = append(c.events, "blur")
	c.mu.Unlock()
}
func (c *stubFocusComponent) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.events)
	c.events = nil
	return out
}

type stubPlainComponent struct {
	ctx *driver.NativeContext
}

func (*stubPlainComponent) View() any           { return "android.view.View" }
func (*stubPlainComponent) SetProp(string, any) {}
func (*stubPlainComponent) Command(string, any) {}
func (*stubPlainComponent) Close()              {}

func TestNativeFocusWriteFlagsAndRouting(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	var box *stubFocusComponent
	var plain *stubPlainComponent
	s := newSurface(nil, pw)
	s.EnableNative()
	s.extendedMessages.Store(true)
	s.protocolFeatures.Store(featExtendedMessages | featNativeFocus)
	s.fence.attach(0, 5)
	s.components = driver.NativeComponents{
		"focus": func(cx *driver.NativeContext) driver.NativeComponent {
			box = &stubFocusComponent{ctx: cx, view: "android.widget.EditText", ret: true}
			return box
		},
		"plain": func(cx *driver.NativeContext) driver.NativeComponent {
			plain = &stubPlainComponent{ctx: cx}
			return plain
		},
	}

	batch := &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemNative, ID: 10, Payload: &driver.NativeConfig{Component: "focus", Bind: true}},
		{Kind: driver.ItemNative, ID: 11, Payload: &driver.NativeConfig{Component: "plain"}},
	}}
	items := s.trackNatives(0, batch)
	if len(items) != 2 || !items[0].focuser || items[1].focuser {
		t.Fatalf("trackNatives focuser flags = %+v, want [true, false]", items)
	}

	// Verify writeNative sets bit 1 for NativeFocuser without disturbing bit 0 (Bind).
	var wFocus, wPlain writer
	writeNative(&wFocus, &batch.Items[0], items[0])
	writeNative(&wPlain, &batch.Items[1], items[1])

	rf := reader{buf: wFocus.buf}
	if class := rf.str(); class != "android.widget.EditText" {
		t.Fatalf("class = %q, want EditText", class)
	}
	if nProps := rf.u32(); nProps != 0 {
		t.Fatalf("props = %d, want 0", nProps)
	}
	if flags := rf.byte(); flags != 3 { // bit 0 Bind | bit 1 focuser
		t.Fatalf("focus native flags = %#x, want 0x3", flags)
	}

	rp := reader{buf: wPlain.buf}
	_ = rp.str()
	_ = rp.u32()
	if flags := rp.byte(); flags != 0 {
		t.Fatalf("plain native flags = %#x, want 0x0", flags)
	}

	in := bufio.NewReader(pr)
	readExt := func() (surf uint32, id driver.NodeID, op byte, rest []byte) {
		t.Helper()
		kind, payload, err := readMessage(in)
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind != msgExtended || len(payload) < 10 || payload[0] != extNativeFocus {
			t.Fatalf("unexpected message kind=%d payload=%v", kind, payload)
		}
		r := reader{buf: payload[1:]}
		return r.u32(), driver.NodeID(r.u32()), r.byte(), r.buf
	}

	// Focus(Forward) -> routes to box.Focus(Forward) and replies moved=true.
	var msg writer
	msg.u32(0)
	msg.u32(10)
	msg.byte(nativeFocusFocus)
	msg.u32(7)
	msg.byte(byte(driver.NativeFocusForward))
	msg.u64(5)
	s.handleNativeFocus(&reader{buf: msg.buf})
	if got := box.take(); !slices.Equal(got, []string{"focus forward"}) {
		t.Fatalf("after forward focus: %q", got)
	}
	surf, id, op, rest := readExt()
	r := reader{buf: rest}
	if surf != 0 || id != 10 || op != nativeFocusReply || r.u32() != 7 || r.byte() != 1 {
		t.Fatalf("reply = surf=%d id=%d op=%d rest=%v", surf, id, op, rest)
	}

	// Stale generation is dropped without calling Focus or replying.
	var stale writer
	stale.u32(0)
	stale.u32(10)
	stale.byte(nativeFocusFocus)
	stale.u32(8)
	stale.byte(byte(driver.NativeFocusBackward))
	stale.u64(4)
	s.handleNativeFocus(&reader{buf: stale.buf})
	if got := box.take(); len(got) != 0 {
		t.Fatalf("stale focus was not dropped: %q", got)
	}

	// Focus(Backward) with ret=false -> replies moved=false.
	box.ret = false
	var back writer
	back.u32(0)
	back.u32(10)
	back.byte(nativeFocusFocus)
	back.u32(9)
	back.byte(byte(driver.NativeFocusBackward))
	back.u64(5)
	s.handleNativeFocus(&reader{buf: back.buf})
	if got := box.take(); !slices.Equal(got, []string{"focus backward"}) {
		t.Fatalf("after backward focus: %q", got)
	}
	surf, id, op, rest = readExt()
	r = reader{buf: rest}
	if surf != 0 || id != 10 || op != nativeFocusReply || r.u32() != 9 || r.byte() != 0 {
		t.Fatalf("backward reply = surf=%d id=%d op=%d rest=%v", surf, id, op, rest)
	}

	// NativeContext.FocusNext and FocusPrevious send extNativeFocus for both NativeFocuser and plain components.
	box.ctx.FocusNext()
	surf, id, op, rest = readExt()
	if surf != 0 || id != 10 || op != nativeFocusNext || len(rest) != 0 {
		t.Fatalf("FocusNext = surf=%d id=%d op=%d rest=%v", surf, id, op, rest)
	}
	plain.ctx.FocusPrevious()
	surf, id, op, rest = readExt()
	if surf != 0 || id != 11 || op != nativeFocusPrevious || len(rest) != 0 {
		t.Fatalf("FocusPrevious = surf=%d id=%d op=%d rest=%v", surf, id, op, rest)
	}

	// Blur runs once and is idempotent on duplicate blur messages.
	var blur writer
	blur.u32(0)
	blur.u32(10)
	blur.byte(nativeFocusBlur)
	blur.u64(5)
	s.handleNativeFocus(&reader{buf: blur.buf})
	s.handleNativeFocus(&reader{buf: blur.buf})
	if got := box.take(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("after blur: %q", got)
	}

	// Direct touch (EventFocus without msgNativeFocus) marks focused so deleting blurs before closing.
	s.nativeFocused(0, 10)
	s.trackNatives(0, &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 10},
	}})
	if got := box.take(); !slices.Equal(got, []string{"blur", "close"}) {
		t.Fatalf("delete while focused: %q, want [blur close]", got)
	}
}

func TestNativeFocusGatedOnFeatureBit(t *testing.T) {
	var writes int
	s := newSurface(nil, folderTestPipe{write: func(p []byte) (int, error) {
		writes++
		return len(p), nil
	}})
	s.EnableNative()
	s.extendedMessages.Store(true)
	// Old runtime: extended messages supported, but NOT featNativeFocus.
	s.protocolFeatures.Store(featExtendedMessages)
	s.fence.attach(0, 1)
	var box *stubFocusComponent
	s.components = driver.NativeComponents{
		"focus": func(cx *driver.NativeContext) driver.NativeComponent {
			box = &stubFocusComponent{ctx: cx, view: "android.widget.EditText", ret: true}
			return box
		},
	}
	s.trackNatives(0, &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemNative, ID: 1, Payload: &driver.NativeConfig{Component: "focus"}},
	}})

	box.ctx.FocusNext()
	box.ctx.FocusPrevious()
	s.sendNativeFocusReply(0, 1, 1, true)
	if writes != 0 {
		t.Fatalf("wrote %d frames to runtime without featNativeFocus, want 0", writes)
	}
}
