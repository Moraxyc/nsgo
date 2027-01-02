package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTestFlightServer is an in-memory App Store Connect API v1 test double covering
// apps, builds, betaGroups, betaTesters, buildBetaDetails, betaAppLocalizations,
// betaBuildLocalizations, betaAppReviewDetails and betaAppReviewSubmissions.
type fakeTestFlightServer struct {
	t *testing.T

	mu sync.Mutex

	appID    string
	bundleID string

	builds            map[string]*fakeTestFlightBuild
	buildPollsLeft    map[string]int // buildID -> number of PROCESSING responses before VALID
	groups            map[string]*fakeASCGroup
	testers           map[string]*fakeASCTester
	groupTesters      map[string]map[string]bool // groupID -> testerID
	groupBuilds       map[string]map[string]bool // groupID -> buildID
	buildTesters      map[string]map[string]bool // buildID -> testerID
	betaAppLocs       map[string]*fakeASCLoc     // id -> loc
	betaBuildLocs     map[string]*fakeASCLoc     // id -> loc
	reviewDetail      *fakeASCReviewDetail
	reviewSubmissions map[string]*fakeASCReviewSubmission // buildID -> submission

	rejectAddGroups422 bool
	paginateGroups     bool

	requests []fakeASCRequest
	nextID   int
	server   *httptest.Server
}

type fakeASCRequest struct {
	Method string
	Path   string
	Body   map[string]any
}

type fakeTestFlightBuild struct {
	ID                      string
	Version                 string // CFBundleShortVersionString
	BuildNumber             string // CFBundleVersion
	Platform                string
	ProcessingState         string
	Expired                 bool
	AudienceType            string
	UsesNonExemptEncryption *bool
	AutoNotifyEnabled       bool
	ExternalBuildState      string
	BetaDetailID            string
}

type fakeASCGroup struct {
	ID                   string
	Name                 string
	IsInternalGroup      bool
	HasAccessToAllBuilds bool
	PublicLinkEnabled    bool
	PublicLinkLimit      int
	FeedbackEnabled      bool
}

type fakeASCTester struct {
	ID        string
	Email     string
	FirstName string
	LastName  string
}

type fakeASCLoc struct {
	ID               string
	ParentID         string
	Locale           string
	WhatsNew         string
	Description      string
	FeedbackEmail    string
	MarketingURL     string
	PrivacyPolicyURL string
}

type fakeASCReviewDetail struct {
	ID                  string
	ContactFirstName    string
	ContactLastName     string
	ContactEmail        string
	ContactPhone        string
	Notes               string
	DemoAccountRequired bool
	DemoAccountName     string
	DemoAccountPassword string
}

type fakeASCReviewSubmission struct {
	ID    string
	State string
}

func newFakeTestFlightServer(t *testing.T, bundleID string) *fakeTestFlightServer {
	t.Helper()
	f := &fakeTestFlightServer{
		t:                 t,
		appID:             "app-1",
		bundleID:          bundleID,
		builds:            map[string]*fakeTestFlightBuild{},
		buildPollsLeft:    map[string]int{},
		groups:            map[string]*fakeASCGroup{},
		testers:           map[string]*fakeASCTester{},
		groupTesters:      map[string]map[string]bool{},
		groupBuilds:       map[string]map[string]bool{},
		buildTesters:      map[string]map[string]bool{},
		betaAppLocs:       map[string]*fakeASCLoc{},
		betaBuildLocs:     map[string]*fakeASCLoc{},
		reviewDetail:      &fakeASCReviewDetail{ID: "review-detail-1"},
		reviewSubmissions: map[string]*fakeASCReviewSubmission{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeTestFlightServer) genID(prefix string) string {
	f.nextID++
	return fmt.Sprintf("%s-%d", prefix, f.nextID)
}

func (f *fakeTestFlightServer) uploader(uploadFn func(context.Context, string, appleUpload) error) appleUploader {
	return appleUploader{
		store: &appStoreClient{
			baseURL:    f.server.URL,
			httpClient: f.server.Client(),
		},
		removeKeyFiles: func() {},
		pollInterval:   time.Millisecond,
		waitTimeout:    2 * time.Second,
		uploadFunc:     uploadFn,
	}
}

func (f *fakeTestFlightServer) mutationRequests() []fakeASCRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeASCRequest
	for _, r := range f.requests {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeTestFlightServer) clearRequests() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func (f *fakeTestFlightServer) addBuild(b *fakeTestFlightBuild) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b.BetaDetailID == "" {
		b.BetaDetailID = "detail-" + b.ID
	}
	if b.ProcessingState == "" {
		b.ProcessingState = "VALID"
	}
	f.builds[b.ID] = b
}

func (f *fakeTestFlightServer) addGroup(g *fakeASCGroup) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.groups[g.ID] = g
}

func (f *fakeTestFlightServer) addTester(tester *fakeASCTester, groupIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.testers[tester.ID] = tester
	for _, gid := range groupIDs {
		if f.groupTesters[gid] == nil {
			f.groupTesters[gid] = map[string]bool{}
		}
		f.groupTesters[gid][tester.ID] = true
	}
}

