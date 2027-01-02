package moduletest

import (
	"bufio"
	"bytes"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/fullmatrix"
)

// unlinked lists what an app that shows one text must not link, by
// package, for each target ("" for all): what only an app's own use
// brings in, or what a backend leaves to the system
// (docs/architecture/layers.md, What an app links).
var unlinked = map[string][]string{
	"": {
		// Images download through the system's HTTP client (imageload.HTTP).
		"net/http", "crypto/tls", "crypto/x509",
		// Shaders and GPU views compile when an app makes one: no package variable, init or element case of its own reaches the compilers, and each target's writer is listed below.
		"github.com/nsgo-dev/nsgo/internal/shader", "github.com/nsgo-dev/nsgo/internal/shader/wgsl", "go/parser",
		// Only nsgo dev -automation's builds link the agent and what tests run on.
		"testing", "github.com/nsgo-dev/nsgo/nsgotest", "github.com/nsgo-dev/nsgo/internal/automation",
		// Only builds tagged nsgotui (nsgo -target tui) link the terminal backend and its cell library.
		"github.com/nsgo-dev/nsgo/internal/platform/tui", "github.com/gdamore/tcell/v3",
		// Markdown and i18n formatting use NSGo's own compact implementations instead of goldmark and golang.org/x/text's plural/message/number tables.
		"github.com/yuin/goldmark",
		"golang.org/x/text/feature/plural", "golang.org/x/text/message", "golang.org/x/text/number",
		"golang.org/x/text/language",
		// YAML links only when an app asks for it.
		"go.yaml.in/yaml/v3",
		// The system's proxy serves only an app's own net/http requests.
		"github.com/nsgo-dev/nsgo/systemproxy",
		// Device attestation and its server-side App Attest verifier link only when imported.
		"github.com/nsgo-dev/nsgo/attest", "github.com/nsgo-dev/nsgo/attest/appattest",
	},
	// The page decodes and encodes images with the browser's codecs, and links its 2D canvas player only when an app draws a canvas or icon. Web and mini-program builds also keep YAML, regexp, SVG/XML, updates/ed25519, mime and x/text unlinked when unused.
	"js": {
		"image/png", "image/jpeg", "image/gif", "golang.org/x/image/webp", "golang.org/x/image/draw",
		"github.com/nsgo-dev/nsgo/internal/platform/canvas2d",
		"github.com/nsgo-dev/nsgo/internal/shaderir/glsl",
		"go.yaml.in/yaml/v3", "regexp", "crypto/ed25519",
		"github.com/nsgo-dev/nsgo/internal/platform/updates",
		"encoding/xml", "golang.org/x/text/language", "mime",
	},
	// Android's DNS resolver links only when an app uses Go networking of its own; raster images decode in Java, APK assets read via imageload's ZipIndex without archive/zip, and pure-Go JPEG/GIF/WebP decoders and codescan stay unlinked.
	"android": {
		"net", "archive/zip", "github.com/nsgo-dev/nsgo/internal/shaderir/glsl", "go.yaml.in/yaml/v3",
		"image/jpeg", "image/gif", "golang.org/x/image/webp",
		"github.com/nsgo-dev/nsgo/internal/platform/imagedecode",
		"github.com/nsgo-dev/nsgo/internal/platform/codescan",
	},
	// macOS decodes raster images with CoreGraphics; it verifies the release manifest with its keys as Linux does, so like Linux it links crypto/ed25519.
	"darwin": {
		"archive/zip", "github.com/nsgo-dev/nsgo/internal/shaderir/msl", "go.yaml.in/yaml/v3",
		"image/png", "image/jpeg", "image/gif", "golang.org/x/image/webp",
		"github.com/nsgo-dev/nsgo/internal/platform/imagedecode",
	},
	// Windows, like Linux and Android, verifies the release manifest's signatures in Go, so it links crypto/ed25519.
	"windows": {
		"archive/zip", "github.com/nsgo-dev/nsgo/internal/shaderir/hlsl", "github.com/nsgo-dev/nsgo/internal/shaderir/glsl", "go.yaml.in/yaml/v3",
		"github.com/nsgo-dev/nsgo/internal/platform/codescan",
	},
	"linux": {
		"archive/zip", "github.com/nsgo-dev/nsgo/internal/shaderir/glsl", "go.yaml.in/yaml/v3",
		"github.com/nsgo-dev/nsgo/internal/platform/codescan",
	},
}

// featureSymbols names each backend's entry points for shaders, canvases, videos, web views, native components and GPU views. Minimal apps must link none of them; testdata/features must link all of them.
var featureSymbols = map[string][]string{
	"darwin": {
		"github.com/nsgo-dev/nsgo/internal/platform/apple.NewShaderLayer",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.PlayOver",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.(*Video).Configure",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.(*Web).Configure",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.(*surface).configureNative",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.(*surface).SubmitGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.NewGPULayer",
	},
	"windows": {
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).setShader",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*painter).canvas",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*video).configure",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).newWeb",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).setNative",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).SubmitGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).configureGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*painter).drawGPU",
	},
	"linux": {
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).setShader",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).snapshotCanvas",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).configureVideo",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).configureWeb",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).configureNative",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).SubmitGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).setGPU",
	},
	"android": {
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeShader",
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeDrawing",
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeVideo",
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeWebConfig",
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeNative",
		"github.com/nsgo-dev/nsgo/internal/platform/android.(*surface).SubmitGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/android.writeGPUViewConfig",
	},
	"js": {
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setShader",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).paint",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setVideo",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setWeb",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).configureNative",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).SubmitGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).createGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).configureGPU",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).initPendingGPUs",
	},
}

// serviceSymbols names, per target ("" for all), what handles the services testdata/services calls, which link only when an app asks for them (driver/features.go's service enablers): testdata/minimal must link none of them, and testdata/services all.
var serviceSymbols = map[string][]string{
	"": {
		// An Access's checks, which ProvideAccess sets.
		"github.com/nsgo-dev/nsgo/core.gateScopes",
		// A tray icon's clicks, menus and panels, which NewTray sets.
		"github.com/nsgo-dev/nsgo/core.(*Tray).clicked",
		// The decoders of core.DecodeImageFrames and of animated cursors.
		"github.com/nsgo-dev/nsgo/internal/imageframes.Parse",
		"github.com/nsgo-dev/nsgo/internal/imageframes.gifPicture",
	},
	"darwin": {
		"github.com/nsgo-dev/nsgo/internal/platform/macos.(*surface).authSession",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.setClipboardImage",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.(*surface).permission",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.(*surface).openCamera",
		"github.com/nsgo-dev/nsgo/internal/platform/macos.setMenuIcon",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.NewImageView",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.ImageInfo",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.(*Audio).Handle",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.HandleSpeech",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.(*Sensors).Handle",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.ConfigureDownloads",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.generateVideoFrame",
		"github.com/nsgo-dev/nsgo/internal/platform/apple.imageDecodeHost.ReadRaster",
	},
	"windows": {
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).authSession",
		"github.com/nsgo-dev/nsgo/internal/platform/loopback.(*Sessions).Handle",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).setClipboardImage",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).permission",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).scanCode",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).menuIconBitmap",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).setImage",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).imageInfo",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).audioCommand",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).speech",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.(*window).sensorLocation",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.decodeVideoFrame",
		"github.com/nsgo-dev/nsgo/internal/platform/windows.imageDecodeHost.ReadRaster",
		"github.com/nsgo-dev/nsgo/internal/platform/raster/gofallback.Reader.ReadFallback",
	},
	"linux": {
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).authSession",
		"github.com/nsgo-dev/nsgo/internal/platform/loopback.(*Sessions).Handle",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.setClipboardImage",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).permission",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).scanCode",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.menuIconPNG",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).setImage",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).imageInfo",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.(*window).audioCommand",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.handleGeoClue",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.prerollVideoFrame",
		"github.com/nsgo-dev/nsgo/internal/platform/linux.imageDecodeHost.ReadRaster",
		"github.com/nsgo-dev/nsgo/internal/platform/raster/gofallback.Reader.ReadFallback",
	},
	"android": {
		"github.com/nsgo-dev/nsgo/internal/platform/android.(*surface).withoutScans",
		"github.com/nsgo-dev/nsgo/internal/platform/android.(*surface).trackImages",
		"github.com/nsgo-dev/nsgo/internal/platform/android.(*surface).stageAudio",
		"github.com/nsgo-dev/nsgo/internal/platform/android.videoFrameHost.ExtractVideoFrame",
		"github.com/nsgo-dev/nsgo/internal/platform/android.imageDecodeHost.ReadRaster",
	},
	"js": {
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).authSession",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setClipboardImage",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).permission",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).scanCode",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setImage",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).imageInfo",
		"github.com/nsgo-dev/nsgo/internal/platform/web.speech",
		"github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).sensor",
	},
}

