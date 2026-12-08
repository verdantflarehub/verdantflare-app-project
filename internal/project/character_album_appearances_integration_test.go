//go:build integration

package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

type countingBridgeArtifact struct {
	*bridgeArtifact
	readCalls atomic.Int64
}

func (a *countingBridgeArtifact) Read(ctx context.Context, p Principal, r ContentRef, acc Access, max int64) ([]byte, error) {
	a.readCalls.Add(1)
	return a.bridgeArtifact.Read(ctx, p, r, acc, max)
}

func validPNGBytes(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	c := color.RGBA{R: r, G: g, B: b, A: 255}
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setupAlbumIntegration(t *testing.T) (*Service, *countingBridgeArtifact) {
	t.Helper()
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := context.Background()
	db := testdb.New(t)
	var dbName string
	if err := db.QueryRow(ctx, `SELECT current_database()`).Scan(&dbName); err != nil {
		t.Fatal(err)
	}
	t.Logf("disposable_test_db=%s", dbName)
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
	art := &countingBridgeArtifact{bridgeArtifact: newBridgeArtifact()}
	svc, err := NewService(ctx, db, art, integrationAssets{}, engine)
	if err != nil {
		t.Fatal(err)
	}
	return svc, art
}

func findProjectContentFileID(m Manifest) string {
	for _, d := range m.DomainDocuments {
		if d.Type == "project-content" {
			return d.FileID
		}
	}
	return ""
}

func commitProjectContent(t *testing.T, svc *Service, p Principal, projectID, expectedRev string, prev Manifest, doc contentObject) Result {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	existing := findProjectContentFileID(prev)
	changes := &Changes{}
	if existing != "" {
		files := []FileUpdate{{ID: existing, Path: "project-content.json", Role: "domain", Text: &text, MIME: "application/json"}}
		changes.UpsertFiles = &files
	} else {
		fid := newID()
		files := []FileUpdate{{ID: fid, Path: "project-content.json", Role: "domain", Text: &text, MIME: "application/json"}}
		docs := append(append([]DomainDocument{}, prev.DomainDocuments...), DomainDocument{Type: "project-content", FileID: fid})
		changes.UpsertFiles = &files
		changes.DomainDocuments = &docs
	}
	res, err := svc.DashboardEdit(context.Background(), p, CommitRequest{
		ProjectID:          projectID,
		ExpectedRevisionID: expectedRev,
		CommitID:           newID(),
		Changes:            changes,
	})
	if err != nil {
		t.Fatalf("commit project-content failed: %v", err)
	}
	return res
}

func tryCommitProjectContent(svc *Service, p Principal, projectID, expectedRev string, prev Manifest, doc contentObject) (Result, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return Result{}, err
	}
	text := string(raw)
	existing := findProjectContentFileID(prev)
	changes := &Changes{}
	if existing != "" {
		files := []FileUpdate{{ID: existing, Path: "project-content.json", Role: "domain", Text: &text, MIME: "application/json"}}
		changes.UpsertFiles = &files
	} else {
		fid := newID()
		files := []FileUpdate{{ID: fid, Path: "project-content.json", Role: "domain", Text: &text, MIME: "application/json"}}
		docs := append(append([]DomainDocument{}, prev.DomainDocuments...), DomainDocument{Type: "project-content", FileID: fid})
		changes.UpsertFiles = &files
		changes.DomainDocuments = &docs
	}
	return svc.DashboardEdit(context.Background(), p, CommitRequest{
		ProjectID:          projectID,
		ExpectedRevisionID: expectedRev,
		CommitID:           newID(),
		Changes:            changes,
	})
}

