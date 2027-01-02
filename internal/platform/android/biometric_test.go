package android

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestDeviceCredentialCapabilityBitAndJavaSync(t *testing.T) {
	if capDeviceCredential == 0 || capDeviceCredential&(capDeviceCredential-1) != 0 {
		t.Fatalf("capDeviceCredential %d is not a single bit", capDeviceCredential)
	}
	if capDeviceCredential&(capCompressedETC2|capCompressedASTC|capWideColor|capScrollTarget|capImageStill) != 0 {
		t.Fatalf("capDeviceCredential %d collides with sixth capability bits", capDeviceCredential)
	}
	testhost.RequireSource(t)
	protoSrc, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Protocol.java"))
	if err != nil {
		t.Fatal(err)
	}
	reCap := regexp.MustCompile(`CAP_DEVICE_CREDENTIAL\s*=\s*(\d+)`)
	if m := reCap.FindSubmatch(protoSrc); m == nil || string(m[1]) != strconv.Itoa(capDeviceCredential) {
		t.Fatalf("Protocol.java CAP_DEVICE_CREDENTIAL = %q, want %d", m, capDeviceCredential)
	}
	reLocked := regexp.MustCompile(`BIOMETRIC_LOCKED_OUT\s*=\s*(\d+)`)
	if m := reLocked.FindSubmatch(protoSrc); m == nil || string(m[1]) != strconv.Itoa(driver.BiometricLockedOut) {
		t.Fatalf("Protocol.java BIOMETRIC_LOCKED_OUT = %q, want %d", m, driver.BiometricLockedOut)
	}

	viewSrcBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "NsgoView.java"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(viewSrcBytes), "Protocol.CAP_DEVICE_CREDENTIAL") {
		t.Errorf("NsgoView.java missing expected snippet %q", "Protocol.CAP_DEVICE_CREDENTIAL")
	}
	bioSrcBytes, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Biometrics.java"))
	if err != nil {
		t.Fatal(err)
	}
	bioSrc := string(bioSrcBytes)
	for _, want := range []string{
		"isDeviceSecure()",
		"setAllowedAuthenticators(",
		"BiometricManager.Authenticators.DEVICE_CREDENTIAL",
		"setDeviceCredentialAllowed(true)",
		"Protocol.BIOMETRIC_LOCKED_OUT",
	} {
		if !strings.Contains(bioSrc, want) {
			t.Errorf("Biometrics.java missing expected snippet %q", want)
		}
	}
}

func TestFilterDeviceCredentialsLegacyAndModern(t *testing.T) {
	batch := &driver.MountBatch{
		Root: 1,
		Items: []driver.MountItem{
			{Kind: driver.ItemBiometricAvailability, Count: 1, On: false},
			{Kind: driver.ItemBiometricAvailability, Count: 2, On: true},
			{Kind: driver.ItemBiometricAuthenticate, Count: 3, Value: "Confirm", On: true},
		},
	}

	var legacyEvents []driver.Event
	legacyOut := filterDeviceCredentials(false, batch, func(ev driver.Event) {
		legacyEvents = append(legacyEvents, ev)
	})
	if len(legacyEvents) != 1 || legacyEvents[0].Kind != driver.EventBiometric || legacyEvents[0].Count != 2 || legacyEvents[0].Index != driver.BiometricNone {
		t.Fatalf("legacy dispatched events = %+v, want single EventBiometric Count=2 Index=0", legacyEvents)
	}
	if len(legacyOut.Items) != 2 || legacyOut.Items[0].Count != 1 || legacyOut.Items[1].Count != 3 {
		t.Fatalf("legacy filtered items = %+v, want counts 1 and 3", legacyOut.Items)
	}

	var modernEvents []driver.Event
	modernOut := filterDeviceCredentials(true, batch, func(ev driver.Event) {
		modernEvents = append(modernEvents, ev)
	})
	if len(modernEvents) != 0 {
		t.Fatalf("modern dispatched unexpected events: %+v", modernEvents)
	}
	if len(modernOut.Items) != 3 {
		t.Fatalf("modern filtered items = %d, want 3", len(modernOut.Items))
	}
}

func TestWriteBiometricItemsGated(t *testing.T) {
	// Legacy availability: 4 bytes (Count only).
	var wLegacyAvail writer
	writeBiometricAvailability(&wLegacyAvail, 42, false, false)
	if len(wLegacyAvail.buf) != 4 {
		t.Fatalf("legacy availability len = %d, want 4", len(wLegacyAvail.buf))
	}

	// Modern availability: 5 bytes (Count + flags byte).
	var wModernAvail writer
	writeBiometricAvailability(&wModernAvail, 42, true, true)
	if len(wModernAvail.buf) != 5 || wModernAvail.buf[4] != 1 {
		t.Fatalf("modern availability buf = %v, want len 5 with flags=1", wModernAvail.buf)
	}

	// Legacy authenticate: Count (4) + strLen (4) + len("Unlock") (6) = 14 bytes.
	var wLegacyAuth writer
	writeBiometricAuthenticate(&wLegacyAuth, 7, "Unlock", true, false)
	if len(wLegacyAuth.buf) != 14 {
		t.Fatalf("legacy auth len = %d, want 14", len(wLegacyAuth.buf))
	}

	// Modern authenticate: 14 bytes + flags byte (1 when AllowDeviceCredential, 0 when false).
	var wModernAuthAllow, wModernAuthBio writer
	writeBiometricAuthenticate(&wModernAuthAllow, 7, "Unlock", true, true)
	writeBiometricAuthenticate(&wModernAuthBio, 7, "Unlock", false, true)
	if len(wModernAuthAllow.buf) != 15 || wModernAuthAllow.buf[14] != 1 {
		t.Fatalf("modern auth allow buf = %v, want len 15 with flags=1", wModernAuthAllow.buf)
	}
	if len(wModernAuthBio.buf) != 15 || wModernAuthBio.buf[14] != 0 {
		t.Fatalf("modern auth bio-only buf = %v, want len 15 with flags=0", wModernAuthBio.buf)
	}
}
