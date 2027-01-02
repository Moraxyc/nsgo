package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// appleUploader checks a build against App Store Connect and delivers it with Xcode's altool, which takes the API key as a .p8 file.
type appleUploader struct {
	store               *appStoreClient
	webAgreements       *appleWebAgreementsClient
	webAgreementsStrict bool
	paidApp             bool
	keyID, issuer       string
	keyFile             string
	roleCheck           func(context.Context) error
	removeKeyFiles      func()
	pollInterval        time.Duration
	waitTimeout         time.Duration
	uploadFunc          func(ctx context.Context, file string, build appleUpload) error
}

// newAppleUploader reads the App Store Connect key that store listings read, NSGO_APP_STORE_KEY or else the notarization key. A key given as PEM text is written to a private temporary file for altool; close removes it.
func newAppleUploader() (appleUploader, error) {
	key, keyID, issuer, err := appStoreCredentialsFromEnv()
	if err != nil {
		return appleUploader{}, err
	}
	priv, err := loadECDSAPrivateKey(key)
	if err != nil {
		return appleUploader{}, authError(storeTargetAppStore, fmt.Errorf("App Store Connect key: %w", err))
	}
	u := appleUploader{
		store: &appStoreClient{
			baseURL:    defaultAppStoreConnectBaseURL,
			httpClient: &http.Client{Timeout: 60 * time.Second},
			tokenFunc: func(context.Context) (string, error) {
				return signAppStoreJWT(priv, keyID, issuer, time.Now())
			},
		},
		keyID:          keyID,
		issuer:         issuer,
		removeKeyFiles: func() {},
	}
	if !strings.Contains(key, "-----BEGIN") {
		if u.keyFile, err = filepath.Abs(key); err != nil {
			return appleUploader{}, err
		}
		return u, nil
	}
	dir, err := os.MkdirTemp("", "nsgo-app-store-key-*")
	if err != nil {
		return appleUploader{}, err
	}
	u.keyFile = filepath.Join(dir, "AuthKey_"+filepath.Base(keyID)+".p8")
	if err := os.WriteFile(u.keyFile, []byte(key), 0o600); err != nil {
		os.RemoveAll(dir)
		return appleUploader{}, err
	}
	u.removeKeyFiles = func() { os.RemoveAll(dir) }
	return u, nil
}

func (u appleUploader) close() { u.removeKeyFiles() }

func (u appleUploader) publish(ctx context.Context, file string, build appleUpload) error {
	_, _, err := u.publishResult(ctx, file, build)
	return err
}

func (u appleUploader) publishResult(ctx context.Context, file string, build appleUpload) (applePublishResult, []string, error) {
	return u.publishWithPlanResult(ctx, file, build, testFlightPlan{})
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (u appleUploader) uploadPackage(ctx context.Context, file string, build appleUpload) error {
	if u.uploadFunc != nil {
		return u.uploadFunc(ctx, file, build)
	}
	event("uploading %s %s (%s) to App Store Connect and waiting for processing", build.bundle, build.version, build.build)
	var out syncBuffer
	w := io.MultiWriter(os.Stderr, &out)
	cmd := exec.CommandContext(ctx, "xcrun", "altool", "--upload-package", file, "--wait", "--show-progress",
		"--api-key", u.keyID, "--api-issuer", u.issuer, "--p8-file-path", u.keyFile)
	cmd.Stdout, cmd.Stderr = w, w
	// altool follows the transfer with a log stream, which it may leave running.
	defer endLeftovers(cmd)()
	if err := cmd.Run(); err != nil {
		wrapped := fmt.Errorf("App Store Connect upload or processing failed: %w", err)
		if errors.Is(err, exec.ErrNotFound) {
			return wrapped
		}
		if detailErr := parseAltoolUploadOutput(out.String()); detailErr != nil {
			wrapped = fmt.Errorf("App Store Connect upload or processing failed (%w): %v", err, detailErr)
		}
		return apiError(storeTargetAppStore, 0, "UPLOAD_FAILED", wrapped)
	}
	if err := parseAltoolUploadOutput(out.String()); err != nil {
		return apiError(storeTargetAppStore, 0, "UPLOAD_FAILED",
			fmt.Errorf("App Store Connect rejected %s %s (%s): %w", build.bundle, build.version, build.build, err))
	}
	done("App Store Connect processed %s %s (%s)", build.bundle, build.version, build.build)
	return nil
}

// parseAltoolUploadOutput inspects altool --upload-package --wait output for
// server-side build/import failures that altool can report while exiting 0.
func parseAltoolUploadOutput(output string) error {
	var (
		buildStatus      string
		importStatus     string
		isOnASC          string
		processingErrors []string
		inErrors         bool
	)
	for rawLine := range strings.SplitSeq(output, "\n") {
		rawLine = strings.TrimSuffix(rawLine, "\r")
		if idx := strings.LastIndexByte(rawLine, '\r'); idx >= 0 {
			rawLine = rawLine[idx+1:]
		}
		line := strings.TrimSpace(rawLine)
		if line == "" || isAltoolSeparatorLine(line) {
			inErrors = false
			continue
		}
		if after, ok := strings.CutPrefix(line, "="); ok {
			line = strings.TrimSpace(after)
			if line == "" || isAltoolSeparatorLine(line) {
				inErrors = false
				continue
			}
		}
		if key, val, ok := splitAltoolField(line); ok {
			inErrors = false
			switch key {
			case "BUILD-STATUS":
				buildStatus = strings.ToUpper(val)
			case "IMPORT-STATUS":
				importStatus = strings.ToUpper(val)
			case "IS-ON-APP-STORE-CONNECT":
				isOnASC = strings.ToLower(val)
			case "PROCESSING-ERRORS":
				inErrors = true
				if val != "" {
					processingErrors = append(processingErrors, val)
				}
			}
			continue
		}
		if inErrors {
			processingErrors = append(processingErrors, line)
		}
	}

	buildFailed := buildStatus == "FAILED" || buildStatus == "INVALID"
	importFailed := importStatus == "FAILED"
	notOnASCWithFailure := isOnASC == "false" && (len(processingErrors) > 0 ||
		(importStatus != "" && importStatus != "UPLOADED" && importStatus != "PROCESSING" && importStatus != "VALID"))
	if !buildFailed && !importFailed && !notOnASCWithFailure {
		return nil
	}

	var statuses []string
	if buildStatus != "" && buildFailed {
		statuses = append(statuses, "BUILD-STATUS: "+buildStatus)
	}
	if importStatus != "" && (importFailed || notOnASCWithFailure) {
		statuses = append(statuses, "IMPORT-STATUS: "+importStatus)
	}
	if isOnASC == "false" && (len(statuses) == 0 || notOnASCWithFailure) {
		statuses = append(statuses, "IS-ON-APP-STORE-CONNECT: false")
	}
	summary := strings.Join(statuses, ", ")
	if len(processingErrors) > 0 {
		return fmt.Errorf("altool reported %s: %s", summary, strings.Join(processingErrors, "; "))
	}
	return fmt.Errorf("altool reported %s", summary)
}

func isAltoolSeparatorLine(s string) bool {
	if len(s) < 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '=' {
			return false
		}
	}
	return true
}

