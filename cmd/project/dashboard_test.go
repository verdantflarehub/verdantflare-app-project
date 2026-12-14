package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/project"
)

func dashboardRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/project/create", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("s", 32))
	r.Header.Set("X-Organization-Id", "0199b501-0000-7000-8000-000000000001")
	r.Header.Set("X-User-Id", "0199b501-0000-7000-8000-000000000002")
	r.Header.Set("X-Request-Id", "0199b501-0000-7000-8000-000000000003")
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestDashboardCreatePreservesRequestAndRecoveryResponse(t *testing.T) {
	// Exactly the SDK's byte ceiling, including multibyte text and JSON overhead.
	body := `{"commit_id":"0199b501-0000-7000-8000-000000000004","name":"项目<&>","category":"image","entry_path":"review.md","entry_text":"` + strings.Repeat("界", 349460) + `"}`
	body = strings.TrimSuffix(body, `"}`) + strings.Repeat("x", (1<<20)-len(body)) + `"}`
	for _, status := range []int{http.StatusOK, http.StatusServiceUnavailable, http.StatusConflict} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			response := []byte(`{"marker":"original-result-or-error"}`)
			calls := 0
			mux := http.NewServeMux()
			registerDashboardAPI(mux, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				data, err := io.ReadAll(r.Body)
				if err != nil || string(data) != body || r.URL.Path != "/internal/v1/project/create" || r.Method != http.MethodPost {
					t.Fatal("create mapping changed original operation")
				}
				for key, values := range dashboardRequest(body).Header {
					if r.Header.Get(key) != values[0] {
						t.Fatal("mapping changed trusted context")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = w.Write(response)
			}))
			request := dashboardRequest(body)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, request)
			if calls != 1 || w.Code != status || !bytes.Equal(w.Body.Bytes(), response) || request.URL.Path != "/api/v1/project/create" {
				t.Fatal("mapping altered result, error or caller request")
			}
		})
	}
}

