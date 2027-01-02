//go:build windows && amd64 && !nsgo_ghosttyfile

package library

import "embed"

// name is the library's file name on the platform.
const name = "ghostty-vt.dll"

// prefetched has Find look in the folder nsgo fetches into.
const prefetched = true

//go:embed lib/windows-amd64/*
var embedded embed.FS
