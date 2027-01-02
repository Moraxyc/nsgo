package tui

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type cell struct {
	text                            string
	fg, bg                          driver.Color
	underlineColor                  driver.Color
	underlineStyle                  driver.TextDecorationStyle
	bold, italic, underline, strike bool
	// reverse and dim are the terminal's own marks: a focused or chosen
	// row, and lines and disabled items.
	reverse, dim bool
	width        int // zero is the continuation of a wide character
}

type grid struct {
	width, height    int
	cells            []cell
	cursorX, cursorY int
}

func newGrid(width, height int) *grid {
	g := &grid{width: max(width, 1), height: max(height, 1), cursorX: -1, cursorY: -1}
	g.cells = make([]cell, g.width*g.height)
	for i := range g.cells {
		g.cells[i] = cell{text: " ", width: 1}
	}
	return g
}

func (g *grid) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= g.width || y >= g.height {
		return nil
	}
	return &g.cells[y*g.width+x]
}

func (g *grid) put(x, y int, text string, width int, style driver.TextStyle) {
	if width < 1 || x < 0 || x+width > g.width || y < 0 || y >= g.height {
		return
	}
	// Erase complete old glyphs before replacing any of their cells.
	for cx := x; cx < x+width; cx++ {
		old := g.at(cx, y)
		left := cx
		for old.width == 0 && left > 0 {
			left--
			old = g.at(left, y)
		}
		oldWidth := max(old.width, 1)
		for k := left; k < left+oldWidth; k++ {
			if c := g.at(k, y); c != nil {
				c.text = " "
				c.width = 1
			}
		}
	}
	c := g.at(x, y)
	c.text, c.width, c.fg = text, width, style.Color
	c.reverse, c.dim = false, false
	c.bold, c.italic = style.Font.Weight >= driver.FontWeightSemibold, style.Font.Italic
	c.underline = style.Decoration&driver.TextDecorationUnderline != 0
	if c.underline {
		c.underlineStyle = style.DecorationStyle
		c.underlineColor = style.DecorationColor
	} else {
		c.underlineStyle = 0
		c.underlineColor = 0
	}
	c.strike = style.Decoration&driver.TextDecorationLineThrough != 0
	for k := 1; k < width; k++ {
		c := g.at(x+k, y)
		c.text = ""
		c.width = 0
	}
}

type view struct {
	id       driver.NodeID
	kind     driver.ViewKind
	parent   *view
	children []*view
	frame    driver.Bounds
	// style, props, input and scroll are the batch's, shared rather than
	// copied; nil stands for the zero value (viewStyle and the others), and
	// ownProps copies them before a change in place.
	style              *driver.ViewStyle
	props              *driver.ViewProps
	events             driver.EventMask
	text               *driver.TextContent
	input              *driver.InputConfig
	value              string
	inputShift         driver.Points
	selection          driver.TextRange
	edits, scrollCount uint32
	offset             driver.Point
	content            driver.Size
	scroll             *driver.ScrollConfig
	overflow           driver.Bounds
	transformed        bool
	sticky             []driver.StickyCell
	presented          bool
	// An image view's source, its pixels once decoded and its load; a
	// canvas's drawing and its dots once played; a native view's component.
	image    *driver.ImageConfig
	pixels   *pixels
	loading  context.CancelFunc
	imageGen int
	drawing  *driver.Drawing
	dots     *dots
	native   *component
}

var (
	zeroInputConfig  driver.InputConfig
	zeroScrollConfig driver.ScrollConfig
)

// viewStyle, viewProps, inputConfig and scrollConfig are v's style, props
// and an input's and a scroll view's configurations, read-only.
func (v *view) viewStyle() *driver.ViewStyle {
	if v.style == nil {
		return &driver.ZeroViewStyle
	}
	return v.style
}

func (v *view) viewProps() *driver.ViewProps {
	if v.props == nil {
		return &driver.ZeroViewProps
	}
	return v.props
}

func (v *view) inputConfig() *driver.InputConfig {
	if v.input == nil {
		return &zeroInputConfig
	}
	return v.input
}

