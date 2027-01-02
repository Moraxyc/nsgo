package core

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Native shows a view of a component the app registered with its
// platform by name (nsgo.Component), filling the element's box. Props
// reach the component's SetProp when they change, events it emits reach
// OnEvent, and Ref.Command runs its commands. An unknown name shows an
// empty box.
type Native struct {
	// Component is the registered name.
	Component string
	// Props are the component's own props; PropsFunc, when set, replaces
	// them, again when what it reads changes. A prop that goes away is
	// set to nil. Values cross to Android as JSON. A prop whose value is
	// an AnimatedNode is bound to it instead: the platform's frame clock
	// hands the component its number or color on the frames it changes,
	// with no work for the engine (driver.AnimatedPropSetter). A prop whose
	// value is a *Ref reaches the component as the ID of the view it
	// names, 0 until it mounts: the platform's own components, such as
	// base.SplitView's on iOS, place those views.
	Props     map[string]any
	PropsFunc func() map[string]any
	Style     Style
	StyleFunc func() Style

	// OnEvent receives what the component emits.
	OnEvent func(name string, data any)
	// OnError receives an error when the platform cannot host native components,
	// such as mini programs (matching errors.ErrUnsupported).
	OnError  func(err error)
	OnPress  func(PressEvent)
	OnLayout func(Bounds)
	// Focusable, when set, says whether the component's view is a Tab stop
	// on desktops, following what it reads. A component implementing
	// NativeFocuser then hands the focus to its own controls, and the
	// element stays focused while they hold it.
	Focusable func() bool
	// OnFocus and OnBlur follow the keyboard focus to and from the
	// component's view and its own controls.
	OnFocus, OnBlur func()
	Ref             *Ref
	Label           string
	LabelFunc       func() string
	LabelledBy      []*Ref
	Invalid         func() bool
	TestID          string

	// What core's system controls (SystemButton) add: their role and changing test ID, the menu a press opens, and that a stretched side leaves the other as the component asked, where a picture's keeps the ratio.
	role       Role
	control    bool
	testIDFunc func() string
	menu       func() []MenuItem
	// chosen is the prop that the user changes in the component itself, which then reports "change". The component gets the app's value again after each, so it goes back when the app did not take the choice.
	chosen string
}

// Render implements Node.
func (v Native) Render(*Scope) Node { return v }

func (v Native) mountIn(t *Tree, cx *Scope, parent *node) { t.mountNative(cx, parent, v) }

type nativeNode struct {
	component string
	props     map[string]any
	sent      map[string]any
	bound     []driver.NativeBinding // the bindings sent
	named     bool                   // the component's name was sent
	size      Size                   // what the component asked for
	control   bool                   // stretching a side leaves the other as asked
	chosen    string                 // the prop the component changes itself
	event     func(name string, data any)
	onError   func(error)
	symbol    *symbolNode // an Icon's SF Symbol
}

func (t *Tree) mountNative(cx *Scope, parent *node, v Native) {
	t.enableNative()
	n := t.newNode(driver.KindNative, parent, cx)
	t.setLabels(n, nil, v.LabelledBy)
	t.bindStyle(cx, n, v.Style, v.StyleFunc)
	t.setRef(n, v.Ref)
	n.setHandlers(handlers{press: v.OnPress, layout: v.OnLayout, focus: v.OnFocus, blur: v.OnBlur})
	n.setProps(driver.ViewProps{Role: v.role, Label: v.Label, TestID: v.TestID})
	if v.LabelFunc != nil {
		t.bindAccessibilityText(cx, n, &n.ownProps().Label, v.LabelFunc)
	}
	if v.Invalid != nil {
		t.bindBool(cx, n, v.Invalid, &n.ownProps().Invalid)
	}
	if v.testIDFunc != nil {
		t.bindAccessibilityText(cx, n, &n.ownProps().TestID, v.testIDFunc)
	}
	if v.menu != nil {
		t.bindViewMenu(cx, n, v.menu, nil)
	}
	t.bindFocusable(cx, n, v.Focusable)
	nn := &nativeNode{component: v.Component, control: v.control, chosen: v.chosen, props: v.Props, event: v.OnEvent, onError: v.OnError}
	n.ownExtra().native = nn
	if v.PropsFunc != nil {
		cx.renderEffect(func() {
			nn.props = v.PropsFunc()
			t.touch(n)
		})
	}
}

