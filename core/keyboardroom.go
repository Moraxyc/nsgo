package core

// keyboardRoom returns how much the platform adds to the end of scroll view n's range for the software keyboard: on Android and iOS, what the keyboard, with the input's accessory bar, covers of the innermost vertical scroll view around the focused input. It follows this layout, so an app that lays the view out above the keyboard gets none.
func (t *Tree) keyboardRoom(n *node) Points {
	f := t.focus
	if f == nil || f.input == nil || f.deleted || n.scroll == nil || n.scroll.config.Horizontal {
		return 0
	}
	env := t.root.Env()
	over := env.keyboard.GetUntracked()
	if over <= 0 || !env.keyboardRoom {
		return 0
	}
	android := env.os.GetUntracked() == OSAndroid
	if android && n.scroll.config.Zooms() {
		return 0
	}
	p := f.nativeParent()
	for p != nil && (p.scroll == nil || p.scroll.config.Horizontal) {
		p = p.nativeParent()
	}
	if p != n {
		return 0
	}
	if android {
		// iOS counts the bar as part of the keyboard.
		if bar := t.accessoryNamed(f.input.accessory); bar != nil {
			over += bar.frame.Size.Height
		}
	}
	// The scroll view's end, from the surface's.
	end := n.frame.Size.Height
	for c := n; ; {
		p := c.nativeParent()
		if m := c.hoist; m != nil && m.modal != nil && m.reported.GetUntracked() != nil {
			// The platform sized the modal, a sheet at its host's bottom.
			end += p.frame.Size.Height - c.frame.Size.Height
		} else {
			end += c.frame.Origin.Y
		}
		if p == nil {
			break
		}
		if p.scroll != nil {
			end -= t.visibleScrollOffset(p).Y
		}
		c = p
	}
	return max(end-(t.size.Height-over), 0)
}
