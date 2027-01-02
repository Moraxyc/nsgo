//go:build linux && !android

package linux

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func (w *window) showFloatingLayer() {
	if w.dockIssue != "" {
		w.dockFailed(w.dockIssue)
		return
	}
	w.applyFit()
	if !w.placeFloatingLayer() {
		return
	}
	w.visible = true
	w.prepareShow()
	gtkWidgetSetVisible(w.win, 1)
	if !w.noActivate {
		gtkWindowPresent(w.win)
	}
}

func floatingMonitor(origin driver.Point, framed bool) (uintptr, gdkMonitorRectangle) {
	var geom gdkMonitorRectangle
	if framed {
		if display := gdkDisplayGetDefault(); display != 0 {
			if model := gdkDisplayGetMonitors(display); model != 0 {
				for i := uint32(0); i < gListModelGetNItems(model); i++ {
					monitor := gListModelGetItem(model, i)
					if monitor == 0 {
						continue
					}
					gdkMonitorGetGeometry(monitor, &geom)
					x, y := origin.X-driver.Points(geom.X), origin.Y-driver.Points(geom.Y)
					if x >= 0 && x < driver.Points(geom.Width) && y >= 0 && y < driver.Points(geom.Height) {
						return monitor, geom
					}
					gObjectUnref(monitor)
				}
			}
		}
	}
	monitor := dockMonitor("")
	if monitor != 0 {
		gdkMonitorGetGeometry(monitor, &geom)
	}
	return monitor, geom
}

func floatingPosition(g gdkMonitorRectangle, width, height int32, origin driver.Point, framed bool) (int32, int32) {
	const inset = 16
	x, y := g.Width-width-inset, g.Height-height-inset
	if framed {
		x = int32(math.Round(float64(origin.X))) - g.X
		y = int32(math.Round(float64(origin.Y))) - g.Y
	}
	return clampFloating(g, width, height, x, y)
}

func clampFloating(g gdkMonitorRectangle, width, height, x, y int32) (int32, int32) {
	return max(0, min(x, g.Width-width)), max(0, min(y, g.Height-height))
}

func (w *window) placeFloatingLayer() bool {
	monitor, g := floatingMonitor(w.panelOrigin, w.panelFramed)
	if monitor == 0 {
		w.dockFailed("the floating panel's display is unavailable")
		return false
	}
	defer gObjectUnref(monitor)
	api := loadLayerShell().api
	if api == nil {
		return false
	}
	w.floatGeometry = g
	api.setMonitor(w.win, monitor)
	width, height := w.panelSize()
	w.setFloatingMargins(floatingPosition(g, width, height, w.panelOrigin, w.panelFramed))
	return true
}

func (w *window) setFloatingMargins(x, y int32) {
	w.floatX, w.floatY = x, y
	api := loadLayerShell().api
	api.setMargin(w.win, 0, x)
	api.setMargin(w.win, 2, y)
	if w.visible && w.engine != nil {
		w.updateEnvironment()
	}
}

func (w *window) dragFloating(dx, dy float64) {
	w.cancelPanelFrame()
	m := w.windowMove
	m.dragging = true
	if w.floatingLayer {
		// GtkGestureDrag offsets are relative to the original local grab point.
		// Motions before the next frame describe the same surface, so replace rather than add them.
		m.dx, m.dy = int32(math.Round(dx)), int32(math.Round(dy))
		if m.tick == 0 {
			m.tick = gtkWidgetAddTickCallback(w.surface, cbFloatingDrag, w.handle, 0)
		}
		return
	}
	display, xid, ok := w.x11Window()
	if bindX11Levels(); !ok || !x11LevelsReady {
		return
	}
	var root, child uintptr
	var rx, ry, x, y int32
	var mask uint32
	if x11QueryPointer(display, xid, &root, &child, &rx, &ry, &x, &y, &mask) == 0 {
		return
	}
	scale := float64(max(1, gtkWidgetGetScaleFactor(w.win)))
	left, top := rx-int32(math.Round(float64(m.at.X)*scale)), ry-int32(math.Round(float64(m.at.Y)*scale))
	x11MoveWindow(display, xid, left, top)
	x11Flush(display)
	w.panelFramed = true
	w.panelSide = driver.WindowPlaceDefault
	w.panelOrigin = driver.Point{X: driver.Points(float64(left) / scale), Y: driver.Points(float64(top) / scale)}
}

func floatingDragCallback(widget, clock, data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() || w.windowMove == nil {
		return 0
	}
	m := w.windowMove
	m.tick = 0
	if m.dx == 0 && m.dy == 0 {
		return 0
	}
	width, height := w.panelSize()
	g := w.floatGeometry
	x, y := clampFloating(g, width, height, w.floatX+m.dx, w.floatY+m.dy)
	w.panelFramed = true
	w.panelOrigin = driver.Point{X: driver.Points(g.X + x), Y: driver.Points(g.Y + y)}
	w.setFloatingMargins(x, y)
	return 0
}

func (w *window) endFloatingDrag() {
	if m := w.windowMove; m != nil && w.floating && (w.floatingLayer || w.unmanaged) {
		if m.tick != 0 {
			gtkWidgetRemoveTickCallback(w.surface, m.tick)
		}
		w.windowMove = nil
	}
}
