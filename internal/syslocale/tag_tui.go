//go:build nsgotui

package syslocale

// Tag returns the locale the terminal backend's environment starts with, as a BCP 47 tag.
func Tag() string { return Terminal() }
