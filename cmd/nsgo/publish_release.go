package main

import (
	"cmp"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	projectcfg "github.com/nsgo-dev/nsgo/project"
)

const (
	releaseStateSchemaVersion = 1
	defaultReleaseStateFile   = "publish-release.json"
)

type releaseAction string

const (
	actionCreate    releaseAction = "create"
	actionUpdate    releaseAction = "update"
	actionUpload    releaseAction = "upload"
	actionReuse     releaseAction = "reuse"
	actionUnchanged releaseAction = "unchanged"
	actionSkip      releaseAction = "skip"
)

func (a releaseAction) changes() bool {
	switch a {
	case actionCreate, actionUpdate, actionUpload:
		return true
	}
	return false
}

type releaseFieldDiff struct {
	Field string `json:"field"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

type releaseStepPlan struct {
	ID         string             `json:"id"`
	Store      string             `json:"store"`
	Kind       string             `json:"kind"`
	Action     releaseAction      `json:"action"`
	Summary    string             `json:"summary"`
	Detail     string             `json:"detail,omitempty"`
	ResourceID string             `json:"resource_id,omitempty"`
	Diffs      []releaseFieldDiff `json:"diffs,omitempty"`
	Status     string             `json:"status,omitempty"`
}

type releaseStorePlan struct {
	Store       string            `json:"store"`
	AppID       string            `json:"app_id,omitempty"`
	BundleID    string            `json:"bundle_id,omitempty"`
	PackageName string            `json:"package_name,omitempty"`
	Platform    string            `json:"platform,omitempty"`
	Version     string            `json:"version,omitempty"`
	Track       string            `json:"track,omitempty"`
	Warnings    []string          `json:"warnings,omitempty"`
	Steps       []releaseStepPlan `json:"steps"`
}

type releasePlan struct {
	AppName    string             `json:"app_name"`
	AppID      string             `json:"app_id"`
	Version    string             `json:"version"`
	DryRun     bool               `json:"dry_run"`
	HasChanges bool               `json:"has_changes"`
	StateFile  string             `json:"state_file,omitempty"`
	Stores     []releaseStorePlan `json:"stores"`
}

type releaseCheckpoint struct {
	SchemaVersion int                              `json:"schema_version"`
	AppID         string                           `json:"app_id"`
	Version       string                           `json:"version"`
	BuildNumber   string                           `json:"build_number,omitempty"`
	UpdatedAt     time.Time                        `json:"updated_at"`
	Steps         map[string]releaseStepCheckpoint `json:"steps"`
}

type releaseStepCheckpoint struct {
	Status      string    `json:"status"`
	Action      string    `json:"action,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	ResourceID  string    `json:"resource_id,omitempty"`
	Error       string    `json:"error,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type releasePublishOptions struct {
	prepareReview           bool
	store                   string
	plan                    bool
	jsonOut                 bool
	listings                string
	platform                string
	version                 string
	appleFile               string
	androidBundle           string
	submit                  bool
	submitSet               bool
	track                   string
	rollout                 *float64
	releaseName             string
	priority                *int
	changesNotSentForReview bool
	changesNotSentSet       bool
	stateFile               string
	fresh                   bool

	// Injectable test seams.
	out              io.Writer
	appStoreClient   *appStoreClient
	googlePlayClient *googlePlayClient
	appleUploadFunc  func(ctx context.Context, file string, build appleUpload) error
	readApplePkgFunc func(ctx context.Context, file string) (appleUpload, error)
}

func publishRelease(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("publish release", flag.ExitOnError)
	var o releasePublishOptions
	fs.StringVar(&o.store, "store", "", "target `stores`: appstore, play or all (default: configured stores)")
	fs.BoolVar(&o.plan, "plan", false, "print every pending change per store without writing anything")
	fs.BoolVar(&o.jsonOut, "json", false, "write the plan or result as JSON to standard output")
	fs.StringVar(&o.listings, "listings", "", "the store listings `directory` holding listing.yaml and locale subdirectories (default: nsgo.yaml's store.dir, else store)")
	fs.StringVar(&o.platform, "platform", "", "the App Store Connect `platform`: ios, macos, tvos or visionos")
	fs.StringVar(&o.version, "version", "", "the release `version` string (default: nsgo.yaml's version)")
	fs.StringVar(&o.appleFile, "apple-file", "", "signed App Store `.ipa` or `.pkg` file (default: built store package in dist/releases)")
	fs.StringVar(&o.androidBundle, "android-bundle", "", "signed Google Play `.aab` file (default: built App Bundle in dist/releases)")
	fs.BoolVar(&o.prepareReview, "prepare-review", false, "create an App Store version if missing and attach an already processed build without uploading, syncing listings or submitting")
	fs.BoolVar(&o.submit, "submit", false, "submit the App Store version for App Review")
	fs.StringVar(&o.track, "track", "", "the Google Play `track` (e.g. internal, production)")
	fs.Func("rollout", "Google Play staged rollout `fraction`, strictly between 0 and 1 (e.g. 0.1)", func(s string) error {
		f, err := strconv.ParseFloat(s, 64)
		if err == nil {
			o.rollout = &f
		}
		return err
	})
	fs.StringVar(&o.releaseName, "release-name", "", "Google Play release `name`")
	fs.Func("in-app-update-priority", "Google Play in-app update `priority`, 0–5", func(s string) error {
		n, err := strconv.Atoi(s)
		if err == nil {
			o.priority = &n
		}
		return err
	})
	fs.BoolVar(&o.changesNotSentForReview, "changes-not-sent-for-review", false, "commit Google Play changes without submitting them for review")
	fs.StringVar(&o.stateFile, "state", "", "checkpoint `file` for resuming interrupted releases (default: .nsgo/publish-release.json)")
	fs.BoolVar(&o.fresh, "fresh", false, "ignore any saved release checkpoint and plan from scratch")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "submit":
			o.submitSet = true
		case "changes-not-sent-for-review":
			o.changesNotSentSet = true
		}
	})
	return runPublishRelease(ctx, o, fs.Arg(0))
}

type appleReleaseContext struct {
	configured bool
	client     *appStoreClient
	uploader   *appleUploader
	platform   string // IOS, MAC_OS, TV_OS, VISION_OS
	bundleID   string
	appID      string
	version    string
	submit     bool

	packageFile  string
	packageHash  string
	packageBuild appleUpload
	hasPackage   bool

	listings *storeListings

	// Discovered remote state.
	existingBuildID    string
	existingBuildState string
	appInfoID          string
	remotePrimaryCat   string
	remoteSecondaryCat string
	remoteInfoLocs     map[string]ascResource
	versionID          string
	versionState       string
	versionCopyright   string
	renameVersionFrom  string
	isInitialRelease   bool
	remoteVerLocs      map[string]ascResource
	remoteScreenshots  map[string]map[string][]ascMediaItem // verLocID -> displayType -> items
	remoteScreenshotID map[string]map[string]string         // verLocID -> displayType -> setID
	remotePreviews     map[string]map[string][]ascMediaItem // verLocID -> previewType -> items
	remotePreviewID    map[string]map[string]string         // verLocID -> previewType -> setID
	attachedBuildID    string
	attachedBuildVer   string
	existingSubID      string
	existingSubState   string
	draftSubID         string

	// Planned mutations.
	updateCategories     bool
	changedInfoLocs      map[string]bool
	createVersion        bool
	updateVersionString  bool
	updateVersionCopy    bool
	changedVerLocs       map[string]bool
	changedScreenshots   map[string][]string // locale -> displayTypes
	changedPreviews      map[string][]string // locale -> previewTypes
	plan                 releaseStorePlan
	uploadStepIndex      int
	metadataStepIndex    int
	attachBuildStepIndex int
	submitStepIndex      int
}

type ascMediaItem struct {
	ID       string
	FileName string
	FileSize int64
	Checksum string
}

type playReleaseContext struct {
	configured              bool
	client                  *googlePlayClient
	packageName             string
	track                   string
	rollout                 *float64
	releaseName             string
	priority                *int
	changesNotSentForReview bool

	bundlePath     string
	bundleSize     int64
	bundleHash     string
	bundleIdentity apk.BundleIdentity
	hasBundle      bool

	listings *storeListings

	// Discovered remote state.
	remoteBundles  map[int64]bool
	remoteTrack    playTrack
	hasTrack       bool
	remoteDetails  playAppDetails
	remoteListings map[string]playListingRecord
	remoteImages   map[string]map[string][]playImageRecord // locale -> imageType -> images

	// Planned mutations.
	desiredDetails   map[string]any
	detailsChanged   bool
	changedLocales   map[string]bool
	changedImages    map[string]map[string][]string // locale -> imageType -> files
	releaseNotes     []playReleaseNote
	plan             releaseStorePlan
	uploadStepIndex  int
	metadataStepIdx  int
	releaseStepIndex int
}

type playAppDetails struct {
	DefaultLanguage string `json:"defaultLanguage,omitempty"`
	ContactEmail    string `json:"contactEmail,omitempty"`
	ContactWebsite  string `json:"contactWebsite,omitempty"`
	ContactPhone    string `json:"contactPhone,omitempty"`
}

type playListingRecord struct {
	Language         string `json:"language,omitempty"`
	Title            string `json:"title,omitempty"`
	ShortDescription string `json:"shortDescription,omitempty"`
	FullDescription  string `json:"fullDescription,omitempty"`
	Video            string `json:"video,omitempty"`
}

type playImageRecord struct {
	ID     string `json:"id,omitempty"`
	SHA1   string `json:"sha1,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

func runPublishRelease(ctx context.Context, o releasePublishOptions, path string) error {
	if o.out == nil {
		o.out = os.Stdout
	}
	if o.rollout != nil && !validPlayFraction(*o.rollout) {
		return errors.New("publish release: -rollout must be strictly between 0 and 1 (e.g. 0.1)")
	}
	if o.priority != nil && (*o.priority < 0 || *o.priority > 5) {
		return errors.New("publish release: -in-app-update-priority must be between 0 and 5")
	}
	if o.platform != "" {
		if _, ok := normalizeAppStorePlatform(o.platform); !ok {
			return fmt.Errorf("publish release: -platform %q is invalid; use ios, macos, tvos or visionos", o.platform)
		}
	}
	if o.track != "" && strings.ContainsAny(o.track, "/ \t\n\r") {
		return fmt.Errorf("publish release: -track %q contains invalid characters", o.track)
	}

	p, err := load(path)
	if err != nil {
		return err
	}

	releaseVersion := firstNonEmpty(o.version, p.Version)

	// Load store listings if explicitly requested or present at store/listing.yaml.
	listings, err := loadOptionalStoreListings(o.listings, p)
	if err != nil {
		return err
	}

	// Resolve Apple & Play effective configuration before determining stores.
	applePlatformRaw := firstNonEmpty(o.platform, p.Store.AppStore.Platform)
	if listings != nil && applePlatformRaw == "" {
		applePlatformRaw = listings.Manifest.AppStore.Platform
	}
	if applePlatformRaw == "" {
		applePlatformRaw = inferAppleStorePlatform(p)
	}
	applePlatform, ok := normalizeAppStorePlatform(applePlatformRaw)
	if !ok {
		return fmt.Errorf("publish release: invalid App Store platform %q", applePlatformRaw)
	}

	appleFile, err := discoverAppleReleasePackage(o.appleFile, applePlatform, p)
	if err != nil {
		return err
	}
	androidBundle, err := discoverPlayReleaseBundle(o.androidBundle, p)
	if err != nil {
		return err
	}

	stores, err := resolveReleaseStores(o, p, listings, appleFile, androidBundle)
	if err != nil {
		return err
	}

	wantAppStore := slices.Contains(stores, storeTargetAppStore)
	wantPlay := slices.Contains(stores, storeTargetPlay)

	if o.prepareReview && (!wantAppStore || wantPlay || listings != nil || appleFile == "") {
		return errors.New("publish release: -prepare-review requires an Apple package, App Store only and no listings")
	}
	// Apply overrides to listings and run full offline validation across all selected stores first.
	if listings != nil {
		listings.Manifest.AppStore.Platform = applePlatform
		listings.Manifest.AppStore.Version = firstNonEmpty(o.version, listings.Manifest.AppStore.Version, p.Version)
		if listings.Manifest.AppStore.AppID == "" {
			listings.Manifest.AppStore.AppID = p.Store.AppStore.AppID
		}
		if track := firstNonEmpty(o.track, p.Store.GooglePlay.Track); track != "" {
			listings.Manifest.GooglePlay.Track = track
		}
		if err := listings.validate(stores); err != nil {
			return err
		}
	}

	statePath := o.stateFile
	if statePath == "" {
		statePath = p.cache(defaultReleaseStateFile)
	}
	var cp *releaseCheckpoint
	if !o.fresh {
		loaded, err := loadReleaseCheckpoint(statePath, p.ID, releaseVersion)
		if err != nil {
			return err
		}
		cp = loaded
	}
	if cp == nil {
		cp = &releaseCheckpoint{
			SchemaVersion: releaseStateSchemaVersion,
			AppID:         p.ID,
			Version:       releaseVersion,
			BuildNumber:   p.BundleVersion(),
			Steps:         map[string]releaseStepCheckpoint{},
		}
	}

	var appleCtx *appleReleaseContext
	if wantAppStore {
		appleCtx, err = preflightAppStoreRelease(ctx, o, p, listings, applePlatform, appleFile, releaseVersion)
		if err != nil {
			return err
		}
		defer func() {
			if appleCtx.uploader != nil {
				appleCtx.uploader.close()
			}
		}()
	}

	var playCtx *playReleaseContext
	if wantPlay {
		playCtx, err = preflightPlayRelease(o, p, listings, androidBundle)
		if err != nil {
			return err
		}
	}

	// Query remote state and build the complete plan across all selected stores (read-only).
	plan := releasePlan{
		AppName: p.Name,
		AppID:   p.ID,
		Version: releaseVersion,
		DryRun:  o.plan,
	}
	if !o.plan {
		plan.StateFile = statePath
	}

	if appleCtx != nil {
		if err := planAppStoreRelease(ctx, o, appleCtx, cp); err != nil {
			return err
		}
		plan.Stores = append(plan.Stores, appleCtx.plan)
	}
	if playCtx != nil {
		if err := planPlayRelease(ctx, o, playCtx, cp); err != nil {
			return err
		}
		plan.Stores = append(plan.Stores, playCtx.plan)
	}

	for _, sp := range plan.Stores {
		for _, step := range sp.Steps {
			if step.Action.changes() {
				plan.HasChanges = true
				break
			}
		}
	}

	if o.plan {
		return emitReleasePlan(o.out, plan, o.jsonOut)
	}

	// Refuse applying an Apple package upload on non-macOS before writing anything to either store.
	if appleCtx != nil && appleCtx.plan.Steps[appleCtx.uploadStepIndex].Action == actionUpload && o.appleUploadFunc == nil && runtime.GOOS != "darwin" {
		return errors.New("publish release: uploading an Apple store package runs on macOS with Xcode")
	}

	if !plan.HasChanges {
		markPlanUnchanged(&plan)
		if o.jsonOut {
			return emitReleasePlan(o.out, plan, true)
		}
		if err := writeReleasePlan(o.out, plan); err != nil {
			return err
		}
		done("nothing to do: %s %s is already up to date", p.Name, releaseVersion)
		return nil
	}

	// Execute planned steps in order, persisting checkpoint after each step.
	storeIdx := 0
	if appleCtx != nil {
		if err := applyAppStoreRelease(ctx, o, appleCtx, cp, statePath); err != nil {
			plan.Stores[storeIdx] = appleCtx.plan
			return err
		}
		plan.Stores[storeIdx] = appleCtx.plan
		storeIdx++
	}
	if playCtx != nil {
		if err := applyPlayRelease(ctx, playCtx, cp, statePath); err != nil {
			plan.Stores[storeIdx] = playCtx.plan
			return err
		}
		plan.Stores[storeIdx] = playCtx.plan
	}

	if o.jsonOut {
		return emitReleasePlan(o.out, plan, true)
	}
	if err := writeReleasePlan(o.out, plan); err != nil {
		return err
	}
	done("published release %s %s (%s)", p.Name, releaseVersion, strings.Join(stores, ", "))
	return nil
}

func loadOptionalStoreListings(flagDir string, p *project) (*storeListings, error) {
	explicit := flagDir != "" || p.Store.Dir != ""
	dir := resolveStoreListingsDir(flagDir, p.Dir, p)
	listings, err := loadStoreListings(dir, p)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			if pathErr, ok := errors.AsType[*os.PathError](err); ok && pathErr.Path == filepath.Join(dir, "listing.yaml") {
				return nil, nil
			}
		}
		return nil, err
	}
	return listings, nil
}

