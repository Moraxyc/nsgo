package windowsinstaller

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestCheckWritableLeavesOnlyTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Program Files", "App")
	if err := checkWritable(dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("the check left %v, %v", entries, err)
	}
}

func TestFolderErrorNamesTheChosenFolderAndTheReason(t *testing.T) {
	dir := filepath.Join("Program Files", "App")
	err := folderError(dir, &fs.PathError{Op: "mkdir", Path: "Program Files", Err: fs.ErrPermission})
	if got, want := err.Error(), "cannot install into "+dir+": permission denied"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Error("the reason is lost")
	}
}

func TestChooseFolder(t *testing.T) {
	denied := folderError("protected", fs.ErrPermission)
	missing := folderError("missing", fs.ErrNotExist)
	for _, test := range []struct {
		name    string
		folders []string // what the install dialog answers in turn, "" for cancel
		choices []folderChoice
		want    string
		err     error
	}{
		{"a folder of the user's", []string{"own"}, nil, "own", nil},
		{"cancelled", []string{""}, nil, "", nil},
		{"another folder", []string{"protected", "own"}, []folderChoice{anotherFolder}, "own", nil},
		{"as administrator", []string{"protected"}, []folderChoice{grantedFolder}, "protected", nil},
		{"denied and cancelled", []string{"protected"}, []folderChoice{cancelFolder}, "", nil},
		{"no such drive", []string{"missing"}, nil, "", missing},
	} {
		t.Run(test.name, func(t *testing.T) {
			folders, choices, granted := test.folders, test.choices, false
			dir, ok, err := chooseFolder(func() (string, bool, error) {
				dir := folders[0]
				folders = folders[1:]
				return dir, dir != "", nil
			}, func(dir string) error {
				switch {
				case dir == "protected" && !granted:
					return denied
				case dir == "missing":
					return missing
				}
				return nil
			}, func(dir string, reason error) (folderChoice, error) {
				if dir != "protected" || reason != denied {
					t.Errorf("asked about %q, %v", dir, reason)
				}
				choice := choices[0]
				choices = choices[1:]
				granted = choice == grantedFolder
				return choice, nil
			})
			if dir != test.want || ok != (test.want != "") || err != test.err {
				t.Errorf("chooseFolder = %q, %t, %v; want %q, %v", dir, ok, err, test.want, test.err)
			}
			if len(folders) != 0 || len(choices) != 0 {
				t.Errorf("unused answers: %v %v", folders, choices)
			}
		})
	}
}

func TestGrantDirectoryGivesOnlyTheAppsFolder(t *testing.T) {
	root := t.TempDir()
	file := func(names ...string) string {
		t.Helper()
		path := filepath.Join(append([]string{root}, names...)...)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := os.Mkdir(filepath.Join(root, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	file("app", "app.EXE")
	file("other", "other.exe")
	plain := file("plain")
	for _, test := range []struct {
		dir string
		err error
	}{
		{filepath.Join(root, "new", "App"), nil},
		{filepath.Join(root, "empty"), nil},
		{filepath.Join(root, "app"), nil},
		{filepath.Join(root, "other"), errorDirNotEmpty},
		{plain, errorDirectory},
		{"relative", errorDirectory},
		{root + string(filepath.Separator) + ".", errorDirectory},
		{filepath.VolumeName(root) + string(filepath.Separator), errorDirectory},
	} {
		var granted []string
		err := grantDirectory(test.dir, "App.exe", func(dir string) error { granted = append(granted, dir); return nil })
		if err != test.err {
			t.Errorf("grantDirectory(%q) = %v, want %v", test.dir, err, test.err)
		}
		if test.err == nil && !slices.Equal(granted, []string{test.dir}) || test.err != nil && granted != nil {
			t.Errorf("grantDirectory(%q) granted %q", test.dir, granted)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "empty"), link); err == nil {
		if err := grantDirectory(link, "App.exe", func(string) error { return nil }); err != errorDirectory {
			t.Errorf("granted through a link: %v", err)
		}
	}
	refused := syscall.Errno(5)
	if err := grantDirectory(filepath.Join(root, "empty"), "App.exe", func(string) error { return refused }); err != refused {
		t.Errorf("a failed grant gave %v", err)
	}
}

func TestValidSID(t *testing.T) {
	for sid, want := range map[string]bool{"S-1-5-21-1-2-3-1001": true, "": false, "S-1-": false, "Everyone": false, "S-1-5:(OI)F": false} {
		if got := validSID(sid); got != want {
			t.Errorf("validSID(%q) = %t", sid, got)
		}
	}
}

func TestGrantArguments(t *testing.T) {
	o, err := arguments([]string{grantUserFlag + "S-1-5-21-1", grantFolderFlag + `E:\Program Files\App`}, "")
	if err != nil || o.grantUser != "S-1-5-21-1" || o.grantFolder != `E:\Program Files\App` {
		t.Errorf("arguments = %+v, %v", o, err)
	}
}

func TestDeniedWordsNameTheFolderAndTheReason(t *testing.T) {
	m := Manifest{Name: "App", Names: []Name{{Language: 0x0409, Text: "App"}, {Language: 0x0804, Text: "App"}, {Language: 0x0404, Text: "App"}}}
	for language, want := range map[uint16]string{0x0409: "Continue as administrator", 0x0804: "以管理员身份继续", 0x0404: "以系統管理員身分繼續", 0x0407: "Continue as administrator"} {
		w := installerWords(m, language)
		if w.Elevate != want || strings.Count(w.Denied, "%s") != 2 {
			t.Errorf("words in %#x = %q, %q", language, w.Denied, w.Elevate)
		}
	}
	for language, words := range deniedTranslations {
		if _, ok := translations[language]; !ok || strings.Count(words[0], "%s") != 2 || words[1] == "" {
			t.Errorf("words of %#x = %q", language, words)
		}
	}
}
