//go:build !android

package syslocale

// System returns the locale of the user's session as a BCP 47 tag, such as "en-US"; "" when its variables name none.
func System() string { return environment() }