// restartSymbols start the program again, which an app links only by restarting (Scope.Restart) or, without nsgo_noupdates, through the update checks that may restart it.
var restartSymbols = map[string][]string{
	"darwin": {"github.com/nsgo-dev/nsgo/internal/backend.restarter.RestartApp"},
	"linux":  {"github.com/nsgo-dev/nsgo/internal/backend.restarter.RestartApp"},
}

// featurePackages names the optional packages testdata/features must link per target.
var featurePackages = map[string][]string{
	"darwin":  {"github.com/nsgo-dev/nsgo/internal/shaderir/msl"},
	"windows": {"github.com/nsgo-dev/nsgo/internal/shaderir/hlsl"},
	"linux":   {"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"},
	"android": {"github.com/nsgo-dev/nsgo/internal/shaderir/glsl"},
	"js":      {"github.com/nsgo-dev/nsgo/internal/shaderir/glsl", "github.com/nsgo-dev/nsgo/internal/platform/canvas2d"},
}

// linkTargets are the targets the link tests build for.
var linkTargets = [][2]string{{"darwin", "arm64"}, {"windows", "amd64"}, {"linux", "amd64"}, {"android", "arm64"}, {"js", "wasm"}}

// A text view without EmojiPicker links no emoji data, which comes with EmojiPicker alone, nor goldmark.
func TestTextViewAppLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	linked := linkedPackagesOf(t, moduleRoot+"/testdata/textview", "darwin", "arm64", "")
	if !linked["github.com/nsgo-dev/nsgo/base/textview"] {
		t.Fatal("the text view app links no text view")
	}
	for pkg := range linked {
		if pkg == "github.com/nsgo-dev/nsgo/base/internal/emoji" || pkg == "github.com/yuin/goldmark" {
			t.Errorf("an app showing a text view without an emoji picker links %s", pkg)
		}
	}
}

// TestUIAppLinks verifies that an app of common ui controls (Button, Input,
// Switch, Checkbox, Badge, Avatar) links no YAML parser, goldmark, SVG/XML
// parser, CLDR date tables, golang.org/x/text or unused updater crypto.
func TestUIAppLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, tc := range []struct {
		name, goos, goarch, tags   string
		unlinkedPkgs, unlinkedSyms []string
	}{
		{
			name: "darwin_arm64", goos: "darwin", goarch: "arm64",
			unlinkedPkgs: []string{
				"go.yaml.in/yaml/v3",
				"github.com/yuin/goldmark",
				"golang.org/x/text/language",
				"golang.org/x/text/feature/plural",
				"golang.org/x/text/message",
				"golang.org/x/text/number",
			},
			unlinkedSyms: []string{
				"github.com/nsgo-dev/nsgo/core.ParseSVG",
				"github.com/nsgo-dev/nsgo/internal/cldr.tables",
			},
		},
		{
			name: "miniprogram", goos: "js", goarch: "wasm", tags: "nsgominiprogram,nsgo_noshader",
			unlinkedPkgs: []string{
				"go.yaml.in/yaml/v3",
				"regexp",
				"crypto/ed25519",
				"github.com/nsgo-dev/nsgo/internal/platform/updates",
				"github.com/yuin/goldmark",
				"encoding/xml",
				"github.com/nsgo-dev/nsgo/internal/cldr",
				"golang.org/x/text/language",
				"golang.org/x/text/feature/plural",
				"golang.org/x/text/message",
				"golang.org/x/text/number",
				"mime",
			},
			unlinkedSyms: []string{
				"github.com/nsgo-dev/nsgo/internal/driver.ParseSVG",
				"github.com/nsgo-dev/nsgo/core.ParseSVG",
				"github.com/nsgo-dev/nsgo/internal/cldr.tables",
				"github.com/nsgo-dev/nsgo/internal/platform/canvas2d.atlasPlayer",
				"github.com/nsgo-dev/nsgo/internal/platform/canvas2d.atlasPlayer.func1",
			},
		},
		{
			name: "minigame", goos: "js", goarch: "wasm", tags: "nsgominiprogram,nsgominigame,nsgo_noshader",
			unlinkedPkgs: []string{
				"go.yaml.in/yaml/v3",
				"regexp",
				"crypto/ed25519",
				"github.com/nsgo-dev/nsgo/internal/platform/updates",
				"github.com/yuin/goldmark",
				"encoding/xml",
				"github.com/nsgo-dev/nsgo/internal/cldr",
				"golang.org/x/text/language",
				"golang.org/x/text/feature/plural",
				"golang.org/x/text/message",
				"golang.org/x/text/number",
				"mime",
			},
			unlinkedSyms: []string{
				"github.com/nsgo-dev/nsgo/internal/driver.ParseSVG",
				"github.com/nsgo-dev/nsgo/core.ParseSVG",
				"github.com/nsgo-dev/nsgo/internal/cldr.tables",
				"github.com/nsgo-dev/nsgo/internal/platform/canvas2d.atlasPlayer",
				"github.com/nsgo-dev/nsgo/internal/platform/canvas2d.atlasPlayer.func1",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/uicommon", tc.goos, tc.goarch, tc.tags)
			for _, pkg := range tc.unlinkedPkgs {
				if linked[pkg] {
					t.Errorf("common ui app links %s", pkg)
				}
			}
			for _, sym := range tc.unlinkedSyms {
				if syms[sym] {
					t.Errorf("common ui app links %s", sym)
				}
			}
		})
	}
}

