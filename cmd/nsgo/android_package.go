package main

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// androidLinker is the program interpreter of every 64-bit Android executable.
const androidLinker = "/system/bin/linker64"

// The names a linked executable's function table holds when it uses Go's resolver, and when nsgo_android_dns pointed that resolver at the device's DNS servers. The closure's name starts with the function useDNS was inlined into.
const (
	goResolver         = "net.(*Resolver)."
	androidDNSResolver = "useDNS.func1"
)

// packageAndroid writes the APK of the prebuilt files in from: the app's executable exe, the native libraries it loads (lib*.so) and its license notices. The APK is signed with sign.keystore and otherwise left unsigned rather than signed with the debug key nsgo build falls back to, so the same inputs write the same file and a release key can stay out of the build.
func packageAndroid(ctx context.Context, p *project, from, arch, exe, out string) (string, error) {
	target := "android_" + arch
	goarch := goArch(arch)
	abi, err := androidABI(goarch)
	if err != nil {
		return "", err
	}
	if exe == "" {
		exe = p.outputStem()
	}
	if out == "" {
		out = p.releaseName(target, ".apk")
	}
	if out, err = filepath.Abs(out); err != nil {
		return "", err
	}
	warnAndroidRuntimeDrift(ctx, p)
	files, err := androidRuntimeFiles(ctx, p)
	if err != nil {
		return "", err
	}
	app, native, err := readAndroidPayload(p, from, target, abi, exe, out)
	if err != nil {
		return "", err
	}
	bundled := make([]string, len(native))
	for i, f := range native {
		bundled[i] = path.Base(f.Name)
	}
	if err := checkPackageAndroidCgoDeps(app, exe, target, bundled); err != nil {
		return "", fmt.Errorf("package: %w", err)
	}
	files = append(append(files, apk.File{Name: "lib/" + abi + "/libnsgo.so", Data: app}), native...)
	if files, err = appendAndroidResources(p, files, ""); err != nil {
		return "", err
	}
	// Without the app's sources to tell whether it reads its fold geometry, declare the optional library whenever the linker kept the reader.
	var libraries []string
	if bytes.Contains(app, []byte(geometryReader)) {
		libraries = []string{windowExtensions}
	}
	manifest, err := androidBaseManifest(p, libraries, "")
	if err != nil {
		return "", err
	}
	var key *apk.Key
	if p.Sign.Keystore != "" {
		if key, err = releaseKey(ctx, p); err != nil {
			return "", err
		}
	}
	var buf bytes.Buffer
	if err := apk.Write(&buf, androidruntime.Manifest, manifest, files, key); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	if key == nil {
		detailIn(ctx, "%s is unsigned: sign it before installing it, or set sign.keystore", filepath.Base(out))
	}
	return out, nil
}

// readAndroidPayload reads the files of from, whose notices it leaves in p. It refuses a file an APK has no place for instead of leaving it out, except out, an earlier run's package.
func readAndroidPayload(p *project, from, target, abi, exe, out string) (app []byte, native []apk.File, err error) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return nil, nil, err
	}
	outInfo, _ := os.Stat(out)
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(from, name)
		// A staged directory may link to its files, as Nix's do.
		info, err := os.Stat(path)
		if err != nil {
			return nil, nil, err
		}
		if outInfo != nil && os.SameFile(info, outInfo) {
			continue
		}
		library := strings.HasPrefix(name, "lib") && strings.HasSuffix(name, ".so")
		if !info.Mode().IsRegular() || name != exe && name != noticesName && !library {
			return nil, nil, fmt.Errorf("package: -from holds %s; an APK takes the executable %s, its lib*.so libraries and %s, and other files from the app's resources directory", name, exe, noticesName)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case name == exe:
			if err := checkAndroidExecutable(data, target); err != nil {
				return nil, nil, fmt.Errorf("package: %s: %w", name, err)
			}
			app = data
		case name == noticesName:
			p.thirdPartyNotices = string(data)
		case name == "libnsgo.so":
			return nil, nil, errors.New("package: libnsgo.so is the name the APK gives the app's executable; name it with -exe")
		default:
			if err := validateNativeBinary(path, target); err != nil {
				return nil, nil, fmt.Errorf("package: %s: %w", name, err)
			}
			native = append(native, apk.File{Name: "lib/" + abi + "/" + name, Data: data})
		}
	}
	if app == nil {
		return nil, nil, fmt.Errorf("package: -from has no application executable %s; name it with -exe", exe)
	}
	return app, native, nil
}

// checkAndroidExecutable reports why the runtime could not start app on target's devices, or why its networking would fail there. A Linux executable for the same processor differs only in its interpreter and type.
func checkAndroidExecutable(app []byte, target string) error {
	f, err := elf.NewFile(bytes.NewReader(app))
	if err != nil {
		return fmt.Errorf("not an executable for %s: %w", target, err)
	}
	defer f.Close()
	machine := elf.EM_X86_64
	if target == "android_arm64" {
		machine = elf.EM_AARCH64
	}
	if f.Machine != machine || f.Class != elf.ELFCLASS64 {
		return fmt.Errorf("not an executable for %s: it is built for %s", target, f.Machine)
	}
	interpreter := ""
	for _, prog := range f.Progs {
		if prog.Type == elf.PT_INTERP {
			data, err := io.ReadAll(prog.Open())
			if err != nil {
				return err
			}
			interpreter = strings.TrimRight(string(data), "\x00")
		}
	}
	if f.Type != elf.ET_DYN || interpreter != androidLinker {
		return fmt.Errorf("not an Android executable: build it with GOOS=android, as a position-independent executable whose interpreter is %s, not %q", androidLinker, interpreter)
	}
	if bytes.Contains(app, []byte(goResolver)) && !bytes.Contains(app, []byte(androidDNSResolver)) {
		return errors.New("it uses Go's net package without Android's DNS servers, so no name would resolve: build it with -tags nsgo_android_dns")
	}
	return nil
}
