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

func TestImportedMediaDirectory(t *testing.T) {
	type obj = map[string]any
	for _, tool := range MCPTools() {
		if tool.Name != "project.commit" {
			continue
		}
		item := tool.InputSchema
		for _, key := range []string{"properties", "changes", "properties", "upsert_files", "items"} {
			item, _ = item[key].(obj)
		}
		choices, _ := item["oneOf"].([]any)
		for _, choice := range choices {
			branch, _ := choice.(obj)
			if !reflect.DeepEqual(branch["required"], []any{"artifact_id", "sha256"}) {
				continue
			}
			fields, _ := branch["properties"].(obj)
			role, _ := fields["role"].(obj)
			if !reflect.DeepEqual(role["enum"], []any{"image", "video", "audio"}) {
				t.Fatal("fixed media roles differ from commit support")
			}
			return
		}
	}
	t.Fatal("missing fixed media branch in project.commit")
}

func TestFilmFixedVersionDirectoryAndDispatch(t *testing.T) {
	type obj = map[string]any
	var schema obj
	for _, tool := range MCPTools() {
		if tool.Name == "project.production_apply" {
			schema = tool.InputSchema
		}
	}
	for _, path := range []string{"properties.shot.properties.frame", "properties.drama_clips.items"} {
		node := schema
		for _, part := range strings.Split(path+".properties.artifact_id", ".") {
			node, _ = node[part].(obj)
		}
		if node["pattern"] != "^vfa1_"+strings.TrimPrefix(idPattern.String(), "^") {
			t.Fatal("fixed version declaration differs from execution", path)
		}
	}
	token := strings.Repeat("p", 32)
	h, err := (&Service{}).MCPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	check := func(args obj, reject bool) {
		t.Helper()
		// Omit project and operation IDs so accepted media stops at business
		// validation, without needing a database or starting an export.
		b, _ := json.Marshal(obj{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": obj{"name": "project.production_apply", "arguments": args}})
		r := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Organization-Id", id(1))
		r.Header.Set("X-User-Id", id(2))
		r.Header.Set("X-Request-Id", id(3))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var reply struct {
			Error  struct{ Code int }
			Result struct {
				IsError           bool
				StructuredContent struct{ Code string }
			}
		}
		if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &reply) != nil ||
			reject && reply.Error.Code != -32602 ||
			!reject && (!reply.Result.IsError || reply.Result.StructuredContent.Code != "INVALID_ARGUMENT") {
			t.Fatalf("%v reject=%v status=%d rpc=%d business=%s", args["action"], reject, w.Code, reply.Error.Code, reply.Result.StructuredContent.Code)
		}
	}
	for _, version := range []string{"vfa1_" + id(4), "vfa1_" + strings.Repeat("-", 36), "vfa1_" + strings.Replace(id(4), "-7", "-4", 1), id(4)} {
		reject := version != "vfa1_"+id(4)
		check(obj{"action": "draft", "shot": obj{"frame": obj{"image_task_id": "image", "artifact_id": version, "sha256": strings.Repeat("a", 64)}}}, reject)
		check(obj{"action": "cut", "drama_clips": []obj{{"artifact_id": "vfa1_" + id(5)}, {"artifact_id": version}}}, reject)
	}
	check(obj{"action": "cut", "clips": []obj{{"take_key": "first"}, {"take_key": "second"}}}, false)
}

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

func TestCrewDispatchInputPurpose(t *testing.T) {
	for _, tool := range MCPTools() {
		if tool.Name != "project.crew_task" {
			continue
		}
		item := tool.InputSchema
		for _, name := range []string{"properties", "assignment", "properties", "inputs", "items"} {
			item, _ = item[name].(map[string]any)
		}
		if !reflect.DeepEqual(item["required"], []any{"file_id", "version_id", "purpose"}) {
			t.Fatal("dispatch must declare the fixed file, version and purpose")
		}
		fields, _ := item["properties"].(map[string]any)
		purpose, _ := fields["purpose"].(map[string]any)
		if purpose["minLength"] != float64(1) {
			t.Fatal("dispatch rejects empty purposes")
		}
		return
	}
	t.Fatal("missing project.crew_task")
}
