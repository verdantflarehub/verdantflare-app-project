//go:build integration

package project

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

// Runs only against disposable 5090 databases. Artifact and World are controlled
// in-memory clients; this is not a real Artifact/World transport acceptance test.
func setupPublicationIntegration(t *testing.T) (publicationFixture, *integrationArtifact, *publicationAssets, func() *Service) {
	t.Helper()
	return setupPublicationSource(t, newPublicationFixture(t))
}

func setupPublicationSource(t *testing.T, f publicationFixture) (publicationFixture, *integrationArtifact, *publicationAssets, func() *Service) {
	t.Helper()
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := context.Background()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal("fresh schema failed")
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal("fresh gate failed")
	}
	f.root["overview"] = strings.Repeat("synthetic ", 125000)
	data := publicationJSON(t, f.root)
	if len(data) <= 1<<20 || len(data) >= MaxManifestBytes {
		t.Fatal("fixture did not cross public inline limit")
	}
	if err := ValidateDramaContent(data, f.source.Manifest); err != nil {
		t.Fatal("large source schema invalid")
	}
	f.data[f.source.Manifest.Files[0].Content] = data
	f.data[f.source.ManifestRef] = publicationJSON(t, f.source.Manifest)
	content := &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: f.data}
	for _, file := range f.source.Manifest.Files {
		mime := "application/json"
		if file.ID == f.source.Manifest.EntryDocumentID || file.Role == "script" {
			mime = "text/markdown"
		}
		content.versions[file.Content] = ContentVersion{ContentRef: file.Content, OrganizationID: f.principal.OrganizationID, Source: Source{Kind: "user_edit", ProjectID: f.source.ProjectID}, MIME: mime}
	}
	// Seed one immutable historical revision; all new work uses real Commit,
	// coordination, CAS, retention planning and recovery against this database.
	if _, err := db.Exec(ctx, "INSERT INTO studio.projects(project_id,organization_id,owner_id,name,category,status) VALUES($1,$2,$3,$4,$5,'active')", f.source.ProjectID, f.principal.OrganizationID, f.principal.SubjectID, f.source.Manifest.Name, f.source.Manifest.Category); err != nil {
		t.Fatal("seed project failed")
	}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES($1,$2,$3,'owner')", f.principal.OrganizationID, f.source.ProjectID, f.principal.SubjectID); err != nil {
		t.Fatal("seed owner failed")
	}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,'committed','{}',$7)", f.principal.OrganizationID, f.source.ProjectID, id(90), f.principal.SubjectID, strings.Repeat("a", 64), f.source.RevisionID, publicationJSON(t, f.source.Result)); err != nil {
		t.Fatal("seed commit failed")
	}
	if _, err := db.Exec(ctx, "INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7)", f.source.RevisionID, f.principal.OrganizationID, f.source.ProjectID, publicationJSON(t, f.source.ManifestRef), publicationJSON(t, f.source.Manifest), f.principal.SubjectID, id(90)); err != nil {
		t.Fatal("seed revision failed")
	}
	if _, err := db.Exec(ctx, "UPDATE studio.projects SET head_revision_id=$1 WHERE project_id=$2", f.source.RevisionID, f.source.ProjectID); err != nil {
		t.Fatal("seed head failed")
	}
	assets := &publicationAssets{receipt: f.receipt}
	newService := func() *Service {
		t.Helper()
		store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
		if err != nil {
			t.Fatal("coordination construction failed")
		}
		engine := &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}}
		s, err := NewService(ctx, db, content, assets, engine)
		if err != nil {
			t.Fatal("service construction failed")
		}
		return s
	}
	return f, content, assets, newService
}