// TestCLDRTablesLinkOnUse verifies that each CLDR table links only into
// an app that formats or collates with it: dates, units, relative times,
// lists and collation's decompositions each reach their own table alone,
// and none links golang.org/x/text.
func TestCLDRTablesLinkOnUse(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	const cldr = "github.com/nsgo-dev/nsgo/internal/cldr."
	tables := map[string]string{
		"i18ndate":     cldr + "tables",
		"i18nunit":     cldr + "unitTable",
		"i18nrelative": cldr + "relativeTable",
		"i18nlist":     cldr + "listTable",
		"i18ncollate":  cldr + "decompRunes",
	}
	for tag := range tables {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/i18nformats", "darwin", "arm64", tag)
			for other, sym := range tables {
				if got := syms[sym]; got != (other == tag) {
					t.Errorf("an app built with %s links %s: %v", tag, sym, got)
				}
			}
			for pkg := range linked {
				if strings.HasPrefix(pkg, "golang.org/x/text") {
					t.Errorf("an app built with %s links %s", tag, pkg)
				}
			}
		})
	}
}

func TestMinimalAppLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/minimal", target[0], target[1], "")
			for _, pkg := range append(unlinked[""], unlinked[target[0]]...) {
				if linked[pkg] {
					t.Errorf("an app showing one text links %s", pkg)
				}
			}
			for _, sym := range featureSymbols[target[0]] {
				if syms[sym] {
					t.Errorf("an app showing one text links %s", sym)
				}
			}
		})
	}
}

// TestAppsLinkNoShaderConstants verifies that an app drawing precompiled shaders, like one showing a text, evaluates no go/constant value, which would link math/big: only the compilers in internal/shader do. Their import leaves go/constant's init, whose one math/big call is allowed.
func TestAppsLinkNoShaderConstants(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			for _, app := range []string{"minimal", "shaderir"} {
				linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/"+app, target[0], target[1], "")
				if linked["go/constant"] {
					t.Errorf("testdata/%s links go/constant", app)
				}
				for sym := range syms {
					// go/constant's initializer keeps math/big's (*Float).SetPrec and what it calls, as core imports the WGSL compiler.
					if strings.HasPrefix(sym, "math/big.(*Int)") || strings.HasPrefix(sym, "math/big.(*Rat)") || strings.HasPrefix(sym, "math/big.nat") {
						t.Errorf("testdata/%s links %s", app, sym)
					}
				}
			}
		})
	}
}

// TestReleasesImportNoPNG verifies that a release for iOS or the web of an app that decodes no image frames leaves image/png out: its init registers the decoder with package image, so the linker keeps it in every app that imports it, and a linked symbol shows no caller. Android's backend imports it for itself.
func TestReleasesImportNoPNG(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	for _, target := range [][3]string{{"ios", "arm64", "1"}, {"js", "wasm", "0"}} {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			packages, err := fullmatrix.Inputs(moduleRoot, append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED="+target[2]), "-tags=nsgo_noimageframes", "./testdata/shaderir")
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range packages {
				if slices.Contains(p.Imports, "image/png") {
					t.Errorf("%s imports image/png", p.ImportPath)
				}
			}
		})
	}
}

func TestNetworkWatchersLinkOnUse(t *testing.T) {
	t.Parallel()
	for _, target := range []struct{ os, arch, backend, loader string }{
		{"darwin", "arm64", "apple", "loadNetworkAPI"},
		{"windows", "amd64", "windows", "networkInterfaceChanged"},
		{"linux", "amd64", "linux", "loadLinuxNetwork"},
		{"js", "wasm", "web", "networkWatcher.WatchNetwork"},
	} {
		t.Run(target.os+"_"+target.arch, func(t *testing.T) {
			t.Parallel()
			prefix := modulePath + "/internal/platform/" + target.backend + "."
			for _, fixture := range []string{"minimal", "network"} {
				_, symbols := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/"+fixture, target.os, target.arch, "")
				linked := false
				for symbol := range symbols {
					if strings.HasPrefix(symbol, prefix) && strings.HasSuffix(symbol, ".WatchNetwork") {
						linked = true
					}
					if fixture == "minimal" && symbol == prefix+target.loader {
						t.Errorf("an app without a network read links %s", symbol)
					}
				}
				if want := fixture == "network"; linked != want {
					t.Errorf("%s app links its native network watcher = %t, want %t", fixture, linked, want)
				}
			}
		})
	}
}

// TestWebSVGLinksNoXML verifies that a web build drawing SVG icons through
// Icon, SVGView, Drawing.DrawSVGIn and icons/lucide renders them via the
// browser without linking encoding/xml or the Go SVG parser.
func TestWebSVGLinksNoXML(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/svgapp", "js", "wasm", "")
	if linked["encoding/xml"] {
		t.Error("web app drawing SVG icons links encoding/xml")
	}
	if syms["github.com/nsgo-dev/nsgo/internal/driver.parseSVGTree"] {
		t.Error("web app drawing SVG icons links internal/driver.parseSVGTree")
	}
	// TestUIAppLinks holds an app without these to linking none of them, which a name nothing links would pass for nothing.
	for _, sym := range []string{
		"github.com/nsgo-dev/nsgo/core.ParseSVG",
		"github.com/nsgo-dev/nsgo/internal/driver.ParseSVG",
		"github.com/nsgo-dev/nsgo/internal/platform/canvas2d.atlasPlayer.func1",
	} {
		if !syms[sym] {
			t.Errorf("web app drawing SVG icons does not link %s", sym)
		}
	}
	if !syms["github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).canvasImageResolver"] {
		t.Error("web app drawing SVG icons does not enable canvas image playback")
	}
}

// TestAutomationAppLinks verifies that calling automation.Register in ordinary
// app source brings no automation code into the release.
func TestAutomationAppLinks(t *testing.T) {
	t.Parallel()
	linked := linkedPackagesOf(t, moduleRoot+"/testdata/automation", "darwin", "arm64", "")
	for _, pkg := range []string{
		"github.com/nsgo-dev/nsgo/automation",
		"github.com/nsgo-dev/nsgo/internal/automation",
		"github.com/nsgo-dev/nsgo/nsgotest",
	} {
		if linked[pkg] {
			t.Errorf("a release app that registers an automation tool links %s", pkg)
		}
	}
}

// TestServiceAppLinks checks that each backend links a service's handling when an app calls it, and not otherwise: an app showing one text, built as nsgo build builds it without custom cursors (nsgo_nocustomcursor), links none, and, as an app of the none channel (nsgo_noupdates), nothing that restarts it or shows an update.
func TestServiceAppLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			want := append(append([]string(nil), serviceSymbols[""]...), serviceSymbols[target[0]]...)
			_, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/services", target[0], target[1], "")
			for _, sym := range append(want, restartSymbols[target[0]]...) {
				if !syms[sym] {
					t.Errorf("an app calling the services does not link %s", sym)
				}
			}
			// Core finds a cursor in a style, which no call shows the linker.
			minTags := "nsgo_nocustomcursor"
			// The update window draws images too, the app's icon (updater's iconImage).
			if len(restartSymbols[target[0]]) > 0 || target[0] == "windows" {
				minTags += ",nsgo_noupdates"
			}
			_, syms = linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/minimal", target[0], target[1], minTags)
			for _, sym := range append(want, restartSymbols[target[0]]...) {
				if syms[sym] {
					t.Errorf("an app showing one text links %s", sym)
				}
			}
		})
	}
}

// TestFeatureAppLinks verifies that an app constructing a shader, canvas, video, web view, native component and GPU view links each backend's implementation for all of them.
func TestFeatureAppLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/features", target[0], target[1], "")
			for _, pkg := range featurePackages[target[0]] {
				if !linked[pkg] {
					t.Errorf("feature app does not link %s", pkg)
				}
			}
			for _, sym := range featureSymbols[target[0]] {
				if !syms[sym] {
					t.Errorf("feature app does not link %s", sym)
				}
			}
		})
	}
}

