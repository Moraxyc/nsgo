//go:build ios && !nsgoembed && !nsgowatch

package backend

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
)

func run(root engine.App, app func(*core.Scope), o Options) {
	driver.RuntimeReporter = apple.RuntimeInfo
	updates := updateConfig()
	updates.Store = ios.InstalledBy()
	root, app = withUpdateChecks(root, app, updates, true)
	ios.Run(rootOf(root, app), ios.Options{ID: id, Components: o.Components, OnError: o.OnError, Fonts: o.Fonts, Appearance: o.Appearance, Perf: o.Monitor,
		Updates: updates, MinimalControls: o.MinimalControls})
}
