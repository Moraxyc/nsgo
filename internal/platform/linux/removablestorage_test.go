//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLinuxRemovableStorageParseAndFilter(t *testing.T) {
	tmp := t.TempDir()
	mountInfo := filepath.Join(tmp, "mountinfo")
	sysBlock := filepath.Join(tmp, "sys", "block")
	byLabel := filepath.Join(tmp, "by-label")
	byUUID := filepath.Join(tmp, "by-uuid")

	for _, dir := range []string{
		filepath.Join(sysBlock, "sda"),
		filepath.Join(sysBlock, "sdb"),
		filepath.Join(sysBlock, "mmcblk0"),
		byLabel,
		byUUID,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sysBlock, "sda", "removable"), []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysBlock, "sdb", "removable"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysBlock, "mmcblk0", "removable"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content := "" +
		"25 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw\n" +
		"42 25 8:17 / /media/user/MY\\040USB rw,nosuid,nodev shared:2 - vfat /dev/sdb1 rw\n" +
		"43 25 179:1 / /run/media/user/SDCARD ro,nosuid shared:3 - exfat /dev/mmcblk0p1 ro\n" +
		"44 25 7:0 / /snap/core/1 ro shared:4 - squashfs /dev/loop0 ro\n" +
		"45 25 0:40 / /run/user/1000 rw shared:5 - tmpfs tmpfs rw\n"
	if err := os.WriteFile(mountInfo, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fake label and uuid entries.
	if err := os.WriteFile(filepath.Join(byLabel, `MY\x20USB`), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(byUUID, "1234-ABCD"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	fs := linuxRemovableFS{
		mountInfoPath: mountInfo,
		sysBlockDir:   sysBlock,
		byLabelDir:    byLabel,
		byUUIDDir:     byUUID,
		evalSymlinks: func(p string) (string, error) {
			switch p {
			case filepath.Join(byLabel, `MY\x20USB`), filepath.Join(byUUID, "1234-ABCD"):
				return "/dev/sdb1", nil
			default:
				return p, nil
			}
		},
		readlink: func(p string) (string, error) {
			return "", os.ErrNotExist
		},
	}

	got := fs.read()
	want := driver.RemovableStorage{
		Supported: true,
		Volumes: []driver.RemovableStorageVolume{
			{ID: "1234-ABCD", Name: "MY USB", Path: "/media/user/MY USB", ReadOnly: false},
			{ID: "/run/media/user/SDCARD", Name: "SDCARD", Path: "/run/media/user/SDCARD", ReadOnly: true},
		},
	}.Normalize()
	if !got.Equal(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestBaseBlockDevice(t *testing.T) {
	cases := map[string]string{
		"sdb1":      "sdb",
		"sdc12":     "sdc",
		"mmcblk0p1": "mmcblk0",
		"nvme0n1p2": "nvme0n1",
		"sdb":       "sdb",
		"nvme0n1":   "nvme0n1",
	}
	for in, want := range cases {
		if got := baseBlockDevice(in); got != want {
			t.Errorf("baseBlockDevice(%q) = %q, want %q", in, got, want)
		}
	}
}
