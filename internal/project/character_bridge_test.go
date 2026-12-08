package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDramaCharacterSourceSchemaAndSemanticRules(t *testing.T) {
	fixture := func() (contentObject, Manifest, contentObject) {
		root, manifest := dramaFixture(t)
		g := objectOf(listOf(objectOf(root["ai_short_drama"])["globals"])[0])
		g["kind"] = "character"
		g["character_source"] = contentObject{
			"project_id":         dramaID(201),
			"revision_id":        dramaID(202),
			"reference_file_ids": []any{dramaID(203), dramaID(204)},
		}
		return root, manifest, g
	}
	root, manifest, _ := fixture()
	if err := ValidateDramaContent(dramaBytes(t, root), manifest); err != nil {
		t.Fatalf("valid character_source rejected: %v", err)
	}
	// character_source reference_file_ids belong to source project, NOT drama manifest.
	cases := map[string]func(contentObject){
		"non-character kind":    func(g contentObject) { g["kind"] = "prop" },
		"empty reference_files": func(g contentObject) { objectOf(g["character_source"])["reference_file_ids"] = []any{} },
		"duplicate ref id": func(g contentObject) {
			objectOf(g["character_source"])["reference_file_ids"] = []any{dramaID(203), dramaID(203)}
		},
		"missing revision_id": func(g contentObject) { delete(objectOf(g["character_source"]), "revision_id") },
		"invalid project_id":  func(g contentObject) { objectOf(g["character_source"])["project_id"] = "bad" },
		"unknown extra field": func(g contentObject) { objectOf(g["character_source"])["extra"] = true },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r, m, g := fixture()
			mutate(g)
			if err := ValidateDramaContent(dramaBytes(t, r), m); err == nil {
				t.Fatalf("invalid character_source accepted for case %q", name)
			}
		})
	}
}

func TestApprovedCharacterFilesRequiresExactVersionDigestAndBasis(t *testing.T) {
	ref1 := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(101), VersionID: dramaID(102)}
	ref2 := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(101), VersionID: dramaID(103)}
	sha1 := strings.Repeat("a", 64)
	basis := File{ID: dramaID(50), Path: "reviews/character/basis.md", Role: "record", Content: ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(150), VersionID: dramaID(151)}}
	img := File{ID: dramaID(51), Path: "portrait.png", Role: "reference", Content: ref1}
	origin := Manifest{ProjectID: dramaID(1), Category: "character", Files: []File{basis, img}}

	char := contentObject{
		"reference_reviews": []any{
			contentObject{
				"key":           "rev_1",
				"approved_by":   dramaID(9),
				"approved_at":   "2026-12-03T01:00:00Z",
				"basis_file_id": basis.ID,
				"files": []any{
					contentObject{
						"file_id":     img.ID,
						"content_ref": contentObject{"store_id": ref1.StoreID, "artifact_id": ref1.ArtifactID, "version_id": ref1.VersionID},
						"sha256":      sha1,
					},
				},
			},
		},
	}
	approved, err := approvedCharacterFiles(char, origin)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := approved[img.ID]; !ok || got.SHA256 != sha1 || got.ContentRef != ref1 {
		t.Fatalf("expected approved entry for portrait, got %+v", approved)
	}

	// Replacing image bytes in a later unapproved revision invalidates old review coverage.
	originNext := Manifest{ProjectID: dramaID(1), Category: "character", Files: []File{basis, {ID: img.ID, Path: img.Path, Role: img.Role, Content: ref2}}}
	approvedNext, err := approvedCharacterFiles(char, originNext)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := approvedNext[img.ID]; ok {
		t.Fatal("stale review covered replaced image content_ref")
	}

	// Removing basis file invalidates the review record.
	originNoBasis := Manifest{ProjectID: dramaID(1), Category: "character", Files: []File{img}}
	approvedNoBasis, err := approvedCharacterFiles(char, originNoBasis)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := approvedNoBasis[img.ID]; ok {
		t.Fatal("review without basis file in manifest was accepted")
	}
}

