//go:build windows && !nsgotui && !nsgoandroidhost

package backend

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/dev"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/windows"
)

func run(root engine.App, app func(*core.Scope), o Options) {
	driver.RuntimeReporter = windows.RuntimeInfo
	updates := windows.ResolveUpdates(updateConfig(), core.UpdaterActionFor)
	root, app = withUpdateChecks(root, app, updates, false)
	root, app = hiddenMain(root, app, o)
	windows.Run(rootOf(root, app), windows.Options{Title: name, Width: o.Width, Height: o.Height, Frame: o.Frame, Hidden: app != nil, PlatformMain: app == nil, MainHidden: o.Hidden, ID: id,
		Components: o.Components, Material: o.Material, Constraints: o.Constraints, Fonts: o.Fonts, Appearance: o.Appearance, Perf: o.Monitor,
		Transparent: o.Transparent, NoShadow: o.NoShadow, SkipTaskbar: o.SkipTaskbar, ExcludeFromCapture: o.ExcludeFromCapture, Maximized: o.Maximized, TitleBar: o.TitleBar, TitleBarHeight: o.TitleBarHeight,
		Updates: updates, RegisterToast: launch.registerToast, UnregisterToast: launch.unregisterToast, DockTask: launch.dockTask, LaunchedAtLogin: launch.launchedAtLogin, InstanceKey: o.InstanceKey, LaunchFiles: o.LaunchFiles, SkipSingleInstance: dev.Build, StrictSingleInstance: strictInstance()})
	if !core.Restarting() {
		// A restart runs a staged setup with /RELAUNCH itself.
		windows.RunStagedSetup()
	}
}
