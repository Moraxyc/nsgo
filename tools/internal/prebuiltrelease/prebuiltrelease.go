// Package prebuiltrelease publishes the native files NSGo cannot build with Go as assets of GitHub prereleases, and writes the manifests (internal/prebuilt) that pin them.
//
// NSGo versions download the assets by URL for as long as they are used, so a release's files never change. Publish therefore never uploads to a release that exists: it uses one that holds the same bytes, and otherwise makes the next, whose version is the build's with -2, -3 and so on.
package prebuiltrelease

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repo is the repository whose releases hold the files.
const Repo = "nsgo-dev/nsgo"

// maxBuilds bounds the releases of one version that are looked through.
const maxBuilds = 50

// File is a file of a release.
type File struct {
	// Key names the file in the manifest. A file without one, such as a license, is published and not pinned.
	Key string
	// Asset returns the file's name in the release of a version, which a pinned file's name holds, as files of all versions share a folder.
	Asset func(version string) string
	Path  string
}

// Release is a set of files to publish together.
type Release struct {
	// Name is what the tag says between prebuilt- and the version.
	Name string
	// Title names the files in the release's title.
	Title string
	// Version is what the files are built from, in 12 hex digits.
	Version string
	// Target is the commit to tag, main's tip if empty.
	Target string
	// Notes says what the files are, in Markdown.
	Notes string
	// Comment is the manifest's first line.
	Comment string
	Files   []File
}

// GitHub is the releases of Repo, through gh or a test's fake.
type GitHub interface {
	// Assets returns the SHA-256 of each asset of the published release tag, and whether there is one.
	Assets(tag string) (map[string]string, bool, error)
	// Create publishes files, by their base names, as the prerelease tag.
	Create(tag, title, notes, target string, files []string) error
}

// Publish makes sure a release holds the files and returns the manifest that pins them there.
func (r Release) Publish(gh GitHub) (manifest string, err error) {
	return r.find(gh, true)
}

// Published returns the manifest of the release that holds the files, or an error when none does.
func (r Release) Published(gh GitHub) (manifest string, err error) {
	return r.find(gh, false)
}

// sum is a file's size and SHA-256.
type sum struct {
	size   int64
	sha256 string
}

func (r Release) find(gh GitHub, create bool) (string, error) {
	sums := make([]sum, len(r.Files))
	for i, f := range r.Files {
		var err error
		if sums[i], err = sumFile(f.Path); err != nil {
			return "", err
		}
	}
	for build := 1; build <= maxBuilds; build++ {
		version := r.Version
		if build > 1 {
			version = fmt.Sprintf("%s-%d", r.Version, build)
		}
		tag := r.tag(version)
		assets, exists, err := gh.Assets(tag)
		if err != nil {
			return "", err
		}
		if !exists {
			if !create {
				return "", fmt.Errorf("no release of %s holds these files", r.tag(r.Version))
			}
			if err := r.create(gh, tag, version); err != nil {
				return "", err
			}
			if assets, exists, err = gh.Assets(tag); err != nil {
				return "", err
			}
			if !exists || !r.holds(assets, version, sums) {
				return "", fmt.Errorf("the release %s does not hold the files uploaded to it", tag)
			}
		}
		if r.holds(assets, version, sums) {
			return r.manifest(version, sums), nil
		}
	}
	return "", fmt.Errorf("%d releases of %s hold other files", maxBuilds, r.tag(r.Version))
}

func (r Release) tag(version string) string { return "prebuilt-" + r.Name + "-" + version }

// holds reports whether a release's assets are version's files and nothing else.
func (r Release) holds(assets map[string]string, version string, sums []sum) bool {
	if len(assets) != len(r.Files) {
		return false
	}
	for i, f := range r.Files {
		if assets[f.Asset(version)] != sums[i].sha256 {
			return false
		}
	}
	return true
}

// create publishes the files under their assets' names, which gh takes from the files'.
func (r Release) create(gh GitHub, tag, version string) error {
	dir, err := os.MkdirTemp("", "nsgo-prebuilt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var files []string
	for _, f := range r.Files {
		path := filepath.Join(dir, f.Asset(version))
		if err := copyFile(f.Path, path); err != nil {
			return err
		}
		files = append(files, path)
	}
	title := fmt.Sprintf("Prebuilt %s %s (not an NSGo release)", r.Title, version)
	notes := fmt.Sprintf(`Immutable prebuilt files for the `+"`nsgo`"+` tool, **not a release of NSGo**. Get NSGo from the [latest release](https://github.com/%s/releases/latest).

%s

NSGo versions pin these files by URL and SHA-256: never replace, rename or delete them. A new build gets a new `+"`prebuilt-%s-*`"+` release.
`, Repo, r.Notes, r.Name)
	return gh.Create(tag, title, notes, r.Target, files)
}

func (r Release) manifest(version string, sums []sum) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\nversion %s\nurl https://github.com/%s/releases/download/%s\n", r.Comment, version, Repo, r.tag(version))
	for i, f := range r.Files {
		if f.Key != "" {
			fmt.Fprintf(&b, "file %s %s %d %s\n", f.Key, f.Asset(version), sums[i].size, sums[i].sha256)
		}
	}
	return b.String()
}

func sumFile(path string) (sum, error) {
	f, err := os.Open(path)
	if err != nil {
		return sum{}, err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	return sum{size, hex.EncodeToString(h.Sum(nil))}, err
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

// CLI is GitHub through the gh command, logged in with the right to write releases.
type CLI struct{}

func (CLI) Assets(tag string) (map[string]string, bool, error) {
	out, err := Run("api", "repos/"+Repo+"/releases/tags/"+tag)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return nil, false, nil
		}
		return nil, false, err
	}
	assets, err := parseAssets(out)
	return assets, err == nil, err
}

func parseAssets(release []byte) (map[string]string, error) {
	var r struct {
		Assets []struct{ Name, Digest string }
	}
	if err := json.Unmarshal(release, &r); err != nil {
		return nil, fmt.Errorf("reading a release: %w", err)
	}
	assets := map[string]string{}
	for _, a := range r.Assets {
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok {
			return nil, fmt.Errorf("GitHub gives no SHA-256 for the asset %s", a.Name)
		}
		assets[a.Name] = digest
	}
	return assets, nil
}

func (CLI) Create(tag, title, notes, target string, files []string) error {
	_, err := Run(createArgs(tag, title, notes, target, files)...)
	return err
}

// createArgs are gh's arguments for a prerelease that the repository's latest release stays ahead of. gh uploads to a draft and publishes it once it holds every file.
func createArgs(tag, title, notes, target string, files []string) []string {
	args := []string{"release", "create", tag, "-R", Repo, "--prerelease", "--latest=false", "--title", title, "--notes", notes}
	if target != "" {
		args = append(args, "--target", target)
	}
	return append(args, files...)
}

// Run runs gh and returns what it prints.
func Run(args ...string) ([]byte, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, errors.New("the gh command is not installed (https://cli.github.com)")
	}
	cmd := exec.Command("gh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh %s: %v: %s", strings.Join(args[:min(len(args), 3)], " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
