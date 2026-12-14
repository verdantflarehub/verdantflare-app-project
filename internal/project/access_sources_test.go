package project

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnscopedCreateRequiresVerifiedAdmin(t *testing.T) {
	token := strings.Repeat("t", 32)
	svc := &Service{}
	h, _ := svc.HTTPHandler(token)
	mcp, _ := svc.MCPHandler(token)
	for _, tc := range []struct {
		handler http.Handler
		body    string
		admin   []string
		want    int
	}{
		{h, `{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}`, nil, 403},
		{h, `{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}`, []string{"0"}, 403},
		{h, `{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}`, []string{"1", "1"}, 403},
		{h, `{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}`, []string{"1"}, 400},
		{mcp, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"project.create","arguments":{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}}}`, nil, 403},
		{mcp, `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"project.create","arguments":{"commit_id":"bad","name":"fixture","category":"ai_short_drama","entry_path":"review.md","entry_text":"sample"}}}`, []string{"1"}, 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/project/create", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Organization-Id", newID())
		req.Header.Set("X-User-Id", newID())
		req.Header.Set("X-Request-Id", newID())
		for _, v := range tc.admin {
			req.Header.Add("X-VF-Group-Admin", v)
		}
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("create status %d, want %d", w.Code, tc.want)
		}
	}
}

func TestCallerSourcesLimitEveryGrantAndKeepOwnershipDistinct(t *testing.T) {
	groups := []groupAccess{
		{Name: "片场", Member: "creator", Ceiling: "reader"},
		{Name: "编剧", Member: "reader", Ceiling: "editor"},
		{Name: "剪辑", Member: "editor", Ceiling: "editor"},
		{Name: "未知", Member: "admin", Ceiling: "editor"},
		{Name: "未分享", Member: "creator", Ceiling: "none"},
	}
	got := callerSources("editor", "reader", groups)
	if len(got) != 4 || got[0] != (AccessSource{Kind: "direct", Role: "reader"}) || got[1].Role != "reader" || got[2].Role != "reader" || got[3].Role != "editor" || got[3].Name != "剪辑" {
		t.Fatal("wrong source summary")
	}
	owner := callerSources("owner", "", nil)
	if len(owner) != 1 || owner[0].Kind != "ownership" || owner[0].Role != "owner" {
		t.Fatal("missing ownership")
	}
	if len(callerSources("reader", "", nil)) != 0 {
		t.Fatal("invented authorization")
	}
}
