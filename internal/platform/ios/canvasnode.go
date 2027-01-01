//go:build ios

package ios

import (
	"cmp"
	"slices"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// A canvas's named parts are UIAccessibilityElements the canvas holds as
// a container, at their bounds in it, with their traits, label, hint, value,
// identifier and states. VoiceOver actions route to OnAccessibilityAction when
// the canvas handles them, or fall back to a tap at the node's center.

var canvasNodeClass objc.Class

// axNodes maps the elements to their canvas and node.
var axNodes = map[objc.ID]axNode{}

type axNode struct {
	v    *view
	node driver.CanvasNode
}

func registerCanvasNodes() {
	canvasNodeClass = register("NsgoCanvasNode", apple.Class("UIAccessibilityElement"), nil, []objc.MethodDef{
		{Cmd: sel("accessibilityActivate"), Fn: canvasNodeActivate},
		{Cmd: sel("accessibilityIncrement"), Fn: canvasNodeIncrement},
		{Cmd: sel("accessibilityDecrement"), Fn: canvasNodeDecrement},
		{Cmd: sel("accessibilityScroll:"), Fn: canvasNodeScroll},
		{Cmd: sel("accessibilityPerformEscape"), Fn: canvasNodeEscape},
	})
}

// canvasNodesEqual reports whether v already holds accessibility elements for
// the exact sequence in nodes.
func (v *view) canvasNodesEqual(nodes []driver.CanvasNode) bool {
	if len(v.axNodes) != len(nodes) {
		return false
	}
	for i, el := range v.axNodes {
		an, ok := axNodes[el]
		if !ok || an.node != nodes[i] {
			return false
		}
	}
	return true
}

// setCanvasNodes reconciles v's drawing's nodes as its accessibility elements
// in place (so VoiceOver keeps focus across value, state, bounds, and sibling
// updates). The batch announces their live-region changes once applied
// (viewtree.AnnounceCanvasLive).
func (v *view) setCanvasNodes(nodes []driver.CanvasNode) {
	if v.canvasNodesEqual(nodes) {
		return
	}
	prevEls := v.axNodes
	var prev []driver.CanvasNode
	if len(prevEls) > 0 {
		prev = make([]driver.CanvasNode, len(prevEls))
		for i, el := range prevEls {
			if an, ok := axNodes[el]; ok {
				prev[i] = an.node
			}
		}
	}
	if len(nodes) > 0 && canvasNodeClass == 0 {
		registerCanvasNodes()
	}
	var lang string
	if v.surface != nil {
		lang = v.surface.language
	}
	matches := driver.MatchCanvasNodes(prev, nodes, nil)
	reused := make([]bool, len(prevEls))
	nextEls := make([]objc.ID, len(nodes))
	for i, n := range nodes {
		if j := matches[i]; j >= 0 {
			el := prevEls[j]
			reused[j] = true
			if prev[j] != n {
				applyCanvasNode(el, n, lang)
			}
			axNodes[el] = axNode{v: v, node: n}
			nextEls[i] = el
			continue
		}
		el := objc.ID(canvasNodeClass).Send(sel("alloc")).Send(sel("initWithAccessibilityContainer:"), v.native)
		applyCanvasNode(el, n, lang)
		axNodes[el] = axNode{v: v, node: n}
		nextEls[i] = el
	}
	for j, el := range prevEls {
		if !reused[j] {
			delete(axNodes, el)
			el.Send(selRelease)
		}
	}
	v.axNodes = nextEls
	// A canvas with named parts is their container, not an element.
	v.native.Send(selSetIsAccessibilityElement, len(v.axNodes) == 0 && v.axElement)
	if !slices.Equal(prevEls, v.axNodes) {
		if len(v.axNodes) == 0 {
			v.native.Send(sel("setAccessibilityElements:"), objc.ID(0))
		} else {
			v.native.Send(sel("setAccessibilityElements:"), nsArray(v.axNodes))
		}
	}
}

func applyCanvasNode(el objc.ID, n driver.CanvasNode, lang string) {
	el.Send(selSetIsAccessibilityElement, true)
	el.Send(sel("setAccessibilityLabel:"), nsOrNil(n.Label))
	el.Send(selSetAccessibilityHint, nsOrNil(n.Hint))
	el.Send(selSetAccessibilityIdentifier, nsOrNil(cmp.Or(n.TestID, n.ID)))
	vp := driver.CanvasNodeViewProps(n)
	el.Send(selSetAccessibilityValue, nsOrNil(spokenValueIn(&vp, lang)))
	var t uint64
	switch n.Role {
	case driver.RoleButton, driver.RoleCheckbox, driver.RoleSwitch, driver.RoleRadio, driver.RoleTab,
		driver.RoleMenuItem, driver.RoleMenuItemCheckbox, driver.RoleMenuItemRadio,
		driver.RoleOption, driver.RoleTreeItem, driver.RoleCombobox:
		t = traits["Button"]
	case driver.RoleLink:
		t = traits["Link"]
	case driver.RoleHeader, driver.RoleColumnHeader, driver.RoleRowHeader:
		t = traits["Header"]
	case driver.RoleImage:
		t = traits["Image"]
	case driver.RoleText:
		t = traits["StaticText"]
	case driver.RoleTimer:
		t = traits["StaticText"] | traits["UpdatesFrequently"]
	case driver.RoleAdjustable, driver.RoleSpinButton:
		t = traits["Adjustable"]
	case driver.RoleProgressBar:
		t = traits["UpdatesFrequently"]
	case driver.RoleSearchField:
		t = traits["SearchField"]
	}
	actions := n.EffectiveActions()
	if actions.Has(driver.CanvasActionIncrement) || actions.Has(driver.CanvasActionDecrement) {
		t |= traits["Adjustable"]
	}
	if n.Selected {
		t |= traits["Selected"]
	}
	if n.Disabled {
		t |= traits["NotEnabled"]
	}
	if n.Busy {
		t |= traits["UpdatesFrequently"]
	}
	el.Send(selSetAccessibilityTraits, t)
	b := n.Bounds
	el.Send(sel("setAccessibilityFrameInContainerSpace:"), apple.Rect(float64(b.Origin.X), float64(b.Origin.Y),
		float64(b.Size.Width), float64(b.Size.Height)))
}

// focusAccessibilityNode moves VoiceOver to the named CanvasNode, or to v when
// nodeID is empty.
func (v *view) focusAccessibilityNode(nodeID string) {
	if nodeID == "" {
		v.focusAccessibility()
		return
	}
	for _, el := range v.axNodes {
		if an, ok := axNodes[el]; ok && an.node.NodeID() == nodeID {
			uiAccessibilityPost(layoutChanged, el)
			return
		}
	}
}

// releaseCanvasNodes lets a canvas's elements go.
func (v *view) releaseCanvasNodes() {
	for _, el := range v.axNodes {
		delete(axNodes, el)
		el.Send(selRelease)
	}
	v.axNodes = v.axNodes[:0]
}

// nsArray returns an autoreleased array of items, empty for none.
func nsArray(items []objc.ID) objc.ID {
	a := objc.ID(apple.Class("NSMutableArray")).Send(sel("array"))
	for _, it := range items {
		a.Send(sel("addObject:"), it)
	}
	return a
}

func (n axNode) sendAction(name string) bool {
	if n.v == nil || n.node.Disabled || !n.v.events.Has(driver.EventAccessibilityAction) || !n.node.HasAction(name) {
		return false
	}
	n.v.report(driver.Event{
		Kind:       driver.EventAccessibilityAction,
		Text:       name,
		CanvasNode: n.node.NodeID(),
	})
	return true
}

func canvasNodeIncrement(self objc.ID, _ objc.SEL) {
	if n, ok := axNodes[self]; ok {
		n.sendAction(driver.ActionIncrement)
	}
}

func canvasNodeDecrement(self objc.ID, _ objc.SEL) {
	if n, ok := axNodes[self]; ok {
		n.sendAction(driver.ActionDecrement)
	}
}

func canvasNodeScroll(self objc.ID, _ objc.SEL, _ int64) bool {
	n, ok := axNodes[self]
	return ok && n.sendAction(driver.ActionScroll)
}

func canvasNodeEscape(self objc.ID, _ objc.SEL) bool {
	n, ok := axNodes[self]
	return ok && n.sendAction(driver.ActionDismiss)
}

func canvasNodeActivate(self objc.ID, _ objc.SEL) bool {
	n, ok := axNodes[self]
	if !ok || n.node.Disabled {
		return false
	}
	if n.sendAction(driver.ActionActivate) {
		return true
	}
	v, b := n.v, n.node.Bounds
	s := v.surface
	center := apple.CGPoint{X: float64(b.Origin.X + b.Size.Width/2), Y: float64(b.Origin.Y + b.Size.Height/2)}
	at := objc.Send[apple.CGPoint](v.native, sel("convertPoint:toView:"), center, s.native)
	hit := objc.Send[objc.ID](s.native, sel("hitTest:withEvent:"), at, objc.ID(0))
	for ; hit != 0; hit = hit.Send(selSuperview) {
		w := views[hit]
		if w == nil || w.native != hit || int(w.id) >= len(s.views) || s.views[w.id] != w {
			continue
		}
		if !w.events.Has(driver.EventPress) && !w.events.Has(driver.EventPressDown) {
			continue
		}
		p := objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), at, w.native)
		e := driver.Event{Point: driver.Point{X: driver.Points(p.X), Y: driver.Points(p.Y)},
			Page: driver.Point{X: driver.Points(at.X), Y: driver.Points(at.Y)}, Count: 1}
		for _, k := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress} {
			e.Kind = k
			w.report(e)
		}
		return true
	}
	return false
}
