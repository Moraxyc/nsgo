//go:build js && wasm && nsgotest

package web

import (
	"slices"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// focusBox is a web native component with two DOM inputs of its own, which it
// focuses according to Tab direction when focus lands on its host element.
type focusBox struct {
	ctx        *driver.NativeContext
	root       js.Value
	first      js.Value
	second     js.Value
	reject     bool
	mu         *sync.Mutex
	heard      *[]string
	closed     *bool
	blurBefore *bool
}

func (b *focusBox) View() any           { return b.root }
func (b *focusBox) SetProp(string, any) {}
func (b *focusBox) Command(string, any) {}
func (b *focusBox) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed != nil {
		*b.closed = true
	}
}
func (b *focusBox) Blur() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.blurBefore != nil && b.closed != nil && !*b.closed {
		*b.blurBefore = true
	}
	*b.heard = append(*b.heard, "blur")
}
func (b *focusBox) Focus(d driver.NativeFocusDirection) bool {
	b.mu.Lock()
	*b.heard = append(*b.heard, "focus "+d.String())
	reject := b.reject
	b.mu.Unlock()
	if reject {
		return false
	}
	if d == driver.NativeFocusBackward && b.second.Truthy() {
		b.second.Call("focus")
		return true
	}
	b.first.Call("focus")
	return true
}

func newFocusBox(doc js.Value, ctx *driver.NativeContext, mu *sync.Mutex, heard *[]string, twoInputs, reject bool) *focusBox {
	root := doc.Call("createElement", "div")
	first := doc.Call("createElement", "input")
	first.Call("setAttribute", "type", "text")
	first.Call("setAttribute", "data-native-input", "first")
	root.Call("appendChild", first)
	var second js.Value
	if twoInputs {
		second = doc.Call("createElement", "input")
		second.Call("setAttribute", "type", "text")
		second.Call("setAttribute", "data-native-input", "second")
		root.Call("appendChild", second)
	}
	return &focusBox{
		ctx:    ctx,
		root:   root,
		first:  first,
		second: second,
		reject: reject,
		mu:     mu,
		heard:  heard,
	}
}

func requireBrowserTestHost(t *testing.T) js.Value {
	t.Helper()
	g := js.Global()
	doc := g.Get("document")
	if !doc.Truthy() || g.Get("nsgoTest").Type() != js.TypeFunction {
		t.Skip("requires the browser test host: run with nsgo test -target web")
	}
	return doc
}

func openNativeFocusSurface(t *testing.T, id string, app func(*core.Scope) core.Node, components driver.NativeComponents) (*surface, js.Value) {
	t.Helper()
	doc := requireBrowserTestHost(t)
	mount := doc.Call("createElement", "div")
	mount.Set("id", id)
	setStyle(mount, map[string]string{"width": "320px", "height": "240px"})
	doc.Get("body").Call("prepend", mount)
	s := open(app, Options{Mount: "#" + id, Components: components}, nil)
	t.Cleanup(func() {
		s.engine.Close()
		mount.Call("remove")
	})
	return s, mount
}

func sendBrowserKey(t *testing.T, s *surface, key string) {
	t.Helper()
	if err := (&testSurface{s: s}).Key(key); err != nil {
		t.Fatalf("key %q: %v", key, err)
	}
	s.engine.Sync()
}

