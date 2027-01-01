package ui

import (
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// Adapt is how a subtree's controls adapt to the device and the window,
// each way on its own, off, automatic or on. Its zero value adapts in
// none: the same sizes, forms and looks on every device and at any size.
// An app chooses with SetAdapt.
type Adapt struct {
	// Touch gives controls the sizes of touch targets: buttons 40, 44
	// and 48 points tall, single-line fields as tall as a default button,
	// larger OTP cells and form rows, and a NumberInput's minus and plus.
	Touch TouchMode
	// Compact gives controls the forms of a small window: dialogs, menus,
	// context menus and dropdowns as sheets from the bottom, and a
	// CommandDialog of no fixed width.
	Compact CompactMode
	// System gives controls the platform's own: a Switch is macOS's, iOS's or Android's (core.SystemSwitch), and on iOS a Button, an IconButton, a Menu, a ContextMenu, a Select, segmented Tabs, a Progress, a Meter and a Spinner are UIKit's, of Liquid Glass from iOS 26, a FormList with its FormSections and FormRows is UIKit's table, and a FormSection elsewhere has the measures and type of the system's inset grouped lists. One that asks for what UIKit's lacks, as each says, keeps ui's look.
	System SystemMode
}

// TouchMode is when Adapt.Touch's sizes apply.
type TouchMode uint8

const (
	// TouchOff never takes touch sizes.
	TouchOff TouchMode = iota
	// TouchAuto takes them where Touch reports a touch device, a phone's
	// browser included.
	TouchAuto
	// TouchOn takes them on every device, such as a touch kiosk.
	TouchOn
)

// CompactMode is when Adapt.Compact's forms apply.
type CompactMode uint8

const (
	// CompactOff never takes a small window's forms.
	CompactOff CompactMode = iota
	// CompactAuto takes them while the window is narrower than
	// CompactWidth, and leaves them as it widens.
	CompactAuto
	// CompactOn takes them at any size, such as sheets on a desktop.
	CompactOn
)

// SystemMode is when Adapt.System's platform controls apply.
type SystemMode uint8

const (
	// SystemOff keeps ui's own look everywhere.
	SystemOff SystemMode = iota
	// SystemAuto takes the platform's controls on Apple's platforms, macOS
	// and iOS, whose apps look their system's.
	SystemAuto
	// SystemOn takes them wherever the platform has them, Android's
	// Material 3 switch included.
	SystemOn
)

// CompactWidth is the window's width below which CompactAuto takes a
// small window's forms.
const CompactWidth core.Points = 600

type envCompactMemo struct {
	scope  *core.Scope
	narrow *core.Memo[bool]
	refs   int
}

type adaptState struct {
	adapt  Adapt
	owner  *core.Scope
	env    *core.Env
	narrow *core.Memo[bool]
	byEnv  map[*core.Env]*envCompactMemo
}

// adaptKey holds the Adapt SetAdapt gave a subtree along with its shared
// CompactAuto narrow-window memo.
var adaptKey = core.NewKey[*adaptState]("ui.adapt", nil)

// SetAdapt gives cx and everything it builds from now on a: called at the
// app's root it is the app's, and a deeper call wins for its subtree. To
// change one way alone, change AdaptOf's.
func SetAdapt(cx *core.Scope, a Adapt) {
	s := &adaptState{adapt: a}
	if a.Compact == CompactAuto {
		s.owner = cx.Child()
		s.env = s.owner.Env()
	}
	adaptKey.Provide(cx, s)
}

// AdaptOf is the Adapt of cx's subtree: the nearest SetAdapt's, else the
// zero value.
func AdaptOf(cx *core.Scope) Adapt {
	if s := adaptKey.Use(cx); s != nil {
		return s.adapt
	}
	return Adapt{}
}

func (s *adaptState) narrowFor(cx *core.Scope, env *core.Env) *core.Memo[bool] {
	if s.owner == nil || s.owner.Disposed() {
		return core.NewMemo(cx, func() bool { return env.Window().Width < CompactWidth })
	}
	if env == s.env {
		if s.narrow == nil {
			s.owner.Run(func() {
				s.narrow = core.NewMemo(s.owner, func() bool { return env.Window().Width < CompactWidth })
			})
			if s.narrow == nil {
				return core.NewMemo(cx, func() bool { return env.Window().Width < CompactWidth })
			}
		}
		return s.narrow
	}
	entry := s.byEnv[env]
	if entry == nil {
		var scope *core.Scope
		var narrow *core.Memo[bool]
		s.owner.Run(func() {
			scope = s.owner.Child()
		})
		if scope != nil {
			scope.Run(func() {
				narrow = core.NewMemo(scope, func() bool { return env.Window().Width < CompactWidth })
			})
		}
		if scope == nil || narrow == nil {
			if scope != nil {
				scope.Dispose()
			}
			return core.NewMemo(cx, func() bool { return env.Window().Width < CompactWidth })
		}
		entry = &envCompactMemo{scope: scope, narrow: narrow}
		if s.byEnv == nil {
			s.byEnv = make(map[*core.Env]*envCompactMemo)
		}
		s.byEnv[env] = entry
	}
	entry.refs++
	cx.Cleanup(func() {
		entry.refs--
		if entry.refs == 0 {
			if s.byEnv[env] == entry {
				delete(s.byEnv, env)
			}
			entry.scope.Dispose()
		}
	})
	return entry.narrow
}

// touchForm reports whether cx's controls take the sizes of touch targets.
func touchForm(cx *core.Scope) bool {
	switch AdaptOf(cx).Touch {
	case TouchOn:
		return true
	case TouchAuto:
		return Touch(cx)
	}
	return false
}

// systemControls reports whether cx's controls take the platform's own
// look, where it has one.
func systemControls(cx *core.Scope) bool {
	switch AdaptOf(cx).System {
	case SystemOn:
		return true
	case SystemAuto:
		os := core.Untracked(cx, cx.Env().OS)
		return os == core.OSMacOS || os == core.OSIOS
	}
	return false
}

// compactForms builds a control in the forms of a small window or not, as
// Adapt.Compact says: with CompactAuto again as the window crosses
// CompactWidth, what build made mounting untracked.
func compactForms(cx *core.Scope, build func(cx *core.Scope, compact bool) core.Node) core.Node {
	s := adaptKey.Use(cx)
	if s == nil {
		return build(cx, false)
	}
	switch s.adapt.Compact {
	case CompactOn:
		return build(cx, true)
	case CompactAuto:
		narrow := s.narrowFor(cx, cx.Env())
		return core.Dynamic(func(cx *core.Scope) core.Node {
			compact := narrow.Get()
			return core.Func(func(cx *core.Scope) core.Node { return build(cx, compact) })
		})
	}
	return build(cx, false)
}

// presentation is how a menu or a dropdown opens: as a sheet in a small
// window's forms, else as a popup.
func presentation(compact bool) base.Presentation {
	if compact {
		return base.PresentSheet
	}
	return base.PresentPopup
}

// fieldHeight is a single-line field's height: the default button's, so
// the two line up at either size.
func fieldHeight(cx *core.Scope) core.Points { return SizeDefault.heightFor(touchForm(cx)) }