func (v *view) scrollConfig() *driver.ScrollConfig {
	if v.scroll == nil {
		return &zeroScrollConfig
	}
	return v.scroll
}

// ownProps gives v props of their own to change in place.
func (v *view) ownProps() *driver.ViewProps {
	p := *v.viewProps()
	v.props = &p
	return v.props
}

type tree struct {
	views map[driver.NodeID]*view
	// focusStart is the view Tab goes on after while nothing has the focus, once the view that had it is gone, and focusStartIn the view that place is in (driver.ItemFocusStart).
	focusStart, focusStartIn driver.NodeID
	// treeOrders are the children's ids in the tree's order of the views whose children stack in another (driver.ItemTreeOrder), kept off view, which most never need.
	treeOrders              map[*view][]driver.NodeID
	root                    driver.NodeID
	focus, pressed, hovered *view
	nativeFocus             *view
	keys                    []driver.KeyBinding
	keyMatcher              driver.KeyMatcher
	typing                  driver.NodeID // the field that takes typed text while nothing has the focus (driver.MountItem.Field)
	// caret is the bottom of the focused field's caret as last rendered.
	caret driver.Point
	// aux follows the right and middle buttons' presses toward an aux click.
	aux            driver.AuxClicks
	streak         driver.PressStreak
	heldKeys       bool
	send           func(driver.Event)
	dispatchWheel  func(driver.Event) bool
	quit           func()
	title          func(string)
	components     driver.NativeComponents
	clipboard      driver.MemoryClipboard
	system         systemClipboard
	clipboardWaits []func()
	clipboardRound int
	covers         []cover
	alerts         []*alert
	menu           *popup
	// width and height are the screen's in cells, as it last drew;
	// locale the app's language, for a bare alert's dismissal.
	width, height int
	locale        string
	// post runs a function on the tree's goroutine, for loads that end
	// off it; nil leaves images unloaded.
	post func(func())
	// animator plays the app's native animations, which step draws.
	animator *driver.Animator
}

func newTree(send func(driver.Event)) *tree {
	t := &tree{views: map[driver.NodeID]*view{}, send: send, width: 80, height: 24, locale: "en"}
	t.animator = driver.NewAnimator(t.emit)
	return t
}
func (t *tree) emit(e driver.Event) {
	if t.send != nil {
		t.send(e)
	}
}

func detach(v *view) {
	if v.parent != nil {
		v.parent.children = slices.DeleteFunc(v.parent.children, func(c *view) bool { return c == v })
		v.parent = nil
	}
}

