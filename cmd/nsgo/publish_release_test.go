package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// fakeReleaseAppStoreServer simulates App Store Connect API v1 with stateful builds,
// appInfos, versions, localizations, screenshots, previews, and review submissions.
type fakeReleaseAppStoreServer struct {
	mu sync.Mutex

	appID        string
	bundleID     string
	appInfoID    string
	primaryCat   string
	secondaryCat string

	builds            map[string]*fakeReleaseASCBuild
	infoLocs          map[string]*fakeReleaseASCLoc // locale -> loc
	versions          map[string]*fakeASCVersion
	verLocs           map[string]*fakeReleaseASCLoc // locale -> loc (scoped to current version)
	screenshotSets    map[string]*fakeASCMediaSet
	screenshots       map[string]*fakeASCMediaItem
	previewSets       map[string]*fakeASCMediaSet
	previews          map[string]*fakeASCMediaItem
	reviewSubmissions map[string]*fakeReleaseASCSubmission

	writeCount       int
	mediaUploadCount int
	submitCount      int
	failNextMetadata bool
	nextID           int
	server           *httptest.Server
}

type fakeReleaseASCBuild struct {
	ID       string
	Platform string
	Version  string
	Build    string
	State    string
}

type fakeASCVersion struct {
	ID            string
	Platform      string
	VersionString string
	Copyright     string
	State         string
	BuildID       string
}

type fakeReleaseASCLoc struct {
	ID    string
	Attrs map[string]any
}

type fakeASCMediaSet struct {
	ID          string
	VerLocID    string
	DisplayType string
	ItemIDs     []string
}

type fakeASCMediaItem struct {
	ID       string
	SetID    string
	FileName string
	FileSize int64
	Checksum string
	Uploaded bool
}

type fakeReleaseASCSubmission struct {
	ID        string
	Platform  string
	State     string
	VersionID string
}