func TestCharacterBridgeRejectsInvalidOrAgentInputsBeforeDB(t *testing.T) {
	svc := &Service{}
	p := Principal{OrganizationID: dramaID(1), SubjectID: dramaID(2), RequestID: dramaID(3), ReviewOrigin: "agent"}
	text := "Approved portrait."
	// Agent origin cannot approve character references.
	if _, err := svc.CharacterReview(context.Background(), p, CharacterReviewRequest{
		ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
		FileIDs: []string{dramaID(13)}, BasisText: &text,
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for agent CharacterReview, got %v", err)
	}
	// Both basis_file_id and basis_text rejected.
	pHuman := p
	pHuman.ReviewOrigin = "human_interactive"
	if _, err := svc.CharacterReview(context.Background(), pHuman, CharacterReviewRequest{
		ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
		FileIDs: []string{dramaID(13)}, BasisFileID: dramaID(14), BasisText: &text,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for dual basis, got %v", err)
	}
	// Empty file_ids or duplicate file_ids rejected.
	if _, err := svc.CharacterReview(context.Background(), pHuman, CharacterReviewRequest{
		ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
		FileIDs: []string{dramaID(13), dramaID(13)}, BasisText: &text,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for duplicate file_ids, got %v", err)
	}
	// CharacterImport rejects self-import, empty source_file_ids, bad key, invalid UUIDs.
	for name, req := range map[string]CharacterImportRequest{
		"self project": {
			ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
			SourceProjectID: dramaID(10), SourceRevisionID: dramaID(14), SourceCharacterKey: "p1", SourceFileIDs: []string{dramaID(15)},
		},
		"duplicate source files": {
			ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
			SourceProjectID: dramaID(13), SourceRevisionID: dramaID(14), SourceCharacterKey: "p1", SourceFileIDs: []string{dramaID(15), dramaID(15)},
		},
		"invalid character key": {
			ProjectID: dramaID(10), ExpectedRevisionID: dramaID(11), CommitID: dramaID(12),
			SourceProjectID: dramaID(13), SourceRevisionID: dramaID(14), SourceCharacterKey: "../bad", SourceFileIDs: []string{dramaID(15)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.CharacterImport(context.Background(), pHuman, req); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected ErrInvalid for %s, got %v", name, err)
			}
		})
	}
}

func TestCharacterBridgeHTTPAndMCPRoutesRejectUnknownFields(t *testing.T) {
	token := strings.Repeat("t", 32)
	h, err := (&Service{}).HTTPHandler(token)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		body   string
		origin string
		want   int
	}{
		{"/internal/v1/project/character_import", `{"unknown":1}`, "human_interactive", http.StatusBadRequest},
		{"/internal/v1/project/character_review", `{"project_id":"` + dramaID(10) + `","expected_revision_id":"` + dramaID(11) + `","commit_id":"` + dramaID(12) + `","file_ids":["` + dramaID(13) + `"],"basis_text":"ok"}`, "agent", http.StatusForbidden},
		{"/internal/v1/project/character_review", `{"unknown":1}`, "human_interactive", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Organization-Id", dramaID(1))
		req.Header.Set("X-User-Id", dramaID(2))
		req.Header.Set("X-Request-Id", dramaID(3))
		req.Header.Set("X-Review-Origin", tc.origin)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("%s: status=%d, want %d (body=%s)", tc.path, w.Code, tc.want, w.Body.String())
		}
	}
	// MCP tool list exposes project.character_import and never exposes character_review.
	foundImport := false
	for _, tool := range MCPTools() {
		if tool.Name == "project.character_import" {
			foundImport = true
		}
		if tool.Name == "project.character_review" {
			t.Fatal("human-only character_review should not be exposed as an agent MCP tool")
		}
	}
	if !foundImport {
		t.Fatal("project.character_import missing from MCPTools")
	}
}

func TestCharacterContentRejectsClientForgedReviewsOrImports(t *testing.T) {
	svc := &Service{}
	p := Principal{OrganizationID: dramaID(1), SubjectID: dramaID(2), RequestID: dramaID(3)}
	ref := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(101), VersionID: dramaID(102)}
	basisRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(103), VersionID: dramaID(104)}
	sum := sha256.Sum256([]byte("png"))
	sha := hex.EncodeToString(sum[:])
	m := Manifest{
		ProjectID: dramaID(10),
		Category:  "character",
		Files: []File{
			{ID: dramaID(20), Path: "portrait.png", Role: "reference", Content: ref},
			{ID: dramaID(21), Path: "reviews/basis.md", Role: "record", Content: basisRef},
		},
	}
	forgedReview := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "character",
		"character": contentObject{
			"name":             "女刺客",
			"portrait_file_id": dramaID(20),
			"reference_reviews": []any{
				contentObject{
					"key":           "forged",
					"approved_by":   p.SubjectID,
					"approved_at":   "2026-12-03T01:00:00Z",
					"basis_file_id": dramaID(21),
					"files": []any{
						contentObject{
							"file_id":     dramaID(20),
							"content_ref": contentObject{"store_id": ref.StoreID, "artifact_id": ref.ArtifactID, "version_id": ref.VersionID},
							"sha256":      sha,
						},
					},
				},
			},
		},
	}
	raw, _ := json.Marshal(forgedReview)
	if err := svc.checkCharacterRevision(context.Background(), p, m, "", raw, preparePlan{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("forged reference_reviews was not rejected with ErrForbidden: %v", err)
	}

	forgedImport := contentObject{
		"schema_version": 1,
		"kind":           "project-content",
		"category":       "character",
		"character": contentObject{
			"name":             "女刺客",
			"portrait_file_id": dramaID(20),
			"import_sources": []any{
				contentObject{
					"key":                  "forged_imp",
					"source_project_id":    dramaID(30),
					"source_revision_id":   dramaID(31),
					"source_character_key": "p1",
					"imported_at":          "2026-12-03T01:00:00Z",
					"imported_by":          p.SubjectID,
					"files": []any{
						contentObject{
							"source_file_id":     dramaID(32),
							"source_sha256":      sha,
							"target_file_id":     dramaID(20),
							"target_content_ref": contentObject{"store_id": ref.StoreID, "artifact_id": ref.ArtifactID, "version_id": ref.VersionID},
						},
					},
				},
			},
		},
	}
	rawImp, _ := json.Marshal(forgedImport)
	if err := svc.checkCharacterRevision(context.Background(), p, m, "", rawImp, preparePlan{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("forged import_sources was not rejected with ErrForbidden: %v", err)
	}
}

type stubCharacterSourceArtifact struct {
	meta map[ContentRef]ContentVersion
}

func (a *stubCharacterSourceArtifact) Write(context.Context, Principal, string, TextWrite) (ContentVersion, error) {
	return ContentVersion{}, ErrInvalid
}
func (a *stubCharacterSourceArtifact) WriteAssetManifest(context.Context, Principal, string, string, TextWrite) (ContentVersion, error) {
	return ContentVersion{}, ErrInvalid
}
func (a *stubCharacterSourceArtifact) Metadata(_ context.Context, _ Principal, ref ContentRef, _ Access) (ContentVersion, error) {
	v, ok := a.meta[ref]
	if !ok {
		return ContentVersion{}, ErrNotFound
	}
	return v, nil
}
func (a *stubCharacterSourceArtifact) Read(context.Context, Principal, ContentRef, Access, int64) ([]byte, error) {
	return nil, ErrInvalid
}
func (a *stubCharacterSourceArtifact) Retain(context.Context, Principal, RetentionOwner, []ContentRef) error {
	return nil
}

func TestValidateCharacterSourceAcceptsUnreviewedImageAndRejectsNonImage(t *testing.T) {
	org := dramaID(1)
	p := Principal{OrganizationID: org, SubjectID: dramaID(2), RequestID: dramaID(3)}
	srcProj := dramaID(10)
	srcRev := dramaID(11)
	targetProj := dramaID(12)

	imgRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(101), VersionID: dramaID(102)}
	mdRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(103), VersionID: dramaID(104)}
	emptyImgRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(105), VersionID: dramaID(106)}
	wrongOrgRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(107), VersionID: dramaID(108)}
	badRefMismatch := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(109), VersionID: dramaID(110)}
	otherRef := ContentRef{StoreID: dramaID(100), ArtifactID: dramaID(109), VersionID: dramaID(111)}
	validSHA := strings.Repeat("b", 64)

	imgFile := File{ID: dramaID(20), Path: "references/portrait.png", Role: "reference", Content: imgRef}
	mdFile := File{ID: dramaID(21), Path: "README.md", Role: "entry", Content: mdRef}
	emptyImgFile := File{ID: dramaID(22), Path: "references/empty.png", Role: "reference", Content: emptyImgRef}
	wrongOrgFile := File{ID: dramaID(23), Path: "references/other-org.png", Role: "reference", Content: wrongOrgRef}
	mismatchFile := File{ID: dramaID(24), Path: "references/mismatch.png", Role: "reference", Content: badRefMismatch}

	origin := Manifest{
		ProjectID: srcProj,
		Category:  "character",
		Files:     []File{imgFile, mdFile, emptyImgFile, wrongOrgFile, mismatchFile},
	}
	filesMap := map[string]File{}
	for _, f := range origin.Files {
		filesMap[f.ID] = f
	}
	cache := map[string]*characterSourceCacheEntry{
		srcProj + ":" + srcRev: {origin: origin, files: filesMap},
	}
	art := &stubCharacterSourceArtifact{
		meta: map[ContentRef]ContentVersion{
			imgRef:         {ContentRef: imgRef, OrganizationID: org, MIME: "image/png", Size: 2048, SHA256: validSHA},
			mdRef:          {ContentRef: mdRef, OrganizationID: org, MIME: "text/markdown", Size: 128, SHA256: validSHA},
			emptyImgRef:    {ContentRef: emptyImgRef, OrganizationID: org, MIME: "image/png", Size: 0, SHA256: validSHA},
			wrongOrgRef:    {ContentRef: wrongOrgRef, OrganizationID: dramaID(99), MIME: "image/png", Size: 1024, SHA256: validSHA},
			badRefMismatch: {ContentRef: otherRef, OrganizationID: org, MIME: "image/png", Size: 1024, SHA256: validSHA},
		},
	}
	svc := &Service{content: art}

	// A04: Image in fixed source revision without reference_reviews must be accepted.
	okSrc := contentObject{
		"project_id":         srcProj,
		"revision_id":        srcRev,
		"reference_file_ids": []any{imgFile.ID},
	}
	if err := svc.validateCharacterSource(context.Background(), p, targetProj, "music/mvs/mv_1/cast/haruko/character_source", okSrc, cache); err != nil {
		t.Fatalf("unreviewed image reference should be accepted under A04, got: %v", err)
	}

	// Negative cases: non-image, zero-size image, cross-org artifact, ContentRef mismatch, missing file_id.
	for name, fid := range map[string]string{
		"non-image markdown":    mdFile.ID,
		"zero-size image":       emptyImgFile.ID,
		"wrong organization":    wrongOrgFile.ID,
		"content_ref mismatch":  mismatchFile.ID,
		"missing from manifest": dramaID(299),
	} {
		t.Run(name, func(t *testing.T) {
			src := contentObject{
				"project_id":         srcProj,
				"revision_id":        srcRev,
				"reference_file_ids": []any{fid},
			}
			if err := svc.validateCharacterSource(context.Background(), p, targetProj, "globals/c1/character_source", src, cache); !errors.Is(err, ErrInvalid) {
				t.Fatalf("case %q expected ErrInvalid, got %v", name, err)
			}
		})
	}
}