// TestPrecompiledShaderWebLinksNoParser verifies that a web build of an app
// using custom precompiled shaders links GLSL emission and shader rendering
// without linking go/parser, go/ast, go/scanner or internal/shader, and that
// with nsgo_nokage (which nsgo build adds automatically for release builds
// without runtime Kage compilation) those packages are absent from both the
// linked binary and go list -deps.
func TestPrecompiledShaderWebLinksNoParser(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Run("link_nsgo_nokage", func(t *testing.T) {
		t.Parallel()
		linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/shaderir", "js", "wasm", "nsgo_nokage")
		if !linked["github.com/nsgo-dev/nsgo/internal/shaderir/glsl"] {
			t.Errorf("precompiled shader web build does not link internal/shaderir/glsl")
		}
		if !syms["github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setShader"] {
			t.Errorf("precompiled shader web build does not link web.(*surface).setShader")
		}
		for _, pkg := range []string{
			"go/parser",
			"go/ast",
			"go/scanner",
			"github.com/nsgo-dev/nsgo/internal/shader",
			"github.com/nsgo-dev/nsgo/internal/shader/wgsl",
		} {
			if linked[pkg] {
				t.Errorf("precompiled shader web build (nsgo_nokage) links %s", pkg)
			}
		}
	})
	t.Run("link_default", func(t *testing.T) {
		t.Parallel()
		linked, syms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/shaderir", "js", "wasm", "")
		if !linked["github.com/nsgo-dev/nsgo/internal/shaderir/glsl"] {
			t.Errorf("precompiled shader web build does not link internal/shaderir/glsl")
		}
		if !syms["github.com/nsgo-dev/nsgo/internal/platform/web.(*surface).setShader"] {
			t.Errorf("precompiled shader web build does not link web.(*surface).setShader")
		}
		for _, pkg := range []string{
			"go/parser",
			"go/scanner",
			"github.com/nsgo-dev/nsgo/internal/shader",
			"github.com/nsgo-dev/nsgo/internal/shader/wgsl",
		} {
			if linked[pkg] {
				t.Errorf("precompiled shader web build (default) links %s", pkg)
			}
		}
	})
	t.Run("deps_nsgo_nokage", func(t *testing.T) {
		t.Parallel()
		packages, err := fullmatrix.Inputs(moduleRoot, append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0"), "-tags=nsgo_nokage", "./testdata/shaderir", modulePath+"/core", modulePath+"/gpu")
		if err != nil {
			t.Fatal(err)
		}
		deps := map[string]bool{}
		for _, p := range packages {
			deps[p.ImportPath] = true
		}
		for _, pkg := range []string{"go/parser", "go/ast", "go/scanner", "github.com/nsgo-dev/nsgo/internal/shader"} {
			if deps[pkg] {
				t.Errorf("js/wasm build with nsgo_nokage imports %s", pkg)
			}
		}
	})
}

// TestAndroidDNSLinks verifies that building for Android with nsgo_android_dns (which nsgo build adds when an app imports net) links Android's DNS resolver.
func TestAndroidDNSLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	linked := linkedPackages(t, "android", "arm64", "nsgo_android_dns")
	if !linked["net"] {
		t.Error("android build with nsgo_android_dns does not link net")
	}
}

// TestCoreImportsNoNet verifies that core reaches no networking on any target, so an offline app that imports it brings in net only through a backend or its own code; golang.org/x/sys/windows, for one, imports net.
func TestCoreImportsNoNet(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			packages, err := fullmatrix.Inputs(moduleRoot, append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED=0"), modulePath+"/core")
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(packages, func(p fullmatrix.Package) bool { return p.ImportPath == "net" }) {
				t.Errorf("core imports net on %s/%s", target[0], target[1])
			}
		})
	}
}

// Linux and Android read release manifests and packages through the platform's HTTP client, so an app links net/http for its updates only when it hands the updater its own client (updater/updatehttp).
func TestUpdatesLinkNetHTTPOnlyThroughUpdatehttp(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, target := range [][2]string{{"linux", "amd64"}, {"android", "arm64"}} {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			minimal := linkedPackages(t, target[0], target[1], "")
			if !minimal["github.com/nsgo-dev/nsgo/internal/platform/updatefeed"] {
				t.Error("the minimal app links no manifest reader")
			}
			if minimal["net/http"] || minimal["github.com/nsgo-dev/nsgo/updater/updatehttp"] {
				t.Error("an app that hands the updater no client links net/http")
			}
			if !linkedPackagesOf(t, moduleRoot+"/testdata/updatehttp", target[0], target[1], "")["net/http"] {
				t.Error("an app that hands the updater its client does not link net/http: the control fails")
			}
		})
	}
}

// TestDevBuildsLink builds the minimal app as nsgo dev does, with the dev client (nsgodev), for each target, which TestReleaseBuildsLinkNoDevClient does for this machine's alone, and checks that the client, which reaches the dev server over HTTP, links.
func TestDevBuildsLink(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	t.Parallel()
	for _, target := range linkTargets {
		t.Run(target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			if !linkedPackages(t, target[0], target[1], "nsgodev")["net/http"] {
				t.Error("a dev build does not link the dev client")
			}
		})
	}
	t.Run("miniprogram_release", func(t *testing.T) {
		t.Parallel()
		linked := linkedPackages(t, "js", "wasm", "nsgominiprogram,nsgo_noshader")
		for _, pkg := range []string{
			"net/http",
			"github.com/nsgo-dev/nsgo/internal/dev/locales",
			"go.yaml.in/yaml/v3",
			"regexp",
			"crypto/ed25519",
			"github.com/nsgo-dev/nsgo/internal/platform/updates",
			"github.com/yuin/goldmark",
			"encoding/xml",
			"github.com/nsgo-dev/nsgo/internal/cldr",
			"golang.org/x/text/language",
			"mime",
		} {
			if linked[pkg] {
				t.Errorf("a release mini program links %s", pkg)
			}
		}
	})
	t.Run("minigame_release", func(t *testing.T) {
		t.Parallel()
		linked := linkedPackages(t, "js", "wasm", "nsgominiprogram,nsgominigame,nsgo_noshader")
		// A game with no canvas leaves the canvas player out (EnableCanvas).
		for _, pkg := range []string{"net/http", "github.com/nsgo-dev/nsgo/internal/dev/locales", "go.yaml.in/yaml/v3", "regexp", "github.com/nsgo-dev/nsgo/internal/platform/canvas2d"} {
			if linked[pkg] {
				t.Errorf("a release mini game links %s", pkg)
			}
		}
	})
	t.Run("minigame_dev", func(t *testing.T) {
		t.Parallel()
		linked := linkedPackages(t, "js", "wasm", "nsgominiprogram,nsgominigame,nsgo_noshader,nsgodev")
		if !linked["github.com/nsgo-dev/nsgo/internal/dev/locales"] {
			t.Error("a dev mini game does not link the dev client")
		}
		for _, pkg := range []string{"net/http", "runtime/pprof", "runtime/trace"} {
			if linked[pkg] {
				t.Errorf("a dev mini game links %s, which its dev client reaches the dev server without", pkg)
			}
		}
	})
	t.Run("miniprogram_dev", func(t *testing.T) {
		t.Parallel()
		linked := linkedPackages(t, "js", "wasm", "nsgominiprogram,nsgo_noshader,nsgodev")
		if !linked["github.com/nsgo-dev/nsgo/internal/dev/locales"] {
			t.Error("a dev mini program does not link the dev client")
		}
		for _, pkg := range []string{"net/http", "runtime/pprof", "runtime/trace"} {
			if linked[pkg] {
				t.Errorf("a dev mini program links %s, past the 2 MB package budget", pkg)
			}
		}
	})
}