func (f *fakeTestFlightServer) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var body map[string]any
	if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodDelete {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	f.requests = append(f.requests, fakeASCRequest{Method: r.Method, Path: r.URL.Path, Body: body})

	p := r.URL.Path
	q := r.URL.Query()

	switch {
	case r.Method == http.MethodGet && p == "/v1/apps":
		if q.Get("filter[bundleId]") == f.bundleID {
			writeTestFlightJSON(w, http.StatusOK, map[string]any{
				"data": []map[string]any{{
					"type":       "apps",
					"id":         f.appID,
					"attributes": map[string]any{"bundleId": f.bundleID},
				}},
			})
			return
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": []any{}})

	case r.Method == http.MethodGet && p == "/v1/builds":
		out := make([]map[string]any, 0)
		for _, b := range f.builds {
			if q.Get("filter[app]") != "" && q.Get("filter[app]") != f.appID {
				continue
			}
			if q.Get("filter[version]") != "" && q.Get("filter[version]") != b.BuildNumber {
				continue
			}
			if q.Get("filter[preReleaseVersion.platform]") != "" && q.Get("filter[preReleaseVersion.platform]") != b.Platform {
				continue
			}
			if q.Get("filter[preReleaseVersion.version]") != "" && q.Get("filter[preReleaseVersion.version]") != b.Version {
				continue
			}
			if f.buildPollsLeft[b.ID] > 0 {
				f.buildPollsLeft[b.ID]--
				b.ProcessingState = "PROCESSING"
			} else if b.ProcessingState == "PROCESSING" && q.Get("filter[processingState]") == "" {
				b.ProcessingState = "VALID"
			}
			if states := q.Get("filter[processingState]"); states != "" {
				if !slices.Contains(strings.Split(states, ","), b.ProcessingState) {
					continue
				}
			}
			out = append(out, f.buildResource(b))
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/builds/") && strings.Count(p, "/") == 3:
		id := strings.TrimPrefix(p, "/v1/builds/")
		b, ok := f.builds[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": f.buildResource(b)})

	case r.Method == http.MethodPatch && strings.HasPrefix(p, "/v1/builds/") && strings.Count(p, "/") == 3:
		id := strings.TrimPrefix(p, "/v1/builds/")
		b, ok := f.builds[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		if v, ok := attrs["usesNonExemptEncryption"].(bool); ok {
			b.UsesNonExemptEncryption = &v
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": f.buildResource(b)})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/buildBetaDetail"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/buildBetaDetail")
		b, ok := f.builds[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		attrs := map[string]any{
			"autoNotifyEnabled": b.AutoNotifyEnabled,
		}
		if b.ExternalBuildState != "" {
			attrs["externalBuildState"] = b.ExternalBuildState
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{
				"type":       "buildBetaDetails",
				"id":         b.BetaDetailID,
				"attributes": attrs,
			},
		})

	case r.Method == http.MethodPatch && strings.HasPrefix(p, "/v1/buildBetaDetails/"):
		detailID := strings.TrimPrefix(p, "/v1/buildBetaDetails/")
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		for _, b := range f.builds {
			if b.BetaDetailID == detailID {
				if v, ok := attrs["autoNotifyEnabled"].(bool); ok {
					b.AutoNotifyEnabled = v
				}
				writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"type": "buildBetaDetails", "id": detailID}})
				return
			}
		}
		http.NotFound(w, r)

	case r.Method == http.MethodGet && p == "/v1/apps/"+f.appID+"/betaGroups":
		groups := make([]*fakeASCGroup, 0, len(f.groups))
		for _, g := range f.groups {
			groups = append(groups, g)
		}
		slices.SortFunc(groups, func(a, b *fakeASCGroup) int { return strings.Compare(a.ID, b.ID) })
		if f.paginateGroups && len(groups) > 1 {
			page := q.Get("page")
			if page == "" {
				writeTestFlightJSON(w, http.StatusOK, map[string]any{
					"data":  []map[string]any{f.groupResource(groups[0])},
					"links": map[string]any{"next": f.server.URL + "/v1/apps/" + f.appID + "/betaGroups?page=2"},
				})
				return
			}
			var rest []map[string]any
			for _, g := range groups[1:] {
				rest = append(rest, f.groupResource(g))
			}
			writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": rest})
			return
		}
		out := make([]map[string]any, 0, len(groups))
		for _, g := range groups {
			out = append(out, f.groupResource(g))
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && p == "/v1/betaGroups":
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		g := &fakeASCGroup{
			ID:                   f.genID("group"),
			Name:                 stringAttr(attrs, "name"),
			IsInternalGroup:      boolAttr(attrs, "isInternalGroup"),
			HasAccessToAllBuilds: boolAttr(attrs, "hasAccessToAllBuilds"),
			PublicLinkEnabled:    boolAttr(attrs, "publicLinkEnabled"),
			FeedbackEnabled:      boolAttr(attrs, "feedbackEnabled"),
		}
		if lim, ok := attrs["publicLinkLimit"].(float64); ok {
			g.PublicLinkLimit = int(lim)
		}
		f.groups[g.ID] = g
		writeTestFlightJSON(w, http.StatusCreated, map[string]any{"data": f.groupResource(g)})

	case r.Method == http.MethodGet && p == "/v1/betaTesters":
		out := make([]map[string]any, 0, len(f.testers))
		for _, t := range f.testers {
			out = append(out, map[string]any{
				"type": "betaTesters",
				"id":   t.ID,
				"attributes": map[string]any{
					"email":     t.Email,
					"firstName": t.FirstName,
					"lastName":  t.LastName,
				},
			})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && p == "/v1/betaTesters":
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		tester := &fakeASCTester{
			ID:        f.genID("tester"),
			Email:     stringAttr(attrs, "email"),
			FirstName: stringAttr(attrs, "firstName"),
			LastName:  stringAttr(attrs, "lastName"),
		}
		f.testers[tester.ID] = tester
		if rels, ok := data["relationships"].(map[string]any); ok {
			for _, id := range extractRelIDs(rels, "betaGroups") {
				if f.groupTesters[id] == nil {
					f.groupTesters[id] = map[string]bool{}
				}
				f.groupTesters[id][tester.ID] = true
			}
			for _, id := range extractRelIDs(rels, "builds") {
				if f.buildTesters[id] == nil {
					f.buildTesters[id] = map[string]bool{}
				}
				f.buildTesters[id][tester.ID] = true
			}
		}
		writeTestFlightJSON(w, http.StatusCreated, map[string]any{
			"data": map[string]any{
				"type":       "betaTesters",
				"id":         tester.ID,
				"attributes": map[string]any{"email": tester.Email},
			},
		})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/betaGroups/") && strings.HasSuffix(p, "/relationships/betaTesters"):
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/betaGroups/"), "/relationships/betaTesters")
		out := make([]map[string]any, 0)
		for tid := range f.groupTesters[gid] {
			out = append(out, map[string]any{"type": "betaTesters", "id": tid})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && strings.HasPrefix(p, "/v1/betaGroups/") && strings.HasSuffix(p, "/relationships/betaTesters"):
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/betaGroups/"), "/relationships/betaTesters")
		if f.groupTesters[gid] == nil {
			f.groupTesters[gid] = map[string]bool{}
		}
		for _, id := range extractDataIDs(body) {
			f.groupTesters[gid][id] = true
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/betaGroups/") && strings.HasSuffix(p, "/relationships/builds"):
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/betaGroups/"), "/relationships/builds")
		out := make([]map[string]any, 0)
		for bid := range f.groupBuilds[gid] {
			out = append(out, map[string]any{"type": "builds", "id": bid})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/relationships/betaGroups"):
		bid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/relationships/betaGroups")
		if f.rejectAddGroups422 {
			writeTestFlightJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"errors": []map[string]any{{
					"status": "422",
					"code":   "ENTITY_ERROR.RELATIONSHIP.INVALID",
					"title":  "Unable to add beta groups",
					"detail": "Build is missing export compliance",
				}},
			})
			return
		}
		for _, gid := range extractDataIDs(body) {
			if f.groupBuilds[gid] == nil {
				f.groupBuilds[gid] = map[string]bool{}
			}
			f.groupBuilds[gid][bid] = true
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/relationships/individualTesters"):
		bid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/relationships/individualTesters")
		out := make([]map[string]any, 0)
		for tid := range f.buildTesters[bid] {
			out = append(out, map[string]any{"type": "betaTesters", "id": tid})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/relationships/individualTesters"):
		bid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/relationships/individualTesters")
		if f.buildTesters[bid] == nil {
			f.buildTesters[bid] = map[string]bool{}
		}
		for _, tid := range extractDataIDs(body) {
			f.buildTesters[bid][tid] = true
		}
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodGet && p == "/v1/apps/"+f.appID+"/betaAppLocalizations":
		out := make([]map[string]any, 0)
		for _, loc := range f.betaAppLocs {
			out = append(out, map[string]any{
				"type": "betaAppLocalizations",
				"id":   loc.ID,
				"attributes": map[string]any{
					"locale":           loc.Locale,
					"description":      loc.Description,
					"feedbackEmail":    loc.FeedbackEmail,
					"marketingUrl":     loc.MarketingURL,
					"privacyPolicyUrl": loc.PrivacyPolicyURL,
				},
			})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && p == "/v1/betaAppLocalizations":
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		loc := &fakeASCLoc{
			ID:               f.genID("beta-app-loc"),
			ParentID:         f.appID,
			Locale:           stringAttr(attrs, "locale"),
			Description:      stringAttr(attrs, "description"),
			FeedbackEmail:    stringAttr(attrs, "feedbackEmail"),
			MarketingURL:     stringAttr(attrs, "marketingUrl"),
			PrivacyPolicyURL: stringAttr(attrs, "privacyPolicyUrl"),
		}
		f.betaAppLocs[loc.ID] = loc
		writeTestFlightJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"type": "betaAppLocalizations", "id": loc.ID}})

	case r.Method == http.MethodPatch && strings.HasPrefix(p, "/v1/betaAppLocalizations/"):
		id := strings.TrimPrefix(p, "/v1/betaAppLocalizations/")
		loc, ok := f.betaAppLocs[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		if v, ok := attrs["description"].(string); ok {
			loc.Description = v
		}
		if v, ok := attrs["feedbackEmail"].(string); ok {
			loc.FeedbackEmail = v
		}
		if v, ok := attrs["marketingUrl"].(string); ok {
			loc.MarketingURL = v
		}
		if v, ok := attrs["privacyPolicyUrl"].(string); ok {
			loc.PrivacyPolicyURL = v
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"type": "betaAppLocalizations", "id": loc.ID}})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/betaBuildLocalizations"):
		bid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/betaBuildLocalizations")
		out := make([]map[string]any, 0)
		for _, loc := range f.betaBuildLocs {
			if loc.ParentID != bid {
				continue
			}
			out = append(out, map[string]any{
				"type": "betaBuildLocalizations",
				"id":   loc.ID,
				"attributes": map[string]any{
					"locale":   loc.Locale,
					"whatsNew": loc.WhatsNew,
				},
			})
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": out})

	case r.Method == http.MethodPost && p == "/v1/betaBuildLocalizations":
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		rels, _ := data["relationships"].(map[string]any)
		buildRel, _ := rels["build"].(map[string]any)
		buildData, _ := buildRel["data"].(map[string]any)
		loc := &fakeASCLoc{
			ID:       f.genID("beta-build-loc"),
			ParentID: stringAttr(buildData, "id"),
			Locale:   stringAttr(attrs, "locale"),
			WhatsNew: stringAttr(attrs, "whatsNew"),
		}
		f.betaBuildLocs[loc.ID] = loc
		writeTestFlightJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"type": "betaBuildLocalizations", "id": loc.ID}})

	case r.Method == http.MethodPatch && strings.HasPrefix(p, "/v1/betaBuildLocalizations/"):
		id := strings.TrimPrefix(p, "/v1/betaBuildLocalizations/")
		loc, ok := f.betaBuildLocs[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		if v, ok := attrs["whatsNew"].(string); ok {
			loc.WhatsNew = v
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"type": "betaBuildLocalizations", "id": loc.ID}})

	case r.Method == http.MethodGet && p == "/v1/apps/"+f.appID+"/betaAppReviewDetail":
		d := f.reviewDetail
		writeTestFlightJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{
				"type": "betaAppReviewDetails",
				"id":   d.ID,
				"attributes": map[string]any{
					"contactFirstName":    d.ContactFirstName,
					"contactLastName":     d.ContactLastName,
					"contactEmail":        d.ContactEmail,
					"contactPhone":        d.ContactPhone,
					"notes":               d.Notes,
					"demoAccountRequired": d.DemoAccountRequired,
					"demoAccountName":     d.DemoAccountName,
				},
			},
		})

	case r.Method == http.MethodPatch && p == "/v1/betaAppReviewDetails/"+f.reviewDetail.ID:
		data, _ := body["data"].(map[string]any)
		attrs, _ := data["attributes"].(map[string]any)
		d := f.reviewDetail
		if v, ok := attrs["contactFirstName"].(string); ok {
			d.ContactFirstName = v
		}
		if v, ok := attrs["contactLastName"].(string); ok {
			d.ContactLastName = v
		}
		if v, ok := attrs["contactEmail"].(string); ok {
			d.ContactEmail = v
		}
		if v, ok := attrs["contactPhone"].(string); ok {
			d.ContactPhone = v
		}
		if v, ok := attrs["notes"].(string); ok {
			d.Notes = v
		}
		if v, ok := attrs["demoAccountRequired"].(bool); ok {
			d.DemoAccountRequired = v
		}
		if v, ok := attrs["demoAccountName"].(string); ok {
			d.DemoAccountName = v
		}
		if v, ok := attrs["demoAccountPassword"].(string); ok {
			d.DemoAccountPassword = v
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"type": "betaAppReviewDetails", "id": d.ID}})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/builds/") && strings.HasSuffix(p, "/betaAppReviewSubmission"):
		bid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/builds/"), "/betaAppReviewSubmission")
		sub, ok := f.reviewSubmissions[bid]
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeTestFlightJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{
				"type":       "betaAppReviewSubmissions",
				"id":         sub.ID,
				"attributes": map[string]any{"betaReviewState": sub.State},
			},
		})

	case r.Method == http.MethodPost && p == "/v1/betaAppReviewSubmissions":
		data, _ := body["data"].(map[string]any)
		rels, _ := data["relationships"].(map[string]any)
		buildRel, _ := rels["build"].(map[string]any)
		buildData, _ := buildRel["data"].(map[string]any)
		bid := stringAttr(buildData, "id")
		sub := &fakeASCReviewSubmission{ID: f.genID("sub"), State: "WAITING_FOR_REVIEW"}
		f.reviewSubmissions[bid] = sub
		writeTestFlightJSON(w, http.StatusCreated, map[string]any{
			"data": map[string]any{
				"type":       "betaAppReviewSubmissions",
				"id":         sub.ID,
				"attributes": map[string]any{"betaReviewState": sub.State},
			},
		})

	default:
		f.t.Errorf("unexpected ASC request: %s %s", r.Method, r.URL.String())
		http.NotFound(w, r)
	}
}

