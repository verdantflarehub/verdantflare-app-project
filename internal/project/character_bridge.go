package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxCharacterBridgeFiles          = 64
	maxCharacterExtensionResultFiles = 99
	maxImportImageBytes              = 32 << 20
)

var (
	characterKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	sha256HexPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type CharacterReviewRequest struct {
	ProjectID          string   `json:"project_id"`
	ExpectedRevisionID string   `json:"expected_revision_id"`
	CommitID           string   `json:"commit_id"`
	FileIDs            []string `json:"file_ids"`
	BasisFileID        string   `json:"basis_file_id,omitempty"`
	BasisText          *string  `json:"basis_text,omitempty"`
}

type CharacterReviewFile struct {
	FileID     string     `json:"file_id"`
	ContentRef ContentRef `json:"content_ref"`
	SHA256     string     `json:"sha256"`
}

type CharacterReviewRecord struct {
	Key         string                `json:"key"`
	ApprovedBy  string                `json:"approved_by"`
	ApprovedAt  string                `json:"approved_at"`
	BasisFileID string                `json:"basis_file_id"`
	Files       []CharacterReviewFile `json:"files"`
}

type characterReviewPlan struct {
	Record CharacterReviewRecord `json:"record"`
}

type CharacterImportRequest struct {
	ProjectID          string   `json:"project_id"`
	ExpectedRevisionID string   `json:"expected_revision_id"`
	CommitID           string   `json:"commit_id"`
	SourceProjectID    string   `json:"source_project_id"`
	SourceRevisionID   string   `json:"source_revision_id"`
	SourceCharacterKey string   `json:"source_character_key"`
	SourceFileIDs      []string `json:"source_file_ids"`
	CharacterName      string   `json:"character_name,omitempty"`
}

type CharacterImportFile struct {
	SourceFileID     string     `json:"source_file_id"`
	SourceSHA256     string     `json:"source_sha256"`
	TargetFileID     string     `json:"target_file_id"`
	TargetContentRef ContentRef `json:"target_content_ref"`
}

type CharacterImportRecord struct {
	Key                string                `json:"key"`
	SourceProjectID    string                `json:"source_project_id"`
	SourceRevisionID   string                `json:"source_revision_id"`
	SourceCharacterKey string                `json:"source_character_key"`
	ImportedAt         string                `json:"imported_at"`
	ImportedBy         string                `json:"imported_by"`
	Files              []CharacterImportFile `json:"files"`
}

type binaryImport struct {
	WriteID          string      `json:"write_id"`
	TargetFileID     string      `json:"target_file_id"`
	SourceProjectID  string      `json:"source_project_id"`
	SourceRevisionID string      `json:"source_revision_id"`
	SourceFileID     string      `json:"source_file_id"`
	SourceContentRef ContentRef  `json:"source_content_ref"`
	SourceSHA256     string      `json:"source_sha256"`
	MIME             string      `json:"mime"`
	Size             int64       `json:"size"`
	Label            string      `json:"label"`
	Content          *ContentRef `json:"content_ref,omitempty"`
}

type characterImportPlan struct {
	DocumentFileID     string         `json:"document_file_id"`
	DocumentWriteID    string         `json:"document_write_id"`
	Materialized       bool           `json:"materialized"`
	RecordKey          string         `json:"record_key"`
	GroupKey           string         `json:"group_key"`
	GroupTitle         string         `json:"group_title"`
	CharacterName      string         `json:"character_name"`
	SourceProjectID    string         `json:"source_project_id"`
	SourceRevisionID   string         `json:"source_revision_id"`
	SourceCharacterKey string         `json:"source_character_key"`
	ImportedAt         string         `json:"imported_at"`
	ImportedBy         string         `json:"imported_by"`
	BaseContentJSON    string         `json:"base_content_json"`
	Imports            []binaryImport `json:"imports"`
}

func validUniqueIDs(ids []string, limit int) bool {
	if len(ids) == 0 || len(ids) > limit {
		return false
	}
	seen := map[string]bool{}
	for _, item := range ids {
		if !ValidID(item) || seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func isImageMIME(raw string) bool {
	mt, _, err := mime.ParseMediaType(raw)
	return err == nil && strings.HasPrefix(mt, "image/")
}

func (s *Service) readCharacterDocument(ctx context.Context, p Principal, m Manifest, revisionID string) (contentObject, *File, error) {
	for _, doc := range m.DomainDocuments {
		if doc.Type != "project-content" {
			continue
		}
		for _, f := range m.Files {
			if f.ID == doc.FileID {
				data, err := s.content.Read(ctx, p, f.Content, Access{ProjectID: m.ProjectID, RevisionID: revisionID}, MaxManifestBytes)
				if err != nil {
					return nil, nil, err
				}
				var root contentObject
				if json.Unmarshal(data, &root) != nil || root == nil {
					return nil, nil, ErrInvalid
				}
				copyFile := f
				return root, &copyFile, nil
			}
		}
		return nil, nil, ErrInvalid
	}
	return nil, nil, nil
}

func checkCharacterFiles(root contentObject, files map[string]File) error {
	if cover := str(root["cover_file_id"]); cover != "" {
		if _, ok := files[cover]; !ok {
			return contentError("project-content/cover_file_id", "file not in current manifest")
		}
	}
	char := objectOf(root["character"])
	if char == nil {
		return nil
	}
	for _, key := range []string{"portrait_file_id", "sheet_file_id"} {
		if id := str(char[key]); id != "" {
			if _, ok := files[id]; !ok {
				return contentError("character/"+key, "file not in current manifest")
			}
		}
	}
	for i, rawGroup := range listOf(char["reference_groups"]) {
		group := objectOf(rawGroup)
		for j, rawImg := range listOf(group["images"]) {
			img := objectOf(rawImg)
			if _, ok := files[str(img["file_id"])]; !ok {
				return contentError(fmt.Sprintf("character/reference_groups/%d/images/%d/file_id", i, j), "file not in current manifest")
			}
		}
	}
	if err := checkCurrentFiles(char["extensions"], files, "character/extensions"); err != nil {
		return err
	}
	for i, rawReview := range listOf(char["reference_reviews"]) {
		rev := objectOf(rawReview)
		if _, ok := files[str(rev["basis_file_id"])]; !ok {
			return contentError(fmt.Sprintf("character/reference_reviews/%d/basis_file_id", i), "basis file not in current manifest")
		}
	}
	for i, rawImp := range listOf(char["import_sources"]) {
		imp := objectOf(rawImp)
		for j, rawFile := range listOf(imp["files"]) {
			entry := objectOf(rawFile)
			targetID := str(entry["target_file_id"])
			f, ok := files[targetID]
			if !ok {
				return contentError(fmt.Sprintf("character/import_sources/%d/files/%d/target_file_id", i, j), "target file not in current manifest")
			}
			ref := objectOf(entry["target_content_ref"])
			want := ContentRef{StoreID: str(ref["store_id"]), ArtifactID: str(ref["artifact_id"]), VersionID: str(ref["version_id"])}
			if f.Content != want {
				return contentError(fmt.Sprintf("character/import_sources/%d/files/%d/target_content_ref", i, j), "target content version mismatch")
			}
		}
	}
	return nil
}

func toContentList(v any) []any {
	if v == nil {
		return []any{}
	}
	return listOf(v)
}

func expectedImportRecord(plan *characterImportPlan) (CharacterImportRecord, error) {
	files := make([]CharacterImportFile, 0, len(plan.Imports))
	for _, imp := range plan.Imports {
		if imp.Content == nil || !imp.Content.Valid() {
			return CharacterImportRecord{}, ErrNotReady
		}
		files = append(files, CharacterImportFile{
			SourceFileID:     imp.SourceFileID,
			SourceSHA256:     imp.SourceSHA256,
			TargetFileID:     imp.TargetFileID,
			TargetContentRef: *imp.Content,
		})
	}
	return CharacterImportRecord{
		Key:                plan.RecordKey,
		SourceProjectID:    plan.SourceProjectID,
		SourceRevisionID:   plan.SourceRevisionID,
		SourceCharacterKey: plan.SourceCharacterKey,
		ImportedAt:         plan.ImportedAt,
		ImportedBy:         plan.ImportedBy,
		Files:              files,
	}, nil
}

func (s *Service) checkCharacterRevision(ctx context.Context, p Principal, m Manifest, base string, data []byte, plan preparePlan) error {
	if m.Category != "character" {
		return nil
	}
	var priorChar contentObject
	if base != "" {
		old, _, err := revision(ctx, s.db, p.OrganizationID, m.ProjectID, base)
		if err != nil {
			return err
		}
		priorRoot, _, err := s.readCharacterDocument(ctx, p, old, base)
		if err != nil {
			return err
		}
		priorChar = objectOf(priorRoot["character"])
	}
	priorReviews := toContentList(priorChar["reference_reviews"])
	priorImports := toContentList(priorChar["import_sources"])
	if len(data) == 0 {
		if len(priorReviews) > 0 || len(priorImports) > 0 {
			return ErrForbidden
		}
		return nil
	}
	var root contentObject
	if json.Unmarshal(data, &root) != nil || root == nil {
		return contentError("project-content", "invalid JSON")
	}
	if root["category"] != "character" {
		return contentError("category", "does not match project")
	}
	schema, err := contentSchema()
	if err != nil {
		return fmt.Errorf("compile project-content schema: %w", err)
	}
	if err := schema.Validate(root); err != nil {
		return contentError("project-content", "schema validation failed")
	}
	files := map[string]File{}
	for _, f := range m.Files {
		files[f.ID] = f
	}
	if err := checkCharacterFiles(root, files); err != nil {
		return err
	}
	char := objectOf(root["character"])
	if err := checkCharacterExtensionLimits(priorChar, char); err != nil {
		return err
	}
	currentReviews := toContentList(char["reference_reviews"])
	currentImports := toContentList(char["import_sources"])

	if plan.CharacterReview == nil {
		if !contentEqual(priorReviews, currentReviews) {
			return ErrForbidden
		}
	} else {
		var recordObj any
		rawRec, err := json.Marshal(plan.CharacterReview.Record)
		if err != nil || json.Unmarshal(rawRec, &recordObj) != nil {
			return ErrInvalid
		}
		expectedReviews := append(append([]any{}, priorReviews...), recordObj)
		if !contentEqual(expectedReviews, currentReviews) {
			return ErrForbidden
		}
	}

	if plan.CharacterImport == nil {
		if !contentEqual(priorImports, currentImports) {
			return ErrForbidden
		}
	} else {
		rec, err := expectedImportRecord(plan.CharacterImport)
		if err != nil {
			return err
		}
		var recordObj any
		rawRec, err := json.Marshal(rec)
		if err != nil || json.Unmarshal(rawRec, &recordObj) != nil {
			return ErrInvalid
		}
		expectedImports := append(append([]any{}, priorImports...), recordObj)
		if !contentEqual(expectedImports, currentImports) {
			return ErrForbidden
		}
	}
	return nil
}

// approvedCharacterFiles extracts reference files in a fixed character revision
// that have valid server-recorded approval evidence bound to their exact content version and digest.
func approvedCharacterFiles(char contentObject, origin Manifest) (map[string]CharacterReviewFile, error) {
	files := map[string]File{}
	for _, f := range origin.Files {
		files[f.ID] = f
	}
	approved := map[string]CharacterReviewFile{}
	for _, rawRev := range listOf(char["reference_reviews"]) {
		rev := objectOf(rawRev)
		if !ValidID(str(rev["approved_by"])) {
			continue
		}
		if _, err := time.Parse(time.RFC3339, str(rev["approved_at"])); err != nil {
			continue
		}
		basisID := str(rev["basis_file_id"])
		if _, ok := files[basisID]; !ok {
			continue
		}
		for _, rawEntry := range listOf(rev["files"]) {
			entry := objectOf(rawEntry)
			fid := str(entry["file_id"])
			sha := str(entry["sha256"])
			refObj := objectOf(entry["content_ref"])
			ref := ContentRef{StoreID: str(refObj["store_id"]), ArtifactID: str(refObj["artifact_id"]), VersionID: str(refObj["version_id"])}
			originFile, ok := files[fid]
			if !ok || !ref.Valid() || !sha256HexPattern.MatchString(sha) || originFile.Content != ref {
				continue
			}
			approved[fid] = CharacterReviewFile{FileID: fid, ContentRef: ref, SHA256: sha}
		}
	}
	return approved, nil
}

type characterSourceCacheEntry struct {
	origin   Manifest
	files    map[string]File
	approved map[string]CharacterReviewFile
}

func checkCharacterExtensionLimits(priorChar, currentChar contentObject) error {
	if currentChar == nil {
		return nil
	}
	priorExts := map[string]contentObject{}
	if priorChar != nil {
		var err error
		priorExts, err = indexObjects(priorChar["extensions"], "character/extensions")
		if err != nil {
			return err
		}
	}
	if _, err := indexObjects(currentChar["extensions"], "character/extensions"); err != nil {
		return err
	}
	for _, rawExt := range listOf(currentChar["extensions"]) {
		ext := objectOf(rawExt)
		key := str(ext["key"])
		if len(listOf(ext["result_file_ids"])) <= maxCharacterExtensionResultFiles {
			continue
		}
		if priorExt := priorExts[key]; priorExt != nil && contentEqual(priorExt["result_file_ids"], ext["result_file_ids"]) {
			continue
		}
		return contentError("character/extensions/"+key+"/result_file_ids", "单本写真集最多 99 张结果图")
	}
	return nil
}

func (s *Service) validateCharacterSource(ctx context.Context, p Principal, targetProjectID, fieldPath string, cs contentObject, cache map[string]*characterSourceCacheEntry) error {
	srcProjectID := str(cs["project_id"])
	srcRevisionID := str(cs["revision_id"])
	if !ValidID(srcProjectID) || !ValidID(srcRevisionID) || srcProjectID == targetProjectID {
		return contentError(fieldPath, "invalid source locator")
	}
	rawRefs := listOf(cs["reference_file_ids"])
	refIDs := make([]string, 0, len(rawRefs))
	for _, item := range rawRefs {
		refIDs = append(refIDs, str(item))
	}
	if !validUniqueIDs(refIDs, maxCharacterBridgeFiles) {
		return contentError(fieldPath, "invalid reference_file_ids")
	}
	if cache == nil {
		cache = map[string]*characterSourceCacheEntry{}
	}
	cacheKey := srcProjectID + ":" + srcRevisionID
	entry, ok := cache[cacheKey]
	if !ok {
		if _, err := role(ctx, s.db, p, srcProjectID); err != nil {
			return err
		}
		origin, _, err := revision(ctx, s.db, p.OrganizationID, srcProjectID, srcRevisionID)
		if err != nil {
			return err
		}
		if origin.Category != "character" {
			return contentError(fieldPath, "source project is not character")
		}
		root, _, err := s.readCharacterDocument(ctx, p, origin, srcRevisionID)
		if err != nil {
			return err
		}
		char := objectOf(root["character"])
		if char == nil {
			return contentError(fieldPath, "source revision has no character content")
		}
		approved, err := approvedCharacterFiles(char, origin)
		if err != nil {
			return err
		}
		originFiles := map[string]File{}
		for _, f := range origin.Files {
			originFiles[f.ID] = f
		}
		entry = &characterSourceCacheEntry{origin: origin, files: originFiles, approved: approved}
		cache[cacheKey] = entry
	}
	for _, fid := range refIDs {
		originFile, exists := entry.files[fid]
		if !exists {
			return contentError(fieldPath, "reference file not in fixed source revision")
		}
		approvedEntry, isApproved := entry.approved[fid]
		if !isApproved {
			return contentError(fieldPath, "reference file is not approved in fixed source revision")
		}
		version, err := s.content.Metadata(ctx, p, originFile.Content, Access{ProjectID: srcProjectID, RevisionID: srcRevisionID})
		if err != nil {
			return err
		}
		if version.ContentRef != approvedEntry.ContentRef || version.OrganizationID != p.OrganizationID || version.SHA256 != approvedEntry.SHA256 || !isImageMIME(version.MIME) || version.Size <= 0 {
			return contentError(fieldPath, "reference file digest or media type does not match approval")
		}
	}
	return nil
}

func (s *Service) checkDramaCharacterSources(ctx context.Context, p Principal, m Manifest, priorDrama, currentDrama contentObject) error {
	if currentDrama == nil {
		return nil
	}
	priorGlobals := map[string]contentObject{}
	if priorDrama != nil {
		var err error
		priorGlobals, err = indexObjects(priorDrama["globals"], "globals")
		if err != nil {
			return err
		}
	}
	cache := map[string]*characterSourceCacheEntry{}
	for _, raw := range listOf(currentDrama["globals"]) {
		g := objectOf(raw)
		key := str(g["key"])
		cs := objectOf(g["character_source"])
		if cs == nil {
			continue
		}
		if g["kind"] != "character" {
			return contentError("globals/"+key+"/character_source", "character_source only allowed on character")
		}
		// Preserve unchanged bindings on unrelated edits even if source was revoked or deleted.
		if prior := priorGlobals[key]; prior != nil && contentEqual(prior["character_source"], cs) {
			continue
		}
		if err := s.validateCharacterSource(ctx, p, m.ProjectID, "globals/"+key+"/character_source", cs, cache); err != nil {
			return err
		}
	}
	return nil
}

// CharacterReview records a human-interactive approval covering fixed image files
// in a character design project revision. Agents and ordinary commits cannot forge it.
func (s *Service) CharacterReview(ctx context.Context, p Principal, r CharacterReviewRequest) (Result, error) {
	if !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) || !validUniqueIDs(r.FileIDs, maxCharacterBridgeFiles) {
		return Result{}, ErrInvalid
	}
	hasBasisFile := r.BasisFileID != ""
	hasBasisText := r.BasisText != nil
	if hasBasisFile == hasBasisText {
		return Result{}, ErrInvalid
	}
	if hasBasisFile && !ValidID(r.BasisFileID) {
		return Result{}, ErrInvalid
	}
	if hasBasisText && (strings.TrimSpace(*r.BasisText) == "" || len(*r.BasisText) > 1<<20 || !utf8.ValidString(*r.BasisText)) {
		return Result{}, ErrInvalid
	}
	if !p.Valid() {
		return Result{}, ErrForbidden
	}
	if reviewOrigin(p) != "human_interactive" {
		return Result{}, ErrForbidden
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	hash, err := digest(r)
	if err != nil {
		return Result{}, ErrInvalid
	}
	prior, err := loadCommit(ctx, s.db, p.OrganizationID, r.ProjectID, r.CommitID)
	if err == nil {
		if prior.Actor != p.SubjectID {
			return Result{}, ErrForbidden
		}
		if prior.Hash != hash || prior.Plan.CharacterReview == nil {
			return Result{}, ErrIdempotency
		}
		return s.resume(ctx, p, r.ProjectID, r.CommitID)
	}
	if !errors.Is(err, ErrNotFound) {
		return Result{}, err
	}
	previous, _, err := revision(ctx, s.db, p.OrganizationID, r.ProjectID, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	if previous.Category != "character" {
		return Result{}, ErrInvalid
	}
	var head string
	if err := s.db.QueryRow(ctx, "SELECT COALESCE(head_revision_id::text,'') FROM studio.projects WHERE organization_id=$1 AND project_id=$2 AND NOT deleted", p.OrganizationID, r.ProjectID).Scan(&head); err != nil {
		return Result{}, err
	}
	if head != r.ExpectedRevisionID {
		return Result{}, &ConflictError{CurrentRevisionID: head}
	}
	fileByID := map[string]File{}
	for _, f := range previous.Files {
		fileByID[f.ID] = f
	}
	reviewFiles := make([]CharacterReviewFile, 0, len(r.FileIDs))
	for _, fid := range r.FileIDs {
		f, ok := fileByID[fid]
		if !ok {
			return Result{}, ErrInvalid
		}
		v, err := s.content.Metadata(ctx, p, f.Content, Access{ProjectID: r.ProjectID, RevisionID: r.ExpectedRevisionID})
		if err != nil {
			return Result{}, err
		}
		if v.ContentRef != f.Content || v.OrganizationID != p.OrganizationID || !sha256HexPattern.MatchString(v.SHA256) || !isImageMIME(v.MIME) || v.Size <= 0 {
			return Result{}, ErrInvalid
		}
		reviewFiles = append(reviewFiles, CharacterReviewFile{FileID: fid, ContentRef: f.Content, SHA256: v.SHA256})
	}
	root, docFile, err := s.readCharacterDocument(ctx, p, previous, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	if root == nil {
		root = contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "character",
			"character":      contentObject{},
		}
	}
	char := objectOf(root["character"])
	if char == nil {
		char = contentObject{}
		root["character"] = char
	}
	rawPrev, err := json.Marshal(previous)
	if err != nil {
		return Result{}, ErrInvalid
	}
	var nextManifest Manifest
	if json.Unmarshal(rawPrev, &nextManifest) != nil {
		return Result{}, ErrInvalid
	}
	writes := []TextWrite{}
	pending := map[string]bool{}
	basisFileID := r.BasisFileID
	if hasBasisFile {
		if _, ok := fileByID[basisFileID]; !ok {
			return Result{}, ErrInvalid
		}
	} else {
		basisFileID = newID()
		basisPath := "reviews/character/" + r.CommitID + ".md"
		for _, f := range nextManifest.Files {
			if PathKey(f.Path) == PathKey(basisPath) {
				basisPath = "reviews/character/" + basisFileID + ".md"
				break
			}
		}
		nextManifest.Files = append(nextManifest.Files, File{ID: basisFileID, Path: basisPath, Role: "record"})
		writes = append(writes, TextWrite{WriteID: newID(), FileID: basisFileID, Text: *r.BasisText, MIME: "text/markdown"})
		pending[basisFileID] = true
	}
	record := CharacterReviewRecord{
		Key:         "rev_" + strings.ReplaceAll(newID(), "-", ""),
		ApprovedBy:  p.SubjectID,
		ApprovedAt:  time.Now().UTC().Format(time.RFC3339),
		BasisFileID: basisFileID,
		Files:       reviewFiles,
	}
	rawRec, err := json.Marshal(record)
	if err != nil {
		return Result{}, ErrInvalid
	}
	var recObj any
	if json.Unmarshal(rawRec, &recObj) != nil {
		return Result{}, ErrInvalid
	}
	char["reference_reviews"] = append(toContentList(char["reference_reviews"]), recObj)
	contentBytes, err := json.Marshal(root)
	if err != nil || len(contentBytes) > MaxManifestBytes {
		return Result{}, ErrTooLarge
	}
	var docFileID string
	if docFile != nil {
		docFileID = docFile.ID
		for i := range nextManifest.Files {
			if nextManifest.Files[i].ID == docFileID {
				nextManifest.Files[i].Content = ContentRef{}
			}
		}
	} else {
		docFileID = newID()
		docPath := uniquePortablePath(nextManifest.Files, "project-content.json")
		nextManifest.Files = append(nextManifest.Files, File{ID: docFileID, Path: docPath, Role: "domain"})
		nextManifest.DomainDocuments = append(nextManifest.DomainDocuments, DomainDocument{Type: "project-content", FileID: docFileID})
	}
	writes = append(writes, TextWrite{WriteID: newID(), FileID: docFileID, Text: string(contentBytes), MIME: "application/json"})
	pending[docFileID] = true
	nextManifest, invalid, err := reconcileSelections(previous, nextManifest, nil, pending)
	if err != nil {
		return Result{}, ErrInvalid
	}
	plan := preparePlan{
		Manifest:        nextManifest,
		Writes:          writes,
		ManifestWriteID: newID(),
		Refs:            []ContentRef{},
		Invalidated:     invalid,
		CharacterReview: &characterReviewPlan{Record: record},
	}
	return s.commitPreparedPlan(ctx, p, r.ProjectID, r.ExpectedRevisionID, r.CommitID, hash, plan, func(c commitRecord) bool {
		return c.Plan.CharacterReview != nil
	})
}

func dramaCharacterOwnedFiles(g contentObject) map[string]bool {
	owned := map[string]bool{}
	for _, id := range listOf(g["file_ids"]) {
		if s := str(id); s != "" {
			owned[s] = true
		}
	}
	for _, id := range listOf(g["reference_file_ids"]) {
		if s := str(id); s != "" {
			owned[s] = true
		}
	}
	for _, rawV := range listOf(g["versions"]) {
		v := objectOf(rawV)
		for _, rawRef := range listOf(v["file_refs"]) {
			if s := str(objectOf(rawRef)["file_id"]); s != "" {
				owned[s] = true
			}
		}
	}
	return owned
}

func uniquePortablePath(existing []File, candidate string) string {
	used := map[string]bool{}
	for _, f := range existing {
		used[PathKey(f.Path)] = true
	}
	if !used[PathKey(candidate)] {
		return candidate
	}
	ext := path.Ext(candidate)
	base := strings.TrimSuffix(candidate, ext)
	for i := 2; i < 10000; i++ {
		next := fmt.Sprintf("%s-%d%s", base, i, ext)
		if !used[PathKey(next)] {
			return next
		}
	}
	return base + "-" + newID() + ext
}

func sanitizeImportFilename(rawPath string, fallback string) string {
	base := path.Base(strings.ReplaceAll(rawPath, "\\", "/"))
	if base == "" || base == "." || base == "/" || PortablePath(base) != nil {
		return fallback
	}
	return base
}

// CharacterImport copies selected image files from a fixed short-drama character revision
// into a target character design project, preserving the source drama revision untouched
// and recording provenance in character.import_sources.
func (s *Service) CharacterImport(ctx context.Context, p Principal, r CharacterImportRequest) (Result, error) {
	if !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) ||
		!ValidID(r.SourceProjectID) || !ValidID(r.SourceRevisionID) ||
		r.ProjectID == r.SourceProjectID ||
		!characterKeyPattern.MatchString(r.SourceCharacterKey) ||
		!validUniqueIDs(r.SourceFileIDs, maxCharacterBridgeFiles) {
		return Result{}, ErrInvalid
	}
	if r.CharacterName != "" && !validText(r.CharacterName) {
		return Result{}, ErrInvalid
	}
	if !p.Valid() {
		return Result{}, ErrForbidden
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	if _, err := role(ctx, s.db, p, r.SourceProjectID); err != nil {
		return Result{}, err
	}
	hash, err := digest(r)
	if err != nil {
		return Result{}, ErrInvalid
	}
	prior, err := loadCommit(ctx, s.db, p.OrganizationID, r.ProjectID, r.CommitID)
	if err == nil {
		if prior.Actor != p.SubjectID {
			return Result{}, ErrForbidden
		}
		if prior.Hash != hash || prior.Plan.CharacterImport == nil {
			return Result{}, ErrIdempotency
		}
		return s.resume(ctx, p, r.ProjectID, r.CommitID)
	}
	if !errors.Is(err, ErrNotFound) {
		return Result{}, err
	}
	targetManifest, _, err := revision(ctx, s.db, p.OrganizationID, r.ProjectID, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	if targetManifest.Category != "character" {
		return Result{}, ErrInvalid
	}
	var head string
	if err := s.db.QueryRow(ctx, "SELECT COALESCE(head_revision_id::text,'') FROM studio.projects WHERE organization_id=$1 AND project_id=$2 AND NOT deleted", p.OrganizationID, r.ProjectID).Scan(&head); err != nil {
		return Result{}, err
	}
	if head != r.ExpectedRevisionID {
		return Result{}, &ConflictError{CurrentRevisionID: head}
	}
	sourceManifest, _, err := revision(ctx, s.db, p.OrganizationID, r.SourceProjectID, r.SourceRevisionID)
	if err != nil {
		return Result{}, err
	}
	if sourceManifest.Category != "ai_short_drama" {
		return Result{}, ErrInvalid
	}
	sourceDrama, err := s.readDramaRevision(ctx, p, sourceManifest, r.SourceRevisionID)
	if err != nil {
		return Result{}, err
	}
	if sourceDrama == nil {
		return Result{}, ErrInvalid
	}
	globals, err := indexObjects(sourceDrama["globals"], "globals")
	if err != nil {
		return Result{}, err
	}
	srcGlobal := globals[r.SourceCharacterKey]
	if srcGlobal == nil || srcGlobal["kind"] != "character" {
		return Result{}, ErrInvalid
	}
	ownedFiles := dramaCharacterOwnedFiles(srcGlobal)
	sourceFileByID := map[string]File{}
	for _, f := range sourceManifest.Files {
		sourceFileByID[f.ID] = f
	}
	rawTarget, err := json.Marshal(targetManifest)
	if err != nil {
		return Result{}, ErrInvalid
	}
	var nextManifest Manifest
	if json.Unmarshal(rawTarget, &nextManifest) != nil {
		return Result{}, ErrInvalid
	}
	pending := map[string]bool{}
	imports := make([]binaryImport, 0, len(r.SourceFileIDs))
	for i, srcID := range r.SourceFileIDs {
		if !ownedFiles[srcID] {
			return Result{}, ErrInvalid
		}
		srcFile, ok := sourceFileByID[srcID]
		if !ok {
			return Result{}, ErrInvalid
		}
		meta, err := s.content.Metadata(ctx, p, srcFile.Content, Access{ProjectID: r.SourceProjectID, RevisionID: r.SourceRevisionID})
		if err != nil {
			return Result{}, err
		}
		if meta.ContentRef != srcFile.Content || meta.OrganizationID != p.OrganizationID || !sha256HexPattern.MatchString(meta.SHA256) || !isImageMIME(meta.MIME) || meta.Size <= 0 || meta.Size > maxImportImageBytes {
			return Result{}, ErrInvalid
		}
		targetFileID := newID()
		fileName := sanitizeImportFilename(srcFile.Path, fmt.Sprintf("ref-%02d.png", i+1))
		targetPath := uniquePortablePath(nextManifest.Files, fmt.Sprintf("references/imported/%s/%02d-%s", r.SourceCharacterKey, i+1, fileName))
		nextManifest.Files = append(nextManifest.Files, File{ID: targetFileID, Path: targetPath, Role: "reference"})
		pending[targetFileID] = true
		imports = append(imports, binaryImport{
			WriteID:          newID(),
			TargetFileID:     targetFileID,
			SourceProjectID:  r.SourceProjectID,
			SourceRevisionID: r.SourceRevisionID,
			SourceFileID:     srcID,
			SourceContentRef: srcFile.Content,
			SourceSHA256:     meta.SHA256,
			MIME:             meta.MIME,
			Size:             meta.Size,
			Label:            strings.TrimSuffix(fileName, path.Ext(fileName)),
		})
	}
	targetRoot, docFile, err := s.readCharacterDocument(ctx, p, targetManifest, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	if targetRoot == nil {
		targetRoot = contentObject{
			"schema_version": 1,
			"kind":           "project-content",
			"category":       "character",
			"character":      contentObject{},
		}
	}
	baseJSON, err := json.Marshal(targetRoot)
	if err != nil {
		return Result{}, ErrInvalid
	}
	var docFileID string
	if docFile != nil {
		docFileID = docFile.ID
		for i := range nextManifest.Files {
			if nextManifest.Files[i].ID == docFileID {
				nextManifest.Files[i].Content = ContentRef{}
			}
		}
	} else {
		docFileID = newID()
		docPath := uniquePortablePath(nextManifest.Files, "project-content.json")
		nextManifest.Files = append(nextManifest.Files, File{ID: docFileID, Path: docPath, Role: "domain"})
		nextManifest.DomainDocuments = append(nextManifest.DomainDocuments, DomainDocument{Type: "project-content", FileID: docFileID})
	}
	pending[docFileID] = true
	nextManifest, invalid, err := reconcileSelections(targetManifest, nextManifest, nil, pending)
	if err != nil {
		return Result{}, ErrInvalid
	}
	charName := strings.TrimSpace(r.CharacterName)
	if charName == "" {
		charName = strings.TrimSpace(str(srcGlobal["name"]))
	}
	if charName == "" {
		charName = targetManifest.Name
	}
	compact := strings.ReplaceAll(newID(), "-", "")
	importPlan := &characterImportPlan{
		DocumentFileID:     docFileID,
		DocumentWriteID:    newID(),
		RecordKey:          "imp_" + compact,
		GroupKey:           "imported_" + compact[:12],
		GroupTitle:         "导入身份参考 · " + charName,
		CharacterName:      charName,
		SourceProjectID:    r.SourceProjectID,
		SourceRevisionID:   r.SourceRevisionID,
		SourceCharacterKey: r.SourceCharacterKey,
		ImportedAt:         time.Now().UTC().Format(time.RFC3339),
		ImportedBy:         p.SubjectID,
		BaseContentJSON:    string(baseJSON),
		Imports:            imports,
	}
	plan := preparePlan{
		Manifest:        nextManifest,
		Writes:          []TextWrite{},
		ManifestWriteID: newID(),
		Refs:            []ContentRef{},
		Invalidated:     invalid,
		CharacterImport: importPlan,
	}
	return s.commitPreparedPlan(ctx, p, r.ProjectID, r.ExpectedRevisionID, r.CommitID, hash, plan, func(c commitRecord) bool {
		return c.Plan.CharacterImport != nil
	})
}

func (s *Service) commitPreparedPlan(ctx context.Context, p Principal, projectID, expectedRevisionID, commitID, hash string, plan preparePlan, matchPlan func(commitRecord) bool) (Result, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(context.Background())
	if err = advisory(ctx, tx, "commit:"+p.OrganizationID+":"+projectID+":"+commitID); err != nil {
		return Result{}, err
	}
	if err = lockActive(ctx, tx, p, projectID); err != nil {
		return Result{}, err
	}
	if err = writable(ctx, tx, p, projectID); err != nil {
		return Result{}, err
	}
	c, err := loadCommit(ctx, tx, p.OrganizationID, projectID, commitID)
	if err == nil {
		if c.Actor != p.SubjectID {
			return Result{}, ErrForbidden
		}
		if c.Hash != hash || !matchPlan(c) {
			return Result{}, ErrIdempotency
		}
	} else if errors.Is(err, ErrNotFound) {
		c = commitRecord{ProjectID: projectID, CommitID: commitID, Actor: p.SubjectID, Hash: hash, Expected: expectedRevisionID, Revision: newID(), Plan: plan}
		if err = s.insertCommit(ctx, tx, p, c); err != nil {
			return Result{}, err
		}
	} else {
		return Result{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Result{}, err
	}
	return s.resume(ctx, p, projectID, commitID)
}

func (s *Service) executeCharacterImport(ctx context.Context, p Principal, c *commitRecord) error {
	impPlan := c.Plan.CharacterImport
	if impPlan == nil {
		return nil
	}
	writer, ok := s.content.(binaryArtifact)
	if !ok {
		return ErrDependency
	}
	for i, item := range impPlan.Imports {
		if item.Content != nil {
			continue
		}
		data, err := s.content.Read(ctx, p, item.SourceContentRef, Access{ProjectID: item.SourceProjectID, RevisionID: item.SourceRevisionID}, maxImportImageBytes)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != item.SourceSHA256 {
			return ErrDependency
		}
		v, err := writer.WriteBytes(ctx, p, c.ProjectID, BinaryWrite{
			WriteID:    item.WriteID,
			FileID:     item.TargetFileID,
			Data:       data,
			MIME:       item.MIME,
			SourceKind: "user_import",
		})
		if err != nil {
			return err
		}
		if !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != c.ProjectID {
			return ErrDependency
		}
		impPlan.Imports[i].Content = &v.ContentRef
		for j := range c.Plan.Manifest.Files {
			if c.Plan.Manifest.Files[j].ID == item.TargetFileID {
				c.Plan.Manifest.Files[j].Content = v.ContentRef
			}
		}
		if err := s.savePlan(ctx, p, *c); err != nil {
			return err
		}
	}
	if impPlan.Materialized {
		return nil
	}
	var root contentObject
	if json.Unmarshal([]byte(impPlan.BaseContentJSON), &root) != nil || root == nil {
		return ErrInvalid
	}
	char := objectOf(root["character"])
	if char == nil {
		char = contentObject{}
		root["character"] = char
	}
	if strings.TrimSpace(str(char["name"])) == "" && impPlan.CharacterName != "" {
		char["name"] = impPlan.CharacterName
	}
	if str(char["portrait_file_id"]) == "" && len(impPlan.Imports) > 0 {
		char["portrait_file_id"] = impPlan.Imports[0].TargetFileID
	}
	images := make([]any, 0, len(impPlan.Imports))
	for i, item := range impPlan.Imports {
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = fmt.Sprintf("参考图 %d", i+1)
		}
		images = append(images, contentObject{
			"key":     fmt.Sprintf("ref_%02d", i+1),
			"label":   label,
			"file_id": item.TargetFileID,
		})
	}
	groups := append(toContentList(char["reference_groups"]), contentObject{
		"key":    impPlan.GroupKey,
		"title":  impPlan.GroupTitle,
		"images": images,
	})
	char["reference_groups"] = groups
	rec, err := expectedImportRecord(impPlan)
	if err != nil {
		return err
	}
	rawRec, err := json.Marshal(rec)
	if err != nil {
		return ErrInvalid
	}
	var recObj any
	if json.Unmarshal(rawRec, &recObj) != nil {
		return ErrInvalid
	}
	char["import_sources"] = append(toContentList(char["import_sources"]), recObj)
	docBytes, err := json.Marshal(root)
	if err != nil || len(docBytes) > MaxManifestBytes {
		return ErrTooLarge
	}
	c.Plan.Writes = append(c.Plan.Writes, TextWrite{
		WriteID: impPlan.DocumentWriteID,
		FileID:  impPlan.DocumentFileID,
		Text:    string(docBytes),
		MIME:    "application/json",
	})
	impPlan.Materialized = true
	return s.savePlan(ctx, p, *c)
}
