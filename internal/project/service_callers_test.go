package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sha256Hex(raw string) string {
	s := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(s[:])
}

func TestWorldMCPScopedCallerAllowlistRotationAndExpiry(t *testing.T) {
	const (
		primaryToken = "project-primary-token-0123456789abcdef"
		wmTokenOld   = "world-mcp-project-old-0123456789abcdef"
		wmTokenNew   = "world-mcp-project-new-0123456789abcdef"
		artifactTok  = "world-mcp-artifact-tok-0123456789abcde"
		orgID        = "01950000-0000-7000-8000-000000000002"
		userID       = "01950000-0000-7000-8000-000000000003"
		reqID        = "01950000-0000-7000-8000-000000000099"
	)

	now := time.Now().UTC()
	futureExp := now.Add(12 * time.Hour)
	pastExp := now.Add(-1 * time.Minute)

	svc := &Service{}
	h, err := svc.HTTPHandlerWithCallers(primaryToken, []ScopedCaller{
		{
			Name: "world-mcp",
			Tokens: []ScopedCallerToken{
				{SHA256: sha256Hex(wmTokenNew), ExpiresAt: &futureExp},
				{SHA256: sha256Hex(wmTokenOld), ExpiresAt: &futureExp},
			},
			AllowedRoutes: WorldMCPAllowedProjectRoutes,
		},
	})
	if err != nil {
		t.Fatalf("HTTPHandlerWithCallers: %v", err)
	}

	doReq := func(handler http.Handler, path, token string, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Organization-Id", orgID)
		req.Header.Set("X-User-Id", userID)
		req.Header.Set("X-Request-Id", reqID)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	// 1. Disallowed routes (list, create, crew_task) must return 403 for world-mcp token.
	for _, disallowed := range []string{"/internal/v1/project/list", "/internal/v1/project/create", "/internal/v1/project/crew_task_list"} {
		if code := doReq(h, disallowed, wmTokenNew, `{}`); code != http.StatusForbidden {
			t.Fatalf("disallowed route %s with world-mcp token returned %d, want 403", disallowed, code)
		}
	}

	// 2. Swapped Artifact token must be rejected with 403 even on /open.
	if code := doReq(h, "/internal/v1/project/open", artifactTok, `{}`); code != http.StatusForbidden {
		t.Fatalf("swapped artifact token on /open returned %d, want 403", code)
	}

	// 3. Allowed routes (/open, /commit) pass auth gate (reach JSON validation -> 400, not 403)
	//    for both new and previous rotation tokens.
	for _, tok := range []string{wmTokenNew, wmTokenOld} {
		for _, allowed := range []string{"/internal/v1/project/open", "/internal/v1/project/commit"} {
			if code := doReq(h, allowed, tok, `{}`); code == http.StatusForbidden {
				t.Fatalf("allowed route %s was unexpectedly forbidden for rotation token", allowed)
			}
		}
	}

	// 4. Expired or revoked old token is rejected with 403 while new token still passes.
	hRotated, err := svc.HTTPHandlerWithCallers(primaryToken, []ScopedCaller{
		{
			Name: "world-mcp",
			Tokens: []ScopedCallerToken{
				{SHA256: sha256Hex(wmTokenNew), ExpiresAt: &futureExp},
				{SHA256: sha256Hex(wmTokenOld), ExpiresAt: &pastExp},
			},
			AllowedRoutes: WorldMCPAllowedProjectRoutes,
		},
	})
	if err != nil {
		t.Fatalf("HTTPHandlerWithCallers rotated: %v", err)
	}
	if code := doReq(hRotated, "/internal/v1/project/open", wmTokenOld, `{}`); code != http.StatusForbidden {
		t.Fatalf("expired old token returned %d, want 403", code)
	}
	if code := doReq(hRotated, "/internal/v1/project/open", wmTokenNew, `{}`); code == http.StatusForbidden {
		t.Fatalf("valid new token unexpectedly returned 403")
	}

	// 5. ParseWorldMCPCallerFromEnv rejects >24h rotation window and token sharing.
	if _, err := ParseWorldMCPCallerFromEnv(func(k string) string {
		if k == "PROJECT_WORLD_MCP_TOKEN_SHA256" {
			return sha256Hex(primaryToken)
		}
		return ""
	}, primaryToken, now); err == nil {
		t.Fatal("expected error when world-mcp shares primary token")
	}
	tooLong := now.Add(25 * time.Hour).Format(time.RFC3339)
	if _, err := ParseWorldMCPCallerFromEnv(func(k string) string {
		switch k {
		case "PROJECT_WORLD_MCP_TOKEN_SHA256":
			return sha256Hex(wmTokenNew)
		case "PROJECT_WORLD_MCP_PREVIOUS_TOKEN_SHA256":
			return sha256Hex(wmTokenOld)
		case "PROJECT_WORLD_MCP_PREVIOUS_TOKEN_EXPIRES_AT":
			return tooLong
		}
		return ""
	}, primaryToken, now); err == nil {
		t.Fatal("expected error when rotation window exceeds 24h")
	}
}
