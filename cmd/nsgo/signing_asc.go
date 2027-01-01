package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
)

// Apple App Store Connect signing: registers missing bundle IDs for the app
// and its extensions, enables the capabilities nsgo.yaml asks for, selects or
// creates distribution (and macOS installer) certificates, and downloads or
// regenerates App Store provisioning profiles into the tool's cache.
//
// Follows App-Store-Connect-CLI (https://github.com/rorkai/App-Store-Connect-CLI,
// MIT, see NOTICE) for App Store Connect API bundle ID, capability, CSR,
// certificate and profile workflows.

const (
	appleCertEnv                  = "NSGO_APPLE_CERTIFICATE"
	appleCertPasswordEnv          = "NSGO_APPLE_CERTIFICATE_PASSWORD"
	appleInstallerCertEnv         = "NSGO_APPLE_INSTALLER_CERTIFICATE"
	appleInstallerCertPasswordEnv = "NSGO_APPLE_INSTALLER_CERTIFICATE_PASSWORD"

	ascMaxProfileNameLength    = 64
	ascProfileNameHashLen      = 6
	ascMaxProfileNameRotations = 20
	ascMaxPaginationPages      = 100
)

// signingUserCacheDir returns the OS user cache directory; tests may replace
// it to avoid touching the real user cache.
var signingUserCacheDir = os.UserCacheDir

// appleSigningOptions configures runAppleSigning.
type appleSigningOptions struct {
	targets       []string
	dryRun        bool
	cacheDir      string
	client        *appStoreClient
	now           func() time.Time
	keychainSHA1s func(context.Context) ([]string, error)
	out           io.Writer
}

func runSignCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	target := fs.String("target", "", "comma-separated Apple `targets`: ios, tvos, watchos or macos (default: Apple targets in nsgo.yaml's build.targets)")
	dryRun := fs.Bool("dry-run", false, "print which bundle IDs, capabilities, certificates and profiles would be created or regenerated without changing anything")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	p, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	var targets []string
	if *target != "" {
		targets = strings.Split(*target, ",")
	}
	return runAppleSigning(ctx, p, appleSigningOptions{
		targets: targets,
		dryRun:  *dryRun,
		out:     os.Stderr,
	})
}

// appleSigningCacheDir returns the directory holding cached Apple signing
// profiles and generated CSR keys.
func appleSigningCacheDir(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	root, err := signingUserCacheDir()
	if err != nil {
		return "", fmt.Errorf("signing cache directory: %w", err)
	}
	return filepath.Join(root, "nsgo", "signing"), nil
}

// cachedAppleProfilePath returns the cache path for one target's bundle ID
// provisioning profile.
func cachedAppleProfilePath(cacheDir, target, bundleID string) string {
	ext := ".mobileprovision"
	if target == "macos" {
		ext = ".provisionprofile"
	}
	return filepath.Join(cacheDir, target, bundleID+ext)
}

// withCachedAppleProfiles returns a shallow copy of p whose unset sign.*
// profile paths for target are populated from the tool's signing cache when
// those cached files exist on disk.
func (p *project) withCachedAppleProfiles(target string) *project {
	cacheDir, err := appleSigningCacheDir("")
	if err != nil {
		return p
	}
	return p.withCachedAppleProfilesFrom(target, cacheDir)
}

func (p *project) withCachedAppleProfilesFrom(target, cacheDir string) *project {
	norm, ok := normalizeAppleSignTarget(target)
	if !ok {
		return p
	}
	specs := p.appleSigningSpecs([]string{norm}, cacheDir)
	if len(specs) == 0 {
		return p
	}
	q := *p
	changed := false
	fill := func(dst *string, path string) {
		if *dst != "" {
			return
		}
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			*dst = path
			changed = true
		}
	}
	for _, spec := range specs {
		switch spec.profileKey {
		case "profile":
			fill(&q.Sign.Profile, spec.cachePath)
		case "watch_profile":
			fill(&q.Sign.WatchProfile, spec.cachePath)
		case "widgets_profile":
			fill(&q.Sign.WidgetsProfile, spec.cachePath)
		case "share_profile":
			fill(&q.Sign.ShareProfile, spec.cachePath)
		case "clip_profile":
			fill(&q.Sign.ClipProfile, spec.cachePath)
		case "asset_packs_profile":
			fill(&q.Sign.AssetPacksProfile, spec.cachePath)
		case "keyboard_profile":
			fill(&q.Sign.KeyboardProfile, spec.cachePath)
		case "macos_profile":
			fill(&q.Sign.MacOSProfile, spec.cachePath)
		case "quicklook_profile":
			fill(&q.Sign.QuickLookProfile, spec.cachePath)
		case "quicklook_thumbnail_profile":
			fill(&q.Sign.QuickLookThumbnailProfile, spec.cachePath)
		}
	}
	if !changed {
		return p
	}
	return &q
}

// normalizeAppleSignTarget maps a CLI or build target name to one of the four
// Apple store signing target groups: ios, tvos, watchos or macos.
func normalizeAppleSignTarget(t string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "ios":
		return "ios", true
	case "tvos":
		return "tvos", true
	case "watchos":
		return "watchos", true
	case "macos", "macos_arm64", "macos_x64", "macos_universal":
		return "macos", true
	default:
		return "", false
	}
}

