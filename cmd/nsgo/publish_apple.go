package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// appleUpload identifies the main bundle from the actual store package.
type appleUpload struct {
	bundle, version, build, platform string
	hasExportCompliance              bool
}

func publishApple(ctx context.Context, target string, args []string) error {
	_, _, _, err := publishAppleResult(ctx, target, args)
	return err
}

func publishAppleResult(ctx context.Context, target string, args []string) (out *publishOutput, jsonOutput bool, help bool, err error) {
	flags := flag.NewFlagSet("publish "+target, flag.ContinueOnError)
	flags.BoolVar(&jsonOutput, "json", false, "write a machine-readable JSON result object to stdout; progress stays on stderr")
	sessionPath := flags.String("session", "", "path to cached Apple web session JSON `file` for agreement preflight (default: NSGO_APPLE_WEB_SESSION or user cache)")
	paid := flags.Bool("paid", false, "warn when the Paid Applications Agreement is not active")
	checkRole := flags.Bool("check-role", false, "verify the configured App Store Connect API key's role via a cached Apple web session before uploading")
	appleID := flags.String("apple-id", "", "Apple ID `email` whose cached web session -check-role uses (default: NSGO_APPLE_ID or last signed-in session)")
	appleProvider := flags.String("apple-provider", "", "App Store Connect `provider` ID or public provider ID to select for -check-role (default: NSGO_APPLE_PROVIDER)")
	var o applePublishOptions
	flags.StringVar(&o.groups, "group", "", "comma-separated TestFlight beta `groups` (names or IDs) to distribute the build to")
	flags.StringVar(&o.testers, "tester", "", "comma-separated individual TestFlight tester `emails` to assign the build to")
	flags.StringVar(&o.testFlightFile, "testflight", "", "TestFlight YAML `file` declaring beta groups and testers to sync idempotently")
	flags.StringVar(&o.listings, "listings", "", "store listings `directory` for TestFlight What to Test notes, beta descriptions and review details")
	usesNonExempt := flags.Bool("uses-non-exempt-encryption", false, "answer App Store Connect export compliance when Info.plist omits ITSAppUsesNonExemptEncryption")
	submit := flags.Bool("submit", true, "submit for Beta App Review when distributing to external groups")
	notify := flags.Bool("notify", true, "notify TestFlight testers automatically when the build is ready")
	flags.BoolVar(&o.uploaded, "uploaded", false, "apply the TestFlight settings to the package's build that App Store Connect already has, without uploading it again")
	flags.BoolVar(&o.dryRun, "dry-run", false, "validate the package, TestFlight configuration and App Store Connect state without uploading or making changes")
	ext := ".ipa"
	if target == "macos" {
		ext = ".pkg"
	}
	help, err = parseStoreFlagSet(flags, args, 1)
	if help || err != nil {
		return nil, hasJSONFlag(flags, args), help, err
	}
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "uses-non-exempt-encryption":
			o.usesNonExemptEncryption = usesNonExempt
		case "submit":
			o.submitForReview = submit
		case "notify":
			o.notify = notify
		}
	})
	if (*appleID != "" || *appleProvider != "") && !*checkRole {
		return nil, jsonOutput, false, usageError(fmt.Errorf("%s: -apple-id and -apple-provider require -check-role", flags.Name()))
	}
	if file := flags.Arg(0); !strings.EqualFold(filepath.Ext(file), ext) {
		return nil, jsonOutput, false, usageError(fmt.Errorf("%s: give the signed %s file from a store build", flags.Name(), ext))
	}
	if (!o.dryRun && !o.uploaded || target == "macos") && runtime.GOOS != "darwin" {
		return nil, jsonOutput, false, fmt.Errorf("%s runs on macOS with Xcode", flags.Name())
	}
	file, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return nil, jsonOutput, false, err
	}
	var build appleUpload
	if target == "ios" {
		build, err = readAppleIPA(ctx, file)
	} else {
		build, err = readApplePkg(ctx, file)
	}
	if err != nil {
		return nil, jsonOutput, false, validationError(fmt.Errorf("%s: %w", rel(file), err))
	}
	var p *project
	if loaded, loadErr := load("."); loadErr == nil {
		p = loaded
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		return nil, jsonOutput, false, validationError(loadErr)
	}
	plan, err := buildTestFlightPlan(o, p, build)
	if err != nil {
		return nil, jsonOutput, false, validationError(err)
	}
	uploader, err := newAppleUploader()
	if err != nil {
		return nil, jsonOutput, false, err
	}
	defer uploader.close()
	if *checkRole {
		keyID := uploader.keyID
		id, prov := *appleID, *appleProvider
		uploader.roleCheck = func(ctx context.Context) error {
			_, err := verifyConfiguredAppleAPIKeyRole(ctx, appleAPIKeyRoleCheckOptions{
				keyID:         keyID,
				steps:         []applePublishStep{applePublishStepUploads},
				appleID:       id,
				appleProvider: prov,
			})
			return err
		}
	}
	webClient, strict, err := loadOptionalAppleWebAgreementsClient(*sessionPath)
	if err != nil {
		return nil, jsonOutput, false, err
	}
	uploader.webAgreements = webClient
	uploader.webAgreementsStrict = strict
	uploader.paidApp = *paid
	if !uploader.paidApp && p != nil && p.Apple.Purchases {
		uploader.paidApp = true
	}
	res, warnings, err := uploader.publishWithPlanResult(ctx, file, build, plan)
	if err != nil {
		return nil, jsonOutput, false, err
	}
	action := "upload"
	switch {
	case plan.dryRun:
		action = "validate"
	case plan.uploaded:
		action = "distribute"
	}
	return &publishOutput{
		SchemaVersion: publishJSONSchemaVersion,
		OK:            true,
		Command:       "publish " + target,
		Action:        action,
		DryRun:        plan.dryRun,
		AppStore:      &res,
		Warnings:      warnings,
	}, jsonOutput, false, nil
}

