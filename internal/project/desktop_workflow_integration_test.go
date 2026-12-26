//go:build integration

package project

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

// Actual independent Project service, MCP handler and PostgreSQL. Artifact and
// World are explicit fixtures; this does not prove WorkBuddy or real storage.
func TestDesktopProjectMCPCreateSaveReopenAndLifecycle(t *testing.T) {
	testProjectWorkflow(t, "test", "")
}

func TestProductionNavigationMCP(t *testing.T) {
	testProjectWorkflow(t, "ai_short_drama", "film")
}

func TestWorkbenchMCP(t *testing.T) {
	for category, formats := range productionFormats {
		for _, format := range formats {
			t.Run(category+"/"+format, func(t *testing.T) { testProjectWorkflow(t, category, format) })
		}
	}
}

func testProjectWorkflow(t *testing.T, category, format string) {
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := t.Context()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	content := &entryArtifact{integrationArtifact: &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: map[ContentRef][]byte{}}}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	engine := &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}}
	asset := desktopAsset{ref: AssetRef{AssetID: newID(), VersionID: newID(), Purpose: "reference"}}
	s, err := NewService(ctx, db, content, asset, engine)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.MCPHandler(entryToken)
	if err != nil {
		t.Fatal(err)
	}
	p := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	admin := false
	call := func(actor Principal, name string, args any, want int, out any) {
		t.Helper()
		body, e := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": newID(), "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "https://project.test/mcp", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+entryToken)
		r.Header.Set("X-Organization-Id", actor.OrganizationID)
		r.Header.Set("X-User-Id", actor.SubjectID)
		r.Header.Set("X-Request-Id", actor.RequestID)
		if admin && actor.SubjectID == p.SubjectID && actor.OrganizationID == p.OrganizationID {
			switch name {
			case "project.list", "project.open", "project.create", "project.delete", "project.lifecycle_status", "project.restore":
				r.Header.Set("X-VF-Group-Admin", "1")
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var envelope struct {
			Result struct {
				Data    json.RawMessage `json:"structuredContent"`
				IsError bool            `json:"isError"`
			} `json:"result"`
		}
		if w.Code != want || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Result.IsError != (want >= 400) {
			t.Fatalf("%s: status %d wanted %d", name, w.Code, want)
		}
		if want == 200 {
			t.Log("MCP success", name)
		}
		if out != nil && json.Unmarshal(envelope.Result.Data, out) != nil {
			t.Fatal("business result missing", name)
		}
	}
	create := CreateRequest{CommitID: newID(), Name: "Desktop project", Category: category, ProductionFormat: format, EntryPath: "entry.md", EntryText: "# First draft"}
	var created, replayed Result
	call(p, "project.create", create, 403, nil)
	admin = true
	call(p, "project.create", create, 200, &created)
	writes := content.writeCount()
	call(p, "project.create", create, 200, &replayed)
	if created.ProjectID == "" || created.ProjectID != replayed.ProjectID || created.RevisionID != replayed.RevisionID || content.writeCount() != writes {
		t.Fatal("create replay duplicated project or content")
	}
	if format != "" {
		value := "初稿"
		op := []WorkbenchChange{{Object: "main", Field: "prompt", Action: "draft", Value: &value}}
		req := CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: created.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &op}}
		var draft Result
		call(p, "project.commit", req, 200, &draft)
		call(p, "project.commit", req, 200, &replayed)
		if draft.RevisionID != replayed.RevisionID {
			t.Fatal("draft replay")
		}
		value = "用户保留"
		op[0].Base = req.CommitID
		op[0].Action = "edit"
		req.ExpectedRevisionID = draft.RevisionID
		req.CommitID = newID()
		call(p, "project.commit", req, 403, nil)
		human := p
		human.ReviewOrigin = "human_interactive"
		local, e := s.DashboardEdit(ctx, human, req)
		if e != nil {
			t.Fatal(e)
		}
		value = "导演建议"
		op[0].Action = "suggest"
		op[0].Base = req.CommitID
		op[0].Reason = "接戏"
		op[0].Impact = "当前对象"
		req.CommitID = newID()
		req.ExpectedRevisionID = local.RevisionID
		call(p, "project.commit", req, 200, &created)
		var opened OpenResult
		call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &opened)
		w, e := readWorkbench(opened.Manifest)
		f := w["main"]["prompt"]
		if e != nil || f.Value != "用户保留" || !f.Human || len(f.Suggestions) != 1 || f.Suggestions[0].Value != value {
			t.Fatal("cross-client readback", e)
		}
	}
	name := "Saved desktop project"
	commit := CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: created.RevisionID, CommitID: newID(), Changes: &Changes{Metadata: &MetadataChange{Name: &name}}}
	var saved Result
	call(p, "project.commit", commit, 200, &saved)
	var receipt CommitStatus
	call(p, "project.commit_status", StatusRequest{ProjectID: created.ProjectID, CommitID: commit.CommitID}, 200, &receipt)
	if receipt.State != "committed" || receipt.Result == nil || receipt.Result.RevisionID != saved.RevisionID {
		t.Fatal("save receipt did not identify the committed revision")
	}
	var opened OpenResult
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &opened)
	if saved.ProjectID != created.ProjectID || opened.RevisionID != saved.RevisionID || opened.Manifest.Name != name || opened.RevisionID == created.RevisionID {
		t.Fatal("save and reopen did not preserve same project and latest revision")
	}
	stranger := p
	stranger.SubjectID = newID()
	call(stranger, "project.open", OpenRequest{ProjectID: created.ProjectID}, 403, nil)
	stranger = p
	stranger.OrganizationID = newID()
	call(stranger, "project.open", OpenRequest{ProjectID: created.ProjectID}, 403, nil)
	var version int64
	change := LifecycleRequest{ProjectID: created.ProjectID, ChangeID: newID(), ExpectedRevisionID: saved.RevisionID, ExpectedLifecycleVersion: &version}
	var deleted, restored, status LifecycleResult
	// A committed save still has durable coordination deliveries pending. The
	// production worker drains them; deletion must remain busy until it does.
	admin = false
	if category == "ai_short_drama" {
		call(p, "project.delete", change, 409, nil)
	} else {
		call(p, "project.delete", change, 403, nil)
	}
	var memberView ListResult
	call(p, "project.list", ListRequest{}, 200, &memberView)
	if len(memberView.Items) != 1 || memberView.Items[0].ProductionFormat != format || !memberView.Items[0].IsOwner || memberView.Items[0].CanDelete != (category == "ai_short_drama") || !memberView.Items[0].CanWrite {
		t.Fatal("ownership granted organization administration")
	}
	admin = true
	call(p, "project.delete", change, 409, nil)
	if err := engine.Deliver(ctx); err != nil {
		t.Fatal("production coordination delivery failed", err)
	}
	call(p, "project.delete", change, 200, &deleted)
	if !deleted.Deleted || deleted.LifecycleVersion != 1 {
		t.Fatal("delete did not persist")
	}
	call(p, "project.lifecycle_status", LifecycleStatusRequest{ProjectID: created.ProjectID, ChangeID: change.ChangeID}, 200, &status)
	if status != deleted {
		t.Fatal("lifecycle receipt changed")
	}
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 403, nil)
	admin = false
	if category == "ai_short_drama" {
		call(p, "project.lifecycle_status", LifecycleStatusRequest{ProjectID: created.ProjectID, ChangeID: change.ChangeID}, 200, &status)
	} else {
		call(p, "project.lifecycle_status", LifecycleStatusRequest{ProjectID: created.ProjectID, ChangeID: change.ChangeID}, 403, nil)
	}
	admin = true
	version = deleted.LifecycleVersion
	change.ChangeID = newID()
	admin = false
	if category != "ai_short_drama" {
		call(p, "project.restore", change, 403, nil)
	}
	admin = true
	call(p, "project.restore", change, 200, &restored)
	if restored.Deleted || restored.LifecycleVersion != 2 {
		t.Fatal("restore did not persist")
	}
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &opened)
	if opened.RevisionID != saved.RevisionID || !strings.Contains(opened.Manifest.Name, "Saved") {
		t.Fatal("restore changed saved content")
	}

	use := UseAssetRequest{ProjectID: created.ProjectID, ExpectedRevisionID: saved.RevisionID, CommitID: newID(), AssetID: asset.ref.AssetID, VersionID: asset.ref.VersionID, Purpose: asset.ref.Purpose}
	var linked Result
	call(p, "project.use_asset", use, 200, &linked)
	var latest OpenResult
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &latest)
	if latest.RevisionID != linked.RevisionID || latest.RevisionID == saved.RevisionID || len(latest.Manifest.AssetRefs) != 1 || latest.Manifest.AssetRefs[0] != asset.ref {
		t.Fatal("asset was not bound to the selected version")
	}
	if format == "" {
		return
	}
	if string(latest.Manifest.Extensions[productionFormatKey]) != `"`+format+`"` {
		t.Fatal("format lost after save")
	}
	use.Target = "file/" + latest.Manifest.EntryDocumentID
	use.AssignUnscoped = true
	use.ExpectedRevisionID = latest.RevisionID
	use.CommitID = newID()
	call(stranger, "project.use_asset", use, 403, nil)
	call(p, "project.use_asset", use, 200, &linked)
	call(p, "project.use_asset", use, 200, &replayed)
	if replayed.RevisionID != linked.RevisionID {
		t.Fatal("assignment replayed twice")
	}
	call(p, "project.commit_status", StatusRequest{ProjectID: created.ProjectID, CommitID: use.CommitID}, 200, &receipt)
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &latest)
	if receipt.State != "committed" || receipt.Result.RevisionID != linked.RevisionID || latest.RevisionID != linked.RevisionID || len(latest.Manifest.AssetRefs) != 1 || latest.Manifest.AssetRefs[0].Target != use.Target {
		t.Fatal("assignment not atomic")
	}
	use.ExpectedRevisionID, use.CommitID = latest.RevisionID, newID()
	call(p, "project.use_asset", use, 400, nil)
	use.AssignUnscoped = false
	use.Target = "material/missing/night"
	use.CommitID = newID()
	call(p, "project.use_asset", use, 400, nil)
	call(p, "project.open", OpenRequest{ProjectID: created.ProjectID}, 200, &latest)
	if latest.RevisionID != linked.RevisionID {
		t.Fatal("invalid request changed head")
	}
}

type desktopAsset struct {
	integrationAssets
	ref AssetRef
}

func (a desktopAsset) References(_ context.Context, _ Principal, ref AssetRef) ([]ContentRef, error) {
	ref.Target = ""
	if ref != a.ref {
		return nil, ErrNotFound
	}
	return nil, nil
}

func (a desktopAsset) Resolve(_ context.Context, _ Principal, ref AssetRef) (AssetResolution, error) {
	ref.Target = ""
	if ref != a.ref {
		return AssetResolution{}, ErrNotFound
	}
	return AssetResolution{Grants: []coordination.Grant{{ResourceID: ref.AssetID}}}, nil
}
