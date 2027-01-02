package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// The notary service checks a Developer ID build for malware and issues a
// ticket that Gatekeeper accepts, so a downloaded app opens without
// warnings. nsgo build uses Apple's single-stage distribution flow: it
// submits the signed disk image, or the app zipped when built without a
// DMG, waits for the verdict and staples the ticket. For a DMG build, the
// ticket is stapled to the outer .dmg and to the standalone .app beside it
// in the build output; the read-only .app copy inside the .dmg carries no
// separate stapled ticket, matching Apple's guidance. After stapling,
// nsgo build validates the distributed artifact — the stapled outer .dmg
// and the mounted .app copy's code signature, or the standalone .app's
// ticket and signature when built without a DMG — before release signing.

// notaryKeyEnv are the environment variables of an App Store Connect API
// key: the .p8 file, its ID and its issuer.
var notaryKeyEnv = [3]string{"NSGO_NOTARY_KEY", "NSGO_NOTARY_KEY_ID", "NSGO_NOTARY_ISSUER"}

// notarizing reports whether nsgo build notarizes the macOS package: it
// has a keychain profile or an API key to do it with, and is no store
// build, which App Review checks instead.
func (p *project) notarizing() bool {
	return p.Release && p.channel() != channelStore && (p.Sign.Notarize != "" || os.Getenv(notaryKeyEnv[0]) != "")
}

// notaryCredentials are notarytool's arguments naming the credentials: the
// API key the environment gives, else sign.notarize's keychain profile.
func (p *project) notaryCredentials() ([]string, error) {
	if key := os.Getenv(notaryKeyEnv[0]); key != "" {
		id, issuer := os.Getenv(notaryKeyEnv[1]), os.Getenv(notaryKeyEnv[2])
		if id == "" || issuer == "" {
			return nil, fmt.Errorf("%s needs %s and %s", notaryKeyEnv[0], notaryKeyEnv[1], notaryKeyEnv[2])
		}
		return []string{"--key", key, "--key-id", id, "--issuer", issuer}, nil
	}
	return []string{"--keychain-profile", p.Sign.Notarize}, nil
}

// checkNotarizing refuses to notarize what the service would refuse, an
// app without a Developer ID signature, before anything is built. Only
// macOS packages are notarized, so builds of other targets need none.
func (p *project) checkNotarizing(targets []string) error {
	if !p.notarizing() || !slices.ContainsFunc(targets, func(t string) bool { return strings.HasPrefix(t, "macos_") }) {
		return nil
	}
	if p.Sign.Identity == "" || p.Sign.Identity == "-" {
		return errors.New("notarizing needs sign.identity, a Developer ID Application identity")
	}
	return nil
}

// notarizeMac notarizes the macOS package in dir: dmg when there is one,
// else app zipped. For a DMG build, it staples the ticket to the standalone
// app in the build output and to the outer dmg (the read-only app copy inside
// the dmg carries no separate stapled ticket), then validates the stapled
// dmg and the mounted app copy's code signature. Without a dmg, it staples
// and validates app directly.
func notarizeMac(ctx context.Context, p *project, app, dmg string) error {
	if !p.notarizing() {
		return nil
	}
	file := dmg
	if file == "" {
		zip, err := os.CreateTemp("", "nsgo-notarize-*.zip")
		if err != nil {
			return err
		}
		zip.Close()
		defer os.Remove(zip.Name())
		if err := run(ctx, "ditto", "-c", "-k", "--keepParent", app, zip.Name()); err != nil {
			return err
		}
		file = zip.Name()
	}
	if err := notarize(ctx, p, file); err != nil {
		return err
	}
	stage(ctx, "stapling the ticket")
	if err := run(ctx, "xcrun", "stapler", "staple", app); err != nil {
		return err
	}
	if dmg != "" {
		if err := run(ctx, "xcrun", "stapler", "staple", dmg); err != nil {
			return err
		}
	}
	return validateNotarizedMac(ctx, app, dmg)
}

// validateNotarizedMac verifies the distributed macOS artifact after
// notarization and stapling, before release/update signatures are produced.
func validateNotarizedMac(ctx context.Context, app, dmg string) error {
	if dmg == "" {
		stage(ctx, "validating the notarized app")
		if err := run(ctx, "xcrun", "stapler", "validate", app); err != nil {
			return err
		}
		return run(ctx, "codesign", "--verify", "--deep", "--strict", app)
	}
	return validateNotarizedDMG(ctx, app, dmg)
}