func (t *tree) apply(b *driver.MountBatch) {
	t.root = b.Root
	var detached driver.DetachBatch[view]
	var deletedModals map[*view]struct{}
	var presented []*view
	var dismissed []cover
	compact := func(p *view) {
		p.children = slices.DeleteFunc(p.children, func(c *view) bool { return c.parent != p })
	}
	flushCovers := func() {
		if len(deletedModals) == 0 {
			return
		}
		kept := t.covers[:0]
		for _, c := range t.covers {
			if _, gone := deletedModals[c.modal]; gone {
				dismissed = append(dismissed, c)
				continue
			}
			kept = append(kept, c)
		}
		clear(t.covers[len(kept):])
		t.covers = kept
		clear(deletedModals)
	}
	for _, it := range b.Items {
		if it.Kind != driver.ItemRemove && it.Kind != driver.ItemDelete {
			detached.Flush(compact)
			flushCovers()
		}
		v := t.views[it.ID]
		switch it.Kind {
		case driver.ItemCreate:
			t.views[it.ID] = &view{id: it.ID, kind: it.View, style: &driver.DefaultViewStyle}
		case driver.ItemFocusStart:
			t.focusStart, t.focusStartIn = it.ID, it.Parent
		case driver.ItemKeymap:
			t.keys = slices.Clone(it.Keys())
			t.keyMatcher.SetKeymap(t.keys)
			t.heldKeys, t.typing = it.HeldKeys, it.Field
		case driver.ItemTitle:
			if t.title != nil {
				t.title(safeText(it.Value))
			}
		case driver.ItemQuit:
			if t.quit != nil {
				t.quit()
			}
		case driver.ItemWindow:
			if w := it.Window(); w != nil && w.Action == driver.WindowDestroy && t.quit != nil {
				t.quit()
			}
		case driver.ItemAlert:
			if it.Alert() != nil {
				a := newAlert(*it.Alert(), t.locale)
				a.streak = t.streak.Open(time.Now(), 0)
				t.alerts = append(t.alerts, a)
			}
		case driver.ItemCapture:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoCapture})
		case driver.ItemWebCommand:
			if ev, ok := driver.NoWebAnswer(&it); ok {
				t.emit(ev)
			}
		case driver.ItemPickFiles:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count})
		case driver.ItemPickMedia:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count})
		case driver.ItemPickDirectories:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPicker})
		case driver.ItemPickImages:
			t.emit(driver.Event{Kind: driver.EventPick, Count: it.Count})
		case driver.ItemSaveFile:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoSaveDialog})
		case driver.ItemShare:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoShareSheet})
		case driver.ItemOpenFile:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileOpener})
		case driver.ItemRevealFile:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoFileRevealer})
		case driver.ItemTrashFile:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoTrash})
		case driver.ItemInstallPackage:
			t.emit(driver.NoPackageInstaller(it.Count))
		case driver.ItemOpenDirectory, driver.ItemReleaseDirectory:
			t.emit(driver.Event{Kind: driver.EventFiles, Count: it.Count, Text: driver.NoDirectoryPersistence})
		case driver.ItemDiskSpace:
			t.emit(driver.DiskSpaceEvent(it.Count, driver.DiskSpace{}, driver.ErrDiskSpaceUnavailable))
		case driver.ItemPermission:
			if p := it.Permission(); p != nil {
				driver.AnswerPermission(it.Count, *p, func(string) int { return driver.PermissionUnavailable }, t.emit)
			}
		case driver.ItemSensor:
			if s := it.Sensor(); s != nil && s.Command != driver.SensorStop {
				t.emit(driver.NoSensor(&it))
			}
		case driver.ItemAuthSession:
			if ev, ok := driver.NoAuthSession(&it); ok {
				t.emit(ev)
			}
		case driver.ItemWebCookies:
			t.emit(driver.NoWebCookies(&it))
		case driver.ItemPopupMenu:
			t.openPopup(it.Count, it.Menu(), it.Point)
		case driver.ItemTrayMenu:
			if tm := it.TrayMenu(); tm != nil && tm.Update {
				continue
			}
			// A terminal has no tray to show it at.
			t.emit(driver.Event{Kind: driver.EventMenuClosed, Count: it.Count})
		case driver.ItemCheckForUpdates:
			if it.Count != 0 {
				t.emit(driver.Event{Kind: driver.EventUpdate, Count: it.Count,
					Data: &driver.Update{Err: "the terminal backend has no updater"}})
			}
		case driver.ItemOpenURL:
			t.emit(driver.Event{Kind: driver.EventOpenURL, Count: it.Count})
		case driver.ItemImageInfo:
			t.emit(driver.Event{Kind: driver.EventImageInfo, Count: it.Count, Text: "images are not supported by the terminal backend"})
		case driver.ItemDismissKeyboard:
			t.setFocus(nil)
		case driver.ItemSetClipboard, driver.ItemClearClipboard, driver.ItemReadClipboard, driver.ItemSetClipboardImage:
			t.takeClipboard(&it)
		case driver.ItemNotificationPermission, driver.ItemShowNotification:
			t.emit(driver.NoNotification(&it))
		case driver.ItemBiometricAvailability, driver.ItemBiometricAuthenticate:
			t.emit(driver.NoBiometric(&it))
		case driver.ItemAnimation:
			t.animator.Apply(it.Animation())
		default:
			if v == nil {
				continue
			}
			switch it.Kind {
			case driver.ItemInsert:
				detach(v)
				v.parent = t.views[it.Parent]
				if v.parent != nil {
					at := len(v.parent.children)
					for i, c := range v.parent.children {
						if c.id == it.Before {
							at = i
							break
						}
					}
					v.parent.children = slices.Insert(v.parent.children, at, v)
				}
				if v.kind == driver.KindModal && !v.presented {
					v.presented = true
					t.covers = append(t.covers, cover{modal: v, focus: t.focus})
					presented = append(presented, v)
				}
			case driver.ItemTreeOrder:
				if order := it.TreeOrder(); len(order) > 0 {
					if t.treeOrders == nil {
						t.treeOrders = map[*view][]driver.NodeID{}
					}
					t.treeOrders[v] = order
				} else {
					delete(t.treeOrders, v)
				}
			case driver.ItemRemove:
				detached.Detach(&v.parent)
			case driver.ItemDelete:
				if t.focus == v {
					t.setFocus(nil)
				}
				if t.pressed == v {
					t.pressed = nil
				}
				if t.hovered == v {
					t.hovered = nil
				}
				if v.kind == driver.KindModal && len(t.covers) > 0 {
					if deletedModals == nil {
						deletedModals = map[*view]struct{}{}
					}
					deletedModals[v] = struct{}{}
				}
				detached.Detach(&v.parent)
				if v.text != nil && v.text.Layout != nil {
					v.text.Layout.Release()
				}
				t.stopImage(v)
				t.closeNative(v)
				v.drawing.Release()
				v.drawing = nil
				t.animator.Forget(v.id)
				delete(t.views, it.ID)
				delete(t.treeOrders, v)
			case driver.ItemFrame:
				if v.frame.Size != it.Frame.Size {
					v.dots = nil
				}
				v.frame = it.Frame
			case driver.ItemImage:
				var cfg *driver.ImageConfig
				if it.Image() != nil {
					c := *it.Image()
					cfg = &c
				}
				t.setImage(v, cfg)
			case driver.ItemCanvas:
				v.drawing.Release()
				v.drawing, v.dots = it.Drawing, nil
				v.drawing.Retain()
				var slots []driver.DrawSlot
				if v.drawing != nil {
					slots = v.drawing.Slots
				}
				t.animator.BindCanvas(v.id, slots)
			case driver.ItemNative:
				t.configureNative(v, it.Native())
			case driver.ItemNativeCommand:
				t.commandNative(v, it.Value, it.Payload)
			case driver.ItemViewStyle:
				if it.ViewStyle != nil {
					v.style = it.ViewStyle
				}
			case driver.ItemViewProps:
				if it.ViewProps != nil {
					v.props = it.ViewProps
				}
			case driver.ItemAccessibilityLabel:
				v.ownProps().Label = it.Value
			case driver.ItemEvents:
				v.events = it.Events
			case driver.ItemText:
				if v.text != nil && v.text.Layout != nil {
					v.text.Layout.Release()
				}
				if it.Text != nil {
					c := *it.Text
					v.text = &c
				} else {
					v.text = nil
				}
			case driver.ItemInput:
				if it.Input() != nil {
					v.input = it.Input()
				}
			case driver.ItemInputValue:
				if it.Count >= v.edits && it.Value != v.value {
					at := driver.CaretAfter(v.value, v.selection.End, it.Value)
					v.value = it.Value
					v.selection = driver.TextRange{Start: at, End: at}
				}
			case driver.ItemSelection:
				if it.Count > 0 && it.Count-1 < v.edits {
					break
				}
				v.selection = driver.TextRange{Start: min(max(it.Selection.Start, 0), driver.UTF16Len(v.value)), End: min(max(it.Selection.End, 0), driver.UTF16Len(v.value))}
			case driver.ItemFocus:
				t.setFocus(v)
			case driver.ItemBlur:
				if t.focus == v {
					t.setFocus(nil)
				}
			case driver.ItemScrollConfig:
				if it.Scroll() != nil {
					v.scroll = it.Scroll()
				}
			case driver.ItemScrollContent:
				v.content = it.Size
			case driver.ItemScrollTo:
				v.scrollCount++
				t.scrollTo(v, it.Point)
			case driver.ItemScrollBy:
				v.scrollCount++
				v.offset.X += it.Point.X
				v.offset.Y += it.Point.Y
				t.emit(driver.Event{Kind: driver.EventScroll, ID: v.id, Point: v.offset, Count: v.scrollCount, Value: 1})
			case driver.ItemStickyCells:
				v.sticky = slices.Clone(it.Sticky())
			case driver.ItemOverflow:
				v.overflow, v.transformed = it.Frame, it.Transformed
			}
		}
	}
	detached.Flush(compact)
	flushCovers()
	if t.focus != nil && !enabled(t.focus) {
		t.setFocus(nil)
	}
	for _, c := range dismissed {
		t.dismiss(c)
	}
	for _, m := range presented {
		if t.views[m.id] == m {
			t.present(m)
		}
	}
}

