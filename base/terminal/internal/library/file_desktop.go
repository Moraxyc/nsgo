//go:build nsgo_ghosttyfile && ((darwin && !ios) || (linux && !android) || windows) && (arm64 || amd64)

package library

import (
	"embed"
	"runtime"
)

// name is the library's file name beside the executable.
var name = func() string {
	switch runtime.GOOS {
	case "windows":
		return "ghostty-vt.dll"
	case "darwin":
		return "libghostty-vt.dylib"
	default:
		return "libghostty-vt.so"
	}
}()

// prefetched is false, as a package must carry its library.
const prefetched = false

// embedded is empty: the nsgo tool stages the build beside the executable.
var embedded embed.FS
