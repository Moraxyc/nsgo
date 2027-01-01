package core

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// focusModal has modal n, which starts showing in this commit, take the keyboard focus to its first enabled control, as the web's <dialog> and the desktops' dialogs do. It waits for the commit to be out, after what the app posted while it rendered, such as base.Button's AutoFocus, and leaves alone a focus already in the modal or asked for there. Only desktops do it: a phone would raise its keyboard for a field, and a television's focus engine moves the focus itself.
func (t *Tree) focusModal(n *node) {
	h := n.hoist
	if h.focusing || h.modal.NoAutoFocus || t.remounting || t.root.Env().idiom.GetUntracked() != IdiomDesktop {
		return
	}
	h.focusing = true
	n.owner.Post(func() {
		h.focusing = false
		if !n.deleted && t.activeModalHost() == n {
			t.focusOpened(n)
		}
	})
}

// focusOpened gives n, which the app opened, the focus at its first control, unless it has the focus or the app asked for one in it, and reports whether it did.
func (t *Tree) focusOpened(n *node) bool {
	if n.holds(t.effectiveFocus()) || n.holds(t.focusAsked) && takesAskedFocus(t.focusAsked) {
		return false
	}
	return t.focusFirst(n)
}

// focusFirst focuses n's first enabled Tab stop as the app does, not the keyboard: it shows only after a key, scrolls nothing and shows no tooltip.
func (t *Tree) focusFirst(n *node) bool {
	stops := t.focusStopsFrom(n)
	if len(stops) == 0 {
		return false
	}
	t.focusNoReveal = stops[0].n
	t.command(driver.ItemFocus, stops[0].n)
	t.modalFocus = stops[0].n
	return true
}

// modalFocusBack is a view the app asked to focus in the commit that opened a modal over it.
type modalFocusBack struct{ modal, view *node }

// focusUnderModal reports whether a modal opening in this commit covers n, which the app asks to focus, such as the trigger of a menu that closes as its item opens a dialog. The platforms apply a batch's focus requests with the modal already there, so they would refuse n and remember for the modal's end only what had the focus before, the item that goes with its menu: n gets the focus as the modal closes instead.
func (t *Tree) focusUnderModal(n *node) bool {
	m := t.coveringModal(n)
	if m == nil || m.created {
		return false
	}
	t.modalBacks = slices.DeleteFunc(t.modalBacks, func(b modalFocusBack) bool { return b.modal == m })
	t.modalBacks = append(t.modalBacks, modalFocusBack{m, n})
	return true
}

// giveModalFocusBack focuses what modals gone by the end of this commit covered (focusUnderModal), unless something else has the focus once the commit is out.
func (t *Tree) giveModalFocusBack() {
	if len(t.modalBacks) == 0 {
		return
	}
	t.modalBacks = slices.DeleteFunc(t.modalBacks, func(b modalFocusBack) bool {
		if !b.modal.deleted && !b.modal.hoist.dismissed && !hiddenIn(b.modal) {
			return false
		}
		if b.view.deleted {
			return true
		}
		b.view.owner.Post(func() {
			if f := t.effectiveFocus(); b.view.deleted || f != nil && !b.modal.holds(f) || !takesAskedFocus(b.view) || !t.mayMoveFocus(b.view.owner) {
				return
			}
			if m := t.coveringModal(b.view); m != nil {
				// Another modal still covers it, and gives it back in turn.
				t.modalBacks = append(t.modalBacks, modalFocusBack{m, b.view})
				return
			}
			t.focusNoReveal = b.view
			t.command(driver.ItemFocus, b.view)
		})
		return true
	})
}

// coveringModal returns the modal that shows over n and keeps the focus from it, or nil.
func (t *Tree) coveringModal(n *node) *node {
	for host := t.view; ; {
		top := topModal(host)
		if top == nil {
			return nil
		}
		p := n
		for ; p != nil && p != top; p = p.nativeParent() {
			if aboveModal(p, top) {
				return nil
			}
		}
		if p == nil {
			return top
		}
		host = top
	}
}

// holds reports whether c is n or inside it, where the app put it.
func (n *node) holds(c *node) bool {
	for ; c != nil && !c.deleted; c = c.parent {
		if c == n {
			return true
		}
	}
	return false
}

// takesAskedFocus reports whether a focus the app asks for on n can land: nothing disables it and it is no view kept out of the Tab stops.
func takesAskedFocus(n *node) bool {
	return !disabledInModal(n) && !(n.input != nil && n.input.config.Disabled) && !n.sentProps().NoFocus
}

// disabledInModal reports whether n or a view around it is disabled, up to the modal it is in: a modal is a focus scope of its own, which a disabled view that opened it does not disable.
func disabledInModal(n *node) bool {
	for ; n != nil; n = n.parent {
		if n.labelProps().Disabled {
			return true
		}
		if n.kind == driver.KindModal {
			break
		}
	}
	return false
}