func inferAppleStorePlatform(p *project) string {
	hasIOS := slices.Contains(p.Build.Targets, "ios")
	hasMac := slices.ContainsFunc(p.Build.Targets, func(t string) bool {
		return t == "macos_arm64" || t == "macos_x64" || t == "macos_universal"
	})
	hasTV := slices.Contains(p.Build.Targets, "tvos")
	switch {
	case hasIOS:
		return "ios"
	case hasMac:
		return "macos"
	case hasTV:
		return "tvos"
	default:
		return "ios"
	}
}

func discoverAppleReleasePackage(explicit, platform string, p *project) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		ext := ".ipa"
		if platform == "MAC_OS" {
			ext = ".pkg"
		}
		if !strings.EqualFold(filepath.Ext(abs), ext) {
			return "", fmt.Errorf("publish release: -apple-file must be a %s file for %s", ext, platform)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("publish release: %w", err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("publish release: expected a regular file at %s", rel(abs))
		}
		return abs, nil
	}
	var candidates []string
	switch platform {
	case "IOS":
		candidates = []string{filepath.Join(p.releaseDir(), p.releaseName("ios", ".ipa"))}
	case "TV_OS":
		candidates = []string{filepath.Join(p.releaseDir(), p.releaseName("tvos", ".ipa"))}
	case "MAC_OS":
		for _, target := range []string{"macos_universal", "macos_arm64", "macos_x64"} {
			candidates = append(candidates, filepath.Join(p.releaseDir(), p.releaseName(target, ".pkg")))
		}
	case "VISION_OS":
		candidates = []string{filepath.Join(p.releaseDir(), p.releaseName("visionos", ".ipa"))}
	}
	var found string
	for _, c := range candidates {
		info, err := os.Stat(c)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("publish release: multiple Apple packages in %s; pass -apple-file to choose one", rel(p.releaseDir()))
		}
		found = c
	}
	return found, nil
}

func discoverPlayReleaseBundle(explicit string, p *project) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(filepath.Ext(abs), ".aab") {
			return "", errors.New("publish release: -android-bundle must be an Android App Bundle (.aab)")
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("publish release: %w", err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("publish release: expected a regular file at %s", rel(abs))
		}
		return abs, nil
	}
	var found string
	for _, target := range []string{"android_arm64", "android_x64", "android_universal"} {
		candidate := filepath.Join(p.releaseDir(), p.releaseName(target, ".aab"))
		info, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("publish release: multiple App Bundles in %s; pass -android-bundle to choose one", rel(p.releaseDir()))
		}
		found = candidate
	}
	return found, nil
}

func resolveReleaseStores(o releasePublishOptions, p *project, listings *storeListings, appleFile, androidBundle string) ([]string, error) {
	if strings.TrimSpace(o.store) != "" {
		return parseStoreTargets(o.store)
	}
	var out []string
	appleConfigured := appleFile != "" ||
		o.platform != "" ||
		o.submit ||
		p.Store.AppStore != (projectcfg.AppStoreReleaseConfig{}) ||
		listings != nil ||
		slices.ContainsFunc(p.Build.Targets, appleStoreTarget)
	playConfigured := androidBundle != "" ||
		o.track != "" ||
		o.rollout != nil ||
		o.releaseName != "" ||
		o.priority != nil ||
		p.Store.GooglePlay != (projectcfg.GooglePlayReleaseConfig{}) ||
		listings != nil ||
		slices.ContainsFunc(p.Build.Targets, androidTarget)
	if appleConfigured {
		out = append(out, storeTargetAppStore)
	}
	if playConfigured {
		out = append(out, storeTargetPlay)
	}
	if len(out) == 0 {
		return nil, errors.New("publish release: no store is configured; set store in nsgo.yaml, add store/listing.yaml, build a store package, or pass -store appstore|play|all")
	}
	return out, nil
}

func preflightAppStoreRelease(ctx context.Context, o releasePublishOptions, p *project, listings *storeListings, platform, appleFile, releaseVersion string) (*appleReleaseContext, error) {
	if err := p.checkExportCompliance(); err != nil {
		return nil, err
	}
	ac := &appleReleaseContext{
		configured:         true,
		platform:           platform,
		bundleID:           p.ID,
		appID:              strings.TrimSpace(p.Store.AppStore.AppID),
		version:            releaseVersion,
		submit:             p.Store.AppStore.Submit,
		listings:           listings,
		remoteInfoLocs:     map[string]ascResource{},
		remoteVerLocs:      map[string]ascResource{},
		remoteScreenshots:  map[string]map[string][]ascMediaItem{},
		remoteScreenshotID: map[string]map[string]string{},
		remotePreviews:     map[string]map[string][]ascMediaItem{},
		remotePreviewID:    map[string]map[string]string{},
		changedInfoLocs:    map[string]bool{},
		changedVerLocs:     map[string]bool{},
		changedScreenshots: map[string][]string{},
		changedPreviews:    map[string][]string{},
	}
	if o.submitSet {
		ac.submit = o.submit
	}
	if listings != nil {
		if listings.Manifest.AppStore.BundleID != "" {
			ac.bundleID = listings.Manifest.AppStore.BundleID
		}
		if listings.Manifest.AppStore.AppID != "" {
			ac.appID = listings.Manifest.AppStore.AppID
		}
		if listings.Manifest.AppStore.Version != "" {
			ac.version = listings.Manifest.AppStore.Version
		}
	}
	if ac.bundleID == "" && ac.appID == "" {
		return nil, errors.New("publish release: App Store Connect requires bundle ID or app_id")
	}
	if p.Compliance.AppStore.AgeRating != nil && !*p.Compliance.AppStore.AgeRating {
		ac.plan.Warnings = append(ac.plan.Warnings, "compliance.app_store.age_rating: complete the age rating questionnaire in App Store Connect")
	}

	if appleFile != "" {
		var build appleUpload
		var err error
		if strings.EqualFold(filepath.Ext(appleFile), ".pkg") {
			readPkg := o.readApplePkgFunc
			if readPkg == nil {
				readPkg = readApplePkg
			}
			build, err = readPkg(ctx, appleFile)
		} else {
			build, err = readAppleIPA(ctx, appleFile)
		}
		if err != nil {
			return nil, fmt.Errorf("publish release: %s: %w", rel(appleFile), err)
		}
		if ac.bundleID != "" && build.bundle != ac.bundleID {
			return nil, fmt.Errorf("publish release: Apple package bundle ID %q differs from %q", build.bundle, ac.bundleID)
		}
		if ac.version != "" && build.version != ac.version {
			return nil, fmt.Errorf("publish release: Apple package version %q differs from release version %q", build.version, ac.version)
		}
		hash, err := fileSHA256Hex(appleFile)
		if err != nil {
			return nil, err
		}
		ac.packageFile = appleFile
		ac.packageHash = hash
		ac.packageBuild = build
		ac.hasPackage = true
	}

	return ac, nil
}

