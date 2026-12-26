package apk

import (
	"archive/zip"
	"bytes"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

func TestEncodeManifestNFCHCE(t *testing.T) {
	m := Manifest{
		Package:    "dev.oneo.nsgo.nfctest",
		Label:      "NFC Test",
		NFCHCEAIDs: []string{"F04352594348494301"},
	}
	var buf bytes.Buffer
	if err := Write(&buf, androidruntime.Manifest, m, nil, nil); err != nil {
		t.Fatalf("Write: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	foundXML := false
	for _, f := range zr.File {
		if f.Name == nfcXMLFile {
			foundXML = true
		}
	}
	if !foundXML {
		t.Fatalf("APK missing %s", nfcXMLFile)
	}

	if _, err := EncodeManifest(androidruntime.Manifest, Manifest{
		Package:    "dev.oneo.nsgo.nfctest",
		Label:      "NFC Test",
		NFCHCEAIDs: []string{"BAD"},
	}); err == nil {
		t.Fatal("expected invalid AID error, got nil")
	}
}
