//go:build linux && !android

package linux

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

var gVariantGetBoolean func(v uintptr) int32

func init() {
	if openLibs() == nil {
		purego.RegisterLibFunc(&gVariantGetBoolean, glibLib, "g_variant_get_boolean")
	}
}

// TestTrayMenuNumbersEveryEntry gives separators, submenus and plain labels IDs of their own, which a later menu never reuses.
func TestTrayMenuNumbersEveryEntry(t *testing.T) {
	var m dbusMenu
	m.set([]driver.MenuEntry{
		{Label: "Open", ID: 7},
		{Separator: true},
		{Label: "More", Items: []driver.MenuEntry{{Label: "Inner", ID: 8}, {Separator: true}}},
		{Separator: true},
		{Label: "About"},
	})
	if len(m.root) != 5 || len(m.items) != 7 {
		t.Fatalf("root %v, %d items", m.root, len(m.items))
	}
	seen := map[int32]bool{0: true}
	for id := range m.items {
		if seen[id] {
			t.Fatalf("ID %d twice", id)
		}
		seen[id] = true
	}
	entry, children, ok := m.node(m.root[2])
	if !ok || entry.Label != "More" || len(children) != 2 || entry.Items != nil {
		t.Fatalf("submenu %+v %v %v", entry, children, ok)
	}
	if inner, _, _ := m.node(children[0]); inner.ID != 8 {
		t.Errorf("inner entry %+v", inner)
	}
	if entry, children, ok := m.node(0); !ok || entry != nil || len(children) != 5 {
		t.Errorf("root %+v %v %v", entry, children, ok)
	}
	old, revision := m.root[0], m.revision
	m.set([]driver.MenuEntry{{Label: "Open", ID: 9}})
	if _, _, ok := m.node(old); ok || m.root[0] <= old || m.revision != revision+1 {
		t.Errorf("a new menu kept ID %d (root %v, revision %d)", old, m.root, m.revision)
	}
}

func TestMenuLabelEscapesUnderscores(t *testing.T) {
	if got := menuLabel("Save_as_new"); got != "Save__as__new" {
		t.Errorf("label %q", got)
	}
}

// oversizedTrayPNG is a PNG whose IHDR claims w by h but whose IDAT holds
// an empty zlib stream: a few dozen bytes that png.Decode can only refuse
// after allocating w*h*4 bytes for the claimed pixels.
func oversizedTrayPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var stream bytes.Buffer
	zw := zlib.NewWriter(&stream)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	chunk := func(name string, data []byte) []byte {
		var out bytes.Buffer
		var word [4]byte
		binary.BigEndian.PutUint32(word[:], uint32(len(data)))
		out.Write(word[:])
		out.WriteString(name)
		out.Write(data)
		crc := crc32.NewIEEE()
		crc.Write([]byte(name))
		crc.Write(data)
		binary.BigEndian.PutUint32(word[:], crc.Sum32())
		out.Write(word[:])
		return out.Bytes()
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(h))
	ihdr[8] = 8
	ihdr[9] = 6
	var out bytes.Buffer
	out.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	out.Write(chunk("IHDR", ihdr))
	out.Write(chunk("IDAT", stream.Bytes()))
	out.Write(chunk("IEND", nil))
	return out.Bytes()
}

// trayPNG is a w by h PNG of half-transparent red.
func trayPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 128})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestTrayIconIsStraightARGB keeps the icon's colors under partial alpha and its aspect as it scales down.
func TestTrayIconIsStraightARGB(t *testing.T) {
	pix, w, h := trayIcon(trayPNG(t, 128, 64))
	if w != 64 || h != 32 || len(pix) != w*h*4 {
		t.Fatalf("%dx%d, %d bytes", w, h, len(pix))
	}
	if got := pix[:4]; !bytes.Equal(got, []byte{128, 255, 0, 0}) {
		t.Errorf("first pixel ARGB %v, want [128 255 0 0]", got)
	}
	if pix, _, _ := trayIcon([]byte("not a png")); pix != nil {
		t.Error("an invalid PNG gave pixels")
	}
}

