package ios

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// keyboardRect is a CGRect in pure Go so the iOS keyboard inset state machine
// builds and tests on every host without UIKit.
type keyboardRect struct {
	X, Y, Width, Height float64
}

type keyboardPhase uint8

const (
	keyboardHidden keyboardPhase = iota
	keyboardTransitioning
	// keyboardShown tracks a docked keyboard even when it does not overlap this
	// surface's bounds (inset == 0), so a later surface resize reconciles it.
	keyboardShown
)

type keyboardState struct {
	phase keyboardPhase
	inset driver.Points
	until time.Duration
}

func (k keyboardState) height() driver.Points {
	if k.phase == keyboardHidden {
		return 0
	}
	return k.inset
}

func (k keyboardState) settle(guideInset func() driver.Points) keyboardState {
	if k.phase == keyboardHidden {
		return keyboardState{}
	}
	return keyboardState{phase: keyboardShown, inset: guideInset()}
}

func (k keyboardState) shouldReconcile(completed bool, now time.Duration) bool {
	if k.phase == keyboardHidden {
		return false
	}
	if !completed && k.phase == keyboardTransitioning && now < k.until {
		return false
	}
	return true
}

// keyboardTurn is a surface on its way to a new size, as when the screen turns. Until it is there UIKit reports keyboard frames and layout guides of the old size, frames partway and a hide for a keyboard that stays open, so only a docked keyboard that spans the new size counts, and the height reported last stands until one does.
type keyboardTurn struct {
	// id tells this turn from one that replaced it, and is 0 between turns.
	id            int
	width, height float64
	// held says a keyboard was passed over, in the turn or right before it, so the turn's end has to read where it came to rest.
	held bool
}

// takes reports whether frame, in a surface with bounds, is a docked keyboard at the size the surface turns to. Between turns every frame counts.
func (t keyboardTurn) takes(bounds, frame keyboardRect) bool {
	const slack = 1
	if t.id == 0 {
		return true
	}
	return frame.Height > 0 && math.Abs(bounds.Width-t.width) <= slack && math.Abs(bounds.Height-t.height) <= slack &&
		math.Abs(frame.X-bounds.X) <= slack && math.Abs(frame.Width-bounds.Width) <= slack &&
		math.Abs(frame.Y+frame.Height-bounds.Y-bounds.Height) <= slack
}

// keyboardInset returns the docked keyboard inset for a surface with bounds
// inside window, given the notification's end frame, animation duration,
// keyboardLayoutGuide layoutFrame, and safeAreaInsets.bottom. The second return
// value is false when the keyboard is hidden, off-window, or floating/undocked.
func keyboardInset(window, bounds, frame keyboardRect, duration time.Duration, guide keyboardRect, safeBottom float64) (driver.Points, bool) {
	// Judge visibility in the window, not in a potentially smaller surface.
	winMaxX, winMaxY := window.X+window.Width, window.Y+window.Height
	frameMaxX, frameMaxY := frame.X+frame.Width, frame.Y+frame.Height
	if frame.Width <= 0 || frame.Height <= 0 ||
		frame.X >= winMaxX || frameMaxX <= window.X ||
		frame.Y >= winMaxY || frameMaxY <= window.Y ||
		(frameMaxY < winMaxY && guide.Height <= safeBottom) {
		return 0, false
	}
	height := bottomOverlap(bounds, frame)
	// A keyboard that is there already, as after a turn or as a modal dismisses, comes with a zero-duration frame, which can omit its accessory or, on iOS 26, reach 4 points above it. It settles at the docked guide's height (keyboardState.settle), so that is its height from the start. Animated frames describe the target.
	if height > 0 && duration == 0 {
		if docked := dockedGuideInset(bounds, guide, safeBottom); docked > 0 {
			return docked, true
		}
	}
	return height, true
}

func dockedGuideInset(bounds, guide keyboardRect, safeBottom float64) driver.Points {
	if guide.Height > safeBottom {
		return bottomOverlap(bounds, guide)
	}
	return 0
}

func bottomOverlap(bounds, frame keyboardRect) driver.Points {
	boundsMaxX, boundsMaxY := bounds.X+bounds.Width, bounds.Y+bounds.Height
	if frame.X < boundsMaxX && frame.X+frame.Width > bounds.X {
		// UIKit can keep the old guide height when the surface shrinks.
		return driver.Points(min(max(boundsMaxY-frame.Y, 0), bounds.Height))
	}
	return 0
}

// mapKeyboardTraits converts UIKit UITextInputTraits and UIInputViewController
// flags into the driver's portable KeyboardTraits.
func mapKeyboardTraits(keyboardType, returnKeyType, autocapType, appearance int, secure, fullAccess, needsSwitch bool) driver.KeyboardTraits {
	var kind driver.KeyboardInputKind
	switch keyboardType {
	case 1: // UIKeyboardTypeASCIICapable
		kind = driver.KeyboardInputASCII
	case 2: // UIKeyboardTypeNumbersAndPunctuation
		kind = driver.KeyboardInputNumbersAndPunctuation
	case 3: // UIKeyboardTypeURL
		kind = driver.KeyboardInputURL
	case 4, 11: // UIKeyboardTypeNumberPad, UIKeyboardTypeASCIICapableNumberPad
		kind = driver.KeyboardInputNumberPad
	case 5: // UIKeyboardTypePhonePad
		kind = driver.KeyboardInputPhonePad
	case 7: // UIKeyboardTypeEmailAddress
		kind = driver.KeyboardInputEmail
	case 8: // UIKeyboardTypeDecimalPad
		kind = driver.KeyboardInputDecimalPad
	case 10: // UIKeyboardTypeWebSearch
		kind = driver.KeyboardInputWebSearch
	default:
		kind = driver.KeyboardInputDefault
	}

	var ret driver.KeyboardReturnKey
	switch returnKeyType {
	case 1: // UIReturnKeyGo
		ret = driver.KeyboardReturnGo
	case 3: // UIReturnKeyJoin
		ret = driver.KeyboardReturnJoin
	case 4: // UIReturnKeyNext
		ret = driver.KeyboardReturnNext
	case 5: // UIReturnKeyRoute
		ret = driver.KeyboardReturnRoute
	case 6: // UIReturnKeySearch
		ret = driver.KeyboardReturnSearch
	case 7: // UIReturnKeySend
		ret = driver.KeyboardReturnSend
	case 9: // UIReturnKeyDone
		ret = driver.KeyboardReturnDone
	case 11: // UIReturnKeyContinue
		ret = driver.KeyboardReturnContinue
	default:
		ret = driver.KeyboardReturnDefault
	}

	var autocap driver.KeyboardAutocapitalization
	switch autocapType {
	case 1: // UITextAutocapitalizationTypeWords
		autocap = driver.KeyboardAutocapWords
	case 2: // UITextAutocapitalizationTypeSentences
		autocap = driver.KeyboardAutocapSentences
	case 3: // UITextAutocapitalizationTypeAllCharacters
		autocap = driver.KeyboardAutocapAllCharacters
	default:
		autocap = driver.KeyboardAutocapNone
	}

	return driver.KeyboardTraits{
		Kind:                    kind,
		ReturnKey:               ret,
		Autocapitalization:      autocap,
		Secure:                  secure,
		DarkAppearance:          appearance == 1, // UIKeyboardAppearanceDark
		HasFullAccess:           fullAccess,
		NeedsInputModeSwitchKey: needsSwitch,
	}
}
