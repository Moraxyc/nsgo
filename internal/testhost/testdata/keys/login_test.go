package keys_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// An app that shows a root view starts at login as it asks. The test answers for the system, so the computer that runs it keeps no login item.
func TestRootViewSetsItsLoginItem(t *testing.T) {
	var opts []nsgotest.Option
	switch nsgotest.Target() {
	case "":
		opts = append(opts, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	case "macos", "windows", "linux":
	default:
		t.Skip("only a desktop starts apps at login")
	}
	var starts atomic.Bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{TestID: "login", Style: core.Style{Width: core.Pt(100), Height: core.Pt(40)}, OnPress: func(core.PressEvent) {
			desktop.SetLaunchAtLogin(cx, true)
			desktop.LaunchAtLogin(cx, starts.Store)
		}}
	}, opts...)
	app.Press("id:login")
	app.WaitUntil(3*time.Second, starts.Load)
	if !app.LaunchAtLogin {
		t.Error("the app asked to start at login and the system does not know")
	}
}
