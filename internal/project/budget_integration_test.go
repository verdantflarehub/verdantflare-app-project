//go:build integration

package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

// Uses a disposable database only. No Artifact, model, or coordination clients.
func TestProjectBudgetReadOnly(t *testing.T) {
	ctx := t.Context()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	org, owner, reader, other, pid, source, rev := newID(), newID(), newID(), newID(), newID(), newID(), newID()
	for _, project := range []string{pid, source} {
		if _, err := db.Exec(ctx, "INSERT INTO studio.projects(project_id,organization_id,owner_id,name,category,status) VALUES($1,$2,$3,'Budget','music','active')", project, org, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES($1,$2,$3,'owner'),($1,$2,$4,'reader')", org, project, owner, reader); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() map[string]string {
		rows, err := db.Query(ctx, "SELECT tablename FROM pg_tables WHERE schemaname='studio'")
		if err != nil {
			t.Fatal(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(names) == 0 {
			t.Fatal("list tables", err)
		}
		out := map[string]string{}
		for _, name := range names {
			var data string
			if err := db.QueryRow(ctx, "SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r))::text,'[]') FROM "+pgx.Identifier{"studio", name}.Sanitize()+" r").Scan(&data); err != nil {
				t.Fatal(name, err)
			}
			out[name] = data
		}
		return out
	}
	group, task := newID(), newID()
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_groups(organization_id,group_id,name,members) VALUES($1,$2,$3,$4)", org, group, "Budget", map[string]string{reader: "creator"}); err != nil {
		t.Fatal(err)
	}
	lease := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(lease))
	state := CrewState{Assignment: CrewAssignment{Worker: reader, LeaseSHA: hex.EncodeToString(digest[:])}}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_crew_tasks(organization_id,project_id,task_id,state) VALUES($1,$2,$3,$4)", org, pid, task, state); err != nil {
		t.Fatal(err)
	}
	commit := newID()
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,'committed','{}','{}')", org, pid, commit, owner, strings.Repeat("a", 64), rev); err != nil {
		t.Fatal(err)
	}
	fixed := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	manifest := Manifest{ProjectID: pid, Name: "PRIVATE", Files: []File{{Path: "PRIVATE", Content: fixed}, {Content: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}}}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7)", rev, org, pid, ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}, manifest, owner, commit); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "UPDATE studio.projects SET head_revision_id=$1 WHERE project_id=$2", rev, pid); err != nil {
		t.Fatal(err)
	}
	before := snapshot()
	svc := &Service{db: db, creationEnabled: true, rewriter: &textRewriter{org: org}}
	h, err := svc.MCPHandler(entryToken)
	if err != nil {
		t.Fatal(err)
	}
	httpHandler, err := svc.HTTPHandler(entryToken)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(actor, revision, fid string, write bool, want int) {
		t.Helper()
		body, _ := json.Marshal(budgetSourceRequest{ProjectID: pid, RevisionID: revision, ArtifactID: fid, RequireWrite: write})
		r := httptest.NewRequest("POST", "/internal/v1/project/budget_source", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+entryToken)
		r.Header.Set("X-User-Id", actor)
		r.Header.Set("X-Organization-Id", org)
		r.Header.Set("X-Request-Id", newID())
		w := httptest.NewRecorder()
		httpHandler.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), manifest.Files[1].Content.VersionID) {
			t.Fatalf("source status %d expected %d", w.Code, want)
		}
		if strings.Contains(w.Body.String(), fixed.VersionID) != (want == 200 && fid != "") {
			t.Fatal("wrong source disclosure")
		}
	}
	fid := "vfa1_" + fixed.VersionID
	lookup(owner, rev, fid, true, 200)
	lookup(reader, rev, fid, false, 200)
	lookup(reader, rev, "", false, 200)
	lookup(reader, rev, fid, true, 403)
	lookup(other, rev, fid, false, 403)
	lookup(owner, newID(), fid, true, 404)
	lookup(owner, rev, "vfa1_"+newID(), true, 404)
	lookup(owner, rev, fixed.VersionID, false, 400)
	readToken := strings.Repeat("q", 32)
	readInternal, err := svc.HTTPHandler(readToken)
	if err != nil {
		t.Fatal(err)
	}
	restricted := ReadHandler(readInternal, http.NotFoundHandler())
	for _, endpoint := range []struct {
		handler http.Handler
		token   string
	}{{httpHandler, entryToken}, {restricted, readToken}} {
		for _, tc := range []struct {
			actor string
			write bool
			want  int
		}{{owner, true, 200}, {reader, false, 200}, {reader, true, 403}, {other, false, 403}} {
			raw, _ := json.Marshal(OpenRequest{ProjectID: pid, RequireWrite: tc.write})
			r := httptest.NewRequest("POST", "/internal/v1/project/budget_access", bytes.NewReader(raw))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+endpoint.token)
			r.Header.Set("X-User-Id", tc.actor)
			r.Header.Set("X-Organization-Id", org)
			r.Header.Set("X-Request-Id", newID())
			w := httptest.NewRecorder()
			endpoint.handler.ServeHTTP(w, r)
			if w.Code != tc.want || w.Header().Get("X-Request-Id") != r.Header.Get("X-Request-Id") {
				t.Fatal("access response", w.Code)
			}
			if tc.want == 200 {
				var q struct{ Basis map[string]any }
				if json.Unmarshal(w.Body.Bytes(), &q) != nil || q.Basis["require_write"] != tc.write {
					t.Fatal("incorrect access basis")
				}
			}
		}
	}
	type args = map[string]any
	call := func(t *testing.T, actor, name string, a args, want int) {
		t.Helper()
		tool := "project." + name
		body, err := json.Marshal(args{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": args{"name": "project.budget", "arguments": args{"tool": tool, "arguments": a}}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+entryToken)
		r.Header.Set("X-Organization-Id", org)
		r.Header.Set("X-User-Id", actor)
		r.Header.Set("X-Request-Id", newID())
		if actor == owner {
			r.Header.Set("X-VF-Group-Admin", "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var reply struct {
			Result struct {
				StructuredContent args
				IsError           bool
			}
		}
		if strings.Contains(w.Body.String(), lease) {
			t.Fatal("lease echoed")
		}
		if json.Unmarshal(w.Body.Bytes(), &reply) != nil || w.Code != want || reply.Result.IsError != (want >= 400) {
			t.Errorf("%s: got %d want %d %s", name, w.Code, want, w.Body)
			return
		}
		q := reply.Result.StructuredContent
		if want == 404 {
			if q["code"] != "NOT_FOUND" {
				t.Error(name, q)
			}
			return
		}
		if want == 403 {
			if q["code"] != "PERMISSION_DENIED" {
				t.Error(name, q)
			}
			return
		}
		if name == "open" {
			basis, _ := q["basis"].(map[string]any)
			write, _ := a["require_write"].(bool)
			if basis["require_write"] != write || basis["operation"] != "open" {
				t.Error("missing open authorization basis", basis)
			}
		}
		status := "free"
		if name == "drama_rewrite" {
			status = "unknown"
		}
		if len(q) != 7 || q["tool"] != tool || q["points"] != nil || q["status"] != status || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Error(name, q)
		}
	}
	locator := args{"kind": "project", "project_id": pid, "content_revision_id": rev, "material_key": "a", "state_key": "b", "version_key": "c"}
	scope := args{"kind": "full_target", "evidence_ids": []string{}, "camera_ids": []string{}, "region_ids": []string{}, "claims": []string{"full_set"}}
	cases := map[string]args{
		"create": {"name": "Budget", "category": "music", "entry_path": "a.txt", "entry_text": "PRIVATE"},
		"list":   {}, "creation_space": {"action": "ensure"},
		"open":                {"project_id": pid},
		"commit":              {"project_id": pid, "expected_revision_id": rev, "changes": args{"set_metadata": args{"name": "PRIVATE"}}},
		"commit_status":       {"project_id": pid, "commit_id": newID()},
		"use_asset":           {"project_id": pid, "expected_revision_id": rev, "asset_id": newID(), "asset_version_id": newID(), "purpose": "reference"},
		"delete":              {"project_id": pid, "expected_revision_id": rev, "expected_lifecycle_version": 1},
		"restore":             {"project_id": pid, "expected_revision_id": rev, "expected_lifecycle_version": 1},
		"lifecycle_status":    {"project_id": pid, "change_id": newID()},
		"thumbnail":           {"project_id": pid, "revision_id": rev, "file_id": newID(), "edge": 320},
		"review_open":         {"target_locator": locator},
		"review_append":       {"target_locator": locator, "expected_target_hash": strings.Repeat("a", 64), "expected_record_id": nil, "action": "comment", "scope": scope, "body": "PRIVATE", "expected_revision_id": rev},
		"review_status":       {"project_id": pid, "commit_id": newID()},
		"crew_task":           {"project_id": pid, "task_id": newID(), "action": "status"},
		"crew_task_list":      {"project_id": pid},
		"crew_task_opinions":  {"project_id": pid, "task_id": newID()},
		"director_trace_list": {"project_id": pid},
		"character_import":    {"project_id": pid, "expected_revision_id": rev, "source_project_id": source, "source_revision_id": rev, "source_character_key": "a", "source_file_ids": []string{newID()}},
		"drama_rewrite":       {"project_id": pid, "expected_revision_id": rev, "target": args{"kind": "shot", "key": "a"}, "instruction": "PRIVATE"},
		"skill_guide":         {"project_id": pid, "revision": rev, "problem": "PRIVATE"},
		"production_read":     {"project_id": pid},
		"production_apply":    {"project_id": pid, "expected_revision_id": rev, "action": "rehearse", "reason": "PRIVATE"},
	}
	for _, tool := range svc.EnabledMCPTools() {
		if tool.Name == "project.budget" {
			continue
		}
		name := strings.TrimPrefix(tool.Name, "project.")
		a, ok := cases[name]
		if !ok {
			t.Fatal("missing quote case", name)
		}
		t.Run(name, func(t *testing.T) {
			call(t, owner, name, a, 200)
			if name != "list" && name != "creation_space" {
				call(t, other, name, a, 403)
			}
		})
	}
	call(t, reader, "open", cases["open"], 200)
	call(t, reader, "open", args{"project_id": pid, "require_write": true}, 403)
	call(t, owner, "open", args{"project_id": pid, "require_write": true}, 200)
	call(t, reader, "open", args{"project_id": pid, "revision_id": rev, "require_write": false}, 200)
	call(t, owner, "open", args{"project_id": pid, "revision_id": newID()}, 404)
	for _, name := range []string{"commit", "review_append", "production_apply", "character_import", "drama_rewrite", "crew_task"} {
		call(t, reader, name, cases[name], 403)
	}
	cases["create"]["group_id"] = group
	call(t, reader, "create", cases["create"], 200)
	call(t, owner, "create", cases["create"], 403)
	worker := args{"project_id": pid, "task_id": task, "action": "claim", "lease_token": lease}
	call(t, reader, "crew_task", worker, 200)
	call(t, owner, "crew_task", worker, 403)
	worker["lease_token"] = strings.Repeat("b", 64)
	call(t, reader, "crew_task", worker, 403)
	cases["character_import"]["source_project_id"] = newID()
	call(t, owner, "character_import", cases["character_import"], 403)
	if !reflect.DeepEqual(snapshot(), before) {
		t.Fatal("budget changed Project tables")
	}
}
