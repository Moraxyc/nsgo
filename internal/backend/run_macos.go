//go:build darwin && !ios && !nsgotui && !nsgoandroidhost

package backend

import (
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/dev"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/macos"
	"github.com/nsgo-dev/nsgo/internal/restart"
)

// run runs the app on its own surface, which opens its windows.
func run(root engine.App, app func(*core.Scope), o Options) {
	driver.RuntimeReporter = apple.RuntimeInfo
	config := macos.ResolveUpdates(updateConfig(), core.UpdaterActionFor)
	root, app = withUpdateChecks(root, app, config, config.Channel == "store")
	var scope atomic.Pointer[core.Scope]
	inner := appOf(root, app)
	opts := macos.Options{
		Updates: config, Title: name, Width: o.Width, Height: o.Height, Frame: o.Frame, ID: id,
		Hidden:     o.Hidden,
		Components: o.Components, Perf: o.Monitor, Material: o.Material, Constraints: o.Constraints, Fonts: o.Fonts,
		Appearance: o.Appearance, HideDock: o.HideDock, LaunchedAtLogin: launch.launchedAtLogin,
		InstanceKey: o.InstanceKey, LaunchFiles: o.LaunchFiles, SkipSingleInstance: dev.Build, StrictSingleInstance: strictInstance(),
		Transparent: o.Transparent, NoShadow: o.NoShadow, SkipTaskbar: o.SkipTaskbar, ExcludeFromCapture: o.ExcludeFromCapture, Maximized: o.Maximized, TitleBar: o.TitleBar, TitleBarHeight: o.TitleBarHeight,
		NativeInactiveAppearance: o.NativeInactiveAppearance,
	}
	if config.ReadsManifest() {
		// Only an app reading the manifest links its checks and the restart they may end in.
		opts.CheckForUpdates = func() {
			if cx := scope.Load(); cx != nil {
				cx.Post(func() { checkForUpdates(cx) })
			}
		}
		opts.UpdateStaged = restart.SetUpdate
	}
	macos.Run(core.AppRoot(func(cx *core.Scope) {
		scope.Store(cx)
		inner(cx)
	}), opts)
}