// A Focusable native component takes part in keyboard focus on the web:
// Tab reaches it and Focus receives the Tab direction, moving focus within its
// DOM keeps the engine's focus on the element, leaving it runs Blur and reports
// OnBlur, Shift+Tab steps back through it and out past its host element, and
// FocusNext / FocusPrevious follow the engine's Tab order.
func TestNativeComponentTakesPartInTab(t *testing.T) {
	doc := requireBrowserTestHost(t)
	var (
		mu      sync.Mutex
		heard   []string
		focused string
		box     *focusBox
	)
	setFocused := func(v string) {
		mu.Lock()
		focused = v
		mu.Unlock()
	}
	getFocused := func() string {
		mu.Lock()
		defer mu.Unlock()
		return focused
	}
	takeHeard := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(heard)
		heard = nil
		return out
	}

	components := driver.NativeComponents{
		"focus-test.box": func(ctx *driver.NativeContext) driver.NativeComponent {
			box = newFocusBox(doc, ctx, &mu, &heard, true, false)
			return box
		},
	}
	app := func(cx *core.Scope) core.Node {
		field := func(id string) core.Node {
			return core.Input{
				TestID:  id,
				Style:   core.Style{Width: core.Pt(200), Height: core.Pt(28)},
				OnFocus: func() { setFocused(id) },
			}
		}
		return core.View{Style: core.Style{Padding: core.All(12), Gap: 6}, Children: []core.Node{
			field("first"),
			core.Native{
				Component: "focus-test.box",
				TestID:    "box",
				Focusable: func() bool { return true },
				Style:     core.Style{Width: core.Pt(200), Height: core.Pt(28)},
				OnFocus:   func() { setFocused("box") },
				OnBlur:    func() { setFocused(getFocused() + "-blur") },
			},
			field("last"),
		}}
	}

	s, mount := openNativeFocusSurface(t, "nsgo-native-focus-tab", app, components)
	find := func(id string) js.Value { return mount.Call("querySelector", `[data-testid="`+id+`"]`) }
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (active=%v, focused=%q, heard=%q)",
					what, doc.Get("activeElement").Get("outerHTML"), getFocused(), takeHeard())
			}
			time.Sleep(10 * time.Millisecond)
			s.engine.Sync()
		}
	}
	wait("mounted controls", func() bool {
		return find("first").Truthy() && find("last").Truthy() && box != nil && box.first.Truthy()
	})

	firstInput := find("first")
	lastInput := find("last")
	step := func(what string, act func(), wantEl js.Value, wantState string, wantHeard []string) {
		t.Helper()
		act()
		wait(what, func() bool {
			return doc.Get("activeElement").Equal(wantEl) && getFocused() == wantState
		})
		// Give any deferred callbacks a turn before reading heard.
		time.Sleep(20 * time.Millisecond)
		s.engine.Sync()
		if got := takeHeard(); !slices.Equal(got, wantHeard) {
			t.Fatalf("%s: component heard %q, want %q", what, got, wantHeard)
		}
		if got := getFocused(); got != wantState {
			t.Fatalf("%s: engine focus %q, want %q", what, got, wantState)
		}
	}

	step("initial focus on first field", func() { firstInput.Call("focus") }, firstInput, "first", nil)
	step("Tab enters native component", func() { sendBrowserKey(t, s, "tab") }, box.first, "box", []string{"focus forward"})
	step("Tab inside component stays focused on element", func() { sendBrowserKey(t, s, "tab") }, box.second, "box", nil)
	step("FocusNext moves to last field", func() { box.ctx.FocusNext() }, lastInput, "last", []string{"blur"})
	step("Shift+Tab enters component backward", func() { sendBrowserKey(t, s, "shift+tab") }, box.second, "box", []string{"focus backward"})
	step("FocusPrevious moves to first field", func() { box.ctx.FocusPrevious() }, firstInput, "first", []string{"blur"})
	step("Tab enters component again", func() { sendBrowserKey(t, s, "tab") }, box.first, "box", []string{"focus forward"})
	step("Shift+Tab from first inner control steps past host to first field", func() { sendBrowserKey(t, s, "shift+tab") }, firstInput, "first", []string{"blur"})
	step("direct focus inside component adopts element without calling Focus", func() { box.second.Call("focus") }, box.second, "box", nil)
	step("leaving component blurs it", func() { firstInput.Call("focus") }, firstInput, "first", []string{"blur"})
}

