package playpreflight

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// --- Protobuf test builder helpers for crafted AAB manifests ---

func pbKey(b []byte, field, wire int) []byte {
	return binary.AppendUvarint(b, uint64(field)<<3|uint64(wire))
}

func pbVarint(b []byte, field int, v uint64) []byte {
	return binary.AppendUvarint(pbKey(b, field, 0), v)
}

func pbBytes(b []byte, field int, v []byte) []byte {
	b = binary.AppendUvarint(pbKey(b, field, 2), uint64(len(v)))
	return append(b, v...)
}

func pbString(b []byte, field int, s string) []byte {
	return pbBytes(b, field, []byte(s))
}

type pbAttrSpec struct {
	ns    string
	name  string
	value string
	rid   uint32
	prim  []byte // optional Primitive message bytes
}

type pbElemSpec struct {
	name     string
	attrs    []pbAttrSpec
	children []pbElemSpec
}

func encodePBElement(e pbElemSpec) []byte {
	var out []byte
	out = pbString(out, 3, e.name)
	for _, a := range e.attrs {
		var attr []byte
		if a.ns != "" {
			attr = pbString(attr, 1, a.ns)
		}
		if a.name != "" {
			attr = pbString(attr, 2, a.name)
		}
		if a.value != "" {
			attr = pbString(attr, 3, a.value)
		}
		if a.rid != 0 {
			attr = pbVarint(attr, 5, uint64(a.rid))
		}
		if len(a.prim) > 0 {
			attr = pbBytes(attr, 6, pbBytes(nil, 7, a.prim))
		}
		out = pbBytes(out, 4, attr)
	}
	for _, c := range e.children {
		out = pbBytes(out, 5, pbBytes(nil, 1, encodePBElement(c)))
	}
	return out
}

func encodePBManifest(e pbElemSpec) []byte {
	return pbBytes(nil, 1, encodePBElement(e))
}

func androidAttr(name, value string) pbAttrSpec {
	return pbAttrSpec{ns: androidNS, name: name, value: value}
}

func baseCleanManifest() pbElemSpec {
	return pbElemSpec{
		name: "manifest",
		attrs: []pbAttrSpec{
			{name: "package", value: "dev.example.app"},
			androidAttr("versionCode", "10"),
			androidAttr("versionName", "1.0.0"),
		},
		children: []pbElemSpec{
			{
				name: "uses-sdk",
				attrs: []pbAttrSpec{
					androidAttr("minSdkVersion", "28"),
					androidAttr("targetSdkVersion", "36"),
				},
			},
			{
				name: "application",
				attrs: []pbAttrSpec{
					androidAttr("label", "Example"),
				},
				children: []pbElemSpec{
					{
						name: "activity",
						attrs: []pbAttrSpec{
							androidAttr("name", "dev.example.MainActivity"),
							androidAttr("exported", "true"),
						},
						children: []pbElemSpec{
							{
								name: "intent-filter",
								children: []pbElemSpec{
									{name: "action", attrs: []pbAttrSpec{androidAttr("name", "android.intent.action.MAIN")}},
									{name: "category", attrs: []pbAttrSpec{androidAttr("name", "android.intent.category.LAUNCHER")}},
								},
							},
						},
					},
				},
			},
		},
	}
}

