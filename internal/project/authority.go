package project

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type Permission struct {
	Action  string          `json:"action"`
	Source  *Source         `json:"source,omitempty"`
	Version *ContentVersion `json:"version,omitempty"`
	Owner   *RetentionOwner `json:"owner,omitempty"`
	Access  *Access         `json:"access,omitempty"`
}

// A task may also emit metadata or reports. Only finished media from the
// four creation services can use organization visibility without membership.
func creationMedia(v *ContentVersion) bool {
	if v.Source.Kind != "task_output" || v.Source.RunID == "" {
		return false
	}
	switch v.Source.ServiceID {
	case "image":
		return v.MIME == "image/png" || v.MIME == "image/jpeg" || v.MIME == "image/webp"
	case "video":
		return v.MIME == "video/mp4"
	case "music":
		return v.MIME == "audio/wav" || v.MIME == "audio/mpeg"
	case "speech":
		return v.MIME == "audio/wav" || v.MIME == "audio/x-wav"
	}
	return false
}

func (s *Service) AuthorizeArtifact(ctx context.Context, p Principal, permission Permission) error {
	if !p.Valid() {
		return ErrForbidden
	}
	switch permission.Action {
	case "write":
		source := permission.Source
		if source == nil || permission.Version != nil || permission.Owner != nil || permission.Access != nil {
			return ErrForbidden
		}
		if source.WorldDraftID != "" || source.WorldDraftRevisionID != "" || source.Kind == "asset_manifest" {
			return ErrForbidden
		}
		if source.Kind != "user_edit" && source.Kind != "user_import" && source.Kind != "legacy_import" {
			return ErrForbidden
		}
		return writable(ctx, s.db, p, source.ProjectID)
	case "read", "delete":
		v := permission.Version
		a := permission.Access
		if v == nil || a == nil || permission.Source != nil || permission.Owner != nil || !v.ContentRef.Valid() || v.OrganizationID != p.OrganizationID {
			return ErrForbidden
		}
		if a.WorldDraftID != "" || a.WorldDraftRevisionID != "" {
			return ErrForbidden
		}
		if (permission.Action == "delete" || *a == (Access{})) && (v.Source.WorldDraftID != "" || v.Source.WorldDraftRevisionID != "") {
			return ErrForbidden
		}
		if permission.Action == "delete" {
			if *a != (Access{}) {
				return ErrForbidden
			}
			member, e := role(ctx, s.db, p, v.Source.ProjectID)
			if e != nil {
				return e
			}
			if member != "owner" {
				return ErrForbidden
			}
			return nil
		}
		if a.AssetID != "" || a.AssetVersionID != "" {
			return ErrForbidden
		}
		if *a == (Access{}) {
			if !creationMedia(v) {
				_, err := role(ctx, s.db, p, v.Source.ProjectID)
				return err
			}
			_, err := s.readRevision(ctx, p, OpenRequest{ProjectID: v.Source.ProjectID})
			return err
		}
		if !ValidID(a.ProjectID) || !ValidID(a.RevisionID) {
			return ErrForbidden
		}
		if _, e := s.readRevision(ctx, p, OpenRequest{ProjectID: a.ProjectID, RevisionID: a.RevisionID}); e != nil {
			return e
		}
		m, ref, e := revision(ctx, s.db, p.OrganizationID, a.ProjectID, a.RevisionID)
		if e != nil {
			return e
		}
		if ref == v.ContentRef {
			return nil
		}
		for _, f := range m.Files {
			if f.Content == v.ContentRef {
				return nil
			}
		}
		return ErrForbidden
	case "retain", "retain_content", "inspect_retention", "release":
		o := permission.Owner
		if o != nil && o.Kind == "asset_version" {
			return ErrForbidden
		}
		if o == nil || o.Kind != "project_revision" || !ValidID(o.ID) || !ValidID(o.CommitID) || permission.Source != nil || permission.Access != nil {
			return ErrForbidden
		}
		if (permission.Action == "retain_content") != (permission.Version != nil) {
			return ErrForbidden
		}
		var id string
		e := s.db.QueryRow(ctx, "SELECT project_id::text FROM studio.project_commits WHERE organization_id=$1 AND revision_id=$2 AND commit_id=$3", p.OrganizationID, o.ID, o.CommitID).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		member, e := role(ctx, s.db, p, id)
		if e != nil {
			return e
		}
		c, e := loadCommit(ctx, s.db, p.OrganizationID, id, o.CommitID)
		if e != nil {
			return e
		}
		if p.SubjectID != c.Actor && member != "owner" {
			return ErrForbidden
		}
		if permission.Action == "inspect_retention" {
			return nil
		}
		if member != "owner" && member != "editor" {
			return ErrForbidden
		}
		if permission.Action == "release" {
			if c.State != "failed" && c.State != "conflict" {
				return ErrForbidden
			}
			var exists bool
			e = s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM studio.project_revisions WHERE revision_id=$1)", o.ID).Scan(&exists)
			if e != nil {
				return e
			}
			if exists {
				return ErrForbidden
			}
			return nil
		}
		if c.State != "preparing" && c.State != "committed" {
			return ErrForbidden
		}
		if c.Plan.ManifestRef == nil || len(c.Plan.Refs) == 0 {
			return ErrForbidden
		}
		if permission.Action == "retain" {
			return nil
		}
		if permission.Version.OrganizationID != p.OrganizationID {
			return ErrForbidden
		}
		for _, ref := range c.Plan.Refs {
			if ref == permission.Version.ContentRef {
				// A preparation plan fixes the set; it is not itself a content
				// grant. Recheck the actual source or a prior published revision.
				if _, err := role(ctx, s.db, p, permission.Version.Source.ProjectID); err == nil {
					return nil
				} else if !errors.Is(err, ErrForbidden) {
					return err
				}
				if c.Expected != "" {
					a := Access{ProjectID: id, RevisionID: c.Expected}
					if err := s.AuthorizeArtifact(ctx, p, Permission{Action: "read", Version: permission.Version, Access: &a}); err == nil {
						return nil
					} else if !errors.Is(err, ErrForbidden) && !errors.Is(err, ErrNotFound) {
						return err
					}
				}
				return s.authorizeDependencyContent(ctx, p, c.Plan.Manifest.AssetRefs, ref)
			}
		}
		return ErrForbidden
	}
	return ErrForbidden
}
