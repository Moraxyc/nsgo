package base

import "github.com/nsgo-dev/nsgo/core"

// MenuButton is a button whose press opens the system's menu of Items below it, the system drawing, placing and animating it: UIMenu on iOS, from a button over the content that takes its taps (core.IOSViewProps.Menu), listed top to bottom in the items' order even when it opens upward; the same menu on tvOS 17.4 and later, from the select button of the remote; the popup menu on Android, ArkUI's on HarmonyOS, without the items' icons, the context menu on macOS, Windows and Linux, and one NSGo draws over the page on the web (core.Scope.PopupMenuBelow), under the button from its leading edge, or on Linux centered on its left edge, as GTK does, or above it where only there is room. Other targets, such as watchOS, whose SwiftUI has no menu, tvOS before 17.4 and mini programs, show none, so a press there opens nothing and only runs OnClose: give them a ui.Menu. Its look is the style and children the app gives it; with a GlassEffect, iOS 26 and later morph its glass and children into the menu, unless a child reaches outside it.
type MenuButton struct {
	// Items are the menu's, in order: OnSelect runs once one is chosen. Read when the menu opens, and on iOS tracked, so the menu follows what they read.
	Items func() []core.MenuItem
	// OnClose runs once the menu closes, after the OnSelect of an item chosen.
	OnClose func()
	// Disabled stops presses and is reported to assistive technology.
	Disabled func() bool
	Ref      *core.Ref
	// Class is Tailwind CSS classes under Style, as core.View's.
	Class     string
	Style     core.Style
	StyleFunc func() core.Style
	Label     string
	LabelFunc func() string
	// Hint says what the menu is for, for assistive technology.
	Hint     string
	HintFunc func() string
	TestID   string
	Children []core.Node
	// OnFocusIn and OnFocusOut are its view's, as a core.View's.
	OnFocusIn, OnFocusOut func()
}

// Render implements core.Node.
func (m MenuButton) Render(cx *core.Scope) core.Node {
	ref := m.Ref
	if ref == nil {
		ref = &core.Ref{}
	}
	items := func() []core.MenuItem {
		if m.Items == nil || m.Disabled != nil && m.Disabled() {
			return nil
		}
		return m.Items()
	}
	open := func(core.PressEvent) {
		list := core.Untracked(cx, items)
		box, ok := ref.Bounds()
		if len(list) == 0 || !ok {
			return
		}
		cx.PopupMenuBelow(list, box, m.OnClose)
	}
	return Button{
		Ref: ref, Class: m.Class, Style: m.Style, StyleFunc: m.StyleFunc,
		OnPress: open, Disabled: m.Disabled,
		Label: m.Label, LabelFunc: m.LabelFunc, Hint: m.Hint, HintFunc: m.HintFunc, TestID: m.TestID, OnFocusIn: m.OnFocusIn, OnFocusOut: m.OnFocusOut,
		Children: m.Children, iosMenu: items, iosMenuClose: m.OnClose,
	}.Render(cx)
}
