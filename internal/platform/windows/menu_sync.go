package windows

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/menutext"
)

// The MENUITEMINFOW fType and fState flags a menu item's state sets. The flags every item of a menu shares, such as MFT_RIGHTORDER, come from window.menuTypeFlags.
const (
	mfString     = 0x0000
	mfRadioCheck = 0x0200
	mfSeparator  = 0x0800
	// mfRightOrder lays a menu out right to left: its items' text, and the bar's and its submenus' order.
	mfRightOrder = 0x2000

	mfsGrayed  = 0x0003
	mfsChecked = 0x0008
)

// menuRef is a menu item's ID and role.
type menuRef struct {
	id        uint32
	role      driver.MenuRole
	notInText bool
}

type winMenuKind uint8

const (
	winMenuCommand winMenuKind = iota
	winMenuSubmenu
	winMenuSeparator
)

// winMenuItem is one item of a Win32 HMENU, kept beside the menu bar so that setting the menu again updates the items that changed with SetMenuItemInfoW, InsertMenuItemW and DeleteMenu instead of rebuilding the bar.
type winMenuItem struct {
	kind        winMenuKind
	label       string
	fType       uint32
	fState      uint32
	appDisabled bool
	role        driver.MenuRole
	hasFallback bool
	commandID   uint32
	children    []winMenuItem
	handle      uintptr // the HMENU of a submenu, kept across updates
	icon        driver.MenuIcon
	// iconKey identifies the icon's pixels: the icon, its size and, for a template icon, the appearance it is tinted for.
	iconKey string
	bitmap  uintptr // the HBITMAP attached to the item, owned by it
}

// winMenuIconLook is what a menu icon's pixels depend on besides the icon itself.
type winMenuIconLook struct {
	size int
	dark bool
}

func (l winMenuIconLook) key(icon driver.MenuIcon) string {
	if icon.Empty() {
		return ""
	}
	return fmt.Sprintf("%s|%d|%v", icon.Key(), l.size, l.dark && icon.IsTemplate())
}

// winMenuDiff records which MENUITEMINFOW fields differ between two items of the same kind.
type winMenuDiff struct {
	fTypeChanged  bool
	fStateChanged bool
	idChanged     bool
	labelChanged  bool
	iconChanged   bool
}

func (d winMenuDiff) any() bool {
	return d.fTypeChanged || d.fStateChanged || d.idChanged || d.labelChanged || d.iconChanged
}

func diffWinMenuItem(old, next *winMenuItem) winMenuDiff {
	if next.kind == winMenuSeparator {
		return winMenuDiff{}
	}
	return winMenuDiff{
		fTypeChanged:  old.fType != next.fType,
		fStateChanged: old.fState != next.fState,
		idChanged:     next.kind == winMenuCommand && old.commandID != next.commandID,
		labelChanged:  old.label != next.label,
		iconChanged:   old.iconKey != next.iconKey,
	}
}

// winMenuOps applies HMENU and HBITMAP changes, so that menu diffing can be tested without Windows.
type winMenuOps interface {
	createPopup() uintptr
	// insertItem inserts it at pos with its type, state, label, command or submenu, and bitmap.
	insertItem(menu uintptr, pos uint32, it *winMenuItem)
	// updateItem sets the fields diff names of the item at pos to next's.
	updateItem(menu uintptr, pos uint32, next *winMenuItem, diff winMenuDiff)
	// deleteItem deletes the item at pos, destroying its submenu.
	deleteItem(menu uintptr, pos uint32)
	iconBitmap(icon driver.MenuIcon) uintptr
	freeBitmap(bitmap uintptr)
}

// buildWinMenuTree returns the items of entries as appendMenuTo always laid them out: each command's menuRef is appended to refs and numbered by its index there plus one; the roles Windows leaves out, menu holders with no items and submenus left with no items are left out; and a separator goes between items only. typeFlags are the MFT_* flags every item shares (window.menuTypeFlags).
func buildWinMenuTree(entries []driver.MenuEntry, language string, typeFlags uint32, speak bool, look winMenuIconLook, refs *[]menuRef) []winMenuItem {
	return buildWinMenuTreeValidated(entries, language, typeFlags, speak, look, refs, nil)
}

