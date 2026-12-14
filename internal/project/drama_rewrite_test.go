package project

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type rewriteTransport func(*http.Request) (*http.Response, error)

func (f rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRewriteScopeAndTransport(t *testing.T) {
	cfg := map[string]string{"PROJECT_REWRITE_ORIGIN": "https://rewrite.invalid", "PROJECT_REWRITE_MODEL": "model", "PROJECT_REWRITE_TOKEN": strings.Repeat("t", 32), "PROJECT_REWRITE_ORGANIZATION_ID": newID()}
	get := func(k string) string { return cfg[k] }
	s := &Service{}
	if err := s.ConfigureRewriter(get); err != nil || s.rewriter != nil {
		t.Fatal("credentials must not enable rewrites implicitly")
	}
	cfg["PROJECT_REWRITE_ENABLED"] = "true"
	if s.ConfigureRewriter(get, cfg["PROJECT_REWRITE_TOKEN"]) == nil {
		t.Fatal("credential reuse")
	}
	if err := s.ConfigureRewriter(get); err != nil {
		t.Fatal(err)
	}
	who := Principal{SubjectID: newID(), OrganizationID: cfg["PROJECT_REWRITE_ORGANIZATION_ID"], RequestID: newID()}
	r := rewriteRequest{ProjectID: newID(), Revision: newID(), Operation: newID(), Instruction: "让这段台词更简洁"}
	r.Target.Kind = "shot"
	r.Target.Key = "s"
	if r.validate() == nil {
		t.Fatal("missing path")
	}
	r.Target.Scene = "room"
	r.Target.Episode = "one"
	if err := r.validate(); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	body := `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"出发。"}}]}`
	s.rewriter.client.Transport = rewriteTransport(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		for _, private := range []string{who.OrganizationID, who.SubjectID, r.ProjectID, r.Revision, r.Operation, "tools", "room", "Bearer"} {
			if strings.Contains(string(raw), private) {
				t.Fatal("unnecessary context in outgoing message")
			}
		}
		if !strings.Contains(string(raw), "走吧") || !strings.Contains(string(raw), r.Instruction) || req.URL.Path != "/v1/chat/completions" {
			t.Fatal("missing prompt")
		}
		keys = append(keys, req.Header.Get("Idempotency-Key"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for i := 0; i < 3; i++ {
		if i == 2 {
			r.Operation = newID()
		}
		text, err := s.rewriter.propose(context.Background(), who, r, "走吧")
		if err != nil || text != "出发。" {
			t.Fatal("rewrite failed")
		}
	}
	if len(keys[0]) != 64 || keys[0] != keys[1] || keys[2] == keys[1] {
		t.Fatal("retry fingerprint")
	}
	for _, bad := range []string{`{}`, strings.Replace(body, "stop", "length", 1), strings.Replace(body, `"role"`, `"tool_calls":[{}],"role"`, 1), strings.Replace(body, "出发。", "", 1)} {
		body = bad
		if _, err := s.rewriter.propose(context.Background(), who, r, "走吧"); err == nil {
			t.Fatal("invalid output")
		}
	}
	who.OrganizationID = newID()
	if _, err := s.rewriter.propose(context.Background(), who, r, "走吧"); err != ErrForbidden {
		t.Fatal("organization mismatch")
	}
	cfg["PROJECT_REWRITE_ORIGIN"] = "http://rewrite.invalid"
	if s.ConfigureRewriter(get) == nil {
		t.Fatal("non TLS origin")
	}
}

func TestOfflineRewriteCapabilityIsMetadataOnly(t *testing.T) {
	token := strings.Repeat("t", 32)
	svc := &Service{}
	h, err := svc.HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	projectID, revision := newID(), newID()
	data := `{"project_id":"` + projectID + `","revision_id":"` + revision + `"}`
	for _, tc := range []struct {
		body   string
		status int
		auth   bool
	}{
		{data, 503, true},
		{data, 403, false},
		{strings.TrimSuffix(data, "}") + `,"instruction":"example"}`, 400, true},
		{strings.TrimSuffix(data, "}") + `,"target":{"kind":"material","key":"example"}}`, 400, true},
		{`{"project_id":"` + projectID + `"}`, 400, true},
	} {
		r := httptest.NewRequest(http.MethodPost, "/internal/v1/project/drama_rewrite_available", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Organization-Id", newID())
		r.Header.Set("X-User-Id", newID())
		r.Header.Set("X-Request-Id", newID())
		if tc.auth {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "example") {
			t.Fatalf("unexpected capability response, status %d, want %d", w.Code, tc.status)
		}

	}
}

type editingScopeRow struct {
	head string
	err  error
}

func (row editingScopeRow) Scan(args ...any) error                                        { *args[0].(*string) = row.head; return row.err }
func (row editingScopeRow) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row { return row }
func TestRewriteScopeCheckedEvenWhenOffline(t *testing.T) {
	s := &Service{}
	p := Principal{SubjectID: newID(), OrganizationID: newID(), RequestID: newID()}
	projectID, rev := newID(), newID()
	for _, tc := range []struct {
		row  editingScopeRow
		want error
	}{
		{editingScopeRow{head: rev}, nil},
		{editingScopeRow{head: newID()}, ErrConflict},
		{editingScopeRow{err: pgx.ErrNoRows}, ErrForbidden},
		{editingScopeRow{err: context.DeadlineExceeded}, ErrDependency},
	} {
		result, err := s.rewriteCapability(t.Context(), tc.row, p, projectID, rev)
		if !errors.Is(err, tc.want) {
			t.Fatal("wrong authorization result", err)
		}
		if err != nil {
			if result != nil {
				t.Fatal("capabilities leaked")
			}
			continue
		}
		data, ok := result.(map[string]any)
		if !ok || len(data) != 3 || data["available"] != false || data["project_id"] != projectID || data["revision_id"] != rev {
			t.Fatal("invalid offline result")
		}
	}
}
