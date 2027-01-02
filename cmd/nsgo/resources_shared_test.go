package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// sharedResourcesProject is a project in app whose nsgo.yaml lists its own resources and ../shared/resources, beside files.
func sharedResourcesProject(t *testing.T, yaml string, files map[string]string) *project {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"app/nsgo.yaml":                     "name: Shared\nresources: [resources, ../shared/resources]\n" + yaml,
		"app/resources/logo.txt":            "own",
		"shared/resources/sounds/chime.wav": "chime",
	})
	writeFiles(t, dir, files)
	p, err := load(filepath.Join(dir, "app"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSharedResourcesShip(t *testing.T) {
	p := sharedResourcesProject(t, "", map[string]string{"shared/resources/.env": "unshipped fixture"})
	want := []string{"logo.txt", "sounds/chime.wav"}
	if got := desktopResourcesList(p); !slices.Equal(got, want) {
		t.Errorf("desktop resources = %q, want %q", got, want)
	}
	for name, pack := range map[string]func(*project, string) error{
		"desktop":   copyResources,
		"mobile":    copyMobileResources,
		"quicklook": func(p *project, dir string) error { return copyQuickLookResources(p, nil, dir) },
	} {
		out := t.TempDir()
		if err := pack(p, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for rel, want := range map[string]string{"logo.txt": "own", "sounds/chime.wav": "chime"} {
			if got, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel))); err != nil || string(got) != want {
				t.Errorf("%s package's %s = %q, %v; want %q", name, rel, got, err, want)
			}
		}
		if _, err := os.Stat(filepath.Join(out, ".env")); !os.IsNotExist(err) {
			t.Errorf("%s package has the shared dotfile: %v", name, err)
		}
	}
	hashed, err := copyHashedResources(p, t.TempDir())
	if err != nil || len(hashed) != 2 || hashed["sounds/chime.wav"] == "" {
		t.Errorf("web resources = %v, %v", hashed, err)
	}
	if err := p.checkResources(); err != nil {
		t.Errorf("checkResources = %v", err)
	}

	p.Mobile.ExcludeResources = []string{"sounds/"}
	var mobile []string
	if err := walkMobileResources(p, func(rel string, _ []byte) error { mobile = append(mobile, rel); return nil }); err != nil || !slices.Equal(mobile, []string{"logo.txt"}) {
		t.Errorf("mobile resources without sounds/ = %q, %v", mobile, err)
	}
}

// A listed directory replaces the project's own unless the list names that too, and a pack inside a shared directory stays out of phones' base packages.
func TestSharedResourcesAloneWithAssetPack(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"app/nsgo.yaml":              "name: Shared\nresources: [../shared]\nmobile:\n  asset_packs:\n  - {name: levels, dir: ../shared/levels, delivery: install-time}\n",
		"app/resources/unlisted.txt": "own",
		"shared/levels/one.txt":      "level",
		"shared/chime.wav":           "chime",
	})
	p, err := load(filepath.Join(dir, "app"))
	if err != nil {
		t.Fatal(err)
	}
	var mobile []string
	if err := walkMobileResources(p, func(rel string, _ []byte) error { mobile = append(mobile, rel); return nil }); err != nil || !slices.Equal(mobile, []string{"chime.wav"}) {
		t.Errorf("mobile resources = %q, %v", mobile, err)
	}
	if got, want := desktopResourcesList(p), []string{"chime.wav", "levels/one.txt"}; !slices.Equal(got, want) {
		t.Errorf("desktop resources = %q, want %q", got, want)
	}
}