func resolveAppleSignTargets(p *project, requested []string) ([]string, error) {
	if len(requested) > 0 {
		var out []string
		for _, raw := range requested {
			t, ok := normalizeAppleSignTarget(raw)
			if !ok {
				return nil, fmt.Errorf("sign: unsupported target %q; use ios, tvos, watchos or macos", raw)
			}
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
		return out, nil
	}
	expanded, err := expandTargets(p.Build.Targets)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, raw := range expanded {
		if t, ok := normalizeAppleSignTarget(raw); ok && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("sign: no Apple store targets in build.targets; pass -target ios, tvos, watchos or macos")
	}
	return out, nil
}

// ascCapabilitySpec describes a capability a bundle ID needs in App Store Connect.
type ascCapabilitySpec struct {
	capabilityType string
	settings       []ascCapabilitySetting
}

type ascCapabilitySetting struct {
	Key     string                `json:"key"`
	Options []ascCapabilityOption `json:"options,omitempty"`
}

type ascCapabilityOption struct {
	Key     string `json:"key"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// appleProfileSpec describes one bundle ID and provisioning profile required
// by nsgo.yaml for an Apple store target.
type appleProfileSpec struct {
	target       string // ios, tvos, watchos, macos
	bundleID     string
	bundleName   string
	platform     string // IOS or MAC_OS
	profileType  string // IOS_APP_STORE, TVOS_APP_STORE, MAC_APP_STORE
	profileKey   string // sign.* key name, e.g. "profile", "widgets_profile"
	cachePath    string
	capabilities []ascCapabilitySpec
	// Required profile entitlement checks for verifying whether an existing
	// profile already grants everything nsgo.yaml asks for.
	requireAppGroup        string
	requireSignInWithApple bool
	requireAssociatedDom   []string
	requireCloudKV         bool
	requireCloudContainers []string
	requirePush            bool
	requireAppClipParent   bool
	requireAppClipChild    bool
}

func (p *project) appleSigningSpecs(targets []string, cacheDir string) []appleProfileSpec {
	var specs []appleProfileSpec
	cloud := p.cloudSettings()

	addCap := func(list *[]ascCapabilitySpec, capType string, settings ...ascCapabilitySetting) {
		for _, c := range *list {
			if c.capabilityType == capType {
				return
			}
		}
		*list = append(*list, ascCapabilitySpec{capabilityType: capType, settings: settings})
	}

	for _, target := range targets {
		switch target {
		case "ios":
			main := appleProfileSpec{
				target:      "ios",
				bundleID:    p.ID,
				bundleName:  sanitizeBundleIDName(p.Name, "", p.ID),
				platform:    "IOS",
				profileType: "IOS_APP_STORE",
				profileKey:  "profile",
				cachePath:   cachedAppleProfilePath(cacheDir, "ios", p.ID),
			}
			if p.needsIOSAppGroup() || len(p.Mobile.AssetPacks) > 0 || p.Apple.AppGroup != "" {
				addCap(&main.capabilities, "APP_GROUPS")
				main.requireAppGroup = p.appGroup()
			}
			if p.Apple.SignInWithApple {
				addCap(&main.capabilities, "APPLE_ID_AUTH")
				main.requireSignInWithApple = true
			}
			if len(p.AppLinks) > 0 {
				addCap(&main.capabilities, "ASSOCIATED_DOMAINS")
				for _, host := range p.AppLinks {
					main.requireAssociatedDom = append(main.requireAssociatedDom, "applinks:"+host)
				}
			}
			if p.cloudEnabled() {
				addCap(&main.capabilities, "ICLOUD")
				main.requireCloudKV = cloud.KVStore
				main.requireCloudContainers = slices.Clone(cloud.Containers)
			}
			if a := p.LiveActivities; a.Enabled && (a.Push == nil || *a.Push) {
				addCap(&main.capabilities, "PUSH_NOTIFICATIONS")
				main.requirePush = true
			}
			if p.Apple.Purchases {
				addCap(&main.capabilities, "IN_APP_PURCHASE")
			}
			if p.AppClip != nil {
				main.requireAppClipParent = true
			}
			specs = append(specs, main)

			if p.iosExtension() {
				id := p.ID + ".widgets"
				s := appleProfileSpec{
					target:          "ios",
					bundleID:        id,
					bundleName:      sanitizeBundleIDName(p.Name, "Widgets", id),
					platform:        "IOS",
					profileType:     "IOS_APP_STORE",
					profileKey:      "widgets_profile",
					cachePath:       cachedAppleProfilePath(cacheDir, "ios", id),
					requireAppGroup: p.appGroup(),
				}
				addCap(&s.capabilities, "APP_GROUPS")
				specs = append(specs, s)
			}
			if p.iosShares() {
				id := p.ID + ".share"
				s := appleProfileSpec{
					target:          "ios",
					bundleID:        id,
					bundleName:      sanitizeBundleIDName(p.Name, "Share", id),
					platform:        "IOS",
					profileType:     "IOS_APP_STORE",
					profileKey:      "share_profile",
					cachePath:       cachedAppleProfilePath(cacheDir, "ios", id),
					requireAppGroup: p.appGroup(),
				}
				addCap(&s.capabilities, "APP_GROUPS")
				specs = append(specs, s)
			}
			if p.AppClip != nil {
				id := p.AppClip.ID
				s := appleProfileSpec{
					target:              "ios",
					bundleID:            id,
					bundleName:          sanitizeBundleIDName(p.AppClip.Name, "Clip", id),
					platform:            "IOS",
					profileType:         "IOS_APP_STORE",
					profileKey:          "clip_profile",
					cachePath:           cachedAppleProfilePath(cacheDir, "ios", id),
					requireAppClipChild: true,
				}
				if p.clipStorageGroup() != "" {
					addCap(&s.capabilities, "APP_GROUPS")
					s.requireAppGroup = p.appGroup()
				}
				if len(p.AppClip.Domains) > 0 {
					addCap(&s.capabilities, "ASSOCIATED_DOMAINS")
					for _, d := range p.AppClip.Domains {
						s.requireAssociatedDom = append(s.requireAssociatedDom, "appclips:"+d)
					}
				}
				if p.Apple.SignInWithApple {
					addCap(&s.capabilities, "APPLE_ID_AUTH")
					s.requireSignInWithApple = true
				}
				specs = append(specs, s)
			}
			if len(p.Mobile.AssetPacks) > 0 {
				id := p.ID + ".assetdownloader"
				s := appleProfileSpec{
					target:          "ios",
					bundleID:        id,
					bundleName:      sanitizeBundleIDName(p.Name, "Asset Downloader", id),
					platform:        "IOS",
					profileType:     "IOS_APP_STORE",
					profileKey:      "asset_packs_profile",
					cachePath:       cachedAppleProfilePath(cacheDir, "ios", id),
					requireAppGroup: p.appGroup(),
				}
				addCap(&s.capabilities, "APP_GROUPS")
				specs = append(specs, s)
			}
			if p.iosKeyboard() {
				id := p.Keyboard.ID
				s := appleProfileSpec{
					target:      "ios",
					bundleID:    id,
					bundleName:  sanitizeBundleIDName(p.Keyboard.Name, "Keyboard", id),
					platform:    "IOS",
					profileType: "IOS_APP_STORE",
					profileKey:  "keyboard_profile",
					cachePath:   cachedAppleProfilePath(cacheDir, "ios", id),
				}
				if p.Keyboard.OpenAccess && p.Apple.AppGroup != "" {
					addCap(&s.capabilities, "APP_GROUPS")
					s.requireAppGroup = p.appGroup()
				}
				specs = append(specs, s)
			}

		case "tvos":
			main := appleProfileSpec{
				target:      "tvos",
				bundleID:    p.ID,
				bundleName:  sanitizeBundleIDName(p.Name, "", p.ID),
				platform:    "IOS",
				profileType: "TVOS_APP_STORE",
				profileKey:  "profile",
				cachePath:   cachedAppleProfilePath(cacheDir, "tvos", p.ID),
			}
			if p.Apple.SignInWithApple {
				addCap(&main.capabilities, "APPLE_ID_AUTH")
				main.requireSignInWithApple = true
			}
			if p.cloudEnabled() {
				addCap(&main.capabilities, "ICLOUD")
				main.requireCloudKV = cloud.KVStore
				main.requireCloudContainers = slices.Clone(cloud.Containers)
			}
			if p.Apple.Purchases {
				addCap(&main.capabilities, "IN_APP_PURCHASE")
			}
			specs = append(specs, main)

		case "watchos":
			stub := appleProfileSpec{
				target:      "watchos",
				bundleID:    p.ID,
				bundleName:  sanitizeBundleIDName(p.Name, "", p.ID),
				platform:    "IOS",
				profileType: "IOS_APP_STORE",
				profileKey:  "profile",
				cachePath:   cachedAppleProfilePath(cacheDir, "watchos", p.ID),
			}
			watchID := watchAppBundleID(p)
			watch := appleProfileSpec{
				target:      "watchos",
				bundleID:    watchID,
				bundleName:  sanitizeBundleIDName(p.Name, "Watch", watchID),
				platform:    "IOS",
				profileType: "IOS_APP_STORE",
				profileKey:  "watch_profile",
				cachePath:   cachedAppleProfilePath(cacheDir, "watchos", watchID),
			}
			if p.Apple.SignInWithApple {
				addCap(&watch.capabilities, "APPLE_ID_AUTH")
				watch.requireSignInWithApple = true
			}
			if len(p.AppLinks) > 0 {
				addCap(&watch.capabilities, "ASSOCIATED_DOMAINS")
				for _, host := range p.AppLinks {
					watch.requireAssociatedDom = append(watch.requireAssociatedDom, "applinks:"+host)
				}
			}
			if p.cloudEnabled() {
				addCap(&watch.capabilities, "ICLOUD")
				watch.requireCloudKV = cloud.KVStore
				watch.requireCloudContainers = slices.Clone(cloud.Containers)
			}
			specs = append(specs, stub, watch)

		case "macos":
			main := appleProfileSpec{
				target:      "macos",
				bundleID:    p.ID,
				bundleName:  sanitizeBundleIDName(p.Name, "", p.ID),
				platform:    "MAC_OS",
				profileType: "MAC_APP_STORE",
				profileKey:  "macos_profile",
				cachePath:   cachedAppleProfilePath(cacheDir, "macos", p.ID),
			}
			if len(p.WidgetsOn("macos")) > 0 || p.Apple.AppGroup != "" {
				addCap(&main.capabilities, "APP_GROUPS")
				main.requireAppGroup = p.appGroup()
			}
			if p.Apple.SignInWithApple {
				addCap(&main.capabilities, "APPLE_ID_AUTH")
				main.requireSignInWithApple = true
			}
			if p.cloudEnabled() {
				addCap(&main.capabilities, "ICLOUD")
				main.requireCloudKV = cloud.KVStore
				main.requireCloudContainers = slices.Clone(cloud.Containers)
			}
			if p.Apple.Purchases {
				addCap(&main.capabilities, "IN_APP_PURCHASE")
			}
			for key := range p.MacOS.Entitlements {
				switch key {
				case "aps-environment", "com.apple.developer.aps-environment":
					addCap(&main.capabilities, "PUSH_NOTIFICATIONS")
					main.requirePush = true
				case associatedDomainsEntitlement:
					addCap(&main.capabilities, "ASSOCIATED_DOMAINS")
					for _, d := range stringSliceAny(p.MacOS.Entitlements[key]) {
						main.requireAssociatedDom = append(main.requireAssociatedDom, d)
					}
				case "com.apple.security.application-groups":
					addCap(&main.capabilities, "APP_GROUPS")
					if main.requireAppGroup == "" {
						if groups := stringSliceAny(p.MacOS.Entitlements[key]); len(groups) > 0 {
							main.requireAppGroup = groups[0]
						}
					}
				}
			}
			specs = append(specs, main)

			if len(p.WidgetsOn("macos")) > 0 {
				id := p.ID + ".widgets"
				s := appleProfileSpec{
					target:          "macos",
					bundleID:        id,
					bundleName:      sanitizeBundleIDName(p.Name, "Widgets", id),
					platform:        "MAC_OS",
					profileType:     "MAC_APP_STORE",
					profileKey:      "widgets_profile",
					cachePath:       cachedAppleProfilePath(cacheDir, "macos", id),
					requireAppGroup: p.appGroup(),
				}
				addCap(&s.capabilities, "APP_GROUPS")
				specs = append(specs, s)
			}
			for _, ext := range p.quickLookExtensions() {
				suffix := "QuickLook"
				if !ext.preview {
					suffix = "QuickLook Thumbnail"
				}
				specs = append(specs, appleProfileSpec{
					target:      "macos",
					bundleID:    ext.ID,
					bundleName:  sanitizeBundleIDName(p.Name, suffix, ext.ID),
					platform:    "MAC_OS",
					profileType: "MAC_APP_STORE",
					profileKey:  ext.profileKey,
					cachePath:   cachedAppleProfilePath(cacheDir, "macos", ext.ID),
				})
			}
		}
	}
	return specs
}

func stringSliceAny(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// sanitizeBundleIDName returns an App Store Connect-safe bundle ID display name.
func sanitizeBundleIDName(base, suffix, fallbackID string) string {
	raw := strings.TrimSpace(base)
	if suffix != "" {
		if raw != "" {
			raw += " " + suffix
		} else {
			raw = suffix
		}
	}
	var b strings.Builder
	lastSpace := false
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
			lastSpace = false
		case r == ' ' || r == '.':
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	name := strings.TrimSpace(b.String())
	if name == "" {
		name = strings.ReplaceAll(fallbackID, ".", " ")
	}
	return name
}

// --- Plan types ---

type plannedBundleID struct {
	identifier   string
	name         string
	platform     string // IOS, MAC_OS, UNIVERSAL
	action       string // "keep" or "create"
	resourceID   string
	capabilities []plannedCapability
}

type plannedCapability struct {
	capabilityType string
	action         string // "keep", "enable", "update"
	resourceID     string
	settings       []ascCapabilitySetting
}

type plannedCertificate struct {
	role       string   // "distribution" or "installer"
	types      []string // accepted ASC certificateType values, in preference order
	createType string   // ASC certificateType to create when missing
	action     string   // "keep" or "create"
	source     string   // "env", "keychain", "appstore", "csr"
	resourceID string
	serial     string
	name       string
	certDER    []byte
	certSHA1   string
}

type plannedProfile struct {
	spec            appleProfileSpec
	action          string // "keep", "create", "regenerate"
	reason          string
	existingID      string
	existingContent []byte
	existingNames   []string
	deleteIDs       []string
	certRole        string // "distribution"
}

type appleSigningPlan struct {
	targets      []string
	cacheDir     string
	bundles      []*plannedBundleID
	certificates []*plannedCertificate
	profiles     []*plannedProfile
}

// runAppleSigning plans and optionally applies App Store Connect bundle IDs,
// capabilities, certificates and provisioning profiles for p.
func runAppleSigning(ctx context.Context, p *project, opts appleSigningOptions) error {
	targets, err := resolveAppleSignTargets(p, opts.targets)
	if err != nil {
		return err
	}
	cacheDir, err := appleSigningCacheDir(opts.cacheDir)
	if err != nil {
		return err
	}
	client := opts.client
	if client == nil {
		client, err = newAppStoreClientFromEnv()
		if err != nil {
			return err
		}
	}
	nowFn := opts.now
	if nowFn == nil {
		nowFn = time.Now
	}
	keychainFn := opts.keychainSHA1s
	if keychainFn == nil {
		keychainFn = localKeychainCodesignSHA1s
	}
	out := opts.out
	if out == nil {
		out = io.Discard
	}

	plan, err := planAppleSigning(ctx, p, targets, cacheDir, client, nowFn, keychainFn)
	if err != nil {
		return err
	}
	printAppleSigningPlan(out, plan, opts.dryRun)
	if opts.dryRun {
		return nil
	}
	return applyAppleSigningPlan(ctx, p, plan, client, out)
}

func planAppleSigning(
	ctx context.Context,
	p *project,
	targets []string,
	cacheDir string,
	client *appStoreClient,
	nowFn func() time.Time,
	keychainFn func(context.Context) ([]string, error),
) (*appleSigningPlan, error) {
	specs := p.appleSigningSpecs(targets, cacheDir)
	now := nowFn()

	// 1. Consolidate desired bundle IDs and capabilities across all targets.
	//    Group by (identifier, platform) unless all platforms for that identifier
	//    can share a single UNIVERSAL bundle ID (existing UNIVERSAL or none yet).
	type bundleKey struct {
		identifier string
		platform   string
	}
	type bundleAgg struct {
		key          bundleKey
		identifier   string
		name         string
		platform     string
		capabilities []ascCapabilitySpec
	}
	platformsByID := map[string][]string{}
	for _, spec := range specs {
		if !slices.Contains(platformsByID[spec.bundleID], spec.platform) {
			platformsByID[spec.bundleID] = append(platformsByID[spec.bundleID], spec.platform)
		}
	}
	existingByID := map[string][]ascBundleIDResource{}
	for id := range platformsByID {
		found, err := client.listBundleIDsByIdentifier(ctx, id)
		if err != nil {
			return nil, err
		}
		existingByID[id] = found
	}
	// Decide whether each identifier uses one UNIVERSAL entry or per-platform entries.
	useUniversal := map[string]bool{}
	for id, plats := range platformsByID {
		hasUniversal := slices.ContainsFunc(existingByID[id], func(b ascBundleIDResource) bool {
			return b.Platform == "UNIVERSAL"
		})
		if hasUniversal || (len(plats) > 1 && len(existingByID[id]) == 0) {
			useUniversal[id] = true
		}
	}
	keyForSpec := func(spec appleProfileSpec) bundleKey {
		if useUniversal[spec.bundleID] {
			return bundleKey{identifier: spec.bundleID, platform: "UNIVERSAL"}
		}
		return bundleKey{identifier: spec.bundleID, platform: spec.platform}
	}
	var bundleOrder []bundleKey
	bundleMap := map[bundleKey]*bundleAgg{}
	for _, spec := range specs {
		k := keyForSpec(spec)
		agg, ok := bundleMap[k]
		if !ok {
			agg = &bundleAgg{key: k, identifier: spec.bundleID, name: spec.bundleName, platform: k.platform}
			bundleMap[k] = agg
			bundleOrder = append(bundleOrder, k)
		}
		for _, capSpec := range spec.capabilities {
			if !slices.ContainsFunc(agg.capabilities, func(c ascCapabilitySpec) bool {
				return c.capabilityType == capSpec.capabilityType
			}) {
				agg.capabilities = append(agg.capabilities, capSpec)
			}
		}
	}

	// 2. Plan certificates (one distribution certificate shared across iOS/tvOS/watchOS/macOS,
	//    plus a Mac Installer Distribution certificate when macos is targeted).
	needsMacOS := slices.Contains(targets, "macos")
	needsIOSFamily := slices.ContainsFunc(targets, func(t string) bool {
		return t == "ios" || t == "tvos" || t == "watchos"
	})
	var distTypes []string
	switch {
	case needsIOSFamily && needsMacOS:
		distTypes = []string{"DISTRIBUTION"}
	case needsMacOS:
		distTypes = []string{"MAC_APP_DISTRIBUTION", "DISTRIBUTION"}
	default:
		distTypes = []string{"DISTRIBUTION", "IOS_DISTRIBUTION"}
	}
	distCert, err := planCertificate(ctx, client, now, keychainFn, "distribution", distTypes, "DISTRIBUTION", appleCertEnv, appleCertPasswordEnv)
	if err != nil {
		return nil, err
	}
	certs := []*plannedCertificate{distCert}
	if needsMacOS {
		instCert, err := planCertificate(ctx, client, now, nil, "installer", []string{"MAC_INSTALLER_DISTRIBUTION"}, "MAC_INSTALLER_DISTRIBUTION", appleInstallerCertEnv, appleInstallerCertPasswordEnv)
		if err != nil {
			return nil, err
		}
		certs = append(certs, instCert)
	}

	// 3. Plan bundle IDs and capabilities.
	plan := &appleSigningPlan{
		targets:      targets,
		cacheDir:     cacheDir,
		certificates: certs,
	}
	bundlePlanByKey := map[bundleKey]*plannedBundleID{}
	capsChangedByKey := map[bundleKey]bool{}
	for _, k := range bundleOrder {
		agg := bundleMap[k]
		var existing *ascBundleIDResource
		for i := range existingByID[agg.identifier] {
			cand := &existingByID[agg.identifier][i]
			if cand.Platform == "UNIVERSAL" || cand.Platform == agg.platform {
				existing = cand
				if cand.Platform == "UNIVERSAL" {
					break
				}
			}
		}
		pb := &plannedBundleID{
			identifier: agg.identifier,
			name:       agg.name,
			platform:   agg.platform,
		}
		if existing == nil {
			pb.action = "create"
			for _, capSpec := range agg.capabilities {
				pb.capabilities = append(pb.capabilities, plannedCapability{
					capabilityType: capSpec.capabilityType,
					action:         "enable",
					settings:       capSpec.settings,
				})
				capsChangedByKey[k] = true
			}
		} else {
			pb.action = "keep"
			pb.resourceID = existing.ID
			existingCaps, err := client.listBundleIDCapabilities(ctx, existing.ID)
			if err != nil {
				return nil, err
			}
			for _, capSpec := range agg.capabilities {
				cur := findCapability(existingCaps, capSpec.capabilityType)
				if cur == nil {
					pb.capabilities = append(pb.capabilities, plannedCapability{
						capabilityType: capSpec.capabilityType,
						action:         "enable",
						settings:       capSpec.settings,
					})
					capsChangedByKey[k] = true
				} else {
					merged, changed := mergeASCCapabilitySettings(cur.Settings, capSpec.settings)
					if changed {
						pb.capabilities = append(pb.capabilities, plannedCapability{
							capabilityType: capSpec.capabilityType,
							action:         "update",
							resourceID:     cur.ID,
							settings:       merged,
						})
						capsChangedByKey[k] = true
					} else {
						pb.capabilities = append(pb.capabilities, plannedCapability{
							capabilityType: capSpec.capabilityType,
							action:         "keep",
							resourceID:     cur.ID,
						})
					}
				}
			}
		}
		plan.bundles = append(plan.bundles, pb)
		bundlePlanByKey[k] = pb
	}

	// 4. Plan provisioning profiles.
	for _, spec := range specs {
		pp := &plannedProfile{
			spec:     spec,
			certRole: "distribution",
		}
		k := keyForSpec(spec)
		pb := bundlePlanByKey[k]
		if pb.action == "create" {
			pp.action = "create"
			pp.reason = "new bundle ID"
			plan.profiles = append(plan.profiles, pp)
			continue
		}
		existingProfiles, err := client.listBundleIDProfiles(ctx, pb.resourceID)
		if err != nil {
			return nil, err
		}
		var matchingType []ascProfileResource
		for _, prof := range existingProfiles {
			if prof.Name != "" {
				pp.existingNames = append(pp.existingNames, prof.Name)
			}
			if strings.EqualFold(prof.ProfileType, spec.profileType) {
				matchingType = append(matchingType, prof)
			}
		}
		if len(matchingType) == 0 {
			pp.action = "create"
			pp.reason = "missing profile"
			plan.profiles = append(plan.profiles, pp)
			continue
		}

		// If capabilities changed on this bundle ID or we are creating a new
		// certificate, existing profiles for this bundle ID must be regenerated.
		if capsChangedByKey[k] {
			pp.action = "regenerate"
			pp.reason = "capabilities changed"
			for _, prof := range matchingType {
				if shouldDeleteStaleProfile(prof, now) {
					pp.deleteIDs = append(pp.deleteIDs, prof.ID)
				}
			}
			plan.profiles = append(plan.profiles, pp)
			continue
		}
		if distCert.action == "create" {
			pp.action = "regenerate"
			pp.reason = "new signing certificate"
			for _, prof := range matchingType {
				if shouldDeleteStaleProfile(prof, now) {
					pp.deleteIDs = append(pp.deleteIDs, prof.ID)
				}
			}
			plan.profiles = append(plan.profiles, pp)
			continue
		}

		// Inspect active, non-expired profiles of this type. Pick the latest
		// valid profile that matches our signing certificate and grants every
		// entitlement nsgo.yaml asks for.
		var best *ascProfileResource
		var bestContent []byte
		var bestExp time.Time
		var lastReason string
		for i := range matchingType {
			prof := &matchingType[i]
			if !strings.EqualFold(prof.ProfileState, "ACTIVE") {
				lastReason = "profile is " + strings.ToLower(prof.ProfileState)
				continue
			}
			exp, hasExp := parseASCTime(prof.ExpirationDate)
			if hasExp && !exp.After(now) {
				lastReason = "profile expired"
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(prof.ProfileContent), ""))
			if err != nil || len(raw) == 0 {
				lastReason = "profile has no content"
				continue
			}
			decoded, err := decodeProfilePlistPure(raw)
			if err != nil {
				lastReason = "unreadable profile"
				continue
			}
			if distCert.certSHA1 != "" && !slices.Contains(profileCertSHA1s(decoded), distCert.certSHA1) {
				lastReason = "profile does not include the selected signing certificate"
				continue
			}
			if missing := missingProfileEntitlement(spec, decoded); missing != "" {
				lastReason = "profile lacks " + missing
				continue
			}
			if best == nil || (hasExp && exp.After(bestExp)) {
				best = prof
				bestContent = raw
				bestExp = exp
			}
		}
		if best != nil {
			pp.action = "keep"
			pp.existingID = best.ID
			pp.existingContent = bestContent
		} else {
			pp.action = "regenerate"
			if lastReason == "" {
				lastReason = "no matching active profile"
			}
			pp.reason = lastReason
			for _, prof := range matchingType {
				if shouldDeleteStaleProfile(prof, now) {
					pp.deleteIDs = append(pp.deleteIDs, prof.ID)
				}
			}
		}
		plan.profiles = append(plan.profiles, pp)
	}

	return plan, nil
}

func shouldDeleteStaleProfile(prof ascProfileResource, now time.Time) bool {
	if !strings.EqualFold(prof.ProfileState, "ACTIVE") {
		return true
	}
	if exp, ok := parseASCTime(prof.ExpirationDate); ok && !exp.After(now) {
		return true
	}
	return strings.HasPrefix(prof.Name, "NSGo ")
}

func planCertificate(
	ctx context.Context,
	client *appStoreClient,
	now time.Time,
	keychainFn func(context.Context) ([]string, error),
	role string,
	types []string,
	createType string,
	envCert string,
	envPass string,
) (*plannedCertificate, error) {
	certs, err := client.listCertificates(ctx, types)
	if err != nil {
		return nil, err
	}
	var active []ascCertificateResource
	for _, c := range certs {
		if c.Activated != nil && !*c.Activated {
			continue
		}
		if exp, ok := parseASCTime(c.ExpirationDate); ok && !exp.After(now) {
			continue
		}
		active = append(active, c)
	}

	if rawEnv := strings.TrimSpace(os.Getenv(envCert)); rawEnv != "" {
		key, err := loadApplePKCS12(rawEnv, os.Getenv(envPass))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", envCert, err)
		}
		wantSHA1 := certSHA1Hex(key.Cert.Raw)
		wantSerial := normalizeCertSerial(fmt.Sprintf("%x", key.Cert.SerialNumber))
		for _, c := range active {
			der, _ := decodeBase64Field(c.CertificateContent)
			sha := ""
			if len(der) > 0 {
				sha = certSHA1Hex(der)
			}
			if (sha != "" && sha == wantSHA1) || (c.SerialNumber != "" && normalizeCertSerial(c.SerialNumber) == wantSerial) {
				if len(der) == 0 {
					der = key.Cert.Raw
					sha = wantSHA1
				}
				return &plannedCertificate{
					role:       role,
					types:      types,
					createType: createType,
					action:     "keep",
					source:     "env",
					resourceID: c.ID,
					serial:     c.SerialNumber,
					name:       c.Name,
					certDER:    der,
					certSHA1:   sha,
				}, nil
			}
		}
		return nil, fmt.Errorf("%s holds certificate serial %s, which is not an active %s certificate in App Store Connect", envCert, wantSerial, strings.Join(types, "/"))
	}

	if len(active) == 0 {
		return &plannedCertificate{
			role:       role,
			types:      types,
			createType: createType,
			action:     "create",
			source:     "csr",
		}, nil
	}

	var keychainSHAs []string
	if keychainFn != nil {
		keychainSHAs, _ = keychainFn(ctx)
	}

	// Score active certificates: prefer local keychain match, then preferred
	// certificateType order, then latest expiration date.
	type scored struct {
		cert    ascCertificateResource
		der     []byte
		sha     string
		inLocal bool
		typeIdx int
		exp     time.Time
	}
	candidates := make([]scored, 0, len(active))
	for _, c := range active {
		der, _ := decodeBase64Field(c.CertificateContent)
		sha := ""
		if len(der) > 0 {
			sha = certSHA1Hex(der)
		}
		typeIdx := slices.Index(types, strings.ToUpper(c.CertificateType))
		if typeIdx < 0 {
			typeIdx = len(types)
		}
		exp, _ := parseASCTime(c.ExpirationDate)
		candidates = append(candidates, scored{
			cert:    c,
			der:     der,
			sha:     sha,
			inLocal: sha != "" && slices.Contains(keychainSHAs, sha),
			typeIdx: typeIdx,
			exp:     exp,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].inLocal != candidates[j].inLocal {
			return candidates[i].inLocal
		}
		if candidates[i].typeIdx != candidates[j].typeIdx {
			return candidates[i].typeIdx < candidates[j].typeIdx
		}
		return candidates[i].exp.After(candidates[j].exp)
	})
	picked := candidates[0]
	source := "appstore"
	if picked.inLocal {
		source = "keychain"
	}
	return &plannedCertificate{
		role:       role,
		types:      types,
		createType: createType,
		action:     "keep",
		source:     source,
		resourceID: picked.cert.ID,
		serial:     picked.cert.SerialNumber,
		name:       picked.cert.Name,
		certDER:    picked.der,
		certSHA1:   picked.sha,
	}, nil
}

func printAppleSigningPlan(w io.Writer, plan *appleSigningPlan, dryRun bool) {
	if dryRun {
		fmt.Fprintf(w, "  plan (dry-run, targets: %s):\n", strings.Join(plan.targets, ", "))
	} else {
		fmt.Fprintf(w, "  plan (targets: %s):\n", strings.Join(plan.targets, ", "))
	}
	for _, b := range plan.bundles {
		if b.action == "create" {
			fmt.Fprintf(w, "    create bundle ID %s (%s)\n", b.identifier, b.platform)
		} else {
			fmt.Fprintf(w, "    keep   bundle ID %s\n", b.identifier)
		}
		for _, c := range b.capabilities {
			switch c.action {
			case "enable":
				fmt.Fprintf(w, "      enable capability %s\n", c.capabilityType)
			case "update":
				fmt.Fprintf(w, "      update capability %s\n", c.capabilityType)
			case "keep":
				fmt.Fprintf(w, "      keep   capability %s\n", c.capabilityType)
			}
		}
	}
	for _, cert := range plan.certificates {
		if cert.action == "create" {
			fmt.Fprintf(w, "    create %s certificate (%s from CSR)\n", cert.role, cert.createType)
		} else {
			label := cert.serial
			if label == "" {
				label = cert.resourceID
			}
			fmt.Fprintf(w, "    use    %s certificate %s (%s)\n", cert.role, label, cert.source)
		}
	}
	for _, prof := range plan.profiles {
		switch prof.action {
		case "create":
			fmt.Fprintf(w, "    create %s profile for %s (%s)\n", prof.spec.profileType, prof.spec.bundleID, prof.reason)
		case "regenerate":
			fmt.Fprintf(w, "    regenerate %s profile for %s (%s)\n", prof.spec.profileType, prof.spec.bundleID, prof.reason)
		case "keep":
			fmt.Fprintf(w, "    keep   %s profile for %s\n", prof.spec.profileType, prof.spec.bundleID)
		}
	}
}

func applyAppleSigningPlan(ctx context.Context, p *project, plan *appleSigningPlan, client *appStoreClient, out io.Writer) error {
	// 1. Register missing bundle IDs and reconcile capabilities.
	type bundleKey struct {
		identifier string
		platform   string
	}
	bundleIDByKey := map[bundleKey]string{}
	for _, b := range plan.bundles {
		if b.action == "create" {
			created, err := client.createBundleID(ctx, b.name, b.identifier, b.platform)
			if err != nil {
				return fmt.Errorf("create bundle ID %s: %w", b.identifier, err)
			}
			b.resourceID = created.ID
		}
		bundleIDByKey[bundleKey{identifier: b.identifier, platform: b.platform}] = b.resourceID
		for i := range b.capabilities {
			capPlan := &b.capabilities[i]
			switch capPlan.action {
			case "enable":
				created, err := client.enableBundleIDCapability(ctx, b.resourceID, capPlan.capabilityType, capPlan.settings)
				if err != nil {
					return fmt.Errorf("enable capability %s on %s: %w", capPlan.capabilityType, b.identifier, err)
				}
				capPlan.resourceID = created.ID
			case "update":
				if err := client.updateBundleIDCapability(ctx, capPlan.resourceID, capPlan.capabilityType, capPlan.settings); err != nil {
					return fmt.Errorf("update capability %s on %s: %w", capPlan.capabilityType, b.identifier, err)
				}
			}
		}
	}

	// 2. Create missing certificates from generated CSRs.
	certIDByRole := map[string]string{}
	for _, cert := range plan.certificates {
		if cert.action == "create" {
			created, keyPath, cerPath, err := createCertificateFromCSR(ctx, client, p.Name, cert.createType, plan.cacheDir)
			if err != nil {
				return fmt.Errorf("create %s certificate (%s): %w", cert.role, cert.createType, err)
			}
			cert.resourceID = created.ID
			cert.serial = created.SerialNumber
			if der, err := decodeBase64Field(created.CertificateContent); err == nil && len(der) > 0 {
				cert.certDER = der
				cert.certSHA1 = certSHA1Hex(der)
			}
			fmt.Fprintf(out, "  → created %s certificate %s\n", cert.createType, created.ID)
			fmt.Fprintf(out, "  → private key saved to %s (back it up securely and import it with %s)\n", keyPath, cerPath)
		}
		certIDByRole[cert.role] = cert.resourceID
	}

	// 3. Create, regenerate or download provisioning profiles into the cache.
	bundleResourceFor := func(spec appleProfileSpec) string {
		if id := bundleIDByKey[bundleKey{identifier: spec.bundleID, platform: spec.platform}]; id != "" {
			return id
		}
		return bundleIDByKey[bundleKey{identifier: spec.bundleID, platform: "UNIVERSAL"}]
	}
	for _, prof := range plan.profiles {
		var content []byte
		switch prof.action {
		case "keep":
			content = prof.existingContent
		case "regenerate":
			created, err := createProfileWithRetry(ctx, client, prof.spec, bundleResourceFor(prof.spec), []string{certIDByRole[prof.certRole]}, prof.existingNames)
			if err != nil {
				return fmt.Errorf("create profile for %s: %w", prof.spec.bundleID, err)
			}
			raw, err := decodeBase64Field(created.ProfileContent)
			if err != nil || len(raw) == 0 {
				return fmt.Errorf("profile %s for %s returned empty content", created.ID, prof.spec.bundleID)
			}
			content = raw
			for _, id := range prof.deleteIDs {
				if id == created.ID {
					continue
				}
				if err := client.deleteProfile(ctx, id); err != nil {
					return fmt.Errorf("delete stale profile %s for %s: %w", id, prof.spec.bundleID, err)
				}
			}
		case "create":
			created, err := createProfileWithRetry(ctx, client, prof.spec, bundleResourceFor(prof.spec), []string{certIDByRole[prof.certRole]}, prof.existingNames)
			if err != nil {
				return fmt.Errorf("create profile for %s: %w", prof.spec.bundleID, err)
			}
			raw, err := decodeBase64Field(created.ProfileContent)
			if err != nil || len(raw) == 0 {
				return fmt.Errorf("profile %s for %s returned empty content", created.ID, prof.spec.bundleID)
			}
			content = raw
		}

		if err := writeFileIfChanged(prof.spec.cachePath, content, 0o644); err != nil {
			return fmt.Errorf("write cached profile %s: %w", prof.spec.cachePath, err)
		}
		fmt.Fprintf(out, "  → %s (%s)\n", prof.spec.cachePath, prof.spec.profileKey)

		// Warn when a newly generated profile still lacks a Developer Portal
		// identifier (App Group or iCloud container) that the public API cannot
		// create or assign on its own.
		if prof.action != "keep" {
			if decoded, err := decodeProfilePlistPure(content); err == nil {
				if missing := missingProfileEntitlement(prof.spec, decoded); missing != "" {
					fmt.Fprintf(out, "  warn profile for %s still lacks %s (assign existing App Groups and iCloud containers in the Apple Developer Portal)\n", prof.spec.bundleID, missing)
				}
			}
		}
	}
	return nil
}

// --- Entitlement and profile decoding helpers ---

// decodeProfilePlistPure extracts and decodes the XML property list from
// either a plain XML plist or a CMS-signed Apple provisioning profile without
// shelling out to macOS's security command or importing signer certificates,
// so profile inspection runs on Linux, Windows and locked-keychain macOS hosts.
func decodeProfilePlistPure(data []byte) (map[string]any, error) {
	plistBytes := bytes.TrimSpace(data)
	if !bytes.HasPrefix(plistBytes, []byte("<?xml")) {
		content, ok := cmsSignedContent(data)
		if !ok {
			return nil, errors.New("cannot read provisioning profile: invalid CMS SignedData")
		}
		plistBytes = content
	}
	v, err := decodePlist(plistBytes)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("the provisioning profile is not a dictionary")
	}
	return m, nil
}

// missingProfileEntitlement reports the first required entitlement or bundle
// ID coverage that profile lacks for spec, or "" when profile satisfies spec.
func missingProfileEntitlement(spec appleProfileSpec, profile map[string]any) string {
	ents, ok := profile["Entitlements"].(map[string]any)
	if !ok {
		return "Entitlements"
	}
	appIDKey := "application-identifier"
	if spec.platform == "MAC_OS" {
		appIDKey = "com.apple.application-identifier"
	}
	appID, _ := ents[appIDKey].(string)
	if !profileAllows(appID, spec.bundleID) {
		return fmt.Sprintf("%s for %s", appIDKey, spec.bundleID)
	}
	if spec.requireAppGroup != "" {
		groups := stringSliceAny(ents["com.apple.security.application-groups"])
		if !slices.Contains(groups, spec.requireAppGroup) {
			return "app group " + spec.requireAppGroup
		}
	}
	if spec.requireSignInWithApple {
		if _, ok := ents[signInWithAppleEntitlement]; !ok {
			return signInWithAppleEntitlement
		}
	}
	if len(spec.requireAssociatedDom) > 0 {
		allowed := stringSliceAny(ents[associatedDomainsEntitlement])
		if len(allowed) == 0 {
			// Also accept string "*" in case a profile encodes wildcard as string.
			if s, _ := ents[associatedDomainsEntitlement].(string); s != "*" {
				return associatedDomainsEntitlement
			}
		} else if !slices.Contains(allowed, "*") {
			for _, want := range spec.requireAssociatedDom {
				if !slices.Contains(allowed, want) {
					return associatedDomainsEntitlement + " (" + want + ")"
				}
			}
		}
	}
	if spec.requireCloudKV {
		if _, ok := ents[kvStoreEntitlement]; !ok {
			return kvStoreEntitlement
		}
	}
	if len(spec.requireCloudContainers) > 0 {
		allowed := stringSliceAny(ents[icloudContainersEntitlement])
		if !slices.Contains(allowed, "*") {
			for _, want := range spec.requireCloudContainers {
				if !slices.Contains(allowed, want) {
					return "iCloud container " + want
				}
			}
		}
	}
	if spec.requirePush {
		_, hasIOS := ents["aps-environment"]
		_, hasMac := ents["com.apple.developer.aps-environment"]
		if !hasIOS && !hasMac {
			return "aps-environment"
		}
	}
	if spec.requireAppClipParent {
		if _, ok := ents["com.apple.developer.associated-appclip-app-identifiers"]; !ok {
			return "com.apple.developer.associated-appclip-app-identifiers"
		}
	}
	if spec.requireAppClipChild {
		if _, ok := ents["com.apple.developer.parent-application-identifiers"]; !ok {
			return "com.apple.developer.parent-application-identifiers"
		}
	}
	return ""
}

// --- Certificate and CSR helpers ---

// loadApplePKCS12 reads a PKCS#12 certificate from a file path or base64 text.
func loadApplePKCS12(pathOrBase64, password string) (*apk.Key, error) {
	data, err := os.ReadFile(pathOrBase64)
	if err != nil {
		decoded, decErr := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(pathOrBase64), ""))
		if decErr != nil {
			return nil, err
		}
		data = decoded
	}
	return apk.ReadKeystore(data, password, "", "")
}

func certSHA1Hex(der []byte) string {
	sum := sha1.Sum(der)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func normalizeCertSerial(serial string) string {
	s := strings.TrimLeft(strings.ToUpper(strings.TrimSpace(serial)), "0")
	if s == "" {
		return "0"
	}
	return s
}

func decodeBase64Field(s string) ([]byte, error) {
	cleaned := strings.Join(strings.Fields(s), "")
	if cleaned == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(cleaned)
}

func createCertificateFromCSR(ctx context.Context, client *appStoreClient, commonName, certType, cacheDir string) (ascCertificateResource, string, string, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return ascCertificateResource{}, "", "", fmt.Errorf("generate RSA key: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return ascCertificateResource{}, "", "", fmt.Errorf("marshal private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	cn := strings.TrimSpace(commonName)
	if cn == "" {
		cn = "NSGo"
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		SignatureAlgorithm: x509.SHA256WithRSA,
		Subject:            pkix.Name{CommonName: cn},
	}, priv)
	if err != nil {
		return ascCertificateResource{}, "", "", fmt.Errorf("create CSR: %w", err)
	}
	csrPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})

	certDir := filepath.Join(cacheDir, "certificates")
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		return ascCertificateResource{}, "", "", err
	}
	created, err := client.createCertificate(ctx, certType, string(csrPEM))
	if err != nil {
		return ascCertificateResource{}, "", "", err
	}
	base := strings.ToLower(certType)
	if created.ID != "" {
		base += "-" + filepath.Base(created.ID)
	}
	keyPath := filepath.Join(certDir, base+".key")
	csrPath := filepath.Join(certDir, base+".csr")
	cerPath := filepath.Join(certDir, base+".cer")
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return ascCertificateResource{}, "", "", err
	}
	if err := os.WriteFile(csrPath, csrPEM, 0o644); err != nil {
		return ascCertificateResource{}, "", "", err
	}
	if der, err := decodeBase64Field(created.CertificateContent); err == nil && len(der) > 0 {
		if err := os.WriteFile(cerPath, der, 0o644); err != nil {
			return ascCertificateResource{}, "", "", err
		}
	}
	return created, keyPath, cerPath, nil
}

func localKeychainCodesignSHA1s(ctx context.Context) ([]string, error) {
	if runtime.GOOS != "darwin" {
		return nil, nil
	}
	out, err := output(ctx, "security", "find-identity", "-v", "-p", "codesigning")
	if err != nil {
		return nil, err
	}
	var shas []string
	for line := range strings.SplitSeq(out, "\n") {
		if _, rest, ok := strings.Cut(line, ") "); ok {
			if sha, _, ok := strings.Cut(strings.TrimSpace(rest), " "); ok && len(sha) == 40 {
				sha = strings.ToUpper(sha)
				if !slices.Contains(shas, sha) {
					shas = append(shas, sha)
				}
			}
		}
	}
	return shas, nil
}

func createProfileWithRetry(ctx context.Context, client *appStoreClient, spec appleProfileSpec, bundleResourceID string, certIDs []string, existingNames []string) (ascProfileResource, error) {
	for attempt := range ascMaxProfileNameRotations {
		name := generatedASCProfileName(spec.bundleID, spec.profileType, attempt)
		if slices.Contains(existingNames, name) {
			continue
		}
		created, err := client.createProfile(ctx, name, spec.profileType, bundleResourceID, certIDs)
		if err == nil {
			return created, nil
		}
		if attempt+1 < ascMaxProfileNameRotations && strings.Contains(err.Error(), "HTTP 409") {
			continue
		}
		return ascProfileResource{}, err
	}
	return ascProfileResource{}, errors.New("exhausted profile name retries")
}

// generatedASCProfileName formats a deterministic profile name within Apple's
// 64-character limit, adding a short hash suffix when truncated or rotated.
func generatedASCProfileName(bundleID, profileType string, attempt int) string {
	base := "NSGo " + bundleID + " " + profileType
	suffix := ""
	if attempt > 0 {
		suffix = fmt.Sprintf(" %d", attempt+1)
	}
	if utf8.RuneCountInString(base+suffix) <= ascMaxProfileNameLength {
		return base + suffix
	}
	sum := sha256.Sum256([]byte(bundleID + "|" + profileType))
	hashTag := "-" + hex.EncodeToString(sum[:])[:ascProfileNameHashLen] + suffix
	maxPrefix := ascMaxProfileNameLength - utf8.RuneCountInString(hashTag)
	runes := []rune(base)
	if maxPrefix < 0 {
		maxPrefix = 0
	}
	if len(runes) > maxPrefix {
		runes = runes[:maxPrefix]
	}
	return strings.TrimSpace(string(runes)) + hashTag
}

func writeFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nsgo-profile-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

func parseASCTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// --- App Store Connect API signing resource types and client methods ---

type ascBundleIDResource struct {
	ID         string
	Name       string
	Identifier string
	Platform   string
	SeedID     string
}

type ascCapabilityResource struct {
	ID             string
	CapabilityType string
	Settings       []ascCapabilitySetting
}

type ascCertificateResource struct {
	ID                 string
	Name               string
	CertificateType    string
	SerialNumber       string
	ExpirationDate     string
	CertificateContent string
	Activated          *bool
}

type ascProfileResource struct {
	ID             string
	Name           string
	ProfileType    string
	ProfileState   string
	ProfileContent string
	UUID           string
	ExpirationDate string
}

type ascPagedRawResponse struct {
	Data  []json.RawMessage `json:"data"`
	Links struct {
		Next string `json:"next"`
	} `json:"links"`
}

// listAllPages fetches every page of an App Store Connect JSON:API collection
// endpoint, stopping on repeated next URLs or host mismatches.
func (c *appStoreClient) listAllPages(ctx context.Context, path string) ([]json.RawMessage, error) {
	baseParsed, err := url.Parse(c.base())
	if err != nil {
		return nil, err
	}
	var all []json.RawMessage
	seen := map[string]bool{}
	nextPath := path
	for range ascMaxPaginationPages {
		var resp ascPagedRawResponse
		if err := c.doJSON(ctx, http.MethodGet, nextPath, nil, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Data...)
		next := strings.TrimSpace(resp.Links.Next)
		if next == "" {
			return all, nil
		}
		if seen[next] {
			return nil, fmt.Errorf("App Store Connect pagination repeated URL %s", next)
		}
		seen[next] = true
		parsed, err := url.Parse(next)
		if err != nil {
			return nil, fmt.Errorf("App Store Connect invalid next URL %q: %w", next, err)
		}
		if parsed.IsAbs() {
			if !strings.EqualFold(parsed.Scheme, baseParsed.Scheme) || !strings.EqualFold(parsed.Host, baseParsed.Host) {
				return nil, fmt.Errorf("App Store Connect pagination crossed host boundary to %s", parsed.Host)
			}
			nextPath = parsed.RequestURI()
		} else {
			nextPath = next
		}
	}
	return nil, fmt.Errorf("App Store Connect pagination exceeded %d pages", ascMaxPaginationPages)
}

func (c *appStoreClient) listBundleIDsByIdentifier(ctx context.Context, identifier string) ([]ascBundleIDResource, error) {
	q := "/v1/bundleIds?filter[identifier]=" + url.QueryEscape(identifier) + "&limit=200"
	items, err := c.listAllPages(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []ascBundleIDResource
	for _, raw := range items {
		var item struct {
			ID         string `json:"id"`
			Attributes struct {
				Name       string `json:"name"`
				Identifier string `json:"identifier"`
				Platform   string `json:"platform"`
				SeedID     string `json:"seedId"`
			} `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		// filter[identifier] is a prefix filter in App Store Connect.
		if item.Attributes.Identifier != identifier {
			continue
		}
		out = append(out, ascBundleIDResource{
			ID:         item.ID,
			Name:       item.Attributes.Name,
			Identifier: item.Attributes.Identifier,
			Platform:   strings.ToUpper(item.Attributes.Platform),
			SeedID:     item.Attributes.SeedID,
		})
	}
	return out, nil
}