// linkedPackages returns the packages the linker keeps in testdata/minimal for goos and goarch, built with tags, for what other packages reach: those its dependency dump has an edge into from another package's symbol. A package's own init and the tables it fills, and literals the linker shares by content, do not count.
func linkedPackages(t *testing.T, goos, goarch, tags string) map[string]bool {
	t.Helper()
	return linkedPackagesOf(t, moduleRoot+"/testdata/minimal", goos, goarch, tags)
}

// linkedPackagesOf is linkedPackages for the app in dir.
func linkedPackagesOf(t *testing.T, dir, goos, goarch, tags string) map[string]bool {
	t.Helper()
	packages, _ := linkedPackagesAndSymbolsOf(t, dir, goos, goarch, tags)
	return packages
}

// appTags are tags only the testdata apps' own files read: building with them recompiles no package of the module, so a run builds them wherever it builds the app without them.
var appTags = map[string]bool{"i18ndate": true, "i18nunit": true, "i18nrelative": true, "i18nlist": true}

// moduleTags returns tags, comma-separated, without appTags.
func moduleTags(tags string) string {
	var kept []string
	for tag := range strings.SplitSeq(tags, ",") {
		if tag != "" && !appTags[tag] {
			kept = append(kept, tag)
		}
	}
	return strings.Join(kept, ",")
}

type linkedBuildKey struct {
	dir, goos, goarch, tags string
}

type linkedBuildResult struct {
	once    sync.Once
	linked  map[string]bool
	symbols map[string]bool
	err     error
}

var (
	linkedCacheMu  sync.Mutex
	linkedCache    = map[linkedBuildKey]*linkedBuildResult{}
	linkedBuildSem = make(chan struct{}, 2)
)

// linkedPackagesAndSymbolsOf also keeps concrete linker symbols for optional backend methods.
func linkedPackagesAndSymbolsOf(t *testing.T, dir, goos, goarch, tags string) (map[string]bool, map[string]bool) {
	t.Helper()
	if !fullmatrix.Builds(goos, goarch, moduleTags(tags)) {
		t.Skipf("this run does not build %s/%s with tags %q; %s names what it builds", goos, goarch, tags, fullmatrix.Env)
	}
	key := linkedBuildKey{dir: dir, goos: goos, goarch: goarch, tags: tags}
	linkedCacheMu.Lock()
	entry := linkedCache[key]
	if entry == nil {
		entry = &linkedBuildResult{}
		linkedCache[key] = entry
	}
	linkedCacheMu.Unlock()

	entry.once.Do(func() {
		// Serialize go build invocations inside moduletest so parallel subtests do
		// not launch 10+ concurrent cross-compilers that thrash the CPU and compile
		// overlapping uncached packages simultaneously. Omit -trimpath so builds
		// reuse the host/CI build cache (linker -dumpdep output is unaffected).
		linkedBuildSem <- struct{}{}
		defer func() { <-linkedBuildSem }()

		// The build skips VCS stamping: it needs no VCS metadata, which a checkout copied without usable git state cannot give. The caller's GOFLAGS, such as -trimpath, still apply, so the build shares its cache; the command line's -tags replaces theirs.
		// -s -w skips DWARF and symbol table emission on the discarded output binary while keeping -dumpdep identical.
		cmd := exec.Command("go", "build", "-p=2", "-buildvcs=false", "-tags="+tags, "-ldflags=-s -w -dumpdep", "-o", os.DevNull, dir)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
		if _, entry.err = fullmatrix.Inputs(cmd.Dir, cmd.Env, "-tags="+tags, dir); entry.err != nil {
			return
		}
		var dump bytes.Buffer
		cmd.Stderr = &dump
		if err := cmd.Run(); err != nil {
			entry.err = fmt.Errorf("go build: %v\n%s", err, dump.Bytes())
			return
		}
		linked := map[string]bool{}
		symbols := map[string]bool{}
		sc := bufio.NewScanner(&dump)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			from, to, ok := strings.Cut(sc.Text(), " -> ")
			if !ok {
				continue
			}
			to, _, _ = strings.Cut(to, " ")
			if pseudoSymbol(from) || pseudoSymbol(to) {
				continue
			}
			symbols[to] = true
			if pkg := symbolPackage(to); pkg != symbolPackage(from) {
				linked[pkg] = true
			}
		}
		entry.linked = linked
		entry.symbols = symbols
	})
	if entry.err != nil {
		t.Fatal(entry.err)
	}
	return entry.linked, entry.symbols
}

// pseudoSymbol reports whether sym is no code of its package's: the
// runner of inits, an init's task, or data the compiler names after
// where it first appeared, such as a string literal or a frame's layout.
func pseudoSymbol(sym string) bool {
	if sym == "go:main.inittasks" || strings.HasSuffix(sym, "..inittask") {
		return true
	}
	for _, s := range []string{"..stmp_", ".stkobj", ".opendefer", ".arginfo", ".argliveinfo", "..gobytes.", "..dict."} {
		if strings.Contains(sym, s) {
			return true
		}
	}
	return false
}

// symbolPackage returns the package of a linker symbol, such as
// "net/http" of "net/http.(*Client).Do" or of "type:*net/http.Client".
func symbolPackage(sym string) string {
	for _, prefix := range []string{"type:.eq.", "type:.hash.", "type:", "go:itab.", "go:"} {
		if rest, ok := strings.CutPrefix(sym, prefix); ok {
			sym = rest
			break
		}
	}
	sym = strings.TrimLeft(sym, "*(")
	slash := strings.LastIndexByte(sym, '/')
	if dot := strings.IndexByte(sym[slash+1:], '.'); dot >= 0 {
		return sym[:slash+1+dot]
	}
	return sym
}