func TestSharedResourcesRefuseUnsafeFiles(t *testing.T) {
	for _, tc := range []struct {
		name, file, link string
		want             []string
	}{
		{"same path", "shared/resources/logo.txt", "", []string{`"resources/logo.txt"`, `"../shared/resources/logo.txt"`, "same path"}},
		{"same path in another case", "shared/resources/Logo.txt", "", []string{`"resources/logo.txt"`, `"../shared/resources/Logo.txt"`, "same path"}},
		{"credential", "shared/resources/credentials.json", "", []string{`"../shared/resources/credentials.json"`, "credential-like filename"}},
		{"symbolic link", "shared/resources/linked.txt", "outside.txt", []string{`"../shared/resources/linked.txt" is a symbolic link`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sharedResourcesProject(t, "", nil)
			root := filepath.Dir(p.Dir)
			if tc.link != "" {
				writeFiles(t, root, map[string]string{tc.link: "outside fixture"})
				makeResourceSymlink(t, filepath.Join(root, tc.link), filepath.Join(root, filepath.FromSlash(tc.file)))
			} else {
				writeFiles(t, root, map[string]string{tc.file: "fixture"})
			}
			for name, err := range map[string]error{
				"desktop": copyResources(p, t.TempDir()),
				"mobile":  copyMobileResources(p, t.TempDir()),
				"check":   check(t.Context(), p, "", 1),
				"test":    runTests(t.Context(), p, testOptions{}),
			} {
				// check and test read no files, so they leave credentials to packaging.
				if tc.name == "credential" && (name == "check" || name == "test") {
					continue
				}
				for _, want := range tc.want {
					if err == nil || !strings.Contains(err.Error(), want) {
						t.Errorf("%s = %v, want %s", name, err, want)
					}
				}
				if err != nil && strings.Contains(err.Error(), "allow_resources") {
					t.Errorf("%s suggests an exception that nsgo.yaml refuses: %v", name, err)
				}
			}
		})
	}
}

func TestDevWatchesSharedResources(t *testing.T) {
	for name, inputs := range map[string]func(*project) string{
		"macos":         macBundleInputs,
		"windows":       windowsWatchInputs,
		"linux":         linuxWatchInputs,
		"web":           webDevWatch,
		"ios_simulator": iosSimulatorInputs,
		"android":       androidHostInputs,
	} {
		p := sharedResourcesProject(t, "", nil)
		last := inputs(p)
		for _, contents := range []string{"another chime", "a third and longer chime"} {
			writeFiles(t, filepath.Dir(p.Dir), map[string]string{"shared/resources/sounds/chime.wav": contents})
			now := inputs(p)
			if now == last {
				t.Errorf("%s dev misses an edit of a shared resource", name)
			}
			last = now
		}
	}
}

func TestSharedResourcesReachDerivedProjects(t *testing.T) {
	p := sharedResourcesProject(t, "", map[string]string{"shared/resources/fonts/Brand.woff2": "wOF2"})
	if !webHasShippedWOFF(p) {
		t.Error("the web build misses a shared WOFF font")
	}
	preview, err := (&previewSession{source: p.Dir, projectDir: p.Dir, host: t.TempDir()}).project()
	if err != nil || !slices.Equal(preview.resourceRoots(), p.resourceRoots()) {
		t.Errorf("preview resources = %v, %v; want %v", preview, err, p.resourceRoots())
	}
	// An App Clip ships the resources of its own package.
	p.AppClip = &projectcfg.AppClip{Main: "clip"}
	if got, want := p.clipProject().resourceRoots(), []string{filepath.Join(p.Dir, "clip", resourcesDir)}; !slices.Equal(got, want) {
		t.Errorf("clip resources = %q, want %q", got, want)
	}
}

func TestTestsGetSharedResources(t *testing.T) {
	p := sharedResourcesProject(t, "", map[string]string{
		"app/go.mod": "module shared.test/app\n\ngo 1.26\n",
		"app/app_test.go": `package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResources(t *testing.T) {
	roots := strings.Split(os.Getenv("NSGO_TEST_RESOURCES"), "\n")
	if len(roots) != 2 {
		t.Fatalf("roots = %q", roots)
	}
	if data, err := os.ReadFile(filepath.Join(roots[1], "sounds", "chime.wav")); err != nil || string(data) != "chime" {
		t.Fatalf("shared file = %q, %v", data, err)
	}
}
`,
	})
	if err := runTests(t.Context(), p, testOptions{env: []string{"GOWORK=off", "GOFLAGS=" + goFlagsWith()}}); err != nil {
		t.Fatal(err)
	}
}
