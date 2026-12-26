// Package android exposes Android-specific platform controls that have no
// cross-platform equivalent, such as battery optimization exemption status,
// App Standby Bucket queries, and OEM auto-start / app settings shortcuts.
//
// The package builds on every platform so cross-platform apps and tests can
// reference it without build tags; outside Android (and without a test host),
// BackgroundControlSupported reports false and control calls return
// ErrBackgroundControlUnavailable.
//
// Experimental: package android is experimental and its API may change without
// a deprecation window (see api-stability.yaml).
package android

import (
	"errors"
	"fmt"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ErrBackgroundControlUnavailable reports that Android background restriction
// status and settings controls are unavailable on this platform or runtime.
var ErrBackgroundControlUnavailable = fmt.Errorf("nsgo/android: background control needs Android with background refresh or push enabled: %w", errors.ErrUnsupported)

// BackgroundStatus reports Android battery optimization and background
// restriction state.
type BackgroundStatus struct {
	// IgnoringBatteryOptimizations reports PowerManager.isIgnoringBatteryOptimizations
	// for the queried package (this app when packageID is empty).
	IgnoringBatteryOptimizations bool
	// BackgroundRestricted reports ActivityManager.isBackgroundRestricted (API 28+, self only).
	BackgroundRestricted bool
	// StandbyBucket is UsageStatsManager.getAppStandbyBucket (API 28+, self only; 0 when unknown).
	StandbyBucket int
}

// BackgroundSettingsTarget chooses which Android background settings page to open.
type BackgroundSettingsTarget string

const (
	// BackgroundSettingsBattery opens the battery optimization prompt or settings for this app.
	BackgroundSettingsBattery BackgroundSettingsTarget = "battery"
	// BackgroundSettingsAutoStart opens the OEM auto-start / background startup page, falling back to app details.
	BackgroundSettingsAutoStart BackgroundSettingsTarget = "autostart"
	// BackgroundSettingsApp opens Android's application details page for packageID (or this app if empty).
	BackgroundSettingsApp BackgroundSettingsTarget = "app"
)

// Android UsageStatsManager app standby buckets (API 28+).
const (
	StandbyBucketActive     = 10
	StandbyBucketWorkingSet = 20
	StandbyBucketFrequent   = 30
	StandbyBucketRare       = 40
	StandbyBucketRestricted = 45
)

// BackgroundControlSupported reports whether Android background status and
// settings controls are available.
func BackgroundControlSupported() bool { return driver.CurrentAndroidBackgroundControlHost() != nil }

// BackgroundStatusOf queries Android battery optimization and background
// restriction state for packageID (or this app when packageID is empty).
// Call off the engine goroutine.
func BackgroundStatusOf(packageID string) (BackgroundStatus, error) {
	host := driver.CurrentAndroidBackgroundControlHost()
	if host == nil || host.Status == nil {
		return BackgroundStatus{}, ErrBackgroundControlUnavailable
	}
	st, err := host.Status(packageID)
	if err != nil {
		return BackgroundStatus{}, bgControlError(err)
	}
	return BackgroundStatus(st), nil
}

// OpenBackgroundSettings opens an Android battery, OEM auto-start, or app
// details settings page for packageID (or this app when packageID is empty).
// Call off the engine goroutine.
func OpenBackgroundSettings(target BackgroundSettingsTarget, packageID string) error {
	host := driver.CurrentAndroidBackgroundControlHost()
	if host == nil || host.OpenSettings == nil {
		return ErrBackgroundControlUnavailable
	}
	switch target {
	case BackgroundSettingsBattery, BackgroundSettingsAutoStart, BackgroundSettingsApp:
	default:
		return fmt.Errorf("nsgo/android: unknown background settings target %q", target)
	}
	return bgControlError(host.OpenSettings(string(target), packageID))
}

func bgControlError(err error) error {
	if errors.Is(err, driver.ErrAndroidBackgroundControlUnavailable) {
		return ErrBackgroundControlUnavailable
	}
	return err
}