func TestPublicationLargeDocumentRestartAndAssociationRecovery(t *testing.T) {
	ctx := context.Background()
	f, content, assets, newService := setupPublicationIntegration(t)
	s := newService()
	db := s.db
	if _, err := s.checkContents(ctx, f.principal, f.source.Manifest, f.source.RevisionID); err != nil {
		t.Fatalf("source content fixture invalid: %s", publicationErrorLabel(err))
	}
	r := PublicationPrepareRequest{ProjectID: f.source.ProjectID, OriginRevisionID: f.source.RevisionID, CandidateKey: f.locator.CandidateKey, CommitID: f.request.CommitID, PrepareCommitID: id(40)}
	content.fail = true
	preparing, err := s.PublicationPrepare(ctx, f.principal, r)
	if err != nil || preparing.State != "preparing" {
		t.Fatalf("large preparation was not durably pending: state=%q error=%s", preparing.State, publicationErrorLabel(err))
	}
	before, err := loadCommit(ctx, db, f.principal.OrganizationID, r.ProjectID, r.PrepareCommitID)
	if err != nil || len(before.Plan.Writes) != 1 || len(before.Plan.Writes[0].Text) <= 1<<20 {
		t.Fatal("large original write was not persisted")
	}
	writeID := before.Plan.Writes[0].WriteID
	content.fail = false
	s = newService()
	if err = s.RecoverOnce(ctx); err != nil {
		t.Fatalf("restart could not recover large domain document: %s", publicationErrorLabel(err))
	}
	prepared, err := s.PublicationPrepare(ctx, f.principal, r)
	if err != nil || prepared.State != "committed" || prepared.Result == nil || prepared.RequestHash != preparing.RequestHash {
		t.Fatalf("same preparation did not recover original result: state=%q error=%s", prepared.State, publicationErrorLabel(err))
	}
	after, err := loadCommit(ctx, db, f.principal.OrganizationID, r.ProjectID, r.PrepareCommitID)
	if err != nil || after.Plan.Writes[0].WriteID != writeID {
		t.Fatal("restart replaced original Artifact write intent")
	}
	read, err := s.publicationDocument(ctx, f.principal, r.ProjectID, prepared.Result.RevisionID)
	if err != nil {
		t.Fatal("prepared document unreadable")
	}
	candidate, err := read.candidate(r.CandidateKey)
	request, requestErr := publicationRegistration(candidate, r.ProjectID, r.CommitID)
	if err != nil || requestErr != nil || request.SourceRevisionID != f.source.RevisionID || !contentEqual(request, f.request) {
		t.Fatal("prepared request changed original fixed source")
	}
	association := PublicationAssociateRequest{PublicationReceiptRequest: f.locator, ExpectedRevisionID: prepared.Result.RevisionID, AssociationCommitID: id(41)}
	association.PreparedRevisionID = prepared.Result.RevisionID
	wire := newEntryWire(t, s)
	wire.dropNext.Store(true)
	if _, err := wire.call(f.principal, "project.publication_associate", association, false, nil); err == nil || wire.dropStatus.Load() != 200 {
		t.Fatal("association response was not lost after successful persistence")
	}
	result, err := s.Status(ctx, f.principal, association.ProjectID, association.AssociationCommitID)
	if err != nil || result.State != "committed" || result.Result == nil {
		t.Fatalf("association failed: state=%q error=%s", result.State, publicationErrorLabel(err))
	}
	assets.err = ErrDependency
	calls := assets.calls
	s = newService()
	wire = newEntryWire(t, s)
	var retry CommitStatus
	status, err := wire.call(f.principal, "project.publication_associate", association, false, &retry)
	if err != nil || status != 200 || retry.State != "committed" || retry.Result == nil || retry.Result.RevisionID != result.Result.RevisionID || retry.RequestHash != result.RequestHash || assets.calls != calls {
		t.Fatal("completed association could not recover while World was offline")
	}
	foreign := association
	foreign.VersionID = id(999)
	if _, err = s.PublicationAssociate(ctx, f.principal, foreign); !errors.Is(err, ErrIdempotency) {
		t.Fatal("same association ID accepted another asset version")
	}
	stranger := f.principal
	stranger.SubjectID = id(999)
	if _, err = s.PublicationAssociate(ctx, stranger, association); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign actor recovered association")
	}
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM studio.project_revisions WHERE project_id=$1", r.ProjectID).Scan(&count); err != nil || count != 3 {
		t.Fatal("retry duplicated a project revision")
	}
}

func publicationErrorLabel(err error) string {
	if err == nil {
		return "none"
	}
	for _, known := range []error{ErrInvalid, ErrForbidden, ErrNotFound, ErrDependency, ErrNotReady, ErrIdempotency, ErrConflict, coordination.ErrFenced} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "other_error"
}

