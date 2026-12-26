package android_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/android"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestBackgroundControlNeedsHost(t *testing.T) {
	if android.BackgroundControlSupported() {
		t.Error("BackgroundControlSupported is true without a host")
	}
	if _, err := android.BackgroundStatusOf(""); !errors.Is(err, android.ErrBackgroundControlUnavailable) {
		t.Errorf("BackgroundStatusOf without host: %v", err)
	}
	if err := android.OpenBackgroundSettings(android.BackgroundSettingsBattery, ""); !errors.Is(err, android.ErrBackgroundControlUnavailable) {
		t.Errorf("OpenBackgroundSettings without host: %v", err)
	}
}

func TestBackgroundControlStatusAndOpen(t *testing.T) {
	self := android.BackgroundStatus{
		IgnoringBatteryOptimizations: false,
		BackgroundRestricted:         true,
		StandbyBucket:                android.StandbyBucketRare,
	}
	ntfy := android.BackgroundStatus{IgnoringBatteryOptimizations: true}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return core.View{} },
		nsgotest.AndroidBackgroundControl(self, map[string]android.BackgroundStatus{"io.heckel.ntfy": ntfy}))

	if !android.BackgroundControlSupported() {
		t.Fatal("BackgroundControlSupported is false with nsgotest.AndroidBackgroundControl")
	}
	if got, err := android.BackgroundStatusOf(""); err != nil || got != self {
		t.Fatalf("self status = %+v, %v; want %+v", got, err, self)
	}
	if got, err := android.BackgroundStatusOf("io.heckel.ntfy"); err != nil || got != ntfy {
		t.Fatalf("ntfy status = %+v, %v; want %+v", got, err, ntfy)
	}
	if err := android.OpenBackgroundSettings("invalid", ""); err == nil {
		t.Fatal("OpenBackgroundSettings accepted invalid target")
	}
	for _, call := range []nsgotest.AndroidBackgroundSettingsOpen{
		{Target: android.BackgroundSettingsBattery, PackageID: ""},
		{Target: android.BackgroundSettingsAutoStart, PackageID: ""},
		{Target: android.BackgroundSettingsApp, PackageID: "io.heckel.ntfy"},
	} {
		if err := android.OpenBackgroundSettings(call.Target, call.PackageID); err != nil {
			t.Fatalf("OpenBackgroundSettings(%+v): %v", call, err)
		}
	}
	want := []nsgotest.AndroidBackgroundSettingsOpen{
		{Target: android.BackgroundSettingsBattery, PackageID: ""},
		{Target: android.BackgroundSettingsAutoStart, PackageID: ""},
		{Target: android.BackgroundSettingsApp, PackageID: "io.heckel.ntfy"},
	}
	if got := app.OpenedAndroidBackgroundSettings(); !slices.Equal(got, want) {
		t.Fatalf("opened = %+v, want %+v", got, want)
	}
}
