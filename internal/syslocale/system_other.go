//go:build !darwin && !windows && !(linux && !android) && !(js && wasm && !nsgominiprogram && !nsgoharmony)

package syslocale

// System returns "": Android's runtime and the hosts of mini programs and HarmonyOS apps tell the locale once the app runs.
func System() string { return "" }
