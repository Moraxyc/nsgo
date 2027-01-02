package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// coveredPage returns the nearest page around n that its stack does not show, as another page covers it or it is popped, or nil.
func (t *Tree) coveredPage(n *node) *node {
	if len(t.stacks) == 0 {
		return nil
	}
	for ; n != nil; n = n.parent {
		if n.screen == nil {
			continue
		}
		if s := n.nativeParent(); s != nil && s.isStack && t.topScreen(s) != n {
			return n
		}
	}
	return nil
}

// turnPageFocus has the keyboard focus follow a stack from page last to page top, once the commit is out. A page covered with the focus in it remembers what had it, which gets it back as the page shows again. The page pushed over it focuses its first enabled control as an opening modal does (focusModal), on desktops alone, and only when the covered page had the focus, so a stack beside the list that turns its pages takes nothing from the list.
func (t *Tree) turnPageFocus(last, top *node, pushed bool) {
	opens := false
	if pushed {
		if f := t.effectiveFocus(); last.holds(f) {
			last.screen.focus = f
			opens = t.root.Env().idiom.GetUntracked() == IdiomDesktop
		}
	}
	if opens || top.screen.focus != nil {
		t.pagesTurned = append(t.pagesTurned, top)
	}
}

// settlePageFocus ends turnPageFocus with the commit's items known: a focus the app asked for in it, an AutoFocus field's included, stays.
func (t *Tree) settlePageFocus() {
	if len(t.pagesTurned) == 0 {
		return
	}
	asked := slices.ContainsFunc(t.items, func(it driver.MountItem) bool { return it.Kind == driver.ItemFocus })
	for _, page := range t.pagesTurned {
		if page.deleted {
			continue // gone in a later round of this commit, its screen with it
		}
		back := page.screen.focus
		page.screen.focus = nil
		if !asked {
			page.owner.Post(func() { t.focusPage(page, back) })
		}
	}
	clear(t.pagesTurned)
	t.pagesTurned = t.pagesTurned[:0]
}

// focusPage gives the focus back to back, or without one to page's first control, unless the page went or something shown has the focus by then.
func (t *Tree) focusPage(page, back *node) {
	if page.deleted || t.coveredPage(page) != nil {
		return
	}
	if f := t.effectiveFocus(); f != nil && t.coveredPage(f) == nil {
		return
	}
	if back == nil {
		t.focusFirst(page)
		return
	}
	// A field would raise a touch screen's keyboard.
	edits := back.input != nil || back.web != nil || back.native != nil
	if back.deleted || !takesAskedFocus(back) || !t.mayMoveFocus(back.owner) || edits && !t.root.Env().hardwareKeyboard.GetUntracked() {
		return
	}
	t.focusNoReveal = back
	t.command(driver.ItemFocus, back)
}
