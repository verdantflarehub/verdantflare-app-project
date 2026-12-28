//go:build integration

package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

type bridgeArtifact struct {
	failNextBinary bool
	versions       map[ContentRef]ContentVersion
	bytes          map[ContentRef][]byte
	writeByID      map[string]ContentVersion
}

func newBridgeArtifact() *bridgeArtifact {
	return &bridgeArtifact{
		versions:  map[ContentRef]ContentVersion{},
		bytes:     map[ContentRef][]byte{},
		writeByID: map[string]ContentVersion{},
	}
}

func (a *bridgeArtifact) put(p Principal, projectID, kind, mimeType string, data []byte) ContentVersion {
	sum := sha256.Sum256(data)
	r := ContentRef{StoreID: id(3), ArtifactID: newID(), VersionID: newID()}
	v := ContentVersion{
		SchemaVersion:  2,
		ContentRef:     r,
		OrganizationID: p.OrganizationID,
		SHA256:         hex.EncodeToString(sum[:]),
		Size:           int64(len(data)),
		MIME:           mimeType,
		Source:         Source{Kind: kind, ProjectID: projectID},
		VersionNo:      1,
		CreatedBy:      p.SubjectID,
	}
	a.versions[r] = v
	a.bytes[r] = append([]byte{}, data...)
	return v
}

func (a *bridgeArtifact) Write(_ context.Context, p Principal, projectID string, w TextWrite) (ContentVersion, error) {
	if existing, ok := a.writeByID[w.WriteID]; ok {
		return existing, nil
	}
	v := a.put(p, projectID, "user_edit", w.MIME, []byte(w.Text))
	a.writeByID[w.WriteID] = v
	return v, nil
}

func (a *bridgeArtifact) WriteBytes(_ context.Context, p Principal, projectID string, w BinaryWrite) (ContentVersion, error) {
	if a.failNextBinary {
		a.failNextBinary = false
		return ContentVersion{}, ErrDependency
	}
	if existing, ok := a.writeByID[w.WriteID]; ok {
		return existing, nil
	}
	kind := w.SourceKind
	if kind == "" {
		kind = "user_edit"
	}
	v := a.put(p, projectID, kind, w.MIME, w.Data)
	a.writeByID[w.WriteID] = v
	return v, nil
}

func (a *bridgeArtifact) WriteAssetManifest(context.Context, Principal, string, string, TextWrite) (ContentVersion, error) {
	return ContentVersion{}, ErrForbidden
}

func (a *bridgeArtifact) Metadata(_ context.Context, _ Principal, r ContentRef, _ Access) (ContentVersion, error) {
	v, ok := a.versions[r]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}

func (a *bridgeArtifact) Read(_ context.Context, _ Principal, r ContentRef, _ Access, _ int64) ([]byte, error) {
	b, ok := a.bytes[r]
	if !ok {
		return nil, ErrNotFound
	}
	return b, nil
}

func (a *bridgeArtifact) Retain(context.Context, Principal, RetentionOwner, []ContentRef) error {
	return nil
}