func preflightPlayRelease(o releasePublishOptions, p *project, listings *storeListings, androidBundle string) (*playReleaseContext, error) {
	if notice := androidTargetNotice(p, []string{"android_arm64"}); notice != "" {
		return nil, errors.New(notice)
	}
	pc := &playReleaseContext{
		configured:              true,
		packageName:             p.ID,
		track:                   strings.TrimSpace(firstNonEmpty(o.track, p.Store.GooglePlay.Track)),
		rollout:                 o.rollout,
		releaseName:             firstNonEmpty(o.releaseName, p.Store.GooglePlay.ReleaseName),
		priority:                o.priority,
		changesNotSentForReview: p.Store.GooglePlay.ChangesNotSentForReview,
		listings:                listings,
		remoteBundles:           map[int64]bool{},
		remoteListings:          map[string]playListingRecord{},
		remoteImages:            map[string]map[string][]playImageRecord{},
		desiredDetails:          map[string]any{},
		changedLocales:          map[string]bool{},
		changedImages:           map[string]map[string][]string{},
	}
	if pc.rollout == nil {
		pc.rollout = p.Store.GooglePlay.Rollout
	}
	if pc.priority == nil {
		pc.priority = p.Store.GooglePlay.InAppUpdatePriority
	}
	if o.changesNotSentSet {
		pc.changesNotSentForReview = o.changesNotSentForReview
	}
	if listings != nil {
		if listings.Manifest.GooglePlay.PackageName != "" {
			pc.packageName = listings.Manifest.GooglePlay.PackageName
		}
		if pc.track == "" {
			pc.track = strings.TrimSpace(listings.Manifest.GooglePlay.Track)
		}
		pc.releaseNotes = listings.playReleaseNotes()
	}
	if p.Compliance.GooglePlay.DataSafety != nil && !*p.Compliance.GooglePlay.DataSafety {
		pc.plan.Warnings = append(pc.plan.Warnings, "compliance.google_play.data_safety: complete the Data safety form in Play Console")
	}

	if androidBundle != "" {
		f, err := os.Open(androidBundle)
		if err != nil {
			return nil, fmt.Errorf("publish release: %w", err)
		}
		info, statErr := f.Stat()
		if statErr != nil {
			f.Close()
			return nil, statErr
		}
		identity, idErr := apk.ReadBundleIdentity(f, info.Size())
		f.Close()
		if idErr != nil {
			return nil, fmt.Errorf("publish release: read App Bundle %s: %w", rel(androidBundle), idErr)
		}
		if pc.packageName != "" && identity.Package != pc.packageName {
			return nil, fmt.Errorf("publish release: App Bundle package %q differs from %q", identity.Package, pc.packageName)
		}
		if pc.track == "" {
			return nil, errors.New("publish release: Google Play bundle upload requires a track (set store.google_play.track in nsgo.yaml, google_play.track in listing.yaml, or pass -track)")
		}
		hash, err := fileSHA256Hex(androidBundle)
		if err != nil {
			return nil, err
		}
		pc.bundlePath = androidBundle
		pc.bundleSize = info.Size()
		pc.bundleHash = hash
		pc.bundleIdentity = identity
		pc.hasBundle = true
	}

	return pc, nil
}

// planAppStoreRelease queries App Store Connect (read-only) and computes step plans and diffs.
func planAppStoreRelease(ctx context.Context, o releasePublishOptions, ac *appleReleaseContext, cp *releaseCheckpoint) error {
	if ac.client == nil {
		if o.appStoreClient != nil {
			ac.client = o.appStoreClient
		} else {
			client, err := newAppStoreClientFromEnv()
			if err != nil {
				return err
			}
			ac.client = client
		}
	}
	ac.plan.Store = storeTargetAppStore
	ac.plan.BundleID = ac.bundleID
	ac.plan.Platform = ac.platform
	ac.plan.Version = ac.version

	// Resolve app ID.
	if ac.appID == "" {
		var apps ascListResponse
		q := "/v1/apps?filter[bundleId]=" + url.QueryEscape(ac.bundleID)
		if err := ac.client.doJSON(ctx, http.MethodGet, q, nil, &apps); err != nil {
			return err
		}
		if len(apps.Data) == 0 || apps.Data[0].ID == "" {
			return fmt.Errorf("App Store Connect: no app found for bundle ID %q", ac.bundleID)
		}
		ac.appID = apps.Data[0].ID
	}
	ac.plan.AppID = ac.appID

	// Step 1: Upload (or reuse) Apple build.
	uploadStep := releaseStepPlan{
		ID:    "appstore.upload",
		Store: storeTargetAppStore,
		Kind:  "upload",
	}
	if !ac.hasPackage {
		uploadStep.Action = actionSkip
		uploadStep.Summary = "no Apple store package found"
	} else {
		foundID, foundState, err := ac.client.findReleaseBuild(ctx, ac.appID, ac.packageBuild)
		if err != nil {
			return err
		}
		if foundID != "" {
			ac.existingBuildID = foundID
			ac.existingBuildState = foundState
			uploadStep.Action = actionReuse
			uploadStep.ResourceID = foundID
			uploadStep.Summary = fmt.Sprintf("reuse build %s (%s)", ac.packageBuild.build, cmpOr(foundState, "VALID"))
		} else if prev, ok := cp.Steps["appstore.upload"]; ok && prev.Status == "done" && prev.Fingerprint == ac.packageHash {
			ac.existingBuildID = prev.ResourceID
			uploadStep.Action = actionReuse
			uploadStep.ResourceID = prev.ResourceID
			uploadStep.Summary = fmt.Sprintf("reuse build %s from checkpoint", ac.packageBuild.build)
		} else {
			uploadStep.Action = actionUpload
			uploadStep.Summary = fmt.Sprintf("upload %s (%s build %s)", rel(ac.packageFile), ac.packageBuild.version, ac.packageBuild.build)
			uploadStep.Diffs = []releaseFieldDiff{{
				Field: "build",
				To:    fmt.Sprintf("%s (%s)", ac.packageBuild.version, ac.packageBuild.build),
			}}
		}
	}
	ac.uploadStepIndex = len(ac.plan.Steps)
	ac.plan.Steps = append(ac.plan.Steps, uploadStep)

	// Look up appStoreVersion (needed for metadata, attach_build and submit).
	if err := ac.inspectVersion(ctx); err != nil {
		return err
	}

	if o.prepareReview && (ac.submit || ac.existingBuildID == "" || ac.existingBuildState != "VALID" || ac.renameVersionFrom != "") {
		return errors.New("publish release: -prepare-review needs an existing VALID build, no conflicting draft and submission disabled")
	}
	// Step 2: Metadata & media.
	metaStep := releaseStepPlan{
		ID:    "appstore.metadata",
		Store: storeTargetAppStore,
		Kind:  "metadata",
	}
	if ac.listings == nil {
		metaStep.Action = actionSkip
		metaStep.Summary = "no store listings configured"
	} else {
		diffs, err := ac.planMetadataDiffs(ctx)
		if err != nil {
			return err
		}
		metaStep.Diffs = diffs
		metaStep.ResourceID = ac.versionID
		if len(diffs) == 0 {
			metaStep.Action = actionUnchanged
			metaStep.Summary = fmt.Sprintf("metadata and media match App Store Connect (%d locale(s))", len(ac.listings.Locales))
		} else if ac.createVersion {
			metaStep.Action = actionCreate
			metaStep.Summary = fmt.Sprintf("create version %s and sync %d locale(s) (%d change(s))", ac.version, len(ac.listings.Locales), len(diffs))
		} else if ac.renameVersionFrom != "" {
			metaStep.Action = actionUpdate
			metaStep.Summary = fmt.Sprintf("reuse version %s as %s and update %d metadata/media change(s)", ac.renameVersionFrom, ac.version, len(diffs))
		} else {
			metaStep.Action = actionUpdate
			metaStep.Summary = fmt.Sprintf("update %d metadata/media change(s) for version %s", len(diffs), ac.version)
		}
	}
	ac.metadataStepIndex = len(ac.plan.Steps)
	ac.plan.Steps = append(ac.plan.Steps, metaStep)

	// Step 3: Attach build to version.
	attachStep := releaseStepPlan{
		ID:    "appstore.attach_build",
		Store: storeTargetAppStore,
		Kind:  "attach_build",
	}
	if !ac.hasPackage {
		attachStep.Action = actionSkip
		attachStep.Summary = "no Apple store package to attach"
	} else if ac.versionID == "" && ac.listings == nil && !ac.submit && !o.prepareReview {
		attachStep.Action = actionSkip
		attachStep.Summary = "no App Store version configured for attachment"
	} else {
		if ac.versionID != "" {
			if err := ac.inspectAttachedBuild(ctx); err != nil {
				return err
			}
		}
		alreadyAttached := (ac.existingBuildID != "" && ac.attachedBuildID == ac.existingBuildID) ||
			(ac.attachedBuildVer != "" && ac.attachedBuildVer == ac.packageBuild.build)
		if alreadyAttached {
			attachStep.Action = actionUnchanged
			attachStep.ResourceID = ac.attachedBuildID
			attachStep.Summary = fmt.Sprintf("build %s already attached to version %s", ac.packageBuild.build, ac.version)
		} else {
			if o.prepareReview && (ac.attachedBuildID != "" || ac.attachedBuildVer != "") {
				return errors.New("publish release: -prepare-review will not replace an attached build")
			}
			attachStep.Action = actionUpdate
			attachStep.Summary = fmt.Sprintf("attach build %s to version %s", ac.packageBuild.build, ac.version)
			attachStep.Diffs = []releaseFieldDiff{{
				Field: "version.build",
				From:  cmpOr(ac.attachedBuildVer, ac.attachedBuildID),
				To:    ac.packageBuild.build,
			}}
		}
	}
	ac.attachBuildStepIndex = len(ac.plan.Steps)
	ac.plan.Steps = append(ac.plan.Steps, attachStep)

	// Step 4: Review submission.
	submitStep := releaseStepPlan{
		ID:    "appstore.submit",
		Store: storeTargetAppStore,
		Kind:  "submit",
	}
	if !ac.submit {
		submitStep.Action = actionSkip
		submitStep.Summary = "review submission not configured"
	} else {
		if err := ac.inspectReviewSubmission(ctx); err != nil {
			return err
		}
		switch {
		case appStoreStateSubmitted(ac.versionState):
			submitStep.Action = actionUnchanged
			submitStep.ResourceID = cmpOr(ac.existingSubID, ac.versionID)
			submitStep.Summary = fmt.Sprintf("version %s already submitted (%s)", ac.version, ac.versionState)
		case ac.existingSubID != "":
			submitStep.Action = actionUnchanged
			submitStep.ResourceID = ac.existingSubID
			submitStep.Summary = fmt.Sprintf("review submission %s already active (%s)", ac.existingSubID, ac.existingSubState)
		default:
			submitStep.Action = actionCreate
			submitStep.Summary = fmt.Sprintf("submit %s (%s) for App Review", ac.version, ac.platform)
			submitStep.Diffs = []releaseFieldDiff{{
				Field: "review_submission",
				From:  ac.versionState,
				To:    "SUBMITTED",
			}}
		}
	}
	ac.submitStepIndex = len(ac.plan.Steps)
	ac.plan.Steps = append(ac.plan.Steps, submitStep)

	_ = o
	return nil
}

func (c *appStoreClient) findReleaseBuild(ctx context.Context, appID string, build appleUpload) (id, state string, err error) {
	query := url.Values{
		"filter[app]":                        {appID},
		"filter[version]":                    {build.build},
		"filter[preReleaseVersion.platform]": {build.platform},
		"filter[processingState]":            {"PROCESSING,VALID"},
		"fields[builds]":                     {"version,processingState"},
		"limit":                              {"1"},
	}
	if build.platform == "IOS" {
		query.Set("filter[preReleaseVersion.version]", build.version)
	}
	var resp ascListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/builds?"+query.Encode(), nil, &resp); err != nil {
		return "", "", err
	}
	if len(resp.Data) == 0 {
		return "", "", nil
	}
	st, _ := resp.Data[0].Attributes["processingState"].(string)
	return resp.Data[0].ID, st, nil
}

