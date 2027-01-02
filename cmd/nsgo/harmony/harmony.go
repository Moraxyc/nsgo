// Package harmony assembles the HAP the harmonyos target builds: an ArkTS
// host whose Web serves the app's web build from the HAP's rawfile
// directory, with module.json and pack.info named for the app.
// docs/architecture/harmonyos.md holds the plan and what is not built.
//
// A committed host (host/) is compiled with a fixed placeholder bundle, and
// Package replaces that placeholder byte for byte with an equally long name
// built from the app's id: the bytecode's length prefixes stay valid, so one
// host serves every app without an OpenHarmony SDK at build time. When the
// build machine has the SDK, CompileHost builds a host for the app's own
// bundle instead, and PackageWithHost assembles from it, keeping the id.
package harmony

import (
	"archive/zip"
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/project"
)

const (
	harmonyRuntimeMinSDK = 20
	harmonyTargetSDK     = 26
)

// Options are the app's nsgo.yaml settings that shape a HAP's metadata and
// staged SDK project.
type Options struct {
	Permissions []string
	// MinSDK raises compatibleSdkVersion and minAPIVersion above the runtime's 20, up to 26.
	MinSDK int
	// Orientation sets EntryAbility's orientation from a cold launch; empty leaves it out.
	Orientation string
	// FileTypes are the documents EntryAbility opens from other apps.
	FileTypes []FileType
	// LaunchScreen configures EntryAbility's start window background color and icon in light and dark appearances.
	LaunchScreen *LaunchScreen
}

func validateOptions(opts Options) error {
	if opts.MinSDK < 0 || (opts.MinSDK > 0 && opts.MinSDK < harmonyRuntimeMinSDK) {
		return fmt.Errorf("harmonyos.min_sdk: %d is below the HarmonyOS runtime floor %d", opts.MinSDK, harmonyRuntimeMinSDK)
	}
	if opts.MinSDK > harmonyTargetSDK {
		return fmt.Errorf("harmonyos.min_sdk: %d exceeds the HarmonyOS target SDK %d", opts.MinSDK, harmonyTargetSDK)
	}
	if opts.Orientation != "" && !slices.Contains(project.HarmonyOrientations, opts.Orientation) {
		return fmt.Errorf("harmonyos.orientation: %q is not one of %s", opts.Orientation, strings.Join(project.HarmonyOrientations, ", "))
	}
	if opts.LaunchScreen != nil {
		if err := opts.LaunchScreen.validate(); err != nil {
			return err
		}
	}
	return nil
}

//go:embed host
var host embed.FS

// templates are the host's sources, which CompileHost builds with the SDK
// when the machine has one.
//
//go:embed templates
var templates embed.FS

//go:embed boot.html
var bootPage []byte

// Boot returns the page that starts an app's module in the host's Web view:
// it loads wasm_exec.js and app.wasm from the same directory, and the ArkTS
// side it talks to is nsgoHarmony.
func Boot() []byte { return bootPage }

// BundleOf returns the bundle a HAP names for its app, as -run needs it to
// start: Package pads it without the SDK and keeps the id with it.
func BundleOf(hap string) (string, error) {
	zr, err := zip.OpenReader(hap)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "module.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		if m := reAppBundle.FindSubmatch(data); len(m) == 2 {
			return string(m[1]), nil
		}
		return "", fmt.Errorf("%s names no bundle", hap)
	}
	return "", fmt.Errorf("%s has no module.json", hap)
}

var (
	reAppBundle      = regexp.MustCompile("\"bundleName\":\"([^\"]*)\"")
	reName           = regexp.MustCompile("\"versionName\":\"[^\"]*\"")
	reCode           = regexp.MustCompile("\"versionCode\":[0-9]+")
	reLabel          = regexp.MustCompile("\"label\":\"[^\"]*\"")
	reMinAPI         = regexp.MustCompile("\"minAPIVersion\":[0-9]+")
	rePackVer        = regexp.MustCompile("\"version\":\\{\"code\":[0-9]+,\"name\":\"[^\"]*\"\\}")
	rePackCompatible = regexp.MustCompile("\"apiVersion\":\\{\"compatible\":[0-9]+")
	reHookPerm       = regexp.MustCompile(`\{"name":"ohos\.permission\.INTERNET"\}`)
)

