//go:build linux && !android && !nsgo_nowebview

package linux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const webKitUserNSRestriction = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"

// checkWebKitSandbox probes the system bubblewrap, as a WebKit child ends the app with a trap when it cannot set its sandbox up: AppArmor may restrict user namespaces, the kernel may turn them off, or a container's seccomp profile may refuse them. restrictionFile tells AppArmor's case apart.
func checkWebKitSandbox(restrictionFile, bwrap string) error {
	// These launches can use a different path in WebKit's process launcher.
	if os.Getenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS") == "1" || webKitPackagedSandbox() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// --unshare-user is left out: a setuid bwrap needs no user namespace, and any other adds the option itself.
	out, err := exec.CommandContext(ctx, bwrap, "--unshare-pid", "--unshare-net", "--ro-bind", "/", "/", "/usr/bin/true").CombinedOutput()
	// A probe that ran out of time says nothing about the sandbox.
	if err == nil || errors.Is(err, os.ErrNotExist) || ctx.Err() != nil {
		return nil
	}
	detail := strings.TrimSpace(string(out))
	if detail == "" {
		detail = err.Error()
	}
	if restriction, err := os.ReadFile(restrictionFile); err == nil && strings.TrimSpace(string(restriction)) == "1" {
		return fmt.Errorf("WebKitGTK could not start %s with AppArmor's unprivileged user namespace restriction enabled. Ask your administrator to install or load the bubblewrap AppArmor profile that grants userns (%s)", bwrap, detail)
	}
	return fmt.Errorf("WebKitGTK could not start its sandbox with %s, as this system or container refuses the namespaces it needs. Ask your administrator to allow unprivileged user namespaces (%s)", bwrap, detail)
}

// webKitPackagedSandbox reports environments WebKit checks before using bubblewrap.
func webKitPackagedSandbox() bool {
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return true
	}
	if _, err := os.Stat("/run/.containerenv"); err == nil {
		return true
	}
	_, snap := os.LookupEnv("SNAP")
	_, name := os.LookupEnv("SNAP_NAME")
	_, revision := os.LookupEnv("SNAP_REVISION")
	return snap && name && revision
}
