// Package syslocale reads the user's locale from the system, for core, which answers it without an app, and for the backends, whose environments start with the same tag. It imports no backend and starts no UI.
package syslocale

import (
	"os"
	"strings"
)

// Terminal returns the locale the terminal's variables name, as a BCP 47 tag: "en" where they name none, as they do under the C and POSIX locales.
func Terminal() string {
	switch tag := environment(); tag {
	case "", "C", "POSIX":
		return "en"
	default:
		return tag
	}
}

// environment returns the locale LC_ALL, LC_MESSAGES or LANG names, the first one set, as a BCP 47 tag; "" when none is.
func environment() string {
	locale := ""
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(key); v != "" {
			locale = v
			break
		}
	}
	// Drop the encoding and modifier: "de_DE.UTF-8@euro" is "de-DE".
	if i := strings.IndexAny(locale, ".@"); i >= 0 {
		locale = locale[:i]
	}
	return strings.ReplaceAll(locale, "_", "-")
}