func doJSONPost(t *testing.T, h http.Handler, token string, p Principal, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Organization-Id", p.OrganizationID)
	req.Header.Set("X-User-Id", p.SubjectID)
	req.Header.Set("X-Request-Id", newID())
	if p.ReviewOrigin != "" {
		req.Header.Set("X-Review-Origin", p.ReviewOrigin)
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// TestMVCastWriteValidationAndPreservationIntegration covers S2 groups 1-5 and MCP/Dashboard cast[] preservation.
func TestMVCastWriteValidationAndPreservationIntegration(t *testing.T) {
	svc, art := setupAlbumIntegration(t)
	ctx := context.Background()
	org := id(1)
	uOwner := Principal{OrganizationID: org, SubjectID: id(11), RequestID: id(21), ReviewOrigin: "human_interactive"}
	uEditor := Principal{OrganizationID: org, SubjectID: id(12), RequestID: id(22), ReviewOrigin: "human_interactive"}

	// Create character project with 2 images (img1 approved, img2 unapproved).
	charCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "晴子 v2 · 角色设计", Category: "character", EntryPath: "README.md", EntryText: "# 晴子 v2"})
	if err != nil {
		t.Fatal(err)
	}
	img1Ref := art.put(uOwner, charCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 200, 100, 80))
	img2Ref := art.put(uOwner, charCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 80, 100, 200))
	upFiles := []FileUpdate{
		{Path: "references/approved.png", Role: "reference", Content: &img1Ref.ContentRef},
		{Path: "references/unapproved.png", Role: "reference", Content: &img2Ref.ContentRef},
	}
	charWithImgs, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: charCreate.ProjectID, ExpectedRevisionID: charCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &upFiles}})
	if err != nil {
		t.Fatal(err)
	}
	var approvedFileID, unapprovedFileID string
	for _, f := range charWithImgs.Manifest.Files {
		switch f.Path {
		case "references/approved.png":
			approvedFileID = f.ID
		case "references/unapproved.png":
			unapprovedFileID = f.ID
		}
	}
	basis := "Approved portrait for MV."
	charApproved, err := svc.CharacterReview(ctx, uOwner, CharacterReviewRequest{
		ProjectID:          charCreate.ProjectID,
		ExpectedRevisionID: charWithImgs.RevisionID,
		CommitID:           newID(),
		FileIDs:            []string{approvedFileID},
		BasisText:          &basis,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Non-character project for S2(1) wrong category check.
	nonCharCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "非角色项目", Category: "video", EntryPath: "README.md", EntryText: "# 非角色"})
	if err != nil {
		t.Fatal(err)
	}

	// Music project owned by uOwner, uEditor is editor.
	mvCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "测试 MV 项目", Category: "music", EntryPath: "README.md", EntryText: "# 测试 MV"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mvCreate.ProjectID, SubjectID: uEditor.SubjectID, ChangeID: newID(), Role: "editor"}); err != nil {
		t.Fatal(err)
	}

	// S2(1): Reject unreadable character source (uEditor has no access to charCreate yet).
	mvDocForSource := func(src contentObject) contentObject {
		return contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "music",
			"music": contentObject{
				"mvs": []any{
					contentObject{
						"key":   "mv_main",
						"title": "主 MV",
						"cast": []any{
							contentObject{
								"key":              "haruko",
								"name":             "晴子",
								"role":             "lead",
								"character_source": src,
							},
						},
					},
				},
			},
		}
	}
	validSrc := contentObject{
		"project_id":         charCreate.ProjectID,
		"revision_id":        charApproved.RevisionID,
		"reference_file_ids": []any{approvedFileID},
	}
	if _, err := tryCommitProjectContent(svc, uEditor, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, mvDocForSource(validSrc)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("S2(1) unreadable source expected ErrForbidden, got %v", err)
	}

	// S2(1): Reject non-character source project.
	wrongCatSrc := contentObject{
		"project_id":         nonCharCreate.ProjectID,
		"revision_id":        nonCharCreate.RevisionID,
		"reference_file_ids": []any{nonCharCreate.Manifest.Files[0].ID},
	}
	if _, err := tryCommitProjectContent(svc, uOwner, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, mvDocForSource(wrongCatSrc)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(1) non-character source expected ErrInvalid, got %v", err)
	}

	// S2(1) / A04: Unreviewed image reference file in fixed character revision is accepted; non-image file is still rejected.
	nonImageSrc := contentObject{
		"project_id":         charCreate.ProjectID,
		"revision_id":        charWithImgs.RevisionID,
		"reference_file_ids": []any{charCreate.Manifest.EntryDocumentID},
	}
	if _, err := tryCommitProjectContent(svc, uOwner, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, mvDocForSource(nonImageSrc)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(1) non-image reference file expected ErrInvalid, got %v", err)
	}
	mvUnreviewedProj, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "测试 MV 无审定参考绑定", Category: "music", EntryPath: "README.md", EntryText: "# A04"})
	if err != nil {
		t.Fatal(err)
	}
	unreviewedSrc := contentObject{
		"project_id":         charCreate.ProjectID,
		"revision_id":        charWithImgs.RevisionID,
		"reference_file_ids": []any{unapprovedFileID},
	}
	if _, err := tryCommitProjectContent(svc, uOwner, mvUnreviewedProj.ProjectID, mvUnreviewedProj.RevisionID, mvUnreviewedProj.Manifest, mvDocForSource(unreviewedSrc)); err != nil {
		t.Fatalf("S2(1) A04 unreviewed image reference expected success, got %v", err)
	}

	// S2(1): Reject reference file not in target revision.
	missingRefSrc := contentObject{
		"project_id":         charCreate.ProjectID,
		"revision_id":        charApproved.RevisionID,
		"reference_file_ids": []any{newID()},
	}
	if _, err := tryCommitProjectContent(svc, uOwner, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, mvDocForSource(missingRefSrc)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(1) missing reference file expected ErrInvalid, got %v", err)
	}

	// S2(2): No-production music doc with invalid cast[] is rejected; valid cast[] succeeds.
	badRoleDoc := mvDocForSource(validSrc)
	objectOf(listOf(objectOf(listOf(objectOf(badRoleDoc["music"])["mvs"])[0])["cast"])[0])["role"] = "guest"
	if _, err := tryCommitProjectContent(svc, uOwner, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, badRoleDoc); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(2) invalid cast without production expected ErrInvalid, got %v", err)
	}

	// Grant uEditor reader on charCreate, bind valid cast without production.
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: charCreate.ProjectID, SubjectID: uEditor.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}
	mvBound := commitProjectContent(t, svc, uEditor, mvCreate.ProjectID, mvCreate.RevisionID, mvCreate.Manifest, mvDocForSource(validSrc))

	// S2(3) Sample A: Unchanged binding with read permission retained, edit MV title -> succeeds.
	docSampleA := mvDocForSource(validSrc)
	objectOf(listOf(objectOf(docSampleA["music"])["mvs"])[0])["title"] = "主 MV · 样本A改标题"
	mvAfterA := commitProjectContent(t, svc, uEditor, mvCreate.ProjectID, mvBound.RevisionID, mvBound.Manifest, docSampleA)

	// S2(3) Sample B: Revoke uEditor's read permission on character project, keep binding unchanged, edit MV title -> succeeds and preserves cast field-for-field!
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: charCreate.ProjectID, SubjectID: uEditor.SubjectID, ChangeID: newID(), Role: "none"}); err != nil {
		t.Fatal(err)
	}
	docSampleB := mvDocForSource(validSrc)
	objectOf(listOf(objectOf(docSampleB["music"])["mvs"])[0])["title"] = "主 MV · 样本B撤权后改标题"
	mvAfterB := commitProjectContent(t, svc, uEditor, mvCreate.ProjectID, mvAfterA.RevisionID, mvAfterA.Manifest, docSampleB)
	readB, ok, err := svc.readProjectContentDoc(ctx, uEditor, mvAfterB.Manifest, mvAfterB.RevisionID)
	if err != nil || !ok {
		t.Fatalf("S2(3) Sample B readback failed: ok=%v err=%v", ok, err)
	}
	wantCast := listOf(objectOf(listOf(objectOf(docSampleB["music"])["mvs"])[0])["cast"])
	gotCastB := listOf(objectOf(listOf(objectOf(readB["music"])["mvs"])[0])["cast"])
	if !contentEqual(wantCast, gotCastB) {
		t.Fatalf("S2(3) Sample B cast altered: got=%v want=%v", gotCastB, wantCast)
	}
	// Contrast: attempting to add a new cast binding to the revoked character by uEditor MUST fail with ErrForbidden.
	docNewRevoked := mvDocForSource(validSrc)
	mv0 := objectOf(listOf(objectOf(docNewRevoked["music"])["mvs"])[0])
	mv0["cast"] = append(listOf(mv0["cast"]), contentObject{"key": "haruko_new", "name": "新增绑定", "role": "cameo", "character_source": validSrc})
	if _, err := tryCommitProjectContent(svc, uEditor, mvCreate.ProjectID, mvAfterB.RevisionID, mvAfterB.Manifest, docNewRevoked); !errors.Is(err, ErrForbidden) {
		t.Fatalf("S2(3) contrast new binding after revocation expected ErrForbidden, got %v", err)
	}

	// S2(4): DashboardEdit (/internal/v1/project/edit) and MCP project.commit preserve cast[] field-for-field.
	token := strings.Repeat("k", 32)
	httpH, err := svc.HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	mcpH, err := svc.MCPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	docDashEdit := mvDocForSource(validSrc)
	objectOf(listOf(objectOf(docDashEdit["music"])["mvs"])[0])["title"] = "主 MV · DashboardEdit 改标题"
	rawDash, _ := json.Marshal(docDashEdit)
	textDash := string(rawDash)
	docFID := findProjectContentFileID(mvAfterB.Manifest)
	dashReq := CommitRequest{
		ProjectID:          mvCreate.ProjectID,
		ExpectedRevisionID: mvAfterB.RevisionID,
		CommitID:           newID(),
		Changes: &Changes{
			UpsertFiles: &[]FileUpdate{{ID: docFID, Path: "project-content.json", Role: "domain", Text: &textDash, MIME: "application/json"}},
		},
	}
	dashResp := doJSONPost(t, httpH, token, uOwner, "/internal/v1/project/edit", dashReq)
	if dashResp.Code != http.StatusOK {
		t.Fatalf("S2(4) DashboardEdit failed: status=%d body=%s", dashResp.Code, dashResp.Body.String())
	}
	var dashRes Result
	if err := json.Unmarshal(dashResp.Body.Bytes(), &dashRes); err != nil {
		t.Fatal(err)
	}
	readDash, ok, err := svc.readProjectContentDoc(ctx, uOwner, dashRes.Manifest, dashRes.RevisionID)
	if err != nil || !ok || !contentEqual(wantCast, listOf(objectOf(listOf(objectOf(readDash["music"])["mvs"])[0])["cast"])) {
		t.Fatalf("S2(4) DashboardEdit did not preserve cast[]: ok=%v err=%v", ok, err)
	}

	// MCP project.commit preservation regression.
	docMCPEdit := mvDocForSource(validSrc)
	objectOf(listOf(objectOf(docMCPEdit["music"])["mvs"])[0])["title"] = "主 MV · MCP Commit 改标题"
	rawMCP, _ := json.Marshal(docMCPEdit)
	textMCP := string(rawMCP)
	mcpArgs := CommitRequest{
		ProjectID:          mvCreate.ProjectID,
		ExpectedRevisionID: dashRes.RevisionID,
		CommitID:           newID(),
		Changes: &Changes{
			UpsertFiles: &[]FileUpdate{{ID: docFID, Path: "project-content.json", Role: "domain", Text: &textMCP, MIME: "application/json"}},
		},
	}
	mcpRPC := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": "project.commit", "arguments": mcpArgs},
	}
	mcpResp := doJSONPost(t, mcpH, token, uOwner, "/mcp", mcpRPC)
	if mcpResp.Code != http.StatusOK {
		t.Fatalf("S2(4) MCP project.commit failed: status=%d body=%s", mcpResp.Code, mcpResp.Body.String())
	}
	var mcpEnv struct {
		Result struct {
			IsError           bool   `json:"isError"`
			StructuredContent Result `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(mcpResp.Body.Bytes(), &mcpEnv); err != nil || mcpEnv.Result.IsError {
		t.Fatalf("S2(4) MCP project.commit error: err=%v body=%s", err, mcpResp.Body.String())
	}
	readMCP, ok, err := svc.readProjectContentDoc(ctx, uOwner, mcpEnv.Result.StructuredContent.Manifest, mcpEnv.Result.StructuredContent.RevisionID)
	if err != nil || !ok || !contentEqual(wantCast, listOf(objectOf(listOf(objectOf(readMCP["music"])["mvs"])[0])["cast"])) {
		t.Fatalf("S2(4) MCP project.commit did not preserve cast[]: ok=%v err=%v", ok, err)
	}

	// S2(5): Album 99-image limit (99 succeeds, 100 rejected with explicit 99 message, general reference_file_ids >99 succeeds).
	albumChar, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "写真上限测试角色", Category: "character", EntryPath: "README.md", EntryText: "# 角色"})
	if err != nil {
		t.Fatal(err)
	}
	up105 := make([]FileUpdate, 0, 105)
	for i := 0; i < 105; i++ {
		ref := art.put(uOwner, albumChar.ProjectID, "user_edit", "image/png", validPNGBytes(t, uint8(i), 120, 180))
		up105 = append(up105, FileUpdate{Path: fmt.Sprintf("extensions/alb/%03d.png", i+1), Role: "output", Content: &ref.ContentRef})
	}
	albumWithFiles, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: albumChar.ProjectID, ExpectedRevisionID: albumChar.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &up105}})
	if err != nil {
		t.Fatal(err)
	}
	var allImgIDs []any
	for _, f := range albumWithFiles.Manifest.Files {
		if strings.HasPrefix(f.Path, "extensions/alb/") {
			allImgIDs = append(allImgIDs, f.ID)
		}
	}
	makeAlbumDoc := func(resultCount, refCount int) contentObject {
		ext := contentObject{
			"key":             "alb_001",
			"title":           "测试写真集",
			"image_file_id":   allImgIDs[0],
			"result_file_ids": allImgIDs[:resultCount],
		}
		if refCount > 0 {
			ext["reference_file_ids"] = allImgIDs[:refCount]
		}
		return contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "character",
			"character": contentObject{
				"name":       "写真上限测试角色",
				"extensions": []any{ext},
			},
		}
	}
	// 100 result images -> rejected with explicit 99 message.
	if _, err := tryCommitProjectContent(svc, uOwner, albumChar.ProjectID, albumWithFiles.RevisionID, albumWithFiles.Manifest, makeAlbumDoc(100, 0)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(5) 100-image album expected ErrInvalid, got %v", err)
	} else {
		var ce *contentValidationError
		if !errors.As(err, &ce) || !strings.Contains(ce.Reason, "99") {
			t.Fatalf("S2(5) 100-image error missing 99 message: %v", err)
		}
	}
	// 99 result images + 105 general reference_file_ids -> succeeds!
	album99Res := commitProjectContent(t, svc, uOwner, albumChar.ProjectID, albumWithFiles.RevisionID, albumWithFiles.Manifest, makeAlbumDoc(99, 105))
	if album99Res.RevisionID == "" {
		t.Fatal("S2(5) 99-image album commit returned empty revision")
	}

	// Legacy over-limit (>99, e.g. 105 result_file_ids) seeded as prior revision:
	// editing title with unchanged result_file_ids passes; changing result_file_ids to 104 fails.
	legacyDoc105 := makeAlbumDoc(105, 0)
	legacyBytes, _ := json.Marshal(legacyDoc105)
	legacyVer := art.put(uOwner, albumChar.ProjectID, "user_edit", "application/json", legacyBytes)
	legacyManifest := album99Res.Manifest
	legacyDocFID := findProjectContentFileID(legacyManifest)
	legacyFilesCopy := append([]File{}, legacyManifest.Files...)
	for i := range legacyFilesCopy {
		if legacyFilesCopy[i].ID == legacyDocFID {
			legacyFilesCopy[i].Content = legacyVer.ContentRef
		}
	}
	legacyManifest.Files = legacyFilesCopy
	legacyManBytes, _ := json.Marshal(legacyManifest)
	legacyManVer := art.put(uOwner, albumChar.ProjectID, "user_edit", "application/json", legacyManBytes)
	legacyManRefJSON, _ := json.Marshal(legacyManVer.ContentRef)
	legacyRevID := newID()
	legacyCommitID := newID()
	if _, err := svc.db.Exec(ctx, `INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,expected_revision_id,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,$7,'committed','{}'::jsonb,'{}'::jsonb)`, org, albumChar.ProjectID, legacyCommitID, uOwner.SubjectID, strings.Repeat("d", 64), album99Res.RevisionID, legacyRevID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec(ctx, `INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,parent_revision_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, legacyRevID, org, albumChar.ProjectID, album99Res.RevisionID, legacyManRefJSON, legacyManBytes, uOwner.SubjectID, legacyCommitID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec(ctx, `UPDATE studio.projects SET head_revision_id=$1 WHERE organization_id=$2 AND project_id=$3`, legacyRevID, org, albumChar.ProjectID); err != nil {
		t.Fatal(err)
	}
	legacyTitleEdit := makeAlbumDoc(105, 0)
	objectOf(listOf(objectOf(legacyTitleEdit["character"])["extensions"])[0])["title"] = "存量超限仅改标题"
	legacyAfterTitle := commitProjectContent(t, svc, uOwner, albumChar.ProjectID, legacyRevID, legacyManifest, legacyTitleEdit)
	if _, err := tryCommitProjectContent(svc, uOwner, albumChar.ProjectID, legacyAfterTitle.RevisionID, legacyAfterTitle.Manifest, makeAlbumDoc(104, 0)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("S2(5) changing legacy 105 to 104 expected ErrInvalid, got %v", err)
	}
}

