package driver

import (
	"errors"
	"sync"
	"sync/atomic"
)

// ErrAndroidBackgroundControlUnavailable reports that Android background
// restriction status and settings controls are unavailable on this platform or
// runtime.
var ErrAndroidBackgroundControlUnavailable = errors.New("android background control is unavailable")

// AndroidBackgroundStatus is android.BackgroundStatus.
type AndroidBackgroundStatus struct {
	IgnoringBatteryOptimizations bool `json:"ignoring_battery_optimizations"`
	BackgroundRestricted         bool `json:"background_restricted"`
	StandbyBucket                int  `json:"standby_bucket"`
}

// AndroidBackgroundControlHost reaches Android's battery/background restriction
// APIs and OEM/app settings pages.
type AndroidBackgroundControlHost struct {
	Status       func(packageID string) (AndroidBackgroundStatus, error)
	OpenSettings func(target, packageID string) error
}

var androidBgControl struct {
	sync.Mutex
	host *AndroidBackgroundControlHost
}

var androidBgControlTest atomic.Pointer[AndroidBackgroundControlHost]

// ConnectAndroidBackgroundControl installs the platform's Android background
// control host, nil to disconnect it.
func ConnectAndroidBackgroundControl(h *AndroidBackgroundControlHost) {
	androidBgControl.Lock()
	androidBgControl.host = h
	androidBgControl.Unlock()
}

// ConnectAndroidBackgroundControlTest installs a test's Android background
// control host until the returned function disconnects it.
func ConnectAndroidBackgroundControlTest(h *AndroidBackgroundControlHost) (func(), bool) {
	if !androidBgControlTest.CompareAndSwap(nil, h) {
		return nil, false
	}
	return func() { androidBgControlTest.CompareAndSwap(h, nil) }, true
}

// CurrentAndroidBackgroundControlHost returns the test host if installed, else
// the platform's, or nil.
func CurrentAndroidBackgroundControlHost() *AndroidBackgroundControlHost {
	if h := androidBgControlTest.Load(); h != nil {
		return h
	}
	androidBgControl.Lock()
	defer androidBgControl.Unlock()
	return androidBgControl.host
}
