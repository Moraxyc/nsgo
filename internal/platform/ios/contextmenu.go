//go:build ios

package ios

import (
	"slices"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// contextMenuConfigState is what a UIContextMenuConfiguration shows, kept from UIKit asking for it until its menu ends.
type contextMenuConfigState struct {
	view       *view
	entries    []driver.MenuEntry
	start, end int // UTF-16 span range in view.plain when kind == KindText and end > start
}

// shownContextMenu is the UIMenu that shows, a view's context menu or a menu button's.
type shownContextMenu struct {
	interaction objc.ID
	config      objc.ID
	entries     []driver.MenuEntry
}

var (
	classContextMenuDelegate objc.Class
	contextMenuDelegate      objc.ID
	contextMenuConfigs       = map[objc.ID]contextMenuConfigState{}
)

// registerContextMenu registers the delegate of the views' context menus, and of their text interactions, which leave a press on a link with a menu to it.
func registerContextMenu() {
	if onTV() {
		return
	}
	var protocols []*objc.Protocol
	for _, name := range []string{"UIContextMenuInteractionDelegate", "UITextInteractionDelegate"} {
		if p := objc.GetProtocol(name); p != nil {
			protocols = append(protocols, p)
		}
	}
	classContextMenuDelegate = register("NsgoContextMenuDelegate", apple.Class("NSObject"), protocols, []objc.MethodDef{
		{Cmd: sel("contextMenuInteraction:configurationForMenuAtLocation:"), Fn: contextMenuForLocation},
		{Cmd: sel("contextMenuInteraction:previewForHighlightingMenuWithConfiguration:"), Fn: contextMenuHighlightPreview},
		{Cmd: sel("contextMenuInteraction:previewForDismissingMenuWithConfiguration:"), Fn: contextMenuHighlightPreview},
		{Cmd: sel("contextMenuInteraction:configuration:highlightPreviewForItemWithIdentifier:"), Fn: contextMenuItemPreview},
		{Cmd: sel("contextMenuInteraction:configuration:dismissalPreviewForItemWithIdentifier:"), Fn: contextMenuItemPreview},
		{Cmd: sel("contextMenuInteraction:willDisplayMenuForConfiguration:animator:"), Fn: contextMenuWillDisplay},
		{Cmd: sel("contextMenuInteraction:willEndForConfiguration:animator:"), Fn: contextMenuWillEnd},
		{Cmd: sel("interactionShouldBegin:atPoint:"), Fn: textInteractionShouldBegin},
	})
	contextMenuDelegate = objc.ID(classContextMenuDelegate).Send(selNew)
}

func contextMenuForLocation(_ objc.ID, _ objc.SEL, interaction objc.ID, location apple.CGPoint) objc.ID {
	v := views[interaction.Send(selView)]
	if v == nil || v.surface == nil || v.surface.closed || v.viewProps().Disabled {
		return 0
	}
	entries, u0, u1 := v.contextMenuAtPoint(location)
	if len(entries) == 0 {
		return 0
	}
	// A text input in v keeps its long press and its own edit menu.
	if onInput(v.native.Send(sel("hitTest:withEvent:"), location, objc.ID(0)), v.native) {
		return 0
	}
	copied := slices.Clone(entries)
	s := v.surface
	provider := objcblock.New(func(_ objc.Block, _ objc.ID) objc.ID {
		if s == nil || s.closed {
			return 0
		}
		return s.menuOf(copied)
	})
	cfg := objc.ID(apple.Class("UIContextMenuConfiguration")).Send(
		sel("configurationWithIdentifier:previewProvider:actionProvider:"),
		objc.ID(0), objc.ID(0), provider,
	)
	provider.Release()
	if cfg == 0 {
		return 0
	}
	keepMenuOrder(cfg)
	// UIKit says nothing of a configuration it asked for and never showed.
	for old, st := range contextMenuConfigs {
		if st.view == v && (s.shownContextMenu == nil || s.shownContextMenu.config != old) {
			delete(contextMenuConfigs, old)
		}
	}
	contextMenuConfigs[cfg] = contextMenuConfigState{view: v, entries: copied, start: u0, end: u1}
	return cfg
}

func contextMenuHighlightPreview(_ objc.ID, _ objc.SEL, _, config objc.ID) objc.ID {
	return contextMenuTargetedPreview(config)
}

func contextMenuItemPreview(_ objc.ID, _ objc.SEL, _, config, _ objc.ID) objc.ID {
	return contextMenuTargetedPreview(config)
}

// contextMenuTargetedPreview lifts a detached snapshot of the link's characters
// rather than the live text view so the surrounding text stays visible in place,
// or the view cut to its rounded corners; 0 has UIKit lift the whole view.
func contextMenuTargetedPreview(config objc.ID) objc.ID {
	st, ok := contextMenuConfigs[config]
	if !ok || st.view == nil || st.view.native == 0 || objc.Send[uintptr](st.view.native, sel("window")) == 0 {
		return 0
	}
	if st.end <= st.start {
		return st.view.roundedPreview()
	}
	rawRects := st.view.rangeRects(st.start, st.end)
	rects := make([]contextMenuPreviewRect, len(rawRects))
	for i, r := range rawRects {
		rects[i] = contextMenuPreviewRect{
			X: r.Origin.X,
			Y: r.Origin.Y,
			W: r.Size.Width,
			H: r.Size.Height,
		}
	}
	union, localRects, clipRects, cx, cy, ok := linkPreviewLayout(rects)
	if !ok {
		return 0
	}
	layer := st.view.layer
	if layer == 0 {
		layer = st.view.native.Send(selLayer)
	}
	if layer == 0 {
		return 0
	}
	pillColor := uiColor(st.view.linkPreviewBackgroundColor())
	path := objc.ID(apple.Class("UIBezierPath")).Send(sel("bezierPath"))
	for _, r := range localRects {
		sub := objc.ID(apple.Class("UIBezierPath")).Send(
			sel("bezierPathWithRoundedRect:cornerRadius:"),
			apple.Rect(r.X, r.Y, r.W, r.H), linkPreviewCornerRadiusFor(r),
		)
		path.Send(sel("appendPath:"), sub)
	}
	clipPath := objc.ID(apple.Class("UIBezierPath")).Send(sel("bezierPath"))
	for _, r := range clipRects {
		sub := objc.ID(apple.Class("UIBezierPath")).Send(
			sel("bezierPathWithRect:"),
			apple.Rect(r.X, r.Y, r.W, r.H),
		)
		clipPath.Send(sel("appendPath:"), sub)
	}
	format := objc.ID(apple.Class("UIGraphicsImageRendererFormat")).Send(sel("preferredFormat"))
	format.Send(sel("setOpaque:"), false)
	if tc := st.view.native.Send(sel("traitCollection")); tc != 0 {
		if scale := objc.Send[float64](tc, sel("displayScale")); scale > 0 {
			format.Send(sel("setScale:"), scale)
		}
	}
	renderer := objc.ID(apple.Class("UIGraphicsImageRenderer")).Send(selAlloc).
		Send(sel("initWithSize:format:"), apple.CGSize{Width: union.W, Height: union.H}, format)
	if renderer == 0 {
		return 0
	}
	draw := objcblock.New(func(_ objc.Block, ctx objc.ID) {
		cg := uintptr(ctx.Send(sel("CGContext")))
		if cg == 0 {
			return
		}
		pillColor.Send(sel("setFill"))
		path.Send(sel("fill"))
		// Clip strictly to the unpadded span rects so adjacent characters
		// (punctuation, CJK, or neighboring lines) never bleed into the pill's padding.
		clipPath.Send(sel("addClip"))
		apple.TranslateCTM(cg, -union.X, -union.Y)
		apple.WithoutAnimation(func() {
			layer.Send(sel("renderInContext:"), cg)
		})
	})
	img := renderer.Send(sel("imageWithActions:"), draw)
	draw.Release()
	renderer.Send(selRelease)
	if img == 0 {
		return 0
	}
	snap := objc.ID(apple.Class("UIImageView")).Send(selAlloc).Send(sel("initWithImage:"), img)
	if snap == 0 {
		return 0
	}
	clearColor := objc.ID(apple.Class("UIColor")).Send(sel("clearColor"))
	snap.Send(selSetFrame, apple.Rect(0, 0, union.W, union.H))
	snap.Send(sel("setBackgroundColor:"), clearColor)

	params := objc.ID(apple.Class("UIPreviewParameters")).Send(selNew)
	params.Send(sel("setVisiblePath:"), path)
	params.Send(sel("setBackgroundColor:"), clearColor)

	target := objc.ID(apple.Class("UIPreviewTarget")).Send(selAlloc).
		Send(sel("initWithContainer:center:"), st.view.native, apple.CGPoint{X: cx, Y: cy})
	if target == 0 {
		params.Send(selRelease)
		snap.Send(selRelease)
		return 0
	}
	preview := objc.ID(apple.Class("UITargetedPreview")).Send(selAlloc).
		Send(sel("initWithView:parameters:target:"), snap, params, target)
	target.Send(selRelease)
	params.Send(selRelease)
	snap.Send(selRelease)
	if preview == 0 {
		return 0
	}
	return preview.Send(sel("autorelease"))
}

// linkPreviewBackgroundColor resolves the opaque pill fill behind v's detached
// link snapshot by walking v and its ancestors, falling back to the window
// backdrop or UIKit's light/dark system background.
func (v *view) linkPreviewBackgroundColor() driver.Color {
	var bgs []driver.Color
	for cur := v; cur != nil; cur = cur.up {
		st := cur.animated.Apply(*cur.viewStyle())
		bg := st.Background
		if bg&0xff != 0 && st.Opacity < 1 {
			bg = bg.Faded(st.Opacity)
		}
		bgs = append(bgs, bg)
		if bg&0xff == 0xff {
			break
		}
	}
	var fallback driver.Color
	if v.surface != nil && v.surface.windowBackdrop.color&0xff == 0xff {
		fallback = v.surface.windowBackdrop.color
	} else if tc := v.native.Send(sel("traitCollection")); tc != 0 && objc.Send[int](tc, sel("userInterfaceStyle")) == 2 {
		fallback = driver.RGB(0x1C1C1E)
	} else {
		fallback = driver.RGB(0xFFFFFF)
	}
	return linkPreviewBackground(bgs, fallback)
}

// roundedPreview is v cut to its rounded corners, which UIKit would lift on a square of its background, or 0 when v has none.
func (v *view) roundedPreview() objc.ID {
	bounds := objc.Send[apple.CGRect](v.native, selBounds)
	radius := min(float64(v.viewStyle().CornerRadius), bounds.Size.Width/2, bounds.Size.Height/2)
	if radius <= 0 {
		return 0
	}
	params := objc.ID(apple.Class("UIPreviewParameters")).Send(selNew)
	params.Send(sel("setVisiblePath:"), objc.ID(apple.Class("UIBezierPath")).Send(sel("bezierPathWithRoundedRect:cornerRadius:"), bounds, radius))
	preview := objc.ID(apple.Class("UITargetedPreview")).Send(selAlloc).Send(sel("initWithView:parameters:"), v.native, params)
	params.Send(selRelease)
	if preview == 0 {
		return 0
	}
	return preview.Send(sel("autorelease"))
}

func contextMenuWillDisplay(_ objc.ID, _ objc.SEL, interaction, config, _ objc.ID) {
	st, ok := contextMenuConfigs[config]
	if !ok || st.view == nil || st.view.surface == nil {
		return
	}
	v := st.view
	// The menu takes the finger from the view it pressed, v or one in it.
	for _, p := range v.surface.views {
		if p != nil && p.pressing.Load() && objc.Send[bool](p.native, selIsDescendant, v.native) && p.pressing.Swap(false) {
			p.pressed(driver.EventPressUp)
			p.pressAt = nil
		}
	}
	if sl := v.surface.selecting; sl != nil {
		sl.hideMenu()
	}
	v.surface.shownContextMenu = &shownContextMenu{interaction: interaction, config: config, entries: st.entries}
}

func contextMenuWillEnd(_ objc.ID, _ objc.SEL, _, config, _ objc.ID) {
	if st, ok := contextMenuConfigs[config]; ok {
		delete(contextMenuConfigs, config)
		if st.view != nil && st.view.surface != nil && st.view.surface.shownContextMenu != nil && st.view.surface.shownContextMenu.config == config {
			st.view.surface.shownContextMenu = nil
		}
	}
}

func textInteractionShouldBegin(_ objc.ID, _ objc.SEL, interaction objc.ID, p apple.CGPoint) bool {
	if v := views[interaction.Send(selView)]; v != nil && v.hasContextMenuAtPoint(p) {
		return false
	}
	return true
}

func (v *view) setContextMenu(entries []driver.MenuEntry) {
	v.contextMenu = slices.Clone(entries)
	v.syncContextMenu()
}

func (v *view) hasSpanContextMenu() bool {
	for i := range v.spans {
		if sp := &v.spans[i]; !sp.Hidden && len(driver.SpanMenu(sp)) > 0 {
			return true
		}
	}
	return false
}

func (v *view) hasContextMenu() bool {
	return len(v.contextMenu) > 0 || v.hasSpanContextMenu()
}

func (v *view) contextMenuAtPoint(p apple.CGPoint) (entries []driver.MenuEntry, u0, u1 int) {
	if v.kind == driver.KindText && len(v.spans) > 0 {
		if idx := v.indexAt(p); idx >= 0 {
			for i := range v.spans {
				if sp := &v.spans[i]; !sp.Hidden && len(driver.SpanMenu(sp)) > 0 && idx >= sp.Start && idx < sp.End {
					s, e := sp.ContentRange(v.plain)
					s = min(max(s, 0), len(v.plain))
					e = min(max(e, s), len(v.plain))
					return driver.SpanMenu(sp), driver.UTF16Units(v.plain, s), driver.UTF16Units(v.plain, e)
				}
			}
		}
	}
	if len(v.contextMenu) > 0 {
		return v.contextMenu, 0, 0
	}
	return nil, 0, 0
}

func (v *view) hasContextMenuAtPoint(p apple.CGPoint) bool {
	entries, _, _ := v.contextMenuAtPoint(p)
	return len(entries) > 0
}

func (v *view) hasContextMenuAtTouch(touch objc.ID) bool {
	if v == nil || v.native == 0 || !v.hasContextMenu() {
		return false
	}
	return v.hasContextMenuAtPoint(objc.Send[apple.CGPoint](touch, selLocationInView, v.native))
}

// menuTakesClick reports whether a secondary click with touch on v opens UIKit's context menu, of v or a view around it.
func menuTakesClick(v *view, touch objc.ID) bool {
	for n := v.native; n != 0; n = n.Send(selSuperview) {
		if a := views[n]; a != nil && a.native == n && a.hasContextMenuAtTouch(touch) {
			return true
		}
	}
	return false
}

// syncContextMenu gives v's native view its UIContextMenuInteraction while v or a span of it has a menu.
func (v *view) syncContextMenu() {
	want := !onTV() && contextMenuDelegate != 0 && v.hasContextMenu()
	switch {
	case want && v.contextInteraction == 0:
		i := objc.ID(apple.Class("UIContextMenuInteraction")).Send(selAlloc).Send(sel("initWithDelegate:"), contextMenuDelegate)
		v.native.Send(sel("addInteraction:"), i)
		v.contextInteraction = i
	case !want && v.contextInteraction != 0:
		v.forgetContextMenu()
	}
}

func (v *view) forgetContextMenu() {
	i := v.contextInteraction
	if i == 0 {
		return
	}
	v.contextInteraction = 0
	if v.surface != nil && v.surface.shownContextMenu != nil && v.surface.shownContextMenu.interaction == i {
		v.surface.shownContextMenu = nil
	}
	for cfg, st := range contextMenuConfigs {
		if st.view == v {
			delete(contextMenuConfigs, cfg)
		}
	}
	i.Send(sel("dismissMenu"))
	if v.native != 0 {
		v.native.Send(sel("removeInteraction:"), i)
	}
	i.Send(selRelease)
}