// TestTrayIconRefusesOversizedPNGWithoutDecoding keeps a header-only PNG
// claiming 11000x11000 (121M pixels, past imagedecode.MaxBitmapPixels) from
// allocating its claimed 462MiB bitmap before the decode fails.
func TestTrayIconRefusesOversizedPNGWithoutDecoding(t *testing.T) {
	data := oversizedTrayPNG(t, 11000, 11000)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	pix, _, _ := trayIcon(data)
	runtime.ReadMemStats(&after)
	if pix != nil {
		t.Fatal("an oversized PNG gave pixels")
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 32<<20 {
		t.Errorf("trayIcon allocated %d bytes decoding a header-only PNG; the size gate runs before png.Decode", alloc)
	}
}

// TestTrayServesItsItemAndMenuOverDBus registers two trays and reads them as a StatusNotifierItem host does.
func TestTrayServesItsItemAndMenuOverDBus(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	var inner, quits atomic.Int32
	icon := trayPNG(t, 128, 64)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.OnQuitRequest(func(q *core.QuitRequest) {
			quits.Add(1)
			q.Cancel()
		})
		cx.NewTray(core.TrayOptions{Icon: icon, Tooltip: "first", Menu: func() []core.MenuItem {
			return []core.MenuItem{
				{Label: "Count_1", OnSelect: func() {}},
				{Separator: true},
				{Label: "More", Items: []core.MenuItem{{Label: "Inner", OnSelect: func() { inner.Add(1) }}}},
				{Separator: true},
				{Label: "Quit", Role: core.MenuQuit},
			}
		}})
		cx.NewTray(core.TrayOptions{Tooltip: "second"})
	})
	w := startTestWindow(t, app, Options{Title: "nsgo-tray", ID: "dev.nsgo.traytest", Width: 120, Height: 80, Hidden: true})
	defer w.onLoop(t, w.close)
	var names []string
	for deadline := time.Now().Add(10 * time.Second); len(names) < 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("trays %v", names)
		}
		w.onLoop(t, func() {
			names = names[:0]
			for id := uint32(1); id <= 2; id++ {
				if tr := w.trays[id]; tr != nil {
					names = append(names, tr.name)
				}
			}
		})
	}
	trayBind()
	bus := sessionBus()
	str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
	get := func(name, path, iface, property string) uintptr {
		t.Helper()
		start := time.Now()
		reply := dbusCall(bus, name, path, "org.freedesktop.DBus.Properties", "Get", str(iface), str(property))
		if time.Since(start) > 500*time.Millisecond {
			t.Errorf("Get %s took %v", property, time.Since(start))
		}
		if reply == 0 {
			return 0
		}
		defer gVariantUnref(reply)
		child := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(child)
		return gVariantGetVariant(child)
	}
	stringOf := func(v uintptr) string {
		defer gVariantUnrefNonZero(v)
		if v == 0 {
			return "<none>"
		}
		return goString(gVariantGetString(v, 0))
	}
	if got := stringOf(get(names[0], trayItemPath, trayItemInterface, "IconName")); got != "" {
		t.Errorf("the first tray's IconName %q beside its pixmap", got)
	}
	if got := stringOf(get(names[1], trayItemPath, trayItemInterface, "IconName")); got != "dev.nsgo.traytest" {
		t.Errorf("the second tray's IconName %q", got)
	}
	if pixmap := get(names[0], trayItemPath, trayItemInterface, "IconPixmap"); pixmap == 0 || gVariantNChildren(pixmap) != 1 {
		t.Errorf("IconPixmap %v", pixmap)
	} else {
		item := gVariantGetChildValue(pixmap, 0)
		if w, h := variantInt32(item, 0), variantInt32(item, 1); w != 64 || h != 32 {
			t.Errorf("pixmap %dx%d", w, h)
		}
		gVariantUnref(item)
		gVariantUnref(pixmap)
	}
	tooltip := get(names[1], trayItemPath, trayItemInterface, "ToolTip")
	if got := variantString(tooltip, 2); got != "second" {
		t.Errorf("the second tray's tooltip %q", got)
	}
	gVariantUnrefNonZero(tooltip)
	// A property the interface lacks fails at once instead of going unanswered.
	if v := get(names[0], trayItemPath, trayItemInterface, "AttentionIconName"); v != 0 {
		gVariantUnref(v)
		t.Error("an undeclared property had a value")
	}

	call := func(method string, args ...uintptr) uintptr {
		t.Helper()
		reply := dbusCall(bus, names[0], trayMenuPath, trayMenuInterface, method, args...)
		if reply == 0 {
			t.Fatalf("%s failed", method)
		}
		return reply
	}
	type node struct {
		id       int32
		props    map[string]string
		children []node
	}
	var read func(v uintptr) node
	read = func(v uintptr) node {
		n := node{id: variantInt32(v, 0), props: map[string]string{}}
		props := gVariantGetChildValue(v, 1)
		for i := range gVariantNChildren(props) {
			entry := gVariantGetChildValue(props, i)
			value := gVariantGetChildValue(entry, 1)
			inner := gVariantGetVariant(value)
			if goString(gVariantGetTypeString(inner)) == "s" {
				n.props[variantString(entry, 0)] = goString(gVariantGetString(inner, 0))
			} else {
				n.props[variantString(entry, 0)] = goString(gVariantGetTypeString(inner))
			}
			gVariantUnref(inner)
			gVariantUnref(value)
			gVariantUnref(entry)
		}
		gVariantUnref(props)
		children := gVariantGetChildValue(v, 2)
		for i := range gVariantNChildren(children) {
			boxed := gVariantGetChildValue(children, i)
			child := gVariantGetVariant(boxed)
			n.children = append(n.children, read(child))
			gVariantUnref(child)
			gVariantUnref(boxed)
		}
		gVariantUnref(children)
		return n
	}
	layout := func(parent, depth int32) node {
		reply := call("GetLayout", gVariantNewInt32(parent), gVariantNewInt32(depth), menuArray("s", nil))
		defer gVariantUnref(reply)
		v := gVariantGetChildValue(reply, 1)
		defer gVariantUnref(v)
		return read(v)
	}
	// The menu is ready before the host's first AboutToShow, so its first
	// popup maps with the full layout instead of clipping items added later.
	var root node
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		w.onLoop(t, func() {})
		root = layout(0, -1)
		if len(root.children) == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("initial menu layout = %+v, want entries before AboutToShow", root)
		}
	}
	ids := map[int32]bool{0: true}
	for _, c := range root.children {
		if ids[c.id] {
			t.Errorf("ID %d twice in %+v", c.id, root)
		}
		ids[c.id] = true
	}
	if got := root.children[0].props["label"]; got != "Count__1" {
		t.Errorf("label %q", got)
	}
	if root.children[1].props["type"] != "separator" || root.children[3].props["type"] != "separator" {
		t.Errorf("separators %+v", root.children)
	}
	more := root.children[2]
	if more.props["children-display"] != "submenu" || len(more.children) != 1 {
		t.Fatalf("submenu %+v", more)
	}
	sub := layout(more.id, 1)
	if sub.id != more.id || len(sub.children) != 1 || sub.children[0].props["label"] != "Inner" {
		t.Fatalf("the submenu's layout %+v", sub)
	}
	if shallow := layout(0, 1); len(shallow.children) != 5 || len(shallow.children[2].children) != 0 {
		t.Errorf("a depth of 1 gave %+v", shallow)
	}
	gVariantUnref(call("Event", gVariantNewInt32(sub.children[0].id), str("clicked"), gVariantNewVariant(gVariantNewInt32(0)), gVariantNewUint32(0)))
	for deadline := time.Now().Add(5 * time.Second); inner.Load() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the submenu's item was not chosen")
		}
	}
	gVariantUnrefNonZero(dbusCall(bus, names[0], trayItemPath, trayItemInterface, "ProvideXdgActivationToken", str("token-of-the-click")))
	w.onLoop(t, func() {
		if activation.token != "token-of-the-click" {
			t.Errorf("a click's activation token is %q", activation.token)
		}
		activation.token = ""
	})
	reply := call("AboutToShow", gVariantNewInt32(0))
	if child := gVariantGetChildValue(reply, 0); gVariantGetBoolean(child) == 0 {
		t.Error("AboutToShow asked for no update")
	} else {
		gVariantUnref(child)
	}
	gVariantUnref(reply)
	root = layout(0, -1)
	gVariantUnref(call("Event", gVariantNewInt32(root.children[4].id), str("clicked"), gVariantNewVariant(gVariantNewInt32(0)), gVariantNewUint32(0)))
	w.engine.Sync()
	if quits.Load() != 1 {
		t.Fatalf("the tray Quit ran %d quit handlers", quits.Load())
	}
	w.onLoop(t, func() {
		if w.closing.Load() {
			t.Error("a canceled tray Quit ended the app")
		}
	})
}

