//go:build windows

package windows

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestDrawnTrayTracksItsView reads the native HICON made for a retained view, changes that view, updates metadata, re-adds only this app's icon as TaskbarCreated does, and removes it. Shell registration is checked separately; no process restarts Explorer.
func TestDrawnTrayTracksItsView(t *testing.T) {
	if testing.Short() {
		t.Skip("registers a native notification icon")
	}
	type controls struct {
		cx     *core.Scope
		change func()
		tray   *core.Tray
	}
	ready := make(chan controls, 1)
	red := nativeTrayPNG(t, color.NRGBA{R: 255, A: 255})
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		var change func()
		tray := cx.NewTray(core.TrayOptions{Icon: red, Tooltip: "NSGo 1382",
			View: func(cx *core.Scope) core.Node {
				shade := core.NewSignal(cx, core.RGB(0x00ff00))
				change = func() { shade.Set(core.RGB(0x0000ff)) }
				return core.View{StyleFunc: func() core.Style {
					return core.Style{
						Width: core.Pt(22), Height: core.Pt(22), CornerRadius: 11, Background: shade.Get(),
					}
				}}
			}})
		ready <- controls{cx, func() { change() }, tray}
	})
	hwnd := startAppWith(t, app, Options{Title: "nsgo-tray1382", Width: 100, Height: 100, Hidden: true})
	ctl := <-ready
	id := waitNativeTrayColor(t, hwnd, color.NRGBA{G: 255, A: 255})
	var original, changed uintptr
	onMain(t, hwnd, func(w *window) {
		original = w.trays[id].icon
		img := iconImage(original)
		if img == nil || img.NRGBAAt(0, 0).A > 32 {
			t.Error("the drawn icon lost its transparent corners")
		}
		for _, child := range windows {
			if child.hostWindow == w && child.kind == driver.SurfaceTrayIcon {
				visible, _, _ := isWindowVisible.Call(child.hwnd)
				style, _, _ := getWindowLongPtrW.Call(child.hwnd, gwlStyle)
				if visible != 0 || style&wsVisible != 0 || child.swap != nil {
					t.Error("the notification icon created a visible window or swap chain")
				}
			}
		}
	})
	ctl.cx.Post(ctl.change)
	waitNativeTrayColor(t, hwnd, color.NRGBA{B: 255, A: 255})
	onMain(t, hwnd, func(w *window) {
		changed = w.trays[id].icon
		if changed == original || nativeTrayIconAlive(original) {
			t.Error("the old drawn HICON was not replaced and released")
		}
	})
	ctl.cx.Post(func() { ctl.tray.SetTooltip("NSGo 1382 updated") })
	nativeTrayWait(t, "updated tooltip with the drawn icon preserved", func() bool {
		var ok bool
		onMain(t, hwnd, func(w *window) {
			tr := w.trays[id]
			ok = tr.cfg.Tooltip == "NSGo 1382 updated" && tr.icon == changed
		})
		return ok
	})
	onMain(t, hwnd, func(w *window) {
		// Remove just our shell registration, then use the production Explorer-restart path to re-add its cached drawn icon.
		data := w.trayData(w.trays[id].cfg, changed)
		data.Size = uint32(unsafe.Sizeof(data))
		shellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
		w.readdTrays()
		tr := w.trays[id]
		if tr.icon != changed || !nativeTrayIconAlive(changed) {
			t.Error("re-adding a drawn icon discarded its view's HICON")
		}
	})
	waitNativeTrayColor(t, hwnd, color.NRGBA{B: 255, A: 255})
	t.Run("ShellRegistration", func(t *testing.T) {
		var added, located bool
		onMain(t, hwnd, func(w *window) {
			added = w.trays[id].added
			_, located = w.trayRect(id)
		})
		if !added {
			t.Skip("this Windows desktop has no notification-area host; bitmap/HICON checks still run")
		}
		if !located {
			t.Skip("the shell accepted the icon but exposes no notification rectangle in this session")
		}
	})
	t.Run("AddedByItsDrawing", func(t *testing.T) {
		// The shell refused the first add, as while Explorer is busy at login, and takes the one the view's drawing makes.
		var added, unseen bool
		onMain(t, hwnd, func(w *window) {
			tr := w.trays[id]
			data := w.trayData(tr.cfg, tr.icon)
			data.Size = uint32(unsafe.Sizeof(data))
			shellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&data)))
			tr.added = false
			w.reportTrayUnseen(tr, true)
			for _, child := range windows {
				if child.hostWindow == w && child.kind == driver.SurfaceTrayIcon {
					child.drawTray()
				}
			}
			added, unseen = tr.added, tr.unseen
			changed = tr.icon
		})
		if !added {
			t.Skip("this Windows desktop has no notification-area host")
		}
		if unseen {
			t.Error("the app was not told that the icon can be seen again")
		}
	})
	ctl.cx.Post(ctl.tray.Remove)
	nativeTrayWait(t, "removal of the icon and its attached surface", func() bool {
		var gone bool
		onMain(t, hwnd, func(w *window) {
			gone = w.trays[id] == nil
			for _, child := range windows {
				if child.hostWindow == w && child.kind == driver.SurfaceTrayIcon {
					gone = false
				}
			}
		})
		return gone
	})
	if nativeTrayIconAlive(changed) {
		t.Error("removing the tray retained its private HICON")
	}
}

func TestDrawnTrayRefreshesAfterImageLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("registers a native notification icon")
	}
	started, release := make(chan struct{}, 1), make(chan struct{})
	releaseImage := sync.OnceFunc(func() { close(release) })
	green := nativeTrayPNG(t, color.NRGBA{G: 255, A: 255})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(green)
	}))
	defer server.Close()
	defer releaseImage()
	red := nativeTrayPNG(t, color.NRGBA{R: 255, A: 255})
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.NewTray(core.TrayOptions{Icon: red, View: func(*core.Scope) core.Node {
			return core.Image{Source: driver.ImageSource{URI: server.URL}, Style: core.Style{Width: core.Pt(22), Height: core.Pt(22)}}
		}})
	})
	hwnd := startAppWith(t, app, Options{Title: "nsgo-tray1382-image", Width: 100, Height: 100, Hidden: true})
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the tray's image did not start loading")
	}
	// Release the image after its first incomplete frame, not as part of an engine commit. The native image completion must schedule the redraw.
	nativeTrayWait(t, "the first transparent image-loading frame", func() bool {
		var blank bool
		onMain(t, hwnd, func(w *window) {
			for _, tr := range w.trays {
				blank = blank || tr.icon != 0 && nativeTrayIconAlive(tr.icon) && iconImage(tr.icon) == nil
			}
		})
		return blank
	})
	releaseImage()
	waitNativeTrayColor(t, hwnd, color.NRGBA{G: 255, A: 255})
}

// TestIconFromPNGRefusesOversizedPNGWithoutDecoding keeps a header-only PNG
// claiming 11000x11000 (121M pixels, past imagedecode.MaxBitmapPixels) from
// allocating its claimed 462MiB bitmap before the decode fails.
func TestIconFromPNGRefusesOversizedPNGWithoutDecoding(t *testing.T) {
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
	binary.BigEndian.PutUint32(ihdr[0:4], 11000)
	binary.BigEndian.PutUint32(ihdr[4:8], 11000)
	ihdr[8] = 8
	ihdr[9] = 6
	var data bytes.Buffer
	data.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	data.Write(chunk("IHDR", ihdr))
	data.Write(chunk("IDAT", stream.Bytes()))
	data.Write(chunk("IEND", nil))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	icon := iconFromPNG(data.Bytes())
	runtime.ReadMemStats(&after)
	if icon != 0 {
		t.Fatal("an oversized PNG gave an icon")
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 32<<20 {
		t.Errorf("iconFromPNG allocated %d bytes decoding a header-only PNG; the size gate runs before png.Decode", alloc)
	}
}

func nativeTrayPNG(t *testing.T, shade color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetNRGBA(x, y, shade)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func waitNativeTrayColor(t *testing.T, hwnd uintptr, want color.NRGBA) uint32 {
	t.Helper()
	var id uint32
	var last color.NRGBA
	nativeTrayWait(t, "the shell icon's pixels", func() bool {
		var matched bool
		onMain(t, hwnd, func(w *window) {
			for _, tr := range w.trays {
				img := iconImage(tr.icon)
				if img == nil {
					continue
				}
				last = img.NRGBAAt(img.Bounds().Dx()/2, img.Bounds().Dy()/2)
				if last == want {
					id, matched = tr.cfg.ID, true
				}
			}
		})
		return matched
	}, func() string { return fmt.Sprintf("last icon pixel: %v", last) })
	return id
}

func nativeTrayIconAlive(icon uintptr) bool {
	var info iconInfo
	ok, _, _ := getIconInfo.Call(icon, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return false
	}
	deleteObject.Call(info.Mask)
	deleteObject.Call(info.Color)
	return true
}

func nativeTrayWait(t *testing.T, what string, ready func() bool, details ...func() string) {
	t.Helper()
	for until := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if ready() {
			return
		}
		if time.Now().After(until) {
			if len(details) > 0 {
				t.Fatal(what, ": ", details[0]())
			}
			t.Fatal(what)
		}
	}
}

// This GDI-only check opens no window or notification icon.
func TestTrayPNGPreservesAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
		}
	}
	img.SetNRGBA(0, 0, color.NRGBA{})
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	icon := iconFromPNG(data.Bytes())
	if icon == 0 {
		t.Fatal("PNG did not create an HICON")
	}
	defer destroyIcon.Call(icon)
	got := iconImage(icon)
	if got == nil || got.NRGBAAt(16, 16) != (color.NRGBA{B: 255, A: 255}) || got.NRGBAAt(0, 0).A != 0 {
		t.Fatal("PNG pixels or transparency changed when converted to an HICON")
	}
}

