//go:build darwin || windows

package syslocale

import "strings"

// localeTag returns the locale of lang, a preferred language such as
// zh-Hans-CN, in region, the user's region, as NSLocale forms it: the
// language's own region gives way to the user's.
func localeTag(lang, region string) string {
	parts := strings.Split(strings.ReplaceAll(lang, "_", "-"), "-")
	out := parts[:1]
	for _, p := range parts[1:] {
		if len(p) == 2 || len(p) == 3 && p[0] >= '0' && p[0] <= '9' {
			if region == "" {
				region = p
			}
			continue
		}
		out = append(out, p)
	}
	if region != "" {
		out = append(out, region)
	}
	return strings.Join(out, "-")
}
