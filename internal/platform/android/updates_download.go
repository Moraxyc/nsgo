//go:build (android || nsgoandroidhost) && !nsgo_noupdates

package android

import (
	"os"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/updatedownload"
)

func enableUpdateHTTP(s *surface) { s.enableImageLoad() }

func enableUpdateDownload(s *surface) {
	s.enableImageLoad()
	updatedownload.PatchBase = androidPatchBase
	// The runtime runs six downloads at once (Downloads.java), images included.
	updatedownload.Connections = 4
	updatedownload.Enable()
}

// androidPatchBase is the installed APK, which the runtime passes in NSGO_APK for an app installed from one, so a patch from its version's APK applies to it; "" for one installed from split APKs.
func androidPatchBase(driver.Update) string { return os.Getenv("NSGO_APK") }