func (ac *appleReleaseContext) inspectVersion(ctx context.Context) error {
	versions, err := ac.client.listAppStoreVersions(ctx, ac.appID, ac.platform)
	if err != nil {
		return err
	}
	res := resolveAppStoreVersionFromList(versions, ac.version)
	ac.isInitialRelease = res.IsInitialRelease
	if res.Version == nil {
		return nil
	}
	ac.versionID = res.Version.ID
	ac.versionState = res.Version.state()
	ac.versionCopyright = res.Version.Copyright
	ac.renameVersionFrom = res.RenameFrom
	return nil
}

func (ac *appleReleaseContext) inspectAttachedBuild(ctx context.Context) error {
	var resp struct {
		Data *ascResource `json:"data"`
	}
	err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appStoreVersions/%s/build", url.PathEscape(ac.versionID)), nil, &resp)
	if err != nil {
		if isHTTPStatus(err, http.StatusNotFound) {
			return nil
		}
		return err
	}
	if resp.Data != nil {
		ac.attachedBuildID = resp.Data.ID
		ac.attachedBuildVer, _ = resp.Data.Attributes["version"].(string)
	}
	return nil
}

func (ac *appleReleaseContext) inspectReviewSubmission(ctx context.Context) error {
	q := fmt.Sprintf("/v1/apps/%s/reviewSubmissions?filter[platform]=%s",
		url.PathEscape(ac.appID), url.QueryEscape(ac.platform))
	var resp ascListResponse
	if err := ac.client.doJSON(ctx, http.MethodGet, q, nil, &resp); err != nil {
		if isHTTPStatus(err, http.StatusNotFound) {
			return nil
		}
		return err
	}
	for _, sub := range resp.Data {
		state, _ := sub.Attributes["state"].(string)
		switch state {
		case "WAITING_FOR_REVIEW", "IN_REVIEW", "UNRESOLVED_ISSUES":
			ac.existingSubID = sub.ID
			ac.existingSubState = state
			return nil
		case "READY_FOR_REVIEW":
			if ac.draftSubID == "" {
				ac.draftSubID = sub.ID
			}
		}
	}
	return nil
}

func appStoreStateSubmitted(state string) bool {
	switch state {
	case "WAITING_FOR_REVIEW", "IN_REVIEW", "PENDING_DEVELOPER_RELEASE", "PENDING_APPLE_RELEASE", "PROCESSING_FOR_APP_STORE", "READY_FOR_SALE":
		return true
	}
	return false
}

func (ac *appleReleaseContext) planMetadataDiffs(ctx context.Context) ([]releaseFieldDiff, error) {
	var diffs []releaseFieldDiff

	// 1. AppInfo & categories.
	var infosResp ascListResponse
	if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/apps/%s/appInfos", url.PathEscape(ac.appID)), nil, &infosResp); err != nil {
		return nil, err
	}
	if len(infosResp.Data) == 0 {
		return nil, fmt.Errorf("App Store Connect: app %s has no appInfos", ac.appID)
	}
	infoRes := infosResp.Data[0]
	for _, item := range infosResp.Data {
		if state, _ := item.Attributes["appStoreState"].(string); state == "PREPARE_FOR_SUBMISSION" {
			infoRes = item
			break
		}
	}
	ac.appInfoID = infoRes.ID
	ac.remotePrimaryCat = ascRawRelID(infoRes.Relationships["primaryCategory"])
	ac.remoteSecondaryCat = ascRawRelID(infoRes.Relationships["secondaryCategory"])

	if want := strings.TrimSpace(ac.listings.Manifest.AppStore.PrimaryCategory); want != "" && want != ac.remotePrimaryCat {
		ac.updateCategories = true
		diffs = append(diffs, releaseFieldDiff{Field: "app_info.primary_category", From: ac.remotePrimaryCat, To: want})
	}
	if want := strings.TrimSpace(ac.listings.Manifest.AppStore.SecondaryCategory); want != "" && want != ac.remoteSecondaryCat {
		ac.updateCategories = true
		diffs = append(diffs, releaseFieldDiff{Field: "app_info.secondary_category", From: ac.remoteSecondaryCat, To: want})
	}

	// 2. AppInfo localizations.
	var infoLocsResp ascListResponse
	if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appInfos/%s/appInfoLocalizations", url.PathEscape(ac.appInfoID)), nil, &infoLocsResp); err != nil {
		return nil, err
	}
	for _, item := range infoLocsResp.Data {
		if loc, _ := item.Attributes["locale"].(string); loc != "" {
			ac.remoteInfoLocs[loc] = item
		}
	}
	for _, loc := range ac.listings.Locales {
		a := loc.AppStore
		remote, exists := ac.remoteInfoLocs[a.Locale]
		changed := !exists
		check := func(field, attr, want string, required bool) {
			if !required && want == "" {
				return
			}
			got := ascResAttrString(remote, attr)
			if !exists || got != want {
				changed = true
				diffs = append(diffs, releaseFieldDiff{Field: a.Locale + "." + field, From: got, To: want})
			}
		}
		check("title", "name", a.Title, true)
		check("subtitle", "subtitle", a.Subtitle, false)
		check("privacy_policy_url", "privacyPolicyUrl", a.PrivacyPolicyURL, false)
		if changed {
			ac.changedInfoLocs[a.Locale] = true
		}
	}

	// 3. AppStoreVersion.
	wantCopy := strings.TrimSpace(ac.listings.Manifest.AppStore.Copyright)
	if ac.versionID == "" {
		ac.createVersion = true
		diffs = append(diffs, releaseFieldDiff{Field: "version", To: fmt.Sprintf("%s (%s)", ac.version, ac.platform)})
		if wantCopy != "" {
			diffs = append(diffs, releaseFieldDiff{Field: "version.copyright", To: wantCopy})
		}
	} else {
		if ac.renameVersionFrom != "" {
			ac.updateVersionString = true
			diffs = append(diffs, releaseFieldDiff{Field: "version.version_string", From: ac.renameVersionFrom, To: ac.version})
		}
		if wantCopy != "" && wantCopy != ac.versionCopyright {
			ac.updateVersionCopy = true
			diffs = append(diffs, releaseFieldDiff{Field: "version.copyright", From: ac.versionCopyright, To: wantCopy})
		}
		var verLocsResp ascListResponse
		if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appStoreVersions/%s/appStoreVersionLocalizations", url.PathEscape(ac.versionID)), nil, &verLocsResp); err != nil {
			return nil, err
		}
		for _, item := range verLocsResp.Data {
			if loc, _ := item.Attributes["locale"].(string); loc != "" {
				ac.remoteVerLocs[loc] = item
			}
		}
	}

	// 4. AppStoreVersion localizations + screenshots + previews.
	for _, loc := range ac.listings.Locales {
		a := loc.AppStore
		remote, exists := ac.remoteVerLocs[a.Locale]
		changed := !exists
		check := func(field, attr, want string, required bool) {
			if !required && want == "" {
				return
			}
			got := ascResAttrString(remote, attr)
			if !exists || got != want {
				changed = true
				diffs = append(diffs, releaseFieldDiff{Field: a.Locale + "." + field, From: got, To: want})
			}
		}
		check("description", "description", a.Description, true)
		check("support_url", "supportUrl", a.SupportURL, true)
		check("keywords", "keywords", a.Keywords, false)
		if !ac.isInitialRelease {
			check("release_notes", "whatsNew", a.ReleaseNotes, false)
		}
		check("promotional_text", "promotionalText", a.PromotionalText, false)
		check("marketing_url", "marketingUrl", a.MarketingURL, false)
		if changed {
			ac.changedVerLocs[a.Locale] = true
		}

		// Screenshots diff.
		if len(a.Screenshots) > 0 {
			if exists && remote.ID != "" {
				if err := ac.inspectScreenshotSets(ctx, remote.ID); err != nil {
					return nil, err
				}
			}
			for _, displayType := range sortedMapKeys(a.Screenshots) {
				files := a.Screenshots[displayType]
				if len(files) == 0 {
					continue
				}
				var existingItems []ascMediaItem
				if exists && remote.ID != "" {
					existingItems = ac.remoteScreenshots[remote.ID][displayType]
				}
				same, err := ascMediaMatches(files, existingItems)
				if err != nil {
					return nil, err
				}
				if !same {
					ac.changedScreenshots[a.Locale] = append(ac.changedScreenshots[a.Locale], displayType)
					diffs = append(diffs, releaseFieldDiff{
						Field: fmt.Sprintf("%s.screenshots.%s", a.Locale, displayType),
						From:  describeASCMedia(existingItems),
						To:    describeLocalMedia(files),
					})
				}
			}
		}

		// Previews diff.
		if len(a.Previews) > 0 {
			if exists && remote.ID != "" {
				if err := ac.inspectPreviewSets(ctx, remote.ID); err != nil {
					return nil, err
				}
			}
			for _, previewType := range sortedMapKeys(a.Previews) {
				files := a.Previews[previewType]
				if len(files) == 0 {
					continue
				}
				var existingItems []ascMediaItem
				if exists && remote.ID != "" {
					existingItems = ac.remotePreviews[remote.ID][previewType]
				}
				same, err := ascMediaMatches(files, existingItems)
				if err != nil {
					return nil, err
				}
				if !same {
					ac.changedPreviews[a.Locale] = append(ac.changedPreviews[a.Locale], previewType)
					diffs = append(diffs, releaseFieldDiff{
						Field: fmt.Sprintf("%s.previews.%s", a.Locale, previewType),
						From:  describeASCMedia(existingItems),
						To:    describeLocalMedia(files),
					})
				}
			}
		}
	}

	return diffs, nil
}

func (ac *appleReleaseContext) inspectScreenshotSets(ctx context.Context, verLocID string) error {
	if _, loaded := ac.remoteScreenshots[verLocID]; loaded {
		return nil
	}
	var setsResp ascListResponse
	if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appStoreVersionLocalizations/%s/appScreenshotSets", url.PathEscape(verLocID)), nil, &setsResp); err != nil {
		return err
	}
	ac.remoteScreenshots[verLocID] = map[string][]ascMediaItem{}
	ac.remoteScreenshotID[verLocID] = map[string]string{}
	for _, s := range setsResp.Data {
		dt, _ := s.Attributes["screenshotDisplayType"].(string)
		if dt == "" || s.ID == "" {
			continue
		}
		ac.remoteScreenshotID[verLocID][dt] = s.ID
		var itemsResp ascListResponse
		if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appScreenshotSets/%s/appScreenshots", url.PathEscape(s.ID)), nil, &itemsResp); err != nil {
			return err
		}
		items := make([]ascMediaItem, 0, len(itemsResp.Data))
		for _, it := range itemsResp.Data {
			items = append(items, ascMediaItem{
				ID:       it.ID,
				FileName: ascResAttrString(it, "fileName"),
				FileSize: ascAttrInt64(it, "fileSize"),
				Checksum: strings.ToLower(ascResAttrString(it, "sourceFileChecksum")),
			})
		}
		ac.remoteScreenshots[verLocID][dt] = items
	}
	return nil
}

func (ac *appleReleaseContext) inspectPreviewSets(ctx context.Context, verLocID string) error {
	if _, loaded := ac.remotePreviews[verLocID]; loaded {
		return nil
	}
	var setsResp ascListResponse
	if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appStoreVersionLocalizations/%s/appPreviewSets", url.PathEscape(verLocID)), nil, &setsResp); err != nil {
		return err
	}
	ac.remotePreviews[verLocID] = map[string][]ascMediaItem{}
	ac.remotePreviewID[verLocID] = map[string]string{}
	for _, s := range setsResp.Data {
		pt, _ := s.Attributes["previewType"].(string)
		if pt == "" || s.ID == "" {
			continue
		}
		ac.remotePreviewID[verLocID][pt] = s.ID
		var itemsResp ascListResponse
		if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/appPreviewSets/%s/appPreviews", url.PathEscape(s.ID)), nil, &itemsResp); err != nil {
			return err
		}
		items := make([]ascMediaItem, 0, len(itemsResp.Data))
		for _, it := range itemsResp.Data {
			items = append(items, ascMediaItem{
				ID:       it.ID,
				FileName: ascResAttrString(it, "fileName"),
				FileSize: ascAttrInt64(it, "fileSize"),
				Checksum: strings.ToLower(ascResAttrString(it, "sourceFileChecksum")),
			})
		}
		ac.remotePreviews[verLocID][pt] = items
	}
	return nil
}

