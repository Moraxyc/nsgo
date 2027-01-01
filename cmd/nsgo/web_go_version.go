package main

import (
	"context"
	"fmt"
	"go/version"
	"slices"
	"strings"
)

// goVersionBase returns goVersion without a vendor suffix.
func goVersionBase(goVersion string) string {
	v := strings.TrimSpace(goVersion)
	if i := strings.IndexAny(v, " ("); i >= 0 {
		return v[:i]
	}
	return v
}

// webGoVersionWarning returns a warning when goVersion carries a vendor
// suffix, whose Go can make a web app exit at startup in browsers. Upstream
// releases and prereleases return "".
func webGoVersionWarning(goVersion string) string {
	v := strings.TrimSpace(goVersion)
	base := goVersionBase(v)
	if base == v {
		return ""
	}
	if !version.IsValid(base) {
		base = minGo
	}
	return fmt.Sprintf("Go %s is not an upstream release: a web app it builds can exit at startup in browsers; set GOTOOLCHAIN=%s for web builds",
		strings.TrimPrefix(v, "go"), base)
}

// warnWebGoVersion warns for a web target when the Go found carries a vendor
// suffix.
func warnWebGoVersion(ctx context.Context, targets []string) {
	if !slices.Contains(targets, "web") {
		return
	}
	goVersion, err := output(ctx, "go", "env", "GOVERSION")
	if err != nil {
		return
	}
	if msg := webGoVersionWarning(goVersion); msg != "" {
		warn("%s", msg)
	}
}
