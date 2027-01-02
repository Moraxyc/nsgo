package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// fakeASCServer simulates the App Store Connect API v1 endpoints used by
// nsgo sign: bundleIds, bundleIdCapabilities, certificates and profiles.
type fakeASCServer struct {
	t      *testing.T
	srv    *httptest.Server
	teamID string
	now    time.Time

	mu      sync.Mutex
	nextID  int
	bundles map[string]*fakeASCBundle
	caps    map[string]*fakeASCCapability
	certs   map[string]*fakeASCCert
	profs   map[string]*fakeASCProfile

	// Optional test hooks.
	bundlePageSize   int
	omitProfileEnts  map[string][]string // bundleID -> entitlement keys to omit on profile creation
	assignedAppGroup string              // app group granted when APP_GROUPS is enabled (default "group.<main>")

	// Request counters.
	posts   map[string]int
	patches map[string]int
	deletes map[string]int
	gets    map[string]int
}

type fakeASCBundle struct {
	ID         string
	Name       string
	Identifier string
	Platform   string
	SeedID     string
}

type fakeASCCapability struct {
	ID             string
	BundleID       string
	CapabilityType string
	Settings       []ascCapabilitySetting
}

type fakeASCCert struct {
	ID                 string
	Name               string
	CertificateType    string
	SerialNumber       string
	ExpirationDate     string
	CertificateContent string // base64 DER
	Activated          bool
}

type fakeASCProfile struct {
	ID             string
	BundleID       string // resource ID
	BundleIdent    string
	Name           string
	ProfileType    string
	ProfileState   string
	ProfileContent string // base64 profile bytes
	UUID           string
	ExpirationDate string
	CertIDs        []string
}

func newFakeASCServer(t *testing.T, teamID string) *fakeASCServer {
	t.Helper()
	f := &fakeASCServer{
		t:               t,
		teamID:          teamID,
		now:             time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		bundles:         map[string]*fakeASCBundle{},
		caps:            map[string]*fakeASCCapability{},
		certs:           map[string]*fakeASCCert{},
		profs:           map[string]*fakeASCProfile{},
		omitProfileEnts: map[string][]string{},
		posts:           map[string]int{},
		patches:         map[string]int{},
		deletes:         map[string]int{},
		gets:            map[string]int{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeASCServer) client() *appStoreClient {
	return &appStoreClient{
		baseURL:    f.srv.URL,
		httpClient: f.srv.Client(),
	}
}

func (f *fakeASCServer) resetCounts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts = map[string]int{}
	f.patches = map[string]int{}
	f.deletes = map[string]int{}
	f.gets = map[string]int{}
}

func (f *fakeASCServer) totalWrites() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, v := range f.posts {
		n += v
	}
	for _, v := range f.patches {
		n += v
	}
	for _, v := range f.deletes {
		n += v
	}
	return n
}

func (f *fakeASCServer) allocID(prefix string) string {
	f.nextID++
	return fmt.Sprintf("%s-%d", prefix, f.nextID)
}

func (f *fakeASCServer) addCert(certType string, cert *x509.Certificate, exp time.Time, activated bool) *fakeASCCert {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.allocID("cert")
	c := &fakeASCCert{
		ID:                 id,
		Name:               cert.Subject.CommonName,
		CertificateType:    certType,
		SerialNumber:       strings.ToUpper(fmt.Sprintf("%x", cert.SerialNumber)),
		ExpirationDate:     exp.Format(time.RFC3339),
		CertificateContent: base64.StdEncoding.EncodeToString(cert.Raw),
		Activated:          activated,
	}
	f.certs[id] = c
	return c
}

func (f *fakeASCServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	path := r.URL.Path
	switch r.Method {
	case http.MethodGet:
		f.gets[path]++
	case http.MethodPost:
		f.posts[path]++
	case http.MethodPatch:
		f.patches[path]++
	case http.MethodDelete:
		f.deletes[path]++
	}

	switch {
	case r.Method == http.MethodGet && path == "/v1/bundleIds":
		f.handleListBundleIDs(w, r)
	case r.Method == http.MethodPost && path == "/v1/bundleIds":
		f.handleCreateBundleID(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/bundleIds/") && strings.HasSuffix(path, "/bundleIdCapabilities"):
		if r.URL.Query().Has("limit") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":[{"code":"PARAMETER_ERROR.ILLEGAL","title":"A given parameter is not allowed for this request","detail":"The parameter 'limit' can not be used with this request"}]}`))
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/bundleIds/"), "/bundleIdCapabilities")
		f.handleListBundleCaps(w, id)
	case r.Method == http.MethodPost && path == "/v1/bundleIdCapabilities":
		f.handleCreateCap(w, r)
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/bundleIdCapabilities/"):
		id := strings.TrimPrefix(path, "/v1/bundleIdCapabilities/")
		f.handleUpdateCap(w, r, id)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/bundleIds/") && strings.HasSuffix(path, "/profiles"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/bundleIds/"), "/profiles")
		f.handleListBundleProfiles(w, id)
	case r.Method == http.MethodGet && path == "/v1/certificates":
		f.handleListCertificates(w, r)
	case r.Method == http.MethodPost && path == "/v1/certificates":
		f.handleCreateCertificate(w, r)
	case r.Method == http.MethodPost && path == "/v1/profiles":
		f.handleCreateProfile(w, r)
	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/v1/profiles/"):
		id := strings.TrimPrefix(path, "/v1/profiles/")
		f.handleDeleteProfile(w, id)
	default:
		http.Error(w, "unhandled route "+r.Method+" "+path, http.StatusNotFound)
	}
}

