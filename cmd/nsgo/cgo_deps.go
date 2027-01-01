package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// cgoDepCheck inspects packaged executables built with cgo and refuses
// undeclared non-system shared libraries so missing-DLL and missing-library
// failures surface at package time rather than on users' machines.
type cgoDepCheck struct {
	target       string
	declared     []string
	bundled      []string
	linuxDepends linuxDeps
	fromPackage  bool
}

// shouldCheckCgoDeps reports whether a release build for target has cgo enabled
// and should verify its binaries' dynamic library dependencies.
func (p *project) shouldCheckCgoDeps(target string) bool {
	return p != nil && p.Release && !p.devClient && !p.testBinary && p.targetCgoEnabled(target)
}

func (p *project) declaredNativeNames(target string) []string {
	nt := nativeTarget(target)
	if p == nil || nt == "" {
		return nil
	}
	libs := p.nativeLibraries[nt]
	if len(libs) == 0 {
		return nil
	}
	names := make([]string, 0, len(libs))
	for _, lib := range libs {
		names = append(names, lib.Name)
	}
	return names
}

func readDirEntryNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (p *project) checkBuiltDesktopCgoDeps(target, dir string, bins ...string) error {
	if !p.shouldCheckCgoDeps(target) {
		return nil
	}
	check := cgoDepCheck{
		target:   target,
		declared: p.declaredNativeNames(target),
		bundled:  readDirEntryNames(dir),
	}
	sys, arch := desktopTargetSystemArch(target)
	if sys == "linux" {
		check.linuxDepends, _ = p.linuxRequirements(goArch(arch))
	}
	for _, bin := range bins {
		if bin == "" {
			continue
		}
		if err := check.checkBinaryFile(bin); err != nil {
			return err
		}
	}
	return nil
}

func (p *project) checkBuiltMacCgoDeps(target, app string) error {
	if !p.shouldCheckCgoDeps(target) {
		return nil
	}
	check := cgoDepCheck{
		target:   target,
		declared: p.declaredNativeNames(target),
		bundled:  readDirEntryNames(filepath.Join(app, "Contents", "Frameworks")),
	}
	bins := append([]string{filepath.Join(app, "Contents", "MacOS", p.Name)}, p.commandFiles(filepath.Join(app, "Contents", "MacOS"), target)...)
	if plugins, err := filepath.Glob(filepath.Join(app, "Contents", "PlugIns", "*.appex", "Contents", "MacOS", "*")); err == nil {
		bins = append(bins, plugins...)
	}
	for _, bin := range bins {
		if err := check.checkBinaryFile(bin); err != nil {
			return err
		}
	}
	return nil
}

func (p *project) checkBuiltIOSCgoDeps(target, app string) error {
	if !p.shouldCheckCgoDeps(target) {
		return nil
	}
	check := cgoDepCheck{
		target:   target,
		declared: p.declaredNativeNames(target),
		bundled:  readDirEntryNames(filepath.Join(app, "Frameworks")),
	}
	return check.checkBinaryFile(filepath.Join(app, p.Name))
}

func (p *project) checkBuiltAndroidCgoDeps(target string, app []byte, bundled []string) error {
	if !p.shouldCheckCgoDeps(target) {
		return nil
	}
	check := cgoDepCheck{
		target:  target,
		bundled: bundled,
	}
	return check.checkELFBytes("libnsgo.so", app)
}

func checkPackageWindowsCgoDeps(fromDir, target, exe string, extraBins []string) error {
	check := cgoDepCheck{
		target:      target,
		bundled:     readDirEntryNames(fromDir),
		fromPackage: true,
	}
	bins := append([]string{filepath.Join(fromDir, exe)}, extraBins...)
	for _, bin := range bins {
		if err := check.checkOptionalPEFile(bin); err != nil {
			return err
		}
	}
	return nil
}