func newFakeReleaseAppStoreServer(t *testing.T, appID, bundleID string) *fakeReleaseAppStoreServer {
	t.Helper()
	f := &fakeReleaseAppStoreServer{
		appID:             appID,
		bundleID:          bundleID,
		appInfoID:         "info-1",
		builds:            map[string]*fakeReleaseASCBuild{},
		infoLocs:          map[string]*fakeReleaseASCLoc{},
		versions:          map[string]*fakeASCVersion{},
		verLocs:           map[string]*fakeReleaseASCLoc{},
		screenshotSets:    map[string]*fakeASCMediaSet{},
		screenshots:       map[string]*fakeASCMediaItem{},
		previewSets:       map[string]*fakeASCMediaSet{},
		previews:          map[string]*fakeASCMediaItem{},
		reviewSubmissions: map[string]*fakeReleaseASCSubmission{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeReleaseAppStoreServer) client() *appStoreClient {
	return &appStoreClient{
		baseURL:    f.server.URL,
		httpClient: f.server.Client(),
		tokenFunc:  func(context.Context) (string, error) { return "test-asc-token", nil },
	}
}

func (f *fakeReleaseAppStoreServer) addBuild(platform, version, build, state string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := fmt.Sprintf("build-%d", f.nextID)
	f.builds[id] = &fakeReleaseASCBuild{ID: id, Platform: platform, Version: version, Build: build, State: state}
	return id
}

func (f *fakeReleaseAppStoreServer) allocID(prefix string) string {
	f.nextID++
	return fmt.Sprintf("%s-%d", prefix, f.nextID)
}

func (f *fakeReleaseAppStoreServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if r.Method != http.MethodGet {
		f.writeCount++
	}
	w.Header().Set("Content-Type", "application/json")

	// Chunk upload endpoint for media.
	if strings.HasPrefix(r.URL.Path, "/upload/") {
		_, _ = io.Copy(io.Discard, r.Body)
		f.mediaUploadCount++
		w.WriteHeader(http.StatusOK)
		return
	}

	path := r.URL.Path
	q := r.URL.Query()

	switch {
	case r.Method == http.MethodGet && path == "/v1/apps":
		if q.Get("filter[bundleId]") == f.bundleID {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"type": "apps", "id": f.appID, "attributes": map[string]any{"bundleId": f.bundleID}}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})

	case r.Method == http.MethodGet && path == "/v1/builds":
		var out []map[string]any
		for _, b := range f.builds {
			if q.Get("filter[app]") != "" && q.Get("filter[app]") != f.appID {
				continue
			}
			if q.Get("filter[version]") != "" && q.Get("filter[version]") != b.Build {
				continue
			}
			if q.Get("filter[preReleaseVersion.platform]") != "" && q.Get("filter[preReleaseVersion.platform]") != b.Platform {
				continue
			}
			if q.Get("filter[preReleaseVersion.version]") != "" && q.Get("filter[preReleaseVersion.version]") != b.Version {
				continue
			}
			out = append(out, map[string]any{
				"type": "builds",
				"id":   b.ID,
				"attributes": map[string]any{
					"version":         b.Build,
					"processingState": b.State,
				},
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodGet && path == "/v1/apps/"+f.appID+"/appInfos":
		rels := map[string]any{}
		if f.primaryCat != "" {
			rels["primaryCategory"] = map[string]any{"data": map[string]string{"type": "appCategories", "id": f.primaryCat}}
		}
		if f.secondaryCat != "" {
			rels["secondaryCategory"] = map[string]any{"data": map[string]string{"type": "appCategories", "id": f.secondaryCat}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"type":          "appInfos",
				"id":            f.appInfoID,
				"attributes":    map[string]any{"appStoreState": "PREPARE_FOR_SUBMISSION"},
				"relationships": rels,
			}},
		})

	case r.Method == http.MethodPatch && path == "/v1/appInfos/"+f.appInfoID:
		if f.failNextMetadata {
			f.failNextMetadata = false
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"errors":[{"code":"INTERNAL_ERROR","detail":"simulated metadata failure"}]}`)
			return
		}
		var body struct {
			Data struct {
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if rel, ok := body.Data.Relationships["primaryCategory"]; ok {
			f.primaryCat = rel.Data.ID
		}
		if rel, ok := body.Data.Relationships["secondaryCategory"]; ok {
			f.secondaryCat = rel.Data.ID
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": f.appInfoID}})

	case r.Method == http.MethodGet && path == "/v1/appInfos/"+f.appInfoID+"/appInfoLocalizations":
		var out []map[string]any
		for _, loc := range f.infoLocs {
			out = append(out, map[string]any{"type": "appInfoLocalizations", "id": loc.ID, "attributes": loc.Attrs})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appInfoLocalizations":
		if f.failNextMetadata {
			f.failNextMetadata = false
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"errors":[{"code":"INTERNAL_ERROR","detail":"simulated metadata failure"}]}`)
			return
		}
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		locale, _ := body.Data.Attributes["locale"].(string)
		id := f.allocID("infoloc")
		f.infoLocs[locale] = &fakeReleaseASCLoc{ID: id, Attrs: body.Data.Attributes}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "appInfoLocalizations", "id": id, "attributes": body.Data.Attributes}})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appInfoLocalizations/"):
		id := strings.TrimPrefix(path, "/v1/appInfoLocalizations/")
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, loc := range f.infoLocs {
			if loc.ID == id {
				maps.Copy(loc.Attrs, body.Data.Attributes)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

	case r.Method == http.MethodGet && path == "/v1/apps/"+f.appID+"/appStoreVersions":
		var out []map[string]any
		for _, v := range f.versions {
			if q.Get("filter[platform]") != "" && q.Get("filter[platform]") != v.Platform {
				continue
			}
			if q.Get("filter[versionString]") != "" && q.Get("filter[versionString]") != v.VersionString {
				continue
			}
			out = append(out, map[string]any{
				"type": "appStoreVersions",
				"id":   v.ID,
				"attributes": map[string]any{
					"platform":      v.Platform,
					"versionString": v.VersionString,
					"copyright":     v.Copyright,
					"appStoreState": v.State,
				},
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appStoreVersions":
		if f.failNextMetadata {
			f.failNextMetadata = false
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"errors":[{"code":"INTERNAL_ERROR","detail":"simulated metadata failure"}]}`)
			return
		}
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("ver")
		v := &fakeASCVersion{
			ID:            id,
			Platform:      releaseStringAttr(body.Data.Attributes, "platform"),
			VersionString: releaseStringAttr(body.Data.Attributes, "versionString"),
			Copyright:     releaseStringAttr(body.Data.Attributes, "copyright"),
			State:         "PREPARE_FOR_SUBMISSION",
		}
		f.versions[id] = v
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "appStoreVersions", "id": id}})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appStoreVersions/") && strings.HasSuffix(path, "/relationships/build"):
		verID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appStoreVersions/"), "/relationships/build")
		var body struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if v, ok := f.versions[verID]; ok {
			v.BuildID = body.Data.ID
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appStoreVersions/") && strings.HasSuffix(path, "/build"):
		verID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appStoreVersions/"), "/build")
		v, ok := f.versions[verID]
		if !ok || v.BuildID == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": nil})
			return
		}
		b := f.builds[v.BuildID]
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"type":       "builds",
				"id":         b.ID,
				"attributes": map[string]any{"version": b.Build, "processingState": b.State},
			},
		})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appStoreVersions/"):
		verID := strings.TrimPrefix(path, "/v1/appStoreVersions/")
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if v, ok := f.versions[verID]; ok {
			if vs := releaseStringAttr(body.Data.Attributes, "versionString"); vs != "" {
				v.VersionString = vs
			}
			if c := releaseStringAttr(body.Data.Attributes, "copyright"); c != "" {
				v.Copyright = c
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": verID}})

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appStoreVersions/") && strings.HasSuffix(path, "/appStoreVersionLocalizations"):
		var out []map[string]any
		for _, loc := range f.verLocs {
			out = append(out, map[string]any{"type": "appStoreVersionLocalizations", "id": loc.ID, "attributes": loc.Attrs})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appStoreVersionLocalizations":
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		locale, _ := body.Data.Attributes["locale"].(string)
		id := f.allocID("verloc")
		f.verLocs[locale] = &fakeReleaseASCLoc{ID: id, Attrs: body.Data.Attributes}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "appStoreVersionLocalizations", "id": id, "attributes": body.Data.Attributes}})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appStoreVersionLocalizations/"):
		id := strings.TrimPrefix(path, "/v1/appStoreVersionLocalizations/")
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, loc := range f.verLocs {
			if loc.ID == id {
				maps.Copy(loc.Attrs, body.Data.Attributes)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appStoreVersionLocalizations/") && strings.HasSuffix(path, "/appScreenshotSets"):
		verLocID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appStoreVersionLocalizations/"), "/appScreenshotSets")
		var out []map[string]any
		for _, s := range f.screenshotSets {
			if s.VerLocID == verLocID {
				out = append(out, map[string]any{
					"type":       "appScreenshotSets",
					"id":         s.ID,
					"attributes": map[string]any{"screenshotDisplayType": s.DisplayType},
				})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appScreenshotSets":
		var body struct {
			Data struct {
				Attributes    map[string]any `json:"attributes"`
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("sset")
		f.screenshotSets[id] = &fakeASCMediaSet{
			ID:          id,
			VerLocID:    body.Data.Relationships["appStoreVersionLocalization"].Data.ID,
			DisplayType: releaseStringAttr(body.Data.Attributes, "screenshotDisplayType"),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "appScreenshotSets", "id": id}})

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appScreenshotSets/") && strings.HasSuffix(path, "/appScreenshots"):
		setID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appScreenshotSets/"), "/appScreenshots")
		var out []map[string]any
		if s := f.screenshotSets[setID]; s != nil {
			for _, itemID := range s.ItemIDs {
				if it := f.screenshots[itemID]; it != nil {
					out = append(out, map[string]any{
						"type": "appScreenshots",
						"id":   it.ID,
						"attributes": map[string]any{
							"fileName":           it.FileName,
							"fileSize":           it.FileSize,
							"sourceFileChecksum": it.Checksum,
						},
					})
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appScreenshots":
		var body struct {
			Data struct {
				Attributes    map[string]any `json:"attributes"`
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("ss")
		setID := body.Data.Relationships["appScreenshotSet"].Data.ID
		size := int64(body.Data.Attributes["fileSize"].(float64))
		it := &fakeASCMediaItem{
			ID:       id,
			SetID:    setID,
			FileName: releaseStringAttr(body.Data.Attributes, "fileName"),
			FileSize: size,
		}
		f.screenshots[id] = it
		if s := f.screenshotSets[setID]; s != nil {
			s.ItemIDs = append(s.ItemIDs, id)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"id": id,
				"attributes": map[string]any{
					"uploadOperations": []map[string]any{{
						"method": http.MethodPut,
						"url":    f.server.URL + "/upload/" + id,
						"offset": 0,
						"length": size,
					}},
				},
			},
		})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appScreenshots/"):
		id := strings.TrimPrefix(path, "/v1/appScreenshots/")
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if it := f.screenshots[id]; it != nil {
			it.Checksum = releaseStringAttr(body.Data.Attributes, "sourceFileChecksum")
			it.Uploaded = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/v1/appScreenshots/"):
		id := strings.TrimPrefix(path, "/v1/appScreenshots/")
		if it := f.screenshots[id]; it != nil {
			if s := f.screenshotSets[it.SetID]; s != nil {
				filtered := s.ItemIDs[:0]
				for _, x := range s.ItemIDs {
					if x != id {
						filtered = append(filtered, x)
					}
				}
				s.ItemIDs = filtered
			}
			delete(f.screenshots, id)
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appStoreVersionLocalizations/") && strings.HasSuffix(path, "/appPreviewSets"):
		verLocID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appStoreVersionLocalizations/"), "/appPreviewSets")
		var out []map[string]any
		for _, s := range f.previewSets {
			if s.VerLocID == verLocID {
				out = append(out, map[string]any{
					"type":       "appPreviewSets",
					"id":         s.ID,
					"attributes": map[string]any{"previewType": s.DisplayType},
				})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appPreviewSets":
		var body struct {
			Data struct {
				Attributes    map[string]any `json:"attributes"`
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("pset")
		f.previewSets[id] = &fakeASCMediaSet{
			ID:          id,
			VerLocID:    body.Data.Relationships["appStoreVersionLocalization"].Data.ID,
			DisplayType: releaseStringAttr(body.Data.Attributes, "previewType"),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "appPreviewSets", "id": id}})

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/v1/appPreviewSets/") && strings.HasSuffix(path, "/appPreviews"):
		setID := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/appPreviewSets/"), "/appPreviews")
		var out []map[string]any
		if s := f.previewSets[setID]; s != nil {
			for _, itemID := range s.ItemIDs {
				if it := f.previews[itemID]; it != nil {
					out = append(out, map[string]any{
						"type": "appPreviews",
						"id":   it.ID,
						"attributes": map[string]any{
							"fileName":           it.FileName,
							"fileSize":           it.FileSize,
							"sourceFileChecksum": it.Checksum,
						},
					})
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/appPreviews":
		var body struct {
			Data struct {
				Attributes    map[string]any `json:"attributes"`
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("pv")
		setID := body.Data.Relationships["appPreviewSet"].Data.ID
		size := int64(body.Data.Attributes["fileSize"].(float64))
		it := &fakeASCMediaItem{
			ID:       id,
			SetID:    setID,
			FileName: releaseStringAttr(body.Data.Attributes, "fileName"),
			FileSize: size,
		}
		f.previews[id] = it
		if s := f.previewSets[setID]; s != nil {
			s.ItemIDs = append(s.ItemIDs, id)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"id": id,
				"attributes": map[string]any{
					"uploadOperations": []map[string]any{{
						"method": http.MethodPut,
						"url":    f.server.URL + "/upload/" + id,
						"offset": 0,
						"length": size,
					}},
				},
			},
		})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/appPreviews/"):
		id := strings.TrimPrefix(path, "/v1/appPreviews/")
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if it := f.previews[id]; it != nil {
			it.Checksum = releaseStringAttr(body.Data.Attributes, "sourceFileChecksum")
			it.Uploaded = true
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/v1/appPreviews/"):
		id := strings.TrimPrefix(path, "/v1/appPreviews/")
		if it := f.previews[id]; it != nil {
			if s := f.previewSets[it.SetID]; s != nil {
				filtered := s.ItemIDs[:0]
				for _, x := range s.ItemIDs {
					if x != id {
						filtered = append(filtered, x)
					}
				}
				s.ItemIDs = filtered
			}
			delete(f.previews, id)
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && path == "/v1/apps/"+f.appID+"/reviewSubmissions":
		var out []map[string]any
		for _, sub := range f.reviewSubmissions {
			if q.Get("filter[platform]") != "" && q.Get("filter[platform]") != sub.Platform {
				continue
			}
			out = append(out, map[string]any{
				"type":       "reviewSubmissions",
				"id":         sub.ID,
				"attributes": map[string]any{"platform": sub.Platform, "state": sub.State},
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})

	case r.Method == http.MethodPost && path == "/v1/reviewSubmissions":
		var body struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		id := f.allocID("sub")
		f.reviewSubmissions[id] = &fakeReleaseASCSubmission{
			ID:       id,
			Platform: releaseStringAttr(body.Data.Attributes, "platform"),
			State:    "READY_FOR_REVIEW",
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "reviewSubmissions", "id": id}})

	case r.Method == http.MethodPost && path == "/v1/reviewSubmissionItems":
		var body struct {
			Data struct {
				Relationships map[string]struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				} `json:"relationships"`
			} `json:"data"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		subID := body.Data.Relationships["reviewSubmission"].Data.ID
		verID := body.Data.Relationships["appStoreVersion"].Data.ID
		if sub := f.reviewSubmissions[subID]; sub != nil {
			sub.VersionID = verID
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"type": "reviewSubmissionItems", "id": f.allocID("subitem")}})

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/v1/reviewSubmissions/"):
		id := strings.TrimPrefix(path, "/v1/reviewSubmissions/")
		if sub := f.reviewSubmissions[id]; sub != nil {
			sub.State = "WAITING_FOR_REVIEW"
			if v := f.versions[sub.VersionID]; v != nil {
				v.State = "WAITING_FOR_REVIEW"
			}
		}
		f.submitCount++
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id}})

	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"errors":[{"code":"NOT_FOUND","detail":"unexpected path: `+path+`"}]}`)
	}
}

func releaseStringAttr(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

// fakeReleaseGooglePlayServer simulates Google Play Android Publisher API v3 with
// transactional edits (writes only take effect on :commit; DELETE discards them).
type fakeReleaseGooglePlayServer struct {
	mu sync.Mutex

	packageName string
	committed   fakeReleasePlayState
	edits       map[string]*fakeReleasePlayState
	nextEditID  int

	commitCount       int
	bundleUploadCount int
	imageUploadCount  int
	listingPutCount   int
	deletedEdits      int
	failNextListing   bool
	server            *httptest.Server
}

type fakeReleasePlayState struct {
	bundles  map[int64]bool
	tracks   map[string]playTrack
	details  playAppDetails
	listings map[string]playListingRecord
	images   map[string]map[string][]playImageRecord // lang -> imgType -> images
}

func clonePlayState(s fakeReleasePlayState) fakeReleasePlayState {
	out := fakeReleasePlayState{
		bundles:  map[int64]bool{},
		tracks:   map[string]playTrack{},
		details:  s.details,
		listings: map[string]playListingRecord{},
		images:   map[string]map[string][]playImageRecord{},
	}
	maps.Copy(out.bundles, s.bundles)
	for k, tr := range s.tracks {
		cp := tr
		cp.Releases = append([]playRelease(nil), tr.Releases...)
		out.tracks[k] = cp
	}
	maps.Copy(out.listings, s.listings)
	for lang, m := range s.images {
		out.images[lang] = map[string][]playImageRecord{}
		for imgType, list := range m {
			out.images[lang][imgType] = append([]playImageRecord(nil), list...)
		}
	}
	return out
}

func newFakeReleaseGooglePlayServer(t *testing.T, pkg string, initialTracks map[string]playTrack) *fakeReleaseGooglePlayServer {
	t.Helper()
	st := fakeReleasePlayState{
		bundles:  map[int64]bool{},
		tracks:   map[string]playTrack{},
		listings: map[string]playListingRecord{},
		images:   map[string]map[string][]playImageRecord{},
	}
	maps.Copy(st.tracks, initialTracks)
	f := &fakeReleaseGooglePlayServer{
		packageName: pkg,
		committed:   st,
		edits:       map[string]*fakeReleasePlayState{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeReleaseGooglePlayServer) client() *googlePlayClient {
	return &googlePlayClient{
		baseURL:       f.server.URL,
		uploadBaseURL: f.server.URL,
		httpClient:    f.server.Client(),
		tokenFunc:     func(context.Context) (string, error) { return "test-play-token", nil },
	}
}

func (f *fakeReleaseGooglePlayServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	basePrefix := "/androidpublisher/v3/applications/" + f.packageName + "/edits"
	uploadPrefix := "/upload" + basePrefix

	// Open edit.
	if r.Method == http.MethodPost && r.URL.Path == basePrefix {
		f.nextEditID++
		id := fmt.Sprintf("edit-%d", f.nextEditID)
		cp := clonePlayState(f.committed)
		f.edits[id] = &cp
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
		return
	}

	// Upload endpoints.
	if after, ok := strings.CutPrefix(r.URL.Path, uploadPrefix+"/"); ok {
		rest := after
		parts := strings.Split(rest, "/")
		editID := parts[0]
		st, ok := f.edits[editID]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if len(parts) == 2 && parts[1] == "bundles" && r.Method == http.MethodPost {
			data, _ := io.ReadAll(r.Body)
			id, err := apk.ReadBundleIdentity(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"invalid aab"}}`)
				return
			}
			st.bundles[id.VersionCode] = true
			f.bundleUploadCount++
			_ = json.NewEncoder(w).Encode(map[string]int64{"versionCode": id.VersionCode})
			return
		}
		if len(parts) == 4 && parts[1] == "listings" && r.Method == http.MethodPost {
			lang, imgType := parts[2], parts[3]
			data, _ := io.ReadAll(r.Body)
			sum := sha256.Sum256(data)
			if st.images[lang] == nil {
				st.images[lang] = map[string][]playImageRecord{}
			}
			rec := playImageRecord{
				ID:     fmt.Sprintf("img-%d", len(st.images[lang][imgType])+1),
				SHA256: hex.EncodeToString(sum[:]),
			}
			st.images[lang][imgType] = append(st.images[lang][imgType], rec)
			f.imageUploadCount++
			_ = json.NewEncoder(w).Encode(map[string]any{"image": rec})
			return
		}
	}

	if !strings.HasPrefix(r.URL.Path, basePrefix+"/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, basePrefix+"/")

	// Edit actions: :validate, :commit.
	if idx := strings.IndexByte(rest, ':'); idx >= 0 && !strings.Contains(rest[:idx], "/") {
		editID, action := rest[:idx], rest[idx+1:]
		st, ok := f.edits[editID]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch action {
		case "validate":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": editID})
		case "commit":
			f.committed = clonePlayState(*st)
			delete(f.edits, editID)
			f.commitCount++
			_ = json.NewEncoder(w).Encode(map[string]string{"id": editID})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}

	parts := strings.Split(rest, "/")
	editID := parts[0]
	st, ok := f.edits[editID]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	// Delete edit.
	if len(parts) == 1 && r.Method == http.MethodDelete {
		delete(f.edits, editID)
		f.deletedEdits++
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch {
	case len(parts) == 2 && parts[1] == "bundles" && r.Method == http.MethodGet:
		var list []map[string]int64
		for vc := range st.bundles {
			list = append(list, map[string]int64{"versionCode": vc})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"bundles": list})

	case len(parts) == 3 && parts[1] == "tracks" && r.Method == http.MethodGet:
		trackID := parts[2]
		tr, ok := st.tracks[trackID]
		if !ok {
			tr = playTrack{ID: trackID}
		}
		_ = json.NewEncoder(w).Encode(tr)

	case len(parts) == 3 && parts[1] == "tracks" && r.Method == http.MethodPut:
		trackID := parts[2]
		var tr playTrack
		_ = json.NewDecoder(r.Body).Decode(&tr)
		if tr.ID == "" {
			tr.ID = trackID
		}
		st.tracks[trackID] = tr
		_ = json.NewEncoder(w).Encode(tr)

	case len(parts) == 2 && parts[1] == "details" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(st.details)

	case len(parts) == 2 && parts[1] == "details" && r.Method == http.MethodPatch:
		var patch playAppDetails
		_ = json.NewDecoder(r.Body).Decode(&patch)
		if patch.DefaultLanguage != "" {
			st.details.DefaultLanguage = patch.DefaultLanguage
		}
		if patch.ContactEmail != "" {
			st.details.ContactEmail = patch.ContactEmail
		}
		if patch.ContactWebsite != "" {
			st.details.ContactWebsite = patch.ContactWebsite
		}
		if patch.ContactPhone != "" {
			st.details.ContactPhone = patch.ContactPhone
		}
		_ = json.NewEncoder(w).Encode(st.details)

	case len(parts) == 2 && parts[1] == "listings" && r.Method == http.MethodGet:
		var list []playListingRecord
		for _, l := range st.listings {
			list = append(list, l)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"listings": list})

	case len(parts) == 3 && parts[1] == "listings" && r.Method == http.MethodPut:
		if f.failNextListing {
			f.failNextListing = false
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"status":"INTERNAL","message":"simulated play metadata failure"}}`)
			return
		}
		lang := parts[2]
		var rec playListingRecord
		_ = json.NewDecoder(r.Body).Decode(&rec)
		rec.Language = lang
		st.listings[lang] = rec
		f.listingPutCount++
		_ = json.NewEncoder(w).Encode(rec)

	case len(parts) == 4 && parts[1] == "listings" && r.Method == http.MethodGet:
		lang, imgType := parts[2], parts[3]
		var imgs []playImageRecord
		if m := st.images[lang]; m != nil {
			imgs = m[imgType]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"images": imgs})

	case len(parts) == 4 && parts[1] == "listings" && r.Method == http.MethodDelete:
		lang, imgType := parts[2], parts[3]
		if m := st.images[lang]; m != nil {
			delete(m, imgType)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": []any{}})

	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// writeDualStoreReleaseFixture sets up a complete project with nsgo.yaml,
// two-language store listings & media, a signed iOS .ipa, and a signed Android .aab.
func writeDualStoreReleaseFixture(t *testing.T, buildNum int, extraNSGoYAML string) string {
	t.Helper()
	root := t.TempDir()
	writeValidTwoLanguageListings(t, root)
	nsgoYAML := fmt.Sprintf(`name: Orbit Notes
id: dev.example.orbit
version: 1.4.0
build_number: %d
copyright: "© 2026 Example Studio"
store:
  dir: store
  app_store:
    platform: ios
    submit: true
  google_play:
    track: production
%s`, buildNum, extraNSGoYAML)
	writeFiles(t, root, map[string]string{"nsgo.yaml": nsgoYAML})

	p, err := load(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.releaseDir(), 0o755); err != nil {
		t.Fatal(err)
	}

	// Build a valid iOS IPA in dist/releases.
	appDir := filepath.Join(t.TempDir(), "OrbitNotes.app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := encodePlist(map[string]any{
		"CFBundleIdentifier":         p.ID,
		"CFBundleShortVersionString": p.Version,
		"CFBundleVersion":            fmt.Sprintf("%d", buildNum),
		"CFBundleName":               p.Name,
		"CFBundleExecutable":         "OrbitNotes",
		"CFBundlePackageType":        "APPL",
		"CFBundleSupportedPlatforms": []any{"iPhoneOS"},
	})
	if err := os.WriteFile(filepath.Join(appDir, "Info.plist"), plist, 0o644); err != nil {
		t.Fatal(err)
	}
	ipaPath := filepath.Join(p.releaseDir(), p.releaseName("ios", ".ipa"))
	if err := writeIPA(appDir, ipaPath); err != nil {
		t.Fatal(err)
	}

	// Build a valid Android AAB in dist/releases.
	key, err := apk.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	var aabBuf bytes.Buffer
	m := apk.Manifest{Package: p.ID, Label: p.Name, VersionName: p.Version, VersionCode: buildNum}
	if err := apk.WriteBundle(&aabBuf, androidruntime.Manifest, m, nil, key); err != nil {
		t.Fatal(err)
	}
	aabPath := filepath.Join(p.releaseDir(), p.releaseName("android_universal", ".aab"))
	if err := os.WriteFile(aabPath, aabBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPublishReleasePrepareReview(t *testing.T) {
	root := writeDualStoreReleaseFixture(t, 10400, "")
	if err := os.Rename(filepath.Join(root, "store"), filepath.Join(root, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"nsgo.yaml": "name: Orbit Notes\nid: dev.example.orbit\nversion: 1.4.0\nbuild_number: 10400\n"})
	server := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
	opts := releasePublishOptions{store: "appstore", platform: "ios", prepareReview: true, appStoreClient: server.client(), out: io.Discard}
	if err := runPublishRelease(t.Context(), opts, root); err == nil || server.writeCount != 0 {
		t.Fatal("attempted to upload a missing build")
	}
	id := server.addBuild("IOS", "1.4.0", "10400", "VALID")
	opts.plan = true
	if err := runPublishRelease(t.Context(), opts, root); err != nil || server.writeCount != 0 {
		t.Fatalf("plan %v writes %d", err, server.writeCount)
	}
	opts.plan = false
	for range 2 {
		if err := runPublishRelease(t.Context(), opts, root); err != nil {
			t.Fatal(err)
		}
	}
	if server.writeCount != 2 || len(server.versions) != 1 || server.submitCount != 0 {
		t.Fatalf("writes %d versions %d submissions %d", server.writeCount, len(server.versions), server.submitCount)
	}
	for _, v := range server.versions {
		if v.BuildID != id {
			t.Fatalf("attached %s", v.BuildID)
		}
	}
}

func TestPublishReleasePlanApplyAndIdempotentRerun(t *testing.T) {
	root := writeDualStoreReleaseFixture(t, 10400, "")
	asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
	play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
		"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
	})

	var appleUploads int
	uploadFn := func(_ context.Context, _ string, b appleUpload) error {
		appleUploads++
		asc.addBuild(b.platform, b.version, b.build, "VALID")
		return nil
	}

	// 1. -plan lists every pending change across both stores and writes NOTHING.
	var planBuf bytes.Buffer
	err := runPublishRelease(t.Context(), releasePublishOptions{
		plan:             true,
		out:              &planBuf,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root)
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	planOut := planBuf.String()
	for _, want := range []string{
		"Release plan for Orbit Notes 1.4.0",
		"App Store Connect",
		"[upload", "appstore.upload",
		"[create", "appstore.metadata",
		"[update", "appstore.attach_build",
		"[create", "appstore.submit",
		"Google Play",
		"play.upload",
		"play.metadata",
		"play.release",
	} {
		if !strings.Contains(planOut, want) {
			t.Errorf("plan output missing %q:\n%s", want, planOut)
		}
	}
	if asc.writeCount != 0 || appleUploads != 0 {
		t.Fatalf("-plan wrote to App Store Connect: writes=%d uploads=%d", asc.writeCount, appleUploads)
	}
	if play.commitCount != 0 || play.bundleUploadCount != 0 || play.listingPutCount != 0 || play.imageUploadCount != 0 {
		t.Fatalf("-plan wrote to Google Play: commits=%d bundles=%d listings=%d images=%d", play.commitCount, play.bundleUploadCount, play.listingPutCount, play.imageUploadCount)
	}
	if play.deletedEdits != 1 || len(play.edits) != 0 {
		t.Fatalf("-plan left an open Google Play edit: deleted=%d open=%d", play.deletedEdits, len(play.edits))
	}
	if _, err := os.Stat(filepath.Join(root, ".nsgo", defaultReleaseStateFile)); !os.IsNotExist(err) {
		t.Fatalf("-plan must not create checkpoint file, stat=%v", err)
	}

	// 2. -plan -json produces machine-readable JSON with every pending step and diff.
	var jsonBuf bytes.Buffer
	err = runPublishRelease(t.Context(), releasePublishOptions{
		plan:             true,
		jsonOut:          true,
		out:              &jsonBuf,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root)
	if err != nil {
		t.Fatalf("plan -json failed: %v", err)
	}
	var jp releasePlan
	if err := json.Unmarshal(jsonBuf.Bytes(), &jp); err != nil {
		t.Fatalf("decode plan JSON: %v\n%s", err, jsonBuf.String())
	}
	if !jp.DryRun || !jp.HasChanges || len(jp.Stores) != 2 {
		t.Fatalf("unexpected JSON plan header: %+v", jp)
	}

	// 3. Apply without -plan performs every step across both stores.
	var applyBuf bytes.Buffer
	err = runPublishRelease(t.Context(), releasePublishOptions{
		out:              &applyBuf,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if appleUploads != 1 || asc.submitCount != 1 {
		t.Fatalf("App Store apply counts: uploads=%d submits=%d, want 1, 1", appleUploads, asc.submitCount)
	}
	if play.bundleUploadCount != 1 || play.listingPutCount != 2 || play.commitCount != 3 {
		t.Fatalf("Google Play apply counts: bundles=%d listings=%d commits=%d", play.bundleUploadCount, play.listingPutCount, play.commitCount)
	}
	prod := play.committed.tracks["production"]
	if len(prod.Releases) != 1 || prod.Releases[0].Status != "completed" || prod.Releases[0].VersionCodes[0] != "10400" || len(prod.Releases[0].ReleaseNotes) != 2 {
		t.Fatalf("unexpected final Play track: %+v", prod)
	}

	// 4. Running again reports nothing to do and sends ZERO write requests.
	prevASCWrites := asc.writeCount
	prevPlayCommits := play.commitCount
	var rerunBuf bytes.Buffer
	err = runPublishRelease(t.Context(), releasePublishOptions{
		out:              &rerunBuf,
		jsonOut:          true,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root)
	if err != nil {
		t.Fatalf("re-run failed: %v", err)
	}
	var rerunPlan releasePlan
	if err := json.Unmarshal(rerunBuf.Bytes(), &rerunPlan); err != nil {
		t.Fatalf("decode re-run JSON: %v", err)
	}
	if rerunPlan.HasChanges {
		t.Fatalf("re-run reported HasChanges=true:\n%s", rerunBuf.String())
	}
	if asc.writeCount != prevASCWrites {
		t.Fatalf("re-run wrote to App Store Connect: before=%d after=%d", prevASCWrites, asc.writeCount)
	}
	if play.commitCount != prevPlayCommits {
		t.Fatalf("re-run committed to Google Play: before=%d after=%d", prevPlayCommits, play.commitCount)
	}
	if appleUploads != 1 || play.bundleUploadCount != 1 {
		t.Fatalf("re-run re-uploaded binaries: apple=%d play=%d", appleUploads, play.bundleUploadCount)
	}

	// Also verify human output says "Nothing to do." on -plan after apply.
	var emptyPlanBuf bytes.Buffer
	err = runPublishRelease(t.Context(), releasePublishOptions{
		plan:             true,
		out:              &emptyPlanBuf,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root)
	if err != nil {
		t.Fatalf("post-apply plan failed: %v", err)
	}
	if !strings.Contains(emptyPlanBuf.String(), "Nothing to do.") {
		t.Fatalf("expected Nothing to do. in:\n%s", emptyPlanBuf.String())
	}
}

func TestPublishReleaseResumesAfterUploadFailure(t *testing.T) {
	t.Run("interrupted after App Store upload", func(t *testing.T) {
		root := writeDualStoreReleaseFixture(t, 10401, "")
		asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
		asc.failNextMetadata = true
		play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
			"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
		})

		var appleUploads int
		uploadFn := func(_ context.Context, _ string, b appleUpload) error {
			appleUploads++
			asc.addBuild(b.platform, b.version, b.build, "VALID")
			return nil
		}

		// First run uploads to App Store Connect, then fails during App Store metadata.
		err := runPublishRelease(t.Context(), releasePublishOptions{
			out:              io.Discard,
			appStoreClient:   asc.client(),
			googlePlayClient: play.client(),
			appleUploadFunc:  uploadFn,
		}, root)
		if err == nil || !strings.Contains(err.Error(), "simulated metadata failure") {
			t.Fatalf("expected simulated metadata failure, got: %v", err)
		}
		if appleUploads != 1 {
			t.Fatalf("appleUploads = %d, want 1", appleUploads)
		}

		// Checkpoint recorded appstore.upload=done and appstore.metadata=failed.
		cp, err := loadReleaseCheckpoint(filepath.Join(root, ".nsgo", defaultReleaseStateFile), "dev.example.orbit", "1.4.0")
		if err != nil || cp == nil {
			t.Fatalf("checkpoint load: %v, %v", cp, err)
		}
		if cp.Steps["appstore.upload"].Status != "done" || cp.Steps["appstore.metadata"].Status != "failed" {
			t.Fatalf("unexpected checkpoint steps: %+v", cp.Steps)
		}

		// Re-run resumes without uploading the IPA again and finishes both stores.
		var resumeBuf bytes.Buffer
		err = runPublishRelease(t.Context(), releasePublishOptions{
			out:              &resumeBuf,
			jsonOut:          true,
			appStoreClient:   asc.client(),
			googlePlayClient: play.client(),
			appleUploadFunc:  uploadFn,
		}, root)
		if err != nil {
			t.Fatalf("resume failed: %v", err)
		}
		if appleUploads != 1 {
			t.Fatalf("resume uploaded IPA a second time: appleUploads = %d", appleUploads)
		}
		if asc.submitCount != 1 || play.bundleUploadCount != 1 || play.commitCount != 3 {
			t.Fatalf("resume did not finish release: submit=%d playBundles=%d playCommits=%d", asc.submitCount, play.bundleUploadCount, play.commitCount)
		}
		var rep releasePlan
		if err := json.Unmarshal(resumeBuf.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		if rep.Stores[0].Steps[0].Action != actionReuse || rep.Stores[0].Steps[0].Status != "reused" {
			t.Fatalf("expected appstore.upload reused, got %+v", rep.Stores[0].Steps[0])
		}
	})

	t.Run("interrupted after Google Play bundle upload", func(t *testing.T) {
		root := writeDualStoreReleaseFixture(t, 10402, "")
		asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
		play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
			"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
		})
		play.failNextListing = true

		var appleUploads int
		uploadFn := func(_ context.Context, _ string, b appleUpload) error {
			appleUploads++
			asc.addBuild(b.platform, b.version, b.build, "VALID")
			return nil
		}

		// First run completes App Store, uploads Play bundle as draft, then fails in Play metadata.
		err := runPublishRelease(t.Context(), releasePublishOptions{
			out:              io.Discard,
			appStoreClient:   asc.client(),
			googlePlayClient: play.client(),
			appleUploadFunc:  uploadFn,
		}, root)
		if err == nil || !strings.Contains(err.Error(), "simulated play metadata failure") {
			t.Fatalf("expected simulated play metadata failure, got: %v", err)
		}
		if appleUploads != 1 || play.bundleUploadCount != 1 {
			t.Fatalf("uploads before failure: apple=%d play=%d, want 1, 1", appleUploads, play.bundleUploadCount)
		}

		// Even if local checkpoint is removed (e.g. fresh CI runner), live store state prevents re-upload!
		_ = os.Remove(filepath.Join(root, ".nsgo", defaultReleaseStateFile))

		prevASCWrites := asc.writeCount
		err = runPublishRelease(t.Context(), releasePublishOptions{
			out:              io.Discard,
			appStoreClient:   asc.client(),
			googlePlayClient: play.client(),
			appleUploadFunc:  uploadFn,
		}, root)
		if err != nil {
			t.Fatalf("resume after Play upload failed: %v", err)
		}
		if appleUploads != 1 || play.bundleUploadCount != 1 {
			t.Fatalf("resume re-uploaded binaries: apple=%d play=%d", appleUploads, play.bundleUploadCount)
		}
		if asc.writeCount != prevASCWrites {
			t.Fatalf("resume re-wrote App Store Connect: before=%d after=%d", prevASCWrites, asc.writeCount)
		}
		prod := play.committed.tracks["production"]
		if len(prod.Releases) != 1 || prod.Releases[0].Status != "completed" || prod.Releases[0].VersionCodes[0] != "10402" {
			t.Fatalf("Play track not promoted after resume: %+v", prod)
		}
	})
}

func TestPublishReleaseSelectiveDiffOnlyUpdatesChangedFieldsAndMedia(t *testing.T) {
	root := writeDualStoreReleaseFixture(t, 10405, "")
	asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
	asc.versions["ver-prev"] = &fakeASCVersion{
		ID:            "ver-prev",
		Platform:      "IOS",
		VersionString: "1.3.0",
		State:         "READY_FOR_SALE",
	}
	play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
		"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
	})
	uploadFn := func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(b.platform, b.version, b.build, "VALID")
		return nil
	}

	// Initial full publish.
	if err := runPublishRelease(t.Context(), releasePublishOptions{
		out:              io.Discard,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root); err != nil {
		t.Fatal(err)
	}

	// Edit ONLY en-US release_notes.md and one screenshot; zh-Hans stays untouched.
	writeFiles(t, root, map[string]string{
		"store/en-US/release_notes.md": "Updated English release notes.\n",
	})
	newPNG := makeMediaTestPNG(t, 1080, 1920, false, 99)
	if err := os.WriteFile(filepath.Join(root, "store", "en-US", "screenshots", "phone-1.png"), newPNG, 0o644); err != nil {
		t.Fatal(err)
	}

	prevASCMedia := asc.mediaUploadCount
	prevPlayImages := play.imageUploadCount
	prevPlayListings := play.listingPutCount

	var planBuf bytes.Buffer
	if err := runPublishRelease(t.Context(), releasePublishOptions{
		plan:             true,
		jsonOut:          true,
		out:              &planBuf,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root); err != nil {
		t.Fatal(err)
	}
	var jp releasePlan
	if err := json.Unmarshal(planBuf.Bytes(), &jp); err != nil {
		t.Fatal(err)
	}
	// App Store should diff ONLY en-US.release_notes (no media, no zh-Hans, no resubmit).
	ascMeta := jp.Stores[0].Steps[1]
	if len(ascMeta.Diffs) != 1 || ascMeta.Diffs[0].Field != "en-US.release_notes" {
		t.Fatalf("unexpected App Store diffs: %+v", ascMeta.Diffs)
	}
	if jp.Stores[0].Steps[3].Action != actionUnchanged {
		t.Fatalf("existing review submission should stay unchanged, got %+v", jp.Stores[0].Steps[3])
	}
	// Google Play should diff ONLY en-US.phoneScreenshots (metadata) and track release_notes.
	playMeta := jp.Stores[1].Steps[1]
	if len(playMeta.Diffs) != 1 || playMeta.Diffs[0].Field != "en-US.phoneScreenshots" {
		t.Fatalf("unexpected Play metadata diffs: %+v", playMeta.Diffs)
	}

	// Apply the incremental update.
	if err := runPublishRelease(t.Context(), releasePublishOptions{
		out:              io.Discard,
		appStoreClient:   asc.client(),
		googlePlayClient: play.client(),
		appleUploadFunc:  uploadFn,
	}, root); err != nil {
		t.Fatal(err)
	}
	if asc.mediaUploadCount != prevASCMedia {
		t.Fatalf("unchanged App Store media was re-uploaded: before=%d after=%d", prevASCMedia, asc.mediaUploadCount)
	}
	if asc.submitCount != 1 {
		t.Fatalf("existing submission was duplicated: submitCount=%d", asc.submitCount)
	}
	if play.imageUploadCount != prevPlayImages+1 {
		t.Fatalf("expected exactly 1 changed Play image upload, got delta=%d", play.imageUploadCount-prevPlayImages)
	}
	if play.listingPutCount != prevPlayListings {
		t.Fatalf("unchanged Play text listings were re-written: before=%d after=%d", prevPlayListings, play.listingPutCount)
	}
}

func TestPublishReleaseStagedRolloutAndPreflightFailures(t *testing.T) {
	t.Run("Google Play staged rollout start and increase", func(t *testing.T) {
		root := writeDualStoreReleaseFixture(t, 10410, "    rollout: 0.1\n    release_name: \"1.4\"\n    in_app_update_priority: 3\n")
		play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
			"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
		})

		if err := runPublishRelease(t.Context(), releasePublishOptions{
			store:            "play",
			out:              io.Discard,
			googlePlayClient: play.client(),
		}, root); err != nil {
			t.Fatal(err)
		}
		prod := play.committed.tracks["production"]
		if len(prod.Releases) != 2 || prod.Releases[0].Status != "completed" || prod.Releases[1].Status != "inProgress" || *prod.Releases[1].UserFraction != 0.1 {
			t.Fatalf("unexpected staged rollout track: %+v", prod)
		}

		// Raising rollout to 0.5 reuses the bundle and updates only the fraction.
		f50 := 0.5
		if err := runPublishRelease(t.Context(), releasePublishOptions{
			store:            "play",
			rollout:          &f50,
			out:              io.Discard,
			googlePlayClient: play.client(),
		}, root); err != nil {
			t.Fatal(err)
		}
		if play.bundleUploadCount != 1 {
			t.Fatalf("expected bundle reuse on rollout increase, uploads=%d", play.bundleUploadCount)
		}
		prod = play.committed.tracks["production"]
		if len(prod.Releases) != 2 || *prod.Releases[1].UserFraction != 0.5 {
			t.Fatalf("expected rollout fraction 0.5, got %+v", prod)
		}
	})

	t.Run("preflight failure blocks writes to both stores", func(t *testing.T) {
		root := writeDualStoreReleaseFixture(t, 10200, "") // older than track's 10300!
		asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
		play := newFakeReleaseGooglePlayServer(t, "dev.example.orbit", map[string]playTrack{
			"production": {ID: "production", Releases: []playRelease{{VersionCodes: []string{"10300"}, Status: "completed"}}},
		})
		called := false
		err := runPublishRelease(t.Context(), releasePublishOptions{
			out:              io.Discard,
			appStoreClient:   asc.client(),
			googlePlayClient: play.client(),
			appleUploadFunc: func(context.Context, string, appleUpload) error {
				called = true
				return errors.New("must not upload")
			},
		}, root)
		if err == nil || !strings.Contains(err.Error(), "highest version code 10300") {
			t.Fatalf("expected stale Play version code preflight error, got %v", err)
		}
		if called || asc.writeCount != 0 || play.commitCount != 0 {
			t.Fatalf("preflight error leaked writes: appleUpload=%v ascWrites=%d playCommits=%d", called, asc.writeCount, play.commitCount)
		}
	})

	t.Run("unconfigured steps are skipped cleanly", func(t *testing.T) {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{
			"nsgo.yaml": "name: Minimal App\nid: dev.example.minimal\nversion: 1.0.0\n",
		})
		asc := newFakeReleaseAppStoreServer(t, "app-99", "dev.example.minimal")
		var buf bytes.Buffer
		err := runPublishRelease(t.Context(), releasePublishOptions{
			store:          "appstore",
			plan:           true,
			jsonOut:        true,
			out:            &buf,
			appStoreClient: asc.client(),
		}, root)
		if err != nil {
			t.Fatal(err)
		}
		var jp releasePlan
		if err := json.Unmarshal(buf.Bytes(), &jp); err != nil {
			t.Fatal(err)
		}
		if jp.HasChanges {
			t.Fatalf("minimal unconfigured app should have no changes: %+v", jp)
		}
		for _, step := range jp.Stores[0].Steps {
			if step.Action != actionSkip {
				t.Errorf("step %s action = %s, want skip", step.ID, step.Action)
			}
		}
	})

	t.Run("macOS pkg, existing submission, version mismatch and fresh flag", func(t *testing.T) {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{
			"nsgo.yaml": `name: Mac Notes
id: dev.example.macnotes
version: 2.0.0
build_number: 7
store:
  app_store:
    app_id: "mac-app-1"
    platform: macos
    submit: true
`,
		})
		p, err := load(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(p.releaseDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		pkgPath := filepath.Join(p.releaseDir(), p.releaseName("macos_universal", ".pkg"))
		if err := os.WriteFile(pkgPath, []byte("fake-pkg"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Version mismatch fails preflight before any network request.
		asc := newFakeReleaseAppStoreServer(t, "mac-app-1", "dev.example.macnotes")
		err = runPublishRelease(t.Context(), releasePublishOptions{
			store:          "appstore",
			out:            io.Discard,
			appStoreClient: asc.client(),
			readApplePkgFunc: func(context.Context, string) (appleUpload, error) {
				return appleUpload{bundle: "dev.example.macnotes", version: "1.9.0", build: "7", platform: "MAC_OS"}, nil
			},
		}, root)
		if err == nil || !strings.Contains(err.Error(), "differs from release version") {
			t.Fatalf("expected version mismatch error, got %v", err)
		}

		// Pre-existing active review submission is reported as unchanged rather than duplicated.
		buildID := asc.addBuild("MAC_OS", "2.0.0", "7", "VALID")
		asc.versions["ver-1"] = &fakeASCVersion{ID: "ver-1", Platform: "MAC_OS", VersionString: "2.0.0", State: "PREPARE_FOR_SUBMISSION", BuildID: buildID}
		asc.reviewSubmissions["sub-existing"] = &fakeReleaseASCSubmission{ID: "sub-existing", Platform: "MAC_OS", State: "WAITING_FOR_REVIEW", VersionID: "ver-1"}

		var buf bytes.Buffer
		err = runPublishRelease(t.Context(), releasePublishOptions{
			store:          "appstore",
			plan:           true,
			jsonOut:        true,
			fresh:          true,
			out:            &buf,
			appStoreClient: asc.client(),
			readApplePkgFunc: func(context.Context, string) (appleUpload, error) {
				return appleUpload{bundle: "dev.example.macnotes", version: "2.0.0", build: "7", platform: "MAC_OS"}, nil
			},
		}, root)
		if err != nil {
			t.Fatalf("macOS plan failed: %v", err)
		}
		var jp releasePlan
		if err := json.Unmarshal(buf.Bytes(), &jp); err != nil {
			t.Fatal(err)
		}
		if jp.HasChanges {
			t.Fatalf("expected HasChanges=false when build, attachment, and review submission exist: %+v", jp)
		}
		submitStep := jp.Stores[0].Steps[3]
		if submitStep.Action != actionUnchanged || submitStep.ResourceID != "sub-existing" {
			t.Fatalf("expected existing submission unchanged, got %+v", submitStep)
		}
	})
}

func TestPublishReleaseReusesEditableVersionAndOmitsInitialWhatsNew(t *testing.T) {
	root := writeDualStoreReleaseFixture(t, 10410, "")
	asc := newFakeReleaseAppStoreServer(t, "app-42", "dev.example.orbit")
	// Seed Apple's default initial editable "1.0" version (no prior released version).
	asc.versions["ver-init"] = &fakeASCVersion{
		ID:            "ver-init",
		Platform:      "IOS",
		VersionString: "1.0",
		State:         "PREPARE_FOR_SUBMISSION",
	}
	uploadFn := func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(b.platform, b.version, b.build, "VALID")
		return nil
	}

	// 1. -plan reports reusing/renaming 1.0 -> 1.4.0 without writing and skips whatsNew.
	var planBuf bytes.Buffer
	if err := runPublishRelease(t.Context(), releasePublishOptions{
		store:           "appstore",
		plan:            true,
		jsonOut:         true,
		out:             &planBuf,
		appStoreClient:  asc.client(),
		appleUploadFunc: uploadFn,
	}, root); err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if asc.writeCount != 0 {
		t.Fatalf("-plan wrote to App Store Connect: writes=%d", asc.writeCount)
	}
	var jp releasePlan
	if err := json.Unmarshal(planBuf.Bytes(), &jp); err != nil {
		t.Fatal(err)
	}
	metaStep := jp.Stores[0].Steps[1]
	if metaStep.Action != actionUpdate || !strings.Contains(metaStep.Summary, "reuse version 1.0 as 1.4.0") {
		t.Fatalf("unexpected metadata step plan: %+v", metaStep)
	}
	foundRename := false
	for _, d := range metaStep.Diffs {
		if d.Field == "version.version_string" && d.From == "1.0" && d.To == "1.4.0" {
			foundRename = true
		}
		if strings.HasSuffix(d.Field, ".release_notes") {
			t.Errorf("initial release plan unexpectedly included %s diff", d.Field)
		}
	}
	if !foundRename {
		t.Fatalf("plan missing version.version_string rename diff: %+v", metaStep.Diffs)
	}

	// 2. Apply reuses ver-init (no second version created), updates versionString to 1.4.0, omits whatsNew.
	if err := runPublishRelease(t.Context(), releasePublishOptions{
		store:           "appstore",
		out:             io.Discard,
		appStoreClient:  asc.client(),
		appleUploadFunc: uploadFn,
	}, root); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if len(asc.versions) != 1 {
		t.Fatalf("versions count = %d, want 1 (reused ver-init): %+v", len(asc.versions), asc.versions)
	}
	if got := asc.versions["ver-init"].VersionString; got != "1.4.0" {
		t.Errorf("ver-init versionString = %q, want 1.4.0", got)
	}
	for locale, loc := range asc.verLocs {
		if _, has := loc.Attrs["whatsNew"]; has {
			t.Errorf("initial release localization %s unexpectedly sent whatsNew: %v", locale, loc.Attrs["whatsNew"])
		}
	}
}