func (f *fakeASCServer) handleListBundleIDs(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("filter[identifier]")
	var matched []*fakeASCBundle
	for _, b := range f.bundles {
		if prefix == "" || strings.HasPrefix(b.Identifier, prefix) {
			matched = append(matched, b)
		}
	}
	// Deterministic reverse order so extension IDs appear before the base app ID
	// to test exact-match filtering against Apple's prefix filter.
	slices.SortFunc(matched, func(a, b *fakeASCBundle) int {
		return strings.Compare(b.Identifier, a.Identifier)
	})

	start := 0
	if cur := r.URL.Query().Get("cursor"); cur != "" {
		fmt.Sscanf(cur, "%d", &start)
	}
	end := len(matched)
	nextURL := ""
	if f.bundlePageSize > 0 && start+f.bundlePageSize < end {
		end = start + f.bundlePageSize
		q := r.URL.Query()
		q.Set("cursor", fmt.Sprintf("%d", end))
		nextURL = f.srv.URL + "/v1/bundleIds?" + q.Encode()
	}
	if start > len(matched) {
		start = len(matched)
	}
	data := make([]map[string]any, 0, end-start)
	for _, b := range matched[start:end] {
		data = append(data, map[string]any{
			"type": "bundleIds",
			"id":   b.ID,
			"attributes": map[string]any{
				"name":       b.Name,
				"identifier": b.Identifier,
				"platform":   b.Platform,
				"seedId":     b.SeedID,
			},
		})
	}
	resp := map[string]any{"data": data}
	if nextURL != "" {
		resp["links"] = map[string]any{"next": nextURL}
	}
	writeASCJSON(w, http.StatusOK, resp)
}

func (f *fakeASCServer) handleCreateBundleID(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data struct {
			Attributes struct {
				Name       string `json:"name"`
				Identifier string `json:"identifier"`
				Platform   string `json:"platform"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	b := &fakeASCBundle{
		ID:         f.allocID("bid"),
		Name:       body.Data.Attributes.Name,
		Identifier: body.Data.Attributes.Identifier,
		Platform:   body.Data.Attributes.Platform,
		SeedID:     f.teamID,
	}
	f.bundles[b.ID] = b
	writeASCJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"type": "bundleIds",
			"id":   b.ID,
			"attributes": map[string]any{
				"name":       b.Name,
				"identifier": b.Identifier,
				"platform":   b.Platform,
				"seedId":     b.SeedID,
			},
		},
	})
}

func (f *fakeASCServer) handleListBundleCaps(w http.ResponseWriter, bundleID string) {
	var data []map[string]any
	for _, c := range f.caps {
		if c.BundleID != bundleID {
			continue
		}
		attrs := map[string]any{"capabilityType": c.CapabilityType}
		if len(c.Settings) > 0 {
			attrs["settings"] = c.Settings
		}
		data = append(data, map[string]any{
			"type":       "bundleIdCapabilities",
			"id":         c.ID,
			"attributes": attrs,
		})
	}
	writeASCJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (f *fakeASCServer) handleCreateCap(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data struct {
			Attributes struct {
				CapabilityType string                 `json:"capabilityType"`
				Settings       []ascCapabilitySetting `json:"settings"`
			} `json:"attributes"`
			Relationships struct {
				BundleID struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"bundleId"`
			} `json:"relationships"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c := &fakeASCCapability{
		ID:             f.allocID("cap"),
		BundleID:       body.Data.Relationships.BundleID.Data.ID,
		CapabilityType: body.Data.Attributes.CapabilityType,
		Settings:       body.Data.Attributes.Settings,
	}
	f.caps[c.ID] = c
	writeASCJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"type": "bundleIdCapabilities",
			"id":   c.ID,
			"attributes": map[string]any{
				"capabilityType": c.CapabilityType,
				"settings":       c.Settings,
			},
		},
	})
}

func (f *fakeASCServer) handleUpdateCap(w http.ResponseWriter, r *http.Request, id string) {
	c, ok := f.caps[id]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var body struct {
		Data struct {
			Attributes struct {
				Settings []ascCapabilitySetting `json:"settings"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	c.Settings = body.Data.Attributes.Settings
	writeASCJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"type": "bundleIdCapabilities",
			"id":   c.ID,
			"attributes": map[string]any{
				"capabilityType": c.CapabilityType,
				"settings":       c.Settings,
			},
		},
	})
}