func checkPackageMacCgoDeps(fromDir, target string) error {
	check := cgoDepCheck{
		target:      target,
		bundled:     readDirEntryNames(filepath.Join(fromDir, "Contents", "Frameworks")),
		fromPackage: true,
	}
	macosDir := filepath.Join(fromDir, "Contents", "MacOS")
	entries, err := os.ReadDir(macosDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			bin := filepath.Join(macosDir, e.Name())
			if err := check.checkOptionalMachOFile(bin); err != nil {
				return err
			}
		}
	}
	if plugins, err := filepath.Glob(filepath.Join(fromDir, "Contents", "PlugIns", "*.appex", "Contents", "MacOS", "*")); err == nil {
		for _, bin := range plugins {
			if err := check.checkOptionalMachOFile(bin); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkPackageAndroidCgoDeps(app []byte, exe, target string, bundled []string) error {
	check := cgoDepCheck{
		target:      target,
		bundled:     bundled,
		fromPackage: true,
	}
	return check.checkELFBytes(exe, app)
}

func desktopTargetSystemArch(target string) (system, arch string) {
	t := strings.TrimPrefix(target, "tui_")
	system, arch, _ = strings.Cut(t, "_")
	return system, arch
}

func (c cgoDepCheck) checkBinaryFile(bin string) error {
	sys, _ := desktopTargetSystemArch(c.target)
	switch sys {
	case "windows":
		f, err := pe.Open(bin)
		if err != nil {
			return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
		}
		defer f.Close()
		libs, err := peImportedLibraries(f)
		if err != nil {
			return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
		}
		return c.checkWindowsLibs(filepath.Base(bin), libs)
	case "linux", "android":
		f, err := elf.Open(bin)
		if err != nil {
			return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
		}
		defer f.Close()
		libs, err := elfImportedLibraries(f)
		if err != nil {
			return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
		}
		return c.checkELFLibs(filepath.Base(bin), libs)
	case "macos", "ios", "tvos":
		slicesDeps, err := machoImportedLibraries(bin)
		if err != nil {
			return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
		}
		return c.checkMachOSlices(filepath.Base(bin), slicesDeps)
	}
	return nil
}

func (c cgoDepCheck) checkOptionalPEFile(bin string) error {
	f, err := pe.Open(bin)
	if err != nil {
		// Skip missing files (handled by installer validation) and non-PE
		// placeholders used by unit tests.
		return nil
	}
	defer f.Close()
	libs, err := peImportedLibraries(f)
	if err != nil {
		return fmt.Errorf("inspect %s dynamic dependencies: %w", filepath.Base(bin), err)
	}
	return c.checkWindowsLibs(filepath.Base(bin), libs)
}

func (c cgoDepCheck) checkOptionalMachOFile(bin string) error {
	slicesDeps, err := machoImportedLibraries(bin)
	if err != nil {
		// Skip non-Mach-O files (e.g. shell wrappers or test placeholders).
		return nil
	}
	return c.checkMachOSlices(filepath.Base(bin), slicesDeps)
}

func (c cgoDepCheck) checkELFBytes(name string, data []byte) error {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("inspect %s dynamic dependencies: %w", name, err)
	}
	defer f.Close()
	libs, err := elfImportedLibraries(f)
	if err != nil {
		return fmt.Errorf("inspect %s dynamic dependencies: %w", name, err)
	}
	return c.checkELFLibs(name, libs)
}

// peImportedLibraries parses the PE Import Directory Table directly because
// Go's standard library pe.File.ImportedLibraries is an unimplemented stub.
func peImportedLibraries(f *pe.File) ([]string, error) {
	if f == nil || f.OptionalHeader == nil {
		return nil, nil
	}
	var (
		ddLen uint32
		idd   pe.DataDirectory
	)
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		ddLen = oh.NumberOfRvaAndSizes
		if ddLen > pe.IMAGE_DIRECTORY_ENTRY_IMPORT {
			idd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT]
		}
	case *pe.OptionalHeader32:
		ddLen = oh.NumberOfRvaAndSizes
		if ddLen > pe.IMAGE_DIRECTORY_ENTRY_IMPORT {
			idd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT]
		}
	default:
		return nil, nil
	}
	if ddLen <= pe.IMAGE_DIRECTORY_ENTRY_IMPORT || idd.VirtualAddress == 0 {
		return nil, nil
	}
	secCache := make(map[*pe.Section][]byte, len(f.Sections))
	readRVA := func(rva uint32) ([]byte, error) {
		for _, s := range f.Sections {
			if s.Size == 0 {
				continue
			}
			span := max(s.VirtualSize, s.Size)
			if s.VirtualAddress <= rva && rva-s.VirtualAddress < span {
				data, ok := secCache[s]
				if !ok {
					var err error
					data, err = s.Data()
					if err != nil {
						return nil, err
					}
					secCache[s] = data
				}
				off := rva - s.VirtualAddress
				if off >= uint32(len(data)) {
					return nil, nil
				}
				return data[off:], nil
			}
		}
		return nil, nil
	}
	d, err := readRVA(idd.VirtualAddress)
	if err != nil || len(d) == 0 {
		return nil, err
	}
	if idd.Size > 0 && uint64(idd.Size) < uint64(len(d)) {
		d = d[:idd.Size]
	}
	var libs []string
	seen := map[string]bool{}
	for len(d) >= 20 {
		origFirstThunk := binary.LittleEndian.Uint32(d[0:4])
		timeDateStamp := binary.LittleEndian.Uint32(d[4:8])
		forwarderChain := binary.LittleEndian.Uint32(d[8:12])
		nameRVA := binary.LittleEndian.Uint32(d[12:16])
		firstThunk := binary.LittleEndian.Uint32(d[16:20])
		d = d[20:]
		if origFirstThunk == 0 && timeDateStamp == 0 && forwarderChain == 0 && nameRVA == 0 && firstThunk == 0 {
			break
		}
		if nameRVA == 0 {
			continue
		}
		raw, err := readRVA(nameRVA)
		if err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			continue
		}
		end := bytes.IndexByte(raw, 0)
		if end < 0 {
			end = len(raw)
		}
		name := string(raw[:end])
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			libs = append(libs, name)
		}
	}
	return libs, nil
}