func TestDashboardCreateRejectsInvalidInputBeforeBusinessIO(t *testing.T) {
	service := &project.Service{}
	internal, err := service.HTTPHandler(strings.Repeat("s", 32), strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDashboardAPI(mux, internal)
	for _, tc := range []struct {
		name string
		body string
		edit func(*http.Request)
		want int
	}{
		{"byte limit", `{"commit_id":"0199b501-0000-7000-8000-000000000004","name":"Project","category":"image","entry_path":"review.md","entry_text":"` + strings.Repeat("界", 349526) + `"}`, nil, 400},
		{"unknown field", `{"project_id":"client-chosen"}`, nil, 400},
		{"duplicate field", `{"commit_id":"first","commit_id":"second"}`, nil, 400},
		{"missing ID", `{}`, nil, 400},
		{"unauthenticated", `{}`, func(r *http.Request) { r.Header.Del("Authorization") }, 403},
		{"duplicate identity", `{}`, func(r *http.Request) { r.Header.Add("X-User-Id", r.Header.Get("X-User-Id")) }, 403},
		{"wrong method", `{}`, func(r *http.Request) { r.Method = http.MethodGet }, 400},
		{"query", `{}`, func(r *http.Request) { r.URL.RawQuery = "project_id=other" }, 400},
		{"encoding", `{}`, func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") }, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := dashboardRequest(tc.body)
			if tc.edit != nil {
				tc.edit(r)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			var body struct {
				Code string `json:"code"`
			}
			if w.Code != tc.want || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Code == "" {
				t.Fatal("missing controlled API rejection", w.Code)
			}
		})
	}
	for _, path := range []string{"/api/v1/project/character_import", "/api/v1/project/character_review", "/api/v1/project/character_cards"} {
		r := dashboardRequest(`{"unknown":1}`)
		r.URL.Path = path
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("dashboard route %s did not validate input: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/api/v1/project/commit", "/api/v1/project/create_status", "/api/v1/project/member_change", "/api/v1/project/create/other"} {
		r := dashboardRequest(`{}`)
		r.URL.Path = path
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatal("unexpected Dashboard operation exposed", path)
		}
	}
}

func TestDashboardEditRejectsBroaderWritesBeforeBusinessIO(t *testing.T) {
	internal, err := (&project.Service{}).HTTPHandler(strings.Repeat("s", 32), strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDashboardAPI(mux, internal)
	for _, changes := range []string{
		`{"set_metadata":{"category":"video"}}`,
		`{"set_asset_refs":[]}`,
		`{"remove_file_ids":[]}`,
		`{"set_run_refs":[]}`,
		`{"set_metadata":{"name":"first","name":"second"}}`,
	} {
		body := `{"project_id":"0199b501-0000-7000-8000-000000000001","expected_revision_id":"0199b501-0000-7000-8000-000000000004","commit_id":"0199b501-0000-7000-8000-000000000005","changes":` + changes + `}`
		r := dashboardRequest(body)
		r.URL.Path = "/api/v1/project/edit"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("edit did not reject broader write: %d", w.Code)
		}
	}
}

func TestDashboardCharacterCardsRouteAndBodyLimit(t *testing.T) {
	body := `{"project_id":"0199b501-0000-7000-8000-000000000010","card_kind":"album","limit":24}`
	response := []byte(`{"cards":[],"total":0}`)
	calls := 0
	mux := http.NewServeMux()
	registerDashboardAPI(mux, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != body || r.URL.Path != "/internal/v1/project/character_cards" || r.Method != http.MethodPost {
			t.Fatalf("character_cards mapping altered request: path=%s method=%s err=%v", r.URL.Path, r.Method, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(response)
	}))
	req := dashboardRequest(body)
	req.URL.Path = "/api/v1/project/character_cards"
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if calls != 1 || w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), response) {
		t.Fatalf("character_cards rewrite failed: calls=%d status=%d body=%s", calls, w.Code, w.Body.String())
	}

	// Enforce 16 KiB body ceiling and strict request validation through real internal handler.
	internal, err := (&project.Service{}).HTTPHandler(strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	realMux := http.NewServeMux()
	registerDashboardAPI(realMux, internal)

	oversize := `{"project_id":"0199b501-0000-7000-8000-000000000010","card_kind":"album","cursor":"` + strings.Repeat("a", (16<<10)+64) + `"}`
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"over 16 KiB body", oversize, http.StatusBadRequest},
		{"missing card_kind", `{"project_id":"0199b501-0000-7000-8000-000000000010"}`, http.StatusBadRequest},
		{"invalid card_kind", `{"project_id":"0199b501-0000-7000-8000-000000000010","card_kind":"other"}`, http.StatusBadRequest},
		{"limit 51", `{"project_id":"0199b501-0000-7000-8000-000000000010","card_kind":"album","limit":51}`, http.StatusBadRequest},
		{"tampered cursor", `{"project_id":"0199b501-0000-7000-8000-000000000010","card_kind":"appearance","cursor":"not-valid-cursor"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := dashboardRequest(tc.body)
			r.URL.Path = "/api/v1/project/character_cards"
			rec := httptest.NewRecorder()
			realMux.ServeHTTP(rec, r)
			var env struct {
				Code string `json:"code"`
			}
			if rec.Code != tc.want || json.Unmarshal(rec.Body.Bytes(), &env) != nil || env.Code != "INVALID_ARGUMENT" {
				t.Fatalf("%s: status=%d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestDashboardDecisionBoundaryBeforeBusinessIO(t *testing.T) {
	service, err := (&project.Service{}).HTTPHandler(strings.Repeat("s", 32))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDashboardAPI(mux, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/project/dashboard_decision" {
			t.Fatal("dashboard cannot be a generic crew proxy")
		}
		service.ServeHTTP(w, r)
	}))
	id := "0199b501-0000-7000-8000-000000000004"
	base := `{"project_id":"` + id + `","task_id":"` + id + `","generation":"` + id + `","event_id":"` + id + `","expected_revision_id":"` + id + `",`
	selection := base + `"action":"select","submission":{"kind":"selection","candidate_event_id":"` + id + `"}}`
	for _, tc := range []struct {
		origin, body string
		status       int
	}{
		{"agent", selection, 403}, {"", selection, 403},
		{"human_interactive", base + `"action":"cancel"}`, 403},
		{"human_interactive", base + `"action":"revise","submission":{"kind":"revision","candidate_event_id":"` + id + `"}}`, 403},
		{"human_interactive", strings.Replace(selection, `"kind":"selection"`, `"kind":"selection","note":""`, 1), 400},
		{"human_interactive", strings.Replace(selection, `"action"`, `"subject_id":"`+id+`","action"`, 1), 400},
	} {
		r := dashboardRequest(tc.body)
		r.URL.Path = "/api/v1/project/crew_task"
		if tc.origin != "" {
			r.Header.Set("X-Review-Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("dashboard decision status %d, expected %d", w.Code, tc.status)
		}
	}
}