func (t *tree) close() {
	for _, v := range t.views {
		if v.text != nil && v.text.Layout != nil {
			v.text.Layout.Release()
		}
		t.stopImage(v)
		t.closeNative(v)
		v.drawing.Release()
	}
	t.focus = nil
	t.nativeFocus = nil
	clear(t.views)
}

func (t *tree) scrollTo(v *view, p driver.Point) {
	p = clampScroll(v, p)
	v.offset = p
	t.emit(driver.Event{Kind: driver.EventScroll, ID: v.id, Point: p, Count: v.scrollCount, Value: 1})
}

func visible(v *view) bool { return v != nil && !v.viewStyle().Hidden && v.viewStyle().Opacity > 0 }
func enabled(v *view) bool {
	for p := v; p != nil; p = p.parent {
		if !visible(p) || p.viewProps().Disabled {
			return false
		}
	}
	return v != nil && !(v.kind == driver.KindInput && v.inputConfig().Disabled)
}
func focusable(v *view) bool {
	return enabled(v) && !v.viewProps().NoFocus && (v.kind == driver.KindInput || v.viewProps().Focusable || v.events.Has(driver.EventPress) && !v.viewProps().LabelPress)
}

func (t *tree) setFocus(v *view) {
	t.setFocusDir(v, driver.NativeFocusProgrammatic)
}

