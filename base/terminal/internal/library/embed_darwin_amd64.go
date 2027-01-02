//go:build darwin && !ios && amd64 && !nsgo_ghosttyfile

package library

import "embed"

// name is the library's file name on the platform.
const name = "libghostty-vt.dylib"

// prefetched has Find look in the folder nsgo fetches into.
const prefetched = true

//go:embed lib/darwin-amd64/*
var embedded embed.FS
