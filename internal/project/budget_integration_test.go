//go:build integration

package project

import (
	"bytes"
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
	commit := newID()
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,'committed','{}','{}')", org, pid, commit, owner, strings.Repeat("a", 64), rev); err != nil {
		t.Fatal(err)
	}
	fixed := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	voice := speechWorldVoice{AssetID: newID(), VersionID: newID()}
	manifest := Manifest{AssetRefs: []AssetRef{{AssetID: voice.AssetID, VersionID: voice.VersionID}}, ProjectID: pid, Name: "PRIVATE", Files: []File{{Path: "PRIVATE", Content: fixed}, {Content: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}}}
	// Equal references in multiple paths are unambiguous. Two different
	// contents claiming the same version must never authorize speech.
	conflict := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	otherRef := conflict
	otherRef.ArtifactID = newID()
	manifest.Files = append(manifest.Files, File{Content: fixed}, File{Content: conflict}, File{Content: otherRef})
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7)", rev, org, pid, ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}, manifest, owner, commit); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "UPDATE studio.projects SET head_revision_id=$1 WHERE project_id=$2", rev, pid); err != nil {
		t.Fatal(err)
	}
	before := snapshot()
	svc := &Service{db: db, creationEnabled: true, rewriter: &textRewriter{org: org}}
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
				if json.Unmarshal(w.Body.Bytes(), &q) != nil || q.Basis["require_write"] != tc.write || len(q.Basis) != 3 {
					t.Fatal("incorrect access basis")
				}
			}
		}
	}
	probe := func(actor string, req budgetAccessRequest, want int, read bool) {
		t.Helper()
		raw, _ := json.Marshal(req)
		handler, tok := restricted, readToken
		if !read {
			handler, tok = httpHandler, entryToken
		}
		r := httptest.NewRequest("POST", "/internal/v1/project/budget_access", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("X-User-Id", actor)
		r.Header.Set("X-Organization-Id", org)
		r.Header.Set("X-Project-Id", pid)
		r.Header.Set("X-Request-Id", newID())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), fixed.VersionID) || strings.Contains(w.Body.String(), voice.AssetID) {
			t.Fatalf("speech status %d expected %d", w.Code, want)
		}
		if want == 200 {
			var q struct{ Basis map[string]any }
			if json.Unmarshal(w.Body.Bytes(), &q) != nil || q.Basis["speech_inputs_checked"] != true || len(q.Basis) != 4 {
				t.Fatal("speech confirmation missing")
			}
		}
	}
	req := budgetAccessRequest{OpenRequest: OpenRequest{ProjectID: pid, RevisionID: rev, RequireWrite: true}, SpeechInputs: &speechInputs{VoiceProfile: fid, ScriptRef: fid, LexiconRef: fid, EmotionArtifactID: fid}}
	probe(owner, req, 200, true)
	probe(reader, req, 403, true)
	probe(other, req, 403, true)
	probe(owner, req, 403, false)
	req.RequireWrite = false
	probe(owner, req, 400, true)
	req.RequireWrite = true
	req.RevisionID = newID()
	probe(owner, req, 404, true)
	req.RevisionID = rev
	req.SpeechInputs.WorldVoice = &voice
	probe(owner, req, 400, true)
	req.SpeechInputs.VoiceProfile = ""
	probe(owner, req, 200, true)
	req.SpeechInputs.EmotionArtifactID = "vfa1_" + newID()
	probe(owner, req, 404, true)
	req.SpeechInputs.EmotionArtifactID = "vfa1_" + conflict.VersionID
	probe(owner, req, 404, true)
	req.SpeechInputs.EmotionArtifactID = ""
	req.SpeechInputs.WorldVoice = &speechWorldVoice{AssetID: voice.AssetID, VersionID: newID()}
	probe(owner, req, 404, true)
	req.SpeechInputs = &speechInputs{}
	probe(owner, req, 400, true)
	if !reflect.DeepEqual(snapshot(), before) {
		t.Fatal("budget changed Project tables")
	}
}