func (f *fakeASCServer) handleListCertificates(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("filter[certificateType]")
	var allow []string
	if filter != "" {
		allow = strings.Split(filter, ",")
	}
	var data []map[string]any
	for _, c := range f.certs {
		if len(allow) > 0 && !slices.Contains(allow, c.CertificateType) {
			continue
		}
		data = append(data, map[string]any{
			"type": "certificates",
			"id":   c.ID,
			"attributes": map[string]any{
				"name":               c.Name,
				"certificateType":    c.CertificateType,
				"serialNumber":       c.SerialNumber,
				"expirationDate":     c.ExpirationDate,
				"certificateContent": c.CertificateContent,
				"activated":          c.Activated,
			},
		})
	}
	writeASCJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (f *fakeASCServer) handleCreateCertificate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data struct {
			Attributes struct {
				CertificateType string `json:"certificateType"`
				CSRContent      string `json:"csrContent"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	block, _ := pem.Decode([]byte(body.Data.Attributes.CSRContent))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		http.Error(w, "invalid CSR PEM", http.StatusUnprocessableEntity)
		return
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	// Sign a self-signed certificate using a fresh issuer key carrying the CSR's public key.
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	serial := big.NewInt(int64(1000 + f.nextID + 1))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      csr.Subject,
		NotBefore:    f.now.Add(-time.Hour),
		NotAfter:     f.now.Add(365 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, csr.PublicKey, caKey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	id := f.allocID("cert")
	c := &fakeASCCert{
		ID:                 id,
		Name:               csr.Subject.CommonName,
		CertificateType:    body.Data.Attributes.CertificateType,
		SerialNumber:       strings.ToUpper(fmt.Sprintf("%x", serial)),
		ExpirationDate:     tmpl.NotAfter.Format(time.RFC3339),
		CertificateContent: base64.StdEncoding.EncodeToString(der),
		Activated:          true,
	}
	f.certs[id] = c
	writeASCJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"type": "certificates",
			"id":   c.ID,
			"attributes": map[string]any{
				"name":               c.Name,
				"certificateType":    c.CertificateType,
				"serialNumber":       c.SerialNumber,
				"expirationDate":     c.ExpirationDate,
				"certificateContent": c.CertificateContent,
				"activated":          c.Activated,
			},
		},
	})
}

func (f *fakeASCServer) handleListBundleProfiles(w http.ResponseWriter, bundleID string) {
	var data []map[string]any
	for _, p := range f.profs {
		if p.BundleID != bundleID {
			continue
		}
		data = append(data, map[string]any{
			"type": "profiles",
			"id":   p.ID,
			"attributes": map[string]any{
				"name":           p.Name,
				"profileType":    p.ProfileType,
				"profileState":   p.ProfileState,
				"profileContent": p.ProfileContent,
				"uuid":           p.UUID,
				"expirationDate": p.ExpirationDate,
			},
		})
	}
	writeASCJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (f *fakeASCServer) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data struct {
			Attributes struct {
				Name        string `json:"name"`
				ProfileType string `json:"profileType"`
			} `json:"attributes"`
			Relationships struct {
				BundleID struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"bundleId"`
				Certificates struct {
					Data []struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"certificates"`
			} `json:"relationships"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	bundle := f.bundles[body.Data.Relationships.BundleID.Data.ID]
	if bundle == nil {
		http.Error(w, "unknown bundle ID", http.StatusNotFound)
		return
	}
	// Reject duplicate active profile names (matching ASC 409 behavior).
	for _, existing := range f.profs {
		if existing.Name == body.Data.Attributes.Name {
			http.Error(w, `{"errors":[{"code":"ENTITY_ERROR.ATTRIBUTE.INVALID","title":"Duplicate profile name"}]}`, http.StatusConflict)
			return
		}
	}
	var devCerts []any
	var certIDs []string
	for _, ref := range body.Data.Relationships.Certificates.Data {
		cert := f.certs[ref.ID]
		if cert == nil {
			http.Error(w, "unknown cert", http.StatusNotFound)
			return
		}
		der, _ := base64.StdEncoding.DecodeString(cert.CertificateContent)
		devCerts = append(devCerts, der)
		certIDs = append(certIDs, ref.ID)
	}

	ents := map[string]any{
		"com.apple.developer.team-identifier": f.teamID,
	}
	if strings.HasPrefix(body.Data.Attributes.ProfileType, "MAC_") {
		ents["com.apple.application-identifier"] = f.teamID + "." + bundle.Identifier
	} else {
		ents["application-identifier"] = f.teamID + "." + bundle.Identifier
	}
	appGroup := f.assignedAppGroup
	if appGroup == "" {
		appGroup = "group.dev.example.hello"
	}
	for _, capRes := range f.caps {
		if capRes.BundleID != bundle.ID {
			continue
		}
		switch capRes.CapabilityType {
		case "APP_GROUPS":
			ents["com.apple.security.application-groups"] = []any{appGroup}
		case "APPLE_ID_AUTH":
			ents[signInWithAppleEntitlement] = []any{"Default"}
		case "ASSOCIATED_DOMAINS":
			ents[associatedDomainsEntitlement] = []any{"*"}
		case "ICLOUD":
			ents[kvStoreEntitlement] = f.teamID + "." + bundle.Identifier
			ents[icloudContainersEntitlement] = []any{"*"}
			ents[icloudServicesEntitlement] = []any{"CloudDocuments"}
		case "PUSH_NOTIFICATIONS":
			ents["aps-environment"] = "production"
		}
	}
	for _, omit := range f.omitProfileEnts[bundle.Identifier] {
		delete(ents, omit)
	}
	plistBytes := encodePlist(map[string]any{
		"Name":                  body.Data.Attributes.Name,
		"DeveloperCertificates": devCerts,
		"Entitlements":          ents,
	})
	id := f.allocID("prof")
	exp := f.now.Add(365 * 24 * time.Hour).Format(time.RFC3339)
	prof := &fakeASCProfile{
		ID:             id,
		BundleID:       bundle.ID,
		BundleIdent:    bundle.Identifier,
		Name:           body.Data.Attributes.Name,
		ProfileType:    body.Data.Attributes.ProfileType,
		ProfileState:   "ACTIVE",
		ProfileContent: base64.StdEncoding.EncodeToString(plistBytes),
		UUID:           "uuid-" + id,
		ExpirationDate: exp,
		CertIDs:        certIDs,
	}
	f.profs[id] = prof
	writeASCJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"type": "profiles",
			"id":   prof.ID,
			"attributes": map[string]any{
				"name":           prof.Name,
				"profileType":    prof.ProfileType,
				"profileState":   prof.ProfileState,
				"profileContent": prof.ProfileContent,
				"uuid":           prof.UUID,
				"expirationDate": prof.ExpirationDate,
			},
		},
	})
}

func (f *fakeASCServer) handleDeleteProfile(w http.ResponseWriter, id string) {
	if _, ok := f.profs[id]; !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	delete(f.profs, id)
	w.WriteHeader(http.StatusNoContent)
}

func writeASCJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func testSelfSignedCert(t *testing.T, cn string, serial int64) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, cert
}