func TestDeliveryImportRecoversWithSingleNewFile(t *testing.T) {
	ctx := t.Context()
	f, content, _, newService := setupPublicationIntegration(t)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	request := deliveryImport{ProjectID: f.source.ProjectID, Revision: f.source.RevisionID, Commit: newID(), Filename: "剪辑工程.xml", Kind: "edit", SHA256: strings.Repeat("e", 64), Ref: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}
	content.versions[request.Ref] = ContentVersion{SchemaVersion: 2, ContentRef: request.Ref, Size: 10, MIME: "application/xml", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: request.SHA256, Source: Source{ProjectID: request.ProjectID, Kind: "user_import"}}
	first, err := newService().importDelivery(ctx, p, request)
	if err != nil {
		t.Fatal(err)
	}
	svc := newService()
	repeated, err := svc.importDelivery(ctx, p, request)
	if err != nil || repeated.RevisionID != first.RevisionID {
		t.Fatal("lost receipt did not recover", err)
	}
	doc, err := svc.publicationDocument(ctx, p, request.ProjectID, first.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	m := doc.Opened.Manifest
	if doc.Opened.ParentRevisionID != request.Revision || len(m.Files) != len(f.source.Manifest.Files)+1 || !contentEqual(m.Selections, f.source.Manifest.Selections) {
		t.Fatal("unrelated inventory changed")
	}
	file := m.Files[len(m.Files)-1]
	entries := listOf(objectOf(doc.Root["ai_short_drama"])["deliverables"])
	if len(entries) == 0 || file.Content != request.Ref {
		t.Fatal("delivery missing")
	}
	output := objectOf(entries[len(entries)-1])
	ids := listOf(output["file_ids"])
	if len(ids) != 1 || ids[0] != file.ID || output["review"] != nil || output["delivery_record_file_ids"] != nil {
		t.Fatal("invalid import projection")
	}
	request.Filename = "changed.xml"
	if _, err = svc.importDelivery(ctx, p, request); !errors.Is(err, ErrIdempotency) {
		t.Fatal("reused operation accepted", err)
	}
}

func TestManuscriptSaveRecoveryAndStaleEdit(t *testing.T) {
	ctx := t.Context()
	fixture, file, req := manuscriptFixture(t)
	f, content, _, restart := setupPublicationSource(t, fixture)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	result, err := restart().dashboardDramaEdit(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	status, err := restart().Status(ctx, p, req.ProjectID, req.CommitID)
	hash, _ := digest(req)
	if err != nil || status.State != "committed" || status.Result == nil || status.Result.RevisionID != result.RevisionID || status.RequestHash != hash {
		t.Fatal("wrong edit receipt")
	}
	again, err := restart().dashboardDramaEdit(ctx, p, req)
	if err != nil || again.RevisionID != result.RevisionID {
		t.Fatal("retry did not preserve original edit")
	}
	doc, err := restart().publicationDocument(ctx, p, req.ProjectID, result.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := req.Changes.Text.manuscriptFile(doc)
	if err != nil || updated.ID != file.ID || updated.Content == file.Content || string(content.bytes[updated.Content]) != req.Changes.Text.Text || string(content.bytes[file.Content]) != "日出。" {
		t.Fatal("incorrect fixed source or changed history")
	}
	req.CommitID = newID()
	req.Changes.Text.Text = "旧稿覆盖"
	if _, err = restart().dashboardDramaEdit(ctx, p, req); !errors.Is(err, ErrConflict) {
		t.Fatal("stale edit must conflict", err)
	}
}

func TestDashboardScoreSaveAndRecovery(t *testing.T) {
	ctx := t.Context()
	f, _, _, restart := setupPublicationIntegration(t)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	request := dramaEditRequest{CommitID: newID(), ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID}
	request.Changes.Text = dramaTextEdit{Kind: "score", Key: "score_" + strings.ReplaceAll(request.CommitID, "-", ""), Text: "归来"}
	created, err := restart().dashboardDramaEdit(ctx, p, request)
	if err != nil {
		t.Fatal(err)
	}
	again, err := restart().dashboardDramaEdit(ctx, p, request)
	if err != nil || again.RevisionID != created.RevisionID {
		t.Fatal("retry created another score", err)
	}
	doc, err := restart().publicationDocument(ctx, p, request.ProjectID, created.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	g := uniqueDramaObject(objectOf(doc.Root["ai_short_drama"])["globals"], request.Changes.Text.Key)
	if str(g["kind"]) != "music" || str(g["name"]) != "归来" || g["music_source"] != nil || len(listOf(g["file_ids"])) != 0 {
		t.Fatal("score readback")
	}
}

func TestDashboardLookSaveAndRecovery(t *testing.T) {
	ctx := t.Context()
	fixture := newPublicationFixture(t)
	drama := objectOf(fixture.root["ai_short_drama"])
	drama["globals"] = append(listOf(drama["globals"]), contentObject{"key": "lead", "name": "主角", "kind": "character", "description": "小传", "states": []any{contentObject{"key": "young", "name": "11岁", "marks": []any{}, "definition_refs": []any{}}}})
	f, _, _, restart := setupPublicationSource(t, fixture)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	revision := f.source.RevisionID
	first := newID()
	key := "look_" + strings.ReplaceAll(first, "-", "")
	for i, edit := range []dramaTextEdit{
		{Kind: "new_look", Key: "lead", Text: "22岁"},
		{Kind: "look_note", Key: "lead", State: key, Text: "短发"},
		{Kind: "state_mark", Key: "lead", State: key, Mark: "look_note", Text: "长发"},
	} {
		req := dramaEditRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: revision, CommitID: newID()}
		if i == 0 {
			req.CommitID = first
		}
		req.Changes.Text = edit
		result, err := restart().dashboardDramaEdit(ctx, p, req)
		if err != nil {
			t.Fatal(i, err)
		}
		again, err := restart().dashboardDramaEdit(ctx, p, req)
		if err != nil || result.RevisionID != again.RevisionID {
			t.Fatal("receipt mismatch", i, err)
		}
		revision = result.RevisionID
	}
	doc, err := restart().publicationDocument(ctx, p, f.source.ProjectID, revision)
	if err != nil {
		t.Fatal(err)
	}
	person := uniqueDramaObject(objectOf(doc.Root["ai_short_drama"])["globals"], "lead")
	adult := uniqueDramaObject(person["states"], key)
	if len(listOf(person["states"])) != 2 || person["description"] != "小传" || adult["name"] != "22岁" ||
		len(listOf(uniqueDramaObject(person["states"], "young")["marks"])) != 0 ||
		uniqueDramaObject(adult["marks"], "look_note")["description"] != "长发" {
		t.Fatal("look save touched another object")
	}
}

func (a *integrationArtifact) ResolveDeliveryMedia(_ context.Context, p Principal, pid, id string) (ContentVersion, error) {
	for ref, v := range a.versions {
		if "vfa1_"+ref.VersionID == id && v.Source.ProjectID == pid && v.OrganizationID == p.OrganizationID {
			return v, nil
		}
	}
	return ContentVersion{}, ErrNotFound
}
func TestDeliveryImportFixedMedia(t *testing.T) {
	ctx := t.Context()
	f, content, _, restart := setupPublicationIntegration(t)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	r := deliveryImport{ProjectID: f.source.ProjectID, Revision: f.source.RevisionID, Commit: newID(), Filename: "frame.png", Kind: "other", SHA256: strings.Repeat("a", 64), MediaID: "vfa1_" + ref.VersionID}
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: 12, MIME: "image/png", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: r.SHA256, Source: Source{ProjectID: r.ProjectID, Kind: "user_import"}}
	svc := restart()
	raw := publicationJSON(t, map[string]string{"project_id": r.ProjectID, "commit_id": r.Commit, "expected_revision_id": r.Revision, "artifact_id": r.MediaID, "kind": r.Kind, "filename": r.Filename, "sha256": r.SHA256})
	token := strings.Repeat("p", 32)
	handler, err := svc.HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	post := func(origin string, body []byte, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/internal/v1/project/delivery_import", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Organization-Id", p.OrganizationID)
		req.Header.Set("X-User-Id", p.SubjectID)
		req.Header.Set("X-Request-Id", p.RequestID)
		req.Header.Set("X-Review-Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatal("fixed request", resp.Code, want)
		}
	}
	post("agent", raw, 403)
	bad := r
	bad.Ref = ref
	post("human_interactive", publicationJSON(t, bad), 400)
	if _, err := svc.importDelivery(ctx, p, bad); !errors.Is(err, ErrInvalid) {
		t.Fatal("mixed", err)
	}
	other := v
	other.CreatedBy = newID()
	content.versions[ref] = other
	if _, err := svc.importDelivery(ctx, p, r); !errors.Is(err, ErrForbidden) {
		t.Fatal("owner", err)
	}
	content.versions[ref] = v
	post("human_interactive", raw, 200)
	first, err := svc.importDelivery(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	if again, e := restart().importDelivery(ctx, p, r); e != nil || again.RevisionID != first.RevisionID {
		t.Fatal("recovery", e)
	}
	r.Filename = "renamed.png"
	r.Commit = newID()
	if _, err = svc.importDelivery(ctx, p, r); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision")
	}
	r.Revision = first.RevisionID
	r.Commit = newID()
	second, err := svc.importDelivery(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := svc.publicationDocument(ctx, p, r.ProjectID, second.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, file := range doc.Opened.Manifest.Files {
		if file.Content == ref {
			matches++
		}
	}
	if matches != 2 || content.versions[ref] != v {
		t.Fatal("original changed", matches)
	}
	restored, err := svc.Commit(ctx, p, CommitRequest{ProjectID: r.ProjectID, CommitID: newID(), ExpectedRevisionID: second.RevisionID, Manifest: &f.source.Manifest})
	if err != nil {
		t.Fatal("detach", err)
	}
	for _, file := range restored.Manifest.Files {
		if file.Content == ref {
			t.Fatal("still attached")
		}
	}
	history, err := svc.publicationDocument(ctx, p, r.ProjectID, first.RevisionID)
	if err != nil || content.versions[ref] != v || history.Opened.Manifest.Files[len(history.Opened.Manifest.Files)-1].Content != ref {
		t.Fatal("history unavailable", err)
	}
}

// The public request stays fixed-ID only, including replay after a restart.
func TestImageUpdate(t *testing.T) {
	f, content, _, restart := setupPublicationIntegration(t)
	p := f.principal
	ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID,
		Size: 10, MIME: "image/png", SHA256: strings.Repeat("a", 64), Source: Source{ProjectID: f.source.ProjectID, Kind: "task_output", ServiceID: "image", RunID: "face-test"}}
	content.versions[ref] = v
	provenance := `{"kind":"tryon-result-source"}`
	files := []FileUpdate{{Path: "tryon/results/test/image.png", Role: "image", MediaID: "vfa1_" + ref.VersionID, SHA256: v.SHA256},
		{Path: "tryon/results/test/source.json", Role: "provenance", Text: &provenance, MIME: "application/json"}}
	r := CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &files}}
	svc := restart()
	ctx := t.Context()
	files[0].Content = &ref
	if _, err := svc.Commit(ctx, p, r); !errors.Is(err, ErrInvalid) {
		t.Fatal("mixed identity", err)
	}
	files[0].Content = nil
	for _, change := range []func(*ContentVersion){
		func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.SHA256 = strings.Repeat("b", 64) },
		func(v *ContentVersion) { v.Source.ServiceID = "video" }, func(v *ContentVersion) { v.Source.ProjectID = newID() },
		func(v *ContentVersion) { v.MIME = "application/json" }, func(v *ContentVersion) { v.Source.Kind = "user_import" },
	} {
		bad := v
		change(&bad)
		content.versions[ref] = bad
		if _, err := svc.Commit(ctx, p, r); err == nil {
			t.Fatal("wrong receipt accepted")
		}
	}
	content.versions[ref] = v
	decoded, err := decodeCommit(publicationJSON(t, r))
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.Commit(ctx, p, decoded)
	if err != nil {
		t.Fatal(err)
	}
	if (*decoded.Changes.UpsertFiles)[0].Content != nil {
		t.Fatal("incoming request changed")
	}
	second, err := restart().Commit(ctx, p, r)
	if err != nil || first.RevisionID != second.RevisionID {
		t.Fatal("replay", err)
	}
	for _, file := range second.Manifest.Files {
		if file.Path == files[0].Path && file.Content == ref {
			return
		}
	}
	t.Fatal("missing fixed version")
}
