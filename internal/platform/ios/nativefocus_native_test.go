//go:build ios && nsgotest

package ios

import (
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// focusBox is a component with a text field of its own, which it focuses
// when the focus reaches its view.
type focusBox struct {
	ctx         *driver.NativeContext
	view, field objc.ID
	heard       []string
}

func (b *focusBox) View() any           { return b.view }
func (b *focusBox) SetProp(string, any) {}
func (b *focusBox) Command(string, any) {}
func (b *focusBox) Close()              {}
func (b *focusBox) Blur()               { b.heard = append(b.heard, "blur") }
func (b *focusBox) Focus(d driver.NativeFocusDirection) bool {
	b.heard = append(b.heard, "focus "+d.String())
	return objc.Send[bool](b.field, selBecomeFirst)
}

// A Focusable native component takes the focus into a field of its own
// while its element keeps the engine's focus; FocusNext and FocusPrevious
// hand it to the fields beside it, and Ref.Blur takes it from the
// component's field.
func TestNativeComponentTakesTheFocus(t *testing.T) {
	if OnTVForTest() {
		t.Skip("the focus engine moves an Apple TV's focus")
	}
	var box *focusBox
	onMainSync(func() {
		if runner.components == nil {
			runner.components = driver.NativeComponents{}
		}
		runner.components["focus-test.box"] = func(ctx *driver.NativeContext) driver.NativeComponent {
			view := objc.ID(apple.Class("UIView")).Send(sel("new"))
			field := objc.ID(apple.Class("UITextField")).Send(sel("new"))
			field.Send(selSetFrame, apple.CGRect{Size: apple.CGSize{Width: 120, Height: 24}})
			view.Send(sel("addSubview:"), field)
			box = &focusBox{ctx: ctx, view: view, field: field}
			return box
		}
	})
	t.Cleanup(func() { onMainSync(func() { delete(runner.components, "focus-test.box") }) })
	var ref core.Ref
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		field := func(id string) core.Node {
			return core.Input{TestID: id, Style: core.Style{Width: core.Pt(200), Height: core.Pt(28)}}
		}
		return core.View{Style: core.Style{Padding: core.All(12), Gap: 6}, Children: []core.Node{
			field("first"),
			core.Native{Component: "focus-test.box", TestID: "box", Ref: &ref, Focusable: func() bool { return true },
				Style: core.Style{Width: core.Pt(200), Height: core.Pt(28)}},
			field("last"),
		}}
	})
	app.WaitUntil(5*time.Second, func() bool {
		var ready bool
		onMainSync(func() { ready = box != nil && box.view.Send(sel("window")) != 0 })
		return ready
	})
	step := func(what string, act func(), focused string, heard []string, inBox bool) {
		t.Helper()
		act()
		deadline := time.Now().Add(5 * time.Second)
		for {
			app.Settle()
			var h []string
			var in bool
			onMainSync(func() { h, in = slices.Clone(box.heard), objc.Send[bool](box.field, sel("isFirstResponder")) })
			if app.Find("id:"+focused).Focused && slices.Equal(h, heard) && in == inBox {
				onMainSync(func() { box.heard = nil })
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the component heard %q, want %q; its field has the focus: %v; %s focused: %v",
					what, h, heard, in, focused, app.Find("id:"+focused).Focused)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	step("Ref.Focus", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"}, true)
	step("FocusNext", box.ctx.FocusNext, "last", []string{"blur"}, false)
	step("Ref.Focus again", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"}, true)
	step("FocusPrevious", box.ctx.FocusPrevious, "first", []string{"blur"}, false)
	step("Ref.Focus once more", func() { app.Post(ref.Focus) }, "box", []string{"focus programmatic"}, true)
	app.Post(ref.Blur)
	deadline := time.Now().Add(5 * time.Second)
	for {
		app.Settle()
		var h []string
		var in bool
		onMainSync(func() { h, in = slices.Clone(box.heard), objc.Send[bool](box.field, sel("isFirstResponder")) })
		if !app.Find("id:box").Focused && slices.Equal(h, []string{"blur"}) && !in {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Ref.Blur: the component heard %q; its field has the focus: %v", h, in)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
