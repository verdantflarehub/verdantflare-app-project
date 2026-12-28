package project

import (
	"context"
	"strings"
)

// Keep the incoming fixed IDs in the commit digest. Only the private preparation
// copy receives the immutable references used by the manifest and retention.
func (s *Service) resolveImageUpdates(ctx context.Context, p Principal, r CommitRequest) (CommitRequest, error) {
	if r.Changes == nil || r.Changes.UpsertFiles == nil {
		return r, nil
	}
	var files []FileUpdate
	for i, f := range *r.Changes.UpsertFiles {
		if f.MediaID == "" && f.SHA256 == "" {
			continue
		}
		id, ok := strings.CutPrefix(f.MediaID, "vfa1_")
		if !ok || !ValidID(id) || f.Content != nil || f.Text != nil || f.MIME != "" || (f.Role != "image" && f.Role != "video" && f.Role != "audio") || len(f.SHA256) != 64 || strings.Trim(f.SHA256, "0123456789abcdef") != "" {
			return r, ErrInvalid
		}
		resolver, ok := s.content.(interface {
			ResolveDeliveryMedia(context.Context, Principal, string, string) (ContentVersion, error)
		})
		if !ok {
			return r, ErrDependency
		}
		v, err := resolver.ResolveDeliveryMedia(ctx, p, r.ProjectID, f.MediaID)
		if err != nil {
			return r, err
		}
		if v.SchemaVersion != 2 || !v.ContentRef.Valid() || v.VersionID != id || v.SHA256 != f.SHA256 || v.Size <= 0 ||
			v.CreatedBy != p.SubjectID || v.OrganizationID != p.OrganizationID || v.Source.ProjectID != r.ProjectID {
			return r, ErrForbidden
		}
		imported := v.Source == (Source{Kind: "user_import", ProjectID: r.ProjectID})
		switch f.Role {
		case "image":
			if !imported && (v.Source.Kind != "task_output" || v.Source.ServiceID != "image" || v.Source.RunID == "") {
				return r, ErrForbidden
			}
			if v.MIME != "image/png" && v.MIME != "image/jpeg" && v.MIME != "image/webp" {
				return r, ErrForbidden
			}
		case "audio":
			if !imported || v.MIME != "audio/wav" {
				return r, ErrForbidden
			}
		case "video":
			if !imported || v.MIME != "video/mp4" {
				return r, ErrForbidden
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
	return r, nil
}
