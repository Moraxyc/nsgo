package ios

import "github.com/nsgo-dev/nsgo/internal/driver"

// This file builds on every system so tests can verify the iOS and tvOS environment capability contract without the UIKit runtime.

// capabilities are the platform capabilities probed on the device before idiom-specific gates apply. tvOS shares the iOS backend but has no WebKit, Speech framework, camera, code scanner, scheduled alert notifications or Stage-1 audio playback.
type capabilities struct {
	speech           bool
	speak            bool
	audio            bool
	camera           bool
	signInApple      bool
	purchases        bool
	ageRange         bool
	notifications    bool
	gpu              bool
	canvasShaders    bool
	hardwareKeyboard bool
}

// applyCapabilities sets the capability flags on env for idiom, gating out features tvOS does not provide or has not enabled yet so core.Env reports them accurately.
func applyCapabilities(env *driver.Environment, idiom driver.Idiom, c capabilities) {
	tv := idiom == driver.IdiomTV
	env.TreeOrder = true
	env.DiscoverServices = !tv
	env.Speech = !tv && c.speech
	env.Speak = c.speak
	env.Audio = !tv && c.audio // none on tvOS in the first stages (docs/architecture/audio.md)
	env.AudioSchedule = !tv && c.audio
	env.AudioPlaybackControls = !tv && c.audio
	env.NowPlaying = true
	// tvOS has no pasteboard, so it answers every write as refused; iOS's pasteboard does not say whether it took one.
	env.ClipboardWriteResult = tv
	env.GPU = !tv && c.gpu // tvOS waits for its own verification (docs/architecture/gpu.md)
	env.CanvasShaders = c.canvasShaders
	env.Camera = !tv && c.camera
	env.ScanCode = !tv && c.camera
	// UIKit acts on the touches the system made alone: a web view's tap recognizer given one of an app's own ends, but its action never runs, and WebKit takes no typed text or key for a field the user did not tap. sendWebInput waits for a way in.
	env.CanSendInput = false
	env.HasWebView = !tv
	if !tv {
		isolated := env.OSVersion.AtLeast(17, 0)
		env.HasIsolatedWebDataStore = isolated
		env.WebViewCapabilities = driver.WebViewCapabilities{
			IsolatedDataStore:    isolated,
			FilterNavigation:     true,
			RestrictSubresources: true,
			HandleSchemes:        true,
			Proxy:                isolated,
		}
	} else {
		env.HasIsolatedWebDataStore = false
		env.WebViewCapabilities = driver.WebViewCapabilities{}
	}
	env.SignInWithApple = c.signInApple
	env.Purchases = c.purchases
	env.AgeRange = !tv && c.ageRange
	// tvOS's center shows badges only.
	env.ScheduledNotifications = !tv && c.notifications
	env.NotificationActions = !tv && c.notifications
	env.NotificationReply = !tv && c.notifications
	env.NotificationSound = !tv && c.notifications
	env.NotificationIcon = !tv && c.notifications
	env.NotificationImage = !tv && c.notifications
	env.CustomCursor = false
	env.HardwareKeyboard = idiom == driver.IdiomMac || c.hardwareKeyboard
}

// publishedEnvironment retains the last foreground color scheme while
// backgrounded: UIKit samples both Light and Dark trait collections when
// taking app-switcher snapshots, and an asynchronous restyle could otherwise
// land after UIKit has already switched back.
func publishedEnvironment(env, previous driver.Environment, hasPrevious bool) driver.Environment {
	if env.Lifecycle == driver.LifecycleBackground && hasPrevious {
		env.Dark = previous.Dark
	}
	return env
}

// shouldAnchorActionSheetPopover reports whether an action sheet's
// UIPopoverPresentationController should be given a sourceView/sourceRect.
// On iPad and Mac an action sheet is a popover; on iPhone (iOS 26+) UIKit also
// exposes a popoverPresentationController on action sheets, and anchoring it
// turns the sheet into a popover that hides its cancel action.
func shouldAnchorActionSheetPopover(idiom driver.Idiom) bool {
	return idiom != driver.IdiomPhone
}

// packTint packs a tint's sRGB components from 0 to 1 into an opaque color. It is here, not in ios.go, so TestColorMathEmitsNoFusedMultiplyAdd can compile it without Xcode's SDK.
func packTint(r, g, b float64) driver.Color {
	// Rounded before the add, so arm64 cannot fuse the two and the channel matches amd64's (#6079).
	channel := func(c float64) uint32 { return uint32(float64(max(0, min(1, c))*255) + 0.5) }
	return driver.RGB(channel(r)<<16 | channel(g)<<8 | channel(b))
}

// iosFontScale converts UIFontTextStyleBody's point size to NSGo's text size
// multiplier: the default body style is 17 pt on iOS/iPadOS and 29 pt on tvOS.
func iosFontScale(bodyPointSize float64, isTV bool) float32 {
	if bodyPointSize <= 0 {
		return 1
	}
	base := 17.0
	if isTV {
		base = 29.0
	}
	return float32(bodyPointSize / base)
}
