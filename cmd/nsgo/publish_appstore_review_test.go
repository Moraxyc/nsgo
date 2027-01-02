package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeASCState struct {
	mu sync.Mutex

	platform             string
	versionString        string
	versionState         string
	versionReleaseType   string
	versionEarliestDate  string
	patchedNotes         []string
	hasPriorLiveVersion  bool
	attachedBuild        *fakeASCBuild
	availableBuilds      []fakeASCBuild
	encryptionDecl       *ascEncryptionDeclaration
	reviewDetail         *ascReviewDetail
	existingAttachments  []string
	localizations        []ascVersionLocalization
	screenshotsByLoc     map[string]int
	ageRating            map[string]any
	ageRatingMissing     bool
	openSubmissions      []fakeASCSubmission
	itemStates           []string
	resolved             int
	swapOnResolve        bool
	failReviewDetailBody string

	// Recorded mutations.
	writeCount          int
	attachedBuildIDs    []string
	updatedReleaseType  string
	updatedEarliestDate string
	createdDetailAttrs  map[string]any
	updatedDetailAttrs  map[string]any
	deletedAttachments  []string
	uploadedAttachments map[string][]byte
	committedAttachMD5  map[string]string
	createdSubmissions  []string
	createdItems        [][2]string // [subID, versionID]
	submittedIDs        []string
	canceledIDs         []string
	lastBuildQuery      string
}

type fakeASCBuild struct {
	ID                      string
	Version                 string
	Platform                string
	PreReleaseVersion       string
	ProcessingState         string
	Expired                 bool
	UsesNonExemptEncryption *bool
}

type fakeASCSubmission struct {
	ID        string
	State     string
	VersionID string
}

func completeAgeRatingAttrs() map[string]any {
	attrs := make(map[string]any, len(requiredAgeRatingBools)+len(requiredAgeRatingLevels))
	for _, k := range requiredAgeRatingBools {
		attrs[k] = false
	}
	for _, k := range requiredAgeRatingLevels {
		attrs[k] = "NONE"
	}
	return attrs
}

func newReadyFakeASCState() *fakeASCState {
	return &fakeASCState{
		platform:      "IOS",
		versionString: "1.4.0",
		versionState:  "PREPARE_FOR_SUBMISSION",
		availableBuilds: []fakeASCBuild{
			{
				ID:                      "build-42",
				Version:                 "42",
				Platform:                "IOS",
				PreReleaseVersion:       "1.4.0",
				ProcessingState:         "VALID",
				Expired:                 false,
				UsesNonExemptEncryption: new(false),
			},
		},
		localizations: []ascVersionLocalization{
			{
				ID:          "verloc-en",
				Locale:      "en-US",
				Description: "Fast local-first notes.",
				Keywords:    "notes,markdown",
				SupportURL:  "https://example.com/support",
				WhatsNew:    "Bug fixes.",
			},
		},
		screenshotsByLoc:    map[string]int{"verloc-en": 2},
		ageRating:           completeAgeRatingAttrs(),
		uploadedAttachments: map[string][]byte{},
		committedAttachMD5:  map[string]string{},
	}
}

