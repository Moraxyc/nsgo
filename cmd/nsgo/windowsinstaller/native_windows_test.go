package windowsinstaller

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestWindowsInstallerNative consumes two normally built fixture installers. Opt in only in an owned interactive session; no compiler is needed there.
func TestWindowsInstallerNative(t *testing.T) {
	root := os.Getenv("NSGO_INSTALLER_NATIVE")
	if root == "" {
		t.Skip("set NSGO_INSTALLER_NATIVE to an owned fixture directory")
	}
	var meta struct{ ID, Extension, OldExtension, OtherExtension, Scheme, OldScheme, TakenScheme, Name, Exe string }
	data, err := os.ReadFile(filepath.Join(root, "native-meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	// JSON names match the staging metadata, independent of Go's field spelling.
	var fields map[string]string
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	meta.ID = fields["id"]
	meta.Extension = fields["extension"]
	meta.OldExtension = fields["old_extension"]
	meta.OtherExtension = fields["other_extension"]
	meta.Scheme = fields["scheme"]
	meta.OldScheme = fields["old_scheme"]
	meta.TakenScheme = fields["taken_scheme"]
	meta.Name = fields["name"]
	meta.Exe = fields["exe"]
	if !strings.HasPrefix(meta.ID, "dev.nsgo.test.installer1408.") || len(meta.ID) != len("dev.nsgo.test.installer1408.")+8 {
		t.Fatal("refusing non-fixture identity")
	}
	for _, v := range []string{meta.Extension, meta.OldExtension, meta.OtherExtension, meta.Scheme, meta.OldScheme, meta.TakenScheme} {
		if v == "" || strings.ContainsAny(v, `\/`) {
			t.Fatal("invalid fixture registration")
		}
	}
	m := Manifest{ID: meta.ID, Name: meta.Name, Exe: meta.Exe}
	installed := filepath.Join(root, "installed 日本語  two & ! % space")
	moved := filepath.Join(root, "moved")
	// The setups take the Start menu and the desktop from USERPROFILE, so the user's own stay untouched. Neither folder exists here at first (#7764).
	profile := filepath.Join(root, "profile")
	environment := append(os.Environ(), "USERPROFILE="+profile)
	uninstallKey := m.UninstallKey()
	prog := func(suffix string) string {
		sum := sha256.Sum256([]byte(meta.ID + suffix))
		return fmt.Sprintf("%s.File.%x", meta.ID, sum[:8])
	}
	document, reassigned := prog(".document"), prog(".reassigned")
	originalPath, originalKind, pathErr := readValue("Environment", "Path")
	if pathErr != nil && pathErr != syscall.ERROR_FILE_NOT_FOUND {
		t.Fatal(pathErr)
	}
	restorePath := func() {
		if pathErr == syscall.ERROR_FILE_NOT_FOUND {
			_ = deleteValue("Environment", "Path")
		} else {
			_ = writeValue("Environment", "Path", originalKind, originalPath)
		}
	}
	keys := []string{uninstallKey, `Software\Classes\` + document, `Software\Classes\` + reassigned}
	for _, v := range []string{meta.Extension, meta.OldExtension, meta.OtherExtension} {
		keys = append(keys, `Software\Classes\.`+v)
	}
	for _, v := range []string{meta.Scheme, meta.OldScheme, meta.TakenScheme} {
		keys = append(keys, `Software\Classes\`+v)
	}
	for _, key := range keys {
		h, err := openKey(key, false)
		if err == nil {
			closeKey(h)
			t.Fatal("fixture registration already exists")
		}
		if err != syscall.ERROR_FILE_NOT_FOUND {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		// Best effort only for our isolated registration namespace and install root.
		for _, dir := range []string{moved, installed} {
			if _, err := os.Stat(filepath.Join(dir, "Uninstall.exe")); err == nil {
				command := exec.Command(filepath.Join(dir, "Uninstall.exe"), "/S")
				command.Env = environment
				_ = command.Run()
			}
		}
		for _, key := range keys {
			_ = deleteTree(key)
		}
		restorePath()
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exists := func(key string) bool {
		h, err := openKey(key, false)
		if err == nil {
			closeKey(h)
		}
		return err == nil
	}
	wait := func(label string, fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for !fn() {
			if time.Now().After(deadline) {
				t.Fatal("timed out: " + label)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// install runs a version's setup, which updates in place unless dir names a folder.
	install := func(version, dir string, switches ...string) {
		t.Helper()
		setup := filepath.Join(root, "setup-"+version+".exe")
		command := exec.CommandContext(t.Context(), setup)
		line := strings.Join(append([]string{`"` + setup + `" /S`}, switches...), " ")
		if dir != "" {
			line += " /D=" + dir
		}
		command.Env = environment
		command.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("install %s: %v %s", version, err, out)
		}
	}
	must(os.MkdirAll(installed, 0700))
	sentinel := filepath.Join(installed, "keep-user-data.txt")
	must(os.WriteFile(sentinel, []byte("preserve"), 0600))
	must(writeString(`Software\Classes\.`+meta.Extension, "", "Other.App"))
	must(writeString(`Software\Classes\.`+meta.Extension+`\OpenWithProgids`, "Other.App", ""))
	must(writeString(`Software\Classes\.`+meta.OldExtension, "", "Other.Old"))
	install("v1", installed, "/WINGET=Example.NSGoSetup")
	if got := readString(uninstallKey, "DisplayName"); got != meta.Name {
		t.Fatalf("native-meta.json's name is %q, but the setup shows %q: give the app's display name, appName in locales/en.yaml", meta.Name, got)
	}
	if got := readString(uninstallKey, "InstallLocation"); got != installed {
		t.Fatalf("custom directory changed: %q", got)
	}
	if !sameDirectory(readString(uninstallKey, pathOwnedValue), installed) {
		t.Fatal("installer did not own its new PATH entry")
	}
	if readString(`Software\Classes\.`+meta.Extension, "") != "Other.App" {
		t.Fatal("installer changed default handler")
	}
	shortcutFile := filepath.Join(profile, `AppData\Roaming\Microsoft\Windows\Start Menu\Programs`, meta.Name+".lnk")
	if _, err = os.Stat(shortcutFile); err != nil {
		t.Fatal(err)
	}
	documentFile := filepath.Join(root, "日本語 document."+meta.Extension)
	must(os.WriteFile(documentFile, nil, 0600))
	nativeShellOpen(t, documentFile, document)
	link := meta.Scheme + "://entry/word?q=a%20b"
	nativeShellOpen(t, link, "")
	calls, err := os.ReadFile(filepath.Join(installed, "fixture-calls.jsonl"))
	must(err)
	var sawDocument, sawLink bool
	for line := range bytes.SplitSeq(calls, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var call struct{ Args []string }
		must(json.Unmarshal(line, &call))
		if len(call.Args) == 1 {
			got, e := os.Stat(call.Args[0])
			want, we := os.Stat(documentFile)
			sawDocument = sawDocument || (e == nil && we == nil && os.SameFile(got, want))
		}
		if len(call.Args) == 2 && call.Args[0] == "--" && call.Args[1] == link {
			sawLink = true
		}
	}
	if !sawDocument || !sawLink {
		t.Fatalf("shell argument delivery: document=%t link=%t", sawDocument, sawLink)
	}
	must(writeString(`Software\Classes\`+reassigned+`\shell\open\command`, "", `"foreign.exe" "%1"`))
	must(writeString(`Software\Classes\`+meta.TakenScheme+`\shell\open\command`, "", `"foreign.exe" "%1"`))
	app := exec.Command(filepath.Join(installed, meta.Exe), "--stay")
	must(app.Start())
	defer app.Process.Kill()
	exited := make(chan error, 1)
	go func() { exited <- app.Wait() }()
	install("v2", "")
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("upgrade kept the old app running")
	}
	version, err := os.ReadFile(filepath.Join(installed, "version.txt"))
	must(err)
	if strings.TrimSpace(string(version)) != "v2" {
		t.Fatal("upgrade did not replace app payload")
	}
	if readString(uninstallKey, "InstallLocation") != installed {
		t.Fatal("upgrade moved custom install")
	}
	if got := readString(uninstallKey, wingetPackageValue); got != "Example.NSGoSetup" {
		t.Fatalf("an update of winget's installation records winget package %q", got)
	}
	if exists(`Software\Classes\` + meta.OldScheme) {
		t.Fatal("upgrade kept dropped scheme")
	}
	if _, _, err := readValue(`Software\Classes\.`+meta.OldExtension+`\OpenWithProgids`, document); err == nil {
		t.Fatal("upgrade kept dropped extension")
	}
	foreign := func() {
		t.Helper()
		for _, key := range []string{reassigned, meta.TakenScheme} {
			if readString(`Software\Classes\`+key+`\shell\open\command`, "") != `"foreign.exe" "%1"` {
				t.Fatal("reassigned registration was overwritten")
			}
		}
	}
	foreign()
	temporary := filepath.Join(root, "uninstall-temp")
	must(os.MkdirAll(temporary, 0700))
	uninstall := func(dir string) {
		t.Helper()
		command := exec.CommandContext(t.Context(), filepath.Join(dir, "Uninstall.exe"), "/S")
		command.Env = append(slices.Clone(environment), "TMP="+temporary, "TEMP="+temporary)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("uninstall: %v %s", err, out)
		}
		wait("installed uninstaller cleanup", func() bool { _, err := os.Stat(filepath.Join(dir, "Uninstall.exe")); return os.IsNotExist(err) })
		wait("temporary uninstaller cleanup", func() bool { entries, err := os.ReadDir(temporary); return err == nil && len(entries) == 0 })
	}
	uninstall(installed)
	foreign()
	if exists(uninstallKey) || exists(`Software\Classes\`+document) || exists(`Software\Classes\`+meta.Scheme) {
		t.Fatal("uninstall kept owned registry entries")
	}
	if _, err = os.Stat(sentinel); err != nil {
		t.Fatal("uninstall removed user data")
	}
	if _, err = os.Stat(shortcutFile); !os.IsNotExist(err) {
		t.Fatal("uninstall kept shortcut")
	}
	pathRestored := func() {
		t.Helper()
		if pathErr != nil {
			return
		}
		path, kind, err := readValue("Environment", "Path")
		must(err)
		if kind != originalKind || !bytes.Equal(path, originalPath) {
			t.Fatalf("PATH restoration differs: before=%d bytes after=%d bytes", len(originalPath), len(path))
		}
	}
	pathRestored()
	// A preexisting PATH entry belongs to the user, even across upgrades.
	_, err = updatePath(installed, false)
	must(err)
	preseed, preseedKind, err := readValue("Environment", "Path")
	must(err)
	install("v2", installed)
	if readString(uninstallKey, pathOwnedValue) != "" {
		t.Fatal("installer claimed preexisting PATH")
	}
	if got := readString(uninstallKey, wingetPackageValue); got != "" {
		t.Fatalf("a setup the user ran records winget package %q", got)
	}
	// The user may have lost both folders since.
	must(os.RemoveAll(profile))
	uninstall(installed)
	if exists(uninstallKey) {
		t.Fatal("uninstall without a Start menu or desktop folder kept its registry entry")
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("uninstall created the folders it found missing: %v", err)
	}
	after, afterKind, err := readValue("Environment", "Path")
	must(err)
	if afterKind != preseedKind || !bytes.Equal(after, preseed) {
		t.Fatal("uninstaller removed preexisting PATH entry")
	}
	restorePath()
	// winget knows nothing of a copy the user's setup puts in another folder.
	install("v1", installed, "/WINGET=Example.NSGoSetup")
	if got := readString(uninstallKey, wingetPackageValue); got != "Example.NSGoSetup" {
		t.Fatalf("winget's installation records winget package %q", got)
	}
	install("v2", moved)
	if got := readString(uninstallKey, "InstallLocation"); got != moved {
		t.Fatalf("the setup for another folder installed to %q", got)
	}
	if got := readString(uninstallKey, wingetPackageValue); got != "" {
		t.Fatalf("a setup the user ran for another folder records winget package %q", got)
	}
	uninstall(moved)
	uninstall(installed) // the copy left behind, whose uninstaller removes its files alone
	if exists(uninstallKey) {
		t.Fatal("uninstall kept its registry entry")
	}
	pathRestored()
	t.Log("native install, shell delivery, upgrade, process shutdown, guarded registrations, PATH ownership, winget's record, shortcuts in missing folders and safe uninstall passed")
}

// A profile may have lost its Start menu or desktop folder: installing creates the one a shortcut goes in, and uninstalling finds no shortcut in a missing one (#7764). A process takes both from the USERPROFILE it starts with, so a child runs with one that has neither.
func TestShortcutsWithoutShellFolders(t *testing.T) {
	m := Manifest{ID: "dev.nsgo.test.shortcuts", Name: "NSGo Shortcut Fixture", Exe: "missing.exe"}
	if dir := os.Getenv("NSGO_TEST_SHORTCUTS"); dir != "" {
		profile := os.Getenv("USERPROFILE")
		lost := func(when string) {
			t.Helper()
			if _, err := os.Stat(profile); !os.IsNotExist(err) {
				t.Fatalf("%s, the profile's folder: %v", when, err)
			}
		}
		lost("before installing")
		run := func(desktop, remove bool) {
			t.Helper()
			if err := withCOM(func() error { return shortcuts(m, dir, desktop, remove) }); err != nil {
				t.Fatal(err)
			}
		}
		links := func() (found []string) {
			for _, id := range []uintptr{2, 0x10} {
				folder, err := shellFolder(id)
				if err != nil {
					t.Fatal(err)
				}
				if relative, err := filepath.Rel(profile, folder); err != nil || !filepath.IsLocal(relative) {
					t.Skipf("this user's folder %s does not follow USERPROFILE", folder)
				}
				if _, err := os.Stat(filepath.Join(folder, m.Name+".lnk")); err == nil {
					found = append(found, filepath.Base(folder))
				}
			}
			return found
		}
		links() // skips before writing anything where the folders are elsewhere
		run(false, false)
		if got := links(); !slices.Equal(got, []string{"Programs"}) {
			t.Fatalf("installing wrote shortcuts in %v", got)
		}
		run(true, false)
		if got := links(); !slices.Equal(got, []string{"Programs", "Desktop"}) {
			t.Fatalf("installing with a desktop shortcut wrote them in %v", got)
		}
		run(false, true)
		if got := links(); len(got) != 0 {
			t.Fatalf("uninstalling left shortcuts in %v", got)
		}
		if err := os.RemoveAll(profile); err != nil {
			t.Fatal(err)
		}
		run(false, true)
		lost("after uninstalling")
		return
	}
	root := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), self, "-test.run=^TestShortcutsWithoutShellFolders$", "-test.v")
	child.Env = append(os.Environ(), "NSGO_TEST_SHORTCUTS="+filepath.Join(root, "app"), "USERPROFILE="+filepath.Join(root, "profile"))
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if bytes.Contains(out, []byte("--- SKIP")) {
		t.Skipf("%s", out)
	}
}

func nativeShellOpen(t *testing.T, file, class string) {
	t.Helper()
	err := withCOM(func() error {
		type shellExecuteInfo struct {
			Size, Mask                        uint32
			Wnd                               uintptr
			Verb, File, Parameters, Directory *uint16
			Show                              int32
			Instance, IDList                  uintptr
			Class                             *uint16
			Key                               uintptr
			HotKey                            uint32
			Icon, Process                     uintptr
		}
		info := shellExecuteInfo{Mask: 0x540, File: wide(file), Verb: wide("open")}
		if class != "" {
			info.Mask |= 1
			info.Class = wide(class)
		}
		info.Size = uint32(unsafe.Sizeof(info))
		var pins runtime.Pinner
		pins.Pin(info.File)
		pins.Pin(info.Verb)
		if info.Class != nil {
			pins.Pin(info.Class)
		}
		defer pins.Unpin()
		ok, _, err := shell32.NewProc("ShellExecuteExW").Call(ptr(&info))
		if ok == 0 {
			return err
		}
		if info.Process == 0 {
			return fmt.Errorf("ShellExecuteEx returned no app process")
		}
		defer syscall.CloseHandle(syscall.Handle(info.Process))
		result, _, err := kernel32.NewProc("WaitForSingleObject").Call(info.Process, 10000)
		if result != 0 {
			kernel32.NewProc("TerminateProcess").Call(info.Process, 1)
			return fmt.Errorf("shell app wait: %d %v", result, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Cleanup must work after success and cancellation, including an empty selected directory, without interpreting punctuation in paths as shell source.
func TestUninstallerCleanup(t *testing.T) {
	for _, mode := range []string{"cancelled", "completed", "empty"} {
		t.Run(mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "日本語  & ! % cleanup")
			helperDir := filepath.Join(root, "helper")
			installedDir := filepath.Join(root, "installed")
			if err := os.MkdirAll(helperDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(installedDir, 0700); err != nil {
				t.Fatal(err)
			}
			helper := filepath.Join(helperDir, "Uninstall.exe")
			original := filepath.Join(installedDir, "Uninstall.exe")
			for _, file := range []string{helper, original} {
				if err := os.WriteFile(file, []byte("owned cleanup probe"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			sentinel := filepath.Join(installedDir, "keep.txt")
			if mode != "empty" {
				if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			installed := original
			if mode == "cancelled" {
				installed = ""
			}
			removeTemporaryUninstaller(helper, installed, "dev.nsgo.test.cleanup."+mode)
			deadline := time.Now().Add(10 * time.Second)
			for {
				_, err := os.Stat(helperDir)
				if os.IsNotExist(err) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("temporary helper directory remained")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if mode == "cancelled" {
				if _, err := os.Stat(original); err != nil {
					t.Fatal("cancelled uninstall removed the installed program")
				}
			}
			if mode == "completed" {
				if _, err := os.Stat(original); !os.IsNotExist(err) {
					t.Fatal("completed uninstall kept its program")
				}
			}
			if mode == "empty" {
				if _, err := os.Stat(installedDir); !os.IsNotExist(err) {
					t.Fatal("empty installation directory remained")
				}
			} else {
				if data, err := os.ReadFile(sentinel); err != nil || string(data) != "keep" {
					t.Fatal("cleanup removed user data")
				}
			}
		})
	}
}

// TestUninstallerCleanupPausesWithoutPing waits between the cleanup's tries where ping fails at once, which this binary does under that name for ping's arguments.
func TestUninstallerCleanupPausesWithoutPing(t *testing.T) {
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ping.exe"), program, 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("cmd.exe")
	command.Dir = dir
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, CmdLine: `cmd.exe /D /V:OFF /C for /L %n in (1,1,3) do @` + uninstallCleanupPause}
	start := time.Now()
	out, err := command.CombinedOutput()
	if _, ended := errors.AsType[*exec.ExitError](err); err != nil && !ended {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 2*time.Second {
		t.Fatalf("three pauses took %v\n%s", took, out)
	}
}

// TestUninstallerCleanupWaitsForBusyFiles holds the app and its shortcut for a moment, as Explorer and virus scanners do, and removes both.
func TestUninstallerCleanupWaitsForBusyFiles(t *testing.T) {
	dir := t.TempDir()
	m := Manifest{ID: "dev.nsgo.test.busy", Name: "Busy App", Version: "1.0.0", Exe: "Busy App.exe", Files: []string{"Busy App.exe"}, Uninstall: true}
	program, link := filepath.Join(dir, m.Exe), filepath.Join(t.TempDir(), m.Name+".lnk")
	if err := os.WriteFile(program, []byte("app"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := withCOM(func() error { return shortcut(link, program, false) }); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		file   string
		remove func() error
	}{
		{link, func() error { return withCOM(func() error { return shortcut(link, program, true) }) }},
		{program, func() error { return RemoveFiles(dir, m, true) }},
	} {
		handle, err := syscall.CreateFile(wide(test.file), syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		released := make(chan struct{})
		time.AfterFunc(time.Second, func() { syscall.CloseHandle(handle); close(released) })
		err = test.remove()
		<-released
		if err != nil {
			t.Errorf("removing %s, briefly held: %v", filepath.Base(test.file), err)
		}
		if _, err := os.Stat(test.file); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v", filepath.Base(test.file), err)
		}
	}
}

// TestUninstallerCleanupRetiresRunningImage renames an uninstaller that still runs, as the original does while it waits for its temporary copy. An installer that starts meanwhile must not take it for the app and end it.
func TestUninstallerCleanupRetiresRunningImage(t *testing.T) {
	const child = "NSGO_TEST_RUNNING_UNINSTALLER"
	if os.Getenv(child) != "" {
		io.Copy(io.Discard, os.Stdin) // until the test closes it
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir()) // Windows reports the image's long path, and TEMP may be a short one.
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(dir, "Uninstall.exe")
	if err := os.WriteFile(installed, image, 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), installed, "-test.run=^"+t.Name()+"$")
	command.Env = append(os.Environ(), child+"=1")
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stdin.Close()
		if err := command.Wait(); err != nil {
			t.Errorf("the renamed uninstaller: %v", err)
		}
	}()
	retired := retireUninstaller(dir)
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Errorf("the uninstaller kept its name: %v", err)
	}
	if _, err := os.Stat(retired); err != nil || retired == installed {
		t.Errorf("the uninstaller was not renamed: %q, %v", retired, err)
	}
	if processes, err := installedProcesses(dir); err != nil || len(processes) != 0 {
		t.Errorf("the renamed uninstaller counts as the app: %v, %v", processes, err)
	}
}

// TestUninstallerCleanupBesideExtract removes the installation folder while an installation creates it, once each time as the cleanup batch does each second. The installation survives because Windows keeps a folder os.OpenRoot holds and Extract creates again one that went before it was open.
func TestUninstallerCleanupBesideExtract(t *testing.T) {
	held := t.TempDir()
	root, err := os.OpenRoot(held)
	if err != nil {
		t.Fatal(err)
	}
	rmdir := func() error {
		exec.Command("cmd", "/D", "/C", "rmdir", held).Run()
		_, err := os.Stat(held)
		return err
	}
	err = rmdir()
	root.Close()
	if err != nil {
		t.Fatalf("rmdir removed a folder os.OpenRoot holds: %v", err)
	}
	if err := rmdir(); !os.IsNotExist(err) {
		t.Fatalf("rmdir kept a folder nothing holds: %v", err)
	}

	m := testManifest()
	archive, _ := testArchive(t, append(slices.Clone(m.Files), "Uninstall.exe"))
	base := t.TempDir()
	removed, failed := 0, 0
	const installations = 300
	for i := range installations {
		destination := filepath.Join(base, fmt.Sprint(i))
		done, result := make(chan struct{}), make(chan bool)
		go func() {
			for {
				if syscall.RemoveDirectory(wide(destination)) == nil {
					result <- true
					return
				}
				select {
				case <-done:
					result <- false
					return
				default:
				}
			}
		}()
		err := Extract(destination, m, archive, nil)
		close(done)
		if <-result {
			removed++
		}
		if err != nil {
			if failed++; failed <= 3 {
				t.Errorf("installation %d: %v", i, err)
			}
		}
	}
	t.Logf("the folder went during %d of %d installations, %d of which failed", removed, installations, failed)
}
