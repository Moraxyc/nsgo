package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeStatusASCState struct {
	mu               sync.Mutex
	appID            string
	bundleID         string
	appName          string
	buildProcessing  string
	buildVersion     string
	buildNumber      string
	buildPlatform    string
	buildExpired     bool
	tfInternal       string
	tfExternal       string
	betaReviewState  string
	versionState     string
	versionString    string
	versionPlatform  string
	reviewState      string
	reviewSubmitted  string
	phasedConfigured bool
	phasedState      string
	phasedDay        int
	phasedPausedDays int
	onPoll           func(poll int)
	pollCount        int
	methods          []string
	paths            []string
}

func newFakeStatusASCServer(t *testing.T, state *fakeStatusASCState) *appStoreClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		state.methods = append(state.methods, r.Method)
		state.paths = append(state.paths, r.URL.Path)
		if r.Method != http.MethodGet {
			t.Errorf("App Store Connect status sent mutating %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Bearer ") {
			t.Errorf("missing bearer token on %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		appID := state.appID
		if appID == "" {
			appID = "app-123"
		}
		bundleID := state.bundleID
		if bundleID == "" {
			bundleID = "dev.example.status"
		}
		appName := state.appName
		if appName == "" {
			appName = "Status App"
		}

		switch r.URL.Path {
		case "/v1/apps":
			state.pollCount++
			if state.onPoll != nil {
				state.onPoll(state.pollCount)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"type": "apps",
					"id":   appID,
					"attributes": map[string]any{
						"bundleId": bundleID,
						"name":     appName,
					},
				}},
			})
		case "/v1/apps/" + appID:
			state.pollCount++
			if state.onPoll != nil {
				state.onPoll(state.pollCount)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"type": "apps",
					"id":   appID,
					"attributes": map[string]any{
						"bundleId": bundleID,
						"name":     appName,
					},
				},
			})
		case "/v1/builds":
			buildPlatform := state.buildPlatform
			if buildPlatform == "" {
				buildPlatform = "IOS"
			}
			buildVersion := state.buildVersion
			if buildVersion == "" {
				buildVersion = "1.2.0"
			}
			buildNumber := state.buildNumber
			if buildNumber == "" {
				buildNumber = "42"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"type": "builds",
					"id":   "build-42",
					"attributes": map[string]any{
						"version":         buildNumber,
						"processingState": state.buildProcessing,
						"expired":         state.buildExpired,
						"uploadedDate":    "2026-12-08T10:00:00Z",
					},
					"relationships": map[string]any{
						"preReleaseVersion": map[string]any{
							"data": map[string]any{"type": "preReleaseVersions", "id": "pre-1"},
						},
						"buildBetaDetail": map[string]any{
							"data": map[string]any{"type": "buildBetaDetails", "id": "detail-42"},
						},
					},
				}},
				"included": []map[string]any{
					{
						"type": "preReleaseVersions",
						"id":   "pre-1",
						"attributes": map[string]any{
							"version":  buildVersion,
							"platform": buildPlatform,
						},
					},
					{
						"type": "buildBetaDetails",
						"id":   "detail-42",
						"attributes": map[string]any{
							"internalBuildState": state.tfInternal,
							"externalBuildState": state.tfExternal,
						},
					},
				},
			})
		case "/v1/betaAppReviewSubmissions":
			data := []map[string]any{}
			if state.betaReviewState != "" {
				data = append(data, map[string]any{
					"type": "betaAppReviewSubmissions",
					"id":   "beta-sub-1",
					"attributes": map[string]any{
						"betaReviewState": state.betaReviewState,
						"submittedDate":   "2026-12-08T10:15:00Z",
					},
					"relationships": map[string]any{
						"build": map[string]any{
							"data": map[string]any{"type": "builds", "id": "build-42"},
						},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "/v1/apps/" + appID + "/appStoreVersions":
			versionPlatform := state.versionPlatform
			if versionPlatform == "" {
				versionPlatform = "IOS"
			}
			versionString := state.versionString
			if versionString == "" {
				versionString = "1.2.0"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"type": "appStoreVersions",
						"id":   "ver-110",
						"attributes": map[string]any{
							"versionString": "1.1.0",
							"appStoreState": "READY_FOR_SALE",
							"platform":      versionPlatform,
							"createdDate":   "2026-11-01T09:00:00Z",
						},
					},
					{
						"type": "appStoreVersions",
						"id":   "ver-120",
						"attributes": map[string]any{
							"versionString": versionString,
							"appStoreState": state.versionState,
							"platform":      versionPlatform,
							"createdDate":   "2026-12-08T10:30:00Z",
						},
					},
				},
			})
		case "/v1/appStoreVersions/ver-120/appStoreVersionPhasedRelease":
			if !state.phasedConfigured {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errors": []map[string]any{{"status": "404", "code": "NOT_FOUND", "title": "Not Found"}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"type": "appStoreVersionPhasedReleases",
					"id":   "phased-1",
					"attributes": map[string]any{
						"phasedReleaseState": state.phasedState,
						"startDate":          "2026-12-05T08:00:00Z",
						"currentDayNumber":   state.phasedDay,
						"totalPauseDuration": state.phasedPausedDays,
					},
				},
			})
		case "/v1/apps/" + appID + "/reviewSubmissions":
			data := []map[string]any{}
			if state.reviewState != "" {
				submitted := state.reviewSubmitted
				if submitted == "" {
					submitted = "2026-12-08T11:00:00Z"
				}
				data = append(data, map[string]any{
					"type": "reviewSubmissions",
					"id":   "sub-1",
					"attributes": map[string]any{
						"state":         state.reviewState,
						"submittedDate": submitted,
						"platform":      "IOS",
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		default:
			t.Errorf("unexpected App Store Connect request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return &appStoreClient{
		baseURL:    server.URL,
		httpClient: server.Client(),
		tokenFunc:  func(ctx context.Context) (string, error) { return "test-asc-jwt", nil },
	}
}

// A newer upload must not hide whether testers can install the build before it.
func TestPublishStatusTestFlightStateOfEachBuild(t *testing.T) {
	build := func(id, number string) map[string]any {
		return map[string]any{
			"type": "builds", "id": id,
			"attributes":    map[string]any{"version": number, "processingState": "VALID"},
			"relationships": map[string]any{"buildBetaDetail": map[string]any{"data": map[string]any{"type": "buildBetaDetails", "id": "detail-" + id}}},
		}
	}
	detail := func(id, internal, external string) map[string]any {
		return map[string]any{
			"type": "buildBetaDetails", "id": "detail-" + id,
			"attributes": map[string]any{"internalBuildState": internal, "externalBuildState": external},
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/builds" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{build("c", "42"), build("b", "41"), build("a", "40")},
			"included": []any{
				detail("c", "MISSING_EXPORT_COMPLIANCE", "MISSING_EXPORT_COMPLIANCE"),
				detail("b", "IN_BETA_TESTING", "READY_FOR_BETA_SUBMISSION"),
			},
		})
	}))
	t.Cleanup(server.Close)
	client := &appStoreClient{
		baseURL:    server.URL,
		httpClient: server.Client(),
		tokenFunc:  func(context.Context) (string, error) { return "test-asc-jwt", nil },
	}
	builds, _, err := fetchAppStoreBuildsAndTestFlight(t.Context(), client, "app-123", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(builds)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"c","buildNumber":"42","processingState":"VALID","internalBuildState":"MISSING_EXPORT_COMPLIANCE","externalBuildState":"MISSING_EXPORT_COMPLIANCE"},` +
		`{"id":"b","buildNumber":"41","processingState":"VALID","internalBuildState":"IN_BETA_TESTING","externalBuildState":"READY_FOR_BETA_SUBMISSION"},` +
		`{"id":"a","buildNumber":"40","processingState":"VALID"}]`
	if string(got) != want {
		t.Errorf("the builds are\n%s\nwant\n%s", got, want)
	}
}

type fakeStatusPlayState struct {
	mu           sync.Mutex
	pkg          string
	tracks       []playTrack
	onOpenEdit   func(editNum int)
	editsOpened  int
	editsDeleted int
	commits      int
	writes       int
}

func newFakeStatusPlayServer(t *testing.T, state *fakeStatusPlayState) *googlePlayClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		defer state.mu.Unlock()
		pkg := state.pkg
		if pkg == "" {
			pkg = "dev.example.status"
		}
		editsBase := "/androidpublisher/v3/applications/" + pkg + "/edits"
		editPath := editsBase + "/edit-status"
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodPost && r.URL.Path == editsBase:
			state.editsOpened++
			if state.onOpenEdit != nil {
				state.onOpenEdit(state.editsOpened)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "edit-status"})
		case r.Method == http.MethodDelete && r.URL.Path == editPath:
			state.editsDeleted++
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == editPath+"/tracks":
			_ = json.NewEncoder(w).Encode(map[string]any{"tracks": state.tracks})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, editPath+"/tracks/"):
			name := strings.TrimPrefix(r.URL.Path, editPath+"/tracks/")
			for _, tr := range state.tracks {
				if tr.ID == name {
					_ = json.NewEncoder(w).Encode(tr)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "track not found"}})
		case strings.HasSuffix(r.URL.Path, ":commit"):
			state.commits++
			t.Errorf("Google Play status must be read-only, got %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			state.writes++
			t.Errorf("unexpected Google Play request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return &googlePlayClient{
		baseURL:    server.URL,
		httpClient: server.Client(),
		tokenFunc:  func(ctx context.Context) (string, error) { return "test-play-token", nil },
	}
}

func statusProjectDir(t *testing.T, id string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"nsgo.yaml": "name: StatusApp\nid: " + id + "\nversion: 1.2.0\n",
	})
	return dir
}

func TestPublishStatusCombinedStoresReadOnly(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")
	ascState := &fakeStatusASCState{
		appID:            "987654321",
		bundleID:         "dev.example.status",
		appName:          "StatusApp",
		buildProcessing:  "VALID",
		buildVersion:     "1.2.0",
		buildNumber:      "42",
		tfInternal:       "READY_FOR_BETA_TESTING",
		tfExternal:       "IN_BETA_TESTING",
		betaReviewState:  "APPROVED",
		versionString:    "1.2.0",
		versionState:     "IN_REVIEW",
		reviewState:      "IN_REVIEW",
		reviewSubmitted:  "2026-12-08T11:00:00Z",
		phasedConfigured: true,
		phasedState:      "PAUSED",
		phasedDay:        3,
		phasedPausedDays: 1,
	}
	playState := &fakeStatusPlayState{
		pkg: "dev.example.status",
		tracks: []playTrack{
			{
				ID: "internal",
				Releases: []playRelease{{
					VersionCodes: []string{"121"},
					Status:       "completed",
					ReleaseNotes: []playReleaseNote{{Language: "en-US", Text: "Internal build"}},
				}},
			},
			{
				ID: "production",
				Releases: []playRelease{
					{
						VersionCodes:        []string{"120"},
						Status:              "inProgress",
						Name:                "1.2.0",
						UserFraction:        new(0.2),
						InAppUpdatePriority: new(3),
						ReleaseNotes: []playReleaseNote{
							{Language: "zh-CN", Text: "修复问题"},
							{Language: "en-US", Text: "Bug fixes"},
						},
					},
					{
						VersionCodes: []string{"118"},
						Status:       "completed",
						ReleaseNotes: []playReleaseNote{{Language: "en-US", Text: "Previous"}},
					},
				},
			},
		},
	}

	ascClient := newFakeStatusASCServer(t, ascState)
	playClient := newFakeStatusPlayServer(t, playState)

	// 1. Human text output showing App Store version in review and Play production at 20%.
	var textOut bytes.Buffer
	err := runPublishStatus(t.Context(), publishStatusOptions{
		store:            "all",
		appStoreClient:   ascClient,
		googlePlayClient: playClient,
	}, dir, &textOut)
	if err != nil {
		t.Fatal(err)
	}
	gotText := textOut.String()
	for _, want := range []string{
		"App Store Connect  dev.example.status (app 987654321)",
		"1.2.0 (42)  VALID",
		"internal READY_FOR_BETA_TESTING",
		"external IN_BETA_TESTING",
		"beta review APPROVED",
		"Version     1.2.0  IN_REVIEW",
		"Review      sub-1  IN_REVIEW",
		"Phased      PAUSED  day 3  paused 1d",
		"Google Play  dev.example.status",
		"production  inProgress 20%  codes 120  notes en-US, zh-CN  \"1.2.0\"",
		"completed  codes 118  notes en-US",
		"internal    completed  codes 121  notes en-US",
	} {
		if !strings.Contains(gotText, want) {
			t.Errorf("text output missing %q:\n%s", want, gotText)
		}
	}

	// Verify read-only guarantees on both fake servers.
	if playState.editsOpened != 1 || playState.editsDeleted != 1 || playState.commits != 0 || playState.writes != 0 {
		t.Fatalf("Play read-only contract broken: opened=%d deleted=%d commits=%d writes=%d",
			playState.editsOpened, playState.editsDeleted, playState.commits, playState.writes)
	}
	for _, m := range ascState.methods {
		if m != http.MethodGet {
			t.Fatalf("App Store Connect received non-GET method %s", m)
		}
	}

	// 2. JSON output with stable schema version 1.
	var jsonOut bytes.Buffer
	err = runPublishStatus(t.Context(), publishStatusOptions{
		store:            "all",
		jsonOut:          true,
		appStoreClient:   ascClient,
		googlePlayClient: playClient,
	}, dir, &jsonOut)
	if err != nil {
		t.Fatal(err)
	}
	var report publishStatusReport
	if err := json.Unmarshal(jsonOut.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, jsonOut.String())
	}
	if report.Version != 1 {
		t.Errorf("JSON version = %d, want 1", report.Version)
	}
	if report.AppStore == nil || report.AppStore.Version == nil || report.AppStore.Version.State != "IN_REVIEW" {
		t.Fatalf("unexpected AppStore version in JSON: %+v", report.AppStore)
	}
	if report.AppStore.PhasedRelease == nil || !report.AppStore.PhasedRelease.Configured || report.AppStore.PhasedRelease.State != "PAUSED" {
		t.Fatalf("unexpected PhasedRelease in JSON: %+v", report.AppStore.PhasedRelease)
	}
	if report.Play == nil || len(report.Play.Tracks) != 2 || report.Play.Tracks[0].Track != "production" {
		t.Fatalf("unexpected Play tracks in JSON: %+v", report.Play)
	}
	prod := report.Play.Tracks[0].Releases[0]
	if prod.Status != "inProgress" || prod.UserFraction == nil || *prod.UserFraction != 0.2 {
		t.Fatalf("unexpected production release: %+v", prod)
	}
	if strings.Join(prod.ReleaseNotesLocales, ",") != "en-US,zh-CN" {
		t.Errorf("releaseNotesLocales = %v, want [en-US zh-CN]", prod.ReleaseNotesLocales)
	}
	if playState.editsOpened != 2 || playState.editsDeleted != 2 {
		t.Errorf("Play edits not cleaned up on second run: opened=%d deleted=%d", playState.editsOpened, playState.editsDeleted)
	}
}

func TestPublishStatusWatchUntilApproved(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")
	states := []string{"WAITING_FOR_REVIEW", "IN_REVIEW", "PENDING_DEVELOPER_RELEASE"}
	ascState := &fakeStatusASCState{
		buildProcessing: "VALID",
		versionState:    states[0],
		reviewState:     "WAITING_FOR_REVIEW",
	}
	ascState.onPoll = func(poll int) {
		idx := min(poll-1, len(states)-1)
		ascState.versionState = states[idx]
		if idx == 2 {
			ascState.reviewState = "COMPLETE"
		} else {
			ascState.reviewState = states[idx]
		}
	}

	ascClient := newFakeStatusASCServer(t, ascState)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	var logs []string

	err := runPublishStatus(t.Context(), publishStatusOptions{
		store:          "appstore",
		watch:          true,
		until:          "approved",
		interval:       5 * time.Second,
		timeout:        time.Minute,
		jsonOut:        true,
		appStoreClient: ascClient,
		now:            func() time.Time { return now },
		after: func(d time.Duration) <-chan time.Time {
			now = now.Add(d)
			ch := make(chan time.Time, 1)
			ch <- now
			return ch
		},
		log: func(format string, args ...any) {
			logs = append(logs, format)
		},
	}, dir, &out)
	if err != nil {
		t.Fatalf("expected approved wait to succeed, got: %v", err)
	}
	var report publishStatusReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("stdout must be one valid JSON object in -until -json mode: %v\n%s", err, out.String())
	}
	if report.Wait == nil || !report.Wait.Reached || report.Wait.Outcome != "approved" || report.Wait.State != "PENDING_DEVELOPER_RELEASE" || report.Wait.Polls != 3 {
		t.Fatalf("unexpected wait result: %+v", report.Wait)
	}
	if len(logs) != 2 {
		t.Errorf("expected 2 waiting log events, got %d", len(logs))
	}
}

func TestPublishStatusWatchUntilTerminalBadStates(t *testing.T) {
	cases := []struct {
		name            string
		until           string
		buildProcessing string
		tfInternal      string
		versionState    string
		reviewState     string
		wantOutcome     string
		wantErr         string
	}{
		{
			name:            "rejected version",
			until:           "approved",
			buildProcessing: "VALID",
			versionState:    "REJECTED",
			wantOutcome:     "rejected",
			wantErr:         "REJECTED",
		},
		{
			name:            "metadata rejected",
			until:           "approved",
			buildProcessing: "VALID",
			versionState:    "METADATA_REJECTED",
			wantOutcome:     "rejected",
			wantErr:         "METADATA_REJECTED",
		},
		{
			name:            "invalid binary",
			until:           "approved",
			buildProcessing: "VALID",
			versionState:    "INVALID_BINARY",
			wantOutcome:     "rejected",
			wantErr:         "INVALID_BINARY",
		},
		{
			name:            "developer rejected",
			until:           "ready-for-sale",
			buildProcessing: "VALID",
			versionState:    "DEVELOPER_REJECTED",
			wantOutcome:     "developer-rejected",
			wantErr:         "DEVELOPER_REJECTED",
		},
		{
			name:            "review unresolved issues",
			until:           "approved",
			buildProcessing: "VALID",
			versionState:    "IN_REVIEW",
			reviewState:     "UNRESOLVED_ISSUES",
			wantOutcome:     "unresolved-issues",
			wantErr:         "UNRESOLVED_ISSUES",
		},
		{
			name:            "build failed",
			until:           "processed",
			buildProcessing: "FAILED",
			wantOutcome:     "failed",
			wantErr:         "FAILED",
		},
		{
			name:            "build invalid",
			until:           "processed",
			buildProcessing: "INVALID",
			wantOutcome:     "failed",
			wantErr:         "INVALID",
		},
		{
			name:            "testflight missing export compliance",
			until:           "testflight-ready",
			buildProcessing: "VALID",
			tfInternal:      "MISSING_EXPORT_COMPLIANCE",
			wantOutcome:     "blocked",
			wantErr:         "MISSING_EXPORT_COMPLIANCE",
		},
	}

	dir := statusProjectDir(t, "dev.example.status")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ascState := &fakeStatusASCState{
				buildProcessing: tc.buildProcessing,
				tfInternal:      tc.tfInternal,
				versionState:    tc.versionState,
				reviewState:     tc.reviewState,
			}
			var out bytes.Buffer
			err := runPublishStatus(t.Context(), publishStatusOptions{
				store:          "appstore",
				watch:          true,
				until:          tc.until,
				interval:       time.Second,
				jsonOut:        true,
				appStoreClient: newFakeStatusASCServer(t, ascState),
				log:            func(string, ...any) {},
			}, dir, &out)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got error %v, want substring %q", err, tc.wantErr)
			}
			var report publishStatusReport
			if decErr := json.Unmarshal(out.Bytes(), &report); decErr != nil {
				t.Fatalf("expected valid JSON on terminal failure: %v\n%s", decErr, out.String())
			}
			if report.Wait == nil || !report.Wait.Reached || report.Wait.Outcome != tc.wantOutcome {
				t.Fatalf("unexpected wait metadata: %+v", report.Wait)
			}
		})
	}
}

func TestPublishStatusWatchUntilProcessedAndTestFlightReady(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")

	t.Run("processed", func(t *testing.T) {
		ascState := &fakeStatusASCState{buildProcessing: "PROCESSING"}
		ascState.onPoll = func(poll int) {
			if poll >= 2 {
				ascState.buildProcessing = "VALID"
			}
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:          "appstore",
			watch:          true,
			until:          "processed",
			interval:       time.Second,
			appStoreClient: newFakeStatusASCServer(t, ascState),
			after: func(time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- time.Now()
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out.String(), "Wait  until processed  processed (VALID)  polls 2") {
			t.Errorf("missing wait summary in text output:\n%s", out.String())
		}
	})

	t.Run("testflight-ready", func(t *testing.T) {
		ascState := &fakeStatusASCState{buildProcessing: "VALID", tfInternal: "PROCESSING"}
		ascState.onPoll = func(poll int) {
			if poll >= 2 {
				ascState.tfInternal = "READY_FOR_BETA_TESTING"
			}
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:          "appstore",
			until:          "testflight-ready", // -until implies -watch
			interval:       time.Second,
			jsonOut:        true,
			appStoreClient: newFakeStatusASCServer(t, ascState),
			after: func(time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- time.Now()
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var report publishStatusReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Wait == nil || report.Wait.Outcome != "testflight-ready" || report.Wait.Polls != 2 {
			t.Fatalf("unexpected wait: %+v", report.Wait)
		}
	})

	t.Run("ready-for-sale", func(t *testing.T) {
		ascState := &fakeStatusASCState{buildProcessing: "VALID", versionState: "PROCESSING_FOR_DISTRIBUTION"}
		ascState.onPoll = func(poll int) {
			if poll >= 2 {
				ascState.versionState = "READY_FOR_DISTRIBUTION"
			}
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:          "appstore",
			watch:          true,
			until:          "ready-for-sale",
			interval:       time.Second,
			jsonOut:        true,
			appStoreClient: newFakeStatusASCServer(t, ascState),
			after: func(time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- time.Now()
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var report publishStatusReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Wait == nil || report.Wait.Outcome != "ready-for-sale" || report.Wait.State != "READY_FOR_DISTRIBUTION" || report.Wait.Polls != 2 {
			t.Fatalf("unexpected wait: %+v", report.Wait)
		}
	})
}

func TestPublishStatusWatchUntilTimeout(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")
	ascState := &fakeStatusASCState{
		buildProcessing: "VALID",
		versionState:    "IN_REVIEW",
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	var out bytes.Buffer

	err := runPublishStatus(t.Context(), publishStatusOptions{
		store:          "appstore",
		watch:          true,
		until:          "approved",
		interval:       10 * time.Second,
		timeout:        25 * time.Second,
		jsonOut:        true,
		appStoreClient: newFakeStatusASCServer(t, ascState),
		now:            func() time.Time { return now },
		after: func(d time.Duration) <-chan time.Time {
			now = now.Add(d)
			ch := make(chan time.Time, 1)
			ch <- now
			return ch
		},
		log: func(string, ...any) {},
	}, dir, &out)
	if err == nil || !strings.Contains(err.Error(), "timed out waiting for approved") {
		t.Fatalf("got %v, want timeout error", err)
	}
	var report publishStatusReport
	if decErr := json.Unmarshal(out.Bytes(), &report); decErr != nil {
		t.Fatalf("expected valid JSON on timeout: %v\n%s", decErr, out.String())
	}
	if report.Wait == nil || report.Wait.Reached || report.Wait.Outcome != "timeout" || report.Wait.State != "IN_REVIEW" || report.Wait.Polls != 3 {
		t.Fatalf("unexpected timeout wait metadata: %+v", report.Wait)
	}
}

func TestPublishStatusPlayWatchUntilCompletedAndHalted(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")

	t.Run("staged rollout completes", func(t *testing.T) {
		playState := &fakeStatusPlayState{pkg: "dev.example.status"}
		playState.onOpenEdit = func(n int) {
			if n == 1 {
				// Staged rollout: BOTH an older completed release and an active inProgress release exist on production.
				playState.tracks = []playTrack{{
					ID: "production",
					Releases: []playRelease{
						{VersionCodes: []string{"120"}, Status: "inProgress", UserFraction: new(0.2)},
						{VersionCodes: []string{"118"}, Status: "completed"},
					},
				}}
			} else {
				playState.tracks = []playTrack{{
					ID: "production",
					Releases: []playRelease{
						{VersionCodes: []string{"120"}, Status: "completed"},
					},
				}}
			}
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:            "play",
			watch:            true,
			until:            "completed",
			interval:         time.Second,
			jsonOut:          true,
			googlePlayClient: newFakeStatusPlayServer(t, playState),
			after: func(time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- time.Now()
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var report publishStatusReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Wait == nil || !report.Wait.Reached || report.Wait.Outcome != "completed" || report.Wait.Polls != 2 {
			t.Fatalf("unexpected wait: %+v", report.Wait)
		}
		if playState.editsOpened != 2 || playState.editsDeleted != 2 {
			t.Errorf("editsOpened=%d editsDeleted=%d", playState.editsOpened, playState.editsDeleted)
		}
	})

	t.Run("halted rollout exits non-zero", func(t *testing.T) {
		playState := &fakeStatusPlayState{
			pkg: "dev.example.status",
			tracks: []playTrack{{
				ID: "production",
				Releases: []playRelease{
					{VersionCodes: []string{"120"}, Status: "halted", UserFraction: new(0.2)},
					{VersionCodes: []string{"118"}, Status: "completed"},
				},
			}},
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:            "play",
			watch:            true,
			until:            "completed",
			interval:         time.Second,
			googlePlayClient: newFakeStatusPlayServer(t, playState),
			log:              func(string, ...any) {},
		}, dir, &out)
		if err == nil || !strings.Contains(err.Error(), "halted") {
			t.Fatalf("got %v, want halted error", err)
		}
	})
}

func TestPublishStatusWatchUntilChangeAndStreamNDJSON(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")

	t.Run("until change detects fraction increase", func(t *testing.T) {
		playState := &fakeStatusPlayState{pkg: "dev.example.status"}
		playState.onOpenEdit = func(n int) {
			frac := 0.2
			if n >= 3 {
				frac = 0.5
			}
			playState.tracks = []playTrack{{
				ID: "production",
				Releases: []playRelease{
					{VersionCodes: []string{"120"}, Status: "inProgress", UserFraction: new(frac)},
				},
			}}
		}
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:            "play",
			watch:            true,
			until:            "change",
			interval:         time.Second,
			jsonOut:          true,
			googlePlayClient: newFakeStatusPlayServer(t, playState),
			after: func(time.Duration) <-chan time.Time {
				ch := make(chan time.Time, 1)
				ch <- time.Now()
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var report publishStatusReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Wait == nil || report.Wait.Outcome != "changed" || report.Wait.Polls != 3 {
			t.Fatalf("unexpected wait: %+v", report.Wait)
		}
	})

	t.Run("watch without until emits compact NDJSON only on change", func(t *testing.T) {
		playState := &fakeStatusPlayState{pkg: "dev.example.status"}
		playState.onOpenEdit = func(n int) {
			frac := 0.2
			if n >= 3 {
				frac = 0.5
			}
			playState.tracks = []playTrack{{
				ID: "production",
				Releases: []playRelease{
					{VersionCodes: []string{"120"}, Status: "inProgress", UserFraction: new(frac)},
				},
			}}
		}
		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		var out bytes.Buffer
		err := runPublishStatus(t.Context(), publishStatusOptions{
			store:            "play",
			watch:            true,
			interval:         10 * time.Second,
			timeout:          25 * time.Second,
			jsonOut:          true,
			googlePlayClient: newFakeStatusPlayServer(t, playState),
			now:              func() time.Time { return now },
			after: func(d time.Duration) <-chan time.Time {
				now = now.Add(d)
				ch := make(chan time.Time, 1)
				ch <- now
				return ch
			},
			log: func(string, ...any) {},
		}, dir, &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 2 {
			t.Fatalf("expected 2 NDJSON lines (initial + changed), got %d:\n%s", len(lines), out.String())
		}
		for i, line := range lines {
			var snap publishStatusReport
			if err := json.Unmarshal([]byte(line), &snap); err != nil {
				t.Fatalf("line %d invalid JSON: %v", i, err)
			}
		}
	})
}

func TestPublishStatusListingOverridesAndNotConfiguredPhasedRelease(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.default")
	if err := os.MkdirAll(filepath.Join(dir, "store"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{
		"store/listing.yaml": "version: 1\napp_store:\n  app_id: \"555000\"\n  bundle_id: dev.example.ios\ngoogle_play:\n  package_name: dev.example.android\n",
	})

	ascState := &fakeStatusASCState{
		appID:            "555000",
		bundleID:         "dev.example.ios",
		buildProcessing:  "VALID",
		versionState:     "PREPARE_FOR_SUBMISSION",
		phasedConfigured: false, // 404 from phased release endpoint
	}
	playState := &fakeStatusPlayState{
		pkg: "dev.example.android",
		tracks: []playTrack{{
			ID:       "qa",
			Releases: []playRelease{{VersionCodes: []string{"5"}, Status: "completed"}},
		}},
	}
	var out bytes.Buffer
	err := runPublishStatus(t.Context(), publishStatusOptions{
		store:            "all",
		track:            "internal", // triggers internal -> qa fallback
		jsonOut:          true,
		appStoreClient:   newFakeStatusASCServer(t, ascState),
		googlePlayClient: newFakeStatusPlayServer(t, playState),
	}, dir, &out)
	if err != nil {
		t.Fatal(err)
	}
	var report publishStatusReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.AppStore.App.ID != "555000" || report.AppStore.PhasedRelease.Configured {
		t.Fatalf("unexpected AppStore report: %+v", report.AppStore)
	}
	if !strings.Contains(strings.Join(ascState.paths, ","), "/v1/apps/555000") {
		t.Errorf("expected direct /v1/apps/555000 lookup, got paths %v", ascState.paths)
	}
	if report.Play.PackageName != "dev.example.android" || len(report.Play.Tracks) != 1 || report.Play.Tracks[0].Track != "qa" {
		t.Fatalf("unexpected Play report: %+v", report.Play)
	}
}

func TestPublishStatusValidationBeforeNetwork(t *testing.T) {
	dir := statusProjectDir(t, "dev.example.status")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	ascClient := &appStoreClient{baseURL: server.URL, httpClient: server.Client()}
	playClient := &googlePlayClient{baseURL: server.URL, httpClient: server.Client()}

	for _, tc := range []struct {
		name string
		opts publishStatusOptions
		want string
	}{
		{"unknown store", publishStatusOptions{store: "steam"}, "unknown -store"},
		{"invalid platform", publishStatusOptions{store: "appstore", platform: "android"}, "unsupported -platform"},
		{"unknown until", publishStatusOptions{store: "all", until: "shipped"}, "unknown -until"},
		{"approved on play only", publishStatusOptions{store: "play", until: "approved"}, "requires the appstore store"},
		{"processed on play only", publishStatusOptions{store: "play", until: "processed"}, "requires the appstore store"},
		{"completed on appstore only", publishStatusOptions{store: "appstore", until: "completed"}, "requires the play store"},
		{"negative interval", publishStatusOptions{store: "all", interval: -time.Second}, "-interval must be positive"},
		{"negative timeout", publishStatusOptions{store: "all", timeout: -time.Second}, "-timeout must not be negative"},
		{"invalid track", publishStatusOptions{store: "play", track: "bad/track"}, "invalid -track"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.appStoreClient = ascClient
			tc.opts.googlePlayClient = playClient
			var out bytes.Buffer
			err := runPublishStatus(t.Context(), tc.opts, dir, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want substring %q", err, tc.want)
			}
		})
	}
	if requests.Load() != 0 {
		t.Fatalf("validation sent %d HTTP request(s), want 0", requests.Load())
	}

	// Misplaced flag after directory is rejected before loading or network calls.
	if err := publishStatus(t.Context(), []string{dir, "-json"}); err == nil || !strings.Contains(err.Error(), "flags go before the directory") {
		t.Fatalf("misplaced flag error = %v, want flags-before-directory diagnostic", err)
	}
	// Non-positive -interval from CLI is rejected before loading or network calls.
	if err := publishStatus(t.Context(), []string{"-interval", "0", dir}); err == nil || !strings.Contains(err.Error(), "-interval must be positive") {
		t.Fatalf("zero interval error = %v, want -interval must be positive", err)
	}
}