// TestIOSPrivateAutomationLookupsAreGated verifies that iOS's private IOKit HID, BackBoardServices and UIKeyboardImpl lookups compile only under nsgotest or nsgoautomation, never in release or plain dev builds, and that watchOS's automation surface is gated the same way.
func TestIOSPrivateAutomationLookupsAreGated(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	listFiles := func(pkg, tags string) (dir string, files []string) {
		t.Helper()
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "ios", "arm64", true
		ctx.BuildTags = nil
		if tags != "" {
			ctx.BuildTags = strings.Split(tags, ",")
		}
		dir = filepath.Join(moduleRoot, filepath.FromSlash(strings.TrimPrefix(pkg, "./")))
		p, err := ctx.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("ImportDir(%s, tags=%q): %v", pkg, tags, err)
		}
		return p.Dir, p.GoFiles
	}
	privateTokens := []string{
		"IOHIDEvent",
		"BKSHIDEvent",
		"_enqueueHIDEvent:",
		"_contextId",
		"UIKeyboardImpl",
		"UIKeyboardInputMode",
	}
	for _, tags := range []string{"", "nsgodev"} {
		dir, files := listFiles("./internal/platform/ios", tags)
		for _, forbidden := range []string{"testhost.go", "testsurface.go", "deviceinput.go", "automation.go"} {
			if slices.Contains(files, forbidden) {
				t.Errorf("ios tags=%q compiled %s", tags, forbidden)
			}
		}
		if !slices.Contains(files, "automation_off.go") {
			t.Errorf("ios tags=%q did not compile automation_off.go", tags)
		}
		for _, name := range files {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			src := string(data)
			for _, tok := range privateTokens {
				if strings.Contains(src, tok) {
					t.Errorf("ios tags=%q file %s references private symbol %q", tags, name, tok)
				}
			}
		}
	}
	_, iosAuto := listFiles("./internal/platform/ios", "nsgodev,nsgoautomation")
	if !slices.Contains(iosAuto, "automation.go") || !slices.Contains(iosAuto, "testsurface.go") || !slices.Contains(iosAuto, "deviceinput.go") || slices.Contains(iosAuto, "testhost.go") || slices.Contains(iosAuto, "automation_off.go") {
		t.Errorf("ios automation files = %v", iosAuto)
	}
	_, iosTest := listFiles("./internal/platform/ios", "nsgotest")
	if !slices.Contains(iosTest, "testhost.go") || !slices.Contains(iosTest, "testsurface.go") || !slices.Contains(iosTest, "deviceinput.go") || !slices.Contains(iosTest, "automation_off.go") || slices.Contains(iosTest, "automation.go") {
		t.Errorf("ios test files = %v", iosTest)
	}

	for _, tags := range []string{"nsgowatch", "nsgowatch,nsgodev"} {
		_, files := listFiles("./internal/platform/watchos", tags)
		for _, forbidden := range []string{"testhost.go", "testsurface.go", "automation.go"} {
			if slices.Contains(files, forbidden) {
				t.Errorf("watchos tags=%q compiled %s", tags, forbidden)
			}
		}
	}
	_, watchAuto := listFiles("./internal/platform/watchos", "nsgowatch,nsgodev,nsgoautomation")
	if !slices.Contains(watchAuto, "automation.go") || !slices.Contains(watchAuto, "testsurface.go") || slices.Contains(watchAuto, "testhost.go") {
		t.Errorf("watchos automation files = %v", watchAuto)
	}
	_, watchTest := listFiles("./internal/platform/watchos", "nsgowatch,nsgotest")
	if !slices.Contains(watchTest, "testhost.go") || !slices.Contains(watchTest, "testsurface.go") || slices.Contains(watchTest, "automation.go") {
		t.Errorf("watchos test files = %v", watchTest)
	}
}

// TestIOSDownloadsLinkOnUse verifies that iOS cold-start download journal
// restoration (apple.ConfigureDownloads and apple.HandleDownloadEvents, with
// encoding/json) compiles into internal/platform/ios only when nsgo_nodownloads
// and tvos are absent, so release builds without download usage and all tvOS
// builds leave the download host unlinked while apps that use downloads keep
// cold-start background session reattachment.
func TestIOSDownloadsLinkOnUse(t *testing.T) {
	listFiles := func(tags string) (dir string, files []string) {
		t.Helper()
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "ios", "arm64", true
		ctx.BuildTags = nil
		if tags != "" {
			ctx.BuildTags = strings.Split(tags, ",")
		}
		dir = filepath.Join(moduleRoot, "internal", "platform", "ios")
		p, err := ctx.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("ImportDir(internal/platform/ios, tags=%q): %v", tags, err)
		}
		return p.Dir, p.GoFiles
	}

	downloadSymbols := []string{"ConfigureDownloads", "HandleDownloadEvents"}
	for _, tags := range []string{"", "nsgodev"} {
		dir, files := listFiles(tags)
		if !slices.Contains(files, "download.go") {
			t.Errorf("ios tags=%q did not compile download.go", tags)
		}
		if slices.Contains(files, "download_off.go") {
			t.Errorf("ios tags=%q compiled download_off.go", tags)
		}
		data, err := os.ReadFile(filepath.Join(dir, "download.go"))
		if err != nil {
			t.Fatal(err)
		}
		src := string(data)
		for _, sym := range downloadSymbols {
			if !strings.Contains(src, "apple."+sym) {
				t.Errorf("ios tags=%q download.go missing apple.%s", tags, sym)
			}
		}
	}

	for _, tags := range []string{"nsgo_nodownloads", "tvos", "tvos,nsgo_nodownloads"} {
		dir, files := listFiles(tags)
		if slices.Contains(files, "download.go") {
			t.Errorf("ios tags=%q compiled download.go", tags)
		}
		if !slices.Contains(files, "download_off.go") {
			t.Errorf("ios tags=%q did not compile download_off.go", tags)
		}
		for _, name := range files {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			src := string(data)
			for _, sym := range downloadSymbols {
				if strings.Contains(src, sym) {
					t.Errorf("ios tags=%q file %s references %s", tags, name, sym)
				}
			}
		}
	}
}

// TestMiniProgramAutomationIsGated verifies that mini-program automation hooks (automation.go and testsurface.go) compile only with nsgoautomation and stay absent from release and plain dev builds.
func TestMiniProgramAutomationIsGated(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	listFiles := func(pkg, tags string) []string {
		t.Helper()
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "js", "wasm", false
		ctx.BuildTags = nil
		if tags != "" {
			ctx.BuildTags = strings.Split(tags, ",")
		}
		dir := filepath.Join(moduleRoot, filepath.FromSlash(strings.TrimPrefix(pkg, "./")))
		p, err := ctx.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("ImportDir(%s, tags=%q): %v", pkg, tags, err)
		}
		return p.GoFiles
	}
	for _, tags := range []string{"nsgominiprogram,nsgo_noshader", "nsgominiprogram,nsgo_noshader,nsgodev"} {
		files := listFiles("./internal/platform/miniprogram", tags)
		for _, forbidden := range []string{"automation.go", "testsurface.go"} {
			if slices.Contains(files, forbidden) {
				t.Errorf("miniprogram tags=%q compiled %s", tags, forbidden)
			}
		}
		if !slices.Contains(files, "automation_off.go") {
			t.Errorf("miniprogram tags=%q did not compile automation_off.go", tags)
		}
	}
	autoFiles := listFiles("./internal/platform/miniprogram", "nsgominiprogram,nsgo_noshader,nsgodev,nsgoautomation")
	if !slices.Contains(autoFiles, "automation.go") || !slices.Contains(autoFiles, "testsurface.go") || slices.Contains(autoFiles, "automation_off.go") {
		t.Errorf("miniprogram automation files = %v", autoFiles)
	}
	// A mini game builds the same package with nsgominigame: its screen surface instead of the mini program's.
	game := listFiles("./internal/platform/miniprogram", "nsgominiprogram,nsgominigame,nsgo_noshader")
	program := listFiles("./internal/platform/miniprogram", "nsgominiprogram,nsgo_noshader")
	if !slices.Contains(game, "minigame.go") || slices.Contains(game, "run.go") || !slices.Contains(game, "automation_off.go") {
		t.Errorf("minigame files = %v", game)
	}
	// A mini game's dev build with the automation screenshots through the screen painter; without it, the automation stays out.
	for _, tags := range []string{"nsgominiprogram,nsgominigame,nsgo_noshader", "nsgominiprogram,nsgominigame,nsgo_noshader,nsgodev"} {
		if files := listFiles("./internal/platform/miniprogram", tags); slices.Contains(files, "automation.go") || slices.Contains(files, "testsurface.go") {
			t.Errorf("minigame tags=%q compiled the automation: %v", tags, files)
		}
	}
	gameAuto := listFiles("./internal/platform/miniprogram", "nsgominiprogram,nsgominigame,nsgo_noshader,nsgodev,nsgoautomation")
	if !slices.Contains(gameAuto, "automation.go") || slices.Contains(gameAuto, "automation_off.go") || !slices.Contains(gameAuto, "minigame.go") {
		t.Errorf("minigame automation files = %v", gameAuto)
	}
	if slices.Contains(program, "minigame.go") || !slices.Contains(program, "run.go") {
		t.Errorf("miniprogram files = %v", program)
	}
	linked := linkedPackages(t, "js", "wasm", "nsgominiprogram,nsgo_noshader")
	for _, pkg := range []string{"testing", "github.com/nsgo-dev/nsgo/nsgotest", "github.com/nsgo-dev/nsgo/internal/automation", "net/http", "image/png"} {
		if linked[pkg] {
			t.Errorf("release minimal mini-program build unexpectedly links %s", pkg)
		}
	}
}