// buildELF crafts a minimal valid ELF32 or ELF64 header with the given PT_LOAD alignments.
func buildELF(is64, littleEndian bool, alignments ...uint64) []byte {
	var bo binary.ByteOrder = binary.LittleEndian
	eiData := byte(1)
	if !littleEndian {
		bo = binary.BigEndian
		eiData = 2
	}
	if is64 {
		phOff := uint64(64)
		phSize := uint16(56)
		buf := make([]byte, int(phOff)+len(alignments)*int(phSize))
		copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
		buf[4] = 2 // ELF64
		buf[5] = eiData
		bo.PutUint64(buf[32:40], phOff)
		bo.PutUint16(buf[54:56], phSize)
		bo.PutUint16(buf[56:58], uint16(len(alignments)))
		for i, align := range alignments {
			off := int(phOff) + i*int(phSize)
			bo.PutUint32(buf[off:off+4], elfPTLoad)
			bo.PutUint64(buf[off+48:off+56], align)
		}
		return buf
	}
	phOff := uint32(52)
	phSize := uint16(32)
	buf := make([]byte, int(phOff)+len(alignments)*int(phSize))
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = 1 // ELF32
	buf[5] = eiData
	bo.PutUint32(buf[28:32], phOff)
	bo.PutUint16(buf[42:44], phSize)
	bo.PutUint16(buf[44:46], uint16(len(alignments)))
	for i, align := range alignments {
		off := int(phOff) + i*int(phSize)
		bo.PutUint32(buf[off:off+4], elfPTLoad)
		bo.PutUint32(buf[off+28:off+32], uint32(align))
	}
	return buf
}