// hostBundle is the fixed placeholder the committed ArkTS bytecode was
// compiled with (host/build.sh). It is long enough for any app id, and
// Package replaces it byte for byte so the bytecode's length prefixes and
// offsets stay valid.
const hostBundle = "com.nsgo.host.placeholder000000000000000000000000000000000000000"

// BundleName returns an equally long, legal bundle name for id: the id,
// a fixed marker that keeps different ids apart, then zero padding. The
// result is a valid dot-separated name that never ends in a dot.
func BundleName(id string) (string, error) {
	const marker = ".nsgohost"
	if len(id)+len(marker) > len(hostBundle) {
		return "", fmt.Errorf("bundle name %q is too long for the harmonyos host (max %d bytes)", id, len(hostBundle)-len(marker))
	}
	return id + marker + strings.Repeat("0", len(hostBundle)-len(id)-len(marker)), nil
}

// Package writes the HAP for an app into dir from the committed host and
// the web build in site, and returns its path. The committed host's
// bytecode names each module with the placeholder bundle; Package swaps it
// for an equally long name derived from the app's id, so one host serves
// every app without the SDK.
func Package(dir, site, name, bundle, version string, code int, opts Options) (string, error) {
	if err := validateOptions(opts); err != nil {
		return "", err
	}
	padded, err := BundleName(bundle)
	if err != nil {
		return "", err
	}
	return packageFrom(dir, site, name, padded, version, code, host, "host", true, opts)
}

// PackageWithHost writes the HAP for an app into dir from a host built for
// the app's own bundle, as CompileHost builds one with the SDK: its
// bytecode already names the modules with the app's bundle, so only the
// app's version and label change and the installed bundle keeps the id.
func PackageWithHost(dir, site, hostDir, name, bundle, version string, code int, opts Options) (string, error) {
	if err := validateOptions(opts); err != nil {
		return "", err
	}
	return packageFrom(dir, site, name, bundle, version, code, os.DirFS(hostDir), ".", false, opts)
}

// jsonString is s as a JSON string, so an app name or version with JSON
// syntax keeps the module's JSON valid.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func marshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// editEntryAbility has edit change EntryAbility's fields in a compiled module.json.
func editEntryAbility(data []byte, edit func(ability map[string]json.RawMessage) error) ([]byte, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("harmonyos: parse module.json: %w", err)
	}
	modRaw, ok := root["module"]
	if !ok {
		return nil, errors.New("harmonyos: module.json has no module object")
	}
	var mod map[string]json.RawMessage
	if err := json.Unmarshal(modRaw, &mod); err != nil {
		return nil, fmt.Errorf("harmonyos: parse module.json module: %w", err)
	}
	abRaw, ok := mod["abilities"]
	if !ok {
		return nil, errors.New("harmonyos: module.json has no abilities")
	}
	var abilities []map[string]json.RawMessage
	if err := json.Unmarshal(abRaw, &abilities); err != nil {
		return nil, fmt.Errorf("harmonyos: parse module.json abilities: %w", err)
	}
	found := false
	for _, a := range abilities {
		var name string
		if rawName, ok := a["name"]; ok && json.Unmarshal(rawName, &name) == nil && name == "EntryAbility" {
			if err := edit(a); err != nil {
				return nil, err
			}
			found = true
		}
	}
	if !found {
		return nil, errors.New("harmonyos: module.json has no EntryAbility")
	}
	var err error
	if mod["abilities"], err = marshalJSONNoEscape(abilities); err != nil {
		return nil, err
	}
	if root["module"], err = marshalJSONNoEscape(mod); err != nil {
		return nil, err
	}
	return marshalJSONNoEscape(root)
}