func buildWinMenuTreeValidated(entries []driver.MenuEntry, language string, typeFlags uint32, speak bool, look winMenuIconLook, refs *[]menuRef, validate func(role driver.MenuRole, hasFallback bool) bool) []winMenuItem {
	var out []winMenuItem
	separate := false
	for i := range entries {
		e := &entries[i]
		switch {
		case e.Separator:
			separate = len(out) > 0
			continue
		case driver.MenuRoleUnsupported(e.Role, driver.OSWindows, speak), e.Role.HoldsMenu() && len(e.Items) == 0:
			continue
		}
		it := winMenuItem{
			label:       strings.ReplaceAll(menutext.Label(language, e, ""), "&", "&&"),
			fType:       typeFlags,
			appDisabled: e.Disabled,
			role:        e.Role,
			hasFallback: e.ID != 0,
			icon:        e.Icon,
			iconKey:     look.key(e.Icon),
		}
		disabled := e.Disabled
		if !disabled && len(e.Items) == 0 && validate != nil && menutext.IsEditingRole(e.Role) {
			disabled = !validate(e.Role, e.ID != 0)
		}
		if disabled {
			it.fState |= mfsGrayed
		}
		if len(e.Items) > 0 {
			it.kind = winMenuSubmenu
			it.children = buildWinMenuTreeValidated(e.Items, language, typeFlags, speak, look, refs, validate)
			if len(it.children) == 0 {
				continue
			}
		} else {
			it.kind = winMenuCommand
			if k := driver.MenuShortcutKey(*e, false); k != "" {
				it.label += "\t" + shortcutLabel(k)
			}
			if e.Checked {
				it.fState |= mfsChecked
			}
			if e.Radio {
				it.fType |= mfRadioCheck
			}
			*refs = append(*refs, menuRef{e.ID, e.Role, e.NotInText})
			it.commandID = uint32(len(*refs))
		}
		if separate {
			out = append(out, winMenuItem{kind: winMenuSeparator, fType: mfSeparator})
			separate = false
		}
		out = append(out, it)
	}
	return out
}

// validateWinMenuSubtree finds target (either root itself or a submenu handle
// inside items) and refreshes the enabled/grayed state of its editing-role
// command items in place, keeping items' fState synchronized with the HMENU.
func validateWinMenuSubtree(ops winMenuOps, root uintptr, items []winMenuItem, target uintptr, validate func(role driver.MenuRole, hasFallback bool) bool) (matched, changed bool) {
	if root == 0 || target == 0 || validate == nil {
		return false, false
	}
	if root == target {
		return true, validateWinMenuSlice(ops, target, items, validate)
	}
	for i := range items {
		if items[i].kind != winMenuSubmenu {
			continue
		}
		if m, c := validateWinMenuSubtree(ops, items[i].handle, items[i].children, target, validate); m {
			return true, c
		}
	}
	return false, false
}

// validateWinMenuAll refreshes every editing-role item across root and all of
// its submenus in place.
func validateWinMenuAll(ops winMenuOps, root uintptr, items []winMenuItem, validate func(role driver.MenuRole, hasFallback bool) bool) bool {
	if root == 0 || validate == nil {
		return false
	}
	topChanged := validateWinMenuSlice(ops, root, items, validate)
	for i := range items {
		if items[i].kind == winMenuSubmenu && items[i].handle != 0 {
			validateWinMenuAll(ops, items[i].handle, items[i].children, validate)
		}
	}
	return topChanged
}

func validateWinMenuSlice(ops winMenuOps, menu uintptr, items []winMenuItem, validate func(role driver.MenuRole, hasFallback bool) bool) bool {
	changed := false
	for i := range items {
		it := &items[i]
		if it.kind != winMenuCommand || it.appDisabled || !menutext.IsEditingRole(it.role) {
			continue
		}
		nextState := it.fState &^ mfsGrayed
		if !validate(it.role, it.hasFallback) {
			nextState |= mfsGrayed
		}
		if nextState != it.fState {
			it.fState = nextState
			ops.updateItem(menu, uint32(i), it, winMenuDiff{fStateChanged: true})
			changed = true
		}
	}
	return changed
}

func winMenuCommandDisabled(items []winMenuItem, commandID uint32) bool {
	for i := range items {
		it := &items[i]
		switch it.kind {
		case winMenuCommand:
			if it.commandID == commandID {
				return it.fState&mfsGrayed != 0
			}
		case winMenuSubmenu:
			if winMenuCommandDisabled(it.children, commandID) {
				return true
			}
		}
	}
	return false
}

// syncWinMenu updates menu in place from old to next, keeping the items and submenu handles of the same kind and setting only the fields that changed. It reports whether an item of menu itself changed, other than in its id, which for the menu bar says DrawMenuBar is needed.
func syncWinMenu(ops winMenuOps, menu uintptr, old, next []winMenuItem) bool {
	changed := false
	common := min(len(old), len(next))
	pos := uint32(0)
	for i := range common {
		o, n := &old[i], &next[i]
		if o.kind != n.kind {
			ops.deleteItem(menu, pos)
			releaseWinMenuItem(ops, o)
			changed = true
			if insertWinMenuItem(ops, menu, pos, n) {
				pos++
			}
			continue
		}
		d := diffWinMenuItem(o, n)
		n.bitmap = o.bitmap
		if d.iconChanged {
			n.bitmap = 0
			if !n.icon.Empty() {
				n.bitmap = ops.iconBitmap(n.icon)
			}
		}
		if d.any() {
			ops.updateItem(menu, pos, n, d)
			changed = changed || d != winMenuDiff{idChanged: true} // an id shows nowhere
		}
		if d.iconChanged && o.bitmap != 0 {
			ops.freeBitmap(o.bitmap)
		}
		if n.kind == winMenuSubmenu {
			n.handle = o.handle
			syncWinMenu(ops, n.handle, o.children, n.children)
		}
		pos++
	}
	for i := len(old) - 1; i >= len(next); i-- {
		ops.deleteItem(menu, pos+uint32(i-len(next)))
		releaseWinMenuItem(ops, &old[i])
		changed = true
	}
	for i := len(old); i < len(next); i++ {
		if insertWinMenuItem(ops, menu, pos, &next[i]) {
			pos++
			changed = true
		}
	}
	return changed
}

