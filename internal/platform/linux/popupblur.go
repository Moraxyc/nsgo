//go:build linux && !android

package linux

import (
	"math"
	"os"
	"runtime"
	"slices"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Behind-surface blur for anchored overlays shown past their window in a
// GtkPopover (overlaypopup.go):
//
//   - Wayland with ext_background_effect_manager_v1 (KWin 6.4+, Cosmic, etc.):
//     on GTK < 4.24, NSGo binds ext_background_effect_manager_v1 directly on a
//     private Wayland queue and updates ext_background_effect_surface_v1's
//     wl_region on the popover's wl_surface. On GTK 4.24+, GTK itself creates
//     an ext_background_effect_surface_v1 per GdkWaylandSurface (creating a
//     second raises background_effect_exists), so NsgoPopupPainter hosts one
//     non-targetable CSS backdrop-filter child widget per material box and
//     GTK forwards the rounded blur region through its own sync.
//   - Wayland with org_kde_kwin_blur_manager (KWin < 6.4 and compatible
//     compositors without ext_background_effect_manager_v1): NSGo binds
//     org_kde_kwin_blur_manager on a private queue, sets the wl_region via
//     org_kde_kwin_blur.set_region + commit, and releases + unsets when empty
//     or closed (as a NULL region in KWin blurs the whole surface).
//   - Composited X11 / XWayland advertising _KDE_NET_WM_BLUR_BEHIND_REGION in
//     _NET_SUPPORTED: NSGo writes CARDINAL [x, y, w, h, ...] physical-pixel
//     rectangles on the popover's X11 window (gdk_x11_surface_get_xid) and
//     deletes the property when no material view shows.
//
// While behind-surface blur is active on a popover, paint.go skips GSK's
// in-tree self-blur on those material views so their translucent tint sits
// directly over the compositor's blur. Where no compositor blur protocol is
// available, PopupMaterials stays false and material views keep their tint
// alone.

type popupBlurMode uint8

const (
	popupBlurNone popupBlurMode = iota
	popupBlurWaylandGTKCSS
	popupBlurWaylandExtEffect
	popupBlurWaylandKWin
	popupBlurX11KDE
)

var (
	activePopupBlurModeFn   = activePopupBlurMode
	popupBlurSupportedFn    = popupBlurSupported
	applyX11PopupBlurFn     = applyX11PopupBlur
	applyWaylandPopupBlurFn = applyWaylandPopupBlur
)

func popupBlurSupported() bool {
	return activePopupBlurModeFn() != popupBlurNone
}

func activePopupBlurMode() popupBlurMode {
	if gdkDisplayGetDefault == nil || gdkDisplayGetDefault() == 0 || !displayComposites() {
		return popupBlurNone
	}
	switch displayServer() {
	case "wayland":
		disable := os.Getenv("GDK_WAYLAND_DISABLE")
		gtkMinor := uint32(0)
		if gtkGetMinorVersion != nil {
			gtkMinor = gtkGetMinorVersion()
		}
		if !waylandProtocolDisabled(disable, ProtoExtBackgroundEffect) &&
			waylandGlobalVersion(ProtoExtBackgroundEffect) >= MinVersionExtBackgroundEffect {
			if s := ensureWaylandPopupBlurServer(); s != nil && s.extManager != 0 && s.extCaps&extBackgroundEffectCapBlur != 0 {
				if gtkMinor >= minGTKMinorForBackdropEffect {
					return popupBlurWaylandGTKCSS
				}
				if s.compositor != 0 {
					return popupBlurWaylandExtEffect
				}
			}
		}
		if !waylandProtocolDisabled(disable, ProtoKDEKWinBlurManager) &&
			waylandGlobalVersion(ProtoKDEKWinBlurManager) >= MinVersionKDEKWinBlurManager {
			if s := ensureWaylandPopupBlurServer(); s != nil && s.kwinManager != 0 && s.compositor != 0 {
				return popupBlurWaylandKWin
			}
		}
	case "x11":
		if bindX11PopupBlur() && x11SupportsNetWMHint(gdkDisplayGetDefault(), x11AtomNameKDEBlurBehindRegion) {
			return popupBlurX11KDE
		}
	}
	return popupBlurNone
}

// waylandExtBackgroundEffectHasBlur reports whether the active Wayland
// compositor's ext_background_effect_manager_v1 advertised the blur capability.
func waylandExtBackgroundEffectHasBlur() bool {
	s := ensureWaylandPopupBlurServer()
	return s != nil && s.extManager != 0 && s.extCaps&extBackgroundEffectCapBlur != 0
}

var wlPopupBlurAPI struct {
	getSurfaceType func() uintptr
	getWLSurface   func(uintptr) uintptr

	wlCompositor *wlInterface
	wlSurface    *wlInterface
	wlRegion     *wlInterface

	extManager  *wlInterface
	extSurface  *wlInterface
	kwinManager *wlInterface
	kwinBlur    *wlInterface

	registryEvents   [2]uintptr
	extManagerEvents [1]uintptr
}

var (
	bindWaylandPopupBlurOnce  sync.Once
	bindWaylandPopupBlurReady bool
)

func bindWaylandPopupBlur() bool {
	bindWaylandPopupBlurOnce.Do(func() {
		bindWaylandPopupBlurReady = loadWaylandPopupBlur()
	})
	return bindWaylandPopupBlurReady
}

func loadWaylandPopupBlur() bool {
	if !bindWaylandClient() {
		return false
	}
	if !bindWaylandPopupBlurProtocol() {
		return false
	}
	for name, fn := range map[string]any{
		"gdk_wayland_surface_get_type":       &wlPopupBlurAPI.getSurfaceType,
		"gdk_wayland_surface_get_wl_surface": &wlPopupBlurAPI.getWLSurface,
	} {
		sym, err := purego.Dlsym(gtkLib, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, sym)
	}
	return true
}

var (
	bindWaylandPopupBlurProtoOnce  sync.Once
	bindWaylandPopupBlurProtoReady bool
)

// bindWaylandPopupBlurProtocol initializes the pure-Wayland wire descriptors
// using libwayland-client.so.0 alone (no GTK dependency), so wire-level tests
// can run directly against a Wayland socket.
func bindWaylandPopupBlurProtocol() bool {
	bindWaylandPopupBlurProtoOnce.Do(func() {
		bindWaylandPopupBlurProtoReady = func() bool {
			lib := wlClient.lib
			if lib == 0 {
				var err error
				lib, err = purego.Dlopen("libwayland-client.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
				if err != nil {
					return false
				}
				wlClient.lib = lib
				for name, fn := range map[string]any{
					"wl_display_create_queue":           &wlClient.createQueue,
					"wl_event_queue_destroy":            &wlClient.destroyQueue,
					"wl_proxy_set_queue":                &wlClient.setQueue,
					"wl_display_roundtrip_queue":        &wlClient.roundtrip,
					"wl_display_dispatch_queue_pending": &wlClient.dispatch,
					"wl_display_flush":                  &wlClient.flush,
					"wl_proxy_destroy":                  &wlClient.destroy,
					"wl_proxy_add_listener":             &wlClient.addListener,
					"wl_proxy_marshal_array_flags":      &wlClient.marshal,
				} {
					sym, err := purego.Dlsym(lib, name)
					if err != nil {
						return false
					}
					purego.RegisterFunc(fn, sym)
				}
				addr, err := purego.Dlsym(lib, "wl_registry_interface")
				if err != nil {
					return false
				}
				wlClient.registry = (*wlInterface)(cPointer(addr))
			}
			for name, into := range map[string]**wlInterface{
				"wl_compositor_interface": &wlPopupBlurAPI.wlCompositor,
				"wl_surface_interface":    &wlPopupBlurAPI.wlSurface,
				"wl_region_interface":     &wlPopupBlurAPI.wlRegion,
			} {
				addr, err := purego.Dlsym(lib, name)
				if err != nil {
					return false
				}
				*into = (*wlInterface)(cPointer(addr))
			}

			destroy := newWLMessage("destroy", "")
			wlPopupBlurAPI.extSurface = newWLInterface("ext_background_effect_surface_v1", 1,
				[]wlMessage{
					destroy,
					newWLMessage("set_blur_region", "?o", wlPopupBlurAPI.wlRegion),
				}, nil)
			wlPopupBlurAPI.extManager = newWLInterface(ProtoExtBackgroundEffect, 1,
				[]wlMessage{
					destroy,
					newWLMessage("get_background_effect", "no", wlPopupBlurAPI.extSurface, wlPopupBlurAPI.wlSurface),
				},
				[]wlMessage{
					newWLMessage("capabilities", "u", nil),
				})

			wlPopupBlurAPI.kwinBlur = newWLInterface("org_kde_kwin_blur", 1,
				[]wlMessage{
					newWLMessage("commit", ""),
					newWLMessage("set_region", "?o", wlPopupBlurAPI.wlRegion),
					newWLMessage("release", ""),
				}, nil)
			wlPopupBlurAPI.kwinManager = newWLInterface(ProtoKDEKWinBlurManager, 1,
				[]wlMessage{
					newWLMessage("create", "no", wlPopupBlurAPI.kwinBlur, wlPopupBlurAPI.wlSurface),
					newWLMessage("unset", "o", wlPopupBlurAPI.wlSurface),
				}, nil)

			wlPopupBlurAPI.registryEvents = [2]uintptr{
				newCallback(wlPopupBlurGlobal),
				newCallback(wlPopupBlurGlobalRemoved),
			}
			wlPopupBlurAPI.extManagerEvents = [1]uintptr{
				newCallback(wlPopupBlurExtCapabilities),
			}
			return true
		}()
	})
	return bindWaylandPopupBlurProtoReady
}

type wlPopupBlurServer struct {
	display, queue, registry            uintptr
	compositor, extManager, kwinManager uintptr
	compositorName, extName, kwinName   uint32
	extCaps                             uint32
	allowExt, allowKWin                 bool
}

var (
	wlPopupBlurServers    = map[uintptr]*wlPopupBlurServer{}
	wlPopupBlurRegistries = map[uintptr]*wlPopupBlurServer{}
	wlPopupBlurExtMgrs    = map[uintptr]*wlPopupBlurServer{}
)

func ensureWaylandPopupBlurServer() *wlPopupBlurServer {
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || !bindWaylandPopupBlur() || gTypeIsA(gdk, wlClient.getDisplayType()) == 0 {
		return nil
	}
	if s, ok := wlPopupBlurServers[gdk]; ok {
		return s
	}
	disable := os.Getenv("GDK_WAYLAND_DISABLE")
	allowExt := !waylandProtocolDisabled(disable, ProtoExtBackgroundEffect) &&
		waylandGlobalVersion(ProtoExtBackgroundEffect) >= MinVersionExtBackgroundEffect
	allowKWin := !waylandProtocolDisabled(disable, ProtoKDEKWinBlurManager) &&
		waylandGlobalVersion(ProtoKDEKWinBlurManager) >= MinVersionKDEKWinBlurManager
	if !allowExt && !allowKWin {
		wlPopupBlurServers[gdk] = nil
		return nil
	}
	s := discoverWaylandPopupBlurOn(wlClient.getDisplay(gdk), allowExt, allowKWin)
	wlPopupBlurServers[gdk] = s
	if s != nil {
		pollWaylandQueuesForHost()
	}
	return s
}

func discoverWaylandPopupBlurOn(wlDisplay uintptr, allowExt, allowKWin bool) *wlPopupBlurServer {
	if wlDisplay == 0 || !bindWaylandPopupBlurProtocol() {
		return nil
	}
	queue := wlClient.createQueue(wlDisplay)
	if queue == 0 {
		return nil
	}
	registry := wlClient.marshal(wlDisplay, 1, wlClient.registry, 1, 0, unsafe.SliceData([]uintptr{0}))
	if registry == 0 {
		wlClient.destroyQueue(queue)
		return nil
	}
	wlClient.setQueue(registry, queue)
	s := &wlPopupBlurServer{
		display:   wlDisplay,
		queue:     queue,
		registry:  registry,
		allowExt:  allowExt,
		allowKWin: allowKWin,
	}
	wlPopupBlurRegistries[registry] = s
	if wlClient.addListener(registry, &wlPopupBlurAPI.registryEvents[0], 0) != 0 ||
		wlClient.roundtrip(wlDisplay, queue) < 0 {
		s.close()
		return nil
	}
	if s.extManager != 0 && wlClient.roundtrip(wlDisplay, queue) < 0 {
		s.close()
		return nil
	}
	if s.extManager == 0 && s.kwinManager == 0 {
		s.close()
		return nil
	}
	return s
}

func (s *wlPopupBlurServer) close() {
	if s == nil {
		return
	}
	delete(wlPopupBlurRegistries, s.registry)
	if s.extManager != 0 {
		delete(wlPopupBlurExtMgrs, s.extManager)
		wlClient.marshal(s.extManager, 0, nil, 1, 1, nil)
		s.extManager = 0
	}
	if s.kwinManager != 0 {
		wlClient.destroy(s.kwinManager)
		s.kwinManager = 0
	}
	if s.compositor != 0 {
		wlClient.destroy(s.compositor)
		s.compositor = 0
	}
	if s.registry != 0 {
		wlClient.destroy(s.registry)
		s.registry = 0
	}
	if s.queue != 0 {
		wlClient.destroyQueue(s.queue)
		s.queue = 0
	}
}

func wlPopupBlurGlobal(_, registry uintptr, name uint32, iface *byte, version uint32) {
	s := wlPopupBlurRegistries[registry]
	if s == nil || iface == nil || version == 0 {
		return
	}
	switch goString(uintptr(unsafe.Pointer(iface))) {
	case "wl_compositor":
		if s.compositor == 0 {
			args := []uintptr{uintptr(name), uintptr(unsafe.Pointer(wlPopupBlurAPI.wlCompositor.name)), 1, 0}
			s.compositor = wlClient.marshal(registry, 0, wlPopupBlurAPI.wlCompositor, 1, 0, unsafe.SliceData(args))
			if s.compositor != 0 {
				s.compositorName = name
				wlClient.setQueue(s.compositor, s.queue)
			}
		}
	case ProtoExtBackgroundEffect:
		if s.allowExt && s.extManager == 0 && version >= MinVersionExtBackgroundEffect {
			args := []uintptr{uintptr(name), uintptr(unsafe.Pointer(wlPopupBlurAPI.extManager.name)), 1, 0}
			s.extManager = wlClient.marshal(registry, 0, wlPopupBlurAPI.extManager, 1, 0, unsafe.SliceData(args))
			if s.extManager != 0 {
				s.extName = name
				wlClient.setQueue(s.extManager, s.queue)
				wlPopupBlurExtMgrs[s.extManager] = s
				wlClient.addListener(s.extManager, &wlPopupBlurAPI.extManagerEvents[0], 0)
			}
		}
	case ProtoKDEKWinBlurManager:
		if s.allowKWin && s.kwinManager == 0 && version >= MinVersionKDEKWinBlurManager {
			args := []uintptr{uintptr(name), uintptr(unsafe.Pointer(wlPopupBlurAPI.kwinManager.name)), 1, 0}
			s.kwinManager = wlClient.marshal(registry, 0, wlPopupBlurAPI.kwinManager, 1, 0, unsafe.SliceData(args))
			if s.kwinManager != 0 {
				s.kwinName = name
				wlClient.setQueue(s.kwinManager, s.queue)
			}
		}
	}
}

func wlPopupBlurGlobalRemoved(_, registry uintptr, name uint32) {
	s := wlPopupBlurRegistries[registry]
	if s == nil {
		return
	}
	if name == s.extName && s.extManager != 0 {
		delete(wlPopupBlurExtMgrs, s.extManager)
		wlClient.marshal(s.extManager, 0, nil, 1, 1, nil)
		s.extManager, s.extCaps = 0, 0
	}
	if name == s.kwinName && s.kwinManager != 0 {
		wlClient.destroy(s.kwinManager)
		s.kwinManager = 0
	}
	if name == s.compositorName && s.compositor != 0 {
		wlClient.destroy(s.compositor)
		s.compositor = 0
	}
}

func wlPopupBlurExtCapabilities(_, manager uintptr, flags uint32) {
	if s := wlPopupBlurExtMgrs[manager]; s != nil {
		s.extCaps = flags
	}
}

func wlPopupBlurActive() bool {
	for _, s := range wlPopupBlurServers {
		if s != nil && s.queue != 0 {
			return true
		}
	}
	return false
}

func dispatchWaylandPopupBlur() {
	for _, s := range wlPopupBlurServers {
		if s != nil && s.display != 0 && s.queue != 0 {
			wlClient.dispatch(s.display, s.queue)
		}
	}
}

type wlPopupSurfaceBlur struct {
	server    *wlPopupBlurServer
	wlSurface uintptr
	proxy     uintptr
	kwin      bool
}

func (s *wlPopupBlurServer) createRegion(rects []popupBlurRect) uintptr {
	if s == nil || s.compositor == 0 {
		return 0
	}
	region := wlClient.marshal(s.compositor, 1, wlPopupBlurAPI.wlRegion, 1, 0, unsafe.SliceData([]uintptr{0}))
	if region == 0 {
		return 0
	}
	wlClient.setQueue(region, s.queue)
	for _, r := range rects {
		args := [4]uintptr{
			uintptr(uint32(r.X)),
			uintptr(uint32(r.Y)),
			uintptr(uint32(r.Width)),
			uintptr(uint32(r.Height)),
		}
		wlClient.marshal(region, 1, nil, 1, 0, &args[0])
	}
	return region
}

func destroyWLRegion(region uintptr) {
	if region != 0 {
		wlClient.marshal(region, 0, nil, 1, 1, nil)
	}
}

func (s *wlPopupBlurServer) newSurfaceBlur(wlSurface uintptr, kwin bool) *wlPopupSurfaceBlur {
	if s == nil || wlSurface == 0 || s.compositor == 0 {
		return nil
	}
	if kwin && s.kwinManager == 0 {
		return nil
	}
	if !kwin && s.extManager == 0 {
		return nil
	}
	return &wlPopupSurfaceBlur{server: s, wlSurface: wlSurface, kwin: kwin}
}

func (b *wlPopupSurfaceBlur) apply(rects []popupBlurRect) {
	if b == nil || b.server == nil || b.wlSurface == 0 {
		return
	}
	if !b.kwin {
		if len(rects) == 0 {
			if b.proxy != 0 {
				var zero uintptr
				wlClient.marshal(b.proxy, 1, nil, 1, 0, &zero)
				wlClient.flush(b.server.display)
			}
			return
		}
		if b.proxy == 0 {
			if b.server.extManager == 0 {
				return
			}
			args := [2]uintptr{0, b.wlSurface}
			b.proxy = wlClient.marshal(b.server.extManager, 1, wlPopupBlurAPI.extSurface, 1, 0, &args[0])
			if b.proxy == 0 {
				return
			}
			wlClient.setQueue(b.proxy, b.server.queue)
		}
		region := b.server.createRegion(rects)
		if region == 0 {
			return
		}
		wlClient.marshal(b.proxy, 1, nil, 1, 0, &region)
		destroyWLRegion(region)
		wlClient.flush(b.server.display)
		return
	}

	// org_kde_kwin_blur: set_region(NULL) blurs the entire surface in KWin, so
	// clearing releases the blur object and unsets the surface on the manager.
	if len(rects) == 0 {
		if b.proxy != 0 {
			wlClient.marshal(b.proxy, 2, nil, 1, 1, nil)
			b.proxy = 0
			if b.server.kwinManager != 0 {
				wlClient.marshal(b.server.kwinManager, 1, nil, 1, 0, &b.wlSurface)
			}
			wlClient.flush(b.server.display)
		}
		return
	}
	if b.proxy == 0 {
		if b.server.kwinManager == 0 {
			return
		}
		args := [2]uintptr{0, b.wlSurface}
		b.proxy = wlClient.marshal(b.server.kwinManager, 0, wlPopupBlurAPI.kwinBlur, 1, 0, &args[0])
		if b.proxy == 0 {
			return
		}
		wlClient.setQueue(b.proxy, b.server.queue)
	}
	region := b.server.createRegion(rects)
	if region == 0 {
		return
	}
	wlClient.marshal(b.proxy, 1, nil, 1, 0, &region)
	wlClient.marshal(b.proxy, 0, nil, 1, 0, nil)
	destroyWLRegion(region)
	wlClient.flush(b.server.display)
}

func (b *wlPopupSurfaceBlur) close(surfaceAlive bool) {
	if b == nil || b.server == nil || b.proxy == 0 {
		return
	}
	if !b.kwin {
		wlClient.marshal(b.proxy, 0, nil, 1, 1, nil)
	} else {
		wlClient.marshal(b.proxy, 2, nil, 1, 1, nil)
		if surfaceAlive && b.server.kwinManager != 0 && b.wlSurface != 0 {
			wlClient.marshal(b.server.kwinManager, 1, nil, 1, 0, &b.wlSurface)
		}
	}
	b.proxy = 0
	wlClient.flush(b.server.display)
}

func applyWaylandPopupBlur(p *overlayPopup, gdkSurface uintptr, kwin bool, rects []popupBlurRect) {
	s := ensureWaylandPopupBlurServer()
	if s == nil || gdkSurface == 0 || gTypeIsA(gdkSurface, wlPopupBlurAPI.getSurfaceType()) == 0 {
		return
	}
	wlSurf := wlPopupBlurAPI.getWLSurface(gdkSurface)
	if wlSurf == 0 {
		return
	}
	if p.wlBlur != nil && (p.wlBlur.wlSurface != wlSurf || p.wlBlur.kwin != kwin) {
		p.wlBlur.close(false)
		p.wlBlur = nil
	}
	if p.wlBlur == nil {
		if len(rects) == 0 {
			return
		}
		p.wlBlur = s.newSurfaceBlur(wlSurf, kwin)
		if p.wlBlur == nil {
			return
		}
	}
	p.wlBlur.apply(rects)
}

var x11PopupBlur struct {
	internAtom     func(display uintptr, name *byte, onlyIfExists int32) uintptr
	changeProperty func(display, window, property, typ uintptr, format, mode int32, data *uintptr, n int32) int32
	deleteProperty func(display, window, property uintptr) int32
}

var (
	bindX11PopupBlurOnce  sync.Once
	bindX11PopupBlurReady bool
)

func bindX11PopupBlur() bool {
	bindX11PopupBlurOnce.Do(func() {
		bindX11PopupBlurReady = func() bool {
			if bindX11Panels(); !x11PanelsReady {
				return false
			}
			if bindX11HotKeys(); !x11HotKeysReady {
				return false
			}
			lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				if lib, err = purego.Dlopen("libX11.so", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
					return false
				}
			}
			for _, sym := range []string{"XInternAtom", "XChangeProperty", "XDeleteProperty"} {
				if _, err := purego.Dlsym(lib, sym); err != nil {
					return false
				}
			}
			purego.RegisterLibFunc(&x11PopupBlur.internAtom, lib, "XInternAtom")
			purego.RegisterLibFunc(&x11PopupBlur.changeProperty, lib, "XChangeProperty")
			purego.RegisterLibFunc(&x11PopupBlur.deleteProperty, lib, "XDeleteProperty")
			return true
		}()
	})
	return bindX11PopupBlurReady
}

func applyX11PopupBlur(gdkSurface uintptr, rects []popupBlurRect) bool {
	gdk := gdkDisplayGetDefault()
	if gdk == 0 || gdkSurface == 0 || !bindX11PopupBlur() || gTypeIsA(gdk, gdkX11DisplayGetType()) == 0 {
		return false
	}
	xdisplay := gdkX11PanelXDisplay(gdk)
	xid := gdkX11SurfaceGetXID(gdkSurface)
	if xdisplay == 0 || xid == 0 {
		return false
	}
	atom := x11PopupBlur.internAtom(xdisplay, cstr(x11AtomNameKDEBlurBehindRegion), 0)
	if atom == 0 {
		return false
	}
	gdkX11DisplayErrorTrapPush(gdk)
	if len(rects) == 0 {
		x11PopupBlur.deleteProperty(xdisplay, xid, atom)
	} else {
		cardinals := x11BlurBehindCardinals(rects)
		x11PopupBlur.changeProperty(xdisplay, xid, atom, x11AtomCardinal, 32, 0, &cardinals[0], int32(len(cardinals)))
		runtime.KeepAlive(cardinals)
	}
	x11Flush(xdisplay)
	_ = gdkX11DisplayErrorTrapPop(gdk)
	return true
}

type popupCSSBlurWidget struct {
	widget   uintptr
	provider uintptr
	applied  popupBlurBox
	set      bool
}

func (p *overlayPopup) syncGTKCSSBlurWidgets(boxes []popupBlurBox) {
	if p.painter == 0 {
		return
	}
	changed := false
	for len(p.blurWidgets) > len(boxes) {
		last := p.blurWidgets[len(p.blurWidgets)-1]
		p.blurWidgets = p.blurWidgets[:len(p.blurWidgets)-1]
		if gtkWidgetGetParent(last.widget) != 0 {
			gtkWidgetUnparent(last.widget)
		}
		if last.provider != 0 {
			gObjectUnref(last.provider)
		}
		if last.widget != 0 {
			gObjectUnref(last.widget)
		}
		changed = true
	}
	for len(p.blurWidgets) < len(boxes) {
		child := gObjectRefSink(gtkBoxNew(0, 0))
		if gtkWidgetSetCanTarget != nil {
			gtkWidgetSetCanTarget(child, 0)
		}
		gtkWidgetSetCanFocus(child, 0)
		gtkWidgetSetOverflow(child, gtkOverflowHidden)
		gtkWidgetAddCSSClass(child, cstr("nsgo-popup-blur"))
		provider := gtkCssProviderNew()
		gtkStyleContextAddProvider(gtkWidgetGetStyleContext(child), provider, 800)
		gtkWidgetSetParent(child, p.painter)
		p.blurWidgets = append(p.blurWidgets, popupCSSBlurWidget{widget: child, provider: provider})
		changed = true
	}
	for i := range boxes {
		bw := &p.blurWidgets[i]
		if bw.set && bw.applied == boxes[i] {
			continue
		}
		if !bw.set || bw.applied.Radii != boxes[i].Radii {
			gtkCssProviderLoadFromString(bw.provider, cstr(popupBlurWidgetCSS(boxes[i].Radii)))
		}
		bw.applied, bw.set = boxes[i], true
		changed = true
	}
	if changed {
		if gtkWidgetQueueAllocate != nil {
			gtkWidgetQueueAllocate(p.painter)
		}
		if gtkWidgetQueueDraw != nil {
			gtkWidgetQueueDraw(p.painter)
		}
	}
}

func (p *overlayPopup) dropGTKCSSBlurWidgets() {
	for _, bw := range p.blurWidgets {
		if bw.widget != 0 && gtkWidgetGetParent != nil && gtkWidgetGetParent(bw.widget) != 0 {
			gtkWidgetUnparent(bw.widget)
		}
		if bw.provider != 0 && gObjectUnref != nil {
			gObjectUnref(bw.provider)
		}
		if bw.widget != 0 && gObjectUnref != nil {
			gObjectUnref(bw.widget)
		}
	}
	p.blurWidgets = nil
}

// collectBlurBoxes walks p.v's subtree and returns the painted boxes of views
// requesting a popup backdrop material, in p.painter's logical points.
func (p *overlayPopup) collectBlurBoxes() []popupBlurBox {
	if p == nil || p.w == nil || p.v == nil || p.v.deleted || p.unplaced {
		return nil
	}
	origin := p.nodeOrigin
	if p.node == 0 {
		origin = p.v.shownFrame().Origin
	}
	padX, padY := p.framePad()
	dx := padX - float32(origin.X)
	dy := padY - float32(origin.Y)
	rootWorld := driver.Translate3D(float64(dx), float64(dy), 0).Mul(p.v.placementAt(origin, 0, 0))

	var out []popupBlurBox
	var walk func(v *view, world driver.Matrix3D, alpha float32, clip popupBlurBox, clipped bool)
	walk = func(v *view, world driver.Matrix3D, alpha float32, clip popupBlurBox, clipped bool) {
		if v == nil || v.deleted {
			return
		}
		s := p.w.styleOf(v)
		k, _ := v.keyframe()
		opacity := alpha * s.Opacity * v.layoutOpacity() * k.Opacity
		if s.Hidden || opacity <= 0 {
			return
		}
		if s.BackfaceHidden && v.parent != nil && facingAway(v.placement(0, 0)) {
			return
		}
		size := v.shownFrame().Size
		box := placePopupBlurBox(world, size, s.Radii(size))
		if c := s.ClipPath(); c != nil {
			cr, cradii := c.Rect(size)
			cb := placePopupBlurBox(
				world.Mul(driver.Translate3D(float64(cr.Origin.X), float64(cr.Origin.Y), 0)),
				cr.Size,
				cradii,
			)
			box = clipPopupBlurBox(box, cb.Left, cb.Top, cb.Width, cb.Height)
			box.Radii = driver.Corners{
				TopLeft:     max(box.Radii.TopLeft, cb.Radii.TopLeft),
				TopRight:    max(box.Radii.TopRight, cb.Radii.TopRight),
				BottomRight: max(box.Radii.BottomRight, cb.Radii.BottomRight),
				BottomLeft:  max(box.Radii.BottomLeft, cb.Radii.BottomLeft),
			}.Fit(driver.Size{Width: driver.Points(box.Width), Height: driver.Points(box.Height)})
		}
		if clipped {
			box = clipPopupBlurBox(box, clip.Left, clip.Top, clip.Width, clip.Height)
		}
		if drawsPopupMaterial(s) && box.Width > 0 && box.Height > 0 {
			out = append(out, box)
		}
		if s.Clip || v.kind == driver.KindScroll {
			childClip := box
			if s.Clip {
				b := s.BorderWidths()
				if b != (driver.Edges{}) {
					inset := placePopupBlurBox(
						world.Mul(driver.Translate3D(float64(b.Left), float64(b.Top), 0)),
						driver.Size{
							Width:  max(size.Width-b.Left-b.Right, 0),
							Height: max(size.Height-b.Top-b.Bottom, 0),
						},
						driver.Corners{},
					)
					childClip = clipPopupBlurBox(childClip, inset.Left, inset.Top, inset.Width, inset.Height)
				}
			}
			clip, clipped = childClip, true
			if clip.Width <= 0 || clip.Height <= 0 {
				return
			}
		}
		ox, oy := float32(math.Round(float64(v.offset.X))), float32(math.Round(float64(v.offset.Y)))
		zoom := 1.0
		if v.kind == driver.KindScroll {
			zoom = v.zoomScale()
		}
		for _, child := range v.children {
			if child == nil || child.deleted {
				continue
			}
			var cm driver.Matrix3D
			if zoom != 1 {
				cm = world.
					Mul(driver.Translate3D(-float64(ox), -float64(oy), 0)).
					Mul(driver.Matrix3D{zoom, 0, 0, 0, 0, zoom, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}).
					Mul(child.placement(0, 0))
			} else {
				cm = world.Mul(child.placement(ox, oy))
			}
			walk(child, cm, opacity, clip, clipped)
		}
	}
	walk(p.v, rootWorld, 1, popupBlurBox{}, false)
	return out
}

// syncBackdropBlur updates the compositor's behind-surface blur region on p's
// GdkPopup surface whenever p's placement or material views change.
func (p *overlayPopup) syncBackdropBlur() {
	if p == nil || !p.realized || !p.blurReady || p.popover == 0 || p.painter == 0 {
		return
	}
	mode := activePopupBlurModeFn()
	if mode == popupBlurNone {
		if p.blurActive || len(p.blurWidgets) > 0 || p.wlBlur != nil {
			p.releaseBackdropBlur(true)
		}
		return
	}
	boxes := p.collectBlurBoxes()
	if mode == popupBlurWaylandGTKCSS {
		if p.wlBlur != nil {
			p.wlBlur.close(true)
			p.wlBlur = nil
		}
		p.syncGTKCSSBlurWidgets(boxes)
		p.blurMode = mode
		p.blurActive = len(boxes) > 0
		p.blurApplied = true
		p.blurRects = nil
		return
	}
	if len(p.blurWidgets) > 0 {
		p.dropGTKCSSBlurWidgets()
	}
	native := gtkWidgetGetNative(p.popover)
	if native == 0 {
		return
	}
	surface := gtkNativeGetSurface(native)
	if surface == 0 {
		return
	}
	var px, py float64
	gtkNativeGetSurfaceTransform(p.popover, &px, &py)
	var painterAt graphenePoint
	if gtkWidgetComputePoint(p.painter, p.popover, &graphenePoint{}, &painterAt) == 0 {
		return
	}
	scale := 1.0
	if mode == popupBlurX11KDE && gtkWidgetGetScaleFactor != nil {
		scale = float64(max(gtkWidgetGetScaleFactor(p.popover), 1))
	}
	rects := popupBlurRects(boxes, px+float64(painterAt.x), py+float64(painterAt.y), scale)
	if p.blurApplied && p.blurMode == mode && p.blurSurface == surface && slices.Equal(rects, p.blurRects) {
		return
	}
	if len(rects) == 0 && !p.blurActive {
		p.blurApplied, p.blurMode, p.blurSurface, p.blurRects = true, mode, surface, nil
		return
	}
	switch mode {
	case popupBlurX11KDE:
		applyX11PopupBlurFn(surface, rects)
	case popupBlurWaylandExtEffect, popupBlurWaylandKWin:
		applyWaylandPopupBlurFn(p, surface, mode == popupBlurWaylandKWin, rects)
		if gtkWidgetQueueDraw != nil {
			gtkWidgetQueueDraw(p.painter)
		}
	}
	p.blurApplied = true
	p.blurMode = mode
	p.blurSurface = surface
	p.blurRects = slices.Clone(rects)
	p.blurActive = len(rects) > 0
}

// releaseBackdropBlur clears any active behind-surface blur state on p.
func (p *overlayPopup) releaseBackdropBlur(surfaceAlive bool) {
	if p == nil {
		return
	}
	if len(p.blurWidgets) > 0 {
		p.dropGTKCSSBlurWidgets()
	}
	if p.wlBlur != nil {
		p.wlBlur.close(surfaceAlive)
		p.wlBlur = nil
	}
	if surfaceAlive && p.blurActive && p.blurMode == popupBlurX11KDE && p.blurSurface != 0 {
		applyX11PopupBlurFn(p.blurSurface, nil)
	}
	p.blurApplied = false
	p.blurActive = false
	p.blurMode = popupBlurNone
	p.blurSurface = 0
	p.blurRects = nil
}
