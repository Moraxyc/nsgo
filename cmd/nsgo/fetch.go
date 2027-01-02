package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
	"github.com/nsgo-dev/nsgo/internal/prebuilt"
)

// fetchPins lists the pinned files builds for the targets of targetFlag may download, those of -embed's frameworks and libraries with embed, and downloads them with download.
func fetchPins(ctx context.Context, w io.Writer, targetFlag string, embed, download bool) error {
	requested := splitList(targetFlag)
	if len(requested) == 0 {
		return errors.New("fetch: set -target to the build targets whose pins to list")
	}
	targets, err := expandTargets(requested)
	if err != nil {
		return err
	}
	var pins []pinned
	for _, target := range targets {
		found, err := targetPins(target, embed)
		if err != nil {
			return err
		}
		for _, pin := range found {
			if !slices.Contains(pins, pin) {
				pins = append(pins, pin)
			}
		}
	}
	for _, pin := range pins {
		if download {
			if _, err := pin.fetch(ctx); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", pin.name, pin.source(), pin.sha256); err != nil {
			return err
		}
	}
	return nil
}

// targetPins returns the pinned files a build for target may download: libghostty-vt only if its app links the terminal and its NSGo module does not hold the library, and the Android runtime only if the module does not.
func targetPins(target string, embed bool) ([]pinned, error) {
	var pins []pinned
	system, arch, _ := strings.Cut(target, "_")
	if system == "linux" {
		if release := appImageRuntimes[goArch(arch)]; release.name != "" {
			pins = append(pins, release)
		}
	}
	if system == "android" {
		files, err := prebuilt.Parse(androidruntime.Prebuilt)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			pins = append(pins, prebuiltPin(f))
		}
	}
	for _, platform := range ghosttyPlatforms(target, embed) {
		f, ok, err := prebuilt.Find(prebuilt.Ghostty, platform)
		if err != nil {
			return nil, err
		}
		if ok {
			pins = append(pins, prebuiltPin(f))
		}
	}
	return pins, nil
}

// ghosttyPlatforms are the keys of the libghostty-vt builds target's package takes, or its framework with embed.
func ghosttyPlatforms(target string, embed bool) []string {
	system, arch, _ := strings.Cut(strings.TrimPrefix(target, "tui_"), "_")
	apple := map[string]*appleOS{"ios": iOS, "tvos": tvOS}[system]
	switch {
	case apple != nil && embed:
		var platforms []string
		for _, sl := range appleEmbedSlices(apple) {
			for _, arch := range sl.archs {
				platforms = append(platforms, sl.ghosttyPlatform+"-"+arch)
			}
		}
		return platforms
	case apple != nil:
		return []string{system + arch + "-arm64"}
	case target == "macos_universal":
		return []string{"darwin-arm64", "darwin-amd64"}
	case system == "macos":
		return []string{"darwin-" + goArch(arch)}
	case system == "web":
		return []string{"js-wasm"}
	}
	return []string{system + "-" + goArch(arch)}
}

// splitList splits a comma-separated flag.
func splitList(s string) []string {
	var out []string
	for f := range strings.SplitSeq(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