// TestGPUShaderTranslatorImports verifies that package gpu imports only the
// shader translators its target platform can run, while nsgotest, nsgocheck and
// nsgo_allshaders import all four translators (and nsgo_noshader imports none).
func TestGPUShaderTranslatorImports(t *testing.T) {
	const (
		mslPkg  = modulePath + "/internal/shaderir/msl"
		hlslPkg = modulePath + "/internal/shaderir/hlsl"
		glslPkg = modulePath + "/internal/shaderir/glsl"
		wgslPkg = modulePath + "/internal/shaderir/wgsl"
	)
	allTranslators := []string{mslPkg, hlslPkg, glslPkg, wgslPkg}
	dir := filepath.Join(moduleRoot, "gpu")

	cases := []struct {
		name, goos, goarch, tags string
		want                     []string
	}{
		{name: "web_release", goos: "js", goarch: "wasm", want: []string{glslPkg, wgslPkg}},
		{name: "web_dev", goos: "js", goarch: "wasm", tags: "nsgodev", want: []string{glslPkg, wgslPkg}},
		{name: "minigame_webgl", goos: "js", goarch: "wasm", tags: "nsgominiprogram,nsgominigame", want: []string{glslPkg}},
		{name: "miniprogram_noshader", goos: "js", goarch: "wasm", tags: "nsgominiprogram,nsgo_noshader"},
		{name: "harmonyos", goos: "js", goarch: "wasm", tags: "nsgoharmony", want: []string{glslPkg}},
		{name: "darwin", goos: "darwin", goarch: "arm64", want: []string{mslPkg}},
		{name: "ios", goos: "ios", goarch: "arm64", want: []string{mslPkg}},
		{name: "windows", goos: "windows", goarch: "amd64", want: []string{hlslPkg, glslPkg}},
		{name: "linux", goos: "linux", goarch: "amd64", want: []string{glslPkg}},
		{name: "android", goos: "android", goarch: "arm64", want: []string{glslPkg}},
		{name: "web_allshaders", goos: "js", goarch: "wasm", tags: "nsgo_allshaders", want: allTranslators},
		{name: "web_nsgocheck", goos: "js", goarch: "wasm", tags: "nsgocheck", want: allTranslators},
		{name: "web_nsgotest", goos: "js", goarch: "wasm", tags: "nsgotest", want: allTranslators},
		{name: "darwin_allshaders", goos: "darwin", goarch: "arm64", tags: "nsgo_allshaders", want: allTranslators},
		{name: "noshader_overrides_allshaders", goos: "darwin", goarch: "arm64", tags: "nsgo_noshader,nsgo_allshaders"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = tc.goos, tc.goarch, false
			ctx.BuildTags = nil
			if tc.tags != "" {
				ctx.BuildTags = strings.Split(tc.tags, ",")
			}
			p, err := ctx.ImportDir(dir, 0)
			if err != nil {
				t.Fatalf("ImportDir(gpu, %s/%s tags=%q): %v", tc.goos, tc.goarch, tc.tags, err)
			}
			for _, pkg := range allTranslators {
				got := slices.Contains(p.Imports, pkg)
				want := slices.Contains(tc.want, pkg)
				if got != want {
					t.Errorf("gpu on %s/%s (tags=%q) imports %s = %t, want %t", tc.goos, tc.goarch, tc.tags, pkg, got, want)
				}
			}
		})
	}
}

// TestGPUAppShaderTranslatorLinks builds testdata/gpuapp (which compiles WGSL
// pipelines through gpu.PipelineCache) and verifies that Go's linker keeps only
// the shader translators each target can run, while nsgo_allshaders links all four.
func TestGPUAppShaderTranslatorLinks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	const (
		mslPkg  = modulePath + "/internal/shaderir/msl"
		hlslPkg = modulePath + "/internal/shaderir/hlsl"
		glslPkg = modulePath + "/internal/shaderir/glsl"
		wgslPkg = modulePath + "/internal/shaderir/wgsl"
	)
	allTranslators := []string{mslPkg, hlslPkg, glslPkg, wgslPkg}
	appDir := moduleRoot + "/testdata/gpuapp"

	for _, tc := range []struct {
		name, goos, goarch, tags string
		want                     []string
	}{
		{name: "web", goos: "js", goarch: "wasm", want: []string{glslPkg, wgslPkg}},
		{name: "minigame_webgl", goos: "js", goarch: "wasm", tags: "nsgominiprogram,nsgominigame", want: []string{glslPkg}},
		{name: "darwin_arm64", goos: "darwin", goarch: "arm64", want: []string{mslPkg}},
		{name: "windows_amd64", goos: "windows", goarch: "amd64", want: []string{hlslPkg, glslPkg}},
		{name: "linux_amd64", goos: "linux", goarch: "amd64", want: []string{glslPkg}},
		{name: "android_arm64", goos: "android", goarch: "arm64", want: []string{glslPkg}},
		{name: "web_allshaders", goos: "js", goarch: "wasm", tags: "nsgo_allshaders", want: allTranslators},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			linked := linkedPackagesOf(t, appDir, tc.goos, tc.goarch, tc.tags)
			for _, pkg := range allTranslators {
				got := linked[pkg]
				want := slices.Contains(tc.want, pkg)
				if got != want {
					t.Errorf("gpuapp on %s/%s (tags=%q) links %s = %t, want %t", tc.goos, tc.goarch, tc.tags, pkg, got, want)
				}
			}
		})
	}
}

// TestSoftwareGPUNeedsNoLinkedTranslator runs testdata/softgpucache without nsgotest's tags, so the software GPU creates a storage-buffer pipeline with a PipelineCache attached while only the host's app-build translators are linked: GLSL 3.30 and ES 3.00 on Linux, which reject storage buffers (#3686).
func TestSoftwareGPUNeedsNoLinkedTranslator(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	cmd := exec.Command("go", "run", "-buildvcs=false", "./testdata/softgpucache")
	cmd.Dir = moduleRoot
	// An empty -tags after the caller's GOFLAGS drops their tags, nsgotest's among them, and keeps the rest, such as -trimpath.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS="+strings.TrimSpace(os.Getenv("GOFLAGS")+" -tags="))
	if _, err := fullmatrix.Inputs(cmd.Dir, cmd.Env, "./testdata/softgpucache"); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go run ./testdata/softgpucache: %v\n%s", err, out)
	}
}

