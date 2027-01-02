package project

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"mime"
	"net"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/updater/updatekey"
	"go.yaml.in/yaml/v3"
	"golang.org/x/net/http/httpguts"
)

const (
	macOSRuntimeMinimum = "13.0"
	iosRuntimeMinimum   = "15.0"
	assetsDir           = "assets"
	maxWidgets          = 10
)

var (
	assetPackName     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	packageSlugFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)
	extensionPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	utiPattern        = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	mimePattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$&^_.+-]*/[a-z0-9][a-z0-9!#$&^_.+-]*$`)
	schemePattern     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)
	domainPattern     = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$`)
	widgetKindPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	// widgetParameterPattern matches package widget's, which names an options file after the parameter.
	widgetParameterPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)
	appGroupPattern        = regexp.MustCompile(`^group\.[A-Za-z0-9][A-Za-z0-9.-]*$`)
	webLocalePattern       = regexp.MustCompile(`^[A-Za-z]{2,3}(?:_[A-Za-z]{4})?(?:_(?:[A-Za-z]{2}|[0-9]{3}))?$`)
	keychainGroupPart      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(\.[A-Za-z0-9][A-Za-z0-9_-]*)*$`)
	appleTeamPrefix        = regexp.MustCompile(`^[A-Z0-9]{10}\.`)

	webImageExts = []string{".png", ".jpg", ".jpeg", ".webp", ".gif"}

	widgetFamilies = []string{"small", "medium", "large", "extra_large", "circular", "rectangular", "inline"}

	systemSchemes = map[string]bool{
		"http": true, "https": true, "file": true, "ftp": true, "mailto": true, "tel": true, "sms": true, "facetime": true,
		"data": true, "about": true, "blob": true, "javascript": true, "asset": true, "x-apple-helpviewer": true,
	}

	iosDevices = []string{"iphone", "ipad"}

	iosOrientations = []string{"portrait", "portrait_upside_down", "landscape_left", "landscape_right"}

	linuxMainCategories = []string{"AudioVideo", "Audio", "Video", "Development", "Education", "Game", "Graphics", "Network", "Office", "Science", "Settings", "System", "Utility"}

	linuxAdditionalCategories = []string{
		"Building", "Debugger", "IDE", "GUIDesigner", "Profiling", "RevisionControl", "Translation",
		"Calendar", "ContactManagement", "Database", "Dictionary", "Chart", "Email", "Finance", "FlowChart", "PDA", "ProjectManagement", "Presentation", "Spreadsheet", "WordProcessor",
		"2DGraphics", "VectorGraphics", "RasterGraphics", "3DGraphics", "Scanning", "OCR", "Photography", "Publishing", "Viewer",
		"TextTools", "DesktopSettings", "HardwareSettings", "Printing", "PackageManager",
		"Dialup", "InstantMessaging", "Chat", "IRCClient", "Feed", "FileTransfer", "HamRadio", "News", "P2P", "RemoteAccess", "Telephony", "TelephonyTools", "VideoConference", "WebBrowser", "WebDevelopment",
		"Midi", "Mixer", "Sequencer", "Tuner", "TV", "AudioVideoEditing", "Player", "Recorder", "DiscBurning",
		"ActionGame", "AdventureGame", "ArcadeGame", "BoardGame", "BlocksGame", "CardGame", "KidsGame", "LogicGame", "RolePlaying", "Shooter", "Simulation", "SportsGame", "StrategyGame",
		"Art", "Construction", "Music", "Languages", "ArtificialIntelligence", "Astronomy", "Biology", "Chemistry", "ComputerScience", "DataVisualization", "Economy", "Electricity", "Geography", "Geology", "Geoscience", "History", "Humanities", "ImageProcessing", "Literature", "Maps", "Math", "NumericalAnalysis", "MedicalSoftware", "Physics", "Robotics", "Spirituality", "Sports", "ParallelComputing",
		"Amusement", "Archiving", "Compression", "Electronics", "Emulator", "Engineering", "FileTools", "FileManager", "TerminalEmulator", "Filesystem", "Monitor", "Security", "Accessibility", "Calculator", "Clock", "TextEditor", "Documentation", "Adult",
		"Core", "KDE", "GNOME", "XFCE", "DDE", "LXQt", "GTK", "Qt", "Motif", "Java", "ConsoleOnly",
	}

	linuxReservedCategories = []string{"Screensaver", "TrayIcon", "Applet", "Shell"}

	linuxDesktopKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]+(?:\[[A-Za-z0-9_@.-]+\])?$`)

	linuxDesktopReservedKeys = []string{
		"Type",
		"Name",
		"Exec",
		"Icon",
		"Terminal",
		"MimeType",
		"StartupWMClass",
		"Categories",
		"X-Flatpak",
	}
)

// AppleVersion parses a 1-to-3-part numeric Apple OS version string.
func AppleVersion(value string) ([3]uint32, bool) {
	var numbers [3]uint32
	parts := strings.Split(value, ".")
	if len(parts) > len(numbers) {
		return numbers, false
	}
	for i, part := range parts {
		if part == "" {
			return numbers, false
		}
		for _, c := range part {
			if c < '0' || c > '9' {
				return numbers, false
			}
		}
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return numbers, false
		}
		numbers[i] = uint32(n)
	}
	return numbers, true
}

// ValidateChannel refuses a channel updates.channel or -channel cannot name.
func ValidateChannel(channel string) error {
	switch channel {
	case "", ChannelDirect, ChannelStore, ChannelSteam, ChannelNone:
		return nil
	}
	return fmt.Errorf("updates: channel %q is not direct, store, steam or none", channel)
}

// ValidateSkipInstallers checks desktop system names for build.skip_installers.
func ValidateSkipInstallers(systems []string) error {
	for _, system := range systems {
		switch system {
		case "macos", "windows", "linux":
		default:
			return fmt.Errorf("unknown desktop system %q; use macos, windows or linux", system)
		}
	}
	return nil
}

// ValidTag reports whether tag is a valid Go build tag: letters, digits,
// underscores and dots.
func ValidTag(tag string) bool {
	if tag == "" {
		return false
	}
	for _, r := range tag {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// ValidGitHubRepo reports whether repo is a valid GitHub "owner/name"
// repository slug. Both segments allow only ASCII letters, digits, dots,
// hyphens and underscores, reject dot segments ("." and ".."), and owner
// must start with a letter or digit so every URL, linker flag, install
// script and AppImage update locator built from it stays free of breakout
// characters.
func ValidGitHubRepo(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || name == "." || name == ".." || !isASCIIAlnum(owner[0]) {
		return false
	}
	return validGitHubSegment(owner) && validGitHubSegment(name)
}

func isASCIIAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func validGitHubSegment(s string) bool {
	for i := range len(s) {
		b := s[i]
		if !(isASCIIAlnum(b) || b == '.' || b == '-' || b == '_') {
			return false
		}
	}
	return true
}

// Linux package formats, as linux.packages names them.
const (
	LinuxPackageDeb      = "deb"
	LinuxPackageArch     = "arch"
	LinuxPackageAppImage = "appimage"
)

var linuxPackageFormats = []string{LinuxPackageDeb, LinuxPackageArch, LinuxPackageAppImage}

// ValidateLinuxPackages checks linux.packages: a known format once each.
func ValidateLinuxPackages(packages []string) error {
	for i, format := range packages {
		if !slices.Contains(linuxPackageFormats, format) {
			return fmt.Errorf("entry %d, %q, is not a Linux package format; use %s", i+1, format, strings.Join(linuxPackageFormats, ", "))
		}
		if slices.Index(packages, format) < i {
			return fmt.Errorf("names %q twice", format)
		}
	}
	return nil
}

// ValidateAppImageUpdate checks an AppImage update locator string.
func ValidateAppImageUpdate(info string) error {
	if info == "" {
		return nil
	}
	if strings.ContainsAny(info, "\x00\r\n") {
		return errors.New("contains a NUL or line break")
	}
	parts := strings.Split(info, "|")
	switch parts[0] {
	case "zsync":
		if len(parts) == 2 {
			u, err := url.Parse(parts[1])
			if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.Fragment == "" {
				return nil
			}
		}
		return errors.New("use zsync| followed by an absolute HTTP or HTTPS control-file URL without a fragment")
	case "gh-releases-zsync":
		if len(parts) == 5 && parts[1] != "" && parts[2] != "" && parts[3] != "" && parts[4] != "" && !strings.ContainsAny(parts[1]+parts[2], "/\\") {
			return nil
		}
		return errors.New("use gh-releases-zsync|owner|repository|tag|filename-pattern")
	default:
		return errors.New("transport must be zsync or gh-releases-zsync")
	}
}

// ValidateLinuxMaintainer rejects control characters in the maintainer
// value deb control and .PKGINFO write raw on their own line, and in
// name, which the packages write as Description and pkgdesc and fall
// back to as maintainer. Named by field, a line break would add fields
// to the packages' metadata, as a line break in a dependency entry
// would. Tab is exempt: both formats read it as whitespace inside the
// value. U+2028 and U+2029 count as line breaks here.
func ValidateLinuxMaintainer(field, maintainer string) error {
	if strings.IndexFunc(maintainer, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\t') || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return fmt.Errorf("%s %q contains a control character, which would add fields to the packages' metadata", field, maintainer)
	}
	return nil
}

// ValidateLinuxDesktop checks linux.desktop keys and values: each key must
// match the freedesktop Desktop Entry key grammar, must not override a key
// NSGo emits itself (including localized variants), and values must contain no
// control characters or line breaks.
func ValidateLinuxDesktop(entries map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if !linuxDesktopKeyPattern.MatchString(key) {
			return fmt.Errorf("linux.desktop: key %q is not a valid freedesktop Desktop Entry key", key)
		}
		base, _, _ := strings.Cut(key, "[")
		if slices.Contains(linuxDesktopReservedKeys, base) {
			return fmt.Errorf("linux.desktop: key %q is managed by NSGo", key)
		}
		value := entries[key]
		if strings.IndexFunc(value, func(r rune) bool {
			return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
		}) >= 0 {
			return fmt.Errorf("linux.desktop.%s: value %q contains a control character or line break", key, value)
		}
	}
	return nil
}

// ValidateLinuxDeps rejects blank entries and line breaks in Linux package
// dependency lists.
func ValidateLinuxDeps(field string, depends, recommends LinuxDeps) error {
	for _, key := range []struct {
		name   string
		values []string
	}{
		{"depends.deb", depends.Deb},
		{"depends.arch", depends.Arch},
		{"recommends.deb", recommends.Deb},
		{"recommends.arch", recommends.Arch},
	} {
		for i, value := range key.values {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s.%s entry %d is empty", field, key.name, i+1)
			}
			if strings.ContainsAny(value, "\r\n") {
				return fmt.Errorf("%s.%s entry %d contains a line break", field, key.name, i+1)
			}
		}
	}
	return nil
}

func (c *Config) minimumVersion(key, floor string) (string, error) {
	value, exists := c.Apple.Info[key]
	if !exists {
		return floor, nil
	}
	text, ok := value.(string)
	parsed, valid := AppleVersion(text)
	baseline, _ := AppleVersion(floor)
	if !ok || !valid {
		return "", fmt.Errorf("apple.info.%s: write a version string of one to three numbers, from the runtime minimum %s up", key, floor)
	}
	if slices.Compare(parsed[:], baseline[:]) < 0 {
		return "", fmt.Errorf("apple.info.%s: %q is below the runtime minimum %s", key, text, floor)
	}
	return text, nil
}

func (c *Config) validateAppleMinimums() error {
	for _, item := range [][2]string{
		{"LSMinimumSystemVersion", macOSRuntimeMinimum},
		{"MinimumOSVersion", iosRuntimeMinimum},
	} {
		if _, err := c.minimumVersion(item[0], item[1]); err != nil {
			return err
		}
	}
	return nil
}

// validateAppleDevices checks apple.devices: each device family once, at least one.
func (c *Config) validateAppleDevices() error {
	if c.Apple.Devices != nil && len(c.Apple.Devices) == 0 {
		return errors.New("apple.devices is empty; list iphone, ipad or both, or leave it out for both")
	}
	for i, device := range c.Apple.Devices {
		if !slices.Contains(iosDevices, device) {
			return fmt.Errorf("apple.devices has %q; use iphone or ipad", device)
		}
		if slices.Index(c.Apple.Devices, device) < i {
			return fmt.Errorf("apple.devices repeats %q", device)
		}
	}
	return nil
}

// validateAppleInfo refuses the apple.info keys NSGo's packages write
// themselves, which their Info.plist would otherwise hold twice, naming the
// setting to use instead. A key only some projects' settings write is refused
// only with those settings.
func (c *Config) validateAppleInfo() error {
	documents := slices.ContainsFunc(c.FileTypes, func(f FileType) bool { return f.On("macos") || f.On("ios") })
	for _, k := range []struct {
		key, setting string
		written      bool
	}{
		{"CFBundleExecutable", "name", true},
		{"CFBundleName", "name", true},
		{"CFBundleIdentifier", "id", true},
		{"CFBundleShortVersionString", "version", true},
		{"CFBundleVersion", "build_number", true},
		{"CFBundlePackageType", "", true},
		{"CFBundleSupportedPlatforms", "", true},
		{"NSHighResolutionCapable", "", true},
		{"CADisableMinimumFrameDurationOnPhone", "", true},
		{"WKApplication", "", true},
		{"WKWatchOnly", "", true},
		{"UIDeviceFamily", "apple.devices", true},
		{"UIRequiresFullScreen", "apple.requires_full_screen", true},
		{"UISupportedInterfaceOrientations~ipad", "apple.orientations", true},
		{"UIApplicationSceneManifest", "apple.multiple_scenes", true},
		{"UIApplicationSupportsMultipleScenes", "apple.multiple_scenes", true},
		{"UIUserInterfaceStyle", "appearance", true},
		{"NSRequiresAquaSystemAppearance", "appearance", c.Appearance == "light"},
		{"LSApplicationCategoryType", "macos.category", c.MacOS.Category != ""},
		{"CFBundleURLTypes", "url_schemes", len(c.URLSchemes) > 0},
		{"CFBundleDocumentTypes", "file_types", documents},
		{"NSSupportsLiveActivities", "live_activities", c.LiveActivities.Enabled},
		{"NSSupportsLiveActivitiesFrequentUpdates", "live_activities.frequent_updates", c.LiveActivities.Enabled && c.LiveActivities.FrequentUpdates},
	} {
		if _, ok := c.Apple.Info[k.key]; !ok || !k.written {
			continue
		}
		if k.setting == "" {
			return fmt.Errorf("apple.info sets %s, which NSGo writes; leave it out", k.key)
		}
		return fmt.Errorf("apple.info sets %s, which NSGo writes; set %s instead", k.key, k.setting)
	}
	return nil
}

func (c *Config) validateIPadMultitasking() error {
	seen := make(map[string]bool, len(c.Apple.Orientations))
	for _, orientation := range c.Apple.Orientations {
		if !slices.Contains(iosOrientations, orientation) {
			return fmt.Errorf("nsgo.yaml: apple.orientations has %q; use portrait, portrait_upside_down, landscape_left or landscape_right", orientation)
		}
		if seen[orientation] {
			return fmt.Errorf("nsgo.yaml: apple.orientations repeats %q", orientation)
		}
		seen[orientation] = true
	}
	if !c.IOSRequiresFullScreen() && len(c.Apple.Orientations) > 0 && len(c.Apple.Orientations) < len(iosOrientations) {
		return fmt.Errorf("nsgo.yaml: apple.requires_full_screen is false, so apple.orientations must list all four orientations, as an iPad app that multitasks supports each; leave it out to declare them all")
	}
	if len(c.Apple.Orientations) > 0 && !c.IOSSupports("ipad") {
		return fmt.Errorf("nsgo.yaml: apple.orientations are an iPad's, which apple.devices leaves out; add ipad to it or remove apple.orientations")
	}
	return nil
}

func validateAllowResources(paths []string) error {
	for _, entry := range paths {
		name := strings.TrimSuffix(entry, "/")
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:*?[]{}\x00\r\n") {
			return fmt.Errorf("nsgo.yaml: build.allow_resources entry %q must be an exact project-relative path with forward slashes and no globs", entry)
		}
	}
	return nil
}

// validateResources resolves the listed resources directories and refuses those packaging could not read or that would ship the project itself.
func (c *Config) validateResources() error {
	if c.Resources != nil && len(c.Resources) == 0 {
		return fmt.Errorf("resources is empty; list the directories whose files ship, or leave it out for resources/")
	}
	for i, entry := range c.Resources {
		if strings.TrimSpace(entry) == "" {
			return fmt.Errorf("resources has a blank entry; list the directories whose files ship")
		}
		dir := filepath.Clean(c.Resolve(entry))
		if inside, err := filepath.Rel(dir, c.Dir); err == nil && filepath.IsLocal(inside) {
			return fmt.Errorf("resources entry %q holds the project itself; list a directory of only files to ship", entry)
		}
		if slices.Contains(c.Resources[:i], dir) {
			return fmt.Errorf("resources lists %q twice", entry)
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("resources entry %q: %w", entry, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("resources entry %q is a symbolic link; list the directory it leads to", entry)
		}
		if !info.IsDir() {
			return fmt.Errorf("resources entry %q must be a directory", entry)
		}
		c.Resources[i] = dir
	}
	return nil
}

func (c *Config) validateAssetPacks() error {
	names := map[string]bool{}
	for i := range c.Mobile.AssetPacks {
		pack := &c.Mobile.AssetPacks[i]
		if pack.Name == "base" || !assetPackName.MatchString(pack.Name) || names[pack.Name] {
			return fmt.Errorf("mobile.asset_packs has invalid or duplicate name %q", pack.Name)
		}
		names[pack.Name] = true
		switch pack.Delivery {
		case "install-time", "fast-follow":
		default:
			return fmt.Errorf("mobile.asset_packs %s: delivery must be install-time or fast-follow", pack.Name)
		}
		if pack.Dir == "" {
			return fmt.Errorf("mobile.asset_packs %s needs a dir", pack.Name)
		}
		pack.Dir = c.Resolve(pack.Dir)
		info, err := os.Lstat(pack.Dir)
		if err != nil {
			return fmt.Errorf("mobile.asset_packs %s: %w", pack.Name, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			name, err := filepath.Rel(c.Dir, pack.Dir)
			if err != nil || !filepath.IsLocal(name) {
				name = filepath.Base(pack.Dir)
			}
			return fmt.Errorf("mobile.asset_packs %s: %q is a symbolic link; use a real directory", pack.Name, filepath.ToSlash(name))
		}
		if !info.IsDir() {
			return fmt.Errorf("mobile.asset_packs %s: %s must be a directory", pack.Name, rel(pack.Dir))
		}
	}
	return nil
}

func (c *Config) validateLicenses() error {
	for _, rule := range []struct{ name, value string }{
		{"unknown", c.Licenses.Unknown},
		{"copyleft", c.Licenses.Copyleft},
	} {
		switch rule.value {
		case "", "error", "warn":
		default:
			return fmt.Errorf("licenses.%s is %q; use error or warn", rule.name, rule.value)
		}
	}
	for _, module := range c.Licenses.Allow {
		if module == "" || len(strings.Fields(module)) != 1 || strings.TrimSpace(module) != module {
			return fmt.Errorf("licenses.allow needs exact module paths, got %q", module)
		}
	}
	for i := range c.Licenses.Notices {
		notice := &c.Licenses.Notices[i]
		if _, err := ValidateLicenseNotice(c.Dir, *notice); err != nil {
			return fmt.Errorf("licenses.notices[%d]: %w", i, err)
		}
		if notice.Path != "" {
			notice.Path = path.Clean(notice.Path)
		}
		notice.Name = strings.TrimSpace(notice.Name)
		notice.License = strings.TrimSpace(notice.License)
		notice.Author = strings.TrimSpace(notice.Author)
		notice.Source = strings.TrimSpace(notice.Source)
	}
	return nil
}

// ValidateLicenseNotice checks one licenses.notices entry. When notice.Path is
// non-empty and dir is non-empty, it resolves the path inside dir, verifies
// that it names an existing regular file, refuses symlinks that escape dir,
// and returns the resolved path on disk.
func ValidateLicenseNotice(dir string, notice LicenseNotice) (string, error) {
	for _, field := range []struct{ name, value string }{
		{"name", notice.Name},
		{"license", notice.License},
		{"author", notice.Author},
		{"source", notice.Source},
	} {
		if strings.ContainsAny(field.value, "\x00\r\n") {
			return "", fmt.Errorf("%s contains a NUL or line break", field.name)
		}
	}
	if strings.ContainsRune(notice.Text, '\x00') {
		return "", errors.New("text contains a NUL byte")
	}
	name := strings.TrimSpace(notice.Name)
	license := strings.TrimSpace(notice.License)
	author := strings.TrimSpace(notice.Author)
	source := strings.TrimSpace(notice.Source)
	rawPath := notice.Path
	if rawPath == "" && name == "" {
		return "", errors.New("set path for a notice file, or name and license for a structured notice")
	}
	if name == "" && (license != "" || author != "" || source != "" || strings.TrimSpace(notice.Text) != "") {
		return "", errors.New("name is required when license, author, source or text is set")
	}
	if name != "" && license == "" {
		return "", fmt.Errorf("license is required for %q", name)
	}
	if rawPath == "" {
		return "", nil
	}
	if strings.TrimSpace(rawPath) != rawPath || strings.ContainsAny(rawPath, "\\\x00\r\n") || !filepath.IsLocal(rawPath) || filepath.Clean(rawPath) == "." {
		return "", fmt.Errorf("path %q must be a file path inside the project", rawPath)
	}
	if dir == "" {
		return "", nil
	}
	full := filepath.Join(dir, filepath.FromSlash(rawPath))
	info, err := os.Stat(full)
	if err != nil {
		return "", fmt.Errorf("path %q: %w", rawPath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("path %q is a directory; want a file", rawPath)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("path %q must be a regular file", rawPath)
	}
	realRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("path %q: %w", rawPath, err)
	}
	realFile, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("path %q: %w", rawPath, err)
	}
	relPath, err := filepath.Rel(realRoot, realFile)
	if err != nil || !filepath.IsLocal(relPath) {
		return "", fmt.Errorf("path %q resolves outside the project", rawPath)
	}
	return realFile, nil
}

// ValidateWebURL checks that raw is empty or an absolute http or https URL
// suitable for canonical and Open Graph links.
func ValidateWebURL(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.Contains(raw, "\\") || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("web.url %q must be an absolute http or https URL", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Fragment != "" {
		return fmt.Errorf("web.url %q must be an absolute http or https URL", raw)
	}
	return nil
}

// ValidateWebLocale checks that raw is empty or an Open Graph locale such as
// en_US or zh_CN.
func ValidateWebLocale(raw string) error {
	if raw == "" {
		return nil
	}
	if !webLocalePattern.MatchString(raw) {
		return fmt.Errorf("web.locale %q must be an Open Graph locale such as en_US or zh_CN", raw)
	}
	return nil
}

func (c *Config) validateWeb() error {
	if dir := c.Web.Public; dir != "" && (!filepath.IsLocal(dir) || filepath.Clean(dir) == ".") {
		return fmt.Errorf("web.public %q must name a directory inside the project", dir)
	}
	switch c.Web.Storage {
	case "", "localstorage", "indexeddb":
	default:
		return fmt.Errorf("web.storage is %q; use localstorage or indexeddb", c.Web.Storage)
	}
	if err := ValidateWebURL(c.Web.URL); err != nil {
		return err
	}
	if err := ValidateWebLocale(c.Web.Locale); err != nil {
		return err
	}
	if c.Web.Image != "" {
		c.Web.Image = c.Resolve(c.Web.Image)
		info, err := os.Stat(c.Web.Image)
		if err != nil {
			return fmt.Errorf("web.image: %w", err)
		}
		if info.IsDir() {
			return fmt.Errorf("web.image: %s is a directory", rel(c.Web.Image))
		}
		if ext := strings.ToLower(filepath.Ext(c.Web.Image)); !slices.Contains(webImageExts, ext) {
			return fmt.Errorf("web.image: %s is not %s", rel(c.Web.Image), strings.Join(webImageExts, ", "))
		}
	}
	if err := c.validateWebHead(); err != nil {
		return err
	}
	if err := c.validateWebOffline(); err != nil {
		return err
	}
	switch c.Web.Mount {
	case "", "auto":
	case "manual":
		// The generated page registers the offline worker once it has mounted the app; a page that leaves mounting to the app's own script registers none, and that script, a fixed-path file or another site's, is not in the offline cache.
		if c.Web.Offline.Enabled {
			return errors.New("web.mount: manual cannot be used with web.offline, as the page then registers no offline worker")
		}
	default:
		return fmt.Errorf("web.mount is %q; use auto or manual", c.Web.Mount)
	}
	return nil
}

var preflightRulePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (c *Config) validateCompliance() error {
	for rule, reason := range c.Compliance.GooglePlay.Acknowledged {
		if !preflightRulePattern.MatchString(rule) {
			return fmt.Errorf("compliance.google_play.acknowledged has invalid rule ID %q", rule)
		}
		if strings.TrimSpace(reason) == "" {
			return fmt.Errorf("compliance.google_play.acknowledged.%s needs a reason", rule)
		}
		if strings.ContainsAny(reason, "\r\n") {
			return fmt.Errorf("compliance.google_play.acknowledged.%s reason must be a single line", rule)
		}
	}
	return nil
}

func (c *Config) validateLaunchScreen() error {
	s := c.LaunchScreen
	if s == nil {
		return nil
	}
	if s.Background == "" && s.Image == "" {
		return fmt.Errorf("launch_screen needs a background or image")
	}
	if (s.Dark.Background != "" && s.Background == "") || (s.Dark.Image != "" && s.Image == "") || (s.Dark.Progress != "" && s.Progress == "") {
		return fmt.Errorf("launch_screen.dark overrides a background, image or progress set in launch_screen")
	}
	if _, ok := c.Apple.Info["UILaunchScreen"]; ok {
		return fmt.Errorf("launch_screen and apple.info.UILaunchScreen both set the iOS launch screen")
	}
	if err := c.resolveLaunchAppearance("launch_screen", &s.LaunchAppearance); err != nil {
		return err
	}
	return c.resolveLaunchAppearance("launch_screen.dark", &s.Dark)
}

func (c *Config) resolveLaunchAppearance(key string, a *LaunchAppearance) error {
	if a.Background != "" {
		if _, ok := parseLaunchColor(a.Background); !ok {
			return fmt.Errorf("%s.background: %q is not a #RRGGBB color", key, a.Background)
		}
	}
	if a.Progress != "" {
		if _, ok := parseLaunchColor(a.Progress); !ok {
			return fmt.Errorf("%s.progress: %q is not a #RRGGBB color", key, a.Progress)
		}
	}
	if a.Image != "" {
		a.Image = c.Resolve(a.Image)
		if _, err := os.Stat(a.Image); err != nil {
			return fmt.Errorf("%s.image: %w", key, err)
		}
	}
	return nil
}

func (c *Config) validateFileTypes() error {
	seen := map[string]bool{}
	for i := range c.FileTypes {
		f := &c.FileTypes[i]
		key := fmt.Sprintf("file_types[%d]", i)
		if f.Folders {
			if f.Name == "" {
				f.Name = "Folder"
			}
			if len(f.Extensions) > 0 {
				return fmt.Errorf("%s: folders cannot also list extensions", key)
			}
			if len(f.Conforms) > 0 {
				return fmt.Errorf("%s: folders uses public.folder and cannot set conforms", key)
			}
			if f.ID != "" && f.ID != "public.folder" {
				return fmt.Errorf("%s.id %q: folders uses public.folder", key, f.ID)
			}
			f.ID = "public.folder"
		} else {
			if f.Name == "" {
				return fmt.Errorf("%s.name is required", key)
			}
			if len(f.Extensions) == 0 {
				return fmt.Errorf("%s.extensions is required", key)
			}
			for _, ext := range f.Extensions {
				if !extensionPattern.MatchString(ext) {
					return fmt.Errorf("%s.extensions: %q is not an extension; write flow, not .flow", key, ext)
				}
			}
			if f.ID == "" {
				f.ID = c.ID + "." + strings.ToLower(f.Extensions[0])
			}
		}
		for _, m := range f.MIME {
			if !mimePattern.MatchString(m) {
				return fmt.Errorf("%s.mime: %q is not a media type, as video/mp4", key, m)
			}
		}
		if !utiPattern.MatchString(f.ID) {
			return fmt.Errorf("%s.id %q is not a type identifier, as com.example.app.doc", key, f.ID)
		}
		if seen[f.ID] {
			return fmt.Errorf("%s: the type %q is listed twice", key, f.ID)
		}
		seen[f.ID] = true
		switch f.Role {
		case "", "editor", "viewer":
		default:
			return fmt.Errorf("%s.role is %q; use editor, viewer or leave it out", key, f.Role)
		}
		for _, conf := range f.Conforms {
			if !utiPattern.MatchString(conf) {
				return fmt.Errorf("%s.conforms: %q is not a type identifier, as public.data", key, conf)
			}
		}
		if f.Platforms != nil && len(f.Platforms) == 0 {
			return fmt.Errorf("%s.platforms: list at least one of %s, or omit it for all", key, strings.Join(FileTypePlatforms, ", "))
		}
		for j, platform := range f.Platforms {
			if !slices.Contains(FileTypePlatforms, platform) {
				return fmt.Errorf("%s.platforms: %q is not one of %s", key, platform, strings.Join(FileTypePlatforms, ", "))
			}
			if slices.Contains(f.Platforms[:j], platform) {
				return fmt.Errorf("%s.platforms: %q is listed twice", key, platform)
			}
		}
		if f.Icon != "" {
			f.Icon = c.Resolve(f.Icon)
			if ext := strings.ToLower(filepath.Ext(f.Icon)); ext != ".icns" && ext != ".png" && ext != ".svg" {
				return fmt.Errorf("%s.icon: %s is neither an .icns, a .png nor an .svg", key, rel(f.Icon))
			}
			if _, err := os.Stat(f.Icon); err != nil {
				return fmt.Errorf("%s.icon: %w", key, err)
			}
		}
	}
	return nil
}

func (c *Config) validateURLSchemes() error {
	seen := map[string]bool{}
	for i, s := range c.URLSchemes {
		key := fmt.Sprintf("url_schemes[%d]", i)
		if !schemePattern.MatchString(s) {
			return fmt.Errorf("%s: %q is not a URL scheme; write myapp, not myapp://", key, s)
		}
		if len(s) < 2 {
			return fmt.Errorf("%s: %q is a Windows drive's letter; choose a longer scheme", key, s)
		}
		s = strings.ToLower(s)
		if systemSchemes[s] {
			return fmt.Errorf("%s: %q belongs to the system; choose a scheme of the app's own, as its name", key, s)
		}
		if seen[s] {
			return fmt.Errorf("%s: the scheme %q is listed twice", key, s)
		}
		seen[s] = true
		c.URLSchemes[i] = s
	}
	return nil
}

// isWindowsReservedDeviceName reports whether Windows treats name as a
// reserved device name (CON, PRN, AUX, NUL, CONIN$, CONOUT$, COM1-COM9,
// LPT1-LPT9, and the ISO-8859-1 superscript ports COM¹-COM³, LPT¹-LPT³):
// the part before the first dot, ignoring case and trailing spaces, names
// the device whatever extension follows.
func isWindowsReservedDeviceName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		rest, ok := strings.CutPrefix(stem, prefix)
		if !ok {
			continue
		}
		switch rest {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "\u00b9", "\u00b2", "\u00b3":
			return true
		}
	}
	return false
}

// ValidateMSIXIdentity checks an MSIX Package/Identity/@Name against the
// Windows ST_PackageName schema limits: 3 to 50 ASCII letters, digits, '.'
// or '-', without leading or trailing '.', and free of Windows reserved
// package names (device names and xn-- punycode prefixes).
func validateMSIXIdentityName(name string) error {
	if len(name) < 3 || len(name) > 50 {
		return fmt.Errorf("must be 3 to 50 ASCII letters, digits, '.' or '-', not %q", name)
	}
	if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("must not start or end with '.', not %q", name)
	}
	for i := range len(name) {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return fmt.Errorf("must use only ASCII letters, digits, '.' or '-', not %q", name)
		}
	}
	if strings.HasPrefix(strings.ToLower(name), "xn--") {
		return fmt.Errorf("%q is a reserved Windows package name", name)
	}
	for seg := range strings.SplitSeq(name, ".") {
		if seg == "" {
			return fmt.Errorf("must not contain empty '.' segments, not %q", name)
		}
		if isWindowsReservedDeviceName(seg) || strings.HasPrefix(strings.ToLower(seg), "xn--") {
			return fmt.Errorf("%q uses reserved Windows package name %q", name, seg)
		}
	}
	return nil
}

func (c *Config) validateWindowsStore() error {
	s := c.Windows.Store
	if s.Identity != "" {
		if err := validateMSIXIdentityName(s.Identity); err != nil {
			return fmt.Errorf("windows.store.identity: %w", err)
		}
	}
	if s.Publisher != "" {
		if len(s.Publisher) > 8192 || strings.IndexFunc(s.Publisher, unicode.IsControl) >= 0 {
			return fmt.Errorf("windows.store.publisher must be at most 8192 characters without control characters")
		}
		key, val, ok := strings.Cut(s.Publisher, "=")
		if !ok || strings.TrimSpace(key) == "" || strings.TrimSpace(val) == "" {
			return fmt.Errorf("windows.store.publisher %q must be a distinguished name such as CN=Example", s.Publisher)
		}
	}
	if s.PublisherName != "" {
		if len(s.PublisherName) > 256 || strings.IndexFunc(s.PublisherName, unicode.IsControl) >= 0 {
			return fmt.Errorf("windows.store.publisher_name must be at most 256 characters without control characters")
		}
	}
	return nil
}

func (c *Config) validateWindowsUninstall() error {
	for i, arg := range c.Windows.BeforeUninstall {
		if strings.TrimSpace(arg) == "" || strings.ContainsRune(arg, 0) {
			return fmt.Errorf("windows.before_uninstall entry %d is blank; list the arguments the uninstaller runs the app with, such as [--restore]", i+1)
		}
	}
	for _, list := range []struct {
		key, requirement string
		paths            []string
	}{
		{"windows.remove_on_uninstall", "data directory, such as cache/pages", c.Windows.RemoveOnUninstall},
		{"windows.remove_cache_on_uninstall", "cache directory, such as WebView2", c.Windows.RemoveCacheOnUninstall},
	} {
		for i, name := range list.paths {
			if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:*?\"<>|\x00\r\n") {
				return fmt.Errorf("%s entry %d must be a relative path under the app's %s", list.key, i+1, list.requirement)
			}
			for part := range strings.SplitSeq(name, "/") {
				if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || isWindowsReservedDeviceName(part) {
					return fmt.Errorf("%s entry %d contains an invalid Windows name %q", list.key, i+1, part)
				}
			}
		}
	}
	return nil
}

func (c *Config) validateAppLinks() error {
	seen, whole, parts := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, raw := range c.AppLinks {
		host, path, hasPath := strings.Cut(raw, "/")
		domain := strings.ToLower(host)
		if strings.HasPrefix(domain, "*.") || !domainPattern.MatchString(domain) || len(domain) > 253 || net.ParseIP(domain) != nil {
			return fmt.Errorf("app_links[%d] %q is not an explicit DNS host; write example.com or example.com/orders/* without a scheme, port or wildcard host", i, raw)
		}
		for label := range strings.SplitSeq(domain, ".") {
			if len(label) > 63 {
				return fmt.Errorf("app_links[%d] %q has a DNS label longer than 63 bytes", i, raw)
			}
		}
		link := domain
		if hasPath {
			if strings.ContainsAny(path, "?#%\\") || strings.ContainsFunc(path, unicode.IsSpace) {
				return fmt.Errorf("app_links[%d] %q: write the path alone, such as example.com/orders/*, without a query, a fragment, spaces or percent escapes", i, raw)
			}
			if strings.Contains(strings.TrimSuffix(path, "*"), "*") {
				return fmt.Errorf("app_links[%d] %q: a path may have * only at its end, such as example.com/orders/*", i, raw)
			}
			link += "/" + path
			parts[domain] = true
		} else {
			whole[domain] = true
		}
		if seen[link] {
			return fmt.Errorf("app_links[%d]: %q is listed twice", i, link)
		}
		if whole[domain] && parts[domain] {
			return fmt.Errorf("app_links[%d]: %q is listed both with and without a path; alone it takes every path, so leave out one of them", i, domain)
		}
		seen[link] = true
		c.AppLinks[i] = link
	}
	return nil
}

var shortcutRefusedSchemes = map[string]bool{
	"javascript": true, "vbscript": true, "data": true, "blob": true,
	"file": true, "about": true, "asset": true, "search-ms": true,
	"search": true, "ms-msdt": true, "ms-officecmd": true,
}

func (c *Config) validateShortcuts() error {
	if len(c.Shortcuts) == 0 {
		return nil
	}
	if _, ok := c.Apple.Info["UIApplicationShortcutItems"]; ok {
		return errors.New("shortcuts and apple.info.UIApplicationShortcutItems both declare iOS static shortcuts")
	}
	if _, ok := c.Linux.Desktop["Actions"]; ok {
		return errors.New("shortcuts and linux.desktop.Actions both declare Linux desktop actions")
	}
	seen := map[string]bool{}
	for i := range c.Shortcuts {
		id := c.Shortcuts[i].ID
		if id == "" {
			continue
		}
		if !widgetKindPattern.MatchString(id) {
			return fmt.Errorf("shortcuts[%d].id %q must use letters, digits, '.', '_' and '-', up to 64 characters", i, id)
		}
		if seen[id] {
			return fmt.Errorf("shortcuts[%d]: the id %q is listed twice", i, id)
		}
		seen[id] = true
	}
	nextAuto := 1
	for i := range c.Shortcuts {
		s := &c.Shortcuts[i]
		key := fmt.Sprintf("shortcuts[%d]", i)
		if s.ID == "" {
			for {
				candidate := fmt.Sprintf("shortcut_%d", nextAuto)
				nextAuto++
				if !seen[candidate] {
					s.ID = candidate
					seen[candidate] = true
					break
				}
			}
		}
		if strings.TrimSpace(s.Title) == "" || strings.ContainsAny(s.Title, "\x00\r\n") {
			return fmt.Errorf("%s.title is required and must be a single line", key)
		}
		if strings.ContainsAny(s.Subtitle, "\x00\r\n") {
			return fmt.Errorf("%s.subtitle must be a single line", key)
		}
		if strings.IndexFunc(s.Icon, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return fmt.Errorf("%s.icon %q must not contain spaces or control characters", key, s.Icon)
		}
		if err := validateShortcutLink(s.Link); err != nil {
			return fmt.Errorf("%s.link: %w", key, err)
		}
	}
	return nil
}

const (
	// maxAppShortcuts is how many App Shortcuts the system takes of an app.
	maxAppShortcuts = 10
	// intentAppName is the app's name in an intent's phrase.
	intentAppName = "{app}"
)

func (c *Config) validateIntents() error {
	seen, shortcuts := map[string]bool{}, 0
	oneLine := func(key, s string) error {
		if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "\x00\r\n") {
			return fmt.Errorf("%s is required and must be a single line", key)
		}
		return nil
	}
	for i, in := range c.Intents {
		key := fmt.Sprintf("intents[%d]", i)
		if !widgetKindPattern.MatchString(in.ID) {
			return fmt.Errorf("%s.id %q must use letters, digits, '.', '_' and '-', up to 64 characters", key, in.ID)
		}
		if seen[in.ID] {
			return fmt.Errorf("%s: the id %q is listed twice", key, in.ID)
		}
		seen[in.ID] = true
		if err := oneLine(key+".title", in.Title); err != nil {
			return err
		}
		if strings.ContainsAny(in.Description, "\x00\r\n") {
			return fmt.Errorf("%s.description must be a single line", key)
		}
		if strings.IndexFunc(in.Icon, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return fmt.Errorf("%s.icon %q must not contain spaces or control characters", key, in.Icon)
		}
		if len(in.Phrases) > 0 {
			shortcuts++
		}
		for j, phrase := range in.Phrases {
			at := fmt.Sprintf("%s.phrases[%d]", key, j)
			if err := oneLine(at, phrase); err != nil {
				return err
			}
			// Without a space it may be a catalog key, which the build looks up.
			if n := strings.Count(phrase, intentAppName); n > 1 || n == 0 && (c.I18n.Dir == "" || strings.Contains(phrase, " ")) {
				return fmt.Errorf("%s %q must name the app once, as {app}", at, phrase)
			}
		}
		link, params := in.Link, map[string]bool{}
		for j, param := range in.Parameters {
			at := fmt.Sprintf("%s.parameters[%d]", key, j)
			if !widgetParameterPattern.MatchString(param.Name) {
				return fmt.Errorf("%s.name %q is not a parameter name: a letter, then letters, digits and '_', up to 32", at, param.Name)
			}
			if params[param.Name] {
				return fmt.Errorf("%s: %q is listed twice", at, param.Name)
			}
			params[param.Name] = true
			if err := oneLine(at+".title", param.Title); err != nil {
				return err
			}
			if in.Link != "" && !strings.Contains(in.Link, "{"+param.Name+"}") {
				return fmt.Errorf("%s.link does not name {%s}", key, param.Name)
			}
			link = strings.ReplaceAll(link, "{"+param.Name+"}", "x")
		}
		if in.Link == "" {
			continue
		}
		if strings.ContainsAny(link, "{}") {
			return fmt.Errorf("%s.link %q names what is no parameter", key, in.Link)
		}
		if err := validateShortcutLink(link); err != nil {
			return fmt.Errorf("%s.link: %w", key, err)
		}
		// The app opens the link itself, which reaches it by a scheme of its own alone.
		if scheme, _, _ := strings.Cut(link, ":"); !slices.ContainsFunc(c.URLSchemes, func(s string) bool { return strings.EqualFold(s, scheme) }) {
			return fmt.Errorf("%s.link: %s is not one of url_schemes", key, scheme)
		}
	}
	if shortcuts > maxAppShortcuts {
		return fmt.Errorf("intents lists %d intents with phrases, more than the %d the system takes", shortcuts, maxAppShortcuts)
	}
	return nil
}

func validateShortcutLink(raw string) error {
	if raw == "" {
		return errors.New("is required")
	}
	if len(raw) > 16<<10 {
		return errors.New("exceeds 16 KiB")
	}
	if strings.IndexFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("%q must not contain spaces or control characters", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return fmt.Errorf("%q must be a URL with a scheme", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if shortcutRefusedSchemes[scheme] {
		return fmt.Errorf("scheme %q is not allowed", scheme)
	}
	if (scheme == "http" || scheme == "https") && u.Host == "" {
		return fmt.Errorf("%q must include a host", raw)
	}
	return nil
}

func (c *Config) validatePackage() error {
	if c.Package == "" {
		return nil
	}
	if !packageSlugFormat.MatchString(c.Package) || strings.Contains(c.Package, "--") {
		return fmt.Errorf("package %q must be at least two lowercase ASCII letters, digits or single hyphens, starting and ending with a letter or digit", c.Package)
	}
	base := strings.ToUpper(c.Package)
	if isWindowsReservedDeviceName(c.Package) || base == "UNINSTALL" || base == "APPRUN" {
		return fmt.Errorf("package %q is a reserved name", c.Package)
	}
	return nil
}

func (c *Config) validateCommands() error {
	pkgSlug := c.PackageSlug()
	for i, cmd := range c.Commands {
		if !ValidCommandName(cmd.Name) {
			return fmt.Errorf("commands entry %d: name %q must be letters, digits, '-' and '_', starting with a letter or a digit", i+1, cmd.Name)
		}
		if isWindowsReservedDeviceName(cmd.Name) {
			return fmt.Errorf("commands: %s is a reserved Windows file name", cmd.Name)
		}
		for _, taken := range []string{c.Name, pkgSlug, "Uninstall", "AppRun"} {
			if strings.EqualFold(cmd.Name, taken) {
				if strings.EqualFold(taken, pkgSlug) && !strings.EqualFold(c.Name, taken) {
					return fmt.Errorf("commands: %s is the name of the app's own %s; name the command another way or set package in nsgo.yaml", cmd.Name, takenFile(c.Name, pkgSlug, taken))
				}
				return fmt.Errorf("commands: %s is the name of the app's own %s; name the command another way", cmd.Name, takenFile(c.Name, pkgSlug, taken))
			}
		}
		for _, other := range c.Commands[:i] {
			if strings.EqualFold(cmd.Name, other.Name) {
				return fmt.Errorf("commands: %s and %s name the same file", other.Name, cmd.Name)
			}
		}
		if cmd.Package == "" || strings.HasPrefix(cmd.Package, "-") || strings.Contains(cmd.Package, "...") || strings.ContainsAny(cmd.Package, " \t\r\n") {
			return fmt.Errorf("commands: %s's package %q is not one Go package's path", cmd.Name, cmd.Package)
		}
	}
	return nil
}

// validateDevServices checks dev.services, dev.env and dev.headers, and makes each service's watch paths absolute.
func (c *Config) validateDevServices() error {
	for i := range c.Dev.Services {
		s := &c.Dev.Services[i]
		if !ValidCommandName(s.Name) {
			return fmt.Errorf("dev.services entry %d: name %q must be letters, digits, '-' and '_', starting with a letter or a digit", i+1, s.Name)
		}
		for _, other := range c.Dev.Services[:i] {
			if other.Name == s.Name {
				return fmt.Errorf("dev.services: two services are named %s", s.Name)
			}
		}
		if strings.TrimSpace(s.Run) == "" {
			return fmt.Errorf("dev.services: %s has no run command", s.Name)
		}
		if err := validateDevReady(s.Ready); err != nil {
			return fmt.Errorf("dev.services: %s's ready %q %w", s.Name, s.Ready, err)
		}
		for j, w := range s.Watch {
			if w == "" {
				return fmt.Errorf("dev.services: %s's watch entry %d is empty", s.Name, j+1)
			}
			s.Watch[j] = c.Resolve(w)
		}
	}
	for name := range c.Dev.Env {
		if name == "" || strings.ContainsAny(name, "=\x00") {
			return fmt.Errorf("dev.env: %q is not an environment variable's name", name)
		}
	}
	for i, path := range c.Dev.Ignore {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("dev.ignore entry %d is empty", i+1)
		}
		c.Dev.Ignore[i] = c.Resolve(path)
	}
	return c.validateDevHeaders()
}

// serverHeaders are the headers nsgo's servers of an app, nsgo dev's and nsgo serve's, decide for each response themselves, which dev.headers and serve's -header may not set: an ETag would also be the validator net/http compares with If-None-Match, so every file would answer 304 after a rebuild.
var serverHeaders = []string{"Accept-Ranges", "Cache-Control", "Connection", "Content-Encoding", "Content-Length", "Content-Range", "Content-Type", "Etag", "Last-Modified", "Transfer-Encoding"}

// ServerHeader reports whether the header name, in any case, is one nsgo's servers of an app set for each response themselves, which dev.headers and nsgo serve's -header may not set.
func ServerHeader(name string) bool {
	return slices.Contains(serverHeaders, textproto.CanonicalMIMEHeaderKey(name))
}

// validateDevHeaders checks dev.headers: HTTP header names and values, each name once whatever its case, and none the dev server sets itself.
func (c *Config) validateDevHeaders() error {
	seen := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Dev.Headers)) {
		if !httpguts.ValidHeaderFieldName(name) {
			return fmt.Errorf("dev.headers: %q is not an HTTP header's name", name)
		}
		canonical := textproto.CanonicalMIMEHeaderKey(name)
		if ServerHeader(canonical) {
			return fmt.Errorf("dev.headers: %s is the dev server's own", canonical)
		}
		if other, ok := seen[canonical]; ok {
			return fmt.Errorf("dev.headers: %s and %s name the same header", other, name)
		}
		seen[canonical] = name
		if !httpguts.ValidHeaderFieldValue(c.Dev.Headers[name]) {
			return fmt.Errorf("dev.headers: %s's value %q is not an HTTP header's value", name, c.Dev.Headers[name])
		}
	}
	return nil
}

// DevReadyCommand reports whether a dev service's ready is a command line, which has a space, rather than a host:port or a URL, which have none.
func DevReadyCommand(ready string) bool { return strings.ContainsAny(ready, " \t") }

// validateDevReady checks a dev service's ready: empty, a command line, a host:port or an http or https URL.
func validateDevReady(ready string) error {
	if ready == "" || DevReadyCommand(ready) {
		return nil
	}
	if strings.Contains(ready, "://") {
		u, err := url.Parse(ready)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("must be an http or https URL, or a host:port")
		}
		return nil
	}
	host, port, err := net.SplitHostPort(ready)
	if err != nil || host == "" {
		return errors.New("must be a host:port, such as 127.0.0.1:5432, an http or https URL, or a command line with its arguments")
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return errors.New("has no port from 1 to 65535")
	}
	return nil
}

// ValidCommandName reports whether name is letters, digits, '-' and '_' and
// starts with a letter or a digit, so it is a safe executable or extension name
// on every platform.
func ValidCommandName(name string) bool {
	for i, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '_')) {
			return false
		}
	}
	return name != ""
}

func takenFile(name, pkgSlug, taken string) string {
	switch taken {
	case name:
		return "executable"
	case pkgSlug:
		return "command in /usr/bin"
	case "Uninstall":
		return "Windows uninstaller"
	}
	return "AppImage entry point"
}

func (c *Config) validateAndroidShareTypes() error {
	seen := make(map[string]bool, len(c.Android.ShareTypes))
	for i, value := range c.Android.ShareTypes {
		media, params, err := mime.ParseMediaType(value)
		major, minor, pair := strings.Cut(media, "/")
		wildcard := media == "*/*" || !strings.Contains(major, "*") &&
			(minor == "*" || !strings.Contains(minor, "*"))
		if err != nil || !pair || major == "" || minor == "" || len(params) != 0 || !wildcard {
			return fmt.Errorf("android.share_types: %q needs a MIME type, such as text/plain or image/*", value)
		}
		if seen[media] {
			return fmt.Errorf("android.share_types: duplicate MIME type %q", media)
		}
		seen[media] = true
		c.Android.ShareTypes[i] = media
	}
	return nil
}

func (c *Config) validateAndroidPlayGames() error {
	id := strings.TrimSpace(c.Android.PlayGames.ServerClientID)
	if id == "" {
		c.Android.PlayGames.ServerClientID = ""
		return nil
	}
	for _, r := range id {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("android.play_games.server_client_id: %q must not contain spaces or control characters", id)
		}
	}
	c.Android.PlayGames.ServerClientID = id
	return nil
}

func (c *Config) validateIOSShareTypes() error {
	seen := map[string]bool{}
	for _, uti := range c.Apple.ShareTypes {
		if !utiPattern.MatchString(uti) {
			return fmt.Errorf("apple.share_types: %q needs a uniform type identifier, as public.url", uti)
		}
		if seen[uti] {
			return fmt.Errorf("apple.share_types: duplicate type %q", uti)
		}
		seen[uti] = true
	}
	if c.Apple.ShareOpenApp {
		if len(c.Apple.ShareTypes) == 0 {
			return errors.New("apple.share_open_app: the app has no share extension; set apple.share_types")
		}
		if len(c.URLSchemes) == 0 {
			return errors.New("apple.share_open_app: the share extension opens the app through its URL scheme; set url_schemes")
		}
	}
	return nil
}

func (c *Config) validateWidgets() error {
	// A WidgetBundle holds ten widgets: Live Activities take one, and the kinds with parameters one more together, as their configurable forms of iOS 17 and macOS 14 share a block of their own.
	for _, platform := range []string{"ios", "macos"} {
		kinds, limit := c.WidgetsOn(platform), maxWidgets
		if platform == "ios" && c.LiveActivities.Enabled {
			limit--
		}
		if slices.ContainsFunc(kinds, func(w WidgetKind) bool { return len(w.Parameters) > 0 }) {
			limit--
		}
		if len(kinds) > limit {
			return fmt.Errorf("widgets lists %d kinds for %s, more than the %d a widget extension holds", len(kinds), platform, limit)
		}
	}
	seen := map[string]bool{}
	for i, w := range c.Widgets {
		if !widgetKindPattern.MatchString(w.Kind) {
			return fmt.Errorf("widgets[%d].kind %q is not a kind: letters, digits, '.', '_' and '-', up to 64", i, w.Kind)
		}
		if seen[w.Kind] {
			return fmt.Errorf("widgets[%d]: the kind %q is listed twice", i, w.Kind)
		}
		seen[w.Kind] = true
		for _, f := range w.Families {
			if !slices.Contains(widgetFamilies, f) {
				return fmt.Errorf("widgets[%d].families: %q is none of %s", i, f, strings.Join(widgetFamilies, ", "))
			}
		}
		if w.Platforms != nil && len(w.Platforms) == 0 {
			return fmt.Errorf("widgets[%d].platforms: list at least one of %s, or omit it for all", i, strings.Join(WidgetPlatforms, ", "))
		}
		for j, platform := range w.Platforms {
			if !slices.Contains(WidgetPlatforms, platform) {
				return fmt.Errorf("widgets[%d].platforms: %q is not one of %s", i, platform, strings.Join(WidgetPlatforms, ", "))
			}
			if slices.Contains(w.Platforms[:j], platform) {
				return fmt.Errorf("widgets[%d].platforms: %q is listed twice", i, platform)
			}
		}
		params := map[string]bool{}
		for j, p := range w.Parameters {
			if !widgetParameterPattern.MatchString(p.Name) {
				return fmt.Errorf("widgets[%d].parameters[%d].name %q is not a parameter name: a letter, then letters, digits and '_', up to 32", i, j, p.Name)
			}
			if params[p.Name] {
				return fmt.Errorf("widgets[%d].parameters: %q is listed twice", i, p.Name)
			}
			params[p.Name] = true
		}
	}
	if g := c.Apple.AppGroup; g != "" && !appGroupPattern.MatchString(g) {
		return fmt.Errorf("apple.app_group %q is not an app group, as group.com.example.app", g)
	}
	if s := c.Apple.ServicesID; s != "" {
		if !utiPattern.MatchString(s) {
			return fmt.Errorf("apple.services_id %q is not a reverse-DNS identifier, as %s.web", s, c.ID)
		}
		if s == c.ID {
			return fmt.Errorf("apple.services_id %q must differ from the app's bundle ID", s)
		}
	}
	return nil
}

func (c *Config) validateKeychainAccessGroups() error {
	seen := make(map[string]bool, len(c.Apple.KeychainAccessGroups))
	for i, raw := range c.Apple.KeychainAccessGroups {
		if raw == "" || strings.ContainsAny(raw, " \t\r\n\x00") {
			return fmt.Errorf("apple.keychain_access_groups[%d]: %q is not a keychain access group", i, raw)
		}
		trimmed, hasVar := strings.CutPrefix(raw, "$(AppIdentifierPrefix)")
		suffix := trimmed
		if !hasVar && appleTeamPrefix.MatchString(trimmed) {
			suffix = trimmed[11:]
		}
		if suffix != "*" && !keychainGroupPart.MatchString(suffix) {
			return fmt.Errorf("apple.keychain_access_groups[%d]: %q is not a keychain access group, as dev.example.shared or ABCDE12345.dev.example.shared", i, raw)
		}
		if seen[trimmed] {
			return fmt.Errorf("apple.keychain_access_groups[%d]: %q is listed twice", i, raw)
		}
		seen[trimmed] = true
	}
	return nil
}

// ValidateIdentity refuses identity values the build writes into file
// names and -X linker flags in a form either sink breaks out of: package
// directories join name and version into one path segment that build
// deletes and recreates, release files join version into theirs, icon.go
// joins id into file names, and the -X flags quote with ' or " and escape
// nothing inside either. Empty id and version skip: Validate generates
// both from safe inputs; an empty name is refused. Tools that replace
// name, id, or version after
// Load (nsgo's own -name/-id/-version flags) call it again before
// building.
func (c *Config) ValidateIdentity() error {
	for _, field := range []struct {
		key    string
		value  string
		spaces bool
	}{
		{"name", c.Name, false},
		{"id", c.ID, true},
		{"version", c.Version, true},
	} {
		if field.value == "" {
			if field.key == "name" {
				return fmt.Errorf("nsgo.yaml: name is required")
			}
			continue
		}
		if field.value == "." || field.value == ".." {
			return fmt.Errorf("nsgo.yaml: %s %q is a dot segment, which the build writes into file paths; choose a different value", field.key, field.value)
		}
		if strings.ContainsAny(field.value, "/\\") || strings.IndexFunc(field.value, unicode.IsControl) >= 0 {
			return fmt.Errorf("nsgo.yaml: %s %q contains a path separator or a control character, which the build writes into file names; write it without / or \\", field.key, field.value)
		}
		if field.spaces && strings.IndexFunc(field.value, unicode.IsSpace) >= 0 {
			return fmt.Errorf("nsgo.yaml: %s %q contains a space; a bundle ID and a version hold no spaces", field.key, field.value)
		}
		if strings.Contains(field.value, "'") && strings.Contains(field.value, "\"") {
			return fmt.Errorf("nsgo.yaml: %s %q has both a single and a double quote, which go build cannot pass to the app; use one kind", field.key, field.value)
		}
	}
	return nil
}

func (c *Config) validateAppClip() error {
	clip := c.AppClip
	if clip == nil {
		return nil
	}
	if clip.Name == "" {
		clip.Name = c.Name + " Clip"
	}
	if strings.ContainsAny(clip.Name, "/\\") || strings.IndexFunc(clip.Name, unicode.IsControl) >= 0 || clip.Name == "." || clip.Name == ".." {
		return fmt.Errorf("app_clip.name %q contains a path separator or a control character, or is a dot segment, which names the clip's bundle directory; write it without / or \\", clip.Name)
	}
	if strings.Contains(clip.Name, "'") && strings.Contains(clip.Name, "\"") {
		return fmt.Errorf("app_clip.name %q has both a single and a double quote, which go build cannot pass to the app; use one kind", clip.Name)
	}
	if clip.ID == "" {
		clip.ID = c.ID + ".Clip"
	}
	if !strings.HasPrefix(clip.ID, c.ID+".") || !utiPattern.MatchString(clip.ID) {
		return fmt.Errorf("app_clip.id %q is not under the app's ID, as %s.Clip", clip.ID, c.ID)
	}
	if clip.Main == "" {
		clip.Main = "."
	}
	if clip.Minimum == "" {
		clip.Minimum = "16.0"
	}
	if version, ok := AppleVersion(clip.Minimum); !ok || version[0] < 16 {
		return fmt.Errorf("app_clip.minimum %q is not an iOS version from 16.0", clip.Minimum)
	} else if !strings.Contains(clip.Minimum, ".") {
		clip.Minimum += ".0"
	}
	for i, d := range clip.Domains {
		if !domainPattern.MatchString(d) {
			return fmt.Errorf("app_clip.domains[%d] %q is not a domain; write example.com, not https://example.com", i, d)
		}
	}
	return nil
}

func (c *Config) validateQuickLook() error {
	if err := c.validateQuickLookExtension(c.QuickLook, "quicklook", "quicklook"); err != nil {
		return err
	}
	if err := c.validateQuickLookExtension(c.QuickLookThumbnail, "quicklook_thumbnail", "thumbnail"); err != nil {
		return err
	}
	if c.QuickLook != nil && c.QuickLookThumbnail != nil && c.QuickLook.ID == c.QuickLookThumbnail.ID {
		return fmt.Errorf("quicklook_thumbnail.id %q collides with the QuickLook preview extension's bundle ID", c.QuickLookThumbnail.ID)
	}
	return nil
}

func (c *Config) validateKeyboard() error {
	kb := c.Keyboard
	if kb == nil {
		return nil
	}
	if kb.Main == "" || strings.HasPrefix(kb.Main, "-") || strings.Contains(kb.Main, "...") || strings.ContainsAny(kb.Main, " \t\r\n") {
		return fmt.Errorf("keyboard.main %q is not one Go package's path", kb.Main)
	}
	if kb.ID == "" {
		kb.ID = c.ID + ".keyboard"
	}
	if !strings.HasPrefix(kb.ID, c.ID+".") || !utiPattern.MatchString(kb.ID) {
		return fmt.Errorf("keyboard.id %q is not under the app's ID, as %s.keyboard", kb.ID, c.ID)
	}
	if len(c.Widgets) > 0 && kb.ID == c.ID+".widgets" {
		return fmt.Errorf("keyboard.id %q collides with the widget extension's bundle ID", kb.ID)
	}
	if len(c.Apple.ShareTypes) > 0 && kb.ID == c.ID+".share" {
		return fmt.Errorf("keyboard.id %q collides with the share extension's bundle ID", kb.ID)
	}
	if c.QuickLook != nil && kb.ID == c.QuickLook.ID {
		return fmt.Errorf("keyboard.id %q collides with the QuickLook preview extension's bundle ID", kb.ID)
	}
	if c.QuickLookThumbnail != nil && kb.ID == c.QuickLookThumbnail.ID {
		return fmt.Errorf("keyboard.id %q collides with the QuickLook thumbnail extension's bundle ID", kb.ID)
	}
	if c.AppClip != nil && kb.ID == c.AppClip.ID {
		return fmt.Errorf("keyboard.id %q collides with the App Clip's bundle ID", kb.ID)
	}
	if kb.Name == "" {
		kb.Name = c.Name
	}
	if strings.ContainsAny(kb.Name, "/\\") || strings.IndexFunc(kb.Name, unicode.IsControl) >= 0 {
		return fmt.Errorf("keyboard.name %q contains a path separator or a control character; write it without / or \\", kb.Name)
	}
	if strings.Contains(kb.Name, "'") && strings.Contains(kb.Name, "\"") {
		return fmt.Errorf("keyboard.name %q has both a single and a double quote, which go build cannot pass to the app; use one kind", kb.Name)
	}
	if kb.Language == "" {
		kb.Language = "mul"
	}
	if strings.ContainsAny(kb.Language, " \t\r\n<>\"&") {
		return fmt.Errorf("keyboard.language %q is not a valid language tag", kb.Language)
	}
	if kb.Layout == "" {
		kb.Layout = "default"
	}
	if strings.ContainsAny(kb.Layout, " \t\r\n<>\"&") {
		return fmt.Errorf("keyboard.layout %q is not a valid keyboard layout name", kb.Layout)
	}
	if strings.ContainsAny(kb.Symbol, "\r\n") {
		return fmt.Errorf("keyboard.symbol %q must be a single line", kb.Symbol)
	}
	if strings.ContainsAny(kb.Description, "\r\n") {
		return fmt.Errorf("keyboard.description must be a single line")
	}
	return nil
}

// validateQuickLookExtension checks the QuickLook extension of nsgo.yaml's
// key, whose bundle ID is <app id>.<suffix> by default.
func (c *Config) validateQuickLookExtension(ql *QuickLook, key, suffix string) error {
	if ql == nil {
		return nil
	}
	if ql.Main == "" || strings.HasPrefix(ql.Main, "-") || strings.Contains(ql.Main, "...") || strings.ContainsAny(ql.Main, " \t\r\n") {
		return fmt.Errorf("%s.main %q is not one Go package's path", key, ql.Main)
	}
	if ql.ID == "" {
		ql.ID = c.ID + "." + suffix
	}
	if !strings.HasPrefix(ql.ID, c.ID+".") || !utiPattern.MatchString(ql.ID) {
		return fmt.Errorf("%s.id %q is not under the app's ID, as %s.%s", key, ql.ID, c.ID, suffix)
	}
	if len(c.Widgets) > 0 && ql.ID == c.ID+".widgets" {
		return fmt.Errorf("%s.id %q collides with the widget extension's bundle ID", key, ql.ID)
	}
	if len(ql.Types) == 0 {
		for _, f := range c.FileTypes {
			if f.Folders || !f.On("macos") {
				continue
			}
			ql.Types = append(ql.Types, f.ID)
		}
	}
	if len(ql.Types) == 0 {
		return fmt.Errorf("%s needs types or file_types", key)
	}
	seen := make(map[string]bool, len(ql.Types))
	for i, uti := range ql.Types {
		if !utiPattern.MatchString(uti) {
			return fmt.Errorf("%s.types[%d]: %q is not a uniform type identifier, as %s.doc", key, i, uti, c.ID)
		}
		if seen[uti] {
			return fmt.Errorf("%s.types[%d]: the type %q is listed twice", key, i, uti)
		}
		seen[uti] = true
	}
	for i, pattern := range ql.Resources {
		if err := validateGlobPattern(pattern, "fonts/**"); err != nil {
			return fmt.Errorf("%s.resources[%d] %q: %w", key, i, pattern, err)
		}
	}
	return nil
}

func (c *Config) validatePrivacy() error {
	for name, reasons := range c.Apple.Privacy.AccessedAPIs {
		if !strings.HasPrefix(name, "NSPrivacyAccessedAPICategory") {
			return fmt.Errorf("apple.privacy.accessed_apis: %q is not an NSPrivacyAccessedAPICategory", name)
		}
		if len(reasons) == 0 || slices.Contains(reasons, "") {
			return fmt.Errorf("apple.privacy.accessed_apis: %s needs its reasons, such as E174.1", name)
		}
	}
	for i, item := range c.Apple.Privacy.CollectedData {
		if s, _ := item["NSPrivacyCollectedDataType"].(string); s == "" {
			return fmt.Errorf("apple.privacy.collected_data[%d] has no NSPrivacyCollectedDataType", i)
		}
	}
	return nil
}

func (c *Config) validateCloud() error {
	for _, section := range []struct {
		name string
		list []string
	}{
		{"cloud.containers", c.Cloud.Containers},
		{"icloud.containers", c.ICloud.Containers},
		{"apple.icloud.containers", c.Apple.ICloud.Containers},
	} {
		seen := map[string]bool{}
		for _, item := range section.list {
			if item == "" || strings.ContainsAny(item, " \t\r\n") {
				return fmt.Errorf("%s has invalid container %q", section.name, item)
			}
			if !strings.HasPrefix(item, "iCloud.") || len(item) == len("iCloud.") {
				return fmt.Errorf("%s container %q must start with \"iCloud.\"", section.name, item)
			}
			if seen[item] {
				return fmt.Errorf("%s repeats container %q", section.name, item)
			}
			seen[item] = true
		}
	}
	return nil
}

func (c *Config) validateAttest() error {
	switch c.Apple.AppAttest {
	case "", "development", "production":
	default:
		return fmt.Errorf("apple.app_attest must be \"development\" or \"production\", not %q", c.Apple.AppAttest)
	}
	if c.Android.PlayIntegrityProject < 0 {
		return fmt.Errorf("android.play_integrity_project must be a positive Google Cloud project number, not %d", c.Android.PlayIntegrityProject)
	}
	return nil
}

func (c *Config) validateUpdates() error {
	u := &c.Updates
	if err := ValidateChannel(u.Channel); err != nil {
		return err
	}
	if u.Interval != "" {
		d, err := time.ParseDuration(u.Interval)
		if err != nil || d < MinUpdatesInterval {
			return fmt.Errorf("updates: interval %q is not a duration of at least 5m, such as 6h", u.Interval)
		}
	}
	for _, m := range u.Mirrors {
		f, err := url.Parse(m)
		if err != nil || f.Scheme != "https" || f.Host == "" || f.User != nil || strings.ContainsAny(m, "'\" \t\r\n") {
			return fmt.Errorf("updates: mirrors: %q is not an https URL prefix, such as https://mirror.example/", m)
		}
	}
	if u.Key == "" {
		if u.Channel == "" && (u.Feed != "" || len(u.Mirrors) > 0 || u.Automatic != nil || u.AutomaticDownloads || u.Interval != "" || u.LegacyAppcasts != nil) {
			return errors.New("updates: key holds no public key; make one with nsgo keygen, or set channel to store")
		}
		return nil
	}
	if _, err := updatekey.ParsePublic(u.Key); err != nil {
		return fmt.Errorf("updates: key: %w; set it to the public key nsgo keygen prints", err)
	}
	if u.Feed == "" {
		return nil
	}
	f, err := url.Parse(u.Feed)
	if err != nil || f.Scheme != "https" || f.Host == "" || strings.ContainsAny(u.Feed, "'\"") {
		return fmt.Errorf("updates: feed %q is not an https URL", u.Feed)
	}
	if !strings.HasSuffix(u.Feed, "/") {
		u.Feed += "/"
	}
	return nil
}

func (c *Config) validateStore() error {
	if p := strings.TrimSpace(c.Store.AppStore.Platform); p != "" {
		switch strings.ToLower(p) {
		case "ios", "macos", "tvos", "visionos":
			c.Store.AppStore.Platform = strings.ToLower(p)
		default:
			return fmt.Errorf("store.app_store.platform %q is invalid; use ios, macos, tvos or visionos", p)
		}
	}
	if track := strings.TrimSpace(c.Store.GooglePlay.Track); track != "" {
		if strings.ContainsAny(track, "/ \t\n\r") {
			return fmt.Errorf("store.google_play.track %q contains invalid characters", track)
		}
		c.Store.GooglePlay.Track = track
	}
	if f := c.Store.GooglePlay.Rollout; f != nil {
		if !(*f > 0 && *f < 1) {
			return fmt.Errorf("store.google_play.rollout %g must be strictly between 0 and 1", *f)
		}
	}
	if pr := c.Store.GooglePlay.InAppUpdatePriority; pr != nil {
		if *pr < 0 || *pr > 5 {
			return fmt.Errorf("store.google_play.in_app_update_priority %d must be between 0 and 5", *pr)
		}
	}
	return nil
}

func (c *Config) validateLinuxCategories() error {
	categories := c.LinuxCategories()
	if len(categories) == 0 {
		return nil
	}
	main := false
	for i, cat := range categories {
		switch {
		case slices.Contains(linuxMainCategories, cat):
			main = true
		case slices.Contains(linuxAdditionalCategories, cat):
		case slices.Contains(linuxReservedCategories, cat):
			return fmt.Errorf("linux.categories entry %d, %q, is reserved for desktop components", i+1, cat)
		case strings.HasPrefix(cat, "X-") && len(cat) > 2 && strings.Trim(cat[2:], "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.") == "":
		default:
			return fmt.Errorf("linux.categories entry %d, %q, is not a freedesktop category; an extension starts with X- and holds letters, digits, '-', '_' and '.'", i+1, cat)
		}
		if slices.Index(categories, cat) < i {
			return fmt.Errorf("linux.categories names %q twice", cat)
		}
	}
	for _, cat := range []string{"Audio", "Video"} {
		if slices.Contains(categories, cat) && !slices.Contains(categories, "AudioVideo") {
			return fmt.Errorf("linux.categories names %s without AudioVideo, which it belongs to", cat)
		}
	}
	if !main {
		return fmt.Errorf("linux.categories names no main category, so menus would file the app under Other; add one of %s", strings.Join(linuxMainCategories, ", "))
	}
	return nil
}

func (c *Config) resolveIcons() error {
	if err := c.resolveIconSet(&c.Icon, "icon", ""); err != nil {
		return err
	}
	return c.resolveIconSet(&c.Dev.Icon, "dev.icon", "-dev")
}

func (c *Config) resolveIconSet(set *Icons, key, suffix string) error {
	var err error
	if set.Apple, err = c.iconPath(key, set.Apple, "AppIcon"+suffix+".icon", "AppIcon"+suffix+".icns"); err != nil {
		return err
	}
	if ext := filepath.Ext(set.Apple); set.Apple != "" && ext != ".icon" && ext != ".icns" {
		return fmt.Errorf("%s.apple: %s is neither an .icon nor an .icns", key, rel(set.Apple))
	}
	if set.PNG != "" && set.SVG != "" {
		return fmt.Errorf("%s: set png or svg, not both", key)
	}
	if set.SVG != "" {
		if set.SVG, err = c.iconPath(key+".svg", set.SVG); err != nil {
			return err
		}
		if !strings.EqualFold(filepath.Ext(set.SVG), ".svg") {
			return fmt.Errorf("%s.svg: %s is not an .svg", key, rel(set.SVG))
		}
	} else if set.PNG != "" {
		if set.PNG, err = c.iconPath(key+".png", set.PNG); err != nil {
			return err
		}
	} else {
		if set.PNG, err = c.iconPath(key, "", "Icon"+suffix+".png"); err != nil {
			return err
		}
		if set.PNG == "" {
			if set.SVG, err = c.iconPath(key, "", "Icon"+suffix+".svg"); err != nil {
				return err
			}
		}
	}
	if set.TVOS, err = c.iconPath(key, set.TVOS, "AppIconTV"+suffix+".brandassets", "AppIconTV"+suffix+".png", "AppIconTV"+suffix+".svg"); err != nil {
		return err
	}
	switch ext := strings.ToLower(filepath.Ext(set.TVOS)); ext {
	case "", ".png", ".svg":
	case ".brandassets":
		if info, err := os.Stat(set.TVOS); err != nil || !info.IsDir() {
			return fmt.Errorf("%s.tvos: %s is not a .brandassets folder", key, rel(set.TVOS))
		}
	default:
		return fmt.Errorf("%s.tvos: %s is neither a .brandassets, a .png nor an .svg", key, rel(set.TVOS))
	}
	if set.WatchOS, err = c.iconPath(key, set.WatchOS, "AppIconWatch"+suffix+".icon", "AppIconWatch"+suffix+".png", "AppIconWatch"+suffix+".svg"); err != nil {
		return err
	}
	if ext := strings.ToLower(filepath.Ext(set.WatchOS)); set.WatchOS != "" && ext != ".icon" && ext != ".png" && ext != ".svg" {
		return fmt.Errorf("%s.watchos: %s is neither an .icon, a .png nor an .svg", key, rel(set.WatchOS))
	}
	if set.Windows, err = c.iconPath(key+".windows", set.Windows, "IconWindows"+suffix+".png", "IconWindows"+suffix+".svg"); err != nil {
		return err
	}
	if set.Linux, err = c.iconPath(key+".linux", set.Linux, "IconLinux"+suffix+".png", "IconLinux"+suffix+".svg"); err != nil {
		return err
	}
	if set.Android != nil {
		if set.Android.PNG != "" {
			if set.Android.PNG, err = c.iconPath(key+".android.png", set.Android.PNG); err != nil {
				return err
			}
		}
		adaptive := set.Android.Foreground != "" || set.Android.Background != "" || set.Android.Monochrome != ""
		if adaptive && (set.Android.Foreground == "" || set.Android.Background == "") {
			return fmt.Errorf("%s.android needs foreground and background", key)
		}
		if !adaptive {
			if set.Android.PNG == "" {
				return fmt.Errorf("%s.android needs png or foreground and background", key)
			}
			return nil
		}
		if strings.HasPrefix(set.Android.Background, "#") {
			rgba, err := hex.DecodeString(set.Android.Background[1:])
			if err != nil || len(rgba) != 3 && len(rgba) != 4 {
				return fmt.Errorf("%s.android.background: %q is not a #RRGGBB or #RRGGBBAA color", key, set.Android.Background)
			}
		} else {
			resolved := c.Resolve(set.Android.Background)
			if _, err := os.Stat(resolved); err != nil {
				return fmt.Errorf("%s.android.background: %w", key, err)
			}
			set.Android.Background = resolved
		}
		for name, path := range map[string]*string{"foreground": &set.Android.Foreground, "monochrome": &set.Android.Monochrome} {
			if *path == "" {
				continue
			}
			resolved := c.Resolve(*path)
			if _, err := os.Stat(resolved); err != nil {
				return fmt.Errorf("%s.android.%s: %w", key, name, err)
			}
			*path = resolved
		}
	}
	return nil
}

func (c *Config) iconPath(key, path string, defaults ...string) (string, error) {
	if path != "" {
		path = c.Resolve(path)
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		return path, nil
	}
	for _, name := range defaults {
		path := filepath.Join(c.Dir, assetsDir, name)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	return "", nil
}

func (c *Config) resolveInstallerFiles() error {
	for _, f := range []struct {
		key  string
		path *string
		exts []string
	}{
		{"macos.dmg_background", &c.MacOS.DMGBackground, []string{".png"}},
		{"macos.dmg_icon", &c.MacOS.DMGIcon, []string{".icns", ".png", ".svg"}},
		{"windows.installer_icon", &c.Windows.InstallerIcon, []string{".ico", ".png", ".svg"}},
		{"windows.uninstaller_icon", &c.Windows.UninstallerIcon, []string{".ico", ".png", ".svg"}},
	} {
		if *f.path == "" {
			continue
		}
		*f.path = c.Resolve(*f.path)
		if _, err := os.Stat(*f.path); err != nil {
			return fmt.Errorf("%s: %w", f.key, err)
		}
		if ext := strings.ToLower(filepath.Ext(*f.path)); !slices.Contains(f.exts, ext) {
			return fmt.Errorf("%s: %s is not %s", f.key, rel(*f.path), strings.Join(f.exts, " or "))
		}
	}
	return nil
}

func rel(path string) string {
	if wd, err := os.Getwd(); err == nil {
		if r, err := filepath.Rel(wd, path); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
	}
	return path
}

func parseRegistries(node *yaml.Node, dir string) ([]Registry, error) {
	if node == nil || node.IsZero() {
		return nil, nil
	}
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil, nil
	}
	if err := checkRegistryYAMLNode(node); err != nil {
		return nil, fmt.Errorf("nsgo.yaml: %w", err)
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("nsgo.yaml: line %d: registries must be a mapping of @name to an https URL or relative path", node.Line)
	}
	var out []Registry
	seen := make(map[string]int, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode, valNode := node.Content[i], node.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return nil, fmt.Errorf("nsgo.yaml: line %d: registry key must be a string", keyNode.Line)
		}
		key := keyNode.Value
		if !strings.HasPrefix(key, "@") {
			return nil, fmt.Errorf("nsgo.yaml: line %d: invalid registry key %q: must start with @", keyNode.Line, key)
		}
		name := key[1:]
		if name == "nsgo" {
			return nil, fmt.Errorf("nsgo.yaml: line %d: %q is reserved for NSGo's built-in index", keyNode.Line, key)
		}
		if !validRegistryName(name) {
			return nil, fmt.Errorf("nsgo.yaml: line %d: invalid registry key %q: name after @ must be 1 to 64 characters of [a-z0-9-], not starting or ending with '-'", keyNode.Line, key)
		}
		if prev, dup := seen[key]; dup {
			return nil, fmt.Errorf("nsgo.yaml: line %d: duplicate registry %q (first defined on line %d)", keyNode.Line, key, prev)
		}
		seen[key] = keyNode.Line

		if valNode.Kind != yaml.ScalarNode || valNode.Tag != "!!str" {
			return nil, fmt.Errorf("nsgo.yaml: line %d: registry %s value must be an https URL or relative path", valNode.Line, key)
		}
		raw := valNode.Value
		remoteURL, localPath, err := validateRegistryValue(raw, dir)
		if err != nil {
			return nil, fmt.Errorf("nsgo.yaml: line %d: registry %s: %w", valNode.Line, key, err)
		}
		out = append(out, Registry{
			Name: key,
			Raw:  raw,
			URL:  remoteURL,
			Path: localPath,
			Line: keyNode.Line,
		})
	}
	slices.SortFunc(out, func(a, b Registry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func checkRegistryYAMLNode(n *yaml.Node) error {
	if n == nil {
		return nil
	}
	if n.Anchor != "" {
		return fmt.Errorf("line %d: YAML anchors are not allowed", n.Line)
	}
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("line %d: YAML aliases are not allowed", n.Line)
	}
	if n.Tag == "!!merge" {
		return fmt.Errorf("line %d: YAML merge keys are not allowed", n.Line)
	}
	switch n.Kind {
	case yaml.ScalarNode:
		if containsForbiddenRune(n.Value) {
			return fmt.Errorf("line %d: string contains a control or Unicode format character", n.Line)
		}
	case yaml.MappingNode:
		seen := make(map[string]int, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Tag == "!!merge" || (k.Kind == yaml.ScalarNode && k.Value == "<<" && k.Style == 0) {
				return fmt.Errorf("line %d: YAML merge keys are not allowed", k.Line)
			}
			if err := checkRegistryYAMLNode(k); err != nil {
				return err
			}
			if k.Kind == yaml.ScalarNode {
				if prev, dup := seen[k.Value]; dup {
					return fmt.Errorf("line %d: duplicate key %q (first defined on line %d)", k.Line, k.Value, prev)
				}
				seen[k.Value] = k.Line
			}
			if err := checkRegistryYAMLNode(v); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range n.Content {
		if err := checkRegistryYAMLNode(child); err != nil {
			return err
		}
	}
	return nil
}

func containsForbiddenRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}

func validRegistryName(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func validateRegistryValue(raw, dir string) (remoteURL, localPath string, err error) {
	if strings.TrimSpace(raw) == "" {
		return "", "", errors.New("value must not be empty")
	}
	if strings.TrimSpace(raw) != raw {
		return "", "", errors.New("value must not have leading or trailing whitespace")
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", "", fmt.Errorf("invalid URL: %w", err)
		}
		switch u.Scheme {
		case "https":
		case "http":
			if !isLoopbackHost(u.Hostname()) {
				return "", "", errors.New("URL must use https (http is allowed only for a loopback host)")
			}
		default:
			return "", "", fmt.Errorf("unsupported URL scheme %q; use https", u.Scheme)
		}
		if u.Hostname() == "" {
			return "", "", errors.New("URL must include a host")
		}
		if u.User != nil {
			return "", "", errors.New("URL must not include user credentials")
		}
		if u.RawQuery != "" || u.ForceQuery {
			return "", "", errors.New("URL must not include a query string")
		}
		if u.Fragment != "" || strings.Contains(raw, "#") {
			return "", "", errors.New("URL must not include a fragment")
		}
		return raw, "", nil
	}
	if u, parseErr := url.Parse(raw); parseErr == nil && u.Scheme != "" {
		return "", "", fmt.Errorf("unsupported URL scheme %q; use https or a path relative to nsgo.yaml", u.Scheme)
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") || filepath.VolumeName(raw) != "" {
		return "", "", errors.New("local registry path must be relative to nsgo.yaml")
	}
	if strings.Contains(raw, "\\") {
		return "", "", errors.New("local registry path must use forward slashes")
	}
	clean := filepath.Clean(filepath.FromSlash(raw))
	if clean == "." || clean == ".." {
		return "", "", errors.New("local registry path must name a file")
	}
	return "", filepath.Join(dir, clean), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// subpackageName is a subpackage's name in nsgo.yaml's miniprogram.subpackages or minigame.subpackages, which names its folder and its manifest entry.
var subpackageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// reservedSubpackage is the subpackage the build puts the module in.
const reservedSubpackage = "nsgo-app"

// validateSubpackages refuses miniprogram.subpackages or minigame.subpackages whose names are not valid or repeat, whose resources are empty, outside resources/ or not valid patterns, and two subpackages that name the same files where that shows without the files: the same path, one path in another's folder, or a pattern that takes another's path. The build refuses a file two patterns take when it lays the files out.
func validateSubpackages(key string, subs []Subpackage) error {
	type owned struct{ sub, pattern string }
	var all []owned
	names := map[string]string{}
	for i, s := range subs {
		if !subpackageName.MatchString(s.Name) {
			return fmt.Errorf("%s[%d]: name %q must be letters, digits, _ and -, starting with a letter or digit, at most 64 characters", key, i, s.Name)
		}
		if strings.EqualFold(s.Name, reservedSubpackage) {
			return fmt.Errorf("%s[%d]: name %q is the module's own subpackage", key, i, s.Name)
		}
		// Folder names may not differ only in case: macOS and Windows file systems would merge them.
		if prev, ok := names[strings.ToLower(s.Name)]; ok {
			return fmt.Errorf("%s: %q and %q name the same subpackage", key, prev, s.Name)
		}
		names[strings.ToLower(s.Name)] = s.Name
		if len(s.Resources) == 0 {
			return fmt.Errorf("%s %s: resources is empty; list the files, folders or patterns under resources/ it holds", key, s.Name)
		}
		seen := map[string]bool{}
		for _, entry := range s.Resources {
			pattern := strings.TrimSuffix(entry, "/")
			if pattern == "." || pattern == "" || !fs.ValidPath(pattern) || strings.ContainsAny(pattern, "\\:\x00\r\n") {
				return fmt.Errorf("%s %s: resources entry %q must be a path under resources/ with forward slashes, without .. or a leading /", key, s.Name, entry)
			}
			if _, err := path.Match(pattern, ""); err != nil {
				return fmt.Errorf("%s %s: resources entry %q is not a valid pattern: %v", key, s.Name, entry, err)
			}
			if seen[pattern] {
				return fmt.Errorf("%s %s: resources lists %q twice", key, s.Name, entry)
			}
			seen[pattern] = true
			all = append(all, owned{s.Name, pattern})
		}
	}
	for i, a := range all {
		for _, b := range all[i+1:] {
			if a.sub == b.sub {
				continue
			}
			if subpackagePatternsOverlap(a.pattern, b.pattern) || subpackagePatternsOverlap(b.pattern, a.pattern) {
				return fmt.Errorf("%s: %s's %q and %s's %q take the same files; a resource goes in one subpackage", key, a.sub, a.pattern, b.sub, b.pattern)
			}
		}
	}
	return nil
}

// subpackagePatternsOverlap reports whether a takes b's files where that shows from the patterns alone: b is a path a takes, or a is a path in folder b. Two patterns that both take some file show only against the files.
func subpackagePatternsOverlap(a, b string) bool {
	if !hasSubpackageGlob(b) && MatchSubpackageResource(a, b) {
		return true
	}
	return !hasSubpackageGlob(b) && strings.HasPrefix(a, b+"/")
}

func hasSubpackageGlob(s string) bool { return strings.ContainsAny(s, "*?[") }

func (c *Config) validateWasm() error {
	switch c.Wasm.Split {
	case "", "auto", "always", "off":
	default:
		return fmt.Errorf("wasm.split is %q; use auto, always or off", c.Wasm.Split)
	}
	switch c.Wasm.Mode {
	case "", "shared", "memregs", "data":
	default:
		return fmt.Errorf("wasm.mode is %q; use shared, memregs or data", c.Wasm.Mode)
	}
	if c.Wasm.MaxChunkBytes < 0 {
		return fmt.Errorf("wasm.max_chunk_bytes (%d) must be non-negative", c.Wasm.MaxChunkBytes)
	}
	if c.Wasm.MaxChunkBytes > 0 && c.Wasm.MaxChunkBytes < 64<<10 {
		return fmt.Errorf("wasm.max_chunk_bytes (%d) must be at least 65536 bytes", c.Wasm.MaxChunkBytes)
	}
	seen := map[string]string{}
	for i, ch := range c.Wasm.Chunks {
		if !subpackageName.MatchString(ch.Name) {
			return fmt.Errorf("wasm.chunks[%d]: name %q must be letters, digits, _ and -, starting with a letter or digit, at most 64 characters", i, ch.Name)
		}
		lower := strings.ToLower(ch.Name)
		if prev, ok := seen[lower]; ok {
			return fmt.Errorf("wasm.chunks: %q and %q name the same chunk", prev, ch.Name)
		}
		seen[lower] = ch.Name
		if len(ch.Packages) == 0 && len(ch.Symbols) == 0 {
			return fmt.Errorf("wasm.chunks %s: list at least one entry in packages or symbols", ch.Name)
		}
		for _, p := range ch.Packages {
			if strings.TrimSpace(p) == "" {
				return fmt.Errorf("wasm.chunks %s: packages contains an empty entry", ch.Name)
			}
		}
		for _, s := range ch.Symbols {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("wasm.chunks %s: symbols contains an empty entry", ch.Name)
			}
		}
		if ch.Subpackage != "" && !subpackageName.MatchString(ch.Subpackage) {
			return fmt.Errorf("wasm.chunks %s: subpackage %q is not a valid subpackage name", ch.Name, ch.Subpackage)
		}
	}
	return nil
}

var steamDepotTargets = []string{
	"macos_universal", "macos_arm64", "macos_x64",
	"windows_x64", "windows_arm64",
	"linux_x64", "linux_arm64",
}

func (c *Config) validateSteam() error {
	if len(c.Steam.Depots) == 0 {
		return nil
	}
	byDepot := make(map[uint32]string, len(c.Steam.Depots))
	for _, target := range slices.Sorted(maps.Keys(c.Steam.Depots)) {
		if !slices.Contains(steamDepotTargets, target) {
			return fmt.Errorf("steam.depots.%s: %q is not a desktop target; use %s", target, target, strings.Join(steamDepotTargets, ", "))
		}
		id := c.Steam.Depots[target]
		if id == 0 {
			return fmt.Errorf("steam.depots.%s: depot ID must be positive", target)
		}
		if prev, dup := byDepot[id]; dup {
			return fmt.Errorf("steam.depots: %s and %s both use depot %d", prev, target, id)
		}
		byDepot[id] = target
	}
	return nil
}

const (
	androidRuntimeMinSDK    = 28
	androidDefaultTargetSDK = 36
	harmonyRuntimeMinSDK    = 20
	harmonyTargetSDK        = 26
)

// HarmonyOrientations are the values harmonyos.orientation takes: HarmonyOS's own for module.json5's abilities[].orientation.
var HarmonyOrientations = []string{
	"unspecified",
	"landscape",
	"portrait",
	"follow_recent",
	"landscape_inverted",
	"portrait_inverted",
	"auto_rotation",
	"auto_rotation_landscape",
	"auto_rotation_portrait",
	"auto_rotation_restricted",
	"auto_rotation_landscape_restricted",
	"auto_rotation_portrait_restricted",
	"locked",
	"auto_rotation_unspecified",
	"follow_desktop",
}

// androidChannelName is a valid channel key in nsgo.yaml's android.channels.
var androidChannelName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// AndroidPushUnifiedPush is the value android.push takes.
const AndroidPushUnifiedPush = "unifiedpush"

// AndroidScreenOrientations are the values android.screen_orientation takes: Android's own for <activity android:screenOrientation>.
var AndroidScreenOrientations = []string{
	"unspecified", "behind", "landscape", "portrait", "reverseLandscape", "reversePortrait",
	"sensorLandscape", "sensorPortrait", "userLandscape", "userPortrait", "sensor", "fullSensor",
	"nosensor", "user", "fullUser", "locked",
}

// androidTargetSDK is the targetSdkVersion the app's packages declare.
func (c *Config) androidTargetSDK() int {
	if c.Android.TargetSDK > 0 {
		return c.Android.TargetSDK
	}
	return androidDefaultTargetSDK
}

// validateAndroid checks android.min_sdk and android.screen_orientation.
func (c *Config) validateAndroid() error {
	a := c.Android
	if a.TargetSDK < 0 {
		return fmt.Errorf("android.target_sdk: must be positive")
	}
	if a.MinSDK < 0 || (a.MinSDK > 0 && a.MinSDK < androidRuntimeMinSDK) {
		return fmt.Errorf("android.min_sdk: %d is below the Android runtime floor %d", a.MinSDK, androidRuntimeMinSDK)
	}
	if target := c.androidTargetSDK(); a.MinSDK > target {
		return fmt.Errorf("android.min_sdk: %d exceeds target_sdk %d; set android.target_sdk to %d or higher", a.MinSDK, target, a.MinSDK)
	}
	if a.ScreenOrientation != "" && !slices.Contains(AndroidScreenOrientations, a.ScreenOrientation) {
		return fmt.Errorf("android.screen_orientation: %q is not one of %s", a.ScreenOrientation, strings.Join(AndroidScreenOrientations, ", "))
	}
	if a.Push != "" && a.Push != AndroidPushUnifiedPush {
		return fmt.Errorf("android.push: %q is not %s", a.Push, AndroidPushUnifiedPush)
	}
	if f := a.FCM; f.Enabled() {
		if a.Push != AndroidPushUnifiedPush {
			return fmt.Errorf("android.fcm: needs android.push: %s", AndroidPushUnifiedPush)
		}
		key, err := base64.RawURLEncoding.Strict().DecodeString(f.VAPID)
		if _, keyErr := ecdh.P256().NewPublicKey(key); err != nil || keyErr != nil || strings.ContainsAny(f.VAPID, "\r\n") {
			return errors.New("android.fcm.vapid: expected an uncompressed P-256 public key in unpadded base64url")
		}
		if u, err := url.Parse(f.Endpoint); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || !strings.HasSuffix(f.Endpoint, "/") || strings.ContainsAny(f.Endpoint, "?#") {
			return fmt.Errorf("android.fcm.endpoint: %q is not an https URL ending in /", f.Endpoint)
		}
	}
	return nil
}

// validateHarmony checks harmonyos.min_sdk and harmonyos.orientation.
func (c *Config) validateHarmony() error {
	h := c.Harmonyos
	if h.MinSDK < 0 || (h.MinSDK > 0 && h.MinSDK < harmonyRuntimeMinSDK) {
		return fmt.Errorf("harmonyos.min_sdk: %d is below the HarmonyOS runtime floor %d", h.MinSDK, harmonyRuntimeMinSDK)
	}
	if h.MinSDK > harmonyTargetSDK {
		return fmt.Errorf("harmonyos.min_sdk: %d exceeds the HarmonyOS target SDK %d", h.MinSDK, harmonyTargetSDK)
	}
	if h.Orientation != "" && !slices.Contains(HarmonyOrientations, h.Orientation) {
		return fmt.Errorf("harmonyos.orientation: %q is not one of %s", h.Orientation, strings.Join(HarmonyOrientations, ", "))
	}
	return nil
}

// validateAndroidChannels checks android.channels names and per-channel overrides.
func (c *Config) validateAndroidChannels() error {
	if len(c.Android.Channels) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.Android.Channels))
	for name := range c.Android.Channels {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if !androidChannelName.MatchString(name) {
			return fmt.Errorf("android.channels.%s: channel name must be lowercase letters, digits, _ and -, starting with a letter or digit, at most 64 characters", name)
		}
		if name == "all" {
			return fmt.Errorf("android.channels.all: %q is reserved for selecting every configured channel", name)
		}
		ch := c.Android.Channels[name]
		if ch.MinSDK < 0 || (ch.MinSDK > 0 && ch.MinSDK < androidRuntimeMinSDK) {
			return fmt.Errorf("android.channels.%s.min_sdk: %d is below the Android runtime floor %d", name, ch.MinSDK, androidRuntimeMinSDK)
		}
		if ch.MinSDK > 0 && ch.MinSDK < c.Android.MinSDK {
			return fmt.Errorf("android.channels.%s.min_sdk: %d is below android.min_sdk %d, which a channel may only raise", name, ch.MinSDK, c.Android.MinSDK)
		}
		if ch.TargetSDK < 0 {
			return fmt.Errorf("android.channels.%s.target_sdk: must be positive", name)
		}
		effectiveTarget := c.androidTargetSDK()
		if ch.TargetSDK > 0 {
			effectiveTarget = ch.TargetSDK
		}
		if floor := max(ch.MinSDK, c.Android.MinSDK); floor > effectiveTarget {
			return fmt.Errorf("android.channels.%s: min_sdk %d exceeds target_sdk %d", name, floor, effectiveTarget)
		}
		for _, entry := range ch.ExcludeResources {
			trimmed := strings.TrimSuffix(entry, "/")
			if trimmed == "" || trimmed == "." || !fs.ValidPath(trimmed) || strings.ContainsAny(trimmed, "\\:\x00\r\n") {
				return fmt.Errorf("android.channels.%s.exclude_resources: %q must be a relative path under resources/ with forward slashes", name, entry)
			}
		}
		if strings.ContainsAny(ch.AppID, "\x00\r\n") {
			return fmt.Errorf("android.channels.%s.app_id: contains a NUL or line break", name)
		}
	}
	return nil
}

func (c *Config) validateTestFlight() error {
	tf := &c.Apple.TestFlight
	seenGroups := make(map[string]bool, len(tf.Groups))
	for i, raw := range tf.Groups {
		g := strings.TrimSpace(raw)
		if g == "" {
			return fmt.Errorf("apple.testflight.groups[%d] must not be empty", i)
		}
		key := strings.ToLower(g)
		if seenGroups[key] {
			return fmt.Errorf("apple.testflight.groups repeats %q", g)
		}
		seenGroups[key] = true
		tf.Groups[i] = g
	}
	seenTesters := make(map[string]bool, len(tf.Testers))
	for i, raw := range tf.Testers {
		email := strings.TrimSpace(raw)
		if !validSimpleEmail(email) {
			return fmt.Errorf("apple.testflight.testers[%d]: %q is not a valid email address", i, raw)
		}
		key := strings.ToLower(email)
		if seenTesters[key] {
			return fmt.Errorf("apple.testflight.testers repeats %q", email)
		}
		seenTesters[key] = true
		tf.Testers[i] = email
	}
	if tf.File != "" {
		tf.File = c.Resolve(strings.TrimSpace(tf.File))
	}
	if tf.FeedbackEmail != "" {
		tf.FeedbackEmail = strings.TrimSpace(tf.FeedbackEmail)
		if !validSimpleEmail(tf.FeedbackEmail) {
			return fmt.Errorf("apple.testflight.feedback_email: %q is not a valid email address", tf.FeedbackEmail)
		}
	}
	if tf.Review.ContactEmail != "" {
		tf.Review.ContactEmail = strings.TrimSpace(tf.Review.ContactEmail)
		if !validSimpleEmail(tf.Review.ContactEmail) {
			return fmt.Errorf("apple.testflight.review.contact_email: %q is not a valid email address", tf.Review.ContactEmail)
		}
	}
	return nil
}

func validSimpleEmail(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	local, domain, ok := strings.Cut(s, "@")
	return ok && local != "" && domain != "" && strings.Contains(domain, ".") && !strings.Contains(domain, "@")
}

func (c *Config) validateStoreVitals() error {
	v := c.Store.Vitals
	for _, rate := range []struct {
		name  string
		value *float64
	}{
		{"store.vitals.crash_rate", v.CrashRate},
		{"store.vitals.anr_rate", v.ANRRate},
	} {
		if rate.value == nil {
			continue
		}
		f := *rate.value
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f >= 1 {
			return fmt.Errorf("%s must be a fraction in [0, 1) (e.g. 0.02 for 2%%)", rate.name)
		}
	}
	if v.MaxCrashes != nil && *v.MaxCrashes < 0 {
		return errors.New("store.vitals.max_crashes must be zero or positive")
	}
	if v.MaxRegressions != nil && *v.MaxRegressions < 0 {
		return errors.New("store.vitals.max_regressions must be zero or positive")
	}
	return nil
}