func elfImportedLibraries(f *elf.File) ([]string, error) {
	needed, err := f.ImportedLibraries()
	if err != nil {
		return nil, err
	}
	var libs []string
	seen := map[string]bool{}
	for _, lib := range needed {
		if lib != "" && !seen[lib] {
			seen[lib] = true
			libs = append(libs, lib)
		}
	}
	return libs, nil
}

type machoSliceDeps struct {
	libs   []string
	rpaths []string
}

func machoImportedLibraries(bin string) ([]machoSliceDeps, error) {
	if fat, err := macho.OpenFat(bin); err == nil {
		defer fat.Close()
		out := make([]machoSliceDeps, 0, len(fat.Arches))
		for _, a := range fat.Arches {
			out = append(out, extractMachOSliceDeps(a.File))
		}
		return out, nil
	} else if !errors.Is(err, macho.ErrNotFat) {
		// Fall through to macho.Open unless the file couldn't be opened at all.
		if _, statErr := os.Stat(bin); statErr != nil {
			return nil, statErr
		}
	}
	f, err := macho.Open(bin)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return []machoSliceDeps{extractMachOSliceDeps(f)}, nil
}

func extractMachOSliceDeps(f *macho.File) machoSliceDeps {
	var out machoSliceDeps
	seenLib := map[string]bool{}
	for _, load := range f.Loads {
		raw := load.Raw()
		if len(raw) < 8 {
			continue
		}
		switch f.ByteOrder.Uint32(raw) {
		case machoLoadDylib, machoReexportDylib, machoLoadUpwardDylib, machoLazyLoadDylib:
			// LC_LOAD_WEAK_DYLIB is intentionally skipped: weak loads are optional at launch.
			name := loadString(f.ByteOrder, raw, 24)
			if name != "" && !seenLib[name] {
				seenLib[name] = true
				out.libs = append(out.libs, name)
			}
		case machoRpath:
			if r := loadString(f.ByteOrder, raw, 12); r != "" {
				out.rpaths = append(out.rpaths, r)
			}
		}
	}
	return out
}

