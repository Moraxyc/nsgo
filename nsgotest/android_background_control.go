package nsgotest

import (
	"maps"
	"slices"
	"sync"

	nsgoandroid "github.com/nsgo-dev/nsgo/android"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// AndroidBackgroundSettingsOpen records one android.OpenBackgroundSettings call.
type AndroidBackgroundSettingsOpen struct {
	Target    nsgoandroid.BackgroundSettingsTarget
	PackageID string
}

type androidBackgroundControlModel struct {
	mu       sync.Mutex
	statuses map[string]nsgoandroid.BackgroundStatus
	opened   []AndroidBackgroundSettingsOpen
	openErr  error
}

// AndroidBackgroundControl installs a test host for android.BackgroundStatusOf
// and android.OpenBackgroundSettings. self is the status returned for packageID "".
func AndroidBackgroundControl(self nsgoandroid.BackgroundStatus, byPackage ...map[string]nsgoandroid.BackgroundStatus) Option {
	return func(a *App) {
		m := map[string]nsgoandroid.BackgroundStatus{"": self}
		for _, extra := range byPackage {
			maps.Copy(m, extra)
		}
		a.androidBgControl = &androidBackgroundControlModel{statuses: m}
	}
}

func (m *androidBackgroundControlModel) connect(a *App) {
	a.t.Helper()
	disconnect, ok := driver.ConnectAndroidBackgroundControlTest(&driver.AndroidBackgroundControlHost{
		Status: func(packageID string) (driver.AndroidBackgroundStatus, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			return driver.AndroidBackgroundStatus(m.statuses[packageID]), nil
		},
		OpenSettings: func(target, packageID string) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.opened = append(m.opened, AndroidBackgroundSettingsOpen{
				Target:    nsgoandroid.BackgroundSettingsTarget(target),
				PackageID: packageID,
			})
			return m.openErr
		},
	})
	if !ok {
		a.t.Fatal("nsgotest: another app owns Android background control; run Android background control tests one at a time")
		return
	}
	a.t.Cleanup(disconnect)
}

// SetAndroidBackgroundStatus updates the status returned by android.BackgroundStatusOf(packageID).
func (a *App) SetAndroidBackgroundStatus(packageID string, st nsgoandroid.BackgroundStatus) {
	a.t.Helper()
	if a.androidBgControl == nil {
		a.t.Fatal("nsgotest: SetAndroidBackgroundStatus needs the AndroidBackgroundControl option")
		return
	}
	a.androidBgControl.mu.Lock()
	a.androidBgControl.statuses[packageID] = st
	a.androidBgControl.mu.Unlock()
}

// SetAndroidBackgroundSettingsError sets the error returned by android.OpenBackgroundSettings.
func (a *App) SetAndroidBackgroundSettingsError(err error) {
	a.t.Helper()
	if a.androidBgControl == nil {
		a.t.Fatal("nsgotest: SetAndroidBackgroundSettingsError needs the AndroidBackgroundControl option")
		return
	}
	a.androidBgControl.mu.Lock()
	a.androidBgControl.openErr = err
	a.androidBgControl.mu.Unlock()
}

// OpenedAndroidBackgroundSettings returns the android.OpenBackgroundSettings calls made so far.
func (a *App) OpenedAndroidBackgroundSettings() []AndroidBackgroundSettingsOpen {
	a.t.Helper()
	if a.androidBgControl == nil {
		a.t.Fatal("nsgotest: OpenedAndroidBackgroundSettings needs the AndroidBackgroundControl option")
		return nil
	}
	a.androidBgControl.mu.Lock()
	defer a.androidBgControl.mu.Unlock()
	return slices.Clone(a.androidBgControl.opened)
}