// moduleNameOf reads module.name from a compiled module.json, defaulting to "entry".
func moduleNameOf(data []byte) string {
	var parsed struct {
		Module struct {
			Name string `json:"name"`
		} `json:"module"`
	}
	if json.Unmarshal(data, &parsed) == nil && parsed.Module.Name != "" {
		return parsed.Module.Name
	}
	return "entry"
}

// packageFrom writes the HAP from a host tree and the web build in site.
// When swap is set, the placeholder bundle is replaced by bundle in every
// host file, the bytecode included; otherwise the host already carries the
// app's bundle and only the app's values are patched.
func packageFrom(dir, site, name, bundle, version string, code int, hfs fs.FS, root string, swap bool, opts Options) (string, error) {
	hostNames, err := walk(hfs, root)
	if err != nil {
		return "", err
	}
	declared, err := typeDeclarations(opts.FileTypes, bundle)
	if err != nil {
		return "", err
	}
	siteNames, err := walk(os.DirFS(site), ".")
	if err != nil {
		return "", err
	}

	var (
		launchResIndex     []byte
		launchBgID         uint32
		launchIconID       uint32
		launchMediaEntries map[string][]byte
	)
	if opts.LaunchScreen != nil && !opts.LaunchScreen.isEmpty() {
		rawIndex, err := fs.ReadFile(hfs, path.Join(root, "resources.index"))
		if err != nil {
			return "", fmt.Errorf("harmonyos: read resources.index: %w", err)
		}
		idx, err := parseResIndex(rawIndex)
		if err != nil {
			return "", err
		}
		modData, _ := fs.ReadFile(hfs, path.Join(root, "module.json"))
		launchBgID, launchIconID = idx.applyLaunchScreen(*opts.LaunchScreen, moduleNameOf(modData))
		launchResIndex, err = idx.marshal()
		if err != nil {
			return "", err
		}
		if len(opts.LaunchScreen.Light.Image) > 0 {
			// Replace any pre-existing launch media entries cleanly without duplicates.
			hostNames = slices.DeleteFunc(hostNames, func(n string) bool {
				return n == launchBaseImageFile || n == launchDarkImageFile
			})
			launchMediaEntries = map[string][]byte{
				launchBaseImageFile: opts.LaunchScreen.Light.Image,
			}
			hostNames = append(hostNames, launchBaseImageFile)
			if len(opts.LaunchScreen.Dark.Image) > 0 {
				launchMediaEntries[launchDarkImageFile] = opts.LaunchScreen.Dark.Image
				hostNames = append(hostNames, launchDarkImageFile)
			}
		}
	}
	sortByEntry(hostNames)

	out := filepath.Join(dir, name+".hap")
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)
	add := func(name string, data []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	for _, n := range hostNames {
		if n == "build.sh" {
			continue
		}
		if media, ok := launchMediaEntries[n]; ok {
			if err := add(n, media); err != nil {
				return "", err
			}
			continue
		}
		var data []byte
		if n == "resources.index" && launchResIndex != nil {
			data = launchResIndex
		} else {
			data, err = fs.ReadFile(hfs, path.Join(root, n))
			if err != nil {
				return "", err
			}
			if swap {
				// The placeholder appears in the compiled bytecode too, so swap
				// it as bytes: both names are the same length, which keeps the
				// bytecode's string lengths and offsets valid.
				data = bytes.ReplaceAll(data, []byte(hostBundle), []byte(bundle))
			}
		}
		switch n {
		case "module.json":
			s := string(data)
			s = reName.ReplaceAllLiteralString(s, "\"versionName\":"+jsonString(version))
			s = reCode.ReplaceAllLiteralString(s, "\"versionCode\":"+strconv.Itoa(code))
			s = reLabel.ReplaceAllLiteralString(s, "\"label\":"+jsonString(name))
			if opts.MinSDK > 0 {
				if !reMinAPI.MatchString(s) {
					return "", errors.New("harmonyos: module.json has no minAPIVersion")
				}
				s = reMinAPI.ReplaceAllLiteralString(s, "\"minAPIVersion\":"+strconv.Itoa(opts.MinSDK))
			}
			if len(opts.Permissions) > 0 {
				s = addPermissions(s, opts.Permissions)
			}
			data = []byte(s)
			if opts.Orientation != "" {
				data, err = editEntryAbility(data, func(ability map[string]json.RawMessage) error {
					ability["orientation"] = json.RawMessage(jsonString(opts.Orientation))
					return nil
				})
				if err != nil {
					return "", err
				}
			}
			if len(opts.FileTypes) > 0 {
				data, err = editEntryAbility(data, func(ability map[string]json.RawMessage) error {
					return addFileSkill(ability, skillTypes(opts.FileTypes, bundle))
				})
				if err != nil {
					return "", err
				}
			}
			if launchBgID != 0 || launchIconID != 0 {
				data, err = editEntryAbility(data, func(ability map[string]json.RawMessage) error {
					if launchBgID != 0 {
						ability["startWindowBackground"] = json.RawMessage(jsonString("$color:" + launchBackgroundName))
						ability["startWindowBackgroundId"] = json.RawMessage(strconv.FormatUint(uint64(launchBgID), 10))
					}
					if launchIconID != 0 {
						ability["startWindowIcon"] = json.RawMessage(jsonString("$media:" + launchIconName))
						ability["startWindowIconId"] = json.RawMessage(strconv.FormatUint(uint64(launchIconID), 10))
					}
					return nil
				})
				if err != nil {
					return "", err
				}
			}
		case "pack.info":
			s := string(data)
			s = rePackVer.ReplaceAllLiteralString(s,
				"\"version\":{\"code\":"+strconv.Itoa(code)+",\"name\":"+jsonString(version)+"}")
			if opts.MinSDK > 0 {
				if !rePackCompatible.MatchString(s) {
					return "", errors.New("harmonyos: pack.info has no apiVersion.compatible")
				}
				s = rePackCompatible.ReplaceAllLiteralString(s,
					"\"apiVersion\":{\"compatible\":"+strconv.Itoa(opts.MinSDK))
			}
			data = []byte(s)
		}
		if err := add(n, data); err != nil {
			return "", err
		}
	}
	if declared != nil {
		if err := add("resources/rawfile/arkdata/utd/utd.json5", declared); err != nil {
			return "", err
		}
	}
	for _, n := range siteNames {
		data, err := os.ReadFile(filepath.Join(site, filepath.FromSlash(n)))
		if err != nil {
			return "", err
		}
		if err := add("resources/rawfile/web/"+n, data); err != nil {
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return out, nil
}

// addPermissions adds the app's permissions to a module.json beside the
// runtime's INTERNET, which every app keeps. A permission the system asks
// the user for needs a reason and a used scene, or the prompt does not show
// and the request answers denied at once.
func addPermissions(module string, perms []string) string {
	entries := make([]string, 0, len(perms)+1)
	entries = append(entries, `{"name":"ohos.permission.INTERNET"}`)
	for _, p := range perms {
		entries = append(entries, `{"name":`+strconv.Quote(p)+
			`,"reason":"$string:app_name","usedScene":{"abilities":["EntryAbility"],"when":"inuse"}}`)
	}
	// Literal: the reason names a string resource as $string:app_name, and
	// a $ in ReplaceAllString's replacement would be a capture group.
	return reHookPerm.ReplaceAllLiteralString(module, strings.Join(entries, ","))
}

// walk lists the files under root, with paths relative to it.
func walk(fsys fs.FS, root string) ([]string, error) {
	var out []string
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out = append(out, strings.TrimPrefix(strings.TrimPrefix(p, root), "/"))
		return nil
	})
	slices.Sort(out)
	return out, err
}

// sortByEntry puts module.json and resources.index first and pack.info
// last, as hvigor's packages have them.
func sortByEntry(names []string) {
	order := func(n string) int {
		switch n {
		case "module.json":
			return 0
		case "resources.index":
			return 1
		case "pack.info":
			return 3
		}
		return 2
	}
	slices.SortStableFunc(names, func(a, b string) int {
		if c := cmp.Compare(order(a), order(b)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
}
