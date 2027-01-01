//go:build darwin && !ios

package macos

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/desktop/locales"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPrivacyPanes(t *testing.T) {
	dragPanes := []string{
		driver.PermissionAccessibility, driver.PermissionScreenRecording, driver.PermissionInputMonitoring,
		driver.PermissionFullDiskAccess, driver.PermissionAppManagement, driver.PermissionDeveloperTools,
		driver.PermissionBluetooth, driver.PermissionMediaLibrary,
	}
	noDragPanes := []string{
		driver.PermissionAutomation, driver.PermissionAutomation + ":com.apple.finder",
		driver.PermissionMicrophone, driver.PermissionCamera, driver.PermissionContacts,
		driver.PermissionCalendars, driver.PermissionReminders, driver.PermissionPhotos,
		driver.PermissionLocation, driver.PermissionBackgroundLocation, driver.PermissionNotifications,
		driver.PermissionLocalNetwork, driver.PermissionTracking,
	}
	for _, name := range append(slices.Clone(dragPanes), noDragPanes...) {
		if privacySettingsURL(name) == "" {
			t.Errorf("%s has no pane", name)
		}
		want := slices.Contains(dragPanes, name)
		if takesDrag(name) != want {
			t.Errorf("%s takes a drag: %v, want %v", name, !want, want)
		}
	}
	if got := privacySettingsURL(driver.PermissionAccessibility); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility" {
		t.Errorf("accessibility's pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionAutomation + ":com.apple.finder"); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_Automation" {
		t.Errorf("automation target pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionContacts); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_Contacts" {
		t.Errorf("contacts pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionPhotos); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_Photos" {
		t.Errorf("photos pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionLocation); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_LocationServices" {
		t.Errorf("location pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionLocalNetwork); got != "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork" {
		t.Errorf("local network pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionTracking); got != "x-apple.systempreferences:com.apple.preference.security?Privacy" {
		t.Errorf("tracking pane: %s", got)
	}
	if got := privacySettingsURL(driver.PermissionNotifications); got != "x-apple.systempreferences:com.apple.preference.notifications" {
		t.Errorf("notifications pane: %s", got)
	}
	if privacySettingsURL("nope") != "" {
		t.Error("an unknown key has a pane")
	}
	if !guidePermissionAllowed(driver.PermissionGranted) || !guidePermissionAllowed(driver.PermissionLimited) || guidePermissionAllowed(driver.PermissionDenied) {
		t.Error("guidePermissionAllowed did not accept granted and limited only")
	}
	if got := appDisplayName("/Applications/My App.app/"); got != "My App" {
		t.Errorf("app name %q", got)
	}
}

// Sensor panes stay navigable even when the sensor provider is unavailable.
func TestSensorPrivacyPanes(t *testing.T) {
	for _, tc := range []struct{ name, anchor string }{
		{driver.PermissionLocation, "Privacy_LocationServices"},
		{driver.PermissionBackgroundLocation, "Privacy_LocationServices"},
		{driver.PermissionMotion, "Privacy_Motion"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := "x-apple.systempreferences:com.apple.preference.security?" + tc.anchor
			if got := privacySettingsURL(tc.name); got != want {
				t.Fatalf("pane = %q, want %q", got, want)
			}
			if takesDrag(tc.name) {
				t.Error("sensor pane must list apps that requested access, without a drag")
			}
		})
	}
}

// TestGuideStyleByMacOSVersion checks PermissionFlow's macOS 27.3 change: the panes that took a dragged app show picker instructions from 27.3, and earlier versions keep the drag card.
func TestGuideStyleByMacOSVersion(t *testing.T) {
	panes := []string{
		driver.PermissionAccessibility, driver.PermissionScreenRecording, driver.PermissionInputMonitoring,
		driver.PermissionFullDiskAccess, driver.PermissionAppManagement, driver.PermissionDeveloperTools,
		driver.PermissionBluetooth, driver.PermissionMediaLibrary,
	}
	before := driver.OSVersion{Major: 27, Minor: 2}
	from := driver.OSVersion{Major: 27, Minor: 3}
	later := driver.OSVersion{Major: 28}
	for _, name := range panes {
		if got := guideStyleFor(name, before); got != guideDrag {
			t.Errorf("%s on macOS %s: style = %v, want drag", name, before, got)
		}
		if got := guideStyleFor(name, from); got != guidePicker {
			t.Errorf("%s on macOS %s: style = %v, want picker", name, from, got)
		}
		if got := guideStyleFor(name, later); got != guidePicker {
			t.Errorf("%s on macOS %s: style = %v, want picker", name, later, got)
		}
	}
	for _, name := range []string{driver.PermissionCamera, driver.PermissionMicrophone, driver.PermissionPhotos} {
		for _, version := range []driver.OSVersion{before, from} {
			if got := guideStyleFor(name, version); got != guideNone {
				t.Errorf("%s on macOS %s: style = %v, want none", name, version, got)
			}
		}
	}
}

// TestPaneTitlesByMacOSVersion checks the names System Settings gives the Accessibility pane, which changed again on macOS 27.3.
func TestPaneTitlesByMacOSVersion(t *testing.T) {
	msgs := locales.In("en")
	for _, tc := range []struct {
		version driver.OSVersion
		want    string
	}{
		{driver.OSVersion{Major: 26, Minor: 4}, "Accessibility"},
		{driver.OSVersion{Major: 27}, "Device Control and Data Access"},
		{driver.OSVersion{Major: 27, Minor: 2}, "Device Control and Data Access"},
		{driver.OSVersion{Major: 27, Minor: 3}, "System & App Protection Override"},
		{driver.OSVersion{Major: 28}, "System & App Protection Override"},
	} {
		if got := paneTitle(msgs, driver.PermissionAccessibility, tc.version); got != tc.want {
			t.Errorf("accessibility title on macOS %s = %q, want %q", tc.version, got, tc.want)
		}
	}
	if got := paneTitle(msgs, driver.PermissionScreenRecording, driver.OSVersion{Major: 14}); got != "Screen Recording" {
		t.Errorf("screen recording title on macOS 14 = %q", got)
	}
	if got := paneTitle(msgs, driver.PermissionScreenRecording, driver.OSVersion{Major: 15}); got != "Screen & System Audio Recording" {
		t.Errorf("screen recording title on macOS 15 = %q", got)
	}
	if got := paneTitle(msgs, driver.PermissionCamera, driver.OSVersion{Major: 27, Minor: 3}); got != "" {
		t.Errorf("camera title = %q, want none", got)
	}
}

// TestPickerGuideSteps checks each pane that shows picker guidance on macOS 27.3 has its own words, with the app named by guideAppMarker, and that Full Disk Access, whose link stops a page early, names both clicks in order.
func TestPickerGuideSteps(t *testing.T) {
	msgs := locales.In("en")
	want := map[string][]string{
		driver.PermissionAccessibility:   {"Click + in System & App Protection Override. Select " + guideAppMarker + " under Recently Requested or click Choose App…"},
		driver.PermissionAppManagement:   {"Turn on " + guideAppMarker + " in App Management. If it’s missing, click + to add it."},
		driver.PermissionBluetooth:       {"Turn on " + guideAppMarker + " in Bluetooth. If it’s missing, click + to add it."},
		driver.PermissionDeveloperTools:  {"Turn on " + guideAppMarker + " in Developer Tools. If it’s missing, click + to add it."},
		driver.PermissionFullDiskAccess:  {"Click " + guidePermissionMarker + ".", "Click + and choose " + guideAppMarker + "."},
		driver.PermissionInputMonitoring: {"Turn on " + guideAppMarker + " in Input Monitoring. If it’s missing, click + to add it."},
		driver.PermissionMediaLibrary:    {"Turn on " + guideAppMarker + " in Media & Apple Music. If it’s missing, click + to add it."},
		driver.PermissionScreenRecording: {"For screen recording, turn on " + guideAppMarker + " in the upper list. Use the upper + to add it."},
	}
	for name, steps := range want {
		if got := pickerGuideSteps(msgs, name); !slices.Equal(got, steps) {
			t.Errorf("picker guide for %s = %q, want %q", name, got, steps)
		}
		if runs := splitRuns(steps[len(steps)-1], runMarker{guideAppMarker, "MyApp"}); len(runs) != 3 || !runs[1].bold || runs[1].text != "MyApp" {
			t.Errorf("picker guide runs for %s = %+v", name, runs)
		}
	}
	for _, name := range []string{driver.PermissionCamera, driver.PermissionMicrophone, driver.PermissionPhotos} {
		if got := pickerGuideSteps(msgs, name); got != nil {
			t.Errorf("picker guide for %s = %q, want none", name, got)
		}
	}
}

func TestSplitRuns(t *testing.T) {
	app, permission := runMarker{guideAppMarker, "Notes"}, runMarker{guidePermissionMarker, "Accessibility"}
	got := splitRuns("Drag "+guideAppMarker+" to the list above to allow "+guidePermissionMarker+".", app, permission)
	want := []textRun{{"Drag ", false}, {"Notes", true}, {" to the list above to allow ", false}, {"Accessibility", true}, {".", false}}
	if !slices.Equal(got, want) {
		t.Errorf("runs %+v", got)
	}
	// A translation may name the permission first.
	got = splitRuns(guidePermissionMarker+"：拖移"+guideAppMarker, app, permission)
	want = []textRun{{"Accessibility", true}, {"：拖移", false}, {"Notes", true}}
	if !slices.Equal(got, want) {
		t.Errorf("reordered runs %+v", got)
	}
}

func TestGuideFrame(t *testing.T) {
	screen := guideRect{0, 0, 1440, 875}
	// Under the window, lined up with its pane.
	settings := guideRect{200, 300, 715, 500}
	if got := guideFrame(settings, screen, 100); got != (guideRect{430, 200, 485, 100}) {
		t.Errorf("under the window: %+v", got)
	}
	// Kept off the screen's right edge.
	settings = guideRect{1000, 300, 715, 500}
	if got := guideFrame(settings, screen, 100); got.maxX() != screen.maxX()-screenInset {
		t.Errorf("at the right edge: %+v", got)
	}
	// Over the window's bottom when no room is under it.
	settings = guideRect{200, 20, 715, 500}
	if got := guideFrame(settings, screen, 100); got.Y != screenInset {
		t.Errorf("at the bottom: %+v", got)
	}
	// Never narrower than its least width.
	if w := guideWidth(guideRect{0, 0, 400, 400}, screen); w != guideMinWidth {
		t.Errorf("narrow window: width %v", w)
	}
	if got := flipRect(guideRect{10, 20, 100, 50}, 900); got != (guideRect{10, 830, 100, 50}) {
		t.Errorf("flipped %+v", got)
	}
}

func TestScreenOfAndSettingsWindow(t *testing.T) {
	left, right := guideRect{0, 0, 1440, 900}, guideRect{1440, 0, 1920, 1080}
	if got := screenOf(guideRect{1300, 100, 600, 400}, []guideRect{left, right}); got != right {
		t.Errorf("screen %+v", got)
	}
	if got := screenOf(guideRect{-5000, 0, 10, 10}, []guideRect{left, right}); got != left {
		t.Errorf("off every screen: %+v", got)
	}
	main := guideRect{100, 100, 715, 600}
	got, ok := mainSettingsWindow([]settingsWindow{
		{bounds: guideRect{0, 0, 200, 100}, alpha: 1},
		{bounds: main, alpha: 1},
		{bounds: guideRect{0, 0, 2000, 2000}, layer: 25, alpha: 1},
		{bounds: guideRect{0, 0, 1000, 800}, alpha: 0},
	})
	if !ok || got != main {
		t.Errorf("settings window %+v %v", got, ok)
	}
	if _, ok := mainSettingsWindow(nil); ok {
		t.Error("a window without any")
	}
}

// TestGuideFollow checks the panel stays through the moment System Settings' window is missing as it changes panes, and goes once the window is closed, minimized or in another space, or another app is in front.
func TestGuideFollow(t *testing.T) {
	at, moved := guideRect{386, 33, 740, 949}, guideRect{100, 33, 740, 949}
	var f guideFollow
	step := func(name string, frame guideRect, ok, front, show, changed bool) {
		t.Helper()
		if s, c := f.next(frame, ok, front); s != show || c != changed {
			t.Errorf("%s: show %v, changed %v; want %v, %v", name, s, c, show, changed)
		}
	}
	step("no window yet", guideRect{}, false, true, false, false)
	step("opened", at, true, true, true, true)
	step("still", at, true, true, true, false)
	step("moved", moved, true, true, true, true)
	for range guideMisses - 1 {
		step("missing for a moment", guideRect{}, false, true, true, false)
	}
	step("back", moved, true, true, true, false)
	for range guideMisses - 1 {
		step("missing again", guideRect{}, false, true, true, false)
	}
	step("gone", guideRect{}, false, true, false, true)
	step("still gone", guideRect{}, false, true, false, false)
	step("shown again where it was", moved, true, true, true, true)
	step("another space's app in front", guideRect{}, false, false, false, true)
	step("another app in front of it", at, true, false, false, true)
	step("in front again", at, true, true, true, true)
}