func ascMediaMatches(files []string, remote []ascMediaItem) (bool, error) {
	if len(files) != len(remote) {
		return false, nil
	}
	for i, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return false, err
		}
		r := remote[i]
		if r.FileName != filepath.Base(f) {
			return false, nil
		}
		if r.FileSize > 0 && r.FileSize != int64(len(data)) {
			return false, nil
		}
		if r.Checksum != "" {
			sum := md5.Sum(data)
			if r.Checksum != hex.EncodeToString(sum[:]) {
				return false, nil
			}
		} else if r.FileSize == 0 {
			return false, nil
		}
	}
	return true, nil
}

func describeASCMedia(items []ascMediaItem) string {
	if len(items) == 0 {
		return ""
	}
	names := make([]string, 0, len(items))
	for _, it := range items {
		names = append(names, cmpOr(it.FileName, it.ID))
	}
	return fmt.Sprintf("%d file(s): %s", len(items), strings.Join(names, ", "))
}

func describeLocalMedia(files []string) string {
	if len(files) == 0 {
		return ""
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	return fmt.Sprintf("%d file(s): %s", len(files), strings.Join(names, ", "))
}

func applyAppStoreRelease(ctx context.Context, o releasePublishOptions, ac *appleReleaseContext, cp *releaseCheckpoint, statePath string) error {
	// Step 1: Upload package if needed.
	upStep := &ac.plan.Steps[ac.uploadStepIndex]
	if upStep.Action == actionUpload {
		uploadFn := o.appleUploadFunc
		if uploadFn == nil {
			u, err := newAppleUploader()
			if err != nil {
				return err
			}
			ac.uploader = &u
			uploadFn = u.uploadPackage
		}
		if err := uploadFn(ctx, ac.packageFile, ac.packageBuild); err != nil {
			upStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, upStep.ID, releaseStepCheckpoint{
				Status:      "failed",
				Action:      string(upStep.Action),
				Fingerprint: ac.packageHash,
				Error:       err.Error(),
				UpdatedAt:   time.Now().UTC(),
			})
			return err
		}
		foundID, _, err := ac.client.findReleaseBuild(ctx, ac.appID, ac.packageBuild)
		if err != nil {
			return err
		}
		ac.existingBuildID = foundID
		upStep.ResourceID = foundID
		upStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, upStep.ID, releaseStepCheckpoint{
			Status:      "done",
			Action:      string(upStep.Action),
			Fingerprint: ac.packageHash,
			ResourceID:  foundID,
			UpdatedAt:   time.Now().UTC(),
		}); err != nil {
			return err
		}
	} else {
		upStep.Status = stepStatusForNoop(upStep.Action)
	}

	// Step 2: Apply metadata & media diffs.
	metaStep := &ac.plan.Steps[ac.metadataStepIndex]
	if metaStep.Action.changes() {
		if err := ac.applyMetadata(ctx); err != nil {
			metaStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, metaStep.ID, releaseStepCheckpoint{
				Status:     "failed",
				Action:     string(metaStep.Action),
				ResourceID: ac.versionID,
				Error:      err.Error(),
				UpdatedAt:  time.Now().UTC(),
			})
			return err
		}
		metaStep.ResourceID = ac.versionID
		metaStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, metaStep.ID, releaseStepCheckpoint{
			Status:     "done",
			Action:     string(metaStep.Action),
			ResourceID: ac.versionID,
			UpdatedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	} else {
		metaStep.Status = stepStatusForNoop(metaStep.Action)
	}

	// Step 3: Attach build to appStoreVersion.
	attachStep := &ac.plan.Steps[ac.attachBuildStepIndex]
	if attachStep.Action.changes() {
		if ac.versionID == "" {
			copyText := ""
			if ac.listings != nil {
				copyText = ac.listings.Manifest.AppStore.Copyright
			}
			var vid string
			var err error
			if o.prepareReview {
				vid, err = ac.client.createVersion(ctx, ac.appID, ac.platform, ac.version, "")
			} else {
				vid, err = ac.client.resolveOrCreateVersion(ctx, ac.appID, ac.platform, ac.version, copyText)
			}
			if err != nil {
				return err
			}
			ac.versionID = vid
		}
		if ac.existingBuildID == "" {
			foundID, _, err := ac.client.findReleaseBuild(ctx, ac.appID, ac.packageBuild)
			if err != nil {
				return err
			}
			ac.existingBuildID = foundID
		}
		if ac.existingBuildID == "" {
			err := fmt.Errorf("App Store Connect: uploaded build %s is not yet available to attach to version %s; re-run to resume", ac.packageBuild.build, ac.version)
			attachStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, attachStep.ID, releaseStepCheckpoint{
				Status:    "failed",
				Action:    string(attachStep.Action),
				Error:     err.Error(),
				UpdatedAt: time.Now().UTC(),
			})
			return err
		}
		body := map[string]any{
			"data": map[string]string{
				"type": "builds",
				"id":   ac.existingBuildID,
			},
		}
		if err := ac.client.doJSON(ctx, http.MethodPatch, fmt.Sprintf("/v1/appStoreVersions/%s/relationships/build", url.PathEscape(ac.versionID)), body, nil); err != nil {
			attachStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, attachStep.ID, releaseStepCheckpoint{
				Status:     "failed",
				Action:     string(attachStep.Action),
				ResourceID: ac.existingBuildID,
				Error:      err.Error(),
				UpdatedAt:  time.Now().UTC(),
			})
			return err
		}
		attachStep.ResourceID = ac.existingBuildID
		attachStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, attachStep.ID, releaseStepCheckpoint{
			Status:     "done",
			Action:     string(attachStep.Action),
			ResourceID: ac.existingBuildID,
			UpdatedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	} else {
		attachStep.Status = stepStatusForNoop(attachStep.Action)
	}

	// Step 4: Review submission.
	submitStep := &ac.plan.Steps[ac.submitStepIndex]
	if submitStep.Action.changes() {
		if ac.versionID == "" {
			vid, err := ac.client.resolveOrCreateVersion(ctx, ac.appID, ac.platform, ac.version, "")
			if err != nil {
				return err
			}
			ac.versionID = vid
		}
		subID, err := ac.submitForReview(ctx)
		if err != nil {
			submitStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, submitStep.ID, releaseStepCheckpoint{
				Status:    "failed",
				Action:    string(submitStep.Action),
				Error:     err.Error(),
				UpdatedAt: time.Now().UTC(),
			})
			return err
		}
		submitStep.ResourceID = subID
		submitStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, submitStep.ID, releaseStepCheckpoint{
			Status:     "done",
			Action:     string(submitStep.Action),
			ResourceID: subID,
			UpdatedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	} else {
		submitStep.Status = stepStatusForNoop(submitStep.Action)
	}

	return nil
}

func (ac *appleReleaseContext) applyMetadata(ctx context.Context) error {
	if ac.updateCategories {
		if err := ac.client.updateAppInfoCategories(ctx, ac.appInfoID, ac.listings.Manifest.AppStore.PrimaryCategory, ac.listings.Manifest.AppStore.SecondaryCategory); err != nil {
			return err
		}
	}
	for _, loc := range ac.listings.Locales {
		a := loc.AppStore
		if !ac.changedInfoLocs[a.Locale] {
			continue
		}
		attrs := map[string]any{"name": a.Title}
		if a.Subtitle != "" {
			attrs["subtitle"] = a.Subtitle
		}
		if a.PrivacyPolicyURL != "" {
			attrs["privacyPolicyUrl"] = a.PrivacyPolicyURL
		}
		if existing, ok := ac.remoteInfoLocs[a.Locale]; ok && existing.ID != "" {
			body := map[string]any{
				"data": map[string]any{
					"type":       "appInfoLocalizations",
					"id":         existing.ID,
					"attributes": attrs,
				},
			}
			if err := ac.client.doJSON(ctx, http.MethodPatch, "/v1/appInfoLocalizations/"+url.PathEscape(existing.ID), body, nil); err != nil {
				return err
			}
		} else {
			attrs["locale"] = a.Locale
			body := map[string]any{
				"data": map[string]any{
					"type":       "appInfoLocalizations",
					"attributes": attrs,
					"relationships": map[string]any{
						"appInfo": map[string]any{
							"data": map[string]string{"type": "appInfos", "id": ac.appInfoID},
						},
					},
				},
			}
			if err := ac.client.doJSON(ctx, http.MethodPost, "/v1/appInfoLocalizations", body, nil); err != nil {
				return err
			}
		}
	}

	// Create or update appStoreVersion only when needed.
	wantCopy := strings.TrimSpace(ac.listings.Manifest.AppStore.Copyright)
	if ac.createVersion {
		attrs := map[string]any{
			"platform":      ac.platform,
			"versionString": ac.version,
		}
		if wantCopy != "" {
			attrs["copyright"] = wantCopy
		}
		body := map[string]any{
			"data": map[string]any{
				"type":       "appStoreVersions",
				"attributes": attrs,
				"relationships": map[string]any{
					"app": map[string]any{
						"data": map[string]string{"type": "apps", "id": ac.appID},
					},
				},
			},
		}
		var created ascSingleResponse
		if err := ac.client.doJSON(ctx, http.MethodPost, "/v1/appStoreVersions", body, &created); err != nil {
			return err
		}
		ac.versionID = created.Data.ID
	} else if ac.updateVersionString || ac.updateVersionCopy {
		newVersion := ""
		if ac.updateVersionString {
			newVersion = ac.version
		}
		newCopy := ""
		if ac.updateVersionCopy {
			newCopy = wantCopy
		}
		if err := ac.client.updateAppStoreVersion(ctx, ac.versionID, newVersion, newCopy); err != nil {
			return err
		}
	}

	omitWhatsNew := ac.isInitialRelease
	if omitWhatsNew && hasAppStoreReleaseNotes(ac.listings) {
		warn("App Store %s has no prior released version; omitting whatsNew (release_notes) on initial release", ac.platform)
	}
	for _, loc := range ac.listings.Locales {
		a := loc.AppStore
		existing, exists := ac.remoteVerLocs[a.Locale]
		verLocID := existing.ID
		if ac.changedVerLocs[a.Locale] {
			attrs := map[string]any{
				"description": a.Description,
				"supportUrl":  a.SupportURL,
			}
			if a.Keywords != "" {
				attrs["keywords"] = a.Keywords
			}
			if a.ReleaseNotes != "" && !omitWhatsNew {
				attrs["whatsNew"] = a.ReleaseNotes
			}
			if a.PromotionalText != "" {
				attrs["promotionalText"] = a.PromotionalText
			}
			if a.MarketingURL != "" {
				attrs["marketingUrl"] = a.MarketingURL
			}
			if exists && verLocID != "" {
				if err := ac.client.patchVersionLocalization(ctx, verLocID, attrs, &omitWhatsNew); err != nil {
					return err
				}
			} else {
				attrs["locale"] = a.Locale
				var err error
				verLocID, err = ac.client.createVersionLocalization(ctx, ac.versionID, attrs, &omitWhatsNew)
				if err != nil {
					return err
				}
			}
		}

		// Upload only changed screenshot display types.
		if changedTypes := ac.changedScreenshots[a.Locale]; len(changedTypes) > 0 {
			subset := make(map[string][]string, len(changedTypes))
			for _, dt := range changedTypes {
				subset[dt] = a.Screenshots[dt]
			}
			if err := ac.client.uploadScreenshots(ctx, a.Locale, verLocID, subset); err != nil {
				return fmt.Errorf("%s screenshots: %w", a.Locale, err)
			}
		}
		// Upload only changed preview types.
		if changedTypes := ac.changedPreviews[a.Locale]; len(changedTypes) > 0 {
			subset := make(map[string][]string, len(changedTypes))
			for _, pt := range changedTypes {
				subset[pt] = a.Previews[pt]
			}
			if err := ac.client.uploadPreviews(ctx, a.Locale, verLocID, subset); err != nil {
				return fmt.Errorf("%s previews: %w", a.Locale, err)
			}
		}
	}
	return nil
}

