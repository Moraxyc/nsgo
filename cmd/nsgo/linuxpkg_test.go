package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestArchMtreeMatchesArchive compares the manifest with the actual tar metadata and bytes, including metadata files, directories, Unicode, whitespace, backslashes and symbolic links.
func TestArchMtreeMatchesArchive(t *testing.T) {
	p := &project{Name: "App", ID: "dev.nsgo.test.mtree", Version: "1.0.0", URLSchemes: []string{"nsgo1410"}}
	files := []linuxPackageEntry{
		{name: "opt", mode: 0o755, dir: true},
		{name: "opt/app", mode: 0o755, dir: true},
		{name: "opt/app/space #é\\name\tline\n.txt", data: []byte("a packaged asset\n"), mode: 0o640},
		{name: "opt/app/alias", link: "space #é\\name\tline\n.txt", mode: 0o777},
	}
	data, err := archPackage(p, files, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	headers := map[string]*tar.Header{}
	contents := map[string][]byte{}
	for {
		h, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(h.Name, "/")
		headers[name] = h
		contents[name], err = io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := gzip.NewReader(bytes.NewReader(contents[".MTREE"]))
	if err != nil {
		t.Fatal("package has no readable gzip .MTREE:", err)
	}
	mtree, err := io.ReadAll(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Close()
	if !bytes.HasPrefix(mtree, []byte("#mtree\n")) {
		t.Fatal("missing mtree format marker")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(mtree), "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := strings.TrimPrefix(decodeMtreeToken(t, fields[0]), "./")
		if name == ".MTREE" || seen[name] {
			t.Fatalf("unexpected manifest entry %q", name)
		}
		seen[name] = true
		h, ok := headers[name]
		if !ok {
			t.Fatalf("manifest entry %q is absent from tar", name)
		}
		attrs := map[string]string{}
		for _, field := range fields[1:] {
			k, v, ok := strings.Cut(field, "=")
			if !ok {
				t.Fatalf("invalid attribute %q", field)
			}
			attrs[k] = v
		}
		kind := "file"
		if h.Typeflag == tar.TypeDir {
			kind = "dir"
		} else if h.Typeflag == tar.TypeSymlink {
			kind = "link"
		}
		for key, want := range map[string]string{"type": kind, "uid": strconv.Itoa(h.Uid), "gid": strconv.Itoa(h.Gid), "mode": fmt.Sprintf("%o", h.Mode), "time": fmt.Sprintf("%d.0", h.ModTime.Unix())} {
			if got := attrs[key]; got != want {
				t.Errorf("%q %s=%q, tar has %q", name, key, got, want)
			}
		}
		if kind == "file" {
			if attrs["size"] != strconv.Itoa(len(contents[name])) || attrs["sha256digest"] != fmt.Sprintf("%x", sha256.Sum256(contents[name])) {
				t.Errorf("%q manifest does not describe its tar payload", name)
			}
		}
		if kind == "link" && decodeMtreeToken(t, attrs["link"]) != h.Linkname {
			t.Errorf("%q link target differs from tar", name)
		}
	}
	for name := range headers {
		if name != ".MTREE" && !seen[name] {
			t.Errorf("%q is absent from manifest", name)
		}
	}
	for _, name := range []string{".PKGINFO", ".INSTALL"} {
		if !seen[name] {
			t.Errorf("manifest lacks %s", name)
		}
	}
}

func decodeMtreeToken(t *testing.T, s string) string {
	t.Helper()
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			continue
		}
		if i+3 >= len(s) {
			t.Fatalf("short octal escape in %q", s)
		}
		b, err := strconv.ParseUint(s[i+1:i+4], 8, 8)
		if err != nil {
			t.Fatal(err)
		}
		out.WriteByte(byte(b))
		i += 3
	}
	return out.String()
}

// Debian's filesystem tar reader rejects PAX headers, including ones Go's default format adds for Unicode names or long paths.
func TestDebPackageAcceptsUnicodeAndLongPaths(t *testing.T) {
	name := "opt/app/" + strings.Repeat("directory/", 30) + "space é.txt"
	target := strings.Repeat("../", 40) + "é.txt"
	files := []linuxPackageEntry{
		{name: name, data: []byte("asset"), mode: 0o644},
		{name: "opt/app/alias", link: target, mode: 0o777},
	}
	p := &project{Name: "App", ID: "dev.nsgo.test.deb", Version: "1.0.0"}
	data, err := debPackage(p, files, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	members := arMembers(t, data)
	gz, err := gzip.NewReader(bytes.NewReader(members["data.tar.gz"]))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	for _, file := range files {
		h, err := archive.Next()
		if err != nil {
			t.Fatal(err)
		}
		if h.Format == tar.FormatPAX {
			t.Errorf("%q uses PAX, which dpkg rejects", h.Name)
		}
		if strings.TrimPrefix(h.Name, "./") != file.name || h.Linkname != file.link {
			t.Errorf("header changed filename or link: %+v", h)
		}
		payload, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(payload, file.data) {
			t.Errorf("%q changed payload", file.name)
		}
	}
}
func TestLinuxRequirementsRecommendWebKitOnlyWithWebViews(t *testing.T) {
	for _, tc := range []struct {
		name     string
		features *coreFeatureUsage
		want     bool
	}{
		{"unscanned", nil, true},
		{"web views", &coreFeatureUsage{webView: true}, true},
		{"no web views", &coreFeatureUsage{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &project{Name: "App", ID: "dev.nsgo.test.webkit", Version: "1.0.0"}
			p.coreFeatures = tc.features
			p.Linux.Recommends.Deb = []string{"app-recommends-deb"}
			p.Linux.Recommends.Arch = []string{"app-recommends-arch: test"}
			_, rec := p.linuxRequirements("amd64")
			if got := slices.Contains(rec.Deb, "libwebkitgtk-6.0-4"); got != tc.want {
				t.Errorf("Deb recommends WebKitGTK = %t, want %t: %v", got, tc.want, rec.Deb)
			}
			if got := slices.Contains(rec.Arch, "webkitgtk-6.0: web views"); got != tc.want {
				t.Errorf("Arch recommends WebKitGTK = %t, want %t: %v", got, tc.want, rec.Arch)
			}
			if !slices.Contains(rec.Deb, "app-recommends-deb") || !slices.Contains(rec.Arch, "app-recommends-arch: test") {
				t.Errorf("app recommends lost: %+v", rec)
			}
		})
	}
}

func TestBuildLinuxPackagesWritesSelectedFormats(t *testing.T) {
	for _, tc := range []struct {
		name              string
		deb, arch         bool
		wantDeb, wantArch bool
	}{
		{"both", true, true, true, true},
		{"deb only", true, false, true, false},
		{"arch only", false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stage := t.TempDir()
			writeFiles(t, stage, map[string]string{"App": "fixture"})
			p := &project{Dir: stage, Name: "App", ID: "dev.nsgo.test.packages", Version: "1.0.0"}
			deb, pkg, err := buildLinuxPackages(t.Context(), p, stage, "amd64", tc.deb, tc.arch)
			if err != nil {
				t.Fatal(err)
			}
			if got := deb != ""; got != tc.wantDeb {
				t.Errorf("deb path = %q, want written=%t", deb, tc.wantDeb)
			}
			if got := pkg != ""; got != tc.wantArch {
				t.Errorf("arch path = %q, want written=%t", pkg, tc.wantArch)
			}
			for _, f := range []struct {
				path string
				want bool
			}{{deb, tc.wantDeb}, {pkg, tc.wantArch}} {
				if f.path == "" {
					continue
				}
				if _, err := os.Stat(filepath.Join(stage, filepath.Base(f.path))); err != nil {
					t.Errorf("selected package %s missing: %v", f.path, err)
				}
			}
			for _, name := range []string{debName(p, "amd64"), archPackageName(p, "amd64")} {
				_, err := os.Stat(filepath.Join(stage, name))
				want := (strings.HasSuffix(name, ".deb") && tc.wantDeb) || (strings.HasSuffix(name, ".pkg.tar.gz") && tc.wantArch)
				if (err == nil) != want {
					t.Errorf("%s exists = %t, want %t", name, err == nil, want)
				}
			}
		})
	}
}

func TestLinuxPackagesSelection(t *testing.T) {
	p := &project{}
	for _, format := range []string{linuxPackageDeb, linuxPackageArch, linuxPackageAppImage} {
		if !p.writesLinuxPackage(format) {
			t.Errorf("an omitted linux.packages writes %s, want all formats", format)
		}
	}
	p.Linux.Packages = []string{linuxPackageAppImage}
	if !p.writesLinuxPackage(linuxPackageAppImage) || p.writesLinuxPackage(linuxPackageDeb) || p.writesLinuxPackage(linuxPackageArch) {
		t.Errorf("linux.packages [appimage] selection = %v", p.Linux.Packages)
	}
}

func TestDebInstallsAnAppArmorProfileForWebViews(t *testing.T) {
	for _, tc := range []struct {
		name     string
		features *coreFeatureUsage
		schemes  []string
		want     map[string]string
	}{
		{"web views", &coreFeatureUsage{webView: true}, nil, map[string]string{"postinst": "apparmor_parser --replace", "prerm": "apparmor_parser --remove"}},
		{"web views and URL schemes", &coreFeatureUsage{webView: true}, []string{"app"}, map[string]string{"postinst": "apparmor_parser --replace", "prerm": "apparmor_parser --remove", "postrm": "update-desktop-database"}},
		{"no web views", &coreFeatureUsage{}, []string{"app"}, map[string]string{"postinst": "update-desktop-database", "postrm": "update-desktop-database"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &project{Name: "My {App}", ID: "dev.nsgo.test.apparmor", Version: "1.0.0", URLSchemes: tc.schemes}
			p.coreFeatures = tc.features
			deb, err := debPackage(p, nil, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			scripts := map[string]string{}
			for name, data := range debMember(t, deb, "control.tar.gz") {
				if name != "control" && name != "md5sums" {
					scripts[name] = data
				}
			}
			for name, want := range tc.want {
				if !strings.HasPrefix(scripts[name], "#!/bin/sh\nset -e\n") || !strings.Contains(scripts[name], want) {
					t.Errorf("%s is %q, want a script with %q", name, scripts[name], want)
				}
				delete(scripts, name)
			}
			if len(scripts) > 0 {
				t.Errorf("unexpected scripts %q", scripts)
			}
			profile, installed := debMember(t, deb, "data.tar.gz")["etc/apparmor.d/dev.nsgo.test.apparmor"]
			if installed != tc.features.webView {
				t.Fatalf("profile installed = %t, want %t", installed, tc.features.webView)
			}
			if path := `"/opt/` + p.packageSlug() + `/My \{App\}"`; installed && (!strings.Contains(profile, "profile dev.nsgo.test.apparmor "+path+" flags=(unconfined) {\n  userns,\n") || strings.Count(profile, ",\n") != 2) {
				t.Errorf("profile grants more than userns, or not to %s:\n%s", path, profile)
			}
		})
	}
}

// debMember returns the files of a Debian package's tar member by path.
func debMember(t *testing.T, deb []byte, member string) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(arMembers(t, deb)[member]))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	files := map[string]string{}
	for archive := tar.NewReader(gz); ; {
		h, err := archive.Next()
		if err == io.EOF {
			return files
		} else if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		files[strings.TrimPrefix(h.Name, "./")] = string(data)
	}
}