// TestReleaseBuildsExcludeDevReloadHandoff proves that production builds (without
// the nsgodev tag) exclude all dev-reload, state-preservation, and handoff source
// files, linker symbols, and endpoint/environment string literals across targets (#3767).
func TestReleaseBuildsExcludeDevReloadHandoff(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}

	// 1. Build-tag file exclusion: without nsgodev, no dev reload/state/handoff
	// source file may compile on any target.
	gatedFiles := []struct {
		pkg       string
		forbidden []string
		required  []string
		goosOnly  string
	}{
		{pkg: "internal/dev", forbidden: []string{"state.go", "client.go", "devtools.go"}, required: []string{"none.go"}},
		{pkg: "internal/devtools", forbidden: []string{"state.go"}},
		{pkg: "core", forbidden: []string{"devkeep_on.go"}, required: []string{"devkeep_off.go"}},
		{pkg: "internal/platform/macos", forbidden: []string{"dev_window_frame.go"}, required: []string{"dev_window_frame_off.go"}, goosOnly: "darwin"},
		{pkg: "internal/platform/windows", forbidden: []string{"dev_window_frame.go"}, required: []string{"dev_window_frame_off.go"}, goosOnly: "windows"},
		{pkg: "internal/platform/linux", forbidden: []string{"dev_window_frame.go"}, required: []string{"dev_window_frame_off.go"}, goosOnly: "linux"},
	}
	for _, target := range linkTargets {
		goos, goarch := target[0], target[1]
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = goos, goarch, false
		ctx.BuildTags = nil
		for _, g := range gatedFiles {
			if g.goosOnly != "" && g.goosOnly != goos {
				continue
			}
			dir := filepath.Join(moduleRoot, filepath.FromSlash(g.pkg))
			p, err := ctx.ImportDir(dir, 0)
			if err != nil {
				t.Fatalf("ImportDir(%s, %s/%s): %v", g.pkg, goos, goarch, err)
			}
			for _, f := range g.forbidden {
				if slices.Contains(p.GoFiles, f) {
					t.Errorf("release build (%s/%s) compiled %s/%s", goos, goarch, g.pkg, f)
				}
			}
			for _, f := range g.required {
				if !slices.Contains(p.GoFiles, f) {
					t.Errorf("release build (%s/%s) did not compile %s/%s", goos, goarch, g.pkg, f)
				}
			}
		}
	}

	// 2. Linker symbol exclusion across all targets (and positive check under nsgodev
	// so symbol name drift cannot silently turn this check into a no-op).
	forbiddenSyms := []string{
		modulePath + "/internal/dev.startDevState",
		modulePath + "/internal/dev.startDevReady",
		modulePath + "/internal/dev.ackHandoff",
		modulePath + "/internal/dev.(*devStateWriter).flush",
		modulePath + "/internal/devtools.LoadState",
		modulePath + "/internal/devtools.WriteState",
		modulePath + "/internal/devtools.ReadState",
		modulePath + "/internal/devtools.FlushState",
		modulePath + "/core.(*Tree).recordDevWindowState",
		modulePath + "/core.(*runtime).restoreDevWindowState",
		modulePath + "/internal/platform/macos.(*devWindowFrame).restore",
		modulePath + "/internal/platform/windows.(*devWindowFrame).restore",
		modulePath + "/internal/platform/linux.(*devWindowFrame).restore",
	}
	devPositiveSyms := []string{
		modulePath + "/internal/dev.startDevState",
		modulePath + "/internal/dev.startDevReady",
	}
	for _, target := range linkTargets {
		t.Run("symbols_"+target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			_, relSyms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/minimal", target[0], target[1], "")
			for _, sym := range forbiddenSyms {
				if relSyms[sym] {
					t.Errorf("production build (%s/%s) links dev reload/handoff symbol %s", target[0], target[1], sym)
				}
			}
			_, devSyms := linkedPackagesAndSymbolsOf(t, moduleRoot+"/testdata/minimal", target[0], target[1], "nsgodev")
			for _, sym := range devPositiveSyms {
				if !devSyms[sym] {
					t.Errorf("dev build (%s/%s) does not link %s; check symbol names", target[0], target[1], sym)
				}
			}
		})
	}

	// 3. Binary payload check: build desktop production binaries and confirm zero
	// dev-reload/handoff endpoint or environment strings appear in the output.
	forbiddenStrings := []string{
		"/_nsgo/state",
		"/_nsgo/handoff",
		"/_nsgo/ready",
		"/_nsgo/metrics",
		"NSGO_DEV_READY_ID",
		"NSGO_DEV_WINDOW_FRAME_FILE",
	}
	for _, target := range [][2]string{{"darwin", "arm64"}, {"windows", "amd64"}, {"linux", "amd64"}} {
		t.Run("binary_"+target[0]+"_"+target[1], func(t *testing.T) {
			t.Parallel()
			if !fullmatrix.Builds(target[0], target[1], "") {
				t.Skipf("this run does not build %s/%s; %s names what it builds", target[0], target[1], fullmatrix.Env)
			}
			outBin := filepath.Join(t.TempDir(), "minimal")
			cmd := exec.Command("go", "build", "-p=2", "-buildvcs=false", "-ldflags=-s -w", "-o", outBin, moduleRoot+"/testdata/minimal")
			cmd.Env = append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED=0")
			if _, err := fullmatrix.Inputs(cmd.Dir, cmd.Env, moduleRoot+"/testdata/minimal"); err != nil {
				t.Fatal(err)
			}
			linkedBuildSem <- struct{}{}
			out, err := cmd.CombinedOutput()
			<-linkedBuildSem
			if err != nil {
				t.Fatalf("go build (%s/%s): %v\n%s", target[0], target[1], err, out)
			}
			raw, err := os.ReadFile(outBin)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range forbiddenStrings {
				if bytes.Contains(raw, []byte(s)) {
					t.Errorf("production binary (%s/%s) contains dev reload/handoff string %q", target[0], target[1], s)
				}
			}
		})
	}
}

// TestIOSGalleryCrypto checks the device dependency graph without linking a simulator binary or requiring an Apple SDK.
func TestIOSGalleryCrypto(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command")
	}
	// The store channel enables update checks even when the project's default build omits them.
	for _, tc := range []struct{ name, tags string }{
		{"default", "nsgo_noupdates"},
		{"store", "nsgo_release,nsgo_nocustomcursor,nsgo_noscancode,nsgo_nobuttonbusy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "-tags="+tc.tags, "-f", "{{.ImportPath}}", modulePath+"/examples/gallery")
			cmd.Dir = moduleRoot
			cmd.Env = append(os.Environ(), "GOOS=ios", "GOARCH=arm64", "CGO_ENABLED=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list: %v\n%s", err, out)
			}
			deps := strings.Fields(string(out))
			for _, pkg := range []string{"crypto/internal/fips140/aes", "crypto/aes", "crypto/tls", "crypto/rand", "crypto/sha256"} {
				if slices.Contains(deps, pkg) {
					t.Errorf("iOS Gallery imports %s", pkg)
				}
			}
		})
	}
}