func splitAltoolField(line string) (key, val string, ok bool) {
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return "", "", false
	}
	candidate := line[:colon]
	hasLetter := false
	for i := 0; i < len(candidate); i++ {
		c := candidate[i]
		switch {
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c >= '0' && c <= '9', c == '-':
		default:
			return "", "", false
		}
	}
	if !hasLetter {
		return "", "", false
	}
	return candidate, strings.TrimSpace(line[colon+1:]), true
}

// preflightBuild finds the build's app and checks that App Store Connect has the build when it is uploaded already, and lacks it when it is not.
func (u appleUploader) preflightBuild(ctx context.Context, build appleUpload, uploaded bool) (string, error) {
	if !uploaded {
		return u.checkBuild(ctx, build)
	}
	appID, err := u.findApp(ctx, build)
	if err != nil {
		return "", err
	}
	id, _, err := u.lookupBuild(ctx, appID, build)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", validationError(fmt.Errorf("App Store Connect has no build %s of %s %s (%s): publish it without -uploaded first", build.build, build.bundle, build.version, build.platform))
	}
	return appID, nil
}

func (u appleUploader) list(ctx context.Context, resource string, query url.Values) ([]ascResource, error) {
	var result ascListResponse
	if err := u.store.doJSON(ctx, http.MethodGet, "/v1/"+resource+"?"+query.Encode(), nil, &result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, fmt.Errorf("App Store Connect returned no %s list", resource)
	}
	return result.Data, nil
}

func (u appleUploader) buildQuery(appID string, build appleUpload, processingStates, fields string) url.Values {
	query := url.Values{
		"filter[app]":                        {appID},
		"filter[version]":                    {build.build},
		"filter[preReleaseVersion.platform]": {build.platform},
		"fields[builds]":                     {fields},
		"limit":                              {"1"},
	}
	if processingStates != "" {
		query.Set("filter[processingState]", processingStates)
	}
	// macOS build numbers are shared across all versions of an app. iOS starts a new sequence for each app version.
	if build.platform == "IOS" {
		query.Set("filter[preReleaseVersion.version]", build.version)
	}
	return query
}

func (u appleUploader) findApp(ctx context.Context, build appleUpload) (string, error) {
	apps, err := u.list(ctx, "apps", url.Values{
		"filter[bundleId]": {build.bundle},
		"fields[apps]":     {"bundleId"},
		"limit":            {"2"},
	})
	if err != nil {
		return "", err
	}
	if len(apps) != 1 || apps[0].ID == "" || apps[0].Attributes["bundleId"] != build.bundle {
		return "", apiError(storeTargetAppStore, 0, "APP_NOT_FOUND", fmt.Errorf("App Store Connect has no matching app for %s visible to the API key", build.bundle))
	}
	return apps[0].ID, nil
}

func (u appleUploader) checkBuild(ctx context.Context, build appleUpload) (string, error) {
	appID, err := u.findApp(ctx, build)
	if err != nil {
		return "", err
	}
	builds, err := u.list(ctx, "builds", u.buildQuery(appID, build, "PROCESSING,VALID", "version"))
	if err != nil {
		return "", err
	}
	if len(builds) != 0 {
		return "", validationError(fmt.Errorf("App Store Connect already has build %s for %s (%s), increment build_number and build the package again, or pass -uploaded to distribute that build in TestFlight", build.build, build.bundle, build.platform))
	}
	return appID, nil
}

func (u appleUploader) lookupBuild(ctx context.Context, appID string, build appleUpload) (id, processingState string, err error) {
	builds, err := u.list(ctx, "builds", u.buildQuery(appID, build, "", "version,processingState"))
	if err != nil {
		return "", "", err
	}
	if len(builds) == 0 {
		return "", "", nil
	}
	state, _ := builds[0].Attributes["processingState"].(string)
	return builds[0].ID, state, nil
}