// TestCharacterDramaBridgeEndToEnd covers S1–S5 end-to-end against disposable PostgreSQL:
// source authorization, approval evidence & digest matching, revocation & soft delete,
// stable commit_id retries, stale revision conflicts, and controlled character_import.
func TestCharacterDramaBridgeEndToEnd(t *testing.T) {
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := context.Background()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	engine := &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}}
	content := newBridgeArtifact()
	svc, err := NewService(ctx, db, content, integrationAssets{}, engine)
	if err != nil {
		t.Fatal(err)
	}

	org := id(1)
	u1 := Principal{OrganizationID: org, SubjectID: id(11), RequestID: id(21), ReviewOrigin: "human_interactive"}
	u2 := Principal{OrganizationID: org, SubjectID: id(12), RequestID: id(22), ReviewOrigin: "human_interactive"}
	u3 := Principal{OrganizationID: org, SubjectID: id(13), RequestID: id(23), ReviewOrigin: "human_interactive"}

	// Create character X1 (女刺客) owned by u1.
	x1Create, err := svc.Create(ctx, u1, CreateRequest{CommitID: newID(), Name: "女刺客", Category: "character", EntryPath: "README.md", EntryText: "# 女刺客"})
	if err != nil {
		t.Fatal(err)
	}
	x1Portrait := content.put(u1, x1Create.ProjectID, "user_edit", "image/png", []byte("\x89PNG\r\n\x1a\nx1-v1"))
	x1Files := []FileUpdate{{Path: "portrait.png", Role: "reference", Content: &x1Portrait.ContentRef}}
	x1WithImg, err := svc.Commit(ctx, u1, CommitRequest{ProjectID: x1Create.ProjectID, ExpectedRevisionID: x1Create.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &x1Files}})
	if err != nil {
		t.Fatal(err)
	}
	var x1ImgFileID string
	for _, f := range x1WithImg.Manifest.Files {
		if f.Path == "portrait.png" {
			x1ImgFileID = f.ID
		}
	}
	if x1ImgFileID == "" {
		t.Fatal("missing x1 portrait file id")
	}

	// Unapproved X1 revision must be rejected when selected by drama.
	dramaCreate, err := svc.Create(ctx, u1, CreateRequest{CommitID: newID(), Name: "雨夜渡符", Category: "ai_short_drama", EntryPath: "README.md", EntryText: "# 雨夜渡符"})
	if err != nil {
		t.Fatal(err)
	}
	// Grant u2 viewer on drama, u3 editor on drama (but u3 cannot read X1!).
	if _, err := svc.ChangeMember(ctx, u1, MemberChangeRequest{ProjectID: dramaCreate.ProjectID, SubjectID: u2.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangeMember(ctx, u1, MemberChangeRequest{ProjectID: dramaCreate.ProjectID, SubjectID: u3.SubjectID, ChangeID: newID(), Role: "editor"}); err != nil {
		t.Fatal(err)
	}

	p1Img := content.put(u1, dramaCreate.ProjectID, "user_edit", "image/png", []byte("\x89PNG\r\n\x1a\np1-orig"))
	p1Upsert := []FileUpdate{{Path: "p1/face.png", Role: "reference", Content: &p1Img.ContentRef}}
	dramaWithP1Img, err := svc.Commit(ctx, u1, CommitRequest{ProjectID: dramaCreate.ProjectID, ExpectedRevisionID: dramaCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &p1Upsert}})
	if err != nil {
		t.Fatal(err)
	}
	var p1FileID string
	for _, f := range dramaWithP1Img.Manifest.Files {
		if f.Path == "p1/face.png" {
			p1FileID = f.ID
		}
	}
	initialDramaDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{"key": "assassin", "kind": "character", "name": "女刺客"},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	initDocBytes, _ := json.Marshal(initialDramaDoc)
	initDocText := string(initDocBytes)
	docPlaceholder := newID()
	initFiles := []FileUpdate{{ID: docPlaceholder, Path: "project-content.json", Role: "domain", Text: &initDocText, MIME: "application/json"}}
	initDocs := []DomainDocument{{Type: "project-content", FileID: docPlaceholder}}
	dramaBase, err := svc.DashboardEdit(ctx, u1, CommitRequest{
		ProjectID: dramaCreate.ProjectID, ExpectedRevisionID: dramaWithP1Img.RevisionID, CommitID: newID(),
		Changes: &Changes{UpsertFiles: &initFiles, DomainDocuments: &initDocs},
	})
	if err != nil {
		t.Fatal(err)
	}
	dramaDocFileID := dramaBase.Manifest.DomainDocuments[0].FileID

	editDrama := func(actor Principal, expectedRev, commitID string, doc contentObject) (Result, error) {
		b, _ := json.Marshal(doc)
		txt := string(b)
		files := []FileUpdate{{ID: dramaDocFileID, Path: "project-content.json", Role: "domain", Text: &txt, MIME: "application/json"}}
		return svc.DashboardEdit(ctx, actor, CommitRequest{
			ProjectID: dramaCreate.ProjectID, ExpectedRevisionID: expectedRev, CommitID: commitID,
			Changes: &Changes{UpsertFiles: &files},
		})
	}

	// A04: Unreviewed image in fixed X1 revision can be bound; non-image entry file in X1 is still rejected.
	docNonImage := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key": "assassin", "kind": "character", "name": "女刺客",
					"character_source": contentObject{"project_id": x1Create.ProjectID, "revision_id": x1WithImg.RevisionID, "reference_file_ids": []any{x1Create.Manifest.EntryDocumentID}},
				},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	if _, err := editDrama(u1, dramaBase.RevisionID, newID(), docNonImage); !errors.Is(err, ErrInvalid) {
		t.Fatalf("non-image file in character revision accepted: %v", err)
	}

	docUnapproved := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key": "assassin", "kind": "character", "name": "女刺客",
					"character_source": contentObject{"project_id": x1Create.ProjectID, "revision_id": x1WithImg.RevisionID, "reference_file_ids": []any{x1ImgFileID}},
				},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	dramaBase, err = editDrama(u1, dramaBase.RevisionID, newID(), docUnapproved)
	if err != nil {
		t.Fatalf("A04 unreviewed character image reference rejected: %v", err)
	}

	// Approve X1 via human-interactive CharacterReview.
	basisText := "Mengsk 审定女刺客定妆照 V1"
	x1ApprovedV1, err := svc.CharacterReview(ctx, u1, CharacterReviewRequest{
		ProjectID: x1Create.ProjectID, ExpectedRevisionID: x1WithImg.RevisionID, CommitID: newID(),
		FileIDs: []string{x1ImgFileID}, BasisText: &basisText,
	})
	if err != nil {
		t.Fatalf("CharacterReview failed: %v", err)
	}

	// U3 (cannot read X1) attempting to bind approved X1 -> ErrForbidden.
	docApprovedV1 := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key": "assassin", "kind": "character", "name": "女刺客",
					"character_source": contentObject{"project_id": x1Create.ProjectID, "revision_id": x1ApprovedV1.RevisionID, "reference_file_ids": []any{x1ImgFileID}},
				},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	if _, err := editDrama(u3, dramaBase.RevisionID, newID(), docApprovedV1); !errors.Is(err, ErrForbidden) {
		t.Fatalf("u3 bound unreadable X1: %v", err)
	}
	// U2 (read-only on drama) -> ErrForbidden.
	if _, err := editDrama(u2, dramaBase.RevisionID, newID(), docApprovedV1); !errors.Is(err, ErrForbidden) {
		t.Fatalf("u2 edited read-only drama: %v", err)
	}

	// U1 binds approved X1 V1 with stable commit_id, replays same commit_id, and tries changed content with same commit_id.
	bindCommitID := newID()
	dramaBound, err := editDrama(u1, dramaBase.RevisionID, bindCommitID, docApprovedV1)
	if err != nil {
		t.Fatalf("valid bind failed: %v", err)
	}
	dramaReplay, err := editDrama(u1, dramaBase.RevisionID, bindCommitID, docApprovedV1)
	if err != nil || dramaReplay.RevisionID != dramaBound.RevisionID {
		t.Fatalf("replay did not return same revision: %v", err)
	}
	docDifferent := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{"key": "assassin", "kind": "character", "name": "女刺客改名"},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	if _, err := editDrama(u1, dramaBase.RevisionID, bindCommitID, docDifferent); !errors.Is(err, ErrIdempotency) {
		t.Fatalf("same commit_id with different content was not ErrIdempotency: %v", err)
	}
	// Stale expected_revision_id -> ConflictError.
	if _, err := editDrama(u1, dramaBase.RevisionID, newID(), docApprovedV1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision was not ErrConflict: %v", err)
	}

	// Target drama read context MUST NOT authorize reading X1's image artifact.
	srcAccess := Access{ProjectID: x1Create.ProjectID, RevisionID: x1ApprovedV1.RevisionID}
	dramaAccess := Access{ProjectID: dramaCreate.ProjectID, RevisionID: dramaBound.RevisionID}
	if err := svc.AuthorizeArtifact(ctx, u1, Permission{Action: "read", Version: &x1Portrait, Access: &dramaAccess}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("target drama access granted source artifact read: %v", err)
	}
	if err := svc.AuthorizeArtifact(ctx, u1, Permission{Action: "read", Version: &x1Portrait, Access: &srcAccess}); err != nil {
		t.Fatalf("source access denied for authorized user: %v", err)
	}

	// Soft-delete X1; u1's direct read on source is now forbidden, AND unrelated edits to drama still succeed preserving character_source!
	// Drain the committed reservations as the production recovery worker does.
	if err := svc.RecoverOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var zeroLifecycle int64
	if _, err := svc.ChangeLifecycle(withLifecycleAdmin(ctx, u1), u1, LifecycleRequest{ProjectID: x1Create.ProjectID, ExpectedRevisionID: x1ApprovedV1.RevisionID, ExpectedLifecycleVersion: &zeroLifecycle, ChangeID: newID()}, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.AuthorizeArtifact(ctx, u1, Permission{Action: "read", Version: &x1Portrait, Access: &srcAccess}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("deleted source still allowed artifact read: %v", err)
	}
	docEditOther := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key": "assassin", "kind": "character", "name": "女刺客",
					"character_source": contentObject{"project_id": x1Create.ProjectID, "revision_id": x1ApprovedV1.RevisionID, "reference_file_ids": []any{x1ImgFileID}},
				},
				contentObject{"key": "p1", "kind": "character", "name": "存量人物P1-已更新说明", "file_ids": []any{p1FileID}},
			},
			"episodes": []any{},
		},
	}
	dramaAfterEditOther, err := editDrama(u1, dramaBound.RevisionID, newID(), docEditOther)
	if err != nil {
		t.Fatalf("editing unrelated character failed after source deletion: %v", err)
	}

	// S4: Bootstrap character design from P1 with interrupted import & retry recovery.
	p1CharCreate, err := svc.Create(ctx, u1, CreateRequest{CommitID: newID(), Name: "存量人物P1角色设计", Category: "character", EntryPath: "README.md", EntryText: "# P1"})
	if err != nil {
		t.Fatal(err)
	}
	importCommitID := newID()
	importReq := CharacterImportRequest{
		ProjectID:          p1CharCreate.ProjectID,
		ExpectedRevisionID: p1CharCreate.RevisionID,
		CommitID:           importCommitID,
		SourceProjectID:    dramaCreate.ProjectID,
		SourceRevisionID:   dramaAfterEditOther.RevisionID,
		SourceCharacterKey: "p1",
		SourceFileIDs:      []string{p1FileID},
		CharacterName:      "存量人物P1",
	}
	content.failNextBinary = true
	if _, err := svc.CharacterImport(ctx, u1, importReq); !errors.Is(err, ErrDependency) {
		t.Fatalf("expected transient dependency failure on interrupted import, got %v", err)
	}
	// Retry with same commit_id recovers cleanly.
	var imported Result
	wire := newEntryWire(t, svc)
	code, err := wire.call(u1, "project.character_import", importReq, true, &imported)
	if err != nil || code != 200 || !ValidID(imported.RevisionID) {
		t.Fatalf("MCP import retry failed: %d %v", code, err)
	}
	importedReplay, err := svc.CharacterImport(ctx, u1, importReq)
	if err != nil || importedReplay.RevisionID != imported.RevisionID {
		t.Fatalf("import replay mismatch: %v", err)
	}
	// Verify source drama revision file hash is unchanged.
	openedOldDrama, err := svc.Open(ctx, u1, dramaCreate.ProjectID, dramaAfterEditOther.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	foundOld := false
	for _, f := range openedOldDrama.Manifest.Files {
		if f.ID == p1FileID && f.Content == p1Img.ContentRef {
			foundOld = true
		}
	}
	if !foundOld {
		t.Fatal("source drama revision file reference changed after import")
	}
	// Verify u2 cannot see drama in RequireWrite list.
	u2Writable, err := svc.List(ctx, u2, ListRequest{Category: "ai_short_drama", RequireWrite: true})
	if err != nil || len(u2Writable.Items) != 0 {
		t.Fatalf("u2 saw writable drama: %+v, err=%v", u2Writable.Items, err)
	}
}