func makeTestCertPKCS7(t *testing.T, cn string, notBefore, notAfter time.Time) ([]byte, *x509.Certificate) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("test-sf"))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	oidData := asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidSHA256 := asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidRSA := asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1}
	shaAlg := pkix.AlgorithmIdentifier{Algorithm: oidSHA256, Parameters: asn1.NullRawValue}
	inner, err := asn1.Marshal(struct {
		Version      int
		Digests      []pkix.AlgorithmIdentifier `asn1:"set"`
		Content      struct{ Type asn1.ObjectIdentifier }
		Certificates asn1.RawValue
		Signers      []struct {
			Version         int
			IssuerAndSerial struct {
				Issuer asn1.RawValue
				Serial *big.Int
			}
			Digest     pkix.AlgorithmIdentifier
			Encryption pkix.AlgorithmIdentifier
			Signature  []byte
		} `asn1:"set"`
	}{
		Version:      1,
		Digests:      []pkix.AlgorithmIdentifier{shaAlg},
		Content:      struct{ Type asn1.ObjectIdentifier }{oidData},
		Certificates: asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true, Bytes: cert.Raw},
		Signers: []struct {
			Version         int
			IssuerAndSerial struct {
				Issuer asn1.RawValue
				Serial *big.Int
			}
			Digest     pkix.AlgorithmIdentifier
			Encryption pkix.AlgorithmIdentifier
			Signature  []byte
		}{{
			Version: 1,
			IssuerAndSerial: struct {
				Issuer asn1.RawValue
				Serial *big.Int
			}{asn1.RawValue{FullBytes: cert.RawIssuer}, cert.SerialNumber},
			Digest:     shaAlg,
			Encryption: pkix.AlgorithmIdentifier{Algorithm: oidRSA, Parameters: asn1.NullRawValue},
			Signature:  sig,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p7, err := asn1.Marshal(struct {
		Type    asn1.ObjectIdentifier
		Content asn1.RawValue
	}{oidSignedData, asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true, Bytes: inner}})
	if err != nil {
		t.Fatal(err)
	}
	return p7, cert
}

func buildCraftedAAB(t *testing.T, manifest pbElemSpec, extra map[string][]byte, signed bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry(aabManifestPath, encodePBManifest(manifest))
	if signed {
		now := time.Now().UTC()
		p7, _ := makeTestCertPKCS7(t, "Upload Key", now.Add(-time.Hour), now.AddDate(10, 0, 0))
		writeEntry("META-INF/NSGO.RSA", p7)
	}
	for name, data := range extra {
		writeEntry(name, data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func findRule(findings []Finding, ruleID string) (Finding, bool) {
	for _, f := range findings {
		if f.RuleID == ruleID {
			return f, true
		}
	}
	return Finding{}, false
}

func TestCleanNSGoBundlePassesWithNoErrorsOrWarnings(t *testing.T) {
	key, err := apk.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	var aab bytes.Buffer
	m := apk.Manifest{
		Package:     "dev.example.clean",
		Label:       "Clean",
		VersionName: "1.0.0",
		VersionCode: 100,
	}
	files := []apk.File{
		{Name: "classes.dex", Data: []byte("dex\n035\x00")},
		{Name: "lib/arm64-v8a/libnsgo.so", Data: buildELF(true, true, 65536, 65536)},
	}
	if err := apk.WriteBundle(&aab, androidruntime.Manifest, m, files, key); err != nil {
		t.Fatal(err)
	}
	res, bundle, err := RunReader(bytes.NewReader(aab.Bytes()), int64(aab.Len()), Config{File: "clean.aab"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed {
		t.Fatalf("clean bundle failed preflight: %v", FormatFailure(res))
	}
	if res.Summary.Critical != 0 || res.Summary.Error != 0 || res.Summary.Warning != 0 {
		t.Fatalf("clean bundle summary = %+v, findings = %+v", res.Summary, res.Findings)
	}
	if bundle.SigningCert == nil || bundle.SigningCert.Fingerprint != CertFingerprintSHA256(key.Cert) {
		t.Fatalf("signing cert mismatch: %+v", bundle.SigningCert)
	}
}

func TestManifestScannerRules(t *testing.T) {
	t.Run("targetSdk-below-minimum", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[0].attrs[1].value = "34"
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{File: "old-sdk.aab"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for targetSdk 34")
		}
		f, ok := findRule(res.Findings, "targetSdk-below-minimum")
		if !ok || f.Severity != SeverityCritical {
			t.Fatalf("missing critical targetSdk-below-minimum: %+v", res.Findings)
		}
	})

	t.Run("debuggable-true", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].attrs = append(m.children[1].attrs, androidAttr("debuggable", "true"))
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{File: "debug.aab"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for debuggable=true")
		}
		f, ok := findRule(res.Findings, "debuggable-true")
		if !ok || f.Severity != SeverityCritical {
			t.Fatalf("missing critical debuggable-true: %+v", res.Findings)
		}
		failErr := FormatFailure(res)
		if !strings.Contains(failErr.Error(), "debug.aab") || !strings.Contains(failErr.Error(), "debuggable-true") {
			t.Fatalf("FormatFailure = %q, want file and rule", failErr)
		}
	})

	t.Run("testOnly-true", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].attrs = append(m.children[1].attrs, androidAttr("testOnly", "true"))
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for testOnly=true")
		}
		if f, ok := findRule(res.Findings, "testOnly-true"); !ok || f.Severity != SeverityCritical {
			t.Fatalf("missing critical testOnly-true: %+v", res.Findings)
		}
	})

	t.Run("versionCode-invalid", func(t *testing.T) {
		m := baseCleanManifest()
		m.attrs[1].value = "0"
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for versionCode=0")
		}
		if f, ok := findRule(res.Findings, "versionCode-invalid"); !ok || f.Severity != SeverityError {
			t.Fatalf("missing error versionCode-invalid: %+v", res.Findings)
		}
	})

	t.Run("cleartext-traffic", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].attrs = append(m.children[1].attrs, androidAttr("usesCleartextTraffic", "true"))
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed {
			t.Fatalf("warning-only bundle should pass by default: %v", FormatFailure(res))
		}
		if f, ok := findRule(res.Findings, "cleartext-traffic"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing warning cleartext-traffic: %+v", res.Findings)
		}
	})

	t.Run("missing-exported", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].children = append(m.children[1].children, pbElemSpec{
			name:  "receiver",
			attrs: []pbAttrSpec{androidAttr("name", "dev.example.UnexportedReceiver")},
			children: []pbElemSpec{
				{name: "intent-filter", children: []pbElemSpec{{name: "action", attrs: []pbAttrSpec{androidAttr("name", "dev.example.PING")}}}},
			},
		})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for missing android:exported")
		}
		if f, ok := findRule(res.Findings, "missing-exported"); !ok || f.Severity != SeverityError {
			t.Fatalf("missing error missing-exported: %+v", res.Findings)
		}
	})

	t.Run("foreground-service-type-missing", func(t *testing.T) {
		m := baseCleanManifest()
		m.children = append(m.children, pbElemSpec{name: "uses-permission", attrs: []pbAttrSpec{androidAttr("name", "android.permission.FOREGROUND_SERVICE")}})
		m.children[1].children = append(m.children[1].children, pbElemSpec{
			name:  "service",
			attrs: []pbAttrSpec{androidAttr("name", "dev.example.SyncService"), androidAttr("exported", "false")},
		})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "foreground-service-type-missing"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing warning foreground-service-type-missing: %+v", res.Findings)
		}
	})

	t.Run("geofencing-foreground-service", func(t *testing.T) {
		for _, val := range []string{"location", "dataSync|location", "0x8"} {
			m := baseCleanManifest()
			m.children = append(m.children, pbElemSpec{name: "uses-permission", attrs: []pbAttrSpec{androidAttr("name", "android.permission.ACCESS_BACKGROUND_LOCATION")}})
			m.children[1].children = append(m.children[1].children, pbElemSpec{
				name: "service",
				attrs: []pbAttrSpec{
					androidAttr("name", "dev.example.GeoService"),
					androidAttr("exported", "false"),
					androidAttr("foregroundServiceType", val),
				},
			})
			aab := buildCraftedAAB(t, m, nil, true)
			res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"manifest"}})
			if err != nil {
				t.Fatal(err)
			}
			if f, ok := findRule(res.Findings, "geofencing-foreground-service"); !ok || f.Severity != SeverityWarning {
				t.Fatalf("fst=%q: missing warning geofencing-foreground-service: %+v", val, res.Findings)
			}
		}
	})

	t.Run("exported-no-permission", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].children = append(m.children[1].children, pbElemSpec{
			name:  "service",
			attrs: []pbAttrSpec{androidAttr("name", "dev.example.OpenService"), androidAttr("exported", "true")},
		})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "exported-no-permission"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing warning exported-no-permission: %+v", res.Findings)
		}
	})

	t.Run("minSdk-below-21", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[0].attrs[0].value = "19"
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "minSdk-below-21"); !ok || f.Severity != SeverityInfo {
			t.Fatalf("missing info minSdk-below-21: %+v", res.Findings)
		}
	})

	t.Run("compiled-primitive-by-resource-id", func(t *testing.T) {
		m := baseCleanManifest()
		// debuggable encoded solely via resource ID 0x0101000f + compiled boolean primitive (no name or value string).
		m.children[1].attrs = append(m.children[1].attrs, pbAttrSpec{
			rid:  0x0101000f,
			prim: pbVarint(nil, 8, 1),
		})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"manifest"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findRule(res.Findings, "debuggable-true"); !ok {
			t.Fatalf("failed to decode debuggable from resource ID + primitive: %+v", res.Findings)
		}
	})
}