func readAppleIPA(ctx context.Context, file string) (appleUpload, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return appleUpload{}, err
	}
	defer z.Close()
	var info *zip.File
	for _, f := range z.File {
		parts := strings.SplitN(f.Name, "/", 4)
		if len(parts) != 3 || parts[0] != "Payload" || !strings.HasSuffix(parts[1], ".app") || parts[2] != "Info.plist" {
			continue
		}
		if info != nil {
			return appleUpload{}, errors.New("IPA contains multiple app bundles")
		}
		info = f
	}
	if info == nil {
		return appleUpload{}, errors.New("IPA must contain Payload/*.app/Info.plist")
	}
	r, err := info.Open()
	if err != nil {
		return appleUpload{}, err
	}
	defer r.Close()
	return readAppleUploadPlist(ctx, r, "IOS")
}

func readApplePkg(ctx context.Context, file string) (appleUpload, error) {
	dir, err := os.MkdirTemp("", "nsgo-app-store-*")
	if err != nil {
		return appleUpload{}, err
	}
	defer os.RemoveAll(dir)
	dst := filepath.Join(dir, "package")
	if err := run(ctx, "pkgutil", "--expand-full", file, dst); err != nil {
		return appleUpload{}, err
	}
	var info string
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || !strings.HasSuffix(d.Name(), ".app") {
			return nil
		}
		if info != "" {
			return errors.New("PKG contains multiple app bundles")
		}
		info = filepath.Join(path, "Contents", "Info.plist")
		return filepath.SkipDir
	})
	if err != nil {
		return appleUpload{}, err
	}
	if info == "" {
		return appleUpload{}, errors.New("PKG contains no macOS app bundle")
	}
	r, err := os.OpenInRoot(dst, strings.TrimPrefix(info, dst+string(filepath.Separator)))
	if err != nil {
		return appleUpload{}, err
	}
	defer r.Close()
	return readAppleUploadPlist(ctx, r, "MAC_OS")
}

func readAppleUploadPlist(ctx context.Context, r io.Reader, platform string) (appleUpload, error) {
	const maxPlist = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxPlist+1))
	if err != nil {
		return appleUpload{}, err
	}
	if len(data) > maxPlist {
		return appleUpload{}, errors.New("app Info.plist exceeds 1 MiB")
	}
	if bytes.HasPrefix(data, []byte("bplist00")) {
		cmd := exec.CommandContext(ctx, "plutil", "-convert", "xml1", "-o", "-", "-")
		cmd.Stdin = bytes.NewReader(data)
		data, err = cmd.Output()
		if err != nil {
			return appleUpload{}, fmt.Errorf("convert binary Info.plist: %w", err)
		}
	}
	v, err := decodePlist(data)
	if err != nil {
		return appleUpload{}, fmt.Errorf("read app Info.plist: %w", err)
	}
	dict, _ := v.(map[string]any)
	bundle, _ := dict["CFBundleIdentifier"].(string)
	version, _ := dict["CFBundleShortVersionString"].(string)
	build, _ := dict["CFBundleVersion"].(string)
	if bundle == "" || version == "" || build == "" {
		return appleUpload{}, errors.New("app Info.plist needs CFBundleIdentifier, CFBundleShortVersionString and CFBundleVersion")
	}
	if platform == "IOS" {
		platforms, _ := dict["CFBundleSupportedPlatforms"].([]any)
		if !slices.Contains(platforms, any("iPhoneOS")) {
			return appleUpload{}, errors.New("IPA must target iOS devices")
		}
	}
	_, hasExportCompliance := dict["ITSAppUsesNonExemptEncryption"]
	return appleUpload{bundle: bundle, version: version, build: build, platform: platform, hasExportCompliance: hasExportCompliance}, nil
}
