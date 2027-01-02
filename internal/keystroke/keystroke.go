// Package keystroke splits a keyboard shortcut's stroke into its modifiers and key name. It imports only the standard library, so the nsgo tool and base/terminal share the runtime's spelling without linking internal/driver.
package keystroke

import "strings"

// Split separates one stroke's modifiers from its key name, without normalizing their case or aliases. Spaces around "+" are optional. A final literal plus is written "+" on its own or "++" after a modifier.
func Split(key string) (mods []string, name string) {
	if strings.IndexByte(key, ' ') < 0 {
		if key == "+" {
			return nil, key
		}
		if prefix, ok := strings.CutSuffix(key, "++"); ok {
			return splitPlus(prefix), "+"
		}
		if i := strings.LastIndexByte(key, '+'); i >= 0 {
			return splitPlus(key[:i]), key[i+1:]
		}
		return nil, key
	}

	s := trimSpaces(key)
	if s == "" || s == "+" {
		return nil, s
	}
	lastPlus := strings.LastIndexByte(s, '+')
	if lastPlus < 0 {
		return nil, stripSpaces(s)
	}
	// Check whether s ends with "++" once spaces are ignored.
	if lastPlus == len(s)-1 {
		before := trimSpacesRight(s[:lastPlus])
		if len(before) > 0 && before[len(before)-1] == '+' {
			return splitPlusStripSpaces(before[:len(before)-1]), "+"
		}
		return splitPlusStripSpaces(before), ""
	}
	return splitPlusStripSpaces(s[:lastPlus]), stripSpaces(s[lastPlus+1:])
}

func trimSpaces(s string) string {
	start := 0
	for start < len(s) && s[start] == ' ' {
		start++
	}
	end := len(s)
	for end > start && s[end-1] == ' ' {
		end--
	}
	return s[start:end]
}

func trimSpacesRight(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		end--
	}
	return s[:end]
}

func stripSpaces(s string) string {
	s = trimSpaces(s)
	if strings.IndexByte(s, ' ') < 0 {
		return s
	}
	return strings.ReplaceAll(s, " ", "")
}

func splitPlus(s string) []string {
	n := strings.Count(s, "+") + 1
	out := make([]string, n)
	for i := range n - 1 {
		idx := strings.IndexByte(s, '+')
		out[i] = s[:idx]
		s = s[idx+1:]
	}
	out[n-1] = s
	return out
}

func splitPlusStripSpaces(s string) []string {
	n := strings.Count(s, "+") + 1
	out := make([]string, n)
	for i := range n - 1 {
		idx := strings.IndexByte(s, '+')
		out[i] = stripSpaces(s[:idx])
		s = s[idx+1:]
	}
	out[n-1] = stripSpaces(s)
	return out
}
