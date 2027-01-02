//go:build linux && !android

package linux

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// panelMotion is a panel's way to a frame asked for with driver.WindowFrame.Animated. Each step asks GTK for a frame as an unanimated request does, so what X11, layer-shell and an ordinary Wayland toplevel can each size and place holds for the steps too, and the last step is the request itself.
type panelMotion struct {
	driver.PanelFrameMotion
	frame driver.WindowFrame // the request, not animated
	fit   bool               // a WindowFitSize, as a docked panel's size is
	at    driver.Point       // the top left corner of the last step
}

// framePanel carries out a panel's WindowSetFrame, or its WindowFitSize when fit, easing a visible panel there on GTK's frame clock when f is animated.
func (w *window) framePanel(f driver.WindowFrame, fit bool) {
	animated := f.Animated && w.panelFrameVisible() && !w.motionReduced()
	f.Animated = false
	if fit && w.panelSide != driver.WindowPlaceDefault {
		animated = false // Beside its anchor, as the other desktops place it.
	}
	if animated {
		if from, to, ok := w.panelFrames(f, fit); ok && w.panelMotion.Start(from, to, time.Now()) {
			w.panelMotion.frame, w.panelMotion.fit, w.panelMotion.at = f, fit, from.Origin
			if f.Move {
				// Shown or fronted before the first step, it stays on its way rather than go back beside its anchor.
				w.anchorBounds, w.panelSide, w.panelAlign = driver.Bounds{}, driver.WindowPlaceDefault, driver.WindowAlignCenter
				w.panelFramed, w.panelOrigin = true, from.Origin
			}
			w.startClock()
			return
		}
	}
	w.cancelPanelFrame()
	w.applyPanelFrame(f, fit)
}

func (w *window) applyPanelFrame(f driver.WindowFrame, fit bool) {
	if fit {
		w.fitPanel(f.Width, f.Height)
	} else {
		w.setFrame(f)
	}
}

// panelFrames returns the frame the panel shows at and the one f takes it to, false where its dock has no display. The corner only follows what the platform can place: an ordinary Wayland toplevel's stays at zero.
func (w *window) panelFrames(f driver.WindowFrame, fit bool) (from, to driver.Bounds, ok bool) {
	width, height := w.panelSize()
	from.Size = driver.Size{Width: driver.Points(width), Height: driver.Points(height)}
	var placed bool
	from.Origin, placed = w.framePosition()
	to = from
	if f.Width > 0 {
		to.Size.Width = f.Width
	}
	if f.Height > 0 {
		to.Size.Height = f.Height
	}
	if f.Move && placed {
		to.Origin = driver.Point{X: f.X, Y: f.Y}
	}
	if w.dock.Edge != driver.WindowPlaceDefault {
		all := displays()
		for _, b := range []*driver.Bounds{&from, &to} {
			docked, found := driver.DockWindow(b.Size, all, w.dock)
			if !found {
				return from, to, false
			}
			b.Origin = driver.Point{X: docked.X, Y: docked.Y}
		}
	}
	return from, to, true
}

func (w *window) panelFrameVisible() bool {
	return w.win != 0 && w.visible && !w.closing.Load() && gtkWidgetGetMapped(w.win) != 0
}

// stepPanelFrame moves the panel to where its motion is at now, and reports whether it goes on.
func (w *window) stepPanelFrame(now time.Time) bool {
	m := &w.panelMotion
	if !m.Active() {
		return false
	}
	if !w.panelFrameVisible() {
		w.cancelPanelFrame()
		return false
	}
	b, _ := m.Step(now, w.motionReduced())
	f := m.frame
	if m.Active() {
		if f.Width > 0 {
			f.Width = b.Size.Width
		}
		if f.Height > 0 {
			f.Height = b.Size.Height
		}
		if f.Move {
			f.X, f.Y = b.Origin.X, b.Origin.Y
		}
	}
	moved := driver.Point{X: b.Origin.X - m.at.X, Y: b.Origin.Y - m.at.Y}
	m.at = b.Origin
	w.applyPanelFrame(f, m.fit)
	if w.pointerIn && moved != (driver.Point{}) {
		// The pointer stays on the screen as the panel moves under it, and GDK reports no motion for that.
		w.lastPointer.X -= moved.X
		w.lastPointer.Y -= moved.Y
		w.hoverViews()
		w.updatePointerCursor()
	}
	return m.Active()
}

// cancelPanelFrame leaves the panel where its motion is.
func (w *window) cancelPanelFrame() { w.panelMotion.Stop() }

// finishPanelSize ends the panel's motion at the size it was going to, for a caller about to place it elsewhere.
func (w *window) finishPanelSize() {
	to, moving := w.panelMotion.Finish()
	if !moving {
		return
	}
	if w.panelMotion.fit {
		w.fitWidth, w.fitHeight = int32(math.Ceil(float64(to.Size.Width))), int32(math.Ceil(float64(to.Size.Height)))
		gtkWindowSetDefaultSize(w.win, w.fitWidth, w.fitHeight)
		return
	}
	w.setFrame(driver.WindowFrame{Width: to.Size.Width, Height: to.Size.Height})
	w.frameState.resize = nil // The caller places the corner.
}
