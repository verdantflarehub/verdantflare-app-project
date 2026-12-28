package project

import (
	"context"
	"slices"
	"strings"
)

// Resolve outside project locks. Replaying a stored plan does not depend
// on Artifact availability. The transaction still checks actor and digest.
func (s *Service) prepareMediaUpdates(ctx context.Context, p Principal, r CommitRequest) (CommitRequest, *ContentVersion, error) {
	if r.Changes == nil || r.Changes.UpsertFiles == nil || !slices.ContainsFunc(*r.Changes.UpsertFiles, func(f FileUpdate) bool {
		return f.MediaID != "" || f.SHA256 != ""
	}) {
		return r, nil, nil
	}
	var exists bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM studio.project_commits
		WHERE organization_id=$1 AND project_id=$2 AND commit_id=$3)`, p.OrganizationID, r.ProjectID, r.CommitID).Scan(&exists)
	if err != nil || exists {
		return r, nil, err
	}
	return s.resolveMediaUpdates(ctx, p, r)
}

// Keep the incoming fixed IDs in the commit digest. Only the private preparation
// copy receives the immutable references used by the manifest and retention.
func (s *Service) resolveMediaUpdates(ctx context.Context, p Principal, r CommitRequest) (CommitRequest, *ContentVersion, error) {
	if r.Changes == nil || r.Changes.UpsertFiles == nil {
		return r, nil, nil
	}
	var files []FileUpdate
	var take *ContentVersion
	for i, f := range *r.Changes.UpsertFiles {
		if f.MediaID == "" && f.SHA256 == "" {
			continue
		}
		id, ok := strings.CutPrefix(f.MediaID, "vfa1_")
		if !ok || !ValidID(id) || f.Content != nil || f.Text != nil || f.MIME != "" || (f.Role != "image" && f.Role != "video" && f.Role != "audio") || len(f.SHA256) != 64 || strings.Trim(f.SHA256, "0123456789abcdef") != "" {
			return r, nil, ErrInvalid
		}
		resolver, ok := s.content.(interface {
			ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
		})
		if !ok {
			return r, nil, ErrDependency
		}
		v, err := resolver.ResolveDeliveryMedia(ctx, p, r.ProjectID, f.MediaID)
		if err != nil {
			return r, nil, err
		}
		if v.SchemaVersion != 2 || !v.ContentRef.Valid() || v.VersionID != id || v.SHA256 != f.SHA256 || v.Size <= 0 ||
			v.CreatedBy != p.SubjectID || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != r.ProjectID {
			return r, nil, ErrForbidden
		}
		imported := v.Source == (Source{Kind: "user_import", ProjectID: r.ProjectID})
		switch f.Role {
		case "image":
			if !imported && (v.Source.Kind != "task_output" || v.Source.ServiceID != "image" || v.Source.RunID == "") {
				return r, nil, ErrForbidden
			}
			if v.MIME != "image/png" && v.MIME != "image/jpeg" && v.MIME != "image/webp" {
				return r, nil, ErrForbidden
			}
		case "audio":
			if !imported || v.MIME != "audio/wav" {
				return r, nil, ErrForbidden
			}
		case "video":
			if v.MIME != "video/mp4" {
				return r, nil, ErrForbidden
			}
			if !imported {
				// A generated original cannot be handled as an ordinary upload.
				// The caller must also verify its dispatch and attach its shot.
				if v.Source.Kind != "task_output" || v.Source.ServiceID != "video" || v.Source.RunID == "" ||
					v.CreatedAt.IsZero() || f.ID != "" || !strings.HasSuffix(strings.ToLower(f.Path), ".mp4") ||
					len(*r.Changes.UpsertFiles) != 1 || *r.Changes != (Changes{UpsertFiles: r.Changes.UpsertFiles}) ||
					r.Manifest != nil || len(r.Reselected) != 0 {
					return r, nil, ErrForbidden
				}
				take = &v
			}
		}
		if files == nil {
			files = append([]FileUpdate(nil), (*r.Changes.UpsertFiles)...)
		}
		files[i].Content = &v.ContentRef
		files[i].MediaID = ""
		files[i].SHA256 = ""
	}
	if files != nil {
		changes := *r.Changes
		changes.UpsertFiles = &files
		r.Changes = &changes
	}
	return r, take, nil
}