func TestNativeLibsScannerRules(t *testing.T) {
	t.Run("4kb-aligned-elf64-refused", func(t *testing.T) {
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"base/lib/arm64-v8a/libfoo.so": buildELF(true, true, 16384, 4096),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{File: "bad-align.aab"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for 4KB-aligned .so")
		}
		f, ok := findRule(res.Findings, "native-libs-16kb-alignment")
		if !ok || f.Severity != SeverityCritical || f.File != "base/lib/arm64-v8a/libfoo.so" {
			t.Fatalf("unexpected alignment finding: %+v", res.Findings)
		}
		failErr := FormatFailure(res)
		for _, want := range []string{"bad-align.aab", "base/lib/arm64-v8a/libfoo.so", "native-libs-16kb-alignment", "4KB"} {
			if !strings.Contains(failErr.Error(), want) {
				t.Errorf("FormatFailure = %q, want substring %q", failErr, want)
			}
		}
	})

	t.Run("4kb-aligned-elf32-and-big-endian", func(t *testing.T) {
		for _, le := range []bool{true, false} {
			info, ok := CheckELFAlignment(buildELF(false, le, 4096))
			if !ok || info.Is64 || info.MinAlign != 4096 {
				t.Fatalf("ELF32 le=%v: got %+v, ok=%v", le, info, ok)
			}
			info64, ok := CheckELFAlignment(buildELF(true, le, 65536, 16384))
			if !ok || !info64.Is64 || info64.MinAlign != 16384 {
				t.Fatalf("ELF64 le=%v: got %+v, ok=%v", le, info64, ok)
			}
		}
	})

	t.Run("pageSizeCompat-downgrades-to-warning", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].attrs = append(m.children[1].attrs, androidAttr("pageSizeCompat", "true"))
		aab := buildCraftedAAB(t, m, map[string][]byte{
			"base/lib/arm64-v8a/liblegacy.so": buildELF(true, true, 4096),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed {
			t.Fatalf("pageSizeCompat should downgrade 16KB alignment to warning: %v", FormatFailure(res))
		}
		if f, ok := findRule(res.Findings, "native-libs-16kb-alignment"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("expected warning native-libs-16kb-alignment: %+v", res.Findings)
		}
	})

	t.Run("32bit-4kb-ignored-when-64bit-16kb", func(t *testing.T) {
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"base/lib/armeabi-v7a/libapp.so": buildELF(false, true, 4096),
			"base/lib/arm64-v8a/libapp.so":   buildELF(true, true, 16384),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed {
			t.Fatalf("32-bit 4KB .so should not fail 16KB check when 64-bit is 16KB aligned: %v", FormatFailure(res))
		}
		if _, ok := findRule(res.Findings, "native-libs-16kb-alignment"); ok {
			t.Fatalf("unexpected native-libs-16kb-alignment finding for 32-bit .so: %+v", res.Findings)
		}
	})

	t.Run("missing-arm64", func(t *testing.T) {
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"base/lib/armeabi-v7a/libapp.so": buildELF(false, true, 16384),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for missing arm64-v8a")
		}
		if f, ok := findRule(res.Findings, "missing-arm64"); !ok || f.Severity != SeverityCritical {
			t.Fatalf("missing critical missing-arm64: %+v", res.Findings)
		}
	})

	t.Run("missing-x86_64", func(t *testing.T) {
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"base/lib/arm64-v8a/libapp.so": buildELF(true, true, 16384),
			"base/lib/x86/libapp.so":       buildELF(false, true, 16384),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "missing-x86_64"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing warning missing-x86_64: %+v", res.Findings)
		}
	})

	t.Run("deferred-module-excluded-from-large-native-libs", func(t *testing.T) {
		b := &Bundle{
			Manifest:        Manifest{Package: "dev.example.app", VersionCode: 1, TargetSDK: 36},
			DeferredModules: []string{"ondemand_mod"},
			Entries: []ZipEntry{
				{Path: "base/lib/arm64-v8a/libcore.so", UncompressedSize: 10 * 1024 * 1024},
				{Path: "ondemand_mod/lib/arm64-v8a/libheavy.so", UncompressedSize: 200 * 1024 * 1024},
			},
		}
		res := Run(b, Config{Scanners: []string{"native-libs"}})
		if _, ok := findRule(res.Findings, "native-libs-large"); ok {
			t.Fatalf("deferred module should not trigger native-libs-large: %+v", res.Findings)
		}
		b.DeferredModules = nil
		res = Run(b, Config{Scanners: []string{"native-libs"}})
		if f, ok := findRule(res.Findings, "native-libs-large"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("install-time >150MB native libs should trigger native-libs-large: %+v", res.Findings)
		}
	})
}

