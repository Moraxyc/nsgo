package linux

import (
	"slices"
	"strings"
)

// eglPlatformBaseExtension is the client extension whose provider supplies eglGetPlatformDisplayEXT.
const eglPlatformBaseExtension = "EGL_EXT_platform_base"

// eglHasExtension reports whether the space-separated EGL extension string ext lists name as a whole token.
func eglHasExtension(ext, name string) bool {
	return slices.Contains(strings.Fields(ext), name)
}

// eglPlatformDisplayAvailable reports whether eglGetPlatformDisplayEXT can be called: libepoxy always exposes a
// resolver pointer for it and aborts on the call when no EGL provider has EGL_EXT_platform_base, so the client
// extension string decides.
func eglPlatformDisplayAvailable(bound bool, clientExtensions string) bool {
	return bound && eglHasExtension(clientExtensions, eglPlatformBaseExtension)
}