func (ac *appleReleaseContext) submitForReview(ctx context.Context) (string, error) {
	subID := ac.draftSubID
	reusedDraft := subID != ""
	if subID == "" {
		createBody := map[string]any{
			"data": map[string]any{
				"type": "reviewSubmissions",
				"attributes": map[string]any{
					"platform": ac.platform,
				},
				"relationships": map[string]any{
					"app": map[string]any{
						"data": map[string]string{"type": "apps", "id": ac.appID},
					},
				},
			},
		}
		var created ascSingleResponse
		if err := ac.client.doJSON(ctx, http.MethodPost, "/v1/reviewSubmissions", createBody, &created); err != nil {
			return "", fmt.Errorf("create App Store review submission: %w", err)
		}
		subID = created.Data.ID
		if subID == "" {
			return "", errors.New("App Store Connect returned a review submission without an ID")
		}
	}

	attached := false
	if reusedDraft {
		var itemsResp ascListResponse
		if err := ac.client.doJSON(ctx, http.MethodGet, fmt.Sprintf("/v1/reviewSubmissions/%s/items", url.PathEscape(subID)), nil, &itemsResp); err != nil {
			if !isHTTPStatus(err, http.StatusNotFound) {
				return "", fmt.Errorf("list App Store review submission items: %w", err)
			}
		} else {
			for _, it := range itemsResp.Data {
				if ascRawRelID(it.Relationships["appStoreVersion"]) == ac.versionID {
					attached = true
					break
				}
			}
		}
	}
	if !attached {
		itemBody := map[string]any{
			"data": map[string]any{
				"type": "reviewSubmissionItems",
				"relationships": map[string]any{
					"reviewSubmission": map[string]any{
						"data": map[string]string{"type": "reviewSubmissions", "id": subID},
					},
					"appStoreVersion": map[string]any{
						"data": map[string]string{"type": "appStoreVersions", "id": ac.versionID},
					},
				},
			},
		}
		if err := ac.client.doJSON(ctx, http.MethodPost, "/v1/reviewSubmissionItems", itemBody, nil); err != nil {
			return "", fmt.Errorf("add version to App Store review submission: %w", err)
		}
	}
	confirmBody := map[string]any{
		"data": map[string]any{
			"type": "reviewSubmissions",
			"id":   subID,
			"attributes": map[string]any{
				"submitted": true,
			},
		},
	}
	if err := ac.client.doJSON(ctx, http.MethodPatch, "/v1/reviewSubmissions/"+url.PathEscape(subID), confirmBody, nil); err != nil {
		return "", fmt.Errorf("confirm App Store review submission: %w", err)
	}
	return subID, nil
}

// planPlayRelease opens a temporary read-only Google Play edit, inspects remote
// bundles, track, details, listings and images, deletes the edit without
// committing, and computes step plans and diffs.
func planPlayRelease(ctx context.Context, o releasePublishOptions, pc *playReleaseContext, cp *releaseCheckpoint) error {
	client, err := playPublishClient(ctx, o.googlePlayClient)
	if err != nil {
		return err
	}
	pc.client = client
	pc.plan.Store = storeTargetPlay
	pc.plan.PackageName = pc.packageName
	pc.plan.Track = pc.track

	_, editPath, err := client.openEdit(ctx, pc.packageName)
	if err != nil {
		return err
	}
	// Always discard the inspection edit: planning writes nothing to Google Play.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = client.doJSON(cleanup, http.MethodDelete, editPath, nil, nil)
	}()

	if pc.hasBundle {
		var bundlesResp struct {
			Bundles []struct {
				VersionCode int64 `json:"versionCode"`
			} `json:"bundles"`
		}
		if err := client.doJSON(ctx, http.MethodGet, editPath+"/bundles", nil, &bundlesResp); err != nil && !isHTTPStatus(err, http.StatusNotFound) {
			return fmt.Errorf("read Google Play bundles: %w", err)
		}
		for _, b := range bundlesResp.Bundles {
			if b.VersionCode > 0 {
				pc.remoteBundles[b.VersionCode] = true
			}
		}
	}

	if pc.track != "" {
		current, err := readGooglePlayTrack(ctx, client, editPath, pc.track)
		if err != nil {
			return err
		}
		pc.remoteTrack = current
		pc.hasTrack = true
		pc.plan.Track = current.ID
	}

	if pc.listings != nil {
		if err := pc.inspectPlayListings(ctx, editPath); err != nil {
			return err
		}
	}

	// Step 1: Bundle upload (or reuse).
	uploadStep := releaseStepPlan{
		ID:    "play.upload",
		Store: storeTargetPlay,
		Kind:  "upload",
	}
	if !pc.hasBundle {
		uploadStep.Action = actionSkip
		uploadStep.Summary = "no Android App Bundle found"
	} else {
		vc := pc.bundleIdentity.VersionCode
		vcStr := strconv.FormatInt(vc, 10)
		onTrack := trackHasVersionCode(pc.remoteTrack, vcStr)
		alreadyUploaded := pc.remoteBundles[vc] || onTrack
		if !alreadyUploaded {
			if prev, ok := cp.Steps["play.upload"]; ok && prev.Status == "done" && prev.Fingerprint == pc.bundleHash && prev.ResourceID == vcStr {
				alreadyUploaded = true
			}
		}
		if alreadyUploaded {
			uploadStep.Action = actionReuse
			uploadStep.ResourceID = vcStr
			uploadStep.Summary = fmt.Sprintf("reuse bundle version code %d already on Google Play", vc)
		} else {
			highest, err := highestTrackVersionCode(pc.remoteTrack)
			if err != nil {
				return err
			}
			if vc <= highest {
				return fmt.Errorf("bundle version code %d must exceed Google Play track %q's highest version code %d", vc, pc.remoteTrack.ID, highest)
			}
			if pc.rollout != nil && hasOtherStagedRelease(pc.remoteTrack, vcStr) {
				return fmt.Errorf("Google Play track %q already has a staged release; finish it before starting another", pc.remoteTrack.ID)
			}
			uploadStep.Action = actionUpload
			uploadStep.ResourceID = vcStr
			uploadStep.Summary = fmt.Sprintf("upload %s (version code %d)", rel(pc.bundlePath), vc)
			uploadStep.Diffs = []releaseFieldDiff{{
				Field: "bundle.version_code",
				To:    vcStr,
			}}
		}
	}
	pc.uploadStepIndex = len(pc.plan.Steps)
	pc.plan.Steps = append(pc.plan.Steps, uploadStep)

	// Step 2: Metadata & media.
	metaStep := releaseStepPlan{
		ID:    "play.metadata",
		Store: storeTargetPlay,
		Kind:  "metadata",
	}
	if pc.listings == nil {
		metaStep.Action = actionSkip
		metaStep.Summary = "no store listings configured"
	} else {
		diffs, allNew, err := pc.planPlayMetadataDiffs()
		if err != nil {
			return err
		}
		metaStep.Diffs = diffs
		if len(diffs) == 0 {
			metaStep.Action = actionUnchanged
			metaStep.Summary = fmt.Sprintf("details, listings and media match Google Play (%d locale(s))", len(pc.listings.Locales))
		} else if allNew {
			metaStep.Action = actionCreate
			metaStep.Summary = fmt.Sprintf("create %d locale listing(s) on Google Play (%d change(s))", len(pc.listings.Locales), len(diffs))
		} else {
			metaStep.Action = actionUpdate
			metaStep.Summary = fmt.Sprintf("update %d metadata/media change(s) on Google Play", len(diffs))
		}
	}
	pc.metadataStepIdx = len(pc.plan.Steps)
	pc.plan.Steps = append(pc.plan.Steps, metaStep)

	// Step 3: Track release / rollout.
	releaseStep := releaseStepPlan{
		ID:    "play.release",
		Store: storeTargetPlay,
		Kind:  "release",
	}
	switch {
	case !pc.hasTrack:
		releaseStep.Action = actionSkip
		releaseStep.Summary = "no Google Play track configured"
	case pc.hasBundle:
		vcStr := strconv.FormatInt(pc.bundleIdentity.VersionCode, 10)
		if pc.rollout != nil && hasOtherStagedRelease(pc.remoteTrack, vcStr) {
			return fmt.Errorf("Google Play track %q already has a staged release; finish it before starting another", pc.remoteTrack.ID)
		}
		desired := pc.desiredPlayRelease()
		existing, found := findTrackRelease(pc.remoteTrack, vcStr)
		if found && playReleaseMatches(existing, desired) {
			releaseStep.Action = actionUnchanged
			releaseStep.ResourceID = vcStr
			releaseStep.Summary = fmt.Sprintf("track %s already serves version code %d (%s)", pc.remoteTrack.ID, pc.bundleIdentity.VersionCode, describePlayReleaseStatus(desired))
		} else {
			releaseStep.ResourceID = vcStr
			if found {
				releaseStep.Action = actionUpdate
				releaseStep.Summary = fmt.Sprintf("update track %s for version code %d (%s)", pc.remoteTrack.ID, pc.bundleIdentity.VersionCode, describePlayReleaseStatus(desired))
				releaseStep.Diffs = diffPlayReleases(pc.remoteTrack.ID, existing, desired)
			} else {
				releaseStep.Action = actionCreate
				releaseStep.Summary = fmt.Sprintf("release version code %d to track %s (%s)", pc.bundleIdentity.VersionCode, pc.remoteTrack.ID, describePlayReleaseStatus(desired))
				releaseStep.Diffs = diffPlayReleases(pc.remoteTrack.ID, playRelease{}, desired)
			}
		}
	case len(pc.releaseNotes) > 0:
		if len(pc.remoteTrack.Releases) > 1 {
			return fmt.Errorf("Google Play track %q has multiple releases; pass -android-bundle or update notes with nsgo publish -store play -track %s -version-code N", pc.remoteTrack.ID, pc.remoteTrack.ID)
		}
		if len(pc.remoteTrack.Releases) == 1 && playReleaseNotesEqual(pc.remoteTrack.Releases[0].ReleaseNotes, pc.releaseNotes) {
			releaseStep.Action = actionUnchanged
			releaseStep.Summary = fmt.Sprintf("track %s release notes match Google Play", pc.remoteTrack.ID)
		} else {
			releaseStep.Action = actionUpdate
			releaseStep.Summary = fmt.Sprintf("update track %s release notes (%d locale(s))", pc.remoteTrack.ID, len(pc.releaseNotes))
			releaseStep.Diffs = []releaseFieldDiff{{
				Field: "track." + pc.remoteTrack.ID + ".release_notes",
				To:    fmt.Sprintf("%d locale(s)", len(pc.releaseNotes)),
			}}
		}
	default:
		releaseStep.Action = actionSkip
		releaseStep.Summary = "no bundle or release notes for track"
	}
	pc.releaseStepIndex = len(pc.plan.Steps)
	pc.plan.Steps = append(pc.plan.Steps, releaseStep)

	return nil
}