func TestAppleSigningIOSWidgetsAndShareAndBuildUsesCache(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	t.Setenv(appleCertPasswordEnv, "")

	asc := newFakeASCServer(t, "TEAM123456")
	_, distCert := testSelfSignedCert(t, "Apple Distribution: Example (TEAM123456)", 42)
	distSHA := certSHA1Hex(distCert.Raw)
	asc.addCert("DISTRIBUTION", distCert, asc.now.Add(180*24*time.Hour), true)

	cacheDir := t.TempDir()
	prevCache := signingUserCacheDir
	signingUserCacheDir = func() (string, error) { return cacheDir, nil }
	t.Cleanup(func() { signingUserCacheDir = prevCache })

	p := &project{
		Dir:     t.TempDir(),
		Name:    "Hello",
		ID:      "dev.example.hello",
		Version: "1.0.0",
		Widgets: []widgetKind{{Kind: "Clock", Name: "Clock"}},
		Apple:   projectcfg.AppleConfig{ShareTypes: []string{"public.url"}},
		Updates: updatesConfig{Channel: channelStore},
		Release: true,
	}

	var out bytes.Buffer
	opts := appleSigningOptions{
		targets:       []string{"ios"},
		client:        asc.client(),
		now:           func() time.Time { return asc.now },
		keychainSHA1s: func(context.Context) ([]string, error) { return []string{distSHA}, nil },
		out:           &out,
	}

	// First run: registers all 3 bundle IDs, enables APP_GROUPS on all 3, and writes 3 profiles.
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("first runAppleSigning: %v\n%s", err, out.String())
	}
	if got := asc.posts["/v1/bundleIds"]; got != 3 {
		t.Fatalf("created %d bundle IDs, want 3", got)
	}
	if got := asc.posts["/v1/bundleIdCapabilities"]; got != 3 {
		t.Fatalf("enabled %d capabilities, want 3", got)
	}
	if got := asc.posts["/v1/profiles"]; got != 3 {
		t.Fatalf("created %d profiles, want 3", got)
	}

	// Verify all three bundle IDs have APP_GROUPS enabled and cached profiles exist.
	signingDir := filepath.Join(cacheDir, "nsgo", "signing")
	for _, id := range []string{"dev.example.hello", "dev.example.hello.widgets", "dev.example.hello.share"} {
		path := cachedAppleProfilePath(signingDir, "ios", id)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("cached profile for %s missing at %s: %v", id, path, err)
		}
	}

	// Verify signForStore uses the cached profiles automatically when sign.* is unset.
	appDir := filepath.Join(t.TempDir(), "Hello.app")
	for _, dir := range []string{
		appDir,
		filepath.Join(appDir, "PlugIns", widgetsAppex),
		filepath.Join(appDir, "PlugIns", shareAppex),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var signedTargets []string
	ctx := withProcessRunner(t, func(_ context.Context, cmd processCommand) ([]byte, error) {
		if cmd.name == "security" && slices.Contains(cmd.args, "find-identity") {
			return []byte("  1) " + distSHA + " \"Apple Distribution: Example (TEAM123456)\"\n"), nil
		}
		if cmd.name == "codesign" {
			signedTargets = append(signedTargets, cmd.args[len(cmd.args)-1])
			return nil, nil
		}
		return nil, fmt.Errorf("unexpected command: %s %v", cmd.name, cmd.args)
	})
	if err := signForStore(ctx, p, iOS, appDir); err != nil {
		t.Fatalf("signForStore with cached profiles: %v", err)
	}
	wantSigned := []string{
		filepath.Join(appDir, "PlugIns", widgetsAppex),
		filepath.Join(appDir, "PlugIns", shareAppex),
		appDir,
	}
	if !slices.Equal(signedTargets, wantSigned) {
		t.Fatalf("codesign targets = %v, want %v", signedTargets, wantSigned)
	}
	for _, dir := range wantSigned {
		if _, err := os.Stat(filepath.Join(dir, "embedded.mobileprovision")); err != nil {
			t.Errorf("missing embedded.mobileprovision in %s: %v", dir, err)
		}
	}

	// Second run: creates and modifies nothing.
	asc.resetCounts()
	out.Reset()
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("second runAppleSigning: %v\n%s", err, out.String())
	}
	if writes := asc.totalWrites(); writes != 0 {
		t.Fatalf("second run performed %d write requests (posts=%v patches=%v deletes=%v), want 0\n%s",
			writes, asc.posts, asc.patches, asc.deletes, out.String())
	}
}

