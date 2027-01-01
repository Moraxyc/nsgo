//go:build !nsgotui && !nsgoandroidhost

package syslocale

// Tag returns the locale the environment of the backend this build runs on starts with, as a BCP 47 tag; "" where only a running host tells it.
func Tag() string { return System() }