// TestTrayPixelsAreStraightARGB unpremultiplies GDK's pixels into the item's byte order.
func TestTrayPixelsAreStraightARGB(t *testing.T) {
	got := argbFromPremultipliedBGRA([]byte{0, 0, 128, 128, 10, 20, 30, 255, 0, 0, 0, 0})
	if want := []byte{128, 255, 0, 0, 255, 30, 20, 10, 0, 0, 0, 0}; !bytes.Equal(got, want) {
		t.Errorf("ARGB %v, want %v", got, want)
	}
}

// awaitSubscriptions returns once the message bus knows the signals bus subscribed to. GLib only sends a subscription, so a signal another connection emits right after it could reach the message bus first and go to nobody.
func awaitSubscriptions(t *testing.T, bus uintptr) {
	t.Helper()
	reply := dbusCall(bus, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "GetId")
	if reply == 0 {
		t.Fatal("the message bus does not answer")
	}
	gVariantUnref(reply)
}

// TestTrayDrawsItsView reads the pixmaps a tray with only a view publishes, as a StatusNotifierItem host does, and their update after a signal the view reads changes.
func TestTrayDrawsItsView(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	type controls struct {
		cx     *core.Scope
		change func()
	}
	ready := make(chan controls, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		var change func()
		cx.NewTray(core.TrayOptions{Tooltip: "drawn", View: func(cx *core.Scope) core.Node {
			shade := core.NewSignal(cx, core.RGB(0x00ff00))
			change = func() { shade.Set(core.RGB(0x0000ff)) }
			return core.View{StyleFunc: func() core.Style {
				return core.Style{Width: core.Pt(22), Height: core.Pt(22), CornerRadius: 11, Background: shade.Get()}
			}}
		}})
		ready <- controls{cx, func() { change() }}
	})
	w := startTestWindow(t, app, Options{Title: "nsgo-tray-view", ID: "dev.nsgo.trayviewtest", Width: 120, Height: 80, Hidden: true})
	defer w.onLoop(t, w.close)
	ctl := <-ready
	var name string
	for deadline := time.Now().Add(10 * time.Second); name == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the tray drew no pixmaps")
		}
		w.onLoop(t, func() {
			if tr := w.trays[1]; tr != nil && len(tr.drawn) == len(trayIconSizes) {
				name = tr.name
			}
		})
	}
	trayBind()
	bindSecrets()
	bus := sessionBus()
	str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
	get := func(property string) uintptr {
		t.Helper()
		reply := dbusCall(bus, name, trayItemPath, "org.freedesktop.DBus.Properties", "Get", str(trayItemInterface), str(property))
		if reply == 0 {
			t.Fatalf("Get %s failed", property)
		}
		defer gVariantUnref(reply)
		child := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(child)
		return gVariantGetVariant(child)
	}
	// centers reads the middle pixel of every pixmap, as ARGB.
	centers := func() [][4]byte {
		t.Helper()
		pixmaps := get("IconPixmap")
		defer gVariantUnref(pixmaps)
		var out [][4]byte
		for i := range gVariantNChildren(pixmaps) {
			item := gVariantGetChildValue(pixmaps, i)
			pw, ph := int(variantInt32(item, 0)), int(variantInt32(item, 1))
			data := gVariantGetChildValue(item, 2)
			var n uintptr
			p := gVariantGetFixedArray(data, &n, 1)
			if pw <= 0 || ph <= 0 || int(n) != pw*ph*4 || p == 0 {
				t.Fatalf("pixmap %d is %dx%d with %d bytes", i, pw, ph, n)
			}
			pix := unsafe.Slice((*byte)(cPointer(p)), n)
			if pix[0] > 32 {
				t.Errorf("pixmap %d lost its transparent corner: alpha %d", i, pix[0])
			}
			at := (ph/2*pw + pw/2) * 4
			out = append(out, [4]byte(pix[at:at+4]))
			gVariantUnref(data)
			gVariantUnref(item)
		}
		return out
	}
	iconName := get("IconName")
	if got := goString(gVariantGetString(iconName, 0)); got != "" {
		t.Errorf("IconName %q beside the drawn pixmaps", got)
	}
	gVariantUnref(iconName)
	got := centers()
	if len(got) != len(trayIconSizes) {
		t.Fatalf("%d pixmaps, want %d", len(got), len(trayIconSizes))
	}
	for i, c := range got {
		if c != [4]byte{255, 0, 255, 0} {
			t.Errorf("pixmap %d's center ARGB %v, want green", i, c)
		}
	}
	var newIcons atomic.Int32
	callback := newCallback(func(conn, sender, path, iface, signal, params, data uintptr) {
		newIcons.Add(1)
	})
	var subscription uint32
	w.onLoop(t, func() {
		subscription = gDBusConnectionSignalSubscribe(bus, cstr(name), cstr(trayItemInterface), cstr("NewIcon"), cstr(trayItemPath), nil, 0, callback, 0, 0)
	})
	defer w.onLoop(t, func() { gDBusConnectionSignalUnsubscribe(bus, subscription) })
	awaitSubscriptions(t, bus)
	ctl.cx.Post(ctl.change)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if newIcons.Load() > 0 {
			if c := centers()[0]; c == [4]byte{255, 0, 0, 255} {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the signal changed: %d NewIcon, centers %v", newIcons.Load(), centers())
		}
	}
}