func TestAppleSigningRegeneratesOnlyDeficientProfile(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	t.Setenv(appleCertPasswordEnv, "")

	asc := newFakeASCServer(t, "TEAM123456")
	_, distCert := testSelfSignedCert(t, "Apple Distribution: Example (TEAM123456)", 101)
	distSHA := certSHA1Hex(distCert.Raw)
	asc.addCert("DISTRIBUTION", distCert, asc.now.Add(180*24*time.Hour), true)

	cacheDir := t.TempDir()
	p := &project{
		Dir:     t.TempDir(),
		Name:    "Hello",
		ID:      "dev.example.hello",
		Version: "1.0.0",
		Widgets: []widgetKind{{Kind: "Clock", Name: "Clock"}},
		Apple:   projectcfg.AppleConfig{ShareTypes: []string{"public.url"}},
	}

	opts := appleSigningOptions{
		targets:       []string{"ios"},
		cacheDir:      cacheDir,
		client:        asc.client(),
		now:           func() time.Time { return asc.now },
		keychainSHA1s: func(context.Context) ([]string, error) { return []string{distSHA}, nil },
		out:           &bytes.Buffer{},
	}
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("initial runAppleSigning: %v", err)
	}

	// Snapshot the initial profile IDs for widgets and share extensions.
	profileIDByBundle := func() map[string]string {
		asc.mu.Lock()
		defer asc.mu.Unlock()
		out := map[string]string{}
		for _, prof := range asc.profs {
			out[prof.BundleIdent] = prof.ID
		}
		return out
	}
	initial := profileIDByBundle()

	// Part 1: Enable Sign in with Apple on nsgo.yaml (affects main app only).
	p.Apple.SignInWithApple = true
	asc.resetCounts()
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("runAppleSigning after adding Sign in with Apple: %v", err)
	}
	if got := asc.posts["/v1/bundleIdCapabilities"]; got != 1 {
		t.Fatalf("enabled %d capabilities, want 1 (APPLE_ID_AUTH on main app)", got)
	}
	if got := asc.posts["/v1/profiles"]; got != 1 {
		t.Fatalf("created %d profiles, want 1 (main app only)", got)
	}
	afterSignIn := profileIDByBundle()
	if afterSignIn["dev.example.hello"] == initial["dev.example.hello"] {
		t.Fatal("main app profile was not regenerated")
	}
	if afterSignIn["dev.example.hello.widgets"] != initial["dev.example.hello.widgets"] {
		t.Fatal("widgets profile was unexpectedly regenerated")
	}
	if afterSignIn["dev.example.hello.share"] != initial["dev.example.hello.share"] {
		t.Fatal("share profile was unexpectedly regenerated")
	}

	// Part 2: Capability ASSOCIATED_DOMAINS is ALREADY enabled on the bundle ID
	// in ASC, but the existing active profile lacks com.apple.developer.associated-domains.
	// Only the main app's profile should regenerate.
	asc.mu.Lock()
	var mainBundleResID string
	for _, b := range asc.bundles {
		if b.Identifier == "dev.example.hello" {
			mainBundleResID = b.ID
		}
	}
	capID := asc.allocID("cap")
	asc.caps[capID] = &fakeASCCapability{
		ID:             capID,
		BundleID:       mainBundleResID,
		CapabilityType: "ASSOCIATED_DOMAINS",
	}
	asc.mu.Unlock()

	p.AppLinks = []string{"example.com"}
	asc.resetCounts()
	var out bytes.Buffer
	opts.out = &out
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("runAppleSigning when profile lacks entitlement: %v\n%s", err, out.String())
	}
	if got := asc.posts["/v1/bundleIdCapabilities"]; got != 0 {
		t.Fatalf("expected 0 capability creates (already enabled), got %d", got)
	}
	if got := asc.posts["/v1/profiles"]; got != 1 {
		t.Fatalf("expected 1 regenerated profile (main app only), got %d\n%s", got, out.String())
	}
	afterLinks := profileIDByBundle()
	if afterLinks["dev.example.hello"] == afterSignIn["dev.example.hello"] {
		t.Fatal("main app profile was not regenerated when lacking associated-domains")
	}
	if afterLinks["dev.example.hello.widgets"] != initial["dev.example.hello.widgets"] {
		t.Fatal("widgets profile was unexpectedly regenerated")
	}
	if afterLinks["dev.example.hello.share"] != initial["dev.example.hello.share"] {
		t.Fatal("share profile was unexpectedly regenerated")
	}
	if !strings.Contains(out.String(), "regenerate IOS_APP_STORE profile for dev.example.hello (profile lacks com.apple.developer.associated-domains)") {
		t.Fatalf("expected plan output to explain missing entitlement, got:\n%s", out.String())
	}

	// Next run should create nothing.
	asc.resetCounts()
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("idempotent run after regeneration: %v", err)
	}
	if asc.totalWrites() != 0 {
		t.Fatalf("expected 0 writes on subsequent run, got %d", asc.totalWrites())
	}
}