// TestDrawnTraySVGIconAndSystemTheme verifies that a tray view draws a core.Icon
// (SVG) into its native HICON, reports SystemUsesLightTheme (the taskbar's
// appearance) in cx.Dark() while regular surfaces report AppsUseLightTheme, and
// ignores app-wide Scope.SetAppearance overrides.
func TestDrawnTraySVGIconAndSystemTheme(t *testing.T) {
	if testing.Short() {
		t.Skip("registers a native notification icon")
	}
	circleSVG := core.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="currentColor"/></svg>`))
	wantAppDark := regDWORD(personalizeRegPath, "AppsUseLightTheme", 1) == 0
	wantTrayDark := regDWORD(personalizeRegPath, "SystemUsesLightTheme", 0) == 0

	var appDark, trayDark atomic.Int32
	appDark.Store(-1)
	trayDark.Store(-1)
	ready := make(chan *core.Scope, 1)
	app := core.AppRoot(func(cx *core.Scope) {
		cx.SetShutdownMode(core.ShutdownOnExplicit)
		cx.Effect(func() {
			if cx.Dark() {
				appDark.Store(1)
			} else {
				appDark.Store(0)
			}
		})
		cx.NewTray(core.TrayOptions{Tooltip: "NSGo 4419", View: func(cx *core.Scope) core.Node {
			cx.Effect(func() {
				if cx.Dark() {
					trayDark.Store(1)
				} else {
					trayDark.Store(0)
				}
			})
			return core.View{
				Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children: []core.Node{
					core.Icon{SVG: circleSVG, StyleFunc: func() core.Style {
						c := core.RGB(0x000000)
						if cx.Dark() {
							c = core.RGB(0xffffff)
						}
						return core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: c}
					}},
				},
			}
		}})
		ready <- cx
	})
	hwnd := startAppWith(t, app, Options{Title: "nsgo-tray4419", Width: 100, Height: 100, Hidden: true})
	appScope := <-ready

	wantColor := color.NRGBA{A: 255}
	if wantTrayDark {
		wantColor = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	waitNativeTrayColor(t, hwnd, wantColor)

	wantBit := func(b bool) int32 {
		if b {
			return 1
		}
		return 0
	}
	nativeTrayWait(t, "app and tray dark states to match Personalize registry", func() bool {
		return appDark.Load() == wantBit(wantAppDark) && trayDark.Load() == wantBit(wantTrayDark)
	})

	// Verify platform surfaces directly as well.
	onMain(t, hwnd, func(w *window) {
		if w.env.Dark != wantAppDark {
			t.Errorf("app surface env.Dark = %v, want %v (AppsUseLightTheme)", w.env.Dark, wantAppDark)
		}
		foundTray := false
		for _, child := range windows {
			if child.hostWindow == w && child.kind == driver.SurfaceTrayIcon {
				foundTray = true
				if child.env.Dark != wantTrayDark {
					t.Errorf("tray surface env.Dark = %v, want %v (SystemUsesLightTheme)", child.env.Dark, wantTrayDark)
				}
			}
		}
		if !foundTray {
			t.Error("no SurfaceTrayIcon child window found")
		}
	})

	// Forcing the opposite appearance on the app must not change the tray view's cx.Dark().
	forced := core.AppearanceDark
	if wantTrayDark {
		forced = core.AppearanceLight
	}
	appScope.Post(func() { appScope.SetAppearance(forced) })
	nativeTrayWait(t, "app appearance override without changing tray dark", func() bool {
		return appDark.Load() == wantBit(forced == core.AppearanceDark)
	})
	if trayDark.Load() != wantBit(wantTrayDark) {
		t.Fatalf("trayDark changed to %d after SetAppearance(%v); want %d", trayDark.Load(), forced, wantBit(wantTrayDark))
	}
}