func (t *tree) setFocusDir(v *view, dir driver.NativeFocusDirection) {
	if v == t.focus || v != nil && !enabled(v) {
		return
	}
	t.keyMatcher.Reset()
	old := t.focus
	t.focus = v
	if old != nil {
		t.blurNative(old)
		t.emit(driver.Event{Kind: driver.EventBlur, ID: old.id})
	}
	if v != nil {
		t.emit(driver.Event{Kind: driver.EventFocus, ID: v.id})
		t.focusNative(v, dir)
	}
}

func (t *tree) hit(p driver.Point, match func(*view) bool) *view {
	// Nothing behind the newest modal takes the pointer.
	if top := t.topModal(); top != nil {
		inner := match
		match = func(v *view) bool { return within(v, top) && inner(v) }
	}
	var visit func(*view, driver.Point) *view
	visit = func(v *view, p driver.Point) *view {
		if !visible(v) {
			return nil
		}
		st := t.styleOf(v)
		if st.Opacity < .03 {
			return nil
		}
		local, ok := driver.IntoView(v.frame, st.Matrix(v.frame.Size), p)
		if !ok {
			return nil
		}
		self, children := driver.ReachView(v.frame.Size, v.viewProps(), v.overflow, v.transformed, st.ClipPath(), local)
		if (st.Clip || v.kind == driver.KindScroll) && !(driver.Bounds{Size: v.frame.Size}).Contains(local) {
			children = false
		}
		if children {
			for _, child := range slices.Backward(v.children) {
				if got := visit(child, driver.Point{X: local.X + v.offset.X, Y: local.Y + v.offset.Y}); got != nil {
					return got
				}
			}
		}
		if self && match(v) {
			return v
		}
		return nil
	}
	return visit(t.views[t.root], p)
}