func TestPermissionsScannerRules(t *testing.T) {
	cases := []struct {
		perm     string
		wantRule string
		wantSev  Severity
	}{
		{"android.permission.READ_SMS", "restricted-read_sms", SeverityCritical},
		{"android.permission.READ_CALL_LOG", "restricted-read_call_log", SeverityCritical},
		{"android.permission.QUERY_ALL_PACKAGES", "restricted-query_all_packages", SeverityError},
		{"android.permission.MANAGE_EXTERNAL_STORAGE", "restricted-manage_external_storage", SeverityError},
		{"android.permission.ACCESS_BACKGROUND_LOCATION", "restricted-access_background_location", SeverityError},
		{"android.permission.READ_MEDIA_IMAGES", "restricted-read_media_images", SeverityError},
		{"android.permission.READ_MEDIA_VIDEO", "restricted-read_media_video", SeverityError},
		{"android.permission.REQUEST_INSTALL_PACKAGES", "restricted-request_install_packages", SeverityError},
		{"android.permission.USE_EXACT_ALARM", "restricted-use_exact_alarm", SeverityWarning},
		{"android.permission.USE_FULL_SCREEN_INTENT", "restricted-use_full_screen_intent", SeverityWarning},
		{"android.permission.BIND_ACCESSIBILITY_SERVICE", "restricted-bind_accessibility_service", SeverityError},
		{"android.permission.BIND_VPN_SERVICE", "restricted-bind_vpn_service", SeverityError},
		{"android.permission.READ_CONTACTS", "contacts-permission-broad", SeverityWarning},
		{"android.permission.health.READ_ALL_HEALTH_DATA", "health-connect-granular", SeverityWarning},
		{"android.permission.CAMERA", "data-safety-reminder", SeverityInfo},
	}

	for _, tc := range cases {
		t.Run(tc.wantRule, func(t *testing.T) {
			m := baseCleanManifest()
			m.children = append(m.children, pbElemSpec{
				name:  "uses-permission",
				attrs: []pbAttrSpec{androidAttr("name", tc.perm)},
			})
			aab := buildCraftedAAB(t, m, nil, true)
			res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"permissions"}})
			if err != nil {
				t.Fatal(err)
			}
			f, ok := findRule(res.Findings, tc.wantRule)
			if !ok || f.Severity != tc.wantSev {
				t.Fatalf("perm %s: got findings %+v, want %s (%s)", tc.perm, res.Findings, tc.wantRule, tc.wantSev)
			}
		})
	}

	t.Run("location-minimal-scope-api37-warning", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[0].attrs[1].value = "37"
		m.children = append(m.children, pbElemSpec{
			name:  "uses-permission",
			attrs: []pbAttrSpec{androidAttr("name", "android.permission.ACCESS_FINE_LOCATION")},
		})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"permissions"}})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "location-minimal-scope"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("expected warning location-minimal-scope on API 37: %+v", res.Findings)
		}
	})
}