func (pc *playReleaseContext) inspectPlayListings(ctx context.Context, editPath string) error {
	var details playAppDetails
	if err := pc.client.doJSON(ctx, http.MethodGet, editPath+"/details", nil, &details); err != nil && !isHTTPStatus(err, http.StatusNotFound) {
		return fmt.Errorf("read Google Play app details: %w", err)
	}
	pc.remoteDetails = details

	var listingsResp struct {
		Listings []playListingRecord `json:"listings"`
	}
	if err := pc.client.doJSON(ctx, http.MethodGet, editPath+"/listings", nil, &listingsResp); err != nil && !isHTTPStatus(err, http.StatusNotFound) {
		return fmt.Errorf("read Google Play listings: %w", err)
	}
	for _, l := range listingsResp.Listings {
		if l.Language != "" {
			pc.remoteListings[l.Language] = l
		}
	}

	for _, loc := range pc.listings.Locales {
		g := loc.GooglePlay
		langEsc := url.PathEscape(g.Locale)
		imgTypes := make([]string, 0, len(g.Screenshots)+2)
		for _, t := range sortedMapKeys(g.Screenshots) {
			if len(g.Screenshots[t]) > 0 {
				imgTypes = append(imgTypes, t)
			}
		}
		if g.FeatureGraphic != "" {
			imgTypes = append(imgTypes, "featureGraphic")
		}
		if g.Icon != "" {
			imgTypes = append(imgTypes, "icon")
		}
		if len(imgTypes) == 0 {
			continue
		}
		pc.remoteImages[g.Locale] = map[string][]playImageRecord{}
		for _, imgType := range imgTypes {
			var imgsResp struct {
				Images []playImageRecord `json:"images"`
			}
			p := fmt.Sprintf("%s/listings/%s/%s", editPath, langEsc, url.PathEscape(imgType))
			if err := pc.client.doJSON(ctx, http.MethodGet, p, nil, &imgsResp); err != nil && !isHTTPStatus(err, http.StatusNotFound) {
				return fmt.Errorf("read Google Play %s %s images: %w", g.Locale, imgType, err)
			}
			pc.remoteImages[g.Locale][imgType] = imgsResp.Images
		}
	}
	return nil
}

func (pc *playReleaseContext) planPlayMetadataDiffs() ([]releaseFieldDiff, bool, error) {
	var diffs []releaseFieldDiff

	defaultLang := strings.TrimSpace(pc.listings.Manifest.GooglePlay.DefaultLanguage)
	if defaultLang == "" && pc.listings.Manifest.DefaultLocale != "" {
		for _, loc := range pc.listings.Locales {
			if loc.Locale == pc.listings.Manifest.DefaultLocale {
				defaultLang = loc.GooglePlay.Locale
				break
			}
		}
		if defaultLang == "" {
			defaultLang = mapToGooglePlayLocale(pc.listings.Manifest.DefaultLocale)
		}
	} else if defaultLang != "" {
		defaultLang = mapToGooglePlayLocale(defaultLang)
	}

	checkDetail := func(diffKey, jsonKey, got, want string) {
		if want == "" {
			return
		}
		pc.desiredDetails[jsonKey] = want
		if got != want {
			pc.detailsChanged = true
			diffs = append(diffs, releaseFieldDiff{Field: "details." + diffKey, From: got, To: want})
		}
	}
	checkDetail("default_language", "defaultLanguage", pc.remoteDetails.DefaultLanguage, defaultLang)
	checkDetail("contact_email", "contactEmail", pc.remoteDetails.ContactEmail, pc.listings.Manifest.GooglePlay.ContactEmail)
	checkDetail("contact_website", "contactWebsite", pc.remoteDetails.ContactWebsite, pc.listings.Manifest.GooglePlay.ContactWebsite)
	checkDetail("contact_phone", "contactPhone", pc.remoteDetails.ContactPhone, pc.listings.Manifest.GooglePlay.ContactPhone)

	allNew := len(pc.listings.Locales) > 0
	for _, loc := range pc.listings.Locales {
		g := loc.GooglePlay
		remote, exists := pc.remoteListings[g.Locale]
		if exists {
			allNew = false
		}
		changed := !exists
		check := func(field, got, want string, required bool) {
			if !required && want == "" {
				return
			}
			if !exists || got != want {
				changed = true
				diffs = append(diffs, releaseFieldDiff{Field: g.Locale + "." + field, From: got, To: want})
			}
		}
		check("title", remote.Title, g.Title, true)
		check("short_description", remote.ShortDescription, g.ShortDescription, true)
		check("description", remote.FullDescription, g.Description, true)
		check("video_url", remote.Video, g.VideoURL, false)
		if changed {
			pc.changedLocales[g.Locale] = true
		}

		checkImages := func(imgType string, files []string) error {
			if len(files) == 0 {
				return nil
			}
			var existing []playImageRecord
			if m := pc.remoteImages[g.Locale]; m != nil {
				existing = m[imgType]
			}
			same, err := playImagesMatch(files, existing)
			if err != nil {
				return err
			}
			if !same {
				if pc.changedImages[g.Locale] == nil {
					pc.changedImages[g.Locale] = map[string][]string{}
				}
				pc.changedImages[g.Locale][imgType] = files
				fromDesc := ""
				if len(existing) > 0 {
					fromDesc = fmt.Sprintf("%d image(s)", len(existing))
				}
				diffs = append(diffs, releaseFieldDiff{
					Field: fmt.Sprintf("%s.%s", g.Locale, imgType),
					From:  fromDesc,
					To:    describeLocalMedia(files),
				})
			}
			return nil
		}
		for _, imgType := range sortedMapKeys(g.Screenshots) {
			if err := checkImages(imgType, g.Screenshots[imgType]); err != nil {
				return nil, false, err
			}
		}
		if g.FeatureGraphic != "" {
			if err := checkImages("featureGraphic", []string{g.FeatureGraphic}); err != nil {
				return nil, false, err
			}
		}
		if g.Icon != "" {
			if err := checkImages("icon", []string{g.Icon}); err != nil {
				return nil, false, err
			}
		}
	}

	return diffs, allNew, nil
}

func playImagesMatch(files []string, remote []playImageRecord) (bool, error) {
	if len(files) != len(remote) {
		return false, nil
	}
	for i, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return false, err
		}
		r := remote[i]
		switch {
		case r.SHA256 != "":
			sum := sha256.Sum256(data)
			if !strings.EqualFold(r.SHA256, hex.EncodeToString(sum[:])) {
				return false, nil
			}
		case r.SHA1 != "":
			sum := sha1.Sum(data)
			if !strings.EqualFold(r.SHA1, hex.EncodeToString(sum[:])) {
				return false, nil
			}
		default:
			return false, nil
		}
	}
	return true, nil
}

func (pc *playReleaseContext) desiredPlayRelease() playRelease {
	r := playRelease{
		VersionCodes:        []string{strconv.FormatInt(pc.bundleIdentity.VersionCode, 10)},
		Status:              "completed",
		Name:                pc.releaseName,
		ReleaseNotes:        pc.releaseNotes,
		InAppUpdatePriority: pc.priority,
	}
	if pc.rollout != nil {
		r.Status = "inProgress"
		r.UserFraction = pc.rollout
	}
	return r
}

func applyPlayRelease(ctx context.Context, pc *playReleaseContext, cp *releaseCheckpoint, statePath string) error {
	upStep := &pc.plan.Steps[pc.uploadStepIndex]
	metaStep := &pc.plan.Steps[pc.metadataStepIdx]
	relStep := &pc.plan.Steps[pc.releaseStepIndex]

	// Step 1: Bundle upload.
	// When metadata also has changes, stage the uploaded bundle as a draft release
	// first so live users are never exposed to stale listings if metadata fails,
	// and so resuming after a metadata failure reuses the committed bundle.
	if upStep.Action == actionUpload {
		stageAsDraft := metaStep.Action.changes()
		if err := pc.applyPlayUpload(ctx, stageAsDraft); err != nil {
			upStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, upStep.ID, releaseStepCheckpoint{
				Status:      "failed",
				Action:      string(upStep.Action),
				Fingerprint: pc.bundleHash,
				ResourceID:  upStep.ResourceID,
				Error:       err.Error(),
				UpdatedAt:   time.Now().UTC(),
			})
			return err
		}
		upStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, upStep.ID, releaseStepCheckpoint{
			Status:      "done",
			Action:      string(upStep.Action),
			Fingerprint: pc.bundleHash,
			ResourceID:  upStep.ResourceID,
			UpdatedAt:   time.Now().UTC(),
		}); err != nil {
			return err
		}
		if !stageAsDraft && relStep.Action.changes() {
			relStep.Status = "applied"
			if err := saveReleaseStep(cp, statePath, relStep.ID, releaseStepCheckpoint{
				Status:     "done",
				Action:     string(relStep.Action),
				ResourceID: relStep.ResourceID,
				UpdatedAt:  time.Now().UTC(),
			}); err != nil {
				return err
			}
		}
	} else {
		upStep.Status = stepStatusForNoop(upStep.Action)
	}

	// Step 2: Metadata & media.
	if metaStep.Action.changes() {
		if err := pc.applyPlayMetadata(ctx); err != nil {
			metaStep.Status = "failed"
			_ = saveReleaseStep(cp, statePath, metaStep.ID, releaseStepCheckpoint{
				Status:    "failed",
				Action:    string(metaStep.Action),
				Error:     err.Error(),
				UpdatedAt: time.Now().UTC(),
			})
			return err
		}
		metaStep.Status = "applied"
		if err := saveReleaseStep(cp, statePath, metaStep.ID, releaseStepCheckpoint{
			Status:    "done",
			Action:    string(metaStep.Action),
			UpdatedAt: time.Now().UTC(),
		}); err != nil {
			return err
		}
	} else {
		metaStep.Status = stepStatusForNoop(metaStep.Action)
	}

	// Step 3: Track release / promotion / notes.
	if relStep.Status == "" {
		if relStep.Action.changes() {
			if err := pc.applyPlayTrackRelease(ctx); err != nil {
				relStep.Status = "failed"
				_ = saveReleaseStep(cp, statePath, relStep.ID, releaseStepCheckpoint{
					Status:     "failed",
					Action:     string(relStep.Action),
					ResourceID: relStep.ResourceID,
					Error:      err.Error(),
					UpdatedAt:  time.Now().UTC(),
				})
				return err
			}
			relStep.Status = "applied"
			if err := saveReleaseStep(cp, statePath, relStep.ID, releaseStepCheckpoint{
				Status:     "done",
				Action:     string(relStep.Action),
				ResourceID: relStep.ResourceID,
				UpdatedAt:  time.Now().UTC(),
			}); err != nil {
				return err
			}
		} else {
			relStep.Status = stepStatusForNoop(relStep.Action)
		}
	}

	return nil
}

func (pc *playReleaseContext) applyPlayUpload(ctx context.Context, stageAsDraft bool) (err error) {
	f, err := os.Open(pc.bundlePath)
	if err != nil {
		return err
	}
	defer f.Close()

	editID, editPath, err := pc.client.openEdit(ctx, pc.packageName)
	if err != nil {
		return err
	}
	defer pc.client.discardFailedEdit(ctx, editPath, &err)

	uploaded, err := pc.client.uploadBundle(ctx, pc.packageName, editID, f, pc.bundleSize)
	if err != nil {
		return fmt.Errorf("upload App Bundle to Google Play: %w", err)
	}
	if uploaded != pc.bundleIdentity.VersionCode {
		return fmt.Errorf("Google Play returned version code %d for bundle version code %d", uploaded, pc.bundleIdentity.VersionCode)
	}

	current, err := readGooglePlayTrack(ctx, pc.client, editPath, pc.track)
	if err != nil {
		return err
	}
	vcStr := strconv.FormatInt(uploaded, 10)
	if stageAsDraft {
		// Preserve existing serving releases while staging the newly uploaded bundle as a draft.
		current.Releases = slices.DeleteFunc(current.Releases, func(r playRelease) bool {
			return r.Status == "draft" && slices.Contains(r.VersionCodes, vcStr)
		})
		current.Releases = append(current.Releases, playRelease{
			VersionCodes: []string{vcStr},
			Status:       "draft",
		})
	} else {
		applyDesiredReleaseToTrack(&current, pc.desiredPlayRelease())
	}
	if err := pc.client.writeTrack(ctx, editPath, current); err != nil {
		return err
	}
	if err := pc.client.doJSON(ctx, http.MethodPost, editPath+":validate", nil, nil); err != nil {
		return err
	}
	return pc.client.commitEdit(ctx, editPath, pc.changesNotSentForReview)
}

