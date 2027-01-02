package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	keyboardAppex          = "Keyboard.appex"
	keyboardExecutable     = "Keyboard"
	keyboardPrincipalClass = "NSGoKeyboardController"
	keyboardPkgPath        = "github.com/nsgo-dev/nsgo/keyboard"
)

// iosKeyboardOverlay is injected into the user's keyboard main package when
// building the iOS c-archive so the Go static initializer registers
// NSGoKeyboardController before NSExtensionMain looks it up.
const iosKeyboardOverlay = `// Added by nsgo build for the iOS keyboard extension.
package main

import "C"

import nsgokeyboard "github.com/nsgo-dev/nsgo"

func init() { nsgokeyboard.StartKeyboardExtension(main) }
`

func (p *project) iosKeyboard() bool {
	return p.Keyboard != nil && p.clipParent == ""
}

func iosKeyboardPath(app string) string {
	return filepath.Join(app, "PlugIns", keyboardAppex)
}

func (p *project) keyboardLdflags() []string {
	if p.Keyboard == nil {
		return nil
	}
	flags := []string{
		xflag(keyboardPkgPath+".id", p.Keyboard.ID),
		xflag(keyboardPkgPath+".name", p.Keyboard.Name),
	}
	if p.Appearance != "" {
		flags = append(flags, xflag(keyboardPkgPath+".appearance", p.Appearance))
	}
	return flags
}

func iosKeyboardInfo(p *project, platform map[string]any) map[string]any {
	out := map[string]any{
		"CFBundleIdentifier":            p.Keyboard.ID,
		"CFBundleName":                  p.Keyboard.Name,
		"CFBundleInfoDictionaryVersion": "6.0",
		"CFBundleDisplayName":           p.Keyboard.Name,
		"CFBundleExecutable":            keyboardExecutable,
		"CFBundlePackageType":           "XPC!",
		"CFBundleShortVersionString":    p.Version,
		"CFBundleVersion":               p.BundleVersion(),
		"MinimumOSVersion":              iOS.minimum,
		"UIDeviceFamily":                p.IOSDeviceFamilies(),
		"NSExtension": map[string]any{
			"NSExtensionPointIdentifier": "com.apple.keyboard-service",
			"NSExtensionPrincipalClass":  keyboardPrincipalClass,
			"NSExtensionAttributes": map[string]any{
				"IsASCIICapable":     p.Keyboard.IsASCIICapable(),
				"PrefersRightToLeft": false,
				"PrimaryLanguage":    p.Keyboard.Language,
				"RequestsOpenAccess": p.Keyboard.OpenAccess,
			},
		},
	}
	maps.Copy(out, platform)
	return out
}