// When NativeFocuser.Focus returns false, the host element itself takes and
// keeps DOM focus, including on Shift+Tab when an inner element is tabbable.
func TestNativeComponentFocusReturnsFalse(t *testing.T) {
	doc := requireBrowserTestHost(t)
	var (
		mu      sync.Mutex
		heard   []string
		focused string
		box     *focusBox
		boxRef  core.Ref
		scope   *core.Scope
	)
	setFocused := func(v string) {
		mu.Lock()
		focused = v
		mu.Unlock()
	}
	getFocused := func() string {
		mu.Lock()
		defer mu.Unlock()
		return focused
	}
	takeHeard := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(heard)
		heard = nil
		return out
	}

	components := driver.NativeComponents{
		"focus-test.reject": func(ctx *driver.NativeContext) driver.NativeComponent {
			box = newFocusBox(doc, ctx, &mu, &heard, false, true)
			return box
		},
	}
	app := func(cx *core.Scope) core.Node {
		scope = cx
		field := func(id string) core.Node {
			return core.Input{
				TestID:  id,
				Style:   core.Style{Width: core.Pt(200), Height: core.Pt(28)},
				OnFocus: func() { setFocused(id) },
			}
		}
		return core.View{Style: core.Style{Padding: core.All(12), Gap: 6}, Children: []core.Node{
			field("first"),
			core.Native{
				Component: "focus-test.reject",
				TestID:    "box",
				Ref:       &boxRef,
				Focusable: func() bool { return true },
				Style:     core.Style{Width: core.Pt(200), Height: core.Pt(28)},
				OnFocus:   func() { setFocused("box") },
				OnBlur:    func() { setFocused("box-blur") },
			},
			field("last"),
		}}
	}

	s, mount := openNativeFocusSurface(t, "nsgo-native-focus-reject", app, components)
	find := func(id string) js.Value { return mount.Call("querySelector", `[data-testid="`+id+`"]`) }
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (active=%v, focused=%q, heard=%q)",
					what, doc.Get("activeElement").Get("outerHTML"), getFocused(), takeHeard())
			}
			time.Sleep(10 * time.Millisecond)
			s.engine.Sync()
		}
	}
	wait("mounted controls", func() bool {
		return find("first").Truthy() && find("box").Truthy() && find("last").Truthy() && box != nil
	})
	firstInput, boxEl, lastInput := find("first"), find("box"), find("last")

	firstInput.Call("focus")
	wait("first focus", func() bool { return doc.Get("activeElement").Equal(firstInput) && getFocused() == "first" })

	sendBrowserKey(t, s, "tab")
	wait("Tab keeps focus on host element", func() bool {
		return doc.Get("activeElement").Equal(boxEl) && getFocused() == "box"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"focus forward"}) {
		t.Fatalf("Tab forward: heard %q, want [focus forward]", got)
	}

	lastInput.Call("focus")
	wait("last focus", func() bool { return doc.Get("activeElement").Equal(lastInput) && getFocused() == "last" })
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("leave to last: heard %q, want [blur]", got)
	}

	// Shift+Tab from last lands on box's inner <input> in DOM order, then
	// Focus(backward) returns false so the host element itself gets focus.
	sendBrowserKey(t, s, "shift+tab")
	wait("Shift+Tab moves focus to host element when Focus returns false", func() bool {
		return doc.Get("activeElement").Equal(boxEl) && getFocused() == "box"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"focus backward"}) {
		t.Fatalf("Shift+Tab backward: heard %q, want [focus backward]", got)
	}

	scope.Post(boxRef.Blur)
	wait("Ref.Blur blurs host element", func() bool {
		return !doc.Get("activeElement").Equal(boxEl) && getFocused() == "box-blur"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("Ref.Blur: heard %q, want [blur]", got)
	}

	scope.Post(boxRef.Focus)
	wait("Ref.Focus focuses host element programmatically", func() bool {
		return doc.Get("activeElement").Equal(boxEl) && getFocused() == "box"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("Ref.Focus: heard %q, want [focus programmatic]", got)
	}
}

// Ref.Focus, Ref.Blur, FocusScope wrapping, and unmount teardown all route
// cleanly through a native component's DOM element.
func TestNativeComponentRefFocusBlurScopeAndUnmount(t *testing.T) {
	doc := requireBrowserTestHost(t)
	var (
		mu         sync.Mutex
		heard      []string
		focused    string
		box        *focusBox
		boxRef     core.Ref
		scope      *core.Scope
		showBox    *core.Signal[bool]
		closed     bool
		blurBefore bool
	)
	setFocused := func(v string) {
		mu.Lock()
		focused = v
		mu.Unlock()
	}
	getFocused := func() string {
		mu.Lock()
		defer mu.Unlock()
		return focused
	}
	takeHeard := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(heard)
		heard = nil
		return out
	}

	components := driver.NativeComponents{
		"focus-test.scoped": func(ctx *driver.NativeContext) driver.NativeComponent {
			box = newFocusBox(doc, ctx, &mu, &heard, false, false)
			box.closed = &closed
			box.blurBefore = &blurBefore
			return box
		},
	}
	app := func(cx *core.Scope) core.Node {
		scope = cx
		showBox = core.NewSignal(cx, true)
		return core.View{Style: core.Style{Padding: core.All(12), Gap: 6}, Children: []core.Node{
			core.Input{TestID: "outside", Style: core.Style{Width: core.Pt(200), Height: core.Pt(28)}, OnFocus: func() { setFocused("outside") }},
			core.View{FocusScope: true, Style: core.Style{Gap: 6}, Children: []core.Node{
				core.Input{TestID: "scoped-first", Style: core.Style{Width: core.Pt(200), Height: core.Pt(28)}, OnFocus: func() { setFocused("scoped-first") }},
				core.Show{When: showBox.Get, Then: func(*core.Scope) core.Node {
					return core.Native{
						Component: "focus-test.scoped",
						TestID:    "box",
						Ref:       &boxRef,
						Focusable: func() bool { return true },
						Style:     core.Style{Width: core.Pt(200), Height: core.Pt(28)},
						OnFocus:   func() { setFocused("box") },
						OnBlur:    func() { setFocused("box-blur") },
					}
				}},
			}},
		}}
	}

	s, mount := openNativeFocusSurface(t, "nsgo-native-focus-scope", app, components)
	find := func(id string) js.Value { return mount.Call("querySelector", `[data-testid="`+id+`"]`) }
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (active=%v, focused=%q, heard=%q)",
					what, doc.Get("activeElement").Get("outerHTML"), getFocused(), takeHeard())
			}
			time.Sleep(10 * time.Millisecond)
			s.engine.Sync()
		}
	}
	wait("mounted controls", func() bool {
		return find("scoped-first").Truthy() && box != nil && box.first.Truthy()
	})
	scopedFirst := find("scoped-first")

	// Ref.Focus calls Focus(programmatic) and moves DOM focus to box.first.
	scope.Post(boxRef.Focus)
	wait("Ref.Focus reaches inner input", func() bool {
		return doc.Get("activeElement").Equal(box.first) && getFocused() == "box"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("Ref.Focus: heard %q, want [focus programmatic]", got)
	}

	// FocusNext wraps inside FocusScope instead of escaping to "outside".
	box.ctx.FocusNext()
	wait("FocusNext wraps inside FocusScope", func() bool {
		return doc.Get("activeElement").Equal(scopedFirst) && getFocused() == "scoped-first"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("FocusNext wrap: heard %q, want [blur]", got)
	}

	// Shift+Tab from scoped-first wraps inside FocusScope back to box with backward direction.
	sendBrowserKey(t, s, "shift+tab")
	wait("Shift+Tab wraps inside FocusScope to box", func() bool {
		return doc.Get("activeElement").Equal(box.first) && getFocused() == "box"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"focus backward"}) {
		t.Fatalf("Shift+Tab wrap: heard %q, want [focus backward]", got)
	}

	// Tab from box.first wraps inside FocusScope back to scoped-first.
	sendBrowserKey(t, s, "tab")
	wait("Tab wraps inside FocusScope to scoped-first", func() bool {
		return doc.Get("activeElement").Equal(scopedFirst) && getFocused() == "scoped-first"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("Tab wrap: heard %q, want [blur]", got)
	}

	// Ref.Blur blurs the inner DOM input and runs Blur().
	scope.Post(boxRef.Focus)
	wait("Ref.Focus again", func() bool {
		return doc.Get("activeElement").Equal(box.first) && getFocused() == "box"
	})
	takeHeard()
	scope.Post(boxRef.Blur)
	wait("Ref.Blur clears inner DOM focus", func() bool {
		return !doc.Get("activeElement").Equal(box.first) && getFocused() == "box-blur"
	})
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("Ref.Blur: heard %q, want [blur]", got)
	}

	// Unmounting a focused native component calls Blur() before Close().
	scope.Post(boxRef.Focus)
	wait("Ref.Focus before unmount", func() bool {
		return doc.Get("activeElement").Equal(box.first) && getFocused() == "box"
	})
	takeHeard()
	scope.Post(func() { showBox.Set(false) })
	wait("unmount closes component", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return closed
	})
	mu.Lock()
	gotBlurBefore := blurBefore
	mu.Unlock()
	if !gotBlurBefore {
		t.Fatal("expected Blur() to run before Close() when unmounting a focused native component")
	}
	if got := takeHeard(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("unmount: heard %q, want [blur]", got)
	}
}
