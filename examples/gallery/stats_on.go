//go:build !nsgodev && !ios

package main

// Usage reporting is excluded from iOS and development builds.
const statsBuild = true