// TestTrayDrawsSVGIcon verifies that core.Icon (both stroke-based Lucide-style
// SVGs and filled custom SVGs, including inside centered flex containers)
// rasterizes non-transparent pixels into every StatusNotifierItem IconPixmap
// size and updates when its color signal changes.
func TestTrayDrawsSVGIcon(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	bellSVG := core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10.268 21a2 2 0 0 0 3.464 0"/><path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/></svg>`))
	circleSVG := core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="currentColor"/></svg>`))

	type controls struct {
		cx      *core.Scope
		recolor func()
	}
	ready := make(chan controls, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		tint := core.NewSignal(cx, core.RGB(0xff0000))
		// 1. Lucide-style stroke icon inside a View.
		cx.NewTray(core.TrayOptions{Tooltip: "stroke-svg", View: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{
					core.Icon{SVG: bellSVG, StyleFunc: func() core.Style {
						return core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: tint.Get()}
					}},
				},
			}
		}})
		// 2. Custom filled circle SVG centered with FlexGrow/Align/Justify.
		cx.NewTray(core.TrayOptions{Tooltip: "filled-svg", View: func(*core.Scope) core.Node {
			return core.View{
				Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{
					core.Icon{SVG: circleSVG, StyleFunc: func() core.Style {
						return core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: tint.Get()}
					}},
				},
			}
		}})
		ready <- controls{cx: cx, recolor: func() { tint.Set(core.RGB(0x0000ff)) }}
	})
	w := startTestWindow(t, app, Options{Title: "nsgo-tray-svg", ID: "dev.nsgo.traysvgtest", Width: 120, Height: 80, Hidden: true})
	defer w.onLoop(t, w.close)
	ctl := <-ready

	var names [2]string
	for deadline := time.Now().Add(10 * time.Second); names[0] == "" || names[1] == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("trays did not draw pixmaps: %v", names)
		}
		w.onLoop(t, func() {
			for i := range 2 {
				if tr := w.trays[uint32(i+1)]; tr != nil && len(tr.drawn) == len(trayIconSizes) {
					names[i] = tr.name
				}
			}
		})
	}

	trayBind()
	bindSecrets()
	bus := sessionBus()
	str := func(s string) uintptr { return gVariantNewString(cstr(s)) }
	readPixmaps := func(name string) []trayPixmap {
		t.Helper()
		reply := dbusCall(bus, name, trayItemPath, "org.freedesktop.DBus.Properties", "Get", str(trayItemInterface), str("IconPixmap"))
		if reply == 0 {
			t.Fatalf("Get IconPixmap on %s failed", name)
		}
		defer gVariantUnref(reply)
		child := gVariantGetChildValue(reply, 0)
		defer gVariantUnref(child)
		pixmaps := gVariantGetVariant(child)
		defer gVariantUnref(pixmaps)
		var out []trayPixmap
		for i := range gVariantNChildren(pixmaps) {
			item := gVariantGetChildValue(pixmaps, i)
			pw, ph := int(variantInt32(item, 0)), int(variantInt32(item, 1))
			data := gVariantGetChildValue(item, 2)
			var n uintptr
			p := gVariantGetFixedArray(data, &n, 1)
			if pw <= 0 || ph <= 0 || int(n) != pw*ph*4 || p == 0 {
				t.Fatalf("pixmap %d is %dx%d with %d bytes", i, pw, ph, n)
			}
			pix := append([]byte(nil), unsafe.Slice((*byte)(cPointer(p)), n)...)
			out = append(out, trayPixmap{w: pw, h: ph, pix: pix})
			gVariantUnref(data)
			gVariantUnref(item)
		}
		return out
	}
	countColor := func(p trayPixmap, wantR, wantB byte) int {
		n := 0
		for i := 0; i+3 < len(p.pix); i += 4 {
			a, r, g, b := p.pix[i], p.pix[i+1], p.pix[i+2], p.pix[i+3]
			if a >= 128 && r >= wantR && b >= wantB && g < 64 {
				n++
			}
		}
		return n
	}

	// Wait until both SVG icons have drawn non-zero red pixels in every published size.
	for i, name := range names {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			pixmaps := readPixmaps(name)
			ok := len(pixmaps) == len(trayIconSizes)
			for _, p := range pixmaps {
				if countColor(p, 180, 0) == 0 {
					ok = false
					break
				}
			}
			if ok {
				break
			}
			if time.Now().After(deadline) {
				var counts []int
				for _, p := range pixmaps {
					counts = append(counts, countColor(p, 180, 0))
				}
				t.Fatalf("tray %d (%s) left SVG icon undrawn; red pixel counts across %d sizes: %v", i, name, len(pixmaps), counts)
			}
		}
	}

	// Updating the icon's color signal must emit NewIcon and redraw blue pixels across all sizes.
	var newIcons atomic.Int32
	callback := newCallback(func(conn, sender, path, iface, signal, params, data uintptr) {
		newIcons.Add(1)
	})
	var subscription uint32
	w.onLoop(t, func() {
		subscription = gDBusConnectionSignalSubscribe(bus, cstr(names[1]), cstr(trayItemInterface), cstr("NewIcon"), cstr(trayItemPath), nil, 0, callback, 0, 0)
	})
	defer w.onLoop(t, func() { gDBusConnectionSignalUnsubscribe(bus, subscription) })
	awaitSubscriptions(t, bus)

	ctl.cx.Post(ctl.recolor)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if newIcons.Load() > 0 {
			pixmaps := readPixmaps(names[1])
			ok := len(pixmaps) == len(trayIconSizes)
			for _, p := range pixmaps {
				if countColor(p, 0, 180) == 0 {
					ok = false
					break
				}
			}
			if ok {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("after SVG tint change: %d NewIcon, pixmaps did not turn blue", newIcons.Load())
		}
	}
}

// TestTrayViewAppearanceFollowsBar verifies that a tray icon's surface reports
// the panel/top-bar appearance (always dark on GNOME even in a light session,
// and matching plasmarc on KDE Plasma) rather than the app's own appearance.
func TestTrayViewAppearanceFollowsBar(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no session bus")
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	t.Setenv("GTK_THEME", "")

	var appDark, trayDark atomic.Int32
	appDark.Store(-1)
	trayDark.Store(-1)
	var appScope *core.Scope
	ready := make(chan struct{}, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		appScope = cx
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.Effect(func() {
			if cx.Dark() {
				appDark.Store(1)
			} else {
				appDark.Store(0)
			}
		})
		cx.NewTray(core.TrayOptions{Tooltip: "bar-look", View: func(cx *core.Scope) core.Node {
			cx.Effect(func() {
				if cx.Dark() {
					trayDark.Store(1)
				} else {
					trayDark.Store(0)
				}
			})
			return core.View{Style: core.Style{Width: core.Pt(22), Height: core.Pt(22)}}
		}})
		ready <- struct{}{}
	})
	w := startTestWindow(t, app, Options{Title: "nsgo-tray-bar-dark", ID: "dev.nsgo.traybardark", Width: 120, Height: 80, Hidden: true})
	defer w.onLoop(t, w.close)
	<-ready

	for deadline := time.Now().Add(10 * time.Second); trayDark.Load() != 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("GNOME tray dark = %d (app dark = %d), want tray dark = 1", trayDark.Load(), appDark.Load())
		}
	}
	// Forcing light appearance on the app must not change the GNOME tray view's dark top-bar appearance.
	appScope.Post(func() { appScope.SetAppearance(core.AppearanceLight) })
	w.engine.Sync()
	if appDark.Load() != 0 || trayDark.Load() != 1 {
		t.Fatalf("after SetAppearance(Light): appDark=%d trayDark=%d, want 0 and 1", appDark.Load(), trayDark.Load())
	}

	// Switch session desktop to KDE Plasma with explicit light theme in plasmarc and refresh environment.
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "plasmarc"), []byte("[Theme]\nname=breeze-light\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CURRENT_DESKTOP", "KDE")
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	w.onLoop(t, func() {
		windowHandles.Range(func(_, v any) bool {
			if cw := v.(*window); cw.kind == driver.SurfaceTrayIcon && !cw.closing.Load() {
				cw.updateEnvironment()
			}
			return true
		})
	})
	for deadline := time.Now().Add(10 * time.Second); trayDark.Load() != 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("KDE breeze-light tray dark = %d, want 0", trayDark.Load())
		}
	}
}
