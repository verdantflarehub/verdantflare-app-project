package project

import (
	"context"
	"slices"
	"strings"
)

type deliveryImport struct {
	ProjectID string     `json:"project_id"`
	Revision  string     `json:"expected_revision_id"`
	Commit    string     `json:"commit_id"`
	Episode   string     `json:"episode_key,omitempty"`
	Kind      string     `json:"kind"`
	Filename  string     `json:"filename"`
	Ref       ContentRef `json:"content_ref,omitzero"`
	MediaID   string     `json:"artifact_id,omitempty"`
	SHA256    string     `json:"sha256"`
}

func (r deliveryImport) valid() bool {
	if r.MediaID != "" {
		version, ok := strings.CutPrefix(r.MediaID, "vfa1_")
		if !ok || !ValidID(version) || r.Ref != (ContentRef{}) {
			return false
		}
	} else if !r.Ref.Valid() {
		return false
	}
	if !ValidID(r.ProjectID) || !ValidID(r.Revision) || !ValidID(r.Commit) || len(r.SHA256) != 64 || strings.Trim(r.SHA256, "0123456789abcdef") != "" {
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

// A media upload can hit a verified Video original instead of creating a
// user_import. Only the explicit episode master may reuse that fixed take.
func (r deliveryImport) selectedOriginal(doc publicationDocument, v ContentVersion) bool {
	m := doc.Opened.Manifest
	w, err := readWorkbench(m)
	if err != nil || !slices.Contains(m.RunRefs, RunRef{ServiceID: v.Source.ServiceID, RunID: v.Source.RunID}) {
		return false
	}
	owners := dramaOwners(objectOf(doc.Root["ai_short_drama"]))
	for object, row := range w {
		pin := row["selected"]
		if !pin.Human || pin.FileVersion != v.VersionID || !ValidID(pin.Value) ||
			!strings.HasPrefix(object, "shot/"+r.Episode+"/") ||
			!strings.Contains(row["generation"].CandidateInputs[v.VersionID], "|"+object+"|") {
			continue
		}
		keys := strings.Split(object, "/")
		if len(keys) != 4 {
			return false
		}
		c := dramaClip{Episode: r.Episode, Scene: keys[2], Shot: keys[3]}
		shot := owners["episodes/"+c.Episode+"/scenes/"+c.Scene+"/shots/"+c.Shot]
		if shot["selected_result_file_id"] != pin.Value || !hasString(shot["result_file_ids"], pin.Value) {
			return false
		}
		source, err := dramaSource(owners, c, m, v.ContentRef, "")
		return err == nil && source == pin.Value
	}
	return false
}

// Human imports are independent outputs. They do not change a specialist's
// selection or manufacture a review decision or customer delivery receipt.
func (r deliveryImport) attach(doc publicationDocument) (CommitRequest, File, error) {
	drama := objectOf(doc.Root["ai_short_drama"])
	if !r.valid() || !r.Ref.Valid() || drama == nil || doc.Opened.ProjectID != r.ProjectID || doc.Opened.RevisionID != r.Revision ||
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
	var v ContentVersion
	var err error
	fixedMedia := r.MediaID != ""
	if fixedMedia {
		resolver, ok := s.content.(interface {
			ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
		})
		if !ok {
			return Result{}, ErrDependency
		}
		v, err = resolver.ResolveDeliveryMedia(ctx, p, r.ProjectID, r.MediaID)
		if err == nil && (!v.ContentRef.Valid() || "vfa1_"+v.VersionID != r.MediaID) {
			return Result{}, ErrForbidden
		}
		// Canonicalize to the same immutable reference for the existing commit digest.
		r.Ref = v.ContentRef
		r.MediaID = ""
	} else {
		v, err = s.content.Metadata(ctx, p, r.Ref, Access{})
	}
	if err != nil {
		return Result{}, err
	}
	reuse := fixedMedia && r.Kind == "master" && r.Episode != "" && v.SHA256 == r.SHA256 && v.Size <= 64<<20 &&
		ownShotOutput(v, p, r.ProjectID, r.Ref)
	if !reuse && !r.receipt(v, p) {
		return Result{}, ErrForbidden
	}
	doc, err := s.publicationDocument(ctx, p, r.ProjectID, r.Revision)
	if err != nil {
		return Result{}, err
	}
	if reuse && !r.selectedOriginal(doc, v) {
		return Result{}, ErrTargetMismatch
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