func TestAppleSigningDryRunMutatesNothing(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	t.Setenv(appleCertPasswordEnv, "")

	asc := newFakeASCServer(t, "TEAM123456")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	p := &project{
		Dir:     t.TempDir(),
		Name:    "Hello",
		ID:      "dev.example.hello",
		Version: "1.0.0",
		Widgets: []widgetKind{{Kind: "Clock", Name: "Clock"}},
	}

	var out bytes.Buffer
	err := runAppleSigning(t.Context(), p, appleSigningOptions{
		targets:  []string{"ios"},
		dryRun:   true,
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &out,
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if asc.totalWrites() != 0 {
		t.Fatalf("dry-run made %d write requests, want 0", asc.totalWrites())
	}
	if _, err := os.Stat(cacheDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run created cache directory %s", cacheDir)
	}
	planText := out.String()
	for _, want := range []string{
		"dry-run",
		"create bundle ID dev.example.hello (IOS)",
		"create bundle ID dev.example.hello.widgets (IOS)",
		"enable capability APP_GROUPS",
		"create distribution certificate (DISTRIBUTION from CSR)",
		"create IOS_APP_STORE profile for dev.example.hello",
	} {
		if !strings.Contains(planText, want) {
			t.Errorf("dry-run plan missing %q:\n%s", want, planText)
		}
	}
}

func TestAppleSigningEnvP12AndMacOSInstaller(t *testing.T) {
	distP12 := filepath.Join("apk", "testdata", "modern.p12")
	instP12 := filepath.Join("apk", "testdata", "keytool.p12")
	distBytes, err := os.ReadFile(distP12)
	if err != nil {
		t.Fatal(err)
	}
	instBytes, err := os.ReadFile(instP12)
	if err != nil {
		t.Fatal(err)
	}
	distKey, err := apk.ReadKeystore(distBytes, "secret123", "", "")
	if err != nil {
		t.Fatal(err)
	}
	instKey, err := apk.ReadKeystore(instBytes, "secret123", "", "")
	if err != nil {
		t.Fatal(err)
	}

	asc := newFakeASCServer(t, "TEAM999999")
	// Add an unrelated cert with a later expiration to prove the env .p12 wins.
	_, otherCert := testSelfSignedCert(t, "Other Distribution", 999)
	asc.addCert("MAC_APP_DISTRIBUTION", otherCert, asc.now.Add(700*24*time.Hour), true)
	matchedDist := asc.addCert("DISTRIBUTION", distKey.Cert, asc.now.Add(180*24*time.Hour), true)
	asc.addCert("MAC_INSTALLER_DISTRIBUTION", instKey.Cert, asc.now.Add(180*24*time.Hour), true)

	t.Setenv(appleCertEnv, distP12)
	t.Setenv(appleCertPasswordEnv, "secret123")
	t.Setenv(appleInstallerCertEnv, base64.StdEncoding.EncodeToString(instBytes))
	t.Setenv(appleInstallerCertPasswordEnv, "secret123")

	cacheDir := t.TempDir()
	p := &project{
		Dir:                t.TempDir(),
		Name:               "MacApp",
		ID:                 "dev.example.macapp",
		Version:            "1.0.0",
		Widgets:            []widgetKind{{Kind: "Clock", Name: "Clock"}},
		QuickLook:          &projectcfg.QuickLook{Main: "./cmd/ql", ID: "dev.example.macapp.quicklook"},
		QuickLookThumbnail: &projectcfg.QuickLook{Main: "./cmd/qlt", ID: "dev.example.macapp.thumbnail"},
		Apple:              projectcfg.AppleConfig{SignInWithApple: true},
		Cloud:              cloudConfig{KVStore: true, Containers: []string{"iCloud.dev.example.macapp"}},
	}
	asc.assignedAppGroup = "group.dev.example.macapp"

	var out bytes.Buffer
	err = runAppleSigning(t.Context(), p, appleSigningOptions{
		targets:  []string{"macos"},
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &out,
	})
	if err != nil {
		t.Fatalf("macos runAppleSigning: %v\n%s", err, out.String())
	}
	if asc.posts["/v1/certificates"] != 0 {
		t.Fatalf("expected 0 created certificates, got %d", asc.posts["/v1/certificates"])
	}
	// Every created profile must be bound to matchedDist, not otherCert.
	for _, prof := range asc.profs {
		if !slices.Equal(prof.CertIDs, []string{matchedDist.ID}) {
			t.Errorf("profile %s cert IDs = %v, want [%s]", prof.BundleIdent, prof.CertIDs, matchedDist.ID)
		}
		if prof.ProfileType != "MAC_APP_STORE" {
			t.Errorf("profile %s type = %s, want MAC_APP_STORE", prof.BundleIdent, prof.ProfileType)
		}
	}

	// Verify withCachedAppleProfilesFrom fills unset fields and preserves explicit overrides.
	p.Sign.QuickLookProfile = "/explicit/custom.provisionprofile"
	filled := p.withCachedAppleProfilesFrom("macos", cacheDir)
	if filled.Sign.MacOSProfile != cachedAppleProfilePath(cacheDir, "macos", "dev.example.macapp") {
		t.Errorf("MacOSProfile = %q", filled.Sign.MacOSProfile)
	}
	if filled.Sign.WidgetsProfile != cachedAppleProfilePath(cacheDir, "macos", "dev.example.macapp.widgets") {
		t.Errorf("WidgetsProfile = %q", filled.Sign.WidgetsProfile)
	}
	if filled.Sign.QuickLookProfile != "/explicit/custom.provisionprofile" {
		t.Errorf("explicit QuickLookProfile was overwritten: %q", filled.Sign.QuickLookProfile)
	}
	if filled.Sign.QuickLookThumbnailProfile != cachedAppleProfilePath(cacheDir, "macos", "dev.example.macapp.thumbnail") {
		t.Errorf("QuickLookThumbnailProfile = %q", filled.Sign.QuickLookThumbnailProfile)
	}

	// Unmatched .p12 in env must fail with a clear error.
	t.Setenv(appleCertEnv, instP12) // installer cert is not a distribution cert
	err = runAppleSigning(t.Context(), p, appleSigningOptions{
		targets:  []string{"macos"},
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &bytes.Buffer{},
	})
	if err == nil || !strings.Contains(err.Error(), "not an active") {
		t.Fatalf("expected unmatched env certificate error, got: %v", err)
	}
}

func TestAppleSigningCreatesCertificatesFromCSR(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	t.Setenv(appleInstallerCertEnv, "")

	asc := newFakeASCServer(t, "TEAM777777")
	// Add only an expired distribution cert to verify it is ignored.
	_, expiredCert := testSelfSignedCert(t, "Expired Dist", 7)
	asc.addCert("DISTRIBUTION", expiredCert, asc.now.Add(-24*time.Hour), true)

	cacheDir := t.TempDir()
	p := &project{
		Dir:     t.TempDir(),
		Name:    "CSRApp",
		ID:      "dev.example.csrapp",
		Version: "1.0.0",
	}

	var out bytes.Buffer
	err := runAppleSigning(t.Context(), p, appleSigningOptions{
		targets:  []string{"macos"},
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &out,
	})
	if err != nil {
		t.Fatalf("runAppleSigning CSR creation: %v\n%s", err, out.String())
	}
	if got := asc.posts["/v1/certificates"]; got != 2 {
		t.Fatalf("created %d certificates, want 2 (DISTRIBUTION and MAC_INSTALLER_DISTRIBUTION)", got)
	}
	if !strings.Contains(out.String(), "private key saved to") {
		t.Fatalf("output did not print where to keep the private key:\n%s", out.String())
	}
	certDir := filepath.Join(cacheDir, "certificates")
	entries, err := os.ReadDir(certDir)
	if err != nil {
		t.Fatalf("read certificates dir: %v", err)
	}
	var keys, csrs, cers int
	for _, e := range entries {
		switch filepath.Ext(e.Name()) {
		case ".key":
			keys++
		case ".csr":
			csrs++
		case ".cer":
			cers++
		}
	}
	if keys != 2 || csrs != 2 || cers != 2 {
		t.Fatalf("expected 2 .key, 2 .csr, 2 .cer files, got key=%d csr=%d cer=%d", keys, csrs, cers)
	}
}

func TestAppleSigningPaginationAndPrefixFilter(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	asc := newFakeASCServer(t, "TEAM123456")
	asc.bundlePageSize = 1 // force multi-page responses
	_, distCert := testSelfSignedCert(t, "Dist", 55)
	asc.addCert("DISTRIBUTION", distCert, asc.now.Add(180*24*time.Hour), true)

	// Pre-populate both base and extension bundle IDs.
	asc.bundles["bid-ext"] = &fakeASCBundle{ID: "bid-ext", Name: "Hello Widgets", Identifier: "dev.example.hello.widgets", Platform: "IOS", SeedID: "TEAM123456"}
	asc.bundles["bid-main"] = &fakeASCBundle{ID: "bid-main", Name: "Hello", Identifier: "dev.example.hello", Platform: "UNIVERSAL", SeedID: "TEAM123456"}

	found, err := asc.client().listBundleIDsByIdentifier(t.Context(), "dev.example.hello")
	if err != nil {
		t.Fatalf("listBundleIDsByIdentifier: %v", err)
	}
	if len(found) != 1 || found[0].ID != "bid-main" {
		t.Fatalf("listBundleIDsByIdentifier returned %+v, want [bid-main]", found)
	}
}

func TestDecodeProfilePlistPureAndHelpers(t *testing.T) {
	xmlPlist := encodePlist(map[string]any{
		"Name": "Test",
		"Entitlements": map[string]any{
			"application-identifier": "TEAM123456.dev.example.hello",
		},
	})
	// Wrap the XML plist in valid CMS SignedData DER bytes.
	cmsWrapped := buildTestCMSDefinite(xmlPlist)

	decoded, err := decodeProfilePlistPure(cmsWrapped)
	if err != nil {
		t.Fatalf("decodeProfilePlistPure: %v", err)
	}
	if decoded["Name"] != "Test" {
		t.Fatalf("decoded Name = %v, want Test", decoded["Name"])
	}

	// Verify 64-rune profile name limit and attempt uniqueness.
	longID := "dev.example.very.long.organization.subdomain.application.identifier.widgets"
	n0 := generatedASCProfileName(longID, "IOS_APP_STORE", 0)
	n1 := generatedASCProfileName(longID, "IOS_APP_STORE", 1)
	if len([]rune(n0)) > ascMaxProfileNameLength || len([]rune(n1)) > ascMaxProfileNameLength {
		t.Fatalf("profile names exceeded %d runes: %q (%d), %q (%d)", ascMaxProfileNameLength, n0, len([]rune(n0)), n1, len([]rune(n1)))
	}
	if n0 == n1 {
		t.Fatalf("rotated profile names collided: %q", n0)
	}
}

func TestAppleSigningSpecsAllExtensions(t *testing.T) {
	p := &project{
		Name:           "Full",
		ID:             "dev.example.full",
		Widgets:        []widgetKind{{Kind: "W", Name: "W"}},
		LiveActivities: liveActivities{Enabled: true},
		AppClip:        &appClip{Name: "FullClip", ID: "dev.example.full.Clip", Main: "./clip", Domains: []string{"example.com"}},
		Keyboard:       &projectcfg.Keyboard{Main: "./kbd", ID: "dev.example.full.keyboard", Name: "FullKbd", OpenAccess: true},
		Apple: projectcfg.AppleConfig{
			AppGroup:        "group.dev.example.full",
			ShareTypes:      []string{"public.plain-text"},
			SignInWithApple: true,
			Purchases:       true,
		},
		AppLinks: []string{"example.com"},
		Cloud:    cloudConfig{KVStore: true, Containers: []string{"iCloud.dev.example.full"}},
		Mobile: projectcfg.MobileConfig{
			AssetPacks: []assetPackConfig{{Name: "levels", Dir: "levels", Delivery: "install-time"}},
		},
	}

	iosSpecs := p.appleSigningSpecs([]string{"ios"}, "/cache")
	wantIOS := []string{
		"dev.example.full",
		"dev.example.full.widgets",
		"dev.example.full.share",
		"dev.example.full.Clip",
		"dev.example.full.assetdownloader",
		"dev.example.full.keyboard",
	}
	var gotIOS []string
	for _, s := range iosSpecs {
		gotIOS = append(gotIOS, s.bundleID)
	}
	if !slices.Equal(gotIOS, wantIOS) {
		t.Fatalf("iOS bundle IDs = %v, want %v", gotIOS, wantIOS)
	}

	watchSpecs := p.appleSigningSpecs([]string{"watchos"}, "/cache")
	if len(watchSpecs) != 2 || watchSpecs[0].bundleID != "dev.example.full" || watchSpecs[1].bundleID != "dev.example.full.watchkitapp" {
		t.Fatalf("watchOS specs = %+v", watchSpecs)
	}

	tvSpecs := p.appleSigningSpecs([]string{"tvos"}, "/cache")
	if len(tvSpecs) != 1 || tvSpecs[0].profileType != "TVOS_APP_STORE" {
		t.Fatalf("tvOS specs = %+v", tvSpecs)
	}
}

// An app that updates its Live Activities only itself needs no push capability, unless apple.push asks for it.
func TestAppleSigningPush(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		push     *bool
		messages bool
		want     bool
	}{{nil, false, true}, {&yes, false, true}, {&no, false, false}, {&no, true, true}} {
		p := &project{ID: "dev.example.app", LiveActivities: liveActivities{Enabled: true, Push: tc.push}}
		p.Apple.Push = tc.messages
		app := p.appleSigningSpecs([]string{"ios"}, "/cache")[0]
		if got := slices.ContainsFunc(app.capabilities, func(c ascCapabilitySpec) bool { return c.capabilityType == "PUSH_NOTIFICATIONS" }); got != tc.want || app.requirePush != tc.want {
			t.Errorf("push %v, apple.push %v: capability %v, profile needs it %v, want %v", tc.push, tc.messages, got, app.requirePush, tc.want)
		}
	}
}

func TestAppleSigningMultiTargetIOSAndMacOS(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	t.Setenv(appleInstallerCertEnv, "")

	asc := newFakeASCServer(t, "TEAM123456")
	_, distCert := testSelfSignedCert(t, "Apple Distribution", 11)
	_, instCert := testSelfSignedCert(t, "Mac Installer Distribution", 12)
	asc.addCert("DISTRIBUTION", distCert, asc.now.Add(180*24*time.Hour), true)
	asc.addCert("MAC_INSTALLER_DISTRIBUTION", instCert, asc.now.Add(180*24*time.Hour), true)

	cacheDir := t.TempDir()
	p := &project{
		Dir:     t.TempDir(),
		Name:    "Hello",
		ID:      "dev.example.hello",
		Version: "1.0.0",
		Widgets: []widgetKind{{Kind: "Clock", Name: "Clock"}},
		Apple:   projectcfg.AppleConfig{ShareTypes: []string{"public.url"}},
	}

	opts := appleSigningOptions{
		targets:  []string{"ios", "macos"},
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &bytes.Buffer{},
	}
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("multi-target runAppleSigning: %v", err)
	}

	// Shared bundle IDs must be registered as UNIVERSAL; iOS-only share as IOS.
	platforms := map[string]string{}
	for _, b := range asc.bundles {
		platforms[b.Identifier] = b.Platform
	}
	if platforms["dev.example.hello"] != "UNIVERSAL" {
		t.Errorf("main platform = %q, want UNIVERSAL", platforms["dev.example.hello"])
	}
	if platforms["dev.example.hello.widgets"] != "UNIVERSAL" {
		t.Errorf("widgets platform = %q, want UNIVERSAL", platforms["dev.example.hello.widgets"])
	}
	if platforms["dev.example.hello.share"] != "IOS" {
		t.Errorf("share platform = %q, want IOS", platforms["dev.example.hello.share"])
	}

	// Verify both iOS .mobileprovision and macOS .provisionprofile files exist.
	for _, path := range []string{
		cachedAppleProfilePath(cacheDir, "ios", "dev.example.hello"),
		cachedAppleProfilePath(cacheDir, "ios", "dev.example.hello.widgets"),
		cachedAppleProfilePath(cacheDir, "ios", "dev.example.hello.share"),
		cachedAppleProfilePath(cacheDir, "macos", "dev.example.hello"),
		cachedAppleProfilePath(cacheDir, "macos", "dev.example.hello.widgets"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("missing cached profile %s: %v", path, err)
		}
	}

	// Second run creates nothing.
	asc.resetCounts()
	if err := runAppleSigning(t.Context(), p, opts); err != nil {
		t.Fatalf("second multi-target run: %v", err)
	}
	if asc.totalWrites() != 0 {
		t.Fatalf("second run performed %d writes, want 0", asc.totalWrites())
	}
}

