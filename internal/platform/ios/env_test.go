package ios

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestApplyCapabilitiesTVOSAndIOS(t *testing.T) {
	allProbed := capabilities{
		speech:        true,
		speak:         true,
		audio:         true,
		camera:        true,
		signInApple:   true,
		purchases:     true,
		ageRange:      true,
		notifications: true,
		gpu:           true,
		canvasShaders: true,
	}

	var tv driver.Environment
	tv.OS = driver.OSIOS
	tv.Idiom = driver.IdiomTV
	applyCapabilities(&tv, driver.IdiomTV, allProbed)

	if !tv.TreeOrder {
		t.Error("tvOS: TreeOrder = false, want true")
	}
	if tv.Speech {
		t.Error("tvOS: Speech = true, want false (tvOS has no Speech framework)")
	}
	if !tv.Speak {
		t.Error("tvOS: Speak = false, want true")
	}
	if tv.Audio {
		t.Error("tvOS: Audio = true, want false (tvOS audio is not enabled yet)")
	}
	if tv.Camera {
		t.Error("tvOS: Camera = true, want false")
	}
	if tv.ScanCode {
		t.Error("tvOS: ScanCode = true, want false")
	}
	if !tv.ClipboardWriteResult {
		t.Error("tvOS: ClipboardWriteResult = false, want true (it refuses every write, having no pasteboard)")
	}
	if tv.HasWebView {
		t.Error("tvOS: HasWebView = true, want false (tvOS has no WebKit)")
	}
	if tv.HasIsolatedWebDataStore || tv.WebViewCapabilities != (driver.WebViewCapabilities{}) {
		t.Errorf("tvOS: web capabilities = (isolated=%v, %+v), want all false", tv.HasIsolatedWebDataStore, tv.WebViewCapabilities)
	}
	if !tv.SignInWithApple {
		t.Error("tvOS: SignInWithApple = false, want true")
	}
	if !tv.Purchases {
		t.Error("tvOS: Purchases = false, want true")
	}
	if tv.AgeRange {
		t.Error("tvOS: AgeRange = true, want false (tvOS has no DeclaredAgeRange)")
	}
	if tv.ScheduledNotifications || tv.NotificationIcon || tv.NotificationImage {
		t.Errorf("tvOS: ScheduledNotifications=%v NotificationIcon=%v NotificationImage=%v, want false, false, false", tv.ScheduledNotifications, tv.NotificationIcon, tv.NotificationImage)
	}
	if !tv.NowPlaying {
		t.Error("tvOS: NowPlaying = false, want true")
	}
	if tv.GPU || tv.AudioPlaybackControls {
		t.Errorf("tvOS: GPU=%v AudioPlaybackControls=%v, want false, false", tv.GPU, tv.AudioPlaybackControls)
	}
	if !tv.CanvasShaders {
		t.Error("tvOS: CanvasShaders = false, want true (canvases shade through Metal)")
	}
	if tv.CustomCursor || tv.CanSendInput {
		t.Errorf("tvOS: CustomCursor=%v CanSendInput=%v, want false, false", tv.CustomCursor, tv.CanSendInput)
	}

	var phone driver.Environment
	phone.OS = driver.OSIOS
	phone.OSVersion = driver.OSVersion{Major: 17, Minor: 0}
	phone.Idiom = driver.IdiomPhone
	applyCapabilities(&phone, driver.IdiomPhone, allProbed)

	if !phone.TreeOrder || !phone.Speech || !phone.Speak || !phone.Audio || !phone.Camera || !phone.ScanCode ||
		!phone.HasWebView || !phone.HasIsolatedWebDataStore || !phone.SignInWithApple || !phone.Purchases || !phone.AgeRange || !phone.ScheduledNotifications || !phone.NotificationIcon || !phone.NotificationImage ||
		!phone.GPU || !phone.AudioPlaybackControls || !phone.NowPlaying || phone.CanSendInput {
		t.Errorf("iOS phone capabilities = %+v, want all probed iOS capabilities true", phone)
	}
	if phone.ClipboardWriteResult {
		t.Error("iOS phone: ClipboardWriteResult = true, want false (UIPasteboard does not say whether it took a write)")
	}
	wantFullWeb := driver.WebViewCapabilities{
		IsolatedDataStore:    true,
		FilterNavigation:     true,
		RestrictSubresources: true,
		HandleSchemes:        true,
		Proxy:                true,
	}
	if phone.WebViewCapabilities != wantFullWeb {
		t.Errorf("iOS 17 WebViewCapabilities = %+v, want %+v", phone.WebViewCapabilities, wantFullWeb)
	}

	var oldPhone driver.Environment
	oldPhone.OS = driver.OSIOS
	oldPhone.OSVersion = driver.OSVersion{Major: 16, Minor: 6}
	oldPhone.Idiom = driver.IdiomPhone
	applyCapabilities(&oldPhone, driver.IdiomPhone, allProbed)
	if oldPhone.HasIsolatedWebDataStore || oldPhone.WebViewCapabilities.IsolatedDataStore || oldPhone.WebViewCapabilities.Proxy {
		t.Errorf("iOS 16 should not report IsolatedDataStore or Proxy: flag=%v caps=%+v",
			oldPhone.HasIsolatedWebDataStore, oldPhone.WebViewCapabilities)
	}
	if !oldPhone.WebViewCapabilities.FilterNavigation || !oldPhone.WebViewCapabilities.RestrictSubresources || !oldPhone.WebViewCapabilities.HandleSchemes {
		t.Errorf("iOS 16 missing baseline WebView capabilities: %+v", oldPhone.WebViewCapabilities)
	}
	if phone.CustomCursor {
		t.Error("iOS phone: CustomCursor = true, want false")
	}
	if phone.HardwareKeyboard {
		t.Error("iOS phone without keyboard: HardwareKeyboard = true, want false")
	}

	var pad driver.Environment
	pad.OS = driver.OSIOS
	pad.Idiom = driver.IdiomTablet
	withKB := allProbed
	withKB.hardwareKeyboard = true
	applyCapabilities(&pad, driver.IdiomTablet, withKB)
	if !pad.HardwareKeyboard {
		t.Error("iPad with keyboard: HardwareKeyboard = false, want true")
	}
	applyCapabilities(&pad, driver.IdiomTablet, allProbed)
	if pad.HardwareKeyboard {
		t.Error("iPad after detach: HardwareKeyboard = true, want false")
	}

	var onMac driver.Environment
	onMac.OS = driver.OSIOS
	onMac.Idiom = driver.IdiomMac
	applyCapabilities(&onMac, driver.IdiomMac, allProbed)
	if !onMac.HardwareKeyboard {
		t.Error("IdiomMac: HardwareKeyboard = false, want true")
	}
}

