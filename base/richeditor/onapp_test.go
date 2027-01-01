package richeditor

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// targetPhone is the OS of the phone target the tests run on; ok is false on others and headless.
func targetPhone() (os core.OS, ok bool) {
	switch target := nsgotest.Target(); {
	case target == "android":
		return core.OSAndroid, true
	case strings.HasPrefix(target, "ios"):
		return core.OSIOS, true
	}
	return "", false
}

// NeedsPhone skips t on a target that is no phone: a test's environment leaves a target its OS and idiom, and touch selection, its handles and the system's edit menu are a phone's.
func NeedsPhone(t testing.TB) {
	t.Helper()
	if _, ok := targetPhone(); nsgotest.Target() != "" && !ok {
		t.Skipf("touch selection and the edit menu are a phone's: %s has none", nsgotest.Target())
	}
}

// NeedsDesktop skips t on a phone target, which has no right clicks and no context menu of the app's.
func NeedsDesktop(t testing.TB) {
	t.Helper()
	if _, ok := targetPhone(); ok {
		t.Skipf("a desktop's mouse and keyboard: %s has none", nsgotest.Target())
	}
}

// NeedsOS skips t, a case of os, on the target of another phone.
func NeedsOS(t testing.TB, os core.OS) {
	t.Helper()
	if target, ok := targetPhone(); ok && target != os {
		t.Skipf("another phone's case: the target is %s", nsgotest.Target())
	}
}

// OnApp returns what read returns on app's goroutine: a session a view shows
// belongs to the app's graph, which on a target the platform's engine owns.
func OnApp[T any](app *nsgotest.App, read func() T) T {
	var out T
	app.Post(func() { out = read() })
	app.Settle()
	return out
}

type coords struct {
	box Rect2
	ok  bool
}

type position struct {
	pos int
	ok  bool
}

// CoordsIn is s.CoordsAtPos on app's goroutine.
func CoordsIn(app *nsgotest.App, s *Session, pos, side int) (Rect2, bool) {
	c := OnApp(app, func() (c coords) { c.box, c.ok = s.CoordsAtPos(pos, side); return })
	return c.box, c.ok
}

// PageCoordsIn is s.PageCoordsAtPos on app's goroutine.
func PageCoordsIn(app *nsgotest.App, s *Session, pos, side int) (Rect2, bool) {
	c := OnApp(app, func() (c coords) { c.box, c.ok = s.PageCoordsAtPos(pos, side); return })
	return c.box, c.ok
}

// PosIn is s.PosAtCoords on app's goroutine.
func PosIn(app *nsgotest.App, s *Session, x, y float64) (int, bool) {
	p := OnApp(app, func() (p position) { p.pos, p.ok = s.PosAtCoords(x, y); return })
	return p.pos, p.ok
}

// PagePosIn is s.PosAtPageCoords on app's goroutine.
func PagePosIn(app *nsgotest.App, s *Session, x, y float64) (int, bool) {
	p := OnApp(app, func() (p position) { p.pos, p.ok = s.PosAtPageCoords(x, y); return })
	return p.pos, p.ok
}
