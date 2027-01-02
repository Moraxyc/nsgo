package tui

import (
	"slices"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type focusTestComponent struct {
	mu      sync.Mutex
	cx      *driver.NativeContext
	accept  bool
	log     []string
	label   string
	closed  bool
	changed chan struct{}
}

func (c *focusTestComponent) record(entry string) {
	c.mu.Lock()
	c.log = append(c.log, entry)
	ch := c.changed
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (c *focusTestComponent) peekLog() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.log)
}

func (c *focusTestComponent) takeLog() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.log)
	c.log = nil
	return out
}

func (c *focusTestComponent) View() any { return c }
func (c *focusTestComponent) SetProp(name string, value any) {
	if name == "label" {
		if s, ok := value.(string); ok {
			c.label = s
		}
		c.record("prop:" + c.label)
	}
}
func (c *focusTestComponent) Command(string, any) {}
func (c *focusTestComponent) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.record("close")
}
func (c *focusTestComponent) Focus(dir driver.NativeFocusDirection) bool {
	c.record("focus " + dir.String())
	return c.accept
}
func (c *focusTestComponent) Blur() {
	c.record("blur")
}
func (c *focusTestComponent) Render(g *driver.TerminalGrid) {
	if c.label != "" {
		g.Write(0, 0, c.label, driver.TerminalCell{})
	}
}

func TestNativeComponentFocusRouting(t *testing.T) {
	var events []driver.Event
	tr := newTree(func(e driver.Event) { events = append(events, e) })
	var box *focusTestComponent
	tr.setComponents(driver.NativeComponents{
		"focus.box": func(cx *driver.NativeContext) driver.NativeComponent {
			box = &focusTestComponent{cx: cx, accept: true}
			return box
		},
	})

	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindNative},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemNative, ID: 3, Payload: &driver.NativeConfig{Component: "focus.box"}},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 4, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1}},
	}})
	if box == nil {
		t.Fatal("focus.box component was not created")
	}

	tr.setFocus(tr.views[2])
	events = nil

	// Tab forward reaches the native component with NativeFocusForward.
	tr.tab(false)
	if tr.focus != tr.views[3] {
		t.Fatalf("after Tab: focus = %v, want view 3", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"focus forward"}) {
		t.Fatalf("Tab forward log = %v, want [focus forward]", got)
	}
	if !slices.ContainsFunc(events, func(e driver.Event) bool { return e.Kind == driver.EventFocus && e.ID == 3 }) {
		t.Fatalf("Tab forward did not emit EventFocus for view 3: %+v", events)
	}

	// Tab forward leaves the native component and blurs it.
	events = nil
	tr.tab(false)
	if tr.focus != tr.views[4] {
		t.Fatalf("after second Tab: focus = %v, want view 4", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("Tab out log = %v, want [blur]", got)
	}
	if !slices.ContainsFunc(events, func(e driver.Event) bool { return e.Kind == driver.EventBlur && e.ID == 3 }) {
		t.Fatalf("Tab out did not emit EventBlur for view 3: %+v", events)
	}

	// Shift+Tab reaches the native component with NativeFocusBackward.
	tr.tab(true)
	if tr.focus != tr.views[3] {
		t.Fatalf("after Shift+Tab: focus = %v, want view 3", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"focus backward"}) {
		t.Fatalf("Shift+Tab log = %v, want [focus backward]", got)
	}

	// FocusNext hands focus to view 4 and blurs the component.
	box.cx.FocusNext()
	if tr.focus != tr.views[4] {
		t.Fatalf("after FocusNext: focus = %v, want view 4", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("FocusNext log = %v, want [blur]", got)
	}

	// Ref.Focus (ItemFocus) delivers NativeFocusProgrammatic.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemFocus, ID: 3}}})
	if tr.focus != tr.views[3] {
		t.Fatalf("after ItemFocus: focus = %v, want view 3", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("ItemFocus log = %v, want [focus programmatic]", got)
	}

	// FocusPrevious hands focus to view 2 and blurs the component.
	box.cx.FocusPrevious()
	if tr.focus != tr.views[2] {
		t.Fatalf("after FocusPrevious: focus = %v, want view 2", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("FocusPrevious log = %v, want [blur]", got)
	}

	// When Focus returns false, the element still keeps focus and blurs when leaving.
	box.accept = false
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemFocus, ID: 3}}})
	if tr.focus != tr.views[3] {
		t.Fatalf("when Focus returns false: focus = %v, want view 3", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("reject Focus log = %v, want [focus programmatic]", got)
	}
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemBlur, ID: 3}}})
	if tr.focus != nil {
		t.Fatalf("after ItemBlur: focus = %v, want nil", tr.focus)
	}
	if got := box.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("ItemBlur log = %v, want [blur]", got)
	}

	// Turning Focusable off removes the component from Tab order.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Focusable: false}},
	}})
	tr.setFocus(tr.views[2])
	tr.tab(false)
	if tr.focus != tr.views[4] {
		t.Fatalf("Tab did not skip non-Focusable native component: focus = %v, want view 4", tr.focus)
	}

	// Deleting a focused component runs Blur before Close and ignores late FocusNext.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemFocus, ID: 3},
	}})
	box.takeLog()
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: 3}}})
	if got := box.takeLog(); !slices.Equal(got, []string{"blur", "close"}) {
		t.Fatalf("delete focused component log = %v, want [blur close]", got)
	}
	box.cx.FocusNext()
	if tr.focus != nil {
		t.Fatalf("late FocusNext after delete moved focus to %v", tr.focus)
	}
}