func TestAppleSigningInvalidProfileAndNameConflictRetry(t *testing.T) {
	t.Setenv(appleCertEnv, "")
	asc := newFakeASCServer(t, "TEAM123456")
	_, distCert := testSelfSignedCert(t, "Apple Distribution", 21)
	asc.addCert("DISTRIBUTION", distCert, asc.now.Add(180*24*time.Hour), true)

	// Pre-populate bundle ID with an INVALID profile AND an unrelated profile
	// holding the default generated profile name to trigger 409 name rotation.
	asc.bundles["bid-1"] = &fakeASCBundle{ID: "bid-1", Name: "Hello", Identifier: "dev.example.hello", Platform: "IOS", SeedID: "TEAM123456"}
	asc.profs["prof-invalid"] = &fakeASCProfile{
		ID:             "prof-invalid",
		BundleID:       "bid-1",
		BundleIdent:    "dev.example.hello",
		Name:           "Old Invalid",
		ProfileType:    "IOS_APP_STORE",
		ProfileState:   "INVALID",
		ExpirationDate: asc.now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
	}
	asc.profs["prof-collider"] = &fakeASCProfile{
		ID:             "prof-collider",
		BundleID:       "bid-other",
		BundleIdent:    "dev.example.other",
		Name:           generatedASCProfileName("dev.example.hello", "IOS_APP_STORE", 0),
		ProfileType:    "IOS_APP_STORE",
		ProfileState:   "ACTIVE",
		ExpirationDate: asc.now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
	}

	cacheDir := t.TempDir()
	p := &project{
		Dir:     t.TempDir(),
		Name:    "Hello",
		ID:      "dev.example.hello",
		Version: "1.0.0",
	}
	if err := runAppleSigning(t.Context(), p, appleSigningOptions{
		targets:  []string{"ios"},
		cacheDir: cacheDir,
		client:   asc.client(),
		now:      func() time.Time { return asc.now },
		out:      &bytes.Buffer{},
	}); err != nil {
		t.Fatalf("runAppleSigning with invalid profile + 409 retry: %v", err)
	}
	if _, stillThere := asc.profs["prof-invalid"]; stillThere {
		t.Fatal("stale INVALID profile was not deleted")
	}
	if asc.posts["/v1/profiles"] != 2 {
		t.Fatalf("expected 2 POST /v1/profiles attempts (1 conflict + 1 retry), got %d", asc.posts["/v1/profiles"])
	}
}

func TestResolveAppleSignTargets(t *testing.T) {
	p := &project{
		Build: projectcfg.BuildConfig{Targets: []string{"macos_arm64", "macos_x64", "ios", "windows_x64", "web"}},
	}
	got, err := resolveAppleSignTargets(p, nil)
	if err != nil {
		t.Fatalf("resolveAppleSignTargets default: %v", err)
	}
	if !slices.Equal(got, []string{"macos", "ios"}) {
		t.Fatalf("got %v, want [macos ios]", got)
	}
	if _, err := resolveAppleSignTargets(p, []string{"android"}); err == nil {
		t.Fatal("expected error for unsupported target android")
	}
	p.Build.Targets = []string{"linux_x64", "web"}
	if _, err := resolveAppleSignTargets(p, nil); err == nil {
		t.Fatal("expected error when build.targets has no Apple targets")
	}
}