func (c *appStoreClient) createBundleID(ctx context.Context, name, identifier, platform string) (ascBundleIDResource, error) {
	body := map[string]any{
		"data": map[string]any{
			"type": "bundleIds",
			"attributes": map[string]any{
				"name":       name,
				"identifier": identifier,
				"platform":   platform,
			},
		},
	}
	var resp struct {
		Data struct {
			ID         string `json:"id"`
			Attributes struct {
				Name       string `json:"name"`
				Identifier string `json:"identifier"`
				Platform   string `json:"platform"`
				SeedID     string `json:"seedId"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/bundleIds", body, &resp); err != nil {
		return ascBundleIDResource{}, err
	}
	return ascBundleIDResource{
		ID:         resp.Data.ID,
		Name:       resp.Data.Attributes.Name,
		Identifier: resp.Data.Attributes.Identifier,
		Platform:   resp.Data.Attributes.Platform,
		SeedID:     resp.Data.Attributes.SeedID,
	}, nil
}

func (c *appStoreClient) listBundleIDCapabilities(ctx context.Context, bundleResourceID string) ([]ascCapabilityResource, error) {
	path := fmt.Sprintf("/v1/bundleIds/%s/bundleIdCapabilities", url.PathEscape(bundleResourceID))
	items, err := c.listAllPages(ctx, path)
	if err != nil {
		return nil, err
	}
	out := make([]ascCapabilityResource, 0, len(items))
	for _, raw := range items {
		var item struct {
			ID         string `json:"id"`
			Attributes struct {
				CapabilityType string                 `json:"capabilityType"`
				Settings       []ascCapabilitySetting `json:"settings"`
			} `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		out = append(out, ascCapabilityResource{
			ID:             item.ID,
			CapabilityType: strings.ToUpper(item.Attributes.CapabilityType),
			Settings:       item.Attributes.Settings,
		})
	}
	return out, nil
}

func (c *appStoreClient) enableBundleIDCapability(ctx context.Context, bundleResourceID, capType string, settings []ascCapabilitySetting) (ascCapabilityResource, error) {
	attrs := map[string]any{
		"capabilityType": capType,
	}
	if len(settings) > 0 {
		attrs["settings"] = settings
	}
	body := map[string]any{
		"data": map[string]any{
			"type":       "bundleIdCapabilities",
			"attributes": attrs,
			"relationships": map[string]any{
				"bundleId": map[string]any{
					"data": map[string]string{"type": "bundleIds", "id": bundleResourceID},
				},
			},
		},
	}
	var resp struct {
		Data struct {
			ID         string `json:"id"`
			Attributes struct {
				CapabilityType string                 `json:"capabilityType"`
				Settings       []ascCapabilitySetting `json:"settings"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/bundleIdCapabilities", body, &resp); err != nil {
		return ascCapabilityResource{}, err
	}
	return ascCapabilityResource{
		ID:             resp.Data.ID,
		CapabilityType: resp.Data.Attributes.CapabilityType,
		Settings:       resp.Data.Attributes.Settings,
	}, nil
}

func (c *appStoreClient) updateBundleIDCapability(ctx context.Context, capabilityID, capType string, settings []ascCapabilitySetting) error {
	body := map[string]any{
		"data": map[string]any{
			"type": "bundleIdCapabilities",
			"id":   capabilityID,
			"attributes": map[string]any{
				"capabilityType": capType,
				"settings":       settings,
			},
		},
	}
	return c.doJSON(ctx, http.MethodPatch, "/v1/bundleIdCapabilities/"+url.PathEscape(capabilityID), body, nil)
}

func (c *appStoreClient) listCertificates(ctx context.Context, types []string) ([]ascCertificateResource, error) {
	q := "/v1/certificates?limit=200"
	if len(types) > 0 {
		q += "&filter[certificateType]=" + url.QueryEscape(strings.Join(types, ","))
	}
	items, err := c.listAllPages(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]ascCertificateResource, 0, len(items))
	for _, raw := range items {
		var item struct {
			ID         string `json:"id"`
			Attributes struct {
				Name               string `json:"name"`
				CertificateType    string `json:"certificateType"`
				SerialNumber       string `json:"serialNumber"`
				ExpirationDate     string `json:"expirationDate"`
				CertificateContent string `json:"certificateContent"`
				Activated          *bool  `json:"activated"`
			} `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		out = append(out, ascCertificateResource{
			ID:                 item.ID,
			Name:               item.Attributes.Name,
			CertificateType:    strings.ToUpper(item.Attributes.CertificateType),
			SerialNumber:       item.Attributes.SerialNumber,
			ExpirationDate:     item.Attributes.ExpirationDate,
			CertificateContent: item.Attributes.CertificateContent,
			Activated:          item.Attributes.Activated,
		})
	}
	return out, nil
}

func (c *appStoreClient) createCertificate(ctx context.Context, certType, csrPEM string) (ascCertificateResource, error) {
	body := map[string]any{
		"data": map[string]any{
			"type": "certificates",
			"attributes": map[string]any{
				"certificateType": certType,
				"csrContent":      strings.TrimSpace(csrPEM),
			},
		},
	}
	var resp struct {
		Data struct {
			ID         string `json:"id"`
			Attributes struct {
				Name               string `json:"name"`
				CertificateType    string `json:"certificateType"`
				SerialNumber       string `json:"serialNumber"`
				ExpirationDate     string `json:"expirationDate"`
				CertificateContent string `json:"certificateContent"`
				Activated          *bool  `json:"activated"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/certificates", body, &resp); err != nil {
		return ascCertificateResource{}, err
	}
	return ascCertificateResource{
		ID:                 resp.Data.ID,
		Name:               resp.Data.Attributes.Name,
		CertificateType:    resp.Data.Attributes.CertificateType,
		SerialNumber:       resp.Data.Attributes.SerialNumber,
		ExpirationDate:     resp.Data.Attributes.ExpirationDate,
		CertificateContent: resp.Data.Attributes.CertificateContent,
		Activated:          resp.Data.Attributes.Activated,
	}, nil
}

func (c *appStoreClient) listBundleIDProfiles(ctx context.Context, bundleResourceID string) ([]ascProfileResource, error) {
	path := fmt.Sprintf("/v1/bundleIds/%s/profiles?limit=200", url.PathEscape(bundleResourceID))
	items, err := c.listAllPages(ctx, path)
	if err != nil {
		return nil, err
	}
	out := make([]ascProfileResource, 0, len(items))
	for _, raw := range items {
		var item struct {
			ID         string `json:"id"`
			Attributes struct {
				Name           string `json:"name"`
				ProfileType    string `json:"profileType"`
				ProfileState   string `json:"profileState"`
				ProfileContent string `json:"profileContent"`
				UUID           string `json:"uuid"`
				ExpirationDate string `json:"expirationDate"`
			} `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		out = append(out, ascProfileResource{
			ID:             item.ID,
			Name:           item.Attributes.Name,
			ProfileType:    strings.ToUpper(item.Attributes.ProfileType),
			ProfileState:   strings.ToUpper(item.Attributes.ProfileState),
			ProfileContent: item.Attributes.ProfileContent,
			UUID:           item.Attributes.UUID,
			ExpirationDate: item.Attributes.ExpirationDate,
		})
	}
	return out, nil
}

func (c *appStoreClient) createProfile(ctx context.Context, name, profileType, bundleResourceID string, certIDs []string) (ascProfileResource, error) {
	certRefs := make([]map[string]string, 0, len(certIDs))
	for _, id := range certIDs {
		certRefs = append(certRefs, map[string]string{"type": "certificates", "id": id})
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "profiles",
			"attributes": map[string]any{
				"name":        name,
				"profileType": profileType,
			},
			"relationships": map[string]any{
				"bundleId": map[string]any{
					"data": map[string]string{"type": "bundleIds", "id": bundleResourceID},
				},
				"certificates": map[string]any{
					"data": certRefs,
				},
			},
		},
	}
	var resp struct {
		Data struct {
			ID         string `json:"id"`
			Attributes struct {
				Name           string `json:"name"`
				ProfileType    string `json:"profileType"`
				ProfileState   string `json:"profileState"`
				ProfileContent string `json:"profileContent"`
				UUID           string `json:"uuid"`
				ExpirationDate string `json:"expirationDate"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/profiles", body, &resp); err != nil {
		return ascProfileResource{}, err
	}
	return ascProfileResource{
		ID:             resp.Data.ID,
		Name:           resp.Data.Attributes.Name,
		ProfileType:    resp.Data.Attributes.ProfileType,
		ProfileState:   resp.Data.Attributes.ProfileState,
		ProfileContent: resp.Data.Attributes.ProfileContent,
		UUID:           resp.Data.Attributes.UUID,
		ExpirationDate: resp.Data.Attributes.ExpirationDate,
	}, nil
}

func (c *appStoreClient) deleteProfile(ctx context.Context, profileID string) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/profiles/"+url.PathEscape(profileID), nil, nil)
}

func findCapability(caps []ascCapabilityResource, capType string) *ascCapabilityResource {
	for i := range caps {
		if strings.EqualFold(caps[i].CapabilityType, capType) {
			return &caps[i]
		}
	}
	return nil
}

func mergeASCCapabilitySettings(existing, desired []ascCapabilitySetting) ([]ascCapabilitySetting, bool) {
	if len(desired) == 0 {
		return slices.Clone(existing), false
	}
	merged := slices.Clone(existing)
	changed := false
	for _, want := range desired {
		idx := slices.IndexFunc(merged, func(s ascCapabilitySetting) bool { return s.Key == want.Key })
		if idx < 0 {
			merged = append(merged, want)
			changed = true
			continue
		}
		opts := slices.Clone(merged[idx].Options)
		for _, wantOpt := range want.Options {
			wantEnabled := wantOpt.Enabled != nil && *wantOpt.Enabled
			optIdx := slices.IndexFunc(opts, func(o ascCapabilityOption) bool { return o.Key == wantOpt.Key })
			if optIdx < 0 {
				opts = append(opts, wantOpt)
				changed = true
				continue
			}
			curEnabled := opts[optIdx].Enabled != nil && *opts[optIdx].Enabled
			if curEnabled != wantEnabled {
				v := wantEnabled
				opts[optIdx].Enabled = &v
				changed = true
			}
		}
		merged[idx].Options = opts
	}
	return merged, changed
}