func TestPublishedEnvironmentRetainsForegroundColorSchemeInBackground(t *testing.T) {
	lightActive := driver.Environment{Lifecycle: driver.LifecycleActive, Dark: false}
	darkBG := driver.Environment{Lifecycle: driver.LifecycleBackground, Dark: true}
	if got := publishedEnvironment(darkBG, lightActive, true); got.Dark {
		t.Error("background snapshot flipped Dark to true, want previous foreground false")
	}

	darkActive := driver.Environment{Lifecycle: driver.LifecycleActive, Dark: true}
	lightBG := driver.Environment{Lifecycle: driver.LifecycleBackground, Dark: false}
	if got := publishedEnvironment(lightBG, darkActive, true); !got.Dark {
		t.Error("background snapshot flipped Dark to false, want previous foreground true")
	}

	// Returning to foreground publishes the live trait collection again.
	if got := publishedEnvironment(darkActive, lightActive, true); !got.Dark {
		t.Error("foreground return did not publish live Dark = true")
	}
	// Before any prior environment is published, keep the live value.
	if got := publishedEnvironment(darkBG, driver.Environment{}, false); !got.Dark {
		t.Error("initial background environment should keep live Dark = true")
	}
}

func TestShouldAnchorActionSheetPopover(t *testing.T) {
	if shouldAnchorActionSheetPopover(driver.IdiomPhone) {
		t.Error("iPhone action sheet should not be anchored as a popover (iOS 26 hides Cancel)")
	}
	if !shouldAnchorActionSheetPopover(driver.IdiomTablet) {
		t.Error("iPad action sheet must be anchored as a popover")
	}
	if !shouldAnchorActionSheetPopover(driver.IdiomMac) {
		t.Error("Mac Catalyst action sheet must be anchored as a popover")
	}
}

func TestIOSFontScale(t *testing.T) {
	for _, tc := range []struct {
		name string
		size float64
		tv   bool
		want float32
	}{
		{"ios default", 17, false, 1},
		{"ios scaled", 34, false, 2},
		{"tvos default", 29, true, 1},
		{"tvos scaled", 38, true, float32(38.0 / 29.0)},
		{"non-positive falls back", 0, true, 1},
	} {
		if got := iosFontScale(tc.size, tc.tv); got != tc.want {
			t.Errorf("%s: iosFontScale(%v, %v) = %v, want %v", tc.name, tc.size, tc.tv, got, tc.want)
		}
	}
}
