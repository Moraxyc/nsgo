//go:build linux && !android

package linux

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// onPrivateBus reports whether the test runs on a message bus of its own. The
// first call runs the test again under dbus-run-session, with that bus as both
// its session and its system bus, and returns false once it passed, so a fake
// service never stands in for, and no call ever reaches, the machine's own.
// env adds to that run's environment.
func onPrivateBus(t *testing.T, env ...string) bool {
	t.Helper()
	const child = "NSGO_TEST_PRIVATE_BUS"
	if os.Getenv(child) != "" {
		if session := os.Getenv("DBUS_SESSION_BUS_ADDRESS"); session == "" || os.Getenv("DBUS_SYSTEM_BUS_ADDRESS") != session {
			t.Fatal("the test would reach the machine's own system bus")
		}
		return true
	}
	if _, err := exec.LookPath("dbus-run-session"); err != nil {
		t.Skip("dbus-run-session is needed for a private test bus")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	// Run the private session bus without <standard_session_servicedirs/> so
	// GTK's startup portal queries cannot D-Bus-activate the host's
	// xdg-desktop-portal and steal org.freedesktop.portal.Desktop before the
	// test claims it.
	busConf := t.TempDir() + "/session.conf"
	const confXML = `<busconfig>
  <type>session</type>
  <listen>unix:tmpdir=/tmp</listen>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`
	if err := os.WriteFile(busConf, []byte(confXML), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "dbus-run-session", "--config-file="+busConf, "--",
		// GDBus reads the C environment, which os.Setenv would not change.
		"sh", "-c", `DBUS_SYSTEM_BUS_ADDRESS=$DBUS_SESSION_BUS_ADDRESS exec "$0" "$@"`,
		os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=35s", "-test.v")
	cmd.Env = append(append(os.Environ(), env...), child+"=1")
	// Services activated on the test bus can outlive dbus-run-session.
	// Write to a file so an inherited descriptor cannot hold up Wait.
	log, err := os.CreateTemp(t.TempDir(), "session-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	runErr := cmd.Run()
	out, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatalf("%v\n%s", runErr, out)
	}
	if strings.Contains(string(out), "--- SKIP") {
		t.Skipf("%s", out)
	}
	if testing.Verbose() {
		t.Logf("%s", out)
	}
	return false
}
