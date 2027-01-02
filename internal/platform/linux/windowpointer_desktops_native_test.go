//go:build linux && !android

package linux

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestWindowPointerModesOnPrivateDesktops runs TestWindowPointerModesRouteNativeEvents in desktops of its own, each with its own display, home, runtime directory and session bus, so no window opens and no pointer moves on the user's: Openbox on Xvfb, a headless Sway and a headless GNOME Shell. It starts whole desktops, so it runs only with NSGO_TEST_POINTER_DESKTOPS=1, and skips one whose programs are missing.
func TestWindowPointerModesOnPrivateDesktops(t *testing.T) {
	if os.Getenv("NSGO_TEST_POINTER_DESKTOPS") != "1" {
		t.Skip("set NSGO_TEST_POINTER_DESKTOPS=1 to start private desktops")
	}
	for _, d := range []struct {
		name     string
		programs []string
		files    map[string]string // by path in the home directory
		script   string            // $TEST runs the test
	}{
		{"x11-openbox", []string{"Xvfb", "openbox"}, nil, `
Xvfb -displayfd 3 -screen 0 1280x800x24 -nolisten tcp 3>"$HOME/display" & server=$!
until [ -s "$HOME/display" ]; do sleep 0.1; done
export DISPLAY=:$(cat "$HOME/display") GDK_BACKEND=x11
openbox & manager=$!
sleep 3
sh -c "$TEST"; code=$?
kill $manager $server
exit $code`},
		{"wayland-sway", []string{"sway", "swaymsg"}, map[string]string{"sway": `
output * resolution 1280x800 position 0 0
for_window [title="nsgo-pointer1380-.*"] floating enable, border none, move absolute position 50 50
exec sh -c 'NSGO_TEST_SWAY_POINTER=swaymsg sh -c "$TEST"; echo $? > "$HOME/code"; swaymsg exit'
`}, `
export GDK_BACKEND=wayland WLR_BACKENDS=headless WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1
sway -c "$HOME/sway"
exit $(cat "$HOME/code")`},
		{"wayland-gnome", []string{"gnome-shell", "gdbus"}, map[string]string{
			// Only an extension can turn on the mode whose Eval method moves the pointer. The pointer starts in the hot corner, which would open the overview over the windows.
			".local/share/gnome-shell/extensions/pointer@nsgo.test/metadata.json": `{"uuid": "pointer@nsgo.test", "name": "pointer", "description": "pointer", "shell-version": ["45", "46", "47", "48", "49", "50", "51", "52"]}`,
			".local/share/gnome-shell/extensions/pointer@nsgo.test/extension.js": `
export default class { enable() { global.context.unsafe_mode = true; } disable() {} }`,
			".config/glib-2.0/settings/keyfile": `
[org/gnome/shell]
enabled-extensions=['pointer@nsgo.test']
disable-extension-version-validation=true
welcome-dialog-last-shown-version='999'

[org/gnome/desktop/interface]
enable-hot-corners=false
`}, `
export GDK_BACKEND=wayland GSETTINGS_BACKEND=keyfile WAYLAND_DISPLAY=nsgo-pointer
gnome-shell --headless --no-x11 --wayland-display $WAYLAND_DISPLAY --virtual-monitor 1280x800 & shell=$!
for _ in $(seq 100); do
	gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell --method org.gnome.Shell.Eval 1 2>/dev/null | grep -q true && break
	sleep 0.2
done
export NSGO_TEST_GNOME_POINTER=1
sh -c "$TEST"; code=$?
kill $shell
exit $code`},
	} {
		t.Run(d.name, func(t *testing.T) {
			for _, program := range append(d.programs, "dbus-run-session") {
				if _, err := exec.LookPath(program); err != nil {
					t.Skip(err)
				}
			}
			home := t.TempDir()
			// A socket's path holds 108 bytes, fewer than a test's directory may take.
			runtimeDir, err := os.MkdirTemp("/tmp", "nsgo-pointer")
			if err != nil {
				t.Fatal(err)
			}
			// Never into what the desktop may have mounted there.
			t.Cleanup(func() {
				// The desktop's document portal leaves its mount behind.
				exec.Command("fusermount3", "-u", filepath.Join(runtimeDir, "doc")).Run()
				exec.Command("rm", "-rf", "--one-file-system", runtimeDir).Run()
			})
			for name, content := range d.files {
				path := filepath.Join(home, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "dbus-run-session", "--", "sh", "-c", d.script)
			// The user's displays, desktop and settings stay out.
			for _, kv := range os.Environ() {
				name, _, _ := strings.Cut(kv, "=")
				switch {
				case strings.HasPrefix(name, "XDG_"), strings.HasPrefix(name, "NSGO_TEST_"),
					name == "DISPLAY", name == "WAYLAND_DISPLAY", name == "WAYLAND_SOCKET", name == "SWAYSOCK", name == "DBUS_SESSION_BUS_ADDRESS", name == "HOME", name == "XAUTHORITY":
				default:
					cmd.Env = append(cmd.Env, kv)
				}
			}
			cmd.Env = append(cmd.Env, "HOME="+home, "XDG_RUNTIME_DIR="+runtimeDir, "LIBGL_ALWAYS_SOFTWARE=1", "GTK_A11Y=none", "GVFS_DISABLE_FUSE=1", "GIO_USE_VFS=local",
				"TEST='"+os.Args[0]+"' -test.run '^TestWindowPointerModesRouteNativeEvents$' -test.v")
			// The desktop and what it started go with the process group.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			// A file, as services the desktop leaves running would hold a pipe open.
			log, err := os.Create(filepath.Join(home, "log"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			cmd.Stdout, cmd.Stderr = log, log
			err = cmd.Run()
			if cmd.Process != nil {
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			out, _ := os.ReadFile(log.Name())
			if err != nil || !bytes.Contains(out, []byte("--- PASS: TestWindowPointerModesRouteNativeEvents")) {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}