func (f *fakeTestFlightServer) buildResource(b *fakeTestFlightBuild) map[string]any {
	attrs := map[string]any{
		"version":         b.BuildNumber,
		"processingState": b.ProcessingState,
		"expired":         b.Expired,
	}
	if b.AudienceType != "" {
		attrs["buildAudienceType"] = b.AudienceType
	}
	if b.UsesNonExemptEncryption != nil {
		attrs["usesNonExemptEncryption"] = *b.UsesNonExemptEncryption
	}
	return map[string]any{
		"type":       "builds",
		"id":         b.ID,
		"attributes": attrs,
	}
}

func (f *fakeTestFlightServer) groupResource(g *fakeASCGroup) map[string]any {
	return map[string]any{
		"type": "betaGroups",
		"id":   g.ID,
		"attributes": map[string]any{
			"name":                 g.Name,
			"isInternalGroup":      g.IsInternalGroup,
			"hasAccessToAllBuilds": g.HasAccessToAllBuilds,
			"publicLinkEnabled":    g.PublicLinkEnabled,
			"feedbackEnabled":      g.FeedbackEnabled,
		},
	}
}

func writeTestFlightJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func stringAttr(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func boolAttr(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func extractDataIDs(body map[string]any) []string {
	arr, _ := body["data"].([]any)
	var out []string
	for _, raw := range arr {
		m, _ := raw.(map[string]any)
		if id, _ := m["id"].(string); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func extractRelIDs(rels map[string]any, name string) []string {
	rel, _ := rels[name].(map[string]any)
	return extractDataIDs(rel)
}

func TestPublishTestFlightInternalGroup(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{ID: "grp-internal", Name: "Internal QA", IsInternalGroup: true})
	asc.addTester(&fakeASCTester{ID: "tst-alice", Email: "alice@example.com"})

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": `name: Example
id: dev.nsgo.example
version: 1.2.3
apple:
  testflight:
    groups: [Internal QA]
    testers: [alice@example.com]
    uses_non_exempt_encryption: false
    notify: false
`,
		"store/en-US/what_to_test.md":   "Test the new offline sync flow.\n",
		"store/zh-Hans/what_to_test.md": "测试全新的离线同步流程。\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	build := appleUpload{bundle: "dev.nsgo.example", version: "1.2.3", build: "42", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{}, p, build)
	if err != nil {
		t.Fatal(err)
	}

	uploads := 0
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		uploads++
		asc.addBuild(&fakeTestFlightBuild{
			ID:                "build-42",
			Version:           b.version,
			BuildNumber:       b.build,
			Platform:          b.platform,
			ProcessingState:   "PROCESSING",
			AutoNotifyEnabled: true,
		})
		asc.mu.Lock()
		asc.buildPollsLeft["build-42"] = 1
		asc.mu.Unlock()
		return nil
	})

	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatalf("publishWithPlan: %v", err)
	}
	if uploads != 1 {
		t.Fatalf("uploads = %d, want 1", uploads)
	}

	b := asc.builds["build-42"]
	if b.UsesNonExemptEncryption == nil || *b.UsesNonExemptEncryption {
		t.Errorf("usesNonExemptEncryption = %v, want false", b.UsesNonExemptEncryption)
	}
	if b.AutoNotifyEnabled {
		t.Errorf("autoNotifyEnabled = true, want false")
	}
	if !asc.groupBuilds["grp-internal"]["build-42"] {
		t.Error("build-42 was not added to Internal QA group")
	}
	if !asc.buildTesters["build-42"]["tst-alice"] {
		t.Error("tst-alice was not assigned as individual tester")
	}
	if _, submitted := asc.reviewSubmissions["build-42"]; submitted {
		t.Error("internal-only distribution should not submit for Beta App Review")
	}
	notesByLocale := map[string]string{}
	for _, loc := range asc.betaBuildLocs {
		notesByLocale[loc.Locale] = loc.WhatsNew
	}
	if notesByLocale["en-US"] != "Test the new offline sync flow." {
		t.Errorf("en-US whatsNew = %q", notesByLocale["en-US"])
	}
	if notesByLocale["zh-Hans"] != "测试全新的离线同步流程。" {
		t.Errorf("zh-Hans whatsNew = %q", notesByLocale["zh-Hans"])
	}
}

func TestPublishTestFlightSkipsExportComplianceWhenInPlist(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{ID: "grp-int", Name: "Internal QA", IsInternalGroup: true})

	build := appleUpload{
		bundle:              "dev.nsgo.example",
		version:             "1.2.3",
		build:               "43",
		platform:            "IOS",
		hasExportCompliance: true,
	}
	plan, err := buildTestFlightPlan(applePublishOptions{
		groups:                  "Internal QA",
		usesNonExemptEncryption: new(false),
	}, nil, build)
	if err != nil {
		t.Fatal(err)
	}
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{ID: "build-43", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatal(err)
	}
	for _, req := range asc.mutationRequests() {
		if req.Method == http.MethodPatch && req.Path == "/v1/builds/build-43" {
			t.Errorf("unexpected PATCH /v1/builds/build-43 when Info.plist already declared export compliance")
		}
	}
}

func TestPublishTestFlightExternalGroupBetaReview(t *testing.T) {
	t.Setenv(betaDemoPasswordEnv, "demo-secret-123")

	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{ID: "grp-ext", Name: "External Beta", IsInternalGroup: false})

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": `name: Example
id: dev.nsgo.example
version: 2.0.0
apple:
  testflight:
    groups: [External Beta]
    uses_non_exempt_encryption: false
`,
		"store/listing.yaml": `version: 1
app_store:
  bundle_id: dev.nsgo.example
  feedback_email: beta@example.com
  beta_review:
    contact_first_name: Jane
    contact_last_name: Doe
    contact_email: jane@example.com
    contact_phone: "+1-555-0100"
    notes: Use the demo account below.
    demo_account_required: true
    demo_account_name: reviewer@example.com
`,
		"store/en-US/listing.yaml": `version: 1
title: Example
description: Full App Store description.
support_url: https://example.com/support
marketing_url: https://example.com
privacy_policy_url: https://example.com/privacy
`,
		"store/en-US/beta_description.md": "Beta testing build for v2.\n",
		"store/en-US/what_to_test.md":     "Check dark mode and offline sync.\n",
		"store/ja/listing.yaml": `version: 1
title: Example
description: 日本語の説明
support_url: https://example.com/ja/support
`,
		"store/ja/what_to_test.md": "ダークモードを確認してください。\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	build := appleUpload{bundle: "dev.nsgo.example", version: "2.0.0", build: "100", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{}, p, build)
	if err != nil {
		t.Fatal(err)
	}

	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{ID: "build-100", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatalf("publishWithPlan: %v", err)
	}

	if !asc.groupBuilds["grp-ext"]["build-100"] {
		t.Error("build-100 was not added to External Beta group")
	}
	if sub := asc.reviewSubmissions["build-100"]; sub == nil || sub.State != "WAITING_FOR_REVIEW" {
		t.Errorf("review submission = %+v, want WAITING_FOR_REVIEW", sub)
	}
	d := asc.reviewDetail
	if d.ContactFirstName != "Jane" || d.ContactLastName != "Doe" || d.ContactEmail != "jane@example.com" ||
		d.ContactPhone != "+1-555-0100" || d.Notes != "Use the demo account below." ||
		!d.DemoAccountRequired || d.DemoAccountName != "reviewer@example.com" || d.DemoAccountPassword != "demo-secret-123" {
		t.Errorf("unexpected betaAppReviewDetail: %+v", d)
	}

	appLocs := map[string]*fakeASCLoc{}
	for _, loc := range asc.betaAppLocs {
		appLocs[loc.Locale] = loc
	}
	if en := appLocs["en-US"]; en == nil || en.Description != "Beta testing build for v2." || en.FeedbackEmail != "beta@example.com" {
		t.Errorf("en-US betaAppLocalization = %+v", en)
	}
	if ja := appLocs["ja"]; ja == nil || ja.Description != "日本語の説明" || ja.FeedbackEmail != "beta@example.com" {
		t.Errorf("ja betaAppLocalization = %+v", ja)
	}
}

func TestPublishTestFlightPreflightFailuresStopBeforeUpload(t *testing.T) {
	t.Run("missing group fails before upload", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		asc.addGroup(&fakeASCGroup{ID: "grp-1", Name: "Existing Group", IsInternalGroup: true})

		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "1", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{groups: "Nonexistent Group"}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		uploaded := false
		u := asc.uploader(func(context.Context, string, appleUpload) error {
			uploaded = true
			return nil
		})
		err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
		if err == nil || !strings.Contains(err.Error(), `does not exist in App Store Connect`) {
			t.Fatalf("err = %v, want missing group error", err)
		}
		if uploaded {
			t.Error("upload ran despite missing group preflight failure")
		}
	})

	t.Run("missing tester fails before upload", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "1", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{testers: "missing@example.com"}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		uploaded := false
		u := asc.uploader(func(context.Context, string, appleUpload) error {
			uploaded = true
			return nil
		})
		err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
		if err == nil || !strings.Contains(err.Error(), `TestFlight tester "missing@example.com" does not exist`) {
			t.Fatalf("err = %v, want missing tester error", err)
		}
		if uploaded {
			t.Error("upload ran despite missing tester preflight failure")
		}
	})

	t.Run("internal/external group mismatch fails before upload", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		asc.addGroup(&fakeASCGroup{ID: "grp-1", Name: "Beta", IsInternalGroup: true})
		dir := t.TempDir()
		tfFile := filepath.Join(dir, "testflight.yaml")
		writeFiles(t, dir, map[string]string{
			"testflight.yaml": "version: 1\ngroups:\n  - name: Beta\n    internal: false\n",
		})
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "1", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{testFlightFile: tfFile}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		uploaded := false
		u := asc.uploader(func(context.Context, string, appleUpload) error {
			uploaded = true
			return nil
		})
		err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
		if err == nil || !strings.Contains(err.Error(), "internal=true") {
			t.Fatalf("err = %v, want internal/external mismatch error", err)
		}
		if uploaded {
			t.Error("upload ran despite group type mismatch")
		}
	})

	t.Run("missing demo password env fails locally before API calls", func(t *testing.T) {
		t.Setenv(betaDemoPasswordEnv, "")
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"nsgo.yaml": `name: Example
id: dev.nsgo.example
apple:
  testflight:
    review:
      demo_account_required: true
      demo_account_name: reviewer@example.com
`,
		})
		p, err := load(dir)
		if err != nil {
			t.Fatal(err)
		}
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "1", platform: "IOS"}
		_, err = buildTestFlightPlan(applePublishOptions{}, p, build)
		if err == nil || !strings.Contains(err.Error(), betaDemoPasswordEnv) {
			t.Fatalf("err = %v, want missing %s error", err, betaDemoPasswordEnv)
		}
	})
}

func TestPublishTestFlightFileSyncIdempotent(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	// Pre-populate one existing tester not yet in the external group.
	asc.addTester(&fakeASCTester{ID: "tst-existing", Email: "existing@example.com"})

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": `name: Example
id: dev.nsgo.example
version: 1.0.0
apple:
  testflight:
    file: testflight.yaml
    uses_non_exempt_encryption: false
`,
		"testflight.yaml": `version: 1
groups:
  - name: Internal QA
    internal: true
    feedback_enabled: true
    testers:
      - alice@example.com
  - name: External Beta
    internal: false
    public_link: true
    public_link_limit: 50
    feedback_enabled: true
    testers:
      - email: bob@example.com
        first_name: Bob
        last_name: Builder
      - existing@example.com
testers:
  - email: carol@example.com
    first_name: Carol
    last_name: Solo
`,
		"store/en-US/what_to_test.md": "Try the beta.\n",
	})
	p, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "10", platform: "MAC_OS"}
	plan, err := buildTestFlightPlan(applePublishOptions{}, p, build)
	if err != nil {
		t.Fatal(err)
	}

	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{ID: "build-10", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.pkg", build, plan); err != nil {
		t.Fatalf("first publish: %v", err)
	}

	if len(asc.groups) != 2 {
		t.Fatalf("groups count = %d, want 2", len(asc.groups))
	}
	if len(asc.testers) != 4 {
		t.Fatalf("testers count = %d, want 4 (existing + alice + bob + carol)", len(asc.testers))
	}
	var extGroupID, intGroupID string
	for _, g := range asc.groups {
		if g.Name == "External Beta" {
			extGroupID = g.ID
			if !g.PublicLinkEnabled || g.PublicLinkLimit != 50 {
				t.Errorf("External Beta public link = (%t, %d), want (true, 50)", g.PublicLinkEnabled, g.PublicLinkLimit)
			}
		} else if g.Name == "Internal QA" {
			intGroupID = g.ID
		}
	}
	if !asc.groupTesters[extGroupID]["tst-existing"] {
		t.Error("existing tester was not added to External Beta")
	}
	if !asc.groupBuilds[intGroupID]["build-10"] || !asc.groupBuilds[extGroupID]["build-10"] {
		t.Error("build-10 not distributed to both synced groups")
	}
	if len(asc.buildTesters["build-10"]) != 1 {
		t.Errorf("individual testers attached = %d, want 1 (carol)", len(asc.buildTesters["build-10"]))
	}
	if asc.reviewSubmissions["build-10"] == nil {
		t.Error("external group build-10 was not submitted for Beta App Review")
	}

	// Re-run sync AND distribution on the same build: must perform ZERO mutations!
	asc.clearRequests()
	state2, err := u.preflightTestFlight(t.Context(), asc.appID, plan)
	if err != nil {
		t.Fatalf("second preflight: %v", err)
	}
	if err := u.syncTestFlightSetup(t.Context(), plan, state2); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	buildRes := ascResource{
		Type: "builds",
		ID:   "build-10",
		Attributes: map[string]any{
			"version":                 "10",
			"processingState":         "VALID",
			"usesNonExemptEncryption": false,
		},
	}
	if err := u.distributeTestFlightBuild(t.Context(), asc.appID, buildRes, build, plan, state2); err != nil {
		t.Fatalf("second distribute: %v", err)
	}
	if muts := asc.mutationRequests(); len(muts) != 0 {
		t.Fatalf("re-run sent %d unexpected mutation(s): %+v", len(muts), muts)
	}
}

func TestPublishTestFlightSkipsInternalAllBuildsGroup(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{
		ID:                   "grp-all",
		Name:                 "App Store Connect Users",
		IsInternalGroup:      true,
		HasAccessToAllBuilds: true,
	})
	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "5", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{groups: "App Store Connect Users"}, nil, build)
	if err != nil {
		t.Fatal(err)
	}
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{ID: "build-5", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatal(err)
	}
	for _, req := range asc.mutationRequests() {
		if strings.HasSuffix(req.Path, "/relationships/betaGroups") {
			t.Errorf("unexpected betaGroups relationship POST for internal all-builds group: %+v", req)
		}
	}
}

func TestPublishTestFlightAddGroups422Diagnostics(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{ID: "grp-ext", Name: "External", IsInternalGroup: false})
	asc.rejectAddGroups422 = true

	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "7", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{groups: "External"}, nil, build)
	if err != nil {
		t.Fatal(err)
	}
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{
			ID:                 "build-7",
			Version:            b.version,
			BuildNumber:        b.build,
			Platform:           b.platform,
			ExternalBuildState: "MISSING_EXPORT_COMPLIANCE",
		})
		return nil
	})
	err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
	if err == nil || !strings.Contains(err.Error(), "MISSING_EXPORT_COMPLIANCE") || !strings.Contains(err.Error(), "uses_non_exempt_encryption") {
		t.Fatalf("err = %v, want 422 diagnostic naming MISSING_EXPORT_COMPLIANCE and uses_non_exempt_encryption", err)
	}
}

func TestPublishTestFlightDryRun(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"testflight.yaml":       "version: 1\ngroups:\n  - name: New Beta\n    internal: false\n    testers: [a@example.com]\n",
		"en-US/what_to_test.md": "Notes\n",
	})
	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "8", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{
		testFlightFile:          filepath.Join(dir, "testflight.yaml"),
		listings:                dir,
		usesNonExemptEncryption: new(false),
		dryRun:                  true,
	}, nil, build)
	if err != nil {
		t.Fatal(err)
	}
	uploaded := false
	u := asc.uploader(func(context.Context, string, appleUpload) error {
		uploaded = true
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if uploaded {
		t.Error("dry-run invoked upload")
	}
	if muts := asc.mutationRequests(); len(muts) != 0 {
		t.Errorf("dry-run performed mutations: %+v", muts)
	}
}

func TestPublishTestFlightPagination(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.paginateGroups = true
	asc.addGroup(&fakeASCGroup{ID: "grp-1", Name: "First Group", IsInternalGroup: true})
	asc.addGroup(&fakeASCGroup{ID: "grp-2", Name: "Second Group", IsInternalGroup: true})

	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "9", platform: "IOS"}
	plan, err := buildTestFlightPlan(applePublishOptions{groups: "Second Group"}, nil, build)
	if err != nil {
		t.Fatal(err)
	}
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		asc.addBuild(&fakeTestFlightBuild{ID: "build-9", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
		t.Fatalf("paginated publish: %v", err)
	}
	if !asc.groupBuilds["grp-2"]["build-9"] {
		t.Error("Second Group on page 2 did not receive build-9")
	}

	t.Run("rejects cross-host pagination link", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeTestFlightJSON(w, http.StatusOK, map[string]any{
				"data":  []any{},
				"links": map[string]any{"next": "https://evil.example.com/v1/apps/1/betaGroups?page=2"},
			})
		}))
		defer srv.Close()
		c := &appStoreClient{baseURL: srv.URL, httpClient: srv.Client()}
		_, err := c.listAll(t.Context(), "/v1/apps/1/betaGroups")
		if err == nil || !strings.Contains(err.Error(), "points outside") {
			t.Fatalf("listAll error = %v, want cross-host rejection", err)
		}
	})
}

// TestPublishTestFlightUploadedBuild sends a build that internal testers already have to an external group and to review, without another upload.
func TestPublishTestFlightUploadedBuild(t *testing.T) {
	asc := newFakeTestFlightServer(t, "dev.nsgo.example")
	asc.addGroup(&fakeASCGroup{ID: "grp-int", Name: "Internal", IsInternalGroup: true})
	asc.addGroup(&fakeASCGroup{ID: "grp-ext", Name: "External", IsInternalGroup: false})
	build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "20", platform: "IOS"}
	uploads := 0
	u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
		uploads++
		asc.addBuild(&fakeTestFlightBuild{ID: "build-20", Version: b.version, BuildNumber: b.build, Platform: b.platform})
		return nil
	})
	publish := func(o applePublishOptions) error {
		t.Helper()
		plan, err := buildTestFlightPlan(o, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		return u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
	}

	if err := publish(applePublishOptions{groups: "External", uploaded: true}); err == nil || !strings.Contains(err.Error(), "has no build 20") {
		t.Errorf("distribute a build that was never uploaded: %v", err)
	}
	if err := publish(applePublishOptions{groups: "Internal"}); err != nil {
		t.Fatal(err)
	}
	if err := publish(applePublishOptions{groups: "External"}); err == nil || !strings.Contains(err.Error(), "-uploaded") {
		t.Errorf("upload the build again: %v", err)
	}
	if err := publish(applePublishOptions{groups: "External", uploaded: true, dryRun: true}); err != nil {
		t.Errorf("dry run: %v", err)
	}
	if asc.groupBuilds["grp-ext"]["build-20"] {
		t.Error("the dry run gave the build to the external group")
	}
	if err := publish(applePublishOptions{groups: "External", uploaded: true}); err != nil {
		t.Fatal(err)
	}
	if !asc.groupBuilds["grp-ext"]["build-20"] {
		t.Error("the external group lacks the build")
	}
	if sub := asc.reviewSubmissions["build-20"]; sub == nil {
		t.Error("the build was not submitted for Beta App Review")
	}
	if uploads != 1 {
		t.Errorf("%d uploads, want 1", uploads)
	}
	if _, err := buildTestFlightPlan(applePublishOptions{uploaded: true}, nil, build); err == nil || !strings.Contains(err.Error(), "TestFlight settings") {
		t.Errorf("no settings to apply: %v", err)
	}
}

func TestPublishTestFlightSubmitFalseAndEligibility(t *testing.T) {
	t.Run("submit=false skips beta app review for external group", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		asc.addGroup(&fakeASCGroup{ID: "grp-ext", Name: "External", IsInternalGroup: false})
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "11", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{
			groups:          "External",
			submitForReview: new(false),
		}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
			asc.addBuild(&fakeTestFlightBuild{ID: "build-11", Version: b.version, BuildNumber: b.build, Platform: b.platform})
			return nil
		})
		if err := u.publishWithPlan(t.Context(), "Example.ipa", build, plan); err != nil {
			t.Fatal(err)
		}
		if !asc.groupBuilds["grp-ext"]["build-11"] {
			t.Error("build-11 not added to External group")
		}
		if _, submitted := asc.reviewSubmissions["build-11"]; submitted {
			t.Error("submit=false should not create betaAppReviewSubmissions")
		}
	})

	t.Run("INTERNAL_ONLY build rejected for external group", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		asc.addGroup(&fakeASCGroup{ID: "grp-ext", Name: "External", IsInternalGroup: false})
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "12", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{groups: "External"}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
			asc.addBuild(&fakeTestFlightBuild{
				ID:           "build-12",
				Version:      b.version,
				BuildNumber:  b.build,
				Platform:     b.platform,
				AudienceType: "INTERNAL_ONLY",
			})
			return nil
		})
		err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
		if err == nil || !strings.Contains(err.Error(), "INTERNAL_ONLY") {
			t.Fatalf("err = %v, want INTERNAL_ONLY error", err)
		}
	})

	t.Run("expired build rejected", func(t *testing.T) {
		asc := newFakeTestFlightServer(t, "dev.nsgo.example")
		asc.addGroup(&fakeASCGroup{ID: "grp-int", Name: "Internal", IsInternalGroup: true})
		build := appleUpload{bundle: "dev.nsgo.example", version: "1.0.0", build: "13", platform: "IOS"}
		plan, err := buildTestFlightPlan(applePublishOptions{groups: "Internal"}, nil, build)
		if err != nil {
			t.Fatal(err)
		}
		u := asc.uploader(func(_ context.Context, _ string, b appleUpload) error {
			asc.addBuild(&fakeTestFlightBuild{
				ID:          "build-13",
				Version:     b.version,
				BuildNumber: b.build,
				Platform:    b.platform,
				Expired:     true,
			})
			return nil
		})
		err = u.publishWithPlan(t.Context(), "Example.ipa", build, plan)
		if err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("err = %v, want expired error", err)
		}
	})
}

func TestTestFlightFileValidation(t *testing.T) {
	for _, tc := range []struct {
		name, yaml, want string
	}{
		{"wrong version", "version: 2\ngroups: []\n", "version must be 1"},
		{"duplicate group", "version: 1\ngroups:\n  - name: QA\n  - name: qa\n", "duplicate group"},
		{"internal public link", "version: 1\ngroups:\n  - name: QA\n    internal: true\n    public_link: true\n", "internal groups cannot enable public_link"},
		{"external access all", "version: 1\ngroups:\n  - name: Ext\n    internal: false\n    access_to_all_builds: true\n", "access_to_all_builds applies only to internal groups"},
		{"bad limit", "version: 1\ngroups:\n  - name: Ext\n    public_link: true\n    public_link_limit: 0\n", "public_link_limit must be between"},
		{"limit with link disabled", "version: 1\ngroups:\n  - name: Ext\n    public_link: false\n    public_link_limit: 10\n", "requires public_link to be true"},
		{"unknown tester group", "version: 1\ngroups:\n  - name: QA\ntesters:\n  - email: a@example.com\n    groups: [Missing]\n", `unknown group "Missing"`},
		{"bad email", "version: 1\ngroups:\n  - name: QA\n    testers: [not-an-email]\n", "not a valid email"},
		{"unknown field", "version: 1\nextra: true\n", "extra"},
		{"unknown tester field", "version: 1\ntesters:\n  - email: a@example.com\n    bogus: 1\n", "bogus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "testflight.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := loadTestFlightFile(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadTestFlightFile error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTestFlightListingsValidation(t *testing.T) {
	t.Run("what_to_test exceeds 4000 characters", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"en-US/what_to_test.md": strings.Repeat("a", 4001),
		})
		_, _, _, err := loadTestFlightListings(dir, nil, "dev.nsgo.example")
		if err == nil || !strings.Contains(err.Error(), "max 4000") {
			t.Fatalf("err = %v, want max 4000 error", err)
		}
	})

	t.Run("unsupported locale rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"xx-YY/what_to_test.md": "Notes",
		})
		_, _, _, err := loadTestFlightListings(dir, nil, "dev.nsgo.example")
		if err == nil || !strings.Contains(err.Error(), `unsupported App Store locale "xx-YY"`) {
			t.Fatalf("err = %v, want unsupported locale error", err)
		}
	})
}

func TestReadAppleIPADetectsExportCompliance(t *testing.T) {
	for _, includeKey := range []bool{false, true} {
		name := "without"
		if includeKey {
			name = "with"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			app := filepath.Join(dir, "Example.app")
			if err := os.MkdirAll(app, 0o755); err != nil {
				t.Fatal(err)
			}
			plist := map[string]any{
				"CFBundleIdentifier":         "dev.nsgo.example",
				"CFBundleShortVersionString": "1.2.3",
				"CFBundleVersion":            "42",
				"CFBundleSupportedPlatforms": []any{"iPhoneOS"},
			}
			if includeKey {
				plist["ITSAppUsesNonExemptEncryption"] = false
			}
			if err := os.WriteFile(filepath.Join(app, "Info.plist"), encodePlist(plist), 0o644); err != nil {
				t.Fatal(err)
			}
			ipa := filepath.Join(dir, "Example.ipa")
			if err := writeIPA(app, ipa); err != nil {
				t.Fatal(err)
			}
			got, err := readAppleIPA(t.Context(), ipa)
			if err != nil {
				t.Fatal(err)
			}
			if got.hasExportCompliance != includeKey {
				t.Errorf("hasExportCompliance = %t, want %t", got.hasExportCompliance, includeKey)
			}
		})
	}
}