// SplitViewComponent is base.SplitView's native component on iOS, a
// UISplitViewController holding the views of the columns its props name.
const SplitViewComponent = driver.SplitViewComponent

// sendable is prop value v as it reaches the component: a *Ref as the ID
// of the view it names.
func sendable(v any) any {
	if r, ok := v.(*Ref); ok {
		if r == nil || r.n == nil || r.n.deleted {
			return NodeID(0)
		}
		return r.n.id
	}
	return v
}

// changes returns the props that differ from those sent, or nil, and
// records them as sent.
func (nn *nativeNode) changes() map[string]any {
	var out map[string]any
	set := func(k string, v any) {
		if out == nil {
			out = map[string]any{}
		}
		out[k] = v
	}
	props := nn.props
	for _, v := range nn.props {
		if _, ok := v.(*Ref); ok {
			props = make(map[string]any, len(nn.props))
			for k, v := range nn.props {
				props[k] = sendable(v)
			}
			break
		}
	}
	for k, v := range props {
		if old, ok := nn.sent[k]; !ok || !reflect.DeepEqual(old, v) {
			// A bound prop is not sent; a value replacing a node is.
			if !isBound(v) {
				set(k, v)
			}
		}
	}
	for k := range nn.sent {
		if _, ok := props[k]; !ok {
			set(k, nil)
		}
	}
	if out != nil || !maps.EqualFunc(props, nn.sent, func(a, b any) bool { return reflect.DeepEqual(a, b) }) {
		nn.sent = make(map[string]any, len(props))
		maps.Copy(nn.sent, props)
	}
	return out
}

// isBound reports whether a prop's value is a node of the animation
// graph, which drives the prop rather than being sent.
func isBound(v any) bool {
	a, ok := v.(AnimatedNode)
	return ok && a.animated() != nil
}

// bindings returns the props animated nodes drive, by name.
func (nn *nativeNode) bindings() []driver.NativeBinding {
	var out []driver.NativeBinding
	for k, v := range nn.props {
		if isBound(v) {
			n := v.(AnimatedNode).animated()
			out = append(out, driver.NativeBinding{Name: k, Node: n.id, Color: n.color})
		}
	}
	slices.SortFunc(out, func(a, b driver.NativeBinding) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// emitNative adds n's ItemNative when its component or props changed.
func (t *Tree) emitNative(n *node) {
	nn := n.native
	props := nn.changes()
	bindings := nn.bindings()
	bind := !slices.Equal(bindings, nn.bound)
	if nn.named && props == nil && !bind {
		return
	}
	nn.named = true
	nn.bound = bindings
	t.items = append(t.items, driver.MountItem{Kind: driver.ItemNative, ID: n.id,
		Payload: &driver.NativeConfig{Component: nn.component, Props: props, Bind: bind, Bindings: bindings}})
}

// dispatchNative handles a native view's events.
func (t *Tree) dispatchNative(n *node, ev driver.Event) bool {
	nn := n.native
	switch ev.Kind {
	case driver.EventNative:
		if nn.event != nil {
			t.within(n.owner, func() { nn.event(ev.Text, ev.Data) })
		}
		if nn.chosen != "" && ev.Text == "change" && !n.deleted {
			delete(nn.sent, nn.chosen)
			t.touch(n)
		}
	case driver.EventNativeSize:
		if ev.Size != nn.size {
			nn.size = ev.Size
			t.relayout(n)
		}
	case driver.EventError:
		if nn.onError != nil {
			err := error(Unavailable(ev.Text))
			if e, ok := ev.Data.(error); ok && e != nil {
				err = &Error{Code: CodeUnavailable, Message: ev.Text, Err: e}
			}
			t.within(n.owner, func() { nn.onError(err) })
		}
	default:
		return false
	}
	return true
}

// Command has the component of the native view r names run name with
// args.
func (r *Ref) Command(name string, args any) {
	if r.n == nil || r.n.deleted || r.n.native == nil {
		return
	}
	r.t.commands = append(r.t.commands, driver.MountItem{Kind: driver.ItemNativeCommand, ID: r.n.id, Value: name, Payload: args})
	r.t.changed = true
}
