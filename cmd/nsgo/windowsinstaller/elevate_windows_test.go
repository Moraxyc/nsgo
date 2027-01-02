package windowsinstaller

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestProtectedFolder denies the account a folder as Program Files does, and lets the elevated setup's grant give it the app's folder there.
func TestProtectedFolder(t *testing.T) {
	sid, err := currentSID()
	if err != nil {
		t.Fatal(err)
	}
	// An administrator's session over SSH has the restore privilege enabled, which passes over the rights of folders. The setup's own user has none such.
	var token syscall.Token
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.OpenProcessToken(process, syscall.TOKEN_ADJUST_PRIVILEGES|syscall.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if ok, _, err := advapi.NewProc("AdjustTokenPrivileges").Call(uintptr(token), 1, 0, 0, 0, 0); ok == 0 {
		t.Fatal(err)
	}
	parent := filepath.Join(t.TempDir(), "Program Files")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	icacls := func(arguments ...string) string {
		t.Helper()
		out, err := exec.Command("icacls", arguments...).CombinedOutput()
		if err != nil {
			t.Fatalf("icacls %q: %v %s", arguments, err, out)
		}
		return string(out)
	}
	deny := "*" + sid + ":(WD,AD)"
	icacls(parent, "/deny", deny)
	t.Cleanup(func() { exec.Command("icacls", parent, "/remove:d", "*"+sid).Run() })
	dir := filepath.Join(parent, "App")
	err = checkWritable(dir)
	if !errors.Is(err, fs.ErrPermission) || !strings.HasPrefix(err.Error(), "cannot install into "+dir+": ") {
		t.Fatalf("checkWritable = %v", err)
	}
	icacls(parent, "/remove:d", "*"+sid)
	if code := runGrant(Manifest{Exe: "App.exe"}, dir, sid); code != 0 {
		t.Fatalf("the grant gave %d", code)
	}
	icacls(parent, "/deny", deny)
	if err := checkWritable(dir); err != nil {
		t.Fatalf("after the grant: %v", err)
	}
	if out := icacls(dir); !strings.Contains(out, "(OI)(CI)(M)") {
		t.Errorf("the folder's rights: %s", out)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if code := runGrant(Manifest{Exe: "App.exe"}, dir, sid); code != int(errorDirNotEmpty) {
		t.Errorf("another program's folder gave %d", code)
	}
	if code := runGrant(Manifest{Exe: "App.exe"}, filepath.Join(parent, "x"), "Everyone"); code == 0 {
		t.Error("granted to a name that is no SID")
	}
}