func TestPolicyScannerRules(t *testing.T) {
	t.Run("play-billing-library-deadlines", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			version  string
			now      string
			wantRule string
			wantSev  Severity
		}{
			{"older than table", "4.1.0", "2026-01-01", "billing-library-deprecated", SeverityError},
			{"past extension deadline", "6.2.1", "2025-11-02", "billing-library-deprecated", SeverityError},
			{"past update deadline", "7.1.0", "2026-09-01", "billing-library-deprecated", SeverityWarning},
			{"within year of update deadline", "7.1.0", "2026-01-01", "billing-library-deprecated", SeverityInfo},
			{"future version no finding", "9.0.0", "2026-01-01", "", ""},
			{"missing metadata version", "", "2026-01-01", "billing-library-version-unknown", SeverityInfo},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m := baseCleanManifest()
				m.children = append(m.children, pbElemSpec{
					name:  "uses-permission",
					attrs: []pbAttrSpec{androidAttr("name", playBillingPermission)},
				})
				if tc.version != "" {
					m.children[1].children = append(m.children[1].children, pbElemSpec{
						name:  "meta-data",
						attrs: []pbAttrSpec{androidAttr("name", playBillingVersionKey), androidAttr("value", tc.version)},
					})
				}
				aab := buildCraftedAAB(t, m, nil, true)
				now, _ := time.Parse("2006-01-02", tc.now)
				res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{
					Scanners: []string{"policy"},
					Now:      now,
				})
				if err != nil {
					t.Fatal(err)
				}
				if tc.wantRule == "" {
					if len(res.Findings) != 0 {
						t.Fatalf("expected no findings, got %+v", res.Findings)
					}
					return
				}
				f, ok := findRule(res.Findings, tc.wantRule)
				if !ok || f.Severity != tc.wantSev {
					t.Fatalf("got %+v, want %s (%s)", res.Findings, tc.wantRule, tc.wantSev)
				}
			})
		}
	})

	t.Run("non-play-billing-sdks", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[1].children = append(m.children[1].children, pbElemSpec{
			name:  "activity",
			attrs: []pbAttrSpec{androidAttr("name", "com.stripe.android.payments.PaymentSheetActivity"), androidAttr("exported", "false")},
		})
		aab := buildCraftedAAB(t, m, map[string][]byte{
			"META-INF/com.paypal.checkout.version": []byte("1.0"),
		}, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"policy"}})
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := findRule(res.Findings, "billing-stripe-sdk"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing billing-stripe-sdk: %+v", res.Findings)
		}
		if f, ok := findRule(res.Findings, "billing-paypal-sdk"); !ok || f.Severity != SeverityWarning {
			t.Fatalf("missing billing-paypal-sdk: %+v", res.Findings)
		}
	})

	t.Run("heuristics-and-overlay", func(t *testing.T) {
		m := baseCleanManifest()
		m.children[0].attrs[1].value = "37"
		for _, perm := range []string{
			"android.permission.SYSTEM_ALERT_WINDOW",
			"android.permission.FOREGROUND_SERVICE",
			"android.permission.ACCESS_LOCAL_NETWORK",
			"android.permission.BODY_SENSORS",
			"android.permission.CAMERA",
			"android.permission.RECORD_AUDIO",
			"android.permission.READ_SMS",
			"android.permission.RECEIVE_SMS",
		} {
			m.children = append(m.children, pbElemSpec{name: "uses-permission", attrs: []pbAttrSpec{androidAttr("name", perm)}})
		}
		m.children = append(m.children, pbElemSpec{name: "uses-feature", attrs: []pbAttrSpec{androidAttr("name", "com.example.kids.mode")}})
		aab := buildCraftedAAB(t, m, nil, true)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{Scanners: []string{"policy"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range []string{
			"policy-overlay",
			"policy-app-content-declaration",
			"policy-local-network-declaration",
			"policy-health-app",
			"policy-ugc-content",
			"policy-financial-app",
			"policy-families-data-collection",
		} {
			if _, ok := findRule(res.Findings, rule); !ok {
				t.Errorf("missing expected policy finding %q in %+v", rule, res.Findings)
			}
		}
	})
}

func TestSigningScannerAndAcknowledgements(t *testing.T) {
	t.Run("unsigned-bundle-refused", func(t *testing.T) {
		aab := buildCraftedAAB(t, baseCleanManifest(), nil, false)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{File: "unsigned.aab"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for unsigned AAB")
		}
		if f, ok := findRule(res.Findings, "signing-missing"); !ok || f.Severity != SeverityError {
			t.Fatalf("missing error signing-missing: %+v", res.Findings)
		}
	})

	t.Run("expired-certificate-refused", func(t *testing.T) {
		past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		p7, _ := makeTestCertPKCS7(t, "Expired Key", past.AddDate(-2, 0, 0), past)
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"META-INF/UPLOAD.RSA": p7,
		}, false)
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{
			Now: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for expired cert")
		}
		if f, ok := findRule(res.Findings, "signing-certificate-expired"); !ok || f.Severity != SeverityError {
			t.Fatalf("missing error signing-certificate-expired: %+v", res.Findings)
		}
	})

	t.Run("signing-certificate-mismatch", func(t *testing.T) {
		now := time.Now().UTC()
		p7A, certA := makeTestCertPKCS7(t, "Key A", now.Add(-time.Hour), now.AddDate(5, 0, 0))
		_, certB := makeTestCertPKCS7(t, "Key B", now.Add(-time.Hour), now.AddDate(5, 0, 0))
		aab := buildCraftedAAB(t, baseCleanManifest(), map[string][]byte{
			"META-INF/UPLOAD.RSA": p7A,
		}, false)

		// Matching fingerprint passes.
		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{
			PreviousCertFingerprint: CertFingerprintSHA256(certA),
		})
		if err != nil || !res.Passed {
			t.Fatalf("matching signing cert failed: err=%v, res=%+v", err, res)
		}

		// Mismatched fingerprint fails.
		res, _, err = RunReader(bytes.NewReader(aab), int64(len(aab)), Config{
			PreviousCertFingerprint: CertFingerprintSHA256(certB),
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("expected preflight failure for mismatched signing cert")
		}
		if f, ok := findRule(res.Findings, "signing-certificate-mismatch"); !ok || f.Severity != SeverityError {
			t.Fatalf("missing error signing-certificate-mismatch: %+v", res.Findings)
		}
	})

	t.Run("acknowledged-rule-allows-pass", func(t *testing.T) {
		m := baseCleanManifest()
		m.children = append(m.children, pbElemSpec{
			name:  "uses-permission",
			attrs: []pbAttrSpec{androidAttr("name", "android.permission.READ_MEDIA_IMAGES")},
		})
		aab := buildCraftedAAB(t, m, nil, true)

		res, _, err := RunReader(bytes.NewReader(aab), int64(len(aab)), Config{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Passed {
			t.Fatal("unacknowledged READ_MEDIA_IMAGES should fail")
		}

		res, _, err = RunReader(bytes.NewReader(aab), int64(len(aab)), Config{
			Acknowledged: map[string]string{
				"restricted-read_media_images": "Approved photo gallery declaration in Play Console",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passed {
			t.Fatalf("acknowledged rule should pass: %v", FormatFailure(res))
		}
		f, ok := findRule(res.Findings, "restricted-read_media_images")
		if !ok || !f.Acknowledged || f.AcknowledgedReason != "Approved photo gallery declaration in Play Console" {
			t.Fatalf("acknowledged metadata not preserved: %+v", f)
		}
		if res.Summary.Acknowledged != 1 || res.Summary.Error != 0 {
			t.Fatalf("unexpected summary: %+v", res.Summary)
		}
	})
}

func TestIsInstallTimeModule(t *testing.T) {
	installTime := encodePBManifest(pbElemSpec{
		name: "manifest",
		children: []pbElemSpec{{
			name: "module",
			children: []pbElemSpec{{
				name:     "delivery",
				children: []pbElemSpec{{name: "install-time"}},
			}},
		}},
	})
	if ok, err := IsInstallTimeModule(installTime); err != nil || !ok {
		t.Fatalf("install-time module = %v, %v; want true", ok, err)
	}

	onDemand := encodePBManifest(pbElemSpec{
		name: "manifest",
		children: []pbElemSpec{{
			name: "module",
			children: []pbElemSpec{{
				name:     "delivery",
				children: []pbElemSpec{{name: "on-demand"}},
			}},
		}},
	})
	if ok, err := IsInstallTimeModule(onDemand); err != nil || ok {
		t.Fatalf("on-demand module = %v, %v; want false", ok, err)
	}

	legacyOnDemand := encodePBManifest(pbElemSpec{
		name: "manifest",
		children: []pbElemSpec{{
			name:  "module",
			attrs: []pbAttrSpec{{name: "onDemand", value: "true"}},
		}},
	})
	if ok, err := IsInstallTimeModule(legacyOnDemand); err != nil || ok {
		t.Fatalf("legacy onDemand module = %v, %v; want false", ok, err)
	}
}