func (pc *playReleaseContext) applyPlayMetadata(ctx context.Context) (err error) {
	editID, editPath, err := pc.client.openEdit(ctx, pc.packageName)
	if err != nil {
		return err
	}
	defer pc.client.discardFailedEdit(ctx, editPath, &err)

	if pc.detailsChanged && len(pc.desiredDetails) > 0 {
		if err := pc.client.doJSON(ctx, http.MethodPatch, editPath+"/details", pc.desiredDetails, nil); err != nil {
			return err
		}
	}

	for _, loc := range pc.listings.Locales {
		g := loc.GooglePlay
		langEsc := url.PathEscape(g.Locale)
		if pc.changedLocales[g.Locale] {
			body := map[string]any{
				"language":         g.Locale,
				"title":            g.Title,
				"shortDescription": g.ShortDescription,
				"fullDescription":  g.Description,
			}
			if g.VideoURL != "" {
				body["video"] = g.VideoURL
			}
			if err := pc.client.doJSON(ctx, http.MethodPut, editPath+"/listings/"+langEsc, body, nil); err != nil {
				return err
			}
		}
		if imgMap := pc.changedImages[g.Locale]; len(imgMap) > 0 {
			for _, imgType := range sortedMapKeys(imgMap) {
				files := imgMap[imgType]
				if len(files) == 0 {
					continue
				}
				if err := pc.client.doJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/listings/%s/%s", editPath, langEsc, url.PathEscape(imgType)), nil, nil); err != nil {
					return err
				}
				for _, f := range files {
					if err := pc.client.uploadImage(ctx, pc.packageName, editID, g.Locale, imgType, f); err != nil {
						return err
					}
				}
			}
		}
	}

	if err := pc.client.doJSON(ctx, http.MethodPost, editPath+":validate", nil, nil); err != nil {
		return err
	}
	return pc.client.commitEdit(ctx, editPath, pc.changesNotSentForReview)
}

func (pc *playReleaseContext) applyPlayTrackRelease(ctx context.Context) (err error) {
	_, editPath, err := pc.client.openEdit(ctx, pc.packageName)
	if err != nil {
		return err
	}
	defer pc.client.discardFailedEdit(ctx, editPath, &err)

	current, err := readGooglePlayTrack(ctx, pc.client, editPath, pc.track)
	if err != nil {
		return err
	}
	if pc.hasBundle {
		applyDesiredReleaseToTrack(&current, pc.desiredPlayRelease())
	} else {
		if _, err := current.setReleaseNotes("", pc.releaseNotes); err != nil {
			return err
		}
	}
	if err := pc.client.writeTrack(ctx, editPath, current); err != nil {
		return err
	}
	if err := pc.client.doJSON(ctx, http.MethodPost, editPath+":validate", nil, nil); err != nil {
		return err
	}
	return pc.client.commitEdit(ctx, editPath, pc.changesNotSentForReview)
}

func applyDesiredReleaseToTrack(track *playTrack, desired playRelease) {
	if desired.UserFraction != nil {
		// Keep only the completed release that serves everyone else; drafts, halted
		// releases, and any prior entry for the same version code are replaced.
		track.Releases = slices.DeleteFunc(track.Releases, func(r playRelease) bool {
			if r.Status != "completed" {
				return true
			}
			for _, vc := range desired.VersionCodes {
				if slices.Contains(r.VersionCodes, vc) {
					return true
				}
			}
			return false
		})
	} else {
		track.Releases = track.Releases[:0]
	}
	track.Releases = append(track.Releases, desired)
}

func trackHasVersionCode(track playTrack, vc string) bool {
	_, ok := findTrackRelease(track, vc)
	return ok
}

func findTrackRelease(track playTrack, vc string) (playRelease, bool) {
	for _, r := range track.Releases {
		if slices.Contains(r.VersionCodes, vc) {
			return r, true
		}
	}
	return playRelease{}, false
}

func highestTrackVersionCode(track playTrack) (int64, error) {
	var highest int64
	for _, r := range track.Releases {
		for _, code := range r.VersionCodes {
			n, err := strconv.ParseInt(code, 10, 64)
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("Google Play track %q returned an invalid version code %q", track.ID, code)
			}
			highest = max(highest, n)
		}
	}
	return highest, nil
}

func hasOtherStagedRelease(track playTrack, vc string) bool {
	for _, r := range track.Releases {
		if r.staged() && !slices.Contains(r.VersionCodes, vc) {
			return true
		}
	}
	return false
}

func playReleaseMatches(got, want playRelease) bool {
	if got.Status != want.Status {
		return false
	}
	if !floatPtrEqual(got.UserFraction, want.UserFraction) {
		return false
	}
	if want.Name != "" && got.Name != want.Name {
		return false
	}
	if want.InAppUpdatePriority != nil {
		if got.InAppUpdatePriority == nil || *got.InAppUpdatePriority != *want.InAppUpdatePriority {
			return false
		}
	}
	if len(want.ReleaseNotes) > 0 && !playReleaseNotesEqual(got.ReleaseNotes, want.ReleaseNotes) {
		return false
	}
	return true
}

func playReleaseNotesEqual(a, b []playReleaseNote) bool {
	if len(a) != len(b) {
		return false
	}
	am := make(map[string]string, len(a))
	for _, n := range a {
		am[n.Language] = n.Text
	}
	for _, n := range b {
		if am[n.Language] != n.Text {
			return false
		}
	}
	return true
}

func diffPlayReleases(track string, got, want playRelease) []releaseFieldDiff {
	var diffs []releaseFieldDiff
	prefix := "track." + track
	gotVC := strings.Join(got.VersionCodes, ",")
	wantVC := strings.Join(want.VersionCodes, ",")
	if gotVC != wantVC {
		diffs = append(diffs, releaseFieldDiff{Field: prefix + ".version_codes", From: gotVC, To: wantVC})
	}
	if got.Status != want.Status {
		diffs = append(diffs, releaseFieldDiff{Field: prefix + ".status", From: got.Status, To: want.Status})
	}
	if !floatPtrEqual(got.UserFraction, want.UserFraction) {
		diffs = append(diffs, releaseFieldDiff{Field: prefix + ".user_fraction", From: formatFloatPtr(got.UserFraction), To: formatFloatPtr(want.UserFraction)})
	}
	if want.Name != "" && got.Name != want.Name {
		diffs = append(diffs, releaseFieldDiff{Field: prefix + ".name", From: got.Name, To: want.Name})
	}
	if want.InAppUpdatePriority != nil && (got.InAppUpdatePriority == nil || *got.InAppUpdatePriority != *want.InAppUpdatePriority) {
		diffs = append(diffs, releaseFieldDiff{Field: prefix + ".in_app_update_priority", From: formatIntPtr(got.InAppUpdatePriority), To: formatIntPtr(want.InAppUpdatePriority)})
	}
	if len(want.ReleaseNotes) > 0 && !playReleaseNotesEqual(got.ReleaseNotes, want.ReleaseNotes) {
		diffs = append(diffs, releaseFieldDiff{
			Field: prefix + ".release_notes",
			From:  fmt.Sprintf("%d locale(s)", len(got.ReleaseNotes)),
			To:    fmt.Sprintf("%d locale(s)", len(want.ReleaseNotes)),
		})
	}
	return diffs
}

func describePlayReleaseStatus(r playRelease) string {
	if r.UserFraction != nil {
		return fmt.Sprintf("staged rollout at %g", *r.UserFraction)
	}
	return "full rollout, 100%"
}

func loadReleaseCheckpoint(path, appID, version string) (*releaseCheckpoint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read release checkpoint %s: %w", rel(path), err)
	}
	var cp releaseCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return nil, fmt.Errorf("parse release checkpoint %s: %w", rel(path), err)
	}
	if cp.SchemaVersion != releaseStateSchemaVersion || cp.AppID != appID || cp.Version != version {
		return nil, nil
	}
	if cp.Steps == nil {
		cp.Steps = map[string]releaseStepCheckpoint{}
	}
	return &cp, nil
}

func saveReleaseStep(cp *releaseCheckpoint, path, stepID string, rec releaseStepCheckpoint) error {
	if cp.Steps == nil {
		cp.Steps = map[string]releaseStepCheckpoint{}
	}
	cp.Steps[stepID] = rec
	cp.UpdatedAt = time.Now().UTC()
	return writeReleaseCheckpoint(path, cp)
}

func writeReleaseCheckpoint(path string, cp *releaseCheckpoint) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".publish-release-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func emitReleasePlan(w io.Writer, plan releasePlan, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	}
	return writeReleasePlan(w, plan)
}

func writeReleasePlan(w io.Writer, plan releasePlan) error {
	mode := "Release"
	if plan.DryRun {
		mode = "Release plan"
	}
	if _, err := fmt.Fprintf(w, "%s for %s %s (%s)\n", mode, plan.AppName, plan.Version, plan.AppID); err != nil {
		return err
	}
	for _, sp := range plan.Stores {
		title := sp.Store
		switch sp.Store {
		case storeTargetAppStore:
			title = fmt.Sprintf("App Store Connect (%s · %s)", strings.ToLower(sp.Platform), sp.Version)
		case storeTargetPlay:
			if sp.Track != "" {
				title = fmt.Sprintf("Google Play (%s · %s)", sp.Track, sp.PackageName)
			} else {
				title = fmt.Sprintf("Google Play (%s)", sp.PackageName)
			}
		}
		if _, err := fmt.Fprintf(w, "\n%s\n", title); err != nil {
			return err
		}
		for _, warning := range sp.Warnings {
			if _, err := fmt.Fprintf(w, "  warn: %s\n", warning); err != nil {
				return err
			}
		}
		for _, step := range sp.Steps {
			tag := string(step.Action)
			if step.Status != "" && step.Status != "planned" && !plan.DryRun {
				tag = step.Status
			}
			if _, err := fmt.Fprintf(w, "  [%-9s] %-22s %s\n", tag, step.ID, step.Summary); err != nil {
				return err
			}
			for _, d := range step.Diffs {
				from := truncateDiffValue(d.From)
				to := truncateDiffValue(d.To)
				if from == "" {
					if _, err := fmt.Fprintf(w, "                %s: (none) -> %s\n", d.Field, to); err != nil {
						return err
					}
				} else {
					if _, err := fmt.Fprintf(w, "                %s: %s -> %s\n", d.Field, from, to); err != nil {
						return err
					}
				}
			}
		}
	}
	if !plan.HasChanges {
		_, err := fmt.Fprintln(w, "\nNothing to do.")
		return err
	}
	return nil
}

func markPlanUnchanged(plan *releasePlan) {
	for i := range plan.Stores {
		for j := range plan.Stores[i].Steps {
			plan.Stores[i].Steps[j].Status = stepStatusForNoop(plan.Stores[i].Steps[j].Action)
		}
	}
}

func stepStatusForNoop(action releaseAction) string {
	switch action {
	case actionReuse:
		return "reused"
	case actionSkip:
		return "skipped"
	default:
		return "unchanged"
	}
}

func truncateDiffValue(s string) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	runes := []rune(s)
	if len(runes) > 80 {
		return string(runes[:77]) + "..."
	}
	return s
}

func ascRawRelID(rel ascRawRelationship) string {
	if len(rel.Data) == 0 {
		return ""
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rel.Data, &obj); err != nil {
		return ""
	}
	return obj.ID
}

func ascResAttrString(r ascResource, key string) string {
	v, _ := r.Attributes[key].(string)
	return v
}

func ascAttrInt64(r ascResource, key string) int64 {
	switch v := r.Attributes[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}

func isHTTPStatus(err error, code int) bool {
	if err == nil {
		return false
	}
	if playErr, ok := errors.AsType[*googlePlayError](err); ok {
		return playErr.StatusCode == code
	}
	if ascErr, ok := errors.AsType[*appStoreError](err); ok {
		return ascErr.StatusCode == code
	}
	return strings.Contains(err.Error(), fmt.Sprintf("(HTTP %d)", code))
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func formatFloatPtr(f *float64) string {
	if f == nil {
		return ""
	}
	return strconv.FormatFloat(*f, 'g', -1, 64)
}

func formatIntPtr(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

func cmpOr(a, b string) string {
	return cmp.Or(a, b)
}
