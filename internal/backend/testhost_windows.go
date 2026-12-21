//go:build windows && nsgotest && !nsgotui && !nsgoandroidhost

package backend

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/windows"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func init() {
	driver.RuntimeReporter = windows.RuntimeInfo
	testhost.Register(windows.TestHost())
}