// validateNotarizedDMG checks the stapled ticket on the outer disk image and
// verifies the code signature of the .app copy mounted read-only from it.
func validateNotarizedDMG(ctx context.Context, app, dmg string) (retErr error) {
	stage(ctx, "validating the notarized disk image")
	if err := run(ctx, "xcrun", "stapler", "validate", dmg); err != nil {
		return err
	}
	// External build volumes can hold the image but reject a mount point.
	mnt, err := os.MkdirTemp("", "nsgo-dmg-verify-")
	if err != nil {
		return err
	}
	defer os.Remove(mnt)
	if err := hdiutil(ctx, "attach", "-nobrowse", "-readonly", "-mountpoint", mnt, dmg); err != nil {
		return fmt.Errorf("mounting notarized disk image %s: %w", filepath.Base(dmg), err)
	}
	defer func() {
		detachCtx := context.WithoutCancel(ctx)
		if derr := hdiutil(detachCtx, "detach", mnt); derr != nil {
			if ferr := run(detachCtx, "hdiutil", "detach", "-force", mnt); ferr != nil {
				retErr = errors.Join(retErr, derr, ferr)
			}
		}
	}()
	mountedApp, err := findMountedApp(mnt, app)
	if err != nil {
		return fmt.Errorf("validating notarized disk image %s: %w", filepath.Base(dmg), err)
	}
	return run(ctx, "codesign", "--verify", "--deep", "--strict", mountedApp)
}

func findMountedApp(mnt, app string) (string, error) {
	if app != "" {
		name := filepath.Base(app)
		candidate := filepath.Join(mnt, name)
		info, err := os.Stat(candidate)
		if err != nil {
			return "", fmt.Errorf("missing %s in mounted disk image: %w", name, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%s in mounted disk image is not a bundle directory", name)
		}
		return candidate, nil
	}
	entries, err := os.ReadDir(mnt)
	if err != nil {
		return "", err
	}
	var apps []string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".app") {
			apps = append(apps, filepath.Join(mnt, entry.Name()))
		}
	}
	if len(apps) != 1 {
		return "", fmt.Errorf("expected 1 .app bundle in mounted disk image, found %d", len(apps))
	}
	return apps[0], nil
}

// notarize submits file to the notary service and waits for its verdict,
// which takes minutes; a rejection comes with the service's log, which
// says what it found.
func notarize(ctx context.Context, p *project, file string) error {
	stage(ctx, "notarizing %s (usually a few minutes)", filepath.Base(file))
	creds, err := p.notaryCredentials()
	if err != nil {
		return err
	}
	args := append([]string{"notarytool", "submit", file, "--wait", "--output-format", "json"}, creds...)
	out, err := execute(ctx, processCommand{name: "xcrun", args: args})
	result, perr := parseNotaryResult(out)
	if err == nil && perr == nil && result.Status == "Accepted" {
		return nil
	}
	msg := fmt.Sprintf("notarization of %s failed", filepath.Base(file))
	if result.Status != "" {
		msg += ": " + strings.TrimSpace(result.Status+" "+result.Message)
	} else if err != nil {
		msg += ": " + exitMessage(err)
	}
	if result.ID != "" {
		logArgs := append([]string{"notarytool", "log", result.ID}, creds...)
		if log, err := execute(ctx, processCommand{name: "xcrun", args: logArgs}); err == nil {
			msg += "\n" + strings.TrimSpace(string(log))
		}
	}
	return errors.New(msg)
}

// notaryResult is what notarytool submit prints as JSON.
type notaryResult struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// parseNotaryResult reads notarytool's JSON, the last object it prints.
func parseNotaryResult(out []byte) (notaryResult, error) {
	var r notaryResult
	i := strings.LastIndexByte(string(out), '{')
	if i < 0 {
		return r, errors.New("notarytool printed no result")
	}
	return r, json.Unmarshal(out[i:], &r)
}

// exitMessage is a failed command's error with what it wrote to stderr.
func exitMessage(err error) string {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && len(exit.Stderr) > 0 {
		return strings.TrimSpace(string(exit.Stderr))
	}
	return err.Error()
}