// clip is where a view clips its children: box, its padding box (driver.ViewStyle.ClipBox), in the view's coordinates, which matrix maps to the screen's.
type clip struct {
	matrix driver.Matrix3D
	box    driver.Bounds
}

func inside(clips []clip, p driver.Point) bool {
	for _, c := range clips {
		q, ok := c.matrix.Unproject(p)
		if !ok || !c.box.Contains(q) {
			return false
		}
	}
	return true
}

func (t *tree) render(width, height int) *grid {
	g := newGrid(width, height)
	t.width, t.height = g.width, g.height
	focus := t.focus
	var draw func(*view, driver.Matrix3D, []clip)
	draw = func(v *view, parent driver.Matrix3D, clips []clip) {
		if v == nil {
			return
		}
		st := t.styleOf(v)
		if !visible(v) || st.Hidden || st.Opacity < .03 {
			return
		}
		matrix := parent.Mul(driver.Translate3D(float64(v.frame.Origin.X), float64(v.frame.Origin.Y), 0)).Mul(st.Matrix(v.frame.Size))
		if cp := st.ClipPath(); cp != nil {
			// A clip path keeps the cells whose centers its inset
			// rectangle holds, of the view and all it draws; cells cannot
			// show its rounded corners.
			box, _ := cp.Rect(v.frame.Size)
			clips = append(slices.Clip(clips), clip{matrix, box})
		}
		for y := range g.height {
			for x := range g.width {
				p := driver.Point{X: (driver.Points(x) + 0.5) * cellWidth, Y: (driver.Points(y) + 0.5) * cellHeight}
				if !inside(clips, p) {
					continue
				}
				q, ok := matrix.Unproject(p)
				if !ok || !(driver.Bounds{Size: v.frame.Size}).Contains(q) {
					continue
				}
				if st.Background&255 != 0 {
					g.put(x, y, " ", 1, driver.TextStyle{})
					c := g.at(x, y)
					c.bg = st.Background.Over(c.bg)
					c.text = " "
					c.width = 1
				}
				if st.BorderWidth > 0 && st.BorderColor&255 != 0 {
					left, right, top, bottom := q.X < cellWidth, q.X >= v.frame.Size.Width-cellWidth, q.Y < cellHeight, q.Y >= v.frame.Size.Height-cellHeight
					b := ""
					switch {
					case top && left:
						b = "┌"
					case top && right:
						b = "┐"
					case bottom && left:
						b = "└"
					case bottom && right:
						b = "┘"
					case top || bottom:
						b = "─"
					case left || right:
						b = "│"
					}
					if b != "" {
						g.put(x, y, b, 1, driver.TextStyle{Color: st.BorderColor})
					}
				}
				if v.kind == driver.KindCanvas || v.kind == driver.KindImage {
					t.drawContent(g, v, x, y, q)
				}
			}
		}
		if v.kind == driver.KindCanvas && v.dots != nil {
			drawCanvasTexts(g, v, matrix, clips)
		}
		if v.kind == driver.KindNative && v.native != nil && v.native.renderer != nil {
			drawNative(g, v, matrix, clips)
		} else if hosted(v) {
			drawAlternative(g, v, matrix, clips)
		}
		if st.Clip || v.kind == driver.KindScroll {
			// Inside the border, as CSS clips overflow to the padding box.
			x, y, w, h, _ := st.ClipBox(v.frame.Size)
			box := driver.Bounds{Origin: driver.Point{X: driver.Points(x), Y: driver.Points(y)}, Size: driver.Size{Width: driver.Points(w), Height: driver.Points(h)}}
			clips = append(slices.Clip(clips), clip{matrix, box})
		}
		textMatrix := matrix
		var layout *textLayout
		if v.text != nil {
			layout, _ = v.text.Layout.(*textLayout)
			textMatrix = matrix.Mul(driver.Translate3D(float64(v.text.Content.Origin.X), float64(v.text.Content.Origin.Y), 0))
		}
		if v.kind == driver.KindInput {
			value := v.value
			style := v.inputConfig().Style
			if value == "" {
				value = v.inputConfig().Placeholder
				if v.inputConfig().PlaceholderColor != 0 {
					style.Color = v.inputConfig().PlaceholderColor
				}
			}
			layout = v.editLayout(value, style)
			v.inputShift = 0
			textMatrix = matrix.Mul(driver.Translate3D(float64(v.inputConfig().Content.Origin.X), float64(v.inputConfig().Content.Origin.Y), 0))
			clips = append(slices.Clip(clips), clip{textMatrix, driver.Bounds{Size: v.inputConfig().Content.Size}})
			if focus == v && !v.inputConfig().Multiline {
				if box, ok := layout.CaretRect(driver.Caret{Offset: v.selection.End}); ok {
					shift := max(0, box.Origin.X-v.inputConfig().Content.Size.Width+cellWidth)
					v.inputShift = shift
					textMatrix = textMatrix.Mul(driver.Translate3D(-float64(shift), 0, 0))
				}
			}
		}
		animColor, animated := t.textColor(v)
		if layout != nil {
			for _, glyph := range layout.glyphs {
				if animated && v.kind == driver.KindText {
					glyph.style.Color = animColor
				}
				if glyph.hidden {
					continue
				}
				x, y := textMatrix.Apply(float64(glyph.x), float64(glyph.y))
				cx, cy := int(math.Round(x/float64(cellWidth))), int(math.Round(y/float64(cellHeight)))
				p := driver.Point{X: (driver.Points(cx) + 0.5) * cellWidth, Y: (driver.Points(cy) + 0.5) * cellHeight}
				end := p
				end.X += driver.Points(glyph.width-1) * cellWidth
				if inside(clips, p) && inside(clips, end) {
					if v.kind == driver.KindInput {
						ul := glyph.unitLen
						if ul == 0 {
							ul = driver.UTF16Len(glyph.text)
						}
						if glyph.units < max(v.selection.Start, v.selection.End) && glyph.units+ul > min(v.selection.Start, v.selection.End) {
							for x := cx; x < cx+glyph.width; x++ {
								if c := g.at(x, cy); c != nil {
									c.bg = v.inputConfig().Highlight().Over(c.bg)
								}
							}
						}
					}
					if glyph.text == strings.Repeat(" ", glyph.width) {
						for k := range glyph.width {
							g.put(cx+k, cy, " ", 1, glyph.style)
						}
					} else {
						g.put(cx, cy, glyph.text, glyph.width, glyph.style)
					}
				}
			}
			if focus == v && v.kind == driver.KindInput {
				if box, ok := layout.CaretRect(driver.Caret{Offset: v.selection.End}); ok {
					x, y := textMatrix.Apply(float64(box.Origin.X), float64(box.Origin.Y))
					cx, cy := int(x/float64(cellWidth)), int(y/float64(cellHeight))
					t.caret = driver.Point{X: driver.Points(cx) * cellWidth, Y: driver.Points(cy+1) * cellHeight}
					if !v.inputConfig().HideCaret && cx >= 0 && cx < g.width && cy >= 0 && cy < g.height {
						g.cursorX, g.cursorY = cx, cy
					} else {
						g.cursorX, g.cursorY = -1, -1
					}
				}
			}
		}
		contentMatrix := matrix.Mul(driver.Translate3D(-float64(v.offset.X), -float64(v.offset.Y), 0))
		for _, child := range v.children {
			draw(child, contentMatrix, clips)
		}
	}
	draw(t.views[t.root], driver.Identity3D, nil)
	t.drawOverlays(g)
	if v := t.alertField(); v != nil {
		focus = t.typingIn()
		draw(v, driver.Identity3D, nil)
		t.alerts[0].markField(g)
	}
	return g
}

// treeChildren returns v's children in the tree's order, which Tab
// follows where a ZIndex stacks them in another.
func (t *tree) treeChildren(v *view) []*view {
	if len(t.treeOrders) == 0 {
		return v.children
	}
	return driver.InTreeOrder(v.children, t.treeOrders[v], func(c *view) driver.NodeID { return c.id })
}
