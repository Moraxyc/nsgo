//go:build linux && !android && !nsgotui && !nsgoandroidhost

package backend

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/dev"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/linux"
)

func run(root engine.App, app func(*core.Scope), o Options) {
	driver.RuntimeReporter = linux.RuntimeInfo
	updates := updateConfig()
	updates = linux.ResolveUpdates(updates, core.UpdaterActionFor)
	root, app = withUpdateChecks(root, app, updates, false)
	root, app = hiddenMain(root, app, o)
	linux.Run(rootOf(root, app), linux.Options{Title: name, Name: core.App().Name, Width: o.Width, Height: o.Height, Frame: o.Frame, Hidden: app != nil, PlatformMain: app == nil, MainHidden: o.Hidden, ID: id,
		Components: o.Components, OnError: o.OnError, Material: o.Material, Constraints: o.Constraints, Fonts: o.Fonts, Appearance: o.Appearance, Perf: o.Monitor,
		Transparent: o.Transparent, NoShadow: o.NoShadow, SkipTaskbar: o.SkipTaskbar, ExcludeFromCapture: o.ExcludeFromCapture, Maximized: o.Maximized, TitleBar: o.TitleBar, TitleBarHeight: o.TitleBarHeight,
		Updates: updates, ShortcutLinks: slices.Clone(launch.shortcuts), LaunchedAtLogin: launch.launchedAtLogin, InstanceKey: o.InstanceKey, DesktopEntry: o.DesktopEntry, LaunchFiles: o.LaunchFiles, LaunchData: o.LaunchData, SkipSingleInstance: dev.Build, StrictSingleInstance: strictInstance()})
}
