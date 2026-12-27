package project

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// Check actual JSON-RPC discovery and dispatch without a server, DB, or model.
// A closed input error proves that the advertised tool reached the business
// decoder; a 404 or an RPC error instead indicates an unbound name.
func TestMCPProjectDirectoryRoutes(t *testing.T) {
	t.Run("offline", func(t *testing.T) { checkDirectory(t, &Service{}, 21) })
	t.Run("configured", func(t *testing.T) {
		checkDirectory(t, &Service{rewriter: &textRewriter{org: id(1)}}, 22)
	})
}

func checkDirectory(t *testing.T, svc *Service, count int) {
	token := strings.Repeat("p", 32)
	h, err := svc.MCPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	rpc := func(t *testing.T, method string, params any, want int) json.RawMessage {
		t.Helper()
		body, err := json.Marshal(map[string]any{"id": 1, "jsonrpc": "2.0", "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Organization-Id", id(1))
		r.Header.Set("X-User-Id", id(2))
		r.Header.Set("X-Request-Id", id(3))
		r.Header.Set("X-Review-Origin", "human_interactive")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var reply struct {
			ID     int
			Result json.RawMessage
			Error  json.RawMessage
		}
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.ID != 1 {
			t.Fatalf("unexpected RPC status %d, expected %d", w.Code, want)
		}
		if want == 404 {
			var failure struct{ Code int }
			if reply.Result != nil || json.Unmarshal(reply.Error, &failure) != nil || failure.Code != -32601 {
				t.Fatal("unavailable tool was not rejected at dispatch")
			}
			return nil
		}
		if reply.Error != nil || reply.Result == nil {
			t.Fatalf("unexpected RPC status %d, expected %d", w.Code, want)
		}
		return reply.Result
	}
	for _, field := range []string{"budget_limit", "budget_unit", "budget_per_call", "total_budget", "price_ceiling", "points", "platform_points",
		"budget", "quote_id", "approval", "approved", "approval_id", "budget_approved", "budgetApproved"} {
		for _, value := range []any{nil, 0} {
			args := map[string]any{field: value}
			for _, tc := range []struct {
				name, path string
				input      map[string]any
			}{
				{"project.list", field, args},
			} {
				raw := rpc(t, "tools/call", map[string]any{"name": tc.name, "arguments": tc.input}, 400)
				var result struct {
					IsError           bool
					StructuredContent struct{ Code, Field, Message string }
				}
				if json.Unmarshal(raw, &result) != nil || !result.IsError || result.StructuredContent.Code != "unsupported_parameter" || result.StructuredContent.Field != tc.path || result.StructuredContent.Message == "" {
					t.Errorf("%s %s: %s", tc.name, tc.path, raw)
				}
			}
		}
	}
	var directory struct{ Tools []MCPTool }
	if json.Unmarshal(rpc(t, "tools/list", map[string]any{}, 200), &directory) != nil || len(directory.Tools) != count || !reflect.DeepEqual(directory.Tools, svc.EnabledMCPTools()) {
		t.Fatal("incomplete directory")
	}
	seen := map[string]bool{}
	for _, tool := range directory.Tools {
		if seen[tool.Name] || !strings.HasPrefix(tool.Name, "project.") || tool.InputSchema == nil {
			t.Fatal("bad directory entry")
		}
		seen[tool.Name] = true
		t.Run(tool.Name, func(t *testing.T) {
			raw := rpc(t, "tools/call", map[string]any{"name": tool.Name, "arguments": map[string]any{"unknown_field": true}}, 400)
			var result struct {
				IsError           bool
				StructuredContent struct{ Code string }
			}
			if json.Unmarshal(raw, &result) != nil || !result.IsError || result.StructuredContent.Code != "INVALID_ARGUMENT" {
				t.Fatal("missing business validation response")
			}
		})
	}
	for _, name := range []string{"project.budget", "project.dashboard_decision", "project.collaboration", "project.character_review", "project.delivery_import", "project.thumbnail", "project.thumbnail.get"} {
		if seen[name] {
			t.Fatal("interactive-only operation in MCP directory", name)
		}
		rpc(t, "tools/call", map[string]any{"name": name, "arguments": map[string]any{}}, 404)
	}
	if !seen["project.creation_space"] || !seen["project.character_import"] || seen["project.drama_rewrite"] != (svc.rewriter != nil) {
		t.Fatal("incorrect production tools for configuration")
	}
	for _, args := range []map[string]any{
		{}, {"action": "create"}, {"action": "ensure", "project_id": id(1)},
		{"action": "lookup", "subject_id": id(2)}, {"action": "ensure", "group_id": id(3)},
	} {
		rpc(t, "tools/call", map[string]any{"name": "project.creation_space", "arguments": args}, 400)
	}
	if svc.rewriter == nil {
		rpc(t, "tools/call", map[string]any{"name": "project.drama_rewrite", "arguments": map[string]any{}}, 404)
	}
	// Even an incoming interactive header must not let an agent return a shot.
	args := map[string]any{"project_id": id(4), "expected_revision_id": id(5), "task_id": id(6), "event_id": id(7), "generation": id(8), "action": "revise", "submission": map[string]any{"kind": "revision", "candidate_event_id": id(9), "note": "sample"}}
	rpc(t, "tools/call", map[string]any{"name": "project.crew_task", "arguments": args}, 403)
}