func startFakeASCServer(t *testing.T, st *fakeASCState) (*httptest.Server, *appStoreClient) {
	t.Helper()
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "REVKEY1234"
	const issuer = "issuer-review-0001"

	var srv *httptest.Server
	attachSeq := 0
	subSeq := 0

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()

		if strings.HasPrefix(r.URL.Path, "/upload/") {
			st.writeCount++
			data, _ := io.ReadAll(r.Body)
			id := strings.TrimPrefix(r.URL.Path, "/upload/")
			st.uploadedAttachments[id] = append(st.uploadedAttachments[id], data...)
			w.WriteHeader(http.StatusOK)
			return
		}

		verifyES256JWT(t, r.Header.Get("Authorization"), &ecKey.PublicKey, keyID, issuer)
		w.Header().Set("Content-Type", "application/json")

		if r.Method != http.MethodGet {
			st.writeCount++
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "app-1", "type": "apps", "attributes": map[string]any{"bundleId": r.URL.Query().Get("filter[bundleId]")}}},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app-1/appStoreVersions":
			q := r.URL.Query()
			if vs := q.Get("filter[versionString]"); vs != "" {
				if vs == st.versionString && q.Get("filter[platform]") == st.platform {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"data": []map[string]any{{
							"id":   "ver-1",
							"type": "appStoreVersions",
							"attributes": map[string]any{
								"platform":            st.platform,
								"versionString":       st.versionString,
								"appStoreState":       st.versionState,
								"appVersionState":     st.versionState,
								"releaseType":         st.versionReleaseType,
								"earliestReleaseDate": st.versionEarliestDate,
							},
						}},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
				}
				return
			}
			versions := []map[string]any{{
				"id":   "ver-1",
				"type": "appStoreVersions",
				"attributes": map[string]any{
					"appStoreState":   st.versionState,
					"appVersionState": st.versionState,
				},
			}}
			if st.hasPriorLiveVersion {
				versions = append(versions, map[string]any{
					"id":   "ver-0",
					"type": "appStoreVersions",
					"attributes": map[string]any{
						"appStoreState":   "READY_FOR_SALE",
						"appVersionState": "READY_FOR_SALE",
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": versions})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app-1/reviewSubmissions":
			data := make([]map[string]any, 0, len(st.openSubmissions))
			for _, sub := range st.openSubmissions {
				item := map[string]any{
					"id":   sub.ID,
					"type": "reviewSubmissions",
					"attributes": map[string]any{
						"state": sub.State,
					},
				}
				if sub.VersionID != "" {
					item["relationships"] = map[string]any{
						"appStoreVersionForReview": map[string]any{
							"data": map[string]any{"type": "appStoreVersions", "id": sub.VersionID},
						},
					}
				}
				data = append(data, item)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/reviewSubmissions/sub-x":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "sub-x", "type": "reviewSubmissions", "attributes": map[string]string{"state": st.openSubmissions[0].State}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/reviewSubmissions/sub-x/items":
			items := []map[string]any{}
			for _, state := range st.itemStates {
				items = append(items, map[string]any{"id": "item-1", "type": "reviewSubmissionItems", "attributes": map[string]string{"state": state}, "relationships": map[string]any{"appStoreVersion": map[string]any{"data": map[string]string{"type": "appStoreVersions", "id": "ver-1"}}}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
		case r.Method == http.MethodPatch && r.URL.Path == "/v1/reviewSubmissionItems/item-1":
			var req struct {
				Data struct {
					ID         string
					Attributes struct{ Resolved bool }
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Data.Attributes.Resolved || req.Data.ID != "item-1" || st.createdDetailAttrs == nil {
				t.Error("resolved without review details or correct item")
			}
			st.resolved++
			st.itemStates = []string{"READY_FOR_REVIEW"}
			st.versionState = "READY_FOR_REVIEW"
			if st.swapOnResolve {
				st.attachedBuild.ID = "other-build"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "item-1", "type": "reviewSubmissionItems", "attributes": map[string]string{"state": "READY_FOR_REVIEW"}}})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/appStoreVersions/ver-1/build":
			if st.attachedBuild == nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": nil})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": encodeFakeBuild(*st.attachedBuild),
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/builds":
			st.lastBuildQuery = r.URL.RawQuery
			q := r.URL.Query()
			wantVer := q.Get("filter[version]")
			wantPlat := q.Get("filter[preReleaseVersion.platform]")
			wantPreVer := q.Get("filter[preReleaseVersion.version]")
			matched := []map[string]any{}
			for _, b := range st.availableBuilds {
				if b.Version != wantVer || b.Platform != wantPlat {
					continue
				}
				if wantPreVer != "" && b.PreReleaseVersion != wantPreVer {
					continue
				}
				matched = append(matched, encodeFakeBuild(b))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": matched})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/builds/") && strings.HasSuffix(r.URL.Path, "/appEncryptionDeclaration"):
			if st.encryptionDecl == nil {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"code": "NOT_FOUND", "title": "Not Found"}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":   st.encryptionDecl.ID,
					"type": "appEncryptionDeclarations",
					"attributes": map[string]any{
						"appEncryptionDeclarationState": st.encryptionDecl.State,
					},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/appStoreVersions/ver-1/appStoreReviewDetail":
			if st.reviewDetail == nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": nil})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":   st.reviewDetail.ID,
					"type": "appStoreReviewDetails",
					"attributes": map[string]any{
						"contactFirstName":    st.reviewDetail.ContactFirstName,
						"contactLastName":     st.reviewDetail.ContactLastName,
						"contactEmail":        st.reviewDetail.ContactEmail,
						"contactPhone":        st.reviewDetail.ContactPhone,
						"demoAccountRequired": st.reviewDetail.DemoAccountRequired,
						"demoAccountName":     st.reviewDetail.DemoAccountName,
						"demoAccountPassword": st.reviewDetail.DemoAccountPassword,
						"notes":               st.reviewDetail.Notes,
					},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/appStoreVersions/ver-1/appStoreVersionLocalizations":
			locs := make([]map[string]any, 0, len(st.localizations))
			for _, l := range st.localizations {
				locs = append(locs, map[string]any{
					"id":   l.ID,
					"type": "appStoreVersionLocalizations",
					"attributes": map[string]any{
						"locale":      l.Locale,
						"description": l.Description,
						"keywords":    l.Keywords,
						"supportUrl":  l.SupportURL,
						"whatsNew":    l.WhatsNew,
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": locs})

		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/appScreenshotSets"):
			parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
			locID := parts[2]
			n := st.screenshotsByLoc[locID]
			if n == 0 {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}, "included": []any{}})
				return
			}
			inc := make([]map[string]any, 0, n)
			refs := make([]map[string]any, 0, n)
			for i := range n {
				id := locID + "-shot-" + strconv.Itoa(i+1)
				inc = append(inc, map[string]any{"type": "appScreenshots", "id": id})
				refs = append(refs, map[string]any{"type": "appScreenshots", "id": id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id":   "sset-" + locID,
					"type": "appScreenshotSets",
					"relationships": map[string]any{
						"appScreenshots": map[string]any{"data": refs},
					},
				}},
				"included": inc,
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v1/apps/app-1/appInfos":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id":         "info-1",
					"type":       "appInfos",
					"attributes": map[string]any{"appStoreState": "PREPARE_FOR_SUBMISSION"},
				}},
			})

		case r.Method == http.MethodGet && (r.URL.Path == "/v1/appInfos/info-1/ageRatingDeclaration" || r.URL.Path == "/v1/appStoreVersions/ver-1/ageRatingDeclaration"):
			if st.ageRatingMissing {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"errors": []map[string]string{{"code": "NOT_FOUND"}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":         "age-1",
					"type":       "ageRatingDeclarations",
					"attributes": st.ageRating,
				},
			})

		case r.Method == http.MethodPatch && r.URL.Path == "/v1/appStoreVersions/ver-1/relationships/build":
			var body struct {
				Data struct {
					Type string `json:"type"`
					ID   string `json:"id"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Data.Type != "builds" {
				t.Errorf("attach build type = %q, want builds", body.Data.Type)
			}
			st.attachedBuildIDs = append(st.attachedBuildIDs, body.Data.ID)
			for i := range st.availableBuilds {
				if st.availableBuilds[i].ID == body.Data.ID {
					b := st.availableBuilds[i]
					st.attachedBuild = &b
				}
			}
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodPatch && r.URL.Path == "/v1/appStoreVersions/ver-1":
			var body struct {
				Data struct {
					Attributes map[string]any `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if rt, ok := body.Data.Attributes["releaseType"].(string); ok {
				st.updatedReleaseType = rt
				st.versionReleaseType = rt
			}
			if ed, ok := body.Data.Attributes["earliestReleaseDate"].(string); ok {
				st.updatedEarliestDate = ed
				st.versionEarliestDate = ed
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "ver-1", "type": "appStoreVersions"}})

		case r.Method == http.MethodPatch && r.URL.Path == "/v1/appStoreVersionLocalizations/verloc-en":
			var req ascSingleResponse
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Data.ID != "verloc-en" || req.Data.Type != "appStoreVersionLocalizations" || len(req.Data.Attributes) != 1 {
				t.Error("expected only a whatsNew patch")
			}
			st.patchedNotes = append(st.patchedNotes, ascResAttrString(req.Data, "whatsNew"))
			_ = json.NewEncoder(w).Encode(req)

		case r.Method == http.MethodPost && r.URL.Path == "/v1/appStoreReviewDetails":
			if st.failReviewDetailBody != "" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(st.failReviewDetailBody))
				return
			}
			var body struct {
				Data struct {
					Attributes map[string]any `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.createdDetailAttrs = body.Data.Attributes
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "revdetail-new", "type": "appStoreReviewDetails"}})

		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/appStoreReviewDetails/"):
			if st.failReviewDetailBody != "" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(st.failReviewDetailBody))
				return
			}
			var body struct {
				Data struct {
					Attributes map[string]any `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.updatedDetailAttrs = body.Data.Attributes
			id := filepath.Base(r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "type": "appStoreReviewDetails"}})

		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/appStoreReviewAttachments"):
			items := make([]map[string]any, 0, len(st.existingAttachments))
			for _, id := range st.existingAttachments {
				items = append(items, map[string]any{"id": id, "type": "appStoreReviewAttachments", "attributes": map[string]any{"fileName": "proof.txt", "sourceFileChecksum": st.committedAttachMD5[id], "assetDeliveryState": map[string]string{"state": "COMPLETE"}}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": items})

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/appStoreReviewAttachments/"):
			st.deletedAttachments = append(st.deletedAttachments, filepath.Base(r.URL.Path))
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodPost && r.URL.Path == "/v1/appStoreReviewAttachments":
			var body struct {
				Data struct {
					Attributes struct {
						FileName string `json:"fileName"`
						FileSize int64  `json:"fileSize"`
					} `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			attachSeq++
			id := "revatt-" + strconv.Itoa(attachSeq)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":   id,
					"type": "appStoreReviewAttachments",
					"attributes": map[string]any{
						"uploadOperations": []map[string]any{{
							"method": "PUT",
							"url":    srv.URL + "/upload/" + id,
							"offset": 0,
							"length": body.Data.Attributes.FileSize,
						}},
					},
				},
			})

		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/appStoreReviewAttachments/"):
			id := filepath.Base(r.URL.Path)
			var body struct {
				Data struct {
					Attributes struct {
						Uploaded           bool   `json:"uploaded"`
						SourceFileChecksum string `json:"sourceFileChecksum"`
					} `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.committedAttachMD5[id] = body.Data.Attributes.SourceFileChecksum
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

		case r.Method == http.MethodPost && r.URL.Path == "/v1/reviewSubmissions":
			var body struct {
				Data struct {
					Attributes struct {
						Platform string `json:"platform"`
					} `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			subSeq++
			id := "sub-" + strconv.Itoa(subSeq)
			st.createdSubmissions = append(st.createdSubmissions, body.Data.Attributes.Platform)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":         id,
					"type":       "reviewSubmissions",
					"attributes": map[string]any{"state": "READY_FOR_REVIEW"},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/v1/reviewSubmissionItems":
			var body struct {
				Data struct {
					Relationships struct {
						ReviewSubmission struct {
							Data struct {
								ID string `json:"id"`
							} `json:"data"`
						} `json:"reviewSubmission"`
						AppStoreVersion struct {
							Data struct {
								ID string `json:"id"`
							} `json:"data"`
						} `json:"appStoreVersion"`
					} `json:"relationships"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.createdItems = append(st.createdItems, [2]string{
				body.Data.Relationships.ReviewSubmission.Data.ID,
				body.Data.Relationships.AppStoreVersion.Data.ID,
			})
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": "item-1", "type": "reviewSubmissionItems"}})

		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/reviewSubmissions/"):
			id := filepath.Base(r.URL.Path)
			var body struct {
				Data struct {
					Attributes struct {
						Submitted *bool `json:"submitted"`
						Canceled  *bool `json:"canceled"`
					} `json:"attributes"`
				} `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Data.Attributes.Submitted != nil && *body.Data.Attributes.Submitted {
				st.submittedIDs = append(st.submittedIDs, id)
				st.versionState = "WAITING_FOR_REVIEW"
				st.openSubmissions = []fakeASCSubmission{{ID: id, State: "WAITING_FOR_REVIEW", VersionID: "ver-1"}}
			}
			if body.Data.Attributes.Canceled != nil && *body.Data.Attributes.Canceled {
				st.canceledIDs = append(st.canceledIDs, id)
				st.versionState = "PREPARE_FOR_SUBMISSION"
				st.openSubmissions = nil
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "type": "reviewSubmissions", "attributes": map[string]string{"state": st.versionState}}})

		default:
			t.Errorf("unexpected App Store Connect request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	client := &appStoreClient{
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		tokenFunc: func(context.Context) (string, error) {
			return signAppStoreJWT(ecKey, keyID, issuer, time.Now())
		},
	}
	return srv, client
}

func encodeFakeBuild(b fakeASCBuild) map[string]any {
	attrs := map[string]any{
		"version":         b.Version,
		"processingState": b.ProcessingState,
		"expired":         b.Expired,
	}
	if b.UsesNonExemptEncryption != nil {
		attrs["usesNonExemptEncryption"] = *b.UsesNonExemptEncryption
	}
	return map[string]any{
		"id":         b.ID,
		"type":       "builds",
		"attributes": attrs,
	}
}

func captureTerminalOutput(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	out.Lock()
	prev := out.terminalLog
	out.terminalLog = &buf
	out.Unlock()
	defer func() {
		out.Lock()
		out.terminalLog = prev
		out.Unlock()
	}()
	err := fn()
	return buf.String(), err
}

func writeReviewProject(t *testing.T, platform, listingExtra, reviewYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if platform == "" {
		platform = "ios"
	}
	files := map[string]string{
		"nsgo.yaml":          "name: Orbit Notes\nid: dev.example.orbit\nversion: 1.4.0\nbuild_number: 42\nstore:\n  dir: store\n",
		"store/listing.yaml": "version: 1\ndefault_locale: en-US\napp_store:\n  platform: " + platform + "\n" + listingExtra,
	}
	if reviewYAML != "" {
		files["store/review.yaml"] = reviewYAML
	}
	writeFiles(t, dir, files)
	return dir
}

func TestPublishAppStoreReviewEndToEnd(t *testing.T) {
	const secretPass = "s3cr3t-demo-pass-999!"
	t.Setenv(appStoreDemoUserEnv, "reviewer@example.com")
	t.Setenv(appStoreDemoPasswordEnv, secretPass)

	dir := writeReviewProject(t, "ios", "  release_type: scheduled\n  earliest_release_date: \"2026-12-20T09:00:00Z\"\n", `version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
demo_account_required: true
notes: "Sign in with the demo account to test sync."
attachments:
  - attachments/walkthrough.mp4
`)
	attachContent := []byte("fake-mp4-walkthrough-payload")
	attachPath := filepath.Join(dir, "store", "attachments", "walkthrough.mp4")
	if err := os.MkdirAll(filepath.Dir(attachPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(attachPath, attachContent, 0o644); err != nil {
		t.Fatal(err)
	}

	st := newReadyFakeASCState()
	st.existingAttachments = []string{"old-att-1"}
	_, client := startFakeASCServer(t, st)

	output, err := captureTerminalOutput(t, func() error {
		return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
	})
	if err != nil {
		t.Fatalf("publishAppStoreReviewWithOptions failed: %v", err)
	}
	if strings.Contains(output, secretPass) {
		t.Fatalf("terminal output leaked demo account password: %s", output)
	}

	if len(st.attachedBuildIDs) != 1 || st.attachedBuildIDs[0] != "build-42" {
		t.Errorf("attachedBuildIDs = %v, want [build-42]", st.attachedBuildIDs)
	}
	if st.updatedReleaseType != "SCHEDULED" || st.updatedEarliestDate != "2026-12-20T09:00:00Z" {
		t.Errorf("release schedule = (%q, %q)", st.updatedReleaseType, st.updatedEarliestDate)
	}
	if st.createdDetailAttrs == nil {
		t.Fatal("expected POST /v1/appStoreReviewDetails")
	}
	if st.createdDetailAttrs["contactFirstName"] != "Jane" ||
		st.createdDetailAttrs["contactLastName"] != "Doe" ||
		st.createdDetailAttrs["contactEmail"] != "review@example.com" ||
		st.createdDetailAttrs["contactPhone"] != "+1 555 010 1234" ||
		st.createdDetailAttrs["demoAccountRequired"] != true ||
		st.createdDetailAttrs["demoAccountName"] != "reviewer@example.com" ||
		st.createdDetailAttrs["demoAccountPassword"] != secretPass ||
		st.createdDetailAttrs["notes"] != "Sign in with the demo account to test sync." {
		t.Errorf("unexpected review detail attrs: %+v", st.createdDetailAttrs)
	}
	if len(st.deletedAttachments) != 1 || st.deletedAttachments[0] != "old-att-1" {
		t.Errorf("deletedAttachments = %v, want [old-att-1]", st.deletedAttachments)
	}
	sum := md5.Sum(attachContent)
	wantMD5 := hex.EncodeToString(sum[:])
	if got := st.committedAttachMD5["revatt-1"]; got != wantMD5 {
		t.Errorf("attachment MD5 = %q, want %q", got, wantMD5)
	}
	if len(st.createdSubmissions) != 1 || st.createdSubmissions[0] != "IOS" {
		t.Errorf("createdSubmissions = %v, want [IOS]", st.createdSubmissions)
	}
	if len(st.createdItems) != 1 || st.createdItems[0] != [2]string{"sub-1", "ver-1"} {
		t.Errorf("createdItems = %v, want [[sub-1 ver-1]]", st.createdItems)
	}
	if len(st.submittedIDs) != 1 || st.submittedIDs[0] != "sub-1" {
		t.Errorf("submittedIDs = %v, want [sub-1]", st.submittedIDs)
	}

	// Second run against the now WAITING_FOR_REVIEW version must report it and make zero writes.
	writesBefore := st.writeCount
	secondOut, err := captureTerminalOutput(t, func() error {
		return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
	})
	if err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if st.writeCount != writesBefore {
		t.Errorf("second run wrote %d times, want 0", st.writeCount-writesBefore)
	}
	if !strings.Contains(secondOut, "WAITING_FOR_REVIEW") || !strings.Contains(secondOut, "nothing changed") {
		t.Errorf("second run output = %q, want WAITING_FOR_REVIEW + nothing changed", secondOut)
	}

	// Cancel withdraws the waiting submission.
	cancelOut, err := captureTerminalOutput(t, func() error {
		return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, client: client}, dir)
	})
	if err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	if len(st.canceledIDs) != 1 || st.canceledIDs[0] != "sub-1" {
		t.Errorf("canceledIDs = %v, want [sub-1]", st.canceledIDs)
	}
	if !strings.Contains(cancelOut, "Cancelled App Store review submission sub-1") {
		t.Errorf("cancel output = %q", cancelOut)
	}
}

func TestPublishAppStoreReviewUpdatesExistingDetailAndMacOSBuild(t *testing.T) {
	dir := writeReviewProject(t, "macos", "  release_type: manual\n", `version: 1
contact:
  first_name: Ada
  last_name: Lovelace
  email: ada@example.com
  phone: "+44 20 7946 0958"
demo_account_required: false
notes: "No login needed."
`)
	st := newReadyFakeASCState()
	st.platform = "MAC_OS"
	st.availableBuilds = []fakeASCBuild{{
		ID:                      "mac-build-99",
		Version:                 "99",
		Platform:                "MAC_OS",
		ProcessingState:         "VALID",
		UsesNonExemptEncryption: new(false),
	}}
	st.reviewDetail = &ascReviewDetail{
		ID:               "revdetail-existing",
		ContactFirstName: "Old",
		ContactLastName:  "Name",
		ContactEmail:     "old@example.com",
		ContactPhone:     "+1 555 000 0000",
	}
	_, client := startFakeASCServer(t, st)

	err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{
		build:  "99",
		client: client,
	}, dir)
	if err != nil {
		t.Fatalf("macOS review submit failed: %v", err)
	}
	// macOS build lookup must not send filter[preReleaseVersion.version].
	if strings.Contains(st.lastBuildQuery, "preReleaseVersion.version") {
		t.Errorf("macOS build query should not filter by preReleaseVersion.version: %s", st.lastBuildQuery)
	}
	if len(st.attachedBuildIDs) != 1 || st.attachedBuildIDs[0] != "mac-build-99" {
		t.Errorf("attachedBuildIDs = %v, want [mac-build-99]", st.attachedBuildIDs)
	}
	if st.updatedReleaseType != "MANUAL" {
		t.Errorf("updatedReleaseType = %q, want MANUAL", st.updatedReleaseType)
	}
	if st.updatedDetailAttrs == nil || st.createdDetailAttrs != nil {
		t.Errorf("expected PATCH on existing review detail, got created=%v updated=%v", st.createdDetailAttrs, st.updatedDetailAttrs)
	}
	if _, hasPwd := st.updatedDetailAttrs["demoAccountPassword"]; hasPwd {
		t.Errorf("demoAccountPassword should not be sent when demoAccountRequired is false")
	}
}

func TestPublishAppStoreReviewWhatsNew(t *testing.T) {
	dir := writeReviewProject(t, "ios", "", `version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
`)
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("More fixes.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, locale, previous    string
		initial, dry, fail, patch bool
	}{
		{"update", "en-US", "", false, false, false, true},
		{"preview", "en-US", "", false, true, false, false},
		{"first release", "en-US", "", true, false, false, false},
		{"unchanged", "en-US", "More fixes.", false, false, false, false},
		{"missing locale", "ja", "", false, false, true, false},
		{"invalid locale", "en_US", "", false, false, true, false},
		{"incomplete review", "en-US", "", false, false, true, false},
		{"duplicate", "en-US", "", false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newReadyFakeASCState()
			st.localizations[0].WhatsNew = tc.previous
			st.hasPriorLiveVersion = !tc.initial
			if tc.name == "incomplete review" {
				st.localizations[0].Description = ""
			}
			_, client := startFakeASCServer(t, st)
			notes := repeatableStringFlag{tc.locale + "=" + file}
			if tc.name == "duplicate" {
				notes = append(notes, notes[0])
			}
			err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client, build: "42", whatsNew: notes, dryRun: tc.dry}, dir)
			if (err != nil) != tc.fail {
				t.Fatalf("unexpected result %v", err)
			}
			if (tc.fail || tc.dry) && st.writeCount != 0 {
				t.Fatalf("%d unexpected writes", st.writeCount)
			}
			if tc.patch && (len(st.patchedNotes) != 1 || st.patchedNotes[0] != "More fixes.") || !tc.patch && len(st.patchedNotes) != 0 {
				t.Fatalf("patches %v", st.patchedNotes)
			}
		})
	}
}

func TestPublishAppStoreReviewReadinessFailsBeforeAnyWrite(t *testing.T) {
	dir := writeReviewProject(t, "ios", "  release_type: after_approval\n", "")
	st := newReadyFakeASCState()
	st.availableBuilds = nil
	st.reviewDetail = nil
	st.localizations = nil
	st.ageRatingMissing = true
	_, client := startFakeASCServer(t, st)

	err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
	if err == nil {
		t.Fatal("expected readiness failure")
	}
	if st.writeCount != 0 {
		t.Errorf("made %d write requests despite readiness failure, want 0", st.writeCount)
	}
	msg := err.Error()
	for _, want := range []string{
		"build: no processed build 42 found",
		"review contact: App Review details are missing",
		"localizations: no App Store version localizations found",
		"age rating: age rating declaration is missing",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q:\n%s", want, msg)
		}
	}
}

func TestPublishAppStoreReviewReadinessDetailsAndExportCompliance(t *testing.T) {
	t.Setenv(appStoreDemoUserEnv, "")
	t.Setenv(appStoreDemoPasswordEnv, "")

	dir := writeReviewProject(t, "ios", "", `version: 1
contact:
  first_name: Jane
  email: review@example.com
demo_account_required: true
`)
	st := newReadyFakeASCState()
	st.hasPriorLiveVersion = true
	st.availableBuilds = []fakeASCBuild{{
		ID:                      "build-42",
		Version:                 "42",
		Platform:                "IOS",
		PreReleaseVersion:       "1.4.0",
		ProcessingState:         "PROCESSING",
		Expired:                 true,
		UsesNonExemptEncryption: new(true),
	}}
	st.encryptionDecl = &ascEncryptionDeclaration{ID: "enc-1", State: "IN_REVIEW"}
	st.localizations = []ascVersionLocalization{{
		ID:          "verloc-en",
		Locale:      "en-US",
		Description: "Desc",
		Keywords:    "",
		SupportURL:  "https://example.com/support",
		WhatsNew:    "",
	}}
	st.screenshotsByLoc = map[string]int{"verloc-en": 0}
	st.ageRating = map[string]any{} // all unanswered
	_, client := startFakeASCServer(t, st)

	err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
	if err == nil {
		t.Fatal("expected readiness failure")
	}
	if st.writeCount != 0 {
		t.Errorf("made %d writes despite readiness failure, want 0", st.writeCount)
	}
	msg := err.Error()
	for _, want := range []string{
		"build 42 (build-42) is expired",
		"processing state is PROCESSING (must be VALID)",
		"app encryption declaration enc-1 is IN_REVIEW (must be APPROVED)",
		"missing contact last_name",
		"missing contact phone",
		appStoreDemoUserEnv,
		appStoreDemoPasswordEnv,
		"localizations (en-US): missing keywords, whatsNew",
		"screenshots (en-US): no screenshots uploaded",
		"age rating: age rating declaration is unanswered",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error missing %q:\n%s", want, msg)
		}
	}
}

func TestPublishAppStoreReviewDryRunWritesNothingAndHidesPassword(t *testing.T) {
	const secretPass = "top-secret-password-dryrun!"
	t.Setenv(appStoreDemoUserEnv, "demo@example.com")
	t.Setenv(appStoreDemoPasswordEnv, secretPass)

	dir := writeReviewProject(t, "ios", "  release_type: after_approval\n", `version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
demo_account_required: true
`)
	st := newReadyFakeASCState()
	_, client := startFakeASCServer(t, st)

	output, err := captureTerminalOutput(t, func() error {
		return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{dryRun: true, client: client}, dir)
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if st.writeCount != 0 {
		t.Errorf("dry-run made %d write requests, want 0", st.writeCount)
	}
	if strings.Contains(output, secretPass) {
		t.Fatalf("dry-run output leaked password:\n%s", output)
	}
	for _, want := range []string{
		"would attach build 42 (build-42)",
		"would set release type AFTER_APPROVAL",
		"would create App Review details",
		"would create and submit review submission",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("dry-run output missing %q:\n%s", want, output)
		}
	}
}

func TestPublishAppStoreReviewRejectsPasswordInFileAndRedactsErrors(t *testing.T) {
	for _, badKey := range []string{
		"demo_account_password: hunter2",
		"demo_account_name: reviewer@example.com",
		"password: hunter2",
		"username: reviewer@example.com",
	} {
		t.Run(badKey, func(t *testing.T) {
			dir := writeReviewProject(t, "ios", "", "version: 1\ncontact:\n  first_name: Jane\n"+badKey+"\n")
			st := newReadyFakeASCState()
			_, client := startFakeASCServer(t, st)
			err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
			if err == nil || !strings.Contains(err.Error(), appStoreDemoPasswordEnv) {
				t.Fatalf("err = %v, want rejection naming %s", err, appStoreDemoPasswordEnv)
			}
			if st.writeCount != 0 {
				t.Errorf("made writes on rejected review.yaml")
			}
		})
	}

	// Verify API error redaction never echoes demo account password.
	const secretPass = "echoed-secret-xyz!"
	t.Setenv(appStoreDemoUserEnv, "demo@example.com")
	t.Setenv(appStoreDemoPasswordEnv, secretPass)

	dir := writeReviewProject(t, "ios", "", `version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
demo_account_required: true
`)
	st := newReadyFakeASCState()
	st.failReviewDetailBody = `{"errors":[{"code":"ENTITY_ERROR","detail":"invalid password value ` + secretPass + `"}]}`
	_, client := startFakeASCServer(t, st)

	err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
	if err == nil {
		t.Fatal("expected error from review detail create")
	}
	if strings.Contains(err.Error(), secretPass) {
		t.Fatalf("error message leaked demo password: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Errorf("expected [REDACTED] in error: %v", err)
	}
}

func TestPublishAppStoreReviewCancelStates(t *testing.T) {
	dir := writeReviewProject(t, "ios", "", "")

	t.Run("cancel dry-run does not mutate", func(t *testing.T) {
		st := newReadyFakeASCState()
		st.openSubmissions = []fakeASCSubmission{{ID: "sub-wait", State: "WAITING_FOR_REVIEW", VersionID: "ver-1"}}
		_, client := startFakeASCServer(t, st)
		output, err := captureTerminalOutput(t, func() error {
			return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, dryRun: true, client: client}, dir)
		})
		if err != nil {
			t.Fatalf("cancel dry-run failed: %v", err)
		}
		if st.writeCount != 0 {
			t.Errorf("cancel dry-run wrote %d times", st.writeCount)
		}
		if !strings.Contains(output, "would cancel App Store review submission sub-wait") {
			t.Errorf("unexpected output: %s", output)
		}
	})

	t.Run("cancel already canceling is idempotent", func(t *testing.T) {
		st := newReadyFakeASCState()
		st.openSubmissions = []fakeASCSubmission{{ID: "sub-c", State: "CANCELING", VersionID: "ver-1"}}
		_, client := startFakeASCServer(t, st)
		if err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, client: client}, dir); err != nil {
			t.Fatalf("expected idempotent success, got %v", err)
		}
		if st.writeCount != 0 {
			t.Errorf("wrote %d times for already canceling submission", st.writeCount)
		}
	})

	t.Run("cancel fails when IN_REVIEW", func(t *testing.T) {
		st := newReadyFakeASCState()
		st.openSubmissions = []fakeASCSubmission{{ID: "sub-ir", State: "IN_REVIEW", VersionID: "ver-1"}}
		_, client := startFakeASCServer(t, st)
		err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, client: client}, dir)
		if err == nil || !strings.Contains(err.Error(), "IN_REVIEW") {
			t.Fatalf("err = %v, want IN_REVIEW error", err)
		}
		if st.writeCount != 0 {
			t.Errorf("wrote %d times", st.writeCount)
		}
	})

	t.Run("cancel fails when no active submission", func(t *testing.T) {
		st := newReadyFakeASCState()
		_, client := startFakeASCServer(t, st)
		err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, client: client}, dir)
		if err == nil || !strings.Contains(err.Error(), "no active App Store review submission") {
			t.Fatalf("err = %v, want no active submission error", err)
		}
	})

	t.Run("cancel rejects -build flag", func(t *testing.T) {
		err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{cancel: true, build: "42"}, dir)
		if err == nil || !strings.Contains(err.Error(), "-cancel cannot be combined with -build") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestValidateAppStoreReleaseSchedule(t *testing.T) {
	for _, tc := range []struct {
		releaseType string
		earliest    string
		wantErr     string
	}{
		{"", "", ""},
		{"manual", "", ""},
		{"after_approval", "", ""},
		{"scheduled", "2026-12-20T09:00:00Z", ""},
		{"bogus", "", "invalid"},
		{"manual", "2026-12-20T09:00:00Z", "requires app_store.release_type: scheduled"},
		{"scheduled", "", "requires app_store.earliest_release_date"},
		{"scheduled", "not-a-date", "RFC 3339"},
	} {
		err := validateAppStoreReleaseSchedule(tc.releaseType, tc.earliest)
		if tc.wantErr == "" && err != nil {
			t.Errorf("(%q, %q): unexpected error %v", tc.releaseType, tc.earliest, err)
		}
		if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("(%q, %q): error %v, want %q", tc.releaseType, tc.earliest, err, tc.wantErr)
		}
	}
}

func TestPublishAppStoreReviewCorrectionEvidence(t *testing.T) {
	st := newReadyFakeASCState()
	_, client := startFakeASCServer(t, st)
	file := filepath.Join(t.TempDir(), "proof.txt")
	if err := os.WriteFile(file, []byte("review evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	sum, err := fileMD5Hex(file)
	if err != nil {
		t.Fatal(err)
	}
	st.existingAttachments = []string{"existing"}
	st.committedAttachMD5["existing"] = sum
	if err := client.addCorrectionEvidence(t.Context(), "detail", []string{file}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("changed evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := client.addCorrectionEvidence(t.Context(), "detail", []string{file}); err == nil {
		t.Fatal("silently replaced existing evidence")
	}
	if st.writeCount != 0 {
		t.Fatal("wrote to existing evidence")
	}
}

func TestPublishAppStoreReviewSubmissionStates(t *testing.T) {
	dir := writeReviewProject(t, "ios", "", `version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
`)

	t.Run("IN_REVIEW reports and writes nothing", func(t *testing.T) {
		st := newReadyFakeASCState()
		st.versionState = "IN_REVIEW"
		st.openSubmissions = []fakeASCSubmission{{ID: "sub-ir", State: "IN_REVIEW", VersionID: "ver-1"}}
		_, client := startFakeASCServer(t, st)
		output, err := captureTerminalOutput(t, func() error {
			return publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
		})
		if err != nil {
			t.Fatalf("expected nil error for IN_REVIEW, got %v", err)
		}
		if st.writeCount != 0 {
			t.Errorf("wrote %d times for IN_REVIEW version", st.writeCount)
		}
		if !strings.Contains(output, "IN_REVIEW") || !strings.Contains(output, "nothing changed") {
			t.Errorf("unexpected output: %s", output)
		}
	})

	t.Run("reuses READY_FOR_REVIEW draft submission", func(t *testing.T) {
		st := newReadyFakeASCState()
		st.openSubmissions = []fakeASCSubmission{{ID: "sub-draft", State: "READY_FOR_REVIEW", VersionID: "ver-1"}}
		_, client := startFakeASCServer(t, st)
		if err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir); err != nil {
			t.Fatalf("draft reuse failed: %v", err)
		}
		if len(st.createdSubmissions) != 0 {
			t.Errorf("createdSubmissions = %v, want reuse of sub-draft", st.createdSubmissions)
		}
		if len(st.createdItems) != 0 {
			t.Errorf("createdItems = %v, want existing version item reused", st.createdItems)
		}
		if len(st.submittedIDs) != 1 || st.submittedIDs[0] != "sub-draft" {
			t.Errorf("submittedIDs = %v, want [sub-draft]", st.submittedIDs)
		}
	})

	t.Run("explicit resubmission", func(t *testing.T) {
		for _, tc := range []struct {
			name, build       string
			states            []string
			dry, swap, fail   bool
			resolves, submits int
		}{
			{"corrected", "42", []string{"REJECTED"}, false, false, false, 1, 1},
			{"already resolved", "42", []string{"READY_FOR_REVIEW"}, false, false, false, 0, 1},
			{"preview", "42", []string{"REJECTED"}, true, false, false, 0, 0},
			{"missing pin", "", []string{"REJECTED"}, false, false, true, 0, 0},
			{"wrong build", "41", []string{"REJECTED"}, false, false, true, 0, 0},
			{"different build after resolution", "42", []string{"REJECTED"}, false, true, true, 1, 0},
			{"multiple items", "42", []string{"REJECTED", "REJECTED"}, false, false, true, 0, 0},
			{"unrelated item", "42", []string{"ACCEPTED"}, false, false, true, 0, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				st := newReadyFakeASCState()
				st.attachedBuild = &st.availableBuilds[0]
				st.versionState = "METADATA_REJECTED"
				st.openSubmissions = []fakeASCSubmission{{ID: "sub-x", State: "UNRESOLVED_ISSUES", VersionID: "ver-1"}}
				if tc.states[0] == "READY_FOR_REVIEW" {
					st.versionState = "READY_FOR_REVIEW"
					st.reviewDetail = &ascReviewDetail{ID: "existing", ContactFirstName: "Jane", ContactLastName: "Doe", ContactEmail: "review@example.com", ContactPhone: "+1 555 010 1234"}
				}
				st.itemStates = tc.states
				st.swapOnResolve = tc.swap
				_, client := startFakeASCServer(t, st)
				err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client, resubmit: true, build: tc.build, dryRun: tc.dry}, dir)
				if (err != nil) != tc.fail {
					t.Fatalf("unexpected result %v", err)
				}
				if st.resolved != tc.resolves || len(st.submittedIDs) != tc.submits || len(st.createdItems)+len(st.createdSubmissions)+len(st.attachedBuildIDs)+len(st.canceledIDs) != 0 {
					t.Fatalf("resolved %d, submitted %v", st.resolved, st.submittedIDs)
				}
				if (tc.dry || tc.fail && !tc.swap) && st.writeCount != 0 {
					t.Fatalf("unexpected writes %d", st.writeCount)
				}
			})
		}
	})

	t.Run("UNRESOLVED_ISSUES and CANCELING fail before writes", func(t *testing.T) {
		for _, state := range []string{"UNRESOLVED_ISSUES", "CANCELING"} {
			st := newReadyFakeASCState()
			st.openSubmissions = []fakeASCSubmission{{ID: "sub-x", State: state, VersionID: "ver-1"}}
			_, client := startFakeASCServer(t, st)
			err := publishAppStoreReviewWithOptions(t.Context(), appStoreReviewOptions{client: client}, dir)
			if err == nil {
				t.Errorf("state %s: expected error", state)
			}
			if st.writeCount != 0 {
				t.Errorf("state %s: made %d writes", state, st.writeCount)
			}
		}
	})
}

func TestStoreListingsValidateReleaseType(t *testing.T) {
	dir := writeValidTwoLanguageListings(t, t.TempDir())
	appendToFile(t, filepath.Join(dir, "store/listing.yaml"), "\n")
	replaceInFile(t, filepath.Join(dir, "store/listing.yaml"),
		"  secondary_category: UTILITIES",
		"  secondary_category: UTILITIES\n  release_type: scheduled\n  earliest_release_date: \"2026-12-20T09:00:00Z\"")
	if err := publishWithContext(t.Context(), publishOptions{store: "appstore", dryRun: true}, dir); err != nil {
		t.Fatalf("valid scheduled release_type failed: %v", err)
	}

	replaceInFile(t, filepath.Join(dir, "store/listing.yaml"),
		"  release_type: scheduled",
		"  release_type: manual")
	err := publishWithContext(t.Context(), publishOptions{store: "appstore", dryRun: true}, dir)
	if err == nil || !strings.Contains(err.Error(), "earliest_release_date requires app_store.release_type: scheduled") {
		t.Fatalf("err = %v, want release_type mismatch error", err)
	}
}

func TestStoreListingsSkipsReviewAttachmentSubdir(t *testing.T) {
	dir := writeValidTwoLanguageListings(t, t.TempDir())
	attDir := filepath.Join(dir, "store", "review-attachments")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "demo.pdf"), []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reviewYAML := "version: 1\nattachments:\n  - review-attachments/demo.pdf\n"
	if err := os.WriteFile(filepath.Join(dir, "store", "review.yaml"), []byte(reviewYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publishWithContext(t.Context(), publishOptions{store: "appstore", dryRun: true}, dir); err != nil {
		t.Fatalf("loadStoreListings should skip attachment subdir referenced by review.yaml: %v", err)
	}
}
