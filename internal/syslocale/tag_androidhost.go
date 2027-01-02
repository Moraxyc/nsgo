//go:build nsgoandroidhost && !nsgotui

package syslocale

// Tag returns "": the app runs here but shows on an Android device, whose runtime tells its locale once it connects.
func Tag() string { return "" }
