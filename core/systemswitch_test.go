package core_test

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/mobile"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestSystemSwitchFollowsTheApp(t *testing.T) {
	for _, os := range []driver.OS{driver.OSMacOS, driver.OSIOS, driver.OSAndroid} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			on := core.NewSignal(cx, false)
			return core.SystemSwitch{Checked: on.Get, OnChange: on.Set, Size: "small", Label: "Wi-Fi", TestID: "switch"}
		}, nsgotest.Environment(driver.Environment{OS: os}))
		v := app.FindMounted("id:switch")
		if v.Component != driver.SwitchComponent || v.NativeProps["checked"] != false || v.NativeProps["size"] != "small" {
			t.Fatalf("%v: component %q, props %v", os, v.Component, v.NativeProps)
		}
		app.Emit("id:switch", "change", true)
		if got := app.FindMounted("id:switch").NativeProps["checked"]; got != true {
			t.Fatalf("%v: checked = %v after the user turned it on", os, got)
		}
	}
}

// The system's controls show the user's choice by themselves, so they have to go back when the app does not take it.
func TestSystemControlsGoBackToTheApp(t *testing.T) {
	stay := func() int { return 0 }
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		later := core.NewSignal(cx, false)
		return core.Group{
			core.SystemSwitch{Checked: func() bool { return false }, OnChange: func(bool) {}, TestID: "refused"},
			core.SystemSwitch{Checked: func() bool { return true }, TestID: "unheard"},
			core.SystemSwitch{Checked: later.Get, OnChange: func(on bool) { cx.AfterFunc(time.Second, func() { later.Set(on) }) }, TestID: "later"},
			core.SystemSegmented{Segments: func() []core.SystemSegment { return []core.SystemSegment{{Label: "Day"}, {Label: "Week"}} }, Selected: stay, OnChange: func(int) {}, TestID: "segments"},
			mobile.TabBar{Items: []mobile.TabBarItem{{Title: "Home"}, {Title: "New"}}, Selected: stay, OnChange: func(int) {}, TestID: "tabs"},
		}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSIOS}))
	shows := func(id, prop string, want any) {
		t.Helper()
		if got := app.FindMounted("id:" + id).NativeProps[prop]; got != want {
			t.Errorf("%s shows %v, want %v", id, got, want)
		}
	}
	for range 2 {
		app.Press("id:refused")
		shows("refused", "checked", false)
		app.Press("id:unheard")
		shows("unheard", "checked", true)
	}
	app.Press("id:later")
	shows("later", "checked", false)
	app.Advance(time.Second)
	shows("later", "checked", true)
	app.SelectTab("id:segments", 1)
	shows("segments", "selectedIndex", 0)
	app.SelectTab("id:tabs", 1)
	shows("tabs", "selectedIndex", float64(0))
}

func TestSystemSwitchShowsNothingElsewhere(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.SystemSwitch{TestID: "switch"}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSWindows}))
	if v := app.FindMounted("id:switch"); v.Component != "" {
		t.Fatalf("Windows mounted the component %q", v.Component)
	}
}

func TestSystemSwitchShowsNothingOnWatch(t *testing.T) {
	available := true
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		available = core.SystemSwitchAvailable(cx)
		return core.SystemSwitch{TestID: "switch"}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSIOS, Idiom: driver.IdiomWatch}))
	if available || app.FindMounted("id:switch").Component != "" {
		t.Fatalf("watchOS: available %v, mounted component %q", available, app.FindMounted("id:switch").Component)
	}
}

func TestSystemSwitchShowsNothingOnTV(t *testing.T) {
	available := true
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		available = core.SystemSwitchAvailable(cx)
		return core.SystemSwitch{TestID: "switch"}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSIOS, Idiom: driver.IdiomTV}))
	if available || app.FindMounted("id:switch").Component != "" {
		t.Fatalf("tvOS: available %v, mounted component %q", available, app.FindMounted("id:switch").Component)
	}
}

// A web build that runs as macOS or iOS has no UISwitch or NSSwitch to show.
func TestSystemSwitchShowsNothingSimulated(t *testing.T) {
	for _, os := range []driver.OS{driver.OSMacOS, driver.OSIOS} {
		available := true
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			available = core.SystemSwitchAvailable(cx)
			return core.SystemSwitch{TestID: "switch"}
		}, nsgotest.Environment(driver.Environment{OS: os, Simulated: true}))
		if v := app.FindMounted("id:switch"); available || v.Component != "" {
			t.Fatalf("%v: available %v, mounted the component %q", os, available, v.Component)
		}
	}
}

// Android's switch takes the palette's colors, so it matches the app's theme rather than the device's.
func TestSystemSwitchTakesThePalette(t *testing.T) {
	colors := testDynamicColors()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.SystemSwitch{TestID: "switch"}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSAndroid}))
	light := core.DefaultTheme().Light
	props := app.FindMounted("id:switch").NativeProps
	if props["track"] != float64(light.Accent) || props["thumb"] != float64(light.AccentText) || props["offTrack"] != float64(0) || props["offThumb"] != float64(0) {
		t.Fatalf("default theme's switch props %v", props)
	}

	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		theme := core.DefaultTheme()
		theme.Dynamic = true
		cx.SetTheme(theme)
		return core.SystemSwitch{TestID: "switch"}
	}, nsgotest.Environment(driver.Environment{OS: driver.OSAndroid, Dark: true, DynamicColors: &colors}))
	props = app.FindMounted("id:switch").NativeProps
	if props["track"] != float64(colors.Dark.Primary) || props["thumb"] != float64(colors.Dark.OnPrimary) ||
		props["offTrack"] != float64(colors.Dark.SurfaceContainerHighest) || props["offThumb"] != float64(colors.Dark.Outline) {
		t.Fatalf("dynamic theme's switch props %v, want the dark scheme's", props)
	}
}