func (c cgoDepCheck) checkWindowsLibs(binName string, libs []string) error {
	var missing []string
	for _, lib := range libs {
		if isWindowsSystemDLL(lib) {
			continue
		}
		if containsFold(c.declared, lib) || containsFold(c.bundled, lib) {
			continue
		}
		missing = append(missing, lib)
	}
	if len(missing) == 0 {
		return nil
	}
	slices.SortFunc(missing, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if c.fromPackage {
		return fmt.Errorf("%s links non-system shared %s, which %s not in -from; link %s statically, place %s beside the executable in -from, or declare %s in %s",
			binName, formatLibList(missing), isAre(len(missing)), itThem(len(missing)), itThem(len(missing)), itThem(len(missing)), nativeManifestName)
	}
	return fmt.Errorf("%s links undeclared non-system shared %s; link %s statically or declare %s in %s",
		binName, formatLibList(missing), itThem(len(missing)), itThem(len(missing)), nativeManifestName)
}

func (c cgoDepCheck) checkELFLibs(binName string, libs []string) error {
	sys, _ := desktopTargetSystemArch(c.target)
	var missing []string
	for _, lib := range libs {
		base := path.Base(lib)
		if sys == "android" {
			if isAndroidSystemLib(base) {
				continue
			}
		} else {
			if isLinuxSystemLib(base) {
				continue
			}
		}
		if slices.Contains(c.declared, lib) || slices.Contains(c.declared, base) ||
			slices.Contains(c.bundled, lib) || slices.Contains(c.bundled, base) {
			continue
		}
		if sys == "linux" && linuxDependsDeclares(c.linuxDepends, base) {
			continue
		}
		missing = append(missing, lib)
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	if sys == "android" {
		if c.fromPackage {
			return fmt.Errorf("%s links non-system shared %s, which %s not in -from; link %s statically or place %s in -from",
				binName, formatLibList(missing), isAre(len(missing)), itThem(len(missing)), itThem(len(missing)))
		}
		return fmt.Errorf("%s links non-system shared %s; link %s statically or package %s with nsgo package -from",
			binName, formatLibList(missing), itThem(len(missing)), itThem(len(missing)))
	}
	return fmt.Errorf("%s links undeclared non-system shared %s; link %s statically or declare %s in %s (with Linux packages under linux)",
		binName, formatLibList(missing), itThem(len(missing)), itThem(len(missing)), nativeManifestName)
}

func (c cgoDepCheck) checkMachOSlices(binName string, sliceDeps []machoSliceDeps) error {
	var (
		missing         []string
		absoluteBundled []string
	)
	seenMissing := map[string]bool{}
	seenAbs := map[string]bool{}
	for _, sd := range sliceDeps {
		for _, dep := range sd.libs {
			if isAppleSystemLib(dep, sd.rpaths) {
				continue
			}
			item := machoBundleItem(dep)
			known := slices.Contains(c.declared, item) || slices.Contains(c.bundled, item)
			if isMachORelative(dep) {
				if known {
					continue
				}
				if !seenMissing[dep] {
					seenMissing[dep] = true
					missing = append(missing, dep)
				}
				continue
			}
			if known {
				if !seenAbs[dep] {
					seenAbs[dep] = true
					absoluteBundled = append(absoluteBundled, dep)
				}
				continue
			}
			if !seenMissing[dep] {
				seenMissing[dep] = true
				missing = append(missing, dep)
			}
		}
	}
	if len(missing) == 0 && len(absoluteBundled) == 0 {
		return nil
	}
	slices.Sort(missing)
	slices.Sort(absoluteBundled)
	sys, _ := desktopTargetSystemArch(c.target)
	if len(missing) > 0 {
		switch {
		case c.fromPackage:
			return fmt.Errorf("%s links non-system shared %s, which %s not bundled in Contents/Frameworks; link %s statically or bundle %s in Contents/Frameworks with an @rpath/ or @executable_path/ install name",
				binName, formatLibList(missing), isAre(len(missing)), itThem(len(missing)), itThem(len(missing)))
		case sys == "ios" || sys == "tvos":
			return fmt.Errorf("%s links undeclared non-system shared %s; link %s statically or declare a framework in %s",
				binName, formatLibList(missing), itThem(len(missing)), nativeManifestName)
		default:
			return fmt.Errorf("%s links undeclared non-system shared %s; link %s statically or declare %s in %s (with an @rpath/ or @executable_path/ install name)",
				binName, formatLibList(missing), itThem(len(missing)), itThem(len(missing)), nativeManifestName)
		}
	}
	return fmt.Errorf("%s links non-system shared %s by absolute path; set an @rpath/ or @executable_path/ install name so %s load%s from the app bundle, or link %s statically",
		binName, formatLibList(absoluteBundled), itThey(len(absoluteBundled)), singularS(len(absoluteBundled)), itThem(len(absoluteBundled)))
}

func formatLibList(libs []string) string {
	if len(libs) == 1 {
		return "library " + libs[0]
	}
	return "libraries: " + strings.Join(libs, ", ")
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func itThem(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func itThey(n int) string {
	if n == 1 {
		return "it"
	}
	return "they"
}

func singularS(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

func containsFold(list []string, target string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, target) })
}

func isMachORelative(dep string) bool {
	return strings.HasPrefix(dep, "@rpath/") ||
		strings.HasPrefix(dep, "@executable_path/") ||
		strings.HasPrefix(dep, "@loader_path/")
}

// machoBundleItem returns the bundle item name (a "<Name>.framework" directory
// or a dylib filename) referenced by a Mach-O load command path.
func machoBundleItem(dep string) string {
	for part := range strings.SplitSeq(dep, "/") {
		if strings.HasSuffix(part, ".framework") {
			return part
		}
	}
	return path.Base(dep)
}

func isAppleSystemLib(dep string, rpaths []string) bool {
	if strings.HasPrefix(dep, "/usr/lib/") || strings.HasPrefix(dep, "/System/Library/") {
		return true
	}
	if strings.HasPrefix(dep, "@rpath/libswift") && strings.HasSuffix(dep, ".dylib") {
		return slices.ContainsFunc(rpaths, func(r string) bool {
			return strings.TrimSuffix(r, "/") == "/usr/lib/swift"
		})
	}
	return false
}

// isWindowsSystemDLL reports whether name is a standard Windows OS DLL (or
// Windows API Set forwarder) present on Windows 10/11 installations. MinGW
// runtime DLLs (libstdc++-6.dll, libgcc_s_seh-1.dll, libwinpthread-1.dll) and
// Visual C++ redistributable DLLs (vcruntime140.dll, msvcp140.dll) are
// deliberately excluded.
func isWindowsSystemDLL(name string) bool {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "api-ms-win-") || strings.HasPrefix(lower, "ext-ms-win-") {
		return true
	}
	return windowsSystemDLLs[lower]
}

var windowsSystemDLLs = map[string]bool{
	"activeds.dll":         true,
	"advapi32.dll":         true,
	"authz.dll":            true,
	"avrt.dll":             true,
	"bcrypt.dll":           true,
	"bcryptprimitives.dll": true,
	"bluetoothapis.dll":    true,
	"bthprops.cpl":         true,
	"cabinet.dll":          true,
	"cfgmgr32.dll":         true,
	"clbcatq.dll":          true,
	"combase.dll":          true,
	"comctl32.dll":         true,
	"comdlg32.dll":         true,
	"coremessaging.dll":    true,
	"credui.dll":           true,
	"crypt32.dll":          true,
	"cryptui.dll":          true,
	"d2d1.dll":             true,
	"d3d10.dll":            true,
	"d3d11.dll":            true,
	"d3d12.dll":            true,
	"d3d9.dll":             true,
	"d3dcompiler_47.dll":   true,
	"dbghelp.dll":          true,
	"dcomp.dll":            true,
	"dinput8.dll":          true,
	"dnsapi.dll":           true,
	"dpapi.dll":            true,
	"dsound.dll":           true,
	"dwmapi.dll":           true,
	"dwrite.dll":           true,
	"dxgi.dll":             true,
	"evr.dll":              true,
	"fltlib.dll":           true,
	"fwpuclnt.dll":         true,
	"gdi32.dll":            true,
	"gdiplus.dll":          true,
	"glu32.dll":            true,
	"hid.dll":              true,
	"icu.dll":              true,
	"icuin.dll":            true,
	"icuuc.dll":            true,
	"imagehlp.dll":         true,
	"imm32.dll":            true,
	"iphlpapi.dll":         true,
	"kernel32.dll":         true,
	"kernelbase.dll":       true,
	"ksuser.dll":           true,
	"ktmw32.dll":           true,
	"magnification.dll":    true,
	"mf.dll":               true,
	"mfplat.dll":           true,
	"mfreadwrite.dll":      true,
	"mfuuid.dll":           true,
	"mpr.dll":              true,
	"msacm32.dll":          true,
	"msftedit.dll":         true,
	"msi.dll":              true,
	"msimg32.dll":          true,
	"msvcrt.dll":           true,
	"mswsock.dll":          true,
	"ncrypt.dll":           true,
	"ncryptsslp.dll":       true,
	"netapi32.dll":         true,
	"normaliz.dll":         true,
	"ntdll.dll":            true,
	"ntdsapi.dll":          true,
	"odbc32.dll":           true,
	"odbccp32.dll":         true,
	"ole32.dll":            true,
	"oleacc.dll":           true,
	"oleaut32.dll":         true,
	"opengl32.dll":         true,
	"pdh.dll":              true,
	"powrprof.dll":         true,
	"prntvpt.dll":          true,
	"propsys.dll":          true,
	"psapi.dll":            true,
	"rasapi32.dll":         true,
	"riched20.dll":         true,
	"rpcrt4.dll":           true,
	"runtimeobject.dll":    true,
	"samcli.dll":           true,
	"scarddlg.dll":         true,
	"secur32.dll":          true,
	"sensapi.dll":          true,
	"setupapi.dll":         true,
	"shcore.dll":           true,
	"shell32.dll":          true,
	"shlwapi.dll":          true,
	"slc.dll":              true,
	"synchronization.dll":  true,
	"tapi32.dll":           true,
	"twinapi.appcore.dll":  true,
	"ucrtbase.dll":         true,
	"uiautomationcore.dll": true,
	"url.dll":              true,
	"urlmon.dll":           true,
	"user32.dll":           true,
	"userenv.dll":          true,
	"usp10.dll":            true,
	"uxtheme.dll":          true,
	"version.dll":          true,
	"vfw32.dll":            true,
	"virtdisk.dll":         true,
	"wbemuuid.dll":         true,
	"wer.dll":              true,
	"wevtapi.dll":          true,
	"wevtfwd.dll":          true,
	"winbio.dll":           true,
	"windowscodecs.dll":    true,
	"winhttp.dll":          true,
	"wininet.dll":          true,
	"winmm.dll":            true,
	"winnsi.dll":           true,
	"winscard.dll":         true,
	"winspool.drv":         true,
	"winsta.dll":           true,
	"wintrust.dll":         true,
	"wlanapi.dll":          true,
	"wldap32.dll":          true,
	"ws2_32.dll":           true,
	"wsock32.dll":          true,
	"wtsapi32.dll":         true,
	"xaudio2_9.dll":        true,
	"xinput1_4.dll":        true,
	"xinput9_1_0.dll":      true,
	"xmllite.dll":          true,
}

// isLinuxSystemLib reports whether soname is a core Linux C/C++ runtime or
// dynamic loader library expected on every desktop Linux system.
func isLinuxSystemLib(soname string) bool {
	if strings.HasPrefix(soname, "ld-linux") ||
		strings.HasPrefix(soname, "ld-musl-") ||
		strings.HasPrefix(soname, "libc.musl-") {
		return true
	}
	return linuxSystemLibs[soname]
}

var linuxSystemLibs = map[string]bool{
	"libBrokenLocale.so.1": true,
	"libanl.so.1":          true,
	"libc.so.6":            true,
	"libcrypt.so.1":        true,
	"libcrypt.so.2":        true,
	"libdl.so.2":           true,
	"libgcc_s.so.1":        true,
	"libm.so.6":            true,
	"libnsl.so.1":          true,
	"libnsl.so.2":          true,
	"libpthread.so.0":      true,
	"libresolv.so.2":       true,
	"librt.so.1":           true,
	"libstdc++.so.6":       true,
	"libutil.so.1":         true,
	"linux-vdso.so.1":      true,
}

// isAndroidSystemLib reports whether soname is a public Android NDK system
// library provided in /system/lib64. libc++_shared.so is intentionally excluded
// because apps linking it dynamically must package it inside lib/<abi>/.
func isAndroidSystemLib(soname string) bool {
	return androidSystemLibs[soname]
}

var androidSystemLibs = map[string]bool{
	"libEGL.so":            true,
	"libGLESv1_CM.so":      true,
	"libGLESv2.so":         true,
	"libGLESv3.so":         true,
	"libOpenMAXAL.so":      true,
	"libOpenSLES.so":       true,
	"libaaudio.so":         true,
	"libamidi.so":          true,
	"libandroid.so":        true,
	"libbinder_ndk.so":     true,
	"libc.so":              true,
	"libcamera2ndk.so":     true,
	"libdl.so":             true,
	"libicu.so":            true,
	"libicui18n.so":        true,
	"libicuuc.so":          true,
	"libjnigraphics.so":    true,
	"liblog.so":            true,
	"libm.so":              true,
	"libmediandk.so":       true,
	"libnativewindow.so":   true,
	"libneuralnetworks.so": true,
	"libsync.so":           true,
	"libvulkan.so":         true,
	"libz.so":              true,
}

// linuxDependsDeclares reports whether any Debian or Arch package in deps
// plausibly provides soname (for example libsqlite3-0 or sqlite3 for
// libsqlite3.so.0, libva2 or libva for libva.so.2, libgtk-4-1 for libgtk-4.so.1).
func linuxDependsDeclares(deps linuxDeps, soname string) bool {
	stem, _, ok := strings.Cut(soname, ".so")
	if !ok || stem == "" {
		return false
	}
	stem = strings.ToLower(stem)
	bare := strings.TrimPrefix(stem, "lib")
	matchPkg := func(pkg string) bool {
		pkg = strings.ToLower(strings.TrimSpace(pkg))
		if pkg == "" {
			return false
		}
		if pkg == stem || hasVersionBoundary(pkg, stem) {
			return true
		}
		if len(bare) >= 3 && (pkg == bare || hasVersionBoundary(pkg, bare)) {
			return true
		}
		return false
	}
	for _, entry := range deps.Deb {
		for alt := range strings.SplitSeq(entry, "|") {
			name, _, _ := strings.Cut(strings.TrimSpace(alt), " ")
			name, _, _ = strings.Cut(name, ":")
			if matchPkg(name) {
				return true
			}
		}
	}
	for _, entry := range deps.Arch {
		name, _, _ := strings.Cut(entry, ":")
		name = strings.TrimSpace(name)
		for _, sep := range []string{">=", "<=", "=", ">", "<"} {
			if idx := strings.Index(name, sep); idx >= 0 {
				name = name[:idx]
			}
		}
		if matchPkg(name) {
			return true
		}
	}
	return false
}

// hasVersionBoundary reports whether pkg starts with stem followed by a digit
// or punctuation separator (such as libva2, libsqlite3-0, libgtk-4-1), avoiding
// accidental prefix matches like libfoobar1 for libfoo.
func hasVersionBoundary(pkg, stem string) bool {
	rest, ok := strings.CutPrefix(pkg, stem)
	if !ok || rest == "" {
		return false
	}
	c := rest[0]
	return (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
}
