package project

import (
	"context"
	"strings"
)

type deliveryImport struct {
	ProjectID string     `json:"project_id"`
	Revision  string     `json:"expected_revision_id"`
	Commit    string     `json:"commit_id"`
	Episode   string     `json:"episode_key,omitempty"`
	Kind      string     `json:"kind"`
	Filename  string     `json:"filename"`
	Ref       ContentRef `json:"content_ref"`
	SHA256    string     `json:"sha256"`
}

func (r deliveryImport) valid() bool {
	if !ValidID(r.ProjectID) || !ValidID(r.Revision) || !ValidID(r.Commit) || !r.Ref.Valid() || len(r.SHA256) != 64 || strings.Trim(r.SHA256, "0123456789abcdef") != "" {
		return false
	}
	if !validText(r.Filename) || strings.Contains(r.Filename, "/") || PortablePath(r.Filename) != nil {
		return false
	}
	return r.Kind == "master" || r.Kind == "edit" || r.Kind == "project" || r.Kind == "other"
}

func (r deliveryImport) receipt(v ContentVersion, p Principal) bool {
	return v.SchemaVersion == 2 && v.ContentRef == r.Ref && v.SHA256 == r.SHA256 && v.Size > 0 && v.Size <= 64<<20 && v.CreatedBy == p.SubjectID && v.OrganizationID == p.OrganizationID && v.Source == (Source{Kind: "user_import", ProjectID: r.ProjectID})
}

// Human imports are independent outputs. They do not change a specialist's
// selection or manufacture a review decision or customer delivery receipt.
func (r deliveryImport) attach(doc publicationDocument) (CommitRequest, File, error) {
	drama := objectOf(doc.Root["ai_short_drama"])
	if !r.valid() || drama == nil || doc.Opened.ProjectID != r.ProjectID || doc.Opened.RevisionID != r.Revision ||
		(r.Episode != "" && uniqueDramaObject(drama["episodes"], r.Episode) == nil) {
		return CommitRequest{}, File{}, ErrInvalid
	}
	key := "upload_" + strings.ReplaceAll(r.Commit, "-", "")
	for _, v := range listOf(drama["deliverables"]) {
		if str(objectOf(v)["key"]) == key {
			return CommitRequest{}, File{}, ErrConflict
		}
	}
	file := File{ID: newID(), Role: "deliverable", Path: "deliverables/" + r.Kind + "/" + r.Commit + "/" + r.Filename, Content: r.Ref}
	entry := contentObject{"key": key, "title": r.Filename, "file_ids": []any{file.ID}}
	if r.Episode != "" {
		entry["episode_key"] = r.Episode
	}
	drama["deliverables"] = append(listOf(drama["deliverables"]), entry)
	request, err := doc.commit(r.Commit)
	return request, file, err
}

func (s *Service) importDelivery(ctx context.Context, p Principal, r deliveryImport) (Result, error) {
	if !p.Valid() || p.ReviewOrigin != "human_interactive" {
		return Result{}, ErrForbidden
	}
	if !r.valid() {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	v, err := s.content.Metadata(ctx, p, r.Ref, Access{})
	if err != nil {
		return Result{}, err
	}
	if !r.receipt(v, p) {
		return Result{}, ErrForbidden
	}
	doc, err := s.publicationDocument(ctx, p, r.ProjectID, r.Revision)
	if err != nil {
		return Result{}, err
	}
	request, file, err := r.attach(doc)
	if err != nil {
		return Result{}, err
	}
	return s.commitPrepared(ctx, p, request, r, false, func(previous Manifest, request CommitRequest) (preparePlan, error) {
		if err := dashboardEditDocument(request, previous); err != nil {
			return preparePlan{}, err
		}
		// The new file ID is allocated here by Project. The existing change path
		// validates the combined inventory and keeps the original revision intact.
		previous.Files = append(append([]File{}, previous.Files...), file)
		return changedWithInlineLimit(previous, request, MaxManifestBytes)
	})
}