// addIOSKeyboard compiles keyboard.main as an iOS static archive with an
// injected init overlay, links it into PlugIns/Keyboard.appex/Keyboard with
// _NSExtensionMain as entry point, writes Info.plist and resources, and ad-hoc
// signs it for the simulator.
func addIOSKeyboard(ctx context.Context, p *project, app string, env []string, simulator bool) error {
	if !p.iosKeyboard() {
		return nil
	}
	stage(ctx, "building the keyboard extension")
	dir, err := os.MkdirTemp("", "nsgo-keyboard-extension-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	pkgDir, err := keyboardPackageDir(ctx, p, env)
	if err != nil {
		return err
	}
	overlaySrc := filepath.Join(dir, "zz_nsgo_keyboard_ios.go")
	if err := os.WriteFile(overlaySrc, []byte(iosKeyboardOverlay), 0o600); err != nil {
		return err
	}
	overlayFile, err := writeKeyboardOverlay(dir, pkgDir, "zz_nsgo_keyboard_ios.go", overlaySrc)
	if err != nil {
		return err
	}

	appex := iosKeyboardPath(app)
	if err := os.MkdirAll(appex, 0o755); err != nil {
		return err
	}
	archive := filepath.Join(dir, "keyboard.a")
	tags, err := goTags(ctx, p, env)
	if err != nil {
		return err
	}
	tags = append(tags, "nsgokeyboard")
	args := append([]string{"build"}, tagsArgs(tags)...)
	args = append(args, "-overlay", overlayFile, "-buildmode=c-archive")
	var ldflags []string
	if p.Release {
		args = append(args, "-trimpath", "-buildvcs=false")
		ldflags = append(ldflags, "-s", "-w")
	}
	allFlags := append([]string{}, p.Build.LDFlags...)
	allFlags = append(allFlags, p.identityLdflags())
	allFlags = append(allFlags, p.keyboardLdflags()...)
	if p.Release {
		allFlags = append(allFlags, "-X "+corePath+".appRelease=1")
	}
	allFlags = append(allFlags, ldflags...)
	args = append(args, "-ldflags", strings.Join(allFlags, " "), "-o", archive, "--", p.Keyboard.Main)
	if err := goTool(ctx, p.Dir, env, args...); err != nil {
		return fmt.Errorf("keyboard: %s: %w", p.Keyboard.Main, err)
	}

	cc := envValue(env, "CC")
	if len(cc) == 0 {
		return fmt.Errorf("the keyboard extension needs CC in the build environment")
	}
	executable := filepath.Join(appex, keyboardExecutable)
	if err := run(ctx, cc[0], shareLinkArgs(cc[1:], archive, executable)...); err != nil {
		return err
	}
	if err := checkShareEntry(executable); err != nil {
		return fmt.Errorf("keyboard extension: %w", err)
	}
	if err := copyResources(p, appex); err != nil {
		return err
	}
	platform, err := appleBuildInfo(ctx, iOS, simulator)
	if err != nil {
		return err
	}
	if platform == nil {
		platform = map[string]any{}
	}
	platform["CFBundleSupportedPlatforms"] = []any{iOS.platformName(simulator)}
	if simulator {
		platform["DTPlatformName"] = "iphonesimulator"
	}
	if err := os.WriteFile(filepath.Join(appex, "Info.plist"), encodePlist(iosKeyboardInfo(p, platform)), 0o644); err != nil {
		return err
	}
	if err := p.writePrivacyManifest(appex); err != nil {
		return err
	}
	if !simulator {
		return nil
	}
	return run(ctx, "codesign", "--force", "--sign", "-", appex)
}

func keyboardPackageDir(ctx context.Context, p *project, env []string) (string, error) {
	out, err := execute(ctx, processCommand{
		name: "go",
		args: []string{"list", "-f", "{{.Dir}}", "--", p.Keyboard.Main},
		dir:  p.Dir,
		env:  append(os.Environ(), env...),
	})
	if err != nil {
		return "", fmt.Errorf("keyboard.main %s: %w", p.Keyboard.Main, err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("keyboard.main %s resolved to no directory", p.Keyboard.Main)
	}
	return dir, nil
}

func writeKeyboardOverlay(tempDir, pkgDir, name, replacement string) (string, error) {
	replace := map[string]string{
		filepath.Join(pkgDir, name): replacement,
	}
	if realDir, err := filepath.EvalSymlinks(pkgDir); err == nil && realDir != pkgDir {
		replace[filepath.Join(realDir, name)] = replacement
	}
	data, err := json.Marshal(struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: replace})
	if err != nil {
		return "", err
	}
	path := filepath.Join(tempDir, "overlay.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func signIOSKeyboard(ctx context.Context, p *project, app, identity string) error {
	appex := iosKeyboardPath(app)
	if _, err := os.Stat(appex); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if p.Sign.KeyboardProfile == "" {
		return fmt.Errorf("the keyboard extension %s needs sign.keyboard_profile, its own provisioning profile", p.Keyboard.ID)
	}
	data, err := os.ReadFile(p.Sign.KeyboardProfile)
	if err != nil {
		return err
	}
	profile, err := readProfile(ctx, data)
	if err != nil {
		return fmt.Errorf("sign.keyboard_profile: %w", err)
	}
	entitlements, ok := profile["Entitlements"].(map[string]any)
	if !ok {
		return fmt.Errorf("sign.keyboard_profile has no entitlements")
	}
	id := p.Keyboard.ID
	appID, _ := entitlements["application-identifier"].(string)
	if !profileAllows(appID, id) {
		return fmt.Errorf("sign.keyboard_profile is for %s, not %s", appID, id)
	}
	entitlements["application-identifier"] = signedAppID(appID, id)
	if p.Keyboard.OpenAccess {
		if groups, _ := entitlements["com.apple.security.application-groups"].([]any); slices.Contains(groups, any(p.appGroup())) {
			entitlements["com.apple.security.application-groups"] = []any{p.appGroup()}
		}
	}
	if err := p.claimKeychainAccessGroups(entitlements, entitlements, id, "sign.keyboard_profile"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(appex, "embedded.mobileprovision"), data, 0o644); err != nil {
		return err
	}
	ents, err := writeEntitlements(entitlements)
	if err != nil {
		return err
	}
	defer os.Remove(ents)
	return run(ctx, "codesign", "--force", "--sign", identity, "--entitlements", ents, "--generate-entitlement-der", appex)
}
