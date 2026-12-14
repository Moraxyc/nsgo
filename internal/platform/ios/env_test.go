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
	}

	var tv driver.Environment
	tv.OS = driver.OSIOS
	tv.Idiom = driver.IdiomTV
	applyCapabilities(&tv, driver.IdiomTV, allProbed)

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
	if tv.CustomCursor || tv.CanSendInput {
		t.Errorf("tvOS: CustomCursor=%v CanSendInput=%v, want false, false", tv.CustomCursor, tv.CanSendInput)
	}

	var phone driver.Environment
	phone.OS = driver.OSIOS
	phone.OSVersion = driver.OSVersion{Major: 17, Minor: 0}
	phone.Idiom = driver.IdiomPhone
	applyCapabilities(&phone, driver.IdiomPhone, allProbed)

	if !phone.Speech || !phone.Speak || !phone.Audio || !phone.Camera || !phone.ScanCode ||
		!phone.HasWebView || !phone.HasIsolatedWebDataStore || !phone.SignInWithApple || !phone.Purchases || !phone.AgeRange || !phone.ScheduledNotifications || !phone.NotificationIcon || !phone.NotificationImage ||
		!phone.GPU || !phone.AudioPlaybackControls || !phone.NowPlaying || !phone.CanSendInput {
		t.Errorf("iOS phone capabilities = %+v, want all probed iOS capabilities true", phone)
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
