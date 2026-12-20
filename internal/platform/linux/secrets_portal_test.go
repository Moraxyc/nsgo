//go:build linux && !android

package linux

import (
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func portalTestKey(t *testing.T) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte("portal-app-secret"))
	return sum[:]
}

func portalTestStore(t *testing.T) portalSecretStore {
	t.Helper()
	return portalSecretStore{appID: "dev.nsgo.test", dir: t.TempDir()}
}

// portalSecretLoadWithKey is the portalSecretStore load path without the portal call.
func portalSecretLoadWithKey(s portalSecretStore, key []byte) (map[string]string, error) {
	path, err := s.file()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	aead, err := portalSecretAEAD(key)
	if err != nil {
		return nil, err
	}
	plain, err := portalSecretOpen(aead, raw)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for len(plain) > 0 {
		k, rest, err := portalSecretField(plain)
		if err != nil {
			return nil, err
		}
		v, rest, err := portalSecretField(rest)
		if err != nil {
			return nil, err
		}
		out[string(k)] = string(v)
		plain = rest
	}
	return out, nil
}

func TestPortalSecretStoreRoundTrip(t *testing.T) {
	s := portalTestStore(t)
	key := portalTestKey(t)
	items := map[string]string{
		"dev.nsgo.test\x00alpha": "one",
		"dev.nsgo.test\x00beta":  "two",
	}
	if err := s.save(items, key); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := portalSecretLoadWithKey(s, key)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(got) != len(items) {
		t.Fatalf("loaded %d items, want %d", len(got), len(items))
	}
	for k, v := range items {
		if got[k] != v {
			t.Errorf("item %q = %q, want %q", k, got[k], v)
		}
	}
}

func TestPortalSecretStoreWrongKey(t *testing.T) {
	s := portalTestStore(t)
	if err := s.save(map[string]string{"k": "v"}, portalTestKey(t)); err != nil {
		t.Fatalf("save: %v", err)
	}
	other := portalTestKey(t)
	other[0] ^= 0xff
	if _, err := portalSecretLoadWithKey(s, other); err == nil {
		t.Fatal("load with another key succeeded")
	}
}

func TestPortalSecretStoreCorruptFile(t *testing.T) {
	s := portalTestStore(t)
	path, err := s.file()
	if err != nil {
		t.Fatalf("file: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := portalSecretLoadWithKey(s, portalTestKey(t)); err == nil {
		t.Fatal("load on a corrupt file succeeded")
	}
}

func TestPortalSecretMissingFile(t *testing.T) {
	s := portalTestStore(t)
	if _, err := portalSecretLoadWithKey(s, portalTestKey(t)); !os.IsNotExist(err) {
		t.Fatalf("load on a missing file = %v, want not-exist", err)
	}
}

func TestPortalSecretDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	dir, err := portalSecretDir("dev.nsgo.test")
	if err != nil {
		t.Fatalf("portalSecretDir: %v", err)
	}
	if want := filepath.Join(root, "dev.nsgo.test"); dir != want {
		t.Fatalf("portalSecretDir = %q, want %q", dir, want)
	}
}

func TestPortalSecretKeyOf(t *testing.T) {
	item := driver.SecretItem{Service: "dev.nsgo.test", Account: "tok"}
	if got, want := portalSecretKeyOf(item), "dev.nsgo.test\x00tok"; got != want {
		t.Fatalf("portalSecretKeyOf = %q, want %q", got, want)
	}
}

func TestPortalSecretFieldFormat(t *testing.T) {
	plain := []byte{}
	for _, f := range [][]byte{[]byte(""), []byte("v")} {
		var head [4]byte
		binary.BigEndian.PutUint32(head[:], uint32(len(f)))
		plain = append(plain, head[:]...)
		plain = append(plain, f...)
	}
	k, rest, err := portalSecretField(plain)
	if err != nil || len(k) != 0 {
		t.Fatalf("portalSecretField key = %q, %v", k, err)
	}
	v, rest, err := portalSecretField(rest)
	if err != nil || string(v) != "v" || len(rest) != 0 {
		t.Fatalf("portalSecretField value = %q, %v, rest %d", v, err, len(rest))
	}
	if _, _, err := portalSecretField([]byte{0, 0, 0, 9, 'a'}); err == nil {
		t.Fatal("portalSecretField on a truncated field succeeded")
	}
}

func TestPortalSecretStoreNonceRandom(t *testing.T) {
	s := portalTestStore(t)
	key := portalTestKey(t)
	if err := s.save(map[string]string{"k": "v"}, key); err != nil {
		t.Fatalf("save: %v", err)
	}
	path, _ := s.file()
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := s.save(map[string]string{"k": "v"}, key); err != nil {
		t.Fatalf("save: %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(first) == len(second) && string(first) == string(second) {
		t.Fatal("two saves produced the same ciphertext")
	}
}

func TestPortalSecretStoreDescribeBackend(t *testing.T) {
	s := secretStore{appID: "dev.nsgo.test"}
	got := s.portal().DescribeSecretBackend(driver.SecretItem{})
	if got.Kind != driver.SecretBackendFreedesktopSecretPortal || got.Name == "" || !got.Available {
		t.Fatalf("portal DescribeSecretBackend = %+v", got)
	}
}

func TestSecretStoreInSandbox(t *testing.T) {
	// Inside a sandbox the portal is the primary backend, as the session bus
	// cannot reach the keyring there; outside one the keyring answers first.
	t.Setenv("SNAP", "/snap/dev.nsgo.test")
	s := secretStore{appID: "dev.nsgo.test"}
	if !s.inSandbox() {
		t.Fatal("SNAP set, inSandbox false")
	}
	if _, ok := s.store().(portalSecretStore); !ok {
		t.Fatalf("in a sandbox store() = %T, want portalSecretStore", s.store())
	}
	t.Setenv("SNAP", "")
	if s.inSandbox() {
		t.Fatal("SNAP cleared, inSandbox true")
	}
	if _, ok := s.store().(secretService); !ok {
		t.Fatalf("outside a sandbox store() = %T, want secretService", s.store())
	}
}
