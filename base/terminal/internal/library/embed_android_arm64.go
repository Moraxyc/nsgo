//go:build android && arm64

package library

import "embed"

// Android packages place this library beside libnsgo.so in the APK's native library directory. It is intentionally not embedded in the Go executable.
const name = "libghostty-vt.so"

const prefetched = false

var embedded embed.FS