// TestCharacterCardsIntegration covers S3 items 1-8, cross-org isolation, video consistency filter, and p95 latency.
func TestCharacterCardsIntegration(t *testing.T) {
	svc, art := setupAlbumIntegration(t)
	ctx := context.Background()
	orgA := id(1)
	orgB := id(2)
	uOwner := Principal{OrganizationID: orgA, SubjectID: id(11), RequestID: id(21), ReviewOrigin: "human_interactive"}
	uReader := Principal{OrganizationID: orgA, SubjectID: id(12), RequestID: id(22), ReviewOrigin: "human_interactive"}
	uNoAccess := Principal{OrganizationID: orgA, SubjectID: id(13), RequestID: id(23), ReviewOrigin: "human_interactive"}
	uOwnerOrgB := Principal{OrganizationID: orgB, SubjectID: id(11), RequestID: id(24), ReviewOrigin: "human_interactive"}

	// 1. Create character project with approved portrait and 2 albums.
	charCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "晴子 v2 · 角色设计", Category: "character", EntryPath: "README.md", EntryText: "# 晴子 v2"})
	if err != nil {
		t.Fatal(err)
	}
	pImg := art.put(uOwner, charCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 220, 120, 90))
	a1Img := art.put(uOwner, charCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 100, 200, 90))
	a2Img := art.put(uOwner, charCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 90, 120, 220))
	charFiles := []FileUpdate{
		{Path: "references/portrait.png", Role: "reference", Content: &pImg.ContentRef},
		{Path: "extensions/a1.png", Role: "output", Content: &a1Img.ContentRef},
		{Path: "extensions/a2.png", Role: "output", Content: &a2Img.ContentRef},
	}
	charWithImgs, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: charCreate.ProjectID, ExpectedRevisionID: charCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &charFiles}})
	if err != nil {
		t.Fatal(err)
	}
	var charPortraitID, alb1ImgID, alb2ImgID string
	for _, f := range charWithImgs.Manifest.Files {
		switch f.Path {
		case "references/portrait.png":
			charPortraitID = f.ID
		case "extensions/a1.png":
			alb1ImgID = f.ID
		case "extensions/a2.png":
			alb2ImgID = f.ID
		}
	}
	charDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "character",
		"character": contentObject{
			"name":             "晴子 v2",
			"portrait_file_id": charPortraitID,
			"extensions": []any{
				contentObject{"key": "alb_001", "title": "001 · 晴子日常写真集", "image_file_id": alb1ImgID, "result_file_ids": []any{alb1ImgID, alb2ImgID}},
				contentObject{"key": "alb_002", "title": "002 · 晴子冬日造型", "image_file_id": alb2ImgID, "result_file_ids": []any{alb2ImgID}},
			},
		},
	}
	charWithAlbums := commitProjectContent(t, svc, uOwner, charCreate.ProjectID, charWithImgs.RevisionID, charWithImgs.Manifest, charDoc)
	basis := "Approved portrait."
	charRevApproved, err := svc.CharacterReview(ctx, uOwner, CharacterReviewRequest{
		ProjectID:          charCreate.ProjectID,
		ExpectedRevisionID: charWithAlbums.RevisionID,
		CommitID:           newID(),
		FileIDs:            []string{charPortraitID},
		BasisText:          &basis,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: charCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	// 2. Create referencing projects in distinct timestamps so ordering is deterministic:
	//    (a) Short drama with own manifest image (oldest)
	dramaCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "雨夜渡符", Category: "ai_short_drama", EntryPath: "README.md", EntryText: "# 短剧"})
	if err != nil {
		t.Fatal(err)
	}
	dramaImg := art.put(uOwner, dramaCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 40, 180, 120))
	dramaUp := []FileUpdate{{Path: "globals/haruko/look.png", Role: "output", Content: &dramaImg.ContentRef}}
	dramaWithImg, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: dramaCreate.ProjectID, ExpectedRevisionID: dramaCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &dramaUp}})
	if err != nil {
		t.Fatal(err)
	}
	var dramaLookID string
	for _, f := range dramaWithImg.Manifest.Files {
		if f.Path == "globals/haruko/look.png" {
			dramaLookID = f.ID
		}
	}
	dramaDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key":      "haruko_drama",
					"kind":     "character",
					"name":     "晴子",
					"file_ids": []any{dramaLookID},
					"states":   []any{contentObject{"key": "default", "name": "常态", "definition_refs": []any{}, "marks": []any{}}},
					"character_source": contentObject{
						"project_id":         charCreate.ProjectID,
						"revision_id":        charRevApproved.RevisionID,
						"reference_file_ids": []any{charPortraitID},
					},
				},
			},
			"episodes":     []any{},
			"usages":       []any{},
			"deliverables": []any{},
		},
	}
	dramaFinal := commitProjectContent(t, svc, uOwner, dramaCreate.ProjectID, dramaWithImg.RevisionID, dramaWithImg.Manifest, dramaDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: dramaCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	//    (b) Short drama WITHOUT own image (for S3(5) cover == null assertion)
	time.Sleep(15 * time.Millisecond)
	dramaNoImgCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "无图短剧", Category: "ai_short_drama", EntryPath: "README.md", EntryText: "# 无图短剧"})
	if err != nil {
		t.Fatal(err)
	}
	dramaNoImgDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key":    "haruko_noimg",
					"kind":   "character",
					"name":   "晴子无图",
					"states": []any{contentObject{"key": "default", "name": "常态", "definition_refs": []any{}, "marks": []any{}}},
					"character_source": contentObject{
						"project_id":         charCreate.ProjectID,
						"revision_id":        charRevApproved.RevisionID,
						"reference_file_ids": []any{charPortraitID},
					},
				},
			},
			"episodes":     []any{},
			"usages":       []any{},
			"deliverables": []any{},
		},
	}
	commitProjectContent(t, svc, uOwner, dramaNoImgCreate.ProjectID, dramaNoImgCreate.RevisionID, dramaNoImgCreate.Manifest, dramaNoImgDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: dramaNoImgCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	//    (c) Video project with valid revision_id & local portrait, plus a second video with invalid revision_id (must emit 0 cards)
	time.Sleep(15 * time.Millisecond)
	videoCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "霓虹创意片", Category: "video", EntryPath: "README.md", EntryText: "# 视频"})
	if err != nil {
		t.Fatal(err)
	}
	videoImg := art.put(uOwner, videoCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 120, 60, 210))
	videoUp := []FileUpdate{{Path: "cast/portrait.png", Role: "output", Content: &videoImg.ContentRef}}
	videoWithImg, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: videoCreate.ProjectID, ExpectedRevisionID: videoCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &videoUp}})
	if err != nil {
		t.Fatal(err)
	}
	var videoPortraitID string
	for _, f := range videoWithImg.Manifest.Files {
		if f.Path == "cast/portrait.png" {
			videoPortraitID = f.ID
		}
	}
	videoDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "video",
		"video": contentObject{
			"cast": []any{
				contentObject{"key": "haruko_vid_1", "name": "晴子", "role": "lead", "project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID, "portrait_file_id": videoPortraitID},
				contentObject{"key": "haruko_vid_2", "name": "晴子分身", "role": "support", "project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID, "portrait_file_id": videoPortraitID},
			},
		},
	}
	commitProjectContent(t, svc, uOwner, videoCreate.ProjectID, videoWithImg.RevisionID, videoWithImg.Manifest, videoDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: videoCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	videoBadRevCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "伪造修订视频", Category: "video", EntryPath: "README.md", EntryText: "# 伪造"})
	if err != nil {
		t.Fatal(err)
	}
	videoBadRevDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "video",
		"video": contentObject{
			"cast": []any{
				contentObject{"key": "fake", "name": "伪造", "role": "lead", "project_id": charCreate.ProjectID, "revision_id": newID()},
			},
		},
	}
	commitProjectContent(t, svc, uOwner, videoBadRevCreate.ProjectID, videoBadRevCreate.RevisionID, videoBadRevCreate.Manifest, videoBadRevDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: videoBadRevCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	//    (d) Music MV project with 2 matching mvs[] units (newest among readable projects)
	time.Sleep(15 * time.Millisecond)
	mvCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "测试 MV 专辑", Category: "music", EntryPath: "README.md", EntryText: "# MV"})
	if err != nil {
		t.Fatal(err)
	}
	mvImg := art.put(uOwner, mvCreate.ProjectID, "user_edit", "image/png", validPNGBytes(t, 240, 200, 40))
	mvUp := []FileUpdate{{Path: "mv/cover.png", Role: "output", Content: &mvImg.ContentRef}}
	mvWithImg, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: mvCreate.ProjectID, ExpectedRevisionID: mvCreate.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &mvUp}})
	if err != nil {
		t.Fatal(err)
	}
	var mvCoverID string
	for _, f := range mvWithImg.Manifest.Files {
		if f.Path == "mv/cover.png" {
			mvCoverID = f.ID
		}
	}
	mvDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "music",
		"music": contentObject{
			"mvs": []any{
				contentObject{
					"key": "mv_a", "title": "主打 MV", "image_file_id": mvCoverID,
					"cast": []any{contentObject{"key": "haruko", "name": "晴子", "role": "lead", "character_source": contentObject{"project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID, "reference_file_ids": []any{charPortraitID}}}},
				},
				contentObject{
					"key": "mv_b", "title": "番外 MV",
					"cast": []any{contentObject{"key": "haruko_b", "name": "晴子", "role": "cameo", "character_source": contentObject{"project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID, "reference_file_ids": []any{charPortraitID}}}},
				},
			},
		},
	}
	commitProjectContent(t, svc, uOwner, mvCreate.ProjectID, mvWithImg.RevisionID, mvWithImg.Manifest, mvDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mvCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	//    (e) Unreadable same-org project (only uOwner has access, NOT uReader) -> S3(3) privacy check.
	secretMV, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "私密 MV", Category: "music", EntryPath: "README.md", EntryText: "# 私密"})
	if err != nil {
		t.Fatal(err)
	}
	commitProjectContent(t, svc, uOwner, secretMV.ProjectID, secretMV.RevisionID, secretMV.Manifest, mvDoc)

	//    (f) Cross-organization project owned by same subject_id in orgB -> must NEVER appear in orgA queries!
	orgBVideo, err := svc.Create(ctx, uOwnerOrgB, CreateRequest{CommitID: newID(), Name: "跨组织视频", Category: "video", EntryPath: "README.md", EntryText: "# 跨组织"})
	if err != nil {
		t.Fatal(err)
	}
	orgBDoc := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "video",
		"video": contentObject{
			"cast": []any{contentObject{"key": "cross", "name": "跨组织", "role": "lead", "project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID}},
		},
	}
	commitProjectContent(t, svc, uOwnerOrgB, orgBVideo.ProjectID, orgBVideo.RevisionID, orgBVideo.Manifest, orgBDoc)

	// Record S3(6) zero-writeback baseline before all read-only calls.
	var beforeRevCount int
	var beforeHeadRev string
	if err := svc.db.QueryRow(ctx, `SELECT count(*) FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2`, orgA, charCreate.ProjectID).Scan(&beforeRevCount); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(ctx, `SELECT head_revision_id::text FROM studio.projects WHERE organization_id=$1 AND project_id=$2`, orgA, charCreate.ProjectID).Scan(&beforeHeadRev); err != nil {
		t.Fatal(err)
	}

	// S3(1)+(2)+(3)+(4): Paginate album & appearance with limit=1 as uReader.
	var albumAll []CharacterCard
	albCursor := ""
	for {
		res, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "album", Cursor: albCursor, Limit: 1})
		if err != nil {
			t.Fatalf("S3 album page failed: %v", err)
		}
		if res.Total == nil || *res.Total != 2 {
			t.Fatalf("S3 album total=%v, want 2", res.Total)
		}
		albumAll = append(albumAll, res.Cards...)
		if res.NextCursor == "" {
			break
		}
		albCursor = res.NextCursor
	}
	if len(albumAll) != 2 || albumAll[0].Source.UnitKey != "alb_001" || albumAll[1].Source.UnitKey != "alb_002" || albumAll[0].Editable {
		t.Fatalf("S3 album order/editable mismatch: %+v", albumAll)
	}

	var appAll []CharacterCard
	appCursor := ""
	for {
		res, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "appearance", Cursor: appCursor, Limit: 1})
		if err != nil {
			t.Fatalf("S3 appearance page failed: %v", err)
		}
		if res.Total != nil {
			t.Fatalf("S3(3) appearance response must NOT carry total, got %d", *res.Total)
		}
		// Ensure JSON contains no hidden count fields.
		raw, _ := json.Marshal(res)
		if strings.Contains(string(raw), "total") || strings.Contains(string(raw), "hidden") {
			t.Fatalf("S3(3) appearance JSON leaked count field: %s", string(raw))
		}
		appAll = append(appAll, res.Cards...)
		if res.NextCursor == "" {
			break
		}
		appCursor = res.NextCursor
	}
	// Expected order (newest revision first): mv_a, mv_b, video (haruko_vid_1), dramaNoImg, drama (haruko_drama) = 5 cards.
	// secretMV (unreadable), videoBadRev (invalid revision_id), and orgBVideo (cross-org) must be excluded!
	wantOrder := []string{"music_mv:mv_a", "music_mv:mv_b", "video_cast:haruko_vid_1", "drama_character:haruko_noimg", "drama_character:haruko_drama"}
	gotOrder := make([]string, 0, len(appAll))
	for _, c := range appAll {
		if c.CardKind != "appearance" || c.Editable || c.Action != "open_source" {
			t.Fatalf("S3 appearance card invalid flags: %+v", c)
		}
		if c.Source.ProjectID == secretMV.ProjectID || c.Source.ProjectID == orgBVideo.ProjectID || c.Source.ProjectID == videoBadRevCreate.ProjectID {
			t.Fatalf("S3 leaked forbidden/cross-org/invalid project: %+v", c)
		}
		if c.PinnedRevision == nil || !c.PinnedRevision.Latest {
			t.Fatalf("S3(2) expected pinned_revision.latest=true before newer char rev, got %+v", c.PinnedRevision)
		}
		gotOrder = append(gotOrder, c.Source.UnitKind+":"+c.Source.UnitKey)
	}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("S3(1)(2)(4) order mismatch:\ngot:  %v\nwant: %v", gotOrder, wantOrder)
	}

	// Verify uOwner also does NOT see orgBVideo (cross-organization isolation even for same subject_id!).
	ownerApp, err := svc.CharacterCards(ctx, uOwner, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "appearance", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ownerApp.Cards {
		if c.Source.ProjectID == orgBVideo.ProjectID {
			t.Fatalf("cross-organization project %s leaked into orgA appearance cards", orgBVideo.ProjectID)
		}
	}

	// S3(5): Drama cover assertions (with image -> readable via Thumbnail; without image -> nil cover).
	dramaWithImgCard := appAll[4]
	if dramaWithImgCard.Cover == nil || dramaWithImgCard.Cover.ProjectID != dramaCreate.ProjectID || dramaWithImgCard.Cover.RevisionID != dramaFinal.RevisionID || dramaWithImgCard.Cover.FileID != dramaLookID || dramaWithImgCard.Cover.FileID == charPortraitID {
		t.Fatalf("S3(5) drama cover mismatch: %+v", dramaWithImgCard.Cover)
	}
	thumb, err := svc.Thumbnail(ctx, uReader, ThumbnailRequest{
		ProjectID:  dramaWithImgCard.Cover.ProjectID,
		RevisionID: dramaWithImgCard.Cover.RevisionID,
		FileID:     dramaWithImgCard.Cover.FileID,
		Edge:       320,
	})
	if err != nil || thumb.MIME != "image/webp" || thumb.Data == "" {
		t.Fatalf("S3(5) drama cover thumbnail failed: thumb=%+v err=%v", thumb, err)
	}
	dramaNoImgCard := appAll[3]
	if dramaNoImgCard.Cover != nil {
		t.Fatalf("S3(5) drama without own manifest image must have nil cover, got %+v", dramaNoImgCard.Cover)
	}

	// S3(5): Unauthorized principal gets identical HTTP 403 PERMISSION_DENIED for existing & nonexistent character IDs (4 calls).
	token := strings.Repeat("k", 32)
	httpH, err := svc.HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	nonExistentID := newID()
	for _, pid := range []string{charCreate.ProjectID, nonExistentID} {
		for _, kind := range []string{"album", "appearance"} {
			w := doJSONPost(t, httpH, token, uNoAccess, "/internal/v1/project/character_cards", CharacterCardsRequest{ProjectID: pid, CardKind: kind})
			var env struct {
				Code string `json:"code"`
			}
			if w.Code != http.StatusForbidden || json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Code != "PERMISSION_DENIED" || strings.Contains(w.Body.String(), `"cards"`) {
				t.Fatalf("S3(5) unauthorized (%s/%s) expected 403 PERMISSION_DENIED, got status=%d body=%s", pid, kind, w.Code, w.Body.String())
			}
		}
	}

	// S3(6): Verify zero writeback side effects on character project after all S3(1)-(5) read calls.
	var afterRevCount int
	var afterHeadRev string
	if err := svc.db.QueryRow(ctx, `SELECT count(*) FROM studio.project_revisions WHERE organization_id=$1 AND project_id=$2`, orgA, charCreate.ProjectID).Scan(&afterRevCount); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(ctx, `SELECT head_revision_id::text FROM studio.projects WHERE organization_id=$1 AND project_id=$2`, orgA, charCreate.ProjectID).Scan(&afterHeadRev); err != nil {
		t.Fatal(err)
	}
	if beforeRevCount != afterRevCount || beforeHeadRev != afterHeadRev {
		t.Fatalf("S3(6) read-only character_cards mutated character project: count %d->%d head %s->%s", beforeRevCount, afterRevCount, beforeHeadRev, afterHeadRev)
	}

	// S3(7): Controlled concurrent write tests (separate baseline from S3(6)).
	// (a) Acquire page-1 cursors for BOTH album and appearance (limit=1), then commit new revision to unreturned drama & new album to character.
	albP1, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "album", Limit: 1})
	if err != nil || albP1.NextCursor == "" {
		t.Fatalf("S3(7a) album page 1 failed: %+v err=%v", albP1, err)
	}
	appP1, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "appearance", Limit: 1})
	if err != nil || appP1.NextCursor == "" {
		t.Fatalf("S3(7a) appearance page 1 failed: %+v err=%v", appP1, err)
	}
	// Commit new revision on drama (after T0) and new album on character (also advances char head so pinned_revision.latest becomes false!).
	dramaDocV2 := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "ai_short_drama",
		"ai_short_drama": contentObject{
			"globals": []any{
				contentObject{
					"key": "haruko_drama", "kind": "character", "name": "晴子新版", "file_ids": []any{dramaLookID},
					"states":           []any{contentObject{"key": "default", "name": "常态", "definition_refs": []any{}, "marks": []any{}}},
					"character_source": contentObject{"project_id": charCreate.ProjectID, "revision_id": charRevApproved.RevisionID, "reference_file_ids": []any{charPortraitID}},
				},
			},
			"episodes": []any{}, "usages": []any{}, "deliverables": []any{},
		},
	}
	commitProjectContent(t, svc, uOwner, dramaCreate.ProjectID, dramaFinal.RevisionID, dramaFinal.Manifest, dramaDocV2)
	// Add a 3rd album to character (must NOT disrupt pinned revision pagination of albP1!).
	charCurOpen, err := svc.Open(ctx, uOwner, charCreate.ProjectID, "")
	if err != nil {
		t.Fatal(err)
	}
	charDocV2, _, err := svc.readProjectContentDoc(ctx, uOwner, charCurOpen.Manifest, charCurOpen.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	charObjV2 := objectOf(charDocV2["character"])
	charObjV2["extensions"] = append(listOf(charObjV2["extensions"]), contentObject{"key": "alb_003", "title": "003 · 新增写真", "image_file_id": alb1ImgID, "result_file_ids": []any{alb1ImgID}})
	commitProjectContent(t, svc, uOwner, charCreate.ProjectID, charCurOpen.RevisionID, charCurOpen.Manifest, charDocV2)

	// Continue album from albP1 -> pinned to old revision (total stays 2, alb_002 returned, terminates).
	albP2, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "album", Cursor: albP1.NextCursor, Limit: 1})
	if err != nil || albP2.Total == nil || *albP2.Total != 2 || len(albP2.Cards) != 1 || albP2.Cards[0].Source.UnitKey != "alb_002" || albP2.NextCursor != "" {
		t.Fatalf("S3(7a) album pinned pagination failed: %+v err=%v", albP2, err)
	}
	// Continue appearance from appP1 -> finishes cleanly without dupes or omissions, and pinned_revision.latest is now false!
	got7a := []string{appP1.Cards[0].Source.UnitKind + ":" + appP1.Cards[0].Source.UnitKey}
	cur7a := appP1.NextCursor
	for cur7a != "" {
		pg, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: charCreate.ProjectID, CardKind: "appearance", Cursor: cur7a, Limit: 1})
		if err != nil {
			t.Fatalf("S3(7a) appearance continuation failed: %v", err)
		}
		for _, c := range pg.Cards {
			if c.PinnedRevision == nil || c.PinnedRevision.Latest {
				t.Fatalf("S3(2) after newer character head, pinned_revision.latest should be false: %+v", c.PinnedRevision)
			}
			got7a = append(got7a, c.Source.UnitKind+":"+c.Source.UnitKey)
		}
		cur7a = pg.NextCursor
	}
	if strings.Join(got7a, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("S3(7a) appearance sequence mismatch: got=%v want=%v", got7a, wantOrder)
	}

	// S3(7)(b) & (c): Cross-T0 PostgreSQL transactions using an isolated subject uConc and two projects P_old and P_new.
	// Use a fresh character project with 2 albums so both album & appearance page-1 cursors (limit=1) are verified together.
	uConc := Principal{OrganizationID: orgA, SubjectID: id(77), RequestID: id(78), ReviewOrigin: "human_interactive"}
	char7, err := svc.Create(ctx, uConc, CreateRequest{CommitID: newID(), Name: "并发测试角色", Category: "character", EntryPath: "README.md", EntryText: "# 并发"})
	if err != nil {
		t.Fatal(err)
	}
	char7Doc := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "character",
		"character": contentObject{
			"name": "并发测试角色",
			"extensions": []any{
				contentObject{"key": "c7_alb_1", "title": "并发写真1", "result_file_ids": []any{}},
				contentObject{"key": "c7_alb_2", "title": "并发写真2", "result_file_ids": []any{}},
			},
		},
	}
	char7 = commitProjectContent(t, svc, uConc, char7.ProjectID, char7.RevisionID, char7.Manifest, char7Doc)
	// P_old (video referencing char7)
	pOld, err := svc.Create(ctx, uConc, CreateRequest{CommitID: newID(), Name: "并发旧项目", Category: "video", EntryPath: "README.md", EntryText: "# 旧"})
	if err != nil {
		t.Fatal(err)
	}
	pOldDoc := contentObject{"schema_version": 1, "kind": "project-content", "category": "video", "video": contentObject{"cast": []any{contentObject{"key": "c_old", "name": "旧", "role": "lead", "project_id": char7.ProjectID, "revision_id": char7.RevisionID}}}}
	pOldR1 := commitProjectContent(t, svc, uConc, pOld.ProjectID, pOld.RevisionID, pOld.Manifest, pOldDoc)

	// Start txB BEFORE P_new is committed -> txB's now() < P_new.created_at < T0!
	time.Sleep(15 * time.Millisecond)
	txB, err := svc.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer txB.Rollback(ctx)
	// Force transaction timestamp assignment in PostgreSQL.
	var txBNow time.Time
	if err := txB.QueryRow(ctx, `SELECT now()`).Scan(&txBNow); err != nil {
		t.Fatal(err)
	}

	// Now create & commit P_new AFTER txB started -> P_new.created_at > txBNow!
	time.Sleep(15 * time.Millisecond)
	pNew, err := svc.Create(ctx, uConc, CreateRequest{CommitID: newID(), Name: "并发新项目", Category: "video", EntryPath: "README.md", EntryText: "# 新"})
	if err != nil {
		t.Fatal(err)
	}
	pNewDoc := contentObject{"schema_version": 1, "kind": "project-content", "category": "video", "video": contentObject{"cast": []any{contentObject{"key": "c_new", "name": "新", "role": "lead", "project_id": char7.ProjectID, "revision_id": char7.RevisionID}}}}
	pNewR1 := commitProjectContent(t, svc, uConc, pNew.ProjectID, pNew.RevisionID, pNew.Manifest, pNewDoc)
	_ = pNewR1

	// Start txC AFTER P_new committed -> txC's now() > P_new.created_at, and BEFORE T0!
	time.Sleep(15 * time.Millisecond)
	txC, err := svc.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer txC.Rollback(ctx)
	var txCNow time.Time
	if err := txC.QueryRow(ctx, `SELECT now()`).Scan(&txCNow); err != nil {
		t.Fatal(err)
	}

	// Take page 1 for BOTH album and appearance (T0 > txCNow > P_new > txBNow > P_old) with limit=1.
	time.Sleep(15 * time.Millisecond)
	alb7P1, err := svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "album", Limit: 1})
	if err != nil || len(alb7P1.Cards) != 1 || alb7P1.NextCursor == "" {
		t.Fatalf("S3(7b/c) album page 1 failed: %+v err=%v", alb7P1, err)
	}
	p1For7b, err := svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "appearance", Limit: 1})
	if err != nil || len(p1For7b.Cards) != 1 || p1For7b.Cards[0].Source.ProjectID != pNew.ProjectID || p1For7b.NextCursor == "" {
		t.Fatalf("S3(7b/c) page 1 expected P_new, got %+v err=%v", p1For7b, err)
	}
	// First insert & commit txB (on P_old, with created_at = txBNow < P_new): P_old remains AFTER P_new!
	insertRawRevision := func(tx pgx.Tx, actorID, projID, parentRev string, baseManifest Manifest, baseRef ContentRef) string {
		newRev := newID()
		commitID := newID()
		refJSON, _ := json.Marshal(baseRef)
		manJSON, _ := json.Marshal(baseManifest)
		planJSON := `{"manifest":{}}`
		if _, err := tx.Exec(ctx, `INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,expected_revision_id,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,$7,'committed',$8,'{}'::jsonb)`, orgA, projID, commitID, actorID, strings.Repeat("b", 64), parentRev, newRev, planJSON); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,parent_revision_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, newRev, orgA, projID, parentRev, refJSON, manJSON, actorID, commitID); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE studio.projects SET head_revision_id=$1 WHERE organization_id=$2 AND project_id=$3`, newRev, orgA, projID); err != nil {
			t.Fatal(err)
		}
		return newRev
	}
	pOldR2 := insertRawRevision(txB, uConc.SubjectID, pOld.ProjectID, pOldR1.RevisionID, pOldR1.Manifest, pOldR1.ManifestRef)
	if err := txB.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// S3(7)(b): Follow original cursors -> album completes cleanly, appearance prefix [P_new] unchanged, page 2 returns P_old (at pOldR2) and terminates!
	alb7P2, err := svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "album", Cursor: alb7P1.NextCursor, Limit: 1})
	if err != nil || len(alb7P2.Cards) != 1 || alb7P2.Cards[0].Source.UnitKey != "c7_alb_2" || alb7P2.NextCursor != "" {
		t.Fatalf("S3(7b) album page 2 failed: %+v err=%v", alb7P2, err)
	}
	p2For7b, err := svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "appearance", Cursor: p1For7b.NextCursor, Limit: 1})
	if err != nil || len(p2For7b.Cards) != 1 || p2For7b.Cards[0].Source.ProjectID != pOld.ProjectID || p2For7b.NextCursor != "" {
		t.Fatalf("S3(7b) expected P_old cleanly without stale, got %+v err=%v", p2For7b, err)
	}

	// S3(7)(c): Now commit txC (started at txCNow > P_new, < T0) on P_old -> P_old moves BEFORE P_new!
	insertRawRevision(txC, uConc.SubjectID, pOld.ProjectID, pOldR2, pOldR1.Manifest, pOldR1.ManifestRef)
	if err := txC.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// Follow original cursor p1For7b.NextCursor -> prefix changed from [P_new] to [P_old] -> MUST return CursorStaleError!
	_, err = svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "appearance", Cursor: p1For7b.NextCursor, Limit: 1})
	var staleErr *CursorStaleError
	if !errors.As(err, &staleErr) {
		t.Fatalf("S3(7c) expected CursorStaleError, got %v", err)
	}
	// Reload from page 1 -> yields [P_old, P_new] with 0 duplicates and 0 omissions!
	reloaded, err := svc.CharacterCards(ctx, uConc, CharacterCardsRequest{ProjectID: char7.ProjectID, CardKind: "appearance", Limit: 10})
	if err != nil || len(reloaded.Cards) != 2 || reloaded.Cards[0].Source.ProjectID != pOld.ProjectID || reloaded.Cards[1].Source.ProjectID != pNew.ProjectID || reloaded.NextCursor != "" {
		t.Fatalf("S3(7c) reload expected [P_old, P_new], got %+v err=%v", reloaded, err)
	}

	// S3(8): 3-unit MV limit=1 continuation + boundary revocation/delete/cross-T0 revision-change -> cursor_stale + full reload verification.
	// Add a companion referencing project (mvOther) older than mv3 so reload after revocation/delete still verifies remaining cards with 0 duplicates/omissions.
	char8MV, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "三单元MV测试角色", Category: "character", EntryPath: "README.md", EntryText: "# 3MV"})
	if err != nil {
		t.Fatal(err)
	}
	img8 := art.put(uOwner, char8MV.ProjectID, "user_edit", "image/png", validPNGBytes(t, 10, 20, 30))
	up8 := []FileUpdate{{Path: "references/p.png", Role: "reference", Content: &img8.ContentRef}}
	char8Imgs, err := svc.Commit(ctx, uOwner, CommitRequest{ProjectID: char8MV.ProjectID, ExpectedRevisionID: char8MV.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &up8}})
	if err != nil {
		t.Fatal(err)
	}
	var char8PID string
	for _, f := range char8Imgs.Manifest.Files {
		if f.Path == "references/p.png" {
			char8PID = f.ID
		}
	}
	char8Rev, err := svc.CharacterReview(ctx, uOwner, CharacterReviewRequest{ProjectID: char8MV.ProjectID, ExpectedRevisionID: char8Imgs.RevisionID, CommitID: newID(), FileIDs: []string{char8PID}, BasisText: &basis})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: char8MV.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}
	mvOtherCreate, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "伴随MV项目", Category: "music", EntryPath: "README.md", EntryText: "# OtherMV"})
	if err != nil {
		t.Fatal(err)
	}
	mvOtherDoc := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "music",
		"music": contentObject{
			"mvs": []any{
				contentObject{"key": "other_1", "title": "伴随单元", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "support", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
			},
		},
	}
	commitProjectContent(t, svc, uOwner, mvOtherCreate.ProjectID, mvOtherCreate.RevisionID, mvOtherCreate.Manifest, mvOtherDoc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mvOtherCreate.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)

	mv3Create, err := svc.Create(ctx, uOwner, CreateRequest{CommitID: newID(), Name: "三单元MV", Category: "music", EntryPath: "README.md", EntryText: "# 3MV"})
	if err != nil {
		t.Fatal(err)
	}
	mv3Doc := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "music",
		"music": contentObject{
			"mvs": []any{
				contentObject{"key": "u1", "title": "单元1", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "lead", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
				contentObject{"key": "u2", "title": "单元2", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "support", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
				contentObject{"key": "u3", "title": "单元3", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "cameo", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
			},
		},
	}
	mv3Committed := commitProjectContent(t, svc, uOwner, mv3Create.ProjectID, mv3Create.RevisionID, mv3Create.Manifest, mv3Doc)
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mv3Create.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}

	drainAppearance := func(label string, actor Principal, charID string, limit int) ([]string, string) {
		t.Helper()
		seen := map[string]bool{}
		var out []string
		var firstCursor string
		cur := ""
		for page := 1; page <= 20; page++ {
			pg, err := svc.CharacterCards(ctx, actor, CharacterCardsRequest{ProjectID: charID, CardKind: "appearance", Cursor: cur, Limit: limit})
			if err != nil {
				t.Fatalf("%s page %d failed: %v", label, page, err)
			}
			for _, c := range pg.Cards {
				key := c.Source.ProjectID + ":" + c.Source.UnitKey
				if seen[key] {
					t.Fatalf("%s duplicate card %s", label, key)
				}
				seen[key] = true
				out = append(out, c.Source.UnitKey)
			}
			if page == 1 {
				firstCursor = pg.NextCursor
			}
			if pg.NextCursor == "" {
				return out, firstCursor
			}
			cur = pg.NextCursor
		}
		t.Fatalf("%s pagination did not terminate", label)
		return nil, ""
	}

	mv3Got, mv3Page1Cursor := drainAppearance("S3(8) initial 3-unit MV", uReader, char8MV.ProjectID, 1)
	if strings.Join(mv3Got, ",") != "u1,u2,u3,other_1" || mv3Page1Cursor == "" {
		t.Fatalf("S3(8) 3-unit MV sequence mismatch: got=%v cursor=%q", mv3Got, mv3Page1Cursor)
	}

	// Boundary change 1: revoke uReader on mv3 -> cursor_stale, then full reload from page 1 excludes mv3 and keeps other_1!
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mv3Create.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "none"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: char8MV.ProjectID, CardKind: "appearance", Cursor: mv3Page1Cursor, Limit: 1}); !errors.As(err, &staleErr) {
		t.Fatalf("S3(8) boundary revocation expected CursorStaleError, got %v", err)
	}
	afterRevokeReload, _ := drainAppearance("S3(8) reload after revocation", uReader, char8MV.ProjectID, 1)
	if strings.Join(afterRevokeReload, ",") != "other_1" {
		t.Fatalf("S3(8) reload after revocation expected [other_1], got %v", afterRevokeReload)
	}

	// Boundary change 2: restore uReader, perform cross-T0 revision change that updates mv3 units to [u1,u2,u3,u4] -> cursor_stale, then full reload yields [u1,u2,u3,u4,other_1]!
	if _, err := svc.ChangeMember(ctx, uOwner, MemberChangeRequest{ProjectID: mv3Create.ProjectID, SubjectID: uReader.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
		t.Fatal(err)
	}
	mv3DocV2 := contentObject{
		"schema_version": 1, "kind": "project-content", "category": "music",
		"music": contentObject{
			"mvs": []any{
				contentObject{"key": "u1", "title": "单元1", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "lead", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
				contentObject{"key": "u2", "title": "单元2", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "support", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
				contentObject{"key": "u3", "title": "单元3", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "cameo", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
				contentObject{"key": "u4", "title": "单元4新增", "cast": []any{contentObject{"key": "a", "name": "晴子", "role": "lead", "character_source": contentObject{"project_id": char8MV.ProjectID, "revision_id": char8Rev.RevisionID, "reference_file_ids": []any{char8PID}}}}},
			},
		},
	}
	mv3DocV2Bytes, _ := json.Marshal(mv3DocV2)
	mv3DocV2Ver := art.put(uOwner, mv3Create.ProjectID, "user_edit", "application/json", mv3DocV2Bytes)
	mv3ManifestV2 := mv3Committed.Manifest
	mv3FilesV2 := append([]File{}, mv3ManifestV2.Files...)
	mv3DocFID := findProjectContentFileID(mv3ManifestV2)
	for i := range mv3FilesV2 {
		if mv3FilesV2[i].ID == mv3DocFID {
			mv3FilesV2[i].Content = mv3DocV2Ver.ContentRef
		}
	}
	mv3ManifestV2.Files = mv3FilesV2
	mv3ManV2Bytes, _ := json.Marshal(mv3ManifestV2)
	mv3ManV2Ver := art.put(uOwner, mv3Create.ProjectID, "user_edit", "application/json", mv3ManV2Bytes)

	txBoundary, err := svc.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer txBoundary.Rollback(ctx)
	var dummyNow time.Time
	if err := txBoundary.QueryRow(ctx, `SELECT now()`).Scan(&dummyNow); err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	mv3P1BeforeRev, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: char8MV.ProjectID, CardKind: "appearance", Limit: 1})
	if err != nil || len(mv3P1BeforeRev.Cards) != 1 || mv3P1BeforeRev.Cards[0].Source.UnitKey != "u1" || mv3P1BeforeRev.NextCursor == "" {
		t.Fatalf("S3(8) boundary rev setup failed: %+v err=%v", mv3P1BeforeRev, err)
	}
	insertRawRevision(txBoundary, uOwner.SubjectID, mv3Create.ProjectID, mv3Committed.RevisionID, mv3ManifestV2, mv3ManV2Ver.ContentRef)
	if err := txBoundary.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: char8MV.ProjectID, CardKind: "appearance", Cursor: mv3P1BeforeRev.NextCursor, Limit: 1}); !errors.As(err, &staleErr) {
		t.Fatalf("S3(8) boundary cross-T0 revision expected CursorStaleError, got %v", err)
	}
	afterRevReload, mv3P1BeforeDelCursor := drainAppearance("S3(8) reload after cross-T0 revision", uReader, char8MV.ProjectID, 1)
	if strings.Join(afterRevReload, ",") != "u1,u2,u3,u4,other_1" || mv3P1BeforeDelCursor == "" {
		t.Fatalf("S3(8) reload after cross-T0 revision expected [u1,u2,u3,u4,other_1], got %v", afterRevReload)
	}

	// Boundary change 3: soft-delete mv3 -> cursor_stale, then full reload from page 1 excludes mv3 and keeps other_1!
	if _, err := svc.db.Exec(ctx, `UPDATE studio.projects SET deleted=true WHERE organization_id=$1 AND project_id=$2`, orgA, mv3Create.ProjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CharacterCards(ctx, uReader, CharacterCardsRequest{ProjectID: char8MV.ProjectID, CardKind: "appearance", Cursor: mv3P1BeforeDelCursor, Limit: 1}); !errors.As(err, &staleErr) {
		t.Fatalf("S3(8) boundary soft-delete expected CursorStaleError, got %v", err)
	}
	afterDelReload, _ := drainAppearance("S3(8) reload after soft-delete", uReader, char8MV.ProjectID, 1)
	if strings.Join(afterDelReload, ",") != "other_1" {
		t.Fatalf("S3(8) reload after soft-delete expected [other_1], got %v", afterDelReload)
	}

	// S3(8): 401 zero-hit candidates with limit=24, verify <=200 content reads, n strictly increasing, terminates on page 3, and p95 <= 2s!
	uPerf := Principal{OrganizationID: orgA, SubjectID: id(99), RequestID: id(98), ReviewOrigin: "human_interactive"}
	charPerf, err := svc.Create(ctx, uPerf, CreateRequest{CommitID: newID(), Name: "401性能测试角色", Category: "character", EntryPath: "README.md", EntryText: "# 401"})
	if err != nil {
		t.Fatal(err)
	}
	// Seed 401 readable zero-hit music projects in a single pipelined pgx.Batch for fast setup
	// while exercising real SQL, real revisions, and real Artifact.Read.
	emptyDoc := `{"schema_version":1,"kind":"project-content","category":"music","music":{"mvs":[]}}`
	seedTx, err := svc.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	batch := &pgx.Batch{}
	for i := 0; i < 401; i++ {
		pid := newID()
		rid := newID()
		cid := newID()
		fid := newID()
		docVer := art.put(uPerf, pid, "user_edit", "application/json", []byte(emptyDoc))
		m := Manifest{
			SchemaVersion:   1,
			ProjectID:       pid,
			Name:            fmt.Sprintf("零命中项目-%03d", i+1),
			Category:        "music",
			Status:          "draft",
			EntryDocumentID: fid,
			Files:           []File{{ID: fid, Path: "project-content.json", Role: "domain", Content: docVer.ContentRef}},
			DomainDocuments: []DomainDocument{{Type: "project-content", FileID: fid}},
		}
		manBytes, _ := json.Marshal(m)
		manVer := art.put(uPerf, pid, "user_edit", "application/json", manBytes)
		refJSON, _ := json.Marshal(manVer.ContentRef)
		batch.Queue(`INSERT INTO studio.projects(project_id,organization_id,owner_id,name,category) VALUES($1,$2,$3,$4,'music')`, pid, orgA, uPerf.SubjectID, m.Name)
		batch.Queue(`INSERT INTO studio.project_members(organization_id,project_id,subject_id,role) VALUES($1,$2,$3,'owner')`, orgA, pid, uPerf.SubjectID)
		batch.Queue(`INSERT INTO studio.project_commits(organization_id,project_id,commit_id,created_by,request_sha256,revision_id,state,plan,result) VALUES($1,$2,$3,$4,$5,$6,'committed','{}'::jsonb,'{}'::jsonb)`, orgA, pid, cid, uPerf.SubjectID, strings.Repeat("c", 64), rid)
		batch.Queue(`INSERT INTO studio.project_revisions(revision_id,organization_id,project_id,manifest_ref,manifest_json,created_by,commit_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, rid, orgA, pid, refJSON, manBytes, uPerf.SubjectID, cid)
		batch.Queue(`UPDATE studio.projects SET head_revision_id=$1 WHERE organization_id=$2 AND project_id=$3`, rid, orgA, pid)
	}
	br := seedTx.SendBatch(ctx, batch)
	for i := 0; i < 401*5; i++ {
		if _, err := br.Exec(); err != nil {
			br.Close()
			t.Fatal(err)
		}
	}
	if err := br.Close(); err != nil {
		t.Fatal(err)
	}
	if err := seedTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// Cold 3-page traversal of 401 zero-hit candidates.
	var page1Cursor401 string
	cur401 := ""
	prevN := 0
	pages401 := 0
	for {
		pages401++
		art.readCalls.Store(0)
		pg, err := svc.CharacterCards(ctx, uPerf, CharacterCardsRequest{ProjectID: charPerf.ProjectID, CardKind: "appearance", Cursor: cur401, Limit: 24})
		if err != nil {
			t.Fatalf("S3(8) 401 page %d failed: %v", pages401, err)
		}
		reads := art.readCalls.Load()
		if reads > 200 {
			t.Fatalf("S3(8) 401 page %d read %d contents > 200", pages401, reads)
		}
		if pg.NextCursor == "" {
			break
		}
		dec, _, err := decodeAppearanceCursor(pg.NextCursor, charPerf.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		if dec.Scanned <= prevN {
			t.Fatalf("S3(8) n did not strictly increase: prev=%d got=%d", prevN, dec.Scanned)
		}
		prevN = dec.Scanned
		if pages401 == 1 {
			page1Cursor401 = pg.NextCursor
		}
		cur401 = pg.NextCursor
		if pages401 > 5 {
			t.Fatal("S3(8) 401 pagination did not terminate")
		}
	}
	if pages401 != 3 {
		t.Fatalf("S3(8) 401 zero-hit expected 3 pages, got %d", pages401)
	}

	// Latency p95 check: >=10 first-page requests and >=10 deep-page requests (each scanning 200 contents).
	measureP95 := func(samples []time.Duration) time.Duration {
		sorted := append([]time.Duration{}, samples...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		idx := (len(sorted)*95 + 99) / 100
		if idx < 1 {
			idx = 1
		}
		if idx > len(sorted) {
			idx = len(sorted)
		}
		return sorted[idx-1]
	}
	firstSamples := make([]time.Duration, 0, 10)
	deepSamples := make([]time.Duration, 0, 10)
	for i := 0; i < 10; i++ {
		start := time.Now()
		if _, err := svc.CharacterCards(ctx, uPerf, CharacterCardsRequest{ProjectID: charPerf.ProjectID, CardKind: "appearance", Limit: 24}); err != nil {
			t.Fatal(err)
		}
		firstSamples = append(firstSamples, time.Since(start))

		startDeep := time.Now()
		if _, err := svc.CharacterCards(ctx, uPerf, CharacterCardsRequest{ProjectID: charPerf.ProjectID, CardKind: "appearance", Cursor: page1Cursor401, Limit: 24}); err != nil {
			t.Fatal(err)
		}
		deepSamples = append(deepSamples, time.Since(startDeep))
	}
	p95First := measureP95(firstSamples)
	p95Deep := measureP95(deepSamples)
	formatSamples := func(xs []time.Duration) string {
		parts := make([]string, len(xs))
		for i, d := range xs {
			parts[i] = fmt.Sprintf("%.2fms", float64(d.Microseconds())/1000.0)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	t.Logf("S3(8) 401-candidate latency (real PostgreSQL + in-memory bridgeArtifact + warm source cache): first_page_samples=%s deep_page_samples=%s first_page_p95=%v deep_page_p95=%v", formatSamples(firstSamples), formatSamples(deepSamples), p95First, p95Deep)
	if p95First > 2*time.Second || p95Deep > 2*time.Second {
		t.Fatalf("S3(8) p95 exceeded 2s budget: first=%v deep=%v", p95First, p95Deep)
	}
}