func insertWinMenuItem(ops winMenuOps, menu uintptr, pos uint32, it *winMenuItem) bool {
	if it.kind == winMenuSubmenu {
		sub := ops.createPopup()
		if sub == 0 {
			return false
		}
		it.handle = sub
		syncWinMenu(ops, sub, nil, it.children)
	}
	if it.kind != winMenuSeparator && !it.icon.Empty() {
		it.bitmap = ops.iconBitmap(it.icon)
	}
	ops.insertItem(menu, pos, it)
	return true
}

// releaseWinMenuTree frees the bitmaps items and their submenus own. Destroying or deleting the menus is the caller's.
func releaseWinMenuTree(ops winMenuOps, items []winMenuItem) {
	for i := range items {
		releaseWinMenuItem(ops, &items[i])
	}
}

func releaseWinMenuItem(ops winMenuOps, it *winMenuItem) {
	if it.bitmap != 0 {
		ops.freeBitmap(it.bitmap)
		it.bitmap = 0
	}
	releaseWinMenuTree(ops, it.children)
}

// trayMenuShape encodes the structural shape of items as buildWinMenuTree laid
// them out: command items (0) and submenu start/end markers (1/2) in order,
// ignoring separators because open tray menu updates address items by command ID.
func trayMenuShape(items []winMenuItem) []uint8 {
	var out []uint8
	var walk func([]winMenuItem)
	walk = func(list []winMenuItem) {
		for i := range list {
			switch list[i].kind {
			case winMenuSeparator:
			case winMenuCommand:
				out = append(out, 0)
			case winMenuSubmenu:
				out = append(out, 1)
				walk(list[i].children)
				out = append(out, 2)
			}
		}
	}
	walk(items)
	return out
}

// trayMenuCommands appends every command item in items in the exact order
// buildWinMenuTree assigned command IDs (1..N).
func trayMenuCommands(items []winMenuItem, out *[]*winMenuItem) {
	for i := range items {
		switch items[i].kind {
		case winMenuCommand:
			*out = append(*out, &items[i])
		case winMenuSubmenu:
			trayMenuCommands(items[i].children, out)
		}
	}
}

// shortcutLabel shows a normalized shortcut as Windows' menus do, such as "Ctrl+Shift+N".
func shortcutLabel(key string) string {
	mods, name := driver.SplitKeyStroke(key)
	var label strings.Builder
	for _, m := range mods {
		label.WriteString(shortcutPartLabel(m))
		label.WriteByte('+')
	}
	label.WriteString(shortcutPartLabel(name))
	return label.String()
}

func shortcutPartLabel(part string) string {
	switch part {
	case "mod", "ctrl":
		return "Ctrl"
	case "alt":
		return "Alt"
	case "shift":
		return "Shift"
	case "meta":
		return "Win"
	case "pageup":
		return "PgUp"
	case "pagedown":
		return "PgDn"
	case "delete":
		return "Del"
	case "escape":
		return "Esc"
	case "printscreen":
		return "PrtSc"
	case "":
		return ""
	default:
		return strings.ToUpper(part[:1]) + part[1:]
	}
}

// firstShow tracks a newly opened window waiting for its first mount batch before it shows, as macOS's surface.showFirst does.
type firstShow struct {
	pending bool
	// held defers the show while the window is still being placed (hold), and due records that the first batch arrived meanwhile, so release shows it then.
	held, due bool
	// showing is set while presentFirst shows it.
	showing bool
}

func (f *firstShow) arm(hidden bool) { f.pending, f.due = !hidden, false }

func (f *firstShow) cancel() { f.pending, f.due = false, false }

// command cancels the pending show when the app shows, hides, closes or destroys the window itself first.
func (f *firstShow) command(action driver.WindowAction) {
	switch action {
	case driver.WindowShow, driver.WindowOrderFront, driver.WindowHide,
		driver.WindowClose, driver.WindowDestroy:
		f.pending, f.due = false, false
	}
}

// consume reports whether this batch should show the window, once. While held, the batch is remembered for release instead.
func (f *firstShow) consume(closed bool) bool {
	if !f.pending {
		return false
	}
	if f.held {
		f.due = true
		return false
	}
	f.pending = false
	return !closed
}

// hold defers showing the window while it is placed: a resize there applies the engine's batches at once (resize), which may include the first one.
func (f *firstShow) hold() { f.held = true }

// release ends hold and reports whether the window should show now, its first batch having been applied while held.
func (f *firstShow) release(closed bool) bool {
	f.held = false
	if !f.due {
		return false
	}
	f.due = false
	return f.consume(closed)
}
