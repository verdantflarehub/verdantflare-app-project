package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateDiagnosticMCP(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	token := strings.Repeat("x", 32)
	handler, err := (&Service{}).MCPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	user, org, group, request := newID(), newID(), newID(), newID()
	for _, tc := range []struct {
		field       string
		status      int
		reason, ref string
	}{
		{"", 403, "personal_not_allowed", "absent"},
		{fmt.Sprintf(`,"group":%q`, group), 400, "wrong_group_field", "absent"},
		{`,"groupId":"private"`, 400, "wrong_group_field", "absent"},
		{`,"group_id":42`, 400, "invalid_group_id", "absent"},
		{fmt.Sprintf(`,"group_id":%q`, group), 400, "invalid_commit_id", diagnosticRef(group)},
		{`,"unexpected":"private"`, 400, "invalid_arguments", "absent"},
	} {
		logs.Reset()
		raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"project.create","arguments":{"commit_id":"bad","category":"creative_video","entry_path":"review.md","name":"private","entry_text":"private"` + tc.field + `}}}`
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-User-Id", user)
		r.Header.Set("X-Organization-Id", org)
		r.Header.Set("X-Request-Id", request)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		var event map[string]any
		if out.Code != tc.status || strings.Contains(out.Body.String(), tc.reason) || json.Unmarshal(logs.Bytes(), &event) != nil || event["reason"] != tc.reason || event["request_id"] != request || event["subject_ref"] != diagnosticRef(user) || event["workspace_ref"] != diagnosticRef(org) || event["group_ref"] != tc.ref || event["status"] != float64(tc.status) || event["msg"] != "project.create.failed" {
			t.Fatalf("incorrect diagnostic for %s, status %d, reason %v", tc.reason, out.Code, event["reason"])
		}
		for _, secret := range []string{token, user, group, org, "private", "unexpected", "entry_text"} {
			if strings.Contains(logs.String(), secret) {
				t.Fatal("sensitive data logged")
			}
		}
	}
}

func TestCreationGroupDiagnostic(t *testing.T) {
	team, creator, reader := newID(), newID(), newID()
	groups := []Group{{ID: team, Members: map[string]string{creator: "creator", reader: "reader"}}}
	for _, tc := range []struct{ group, subject, reason string }{
		{newID(), creator, "group_not_found"}, {team, reader, "creator_role_required"}, {team, newID(), "creator_role_required"}, {team, creator, ""},
	} {
		var d createDiagnostic
		g := creationGroup(groups, tc.group, tc.subject, &d)
		if d.reason != tc.reason || (tc.reason == "" && g != &groups[0]) || (tc.reason != "" && g != nil) {
			t.Fatalf("wrong result for %q", tc.reason)
		}
	}
}