func TestNativeComponentFocusScopeModalAndInitOrder(t *testing.T) {
	tr := newTree(nil)
	var scoped, solo, early *focusTestComponent
	var plainCx *driver.NativeContext
	tr.setComponents(driver.NativeComponents{
		"focus.scoped": func(cx *driver.NativeContext) driver.NativeComponent {
			scoped = &focusTestComponent{cx: cx, accept: true}
			return scoped
		},
		"focus.solo": func(cx *driver.NativeContext) driver.NativeComponent {
			solo = &focusTestComponent{cx: cx, accept: true}
			return solo
		},
		"focus.early": func(cx *driver.NativeContext) driver.NativeComponent {
			early = &focusTestComponent{cx: cx, accept: true}
			return early
		},
		"focus.plain": func(cx *driver.NativeContext) driver.NativeComponent {
			plainCx = cx
			return &directRendererComponent{text: "plain"}
		},
	})

	// FocusScope confines FocusNext/FocusPrevious to views inside the scope.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
		{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemCreate, ID: 2, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 2, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		// Scope holding view 4 (input) and view 5 (native).
		{Kind: driver.ItemCreate, ID: 3, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 3, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 3, ViewProps: &driver.ViewProps{FocusScope: true}},
		{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput},
		{Kind: driver.ItemInsert, ID: 4, Parent: 3},
		{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemCreate, ID: 5, View: driver.KindNative},
		{Kind: driver.ItemInsert, ID: 5, Parent: 3},
		{Kind: driver.ItemViewStyle, ID: 5, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 5, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemNative, ID: 5, Payload: &driver.NativeConfig{Component: "focus.scoped"}},
	}})

	tr.setFocus(tr.views[5])
	scoped.takeLog()
	scoped.cx.FocusNext()
	if tr.focus != tr.views[4] {
		t.Fatalf("FocusNext inside FocusScope focused %v, want view 4 (wrapped inside scope)", tr.focus)
	}
	if got := scoped.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("FocusNext wrap log = %v, want [blur]", got)
	}
	tr.setFocus(tr.views[5])
	scoped.takeLog()
	scoped.cx.FocusPrevious()
	if tr.focus != tr.views[4] {
		t.Fatalf("FocusPrevious inside FocusScope focused %v, want view 4", tr.focus)
	}

	// Presenting a modal blurs the covered native component, blocks its FocusNext,
	// and dismissing restores programmatic focus.
	tr.setFocus(tr.views[5])
	scoped.takeLog()
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 6, View: driver.KindModal},
		{Kind: driver.ItemInsert, ID: 6, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 6, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemCreate, ID: 7, View: driver.KindNative},
		{Kind: driver.ItemInsert, ID: 7, Parent: 6},
		{Kind: driver.ItemViewStyle, ID: 7, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 7, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemNative, ID: 7, Payload: &driver.NativeConfig{Component: "focus.solo"}},
	}})
	if tr.focus != tr.views[7] {
		t.Fatalf("modal focus = %v, want view 7", tr.focus)
	}
	if got := scoped.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("modal cover blur log = %v, want [blur]", got)
	}
	if got := solo.takeLog(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("modal native focus log = %v, want [focus programmatic]", got)
	}
	// Covered component calling FocusNext must not steal focus from the modal.
	scoped.cx.FocusNext()
	if tr.focus != tr.views[7] {
		t.Fatalf("covered FocusNext stole focus from modal: %v", tr.focus)
	}
	// Sole stop in the modal: FocusNext blurs it.
	solo.cx.FocusNext()
	if tr.focus != nil {
		t.Fatalf("FocusNext with no other stop left focus on %v", tr.focus)
	}
	if got := solo.takeLog(); !slices.Equal(got, []string{"blur"}) {
		t.Fatalf("sole FocusNext blur log = %v, want [blur]", got)
	}
	// Dismiss modal: focus restores to view 5 with NativeFocusProgrammatic.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemDelete, ID: 7},
		{Kind: driver.ItemDelete, ID: 6},
	}})
	if tr.focus != tr.views[5] {
		t.Fatalf("dismiss modal focus = %v, want view 5", tr.focus)
	}
	if got := scoped.takeLog(); !slices.Equal(got, []string{"focus programmatic"}) {
		t.Fatalf("dismiss modal restore log = %v, want [focus programmatic]", got)
	}

	// Non-NativeFocuser focusable native view still takes Tab and FocusNext cleanly.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 8, View: driver.KindNative},
		{Kind: driver.ItemInsert, ID: 8, Parent: 3},
		{Kind: driver.ItemViewStyle, ID: 8, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 8, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemNative, ID: 8, Payload: &driver.NativeConfig{Component: "focus.plain"}},
	}})
	tr.setFocus(tr.views[8])
	plainCx.FocusNext()
	if tr.focus != tr.views[4] {
		t.Fatalf("plain native FocusNext focused %v, want view 4", tr.focus)
	}

	// ItemFocus arriving before ItemNative in the same batch notifies Focus after initial props.
	tr.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 9, View: driver.KindNative},
		{Kind: driver.ItemInsert, ID: 9, Parent: 1},
		{Kind: driver.ItemViewStyle, ID: 9, ViewStyle: &driver.ViewStyle{Opacity: 1}},
		{Kind: driver.ItemViewProps, ID: 9, ViewProps: &driver.ViewProps{Focusable: true}},
		{Kind: driver.ItemFocus, ID: 9},
		{Kind: driver.ItemNative, ID: 9, Payload: &driver.NativeConfig{
			Component: "focus.early",
			Props:     map[string]any{"label": "ready"},
		}},
	}})
	if got := early.takeLog(); !slices.Equal(got, []string{"prop:ready", "focus programmatic"}) {
		t.Fatalf("ItemFocus before ItemNative log = %v, want [prop:ready focus programmatic]", got)
	}

	// tree.close blurs a focused native component before calling Close.
	tr.close()
	if got := early.takeLog(); !slices.Equal(got, []string{"blur", "close"}) {
		t.Fatalf("tree.close log = %v, want [blur close]", got)
	}
}
