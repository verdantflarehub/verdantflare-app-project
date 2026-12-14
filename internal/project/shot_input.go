package project

import (
	"context"
	"mime"
)

type shotInput struct {
	Project  string `json:"project_id"`
	Revision string `json:"revision_id"`
	Episode  string `json:"episode"`
	Scene    string `json:"scene"`
	Shot     string `json:"shot"`
	File     string `json:"file_id"`
	Version  string `json:"version_id"`
}

// Resolve the same set of frames the shot page offers. A selected keyframe
// takes precedence over a fallback original, then a selected storyboard.
func (r shotInput) resolve(doc publicationDocument) (File, error) {
	if r.Project != doc.Opened.ProjectID || r.Revision != doc.Opened.RevisionID || r.Revision != doc.Opened.HeadRevisionID {
		return File{}, ErrConflict
	}
	d := objectOf(doc.Root["ai_short_drama"])
	ep := uniqueDramaObject(d["episodes"], r.Episode)
	scene := uniqueDramaObject(ep["scenes"], r.Scene)
	sh := uniqueDramaObject(scene["shots"], r.Shot)
	if sh == nil || r.Shot == "" || r.Episode == "" || r.Scene == "" {
		return File{}, ErrInvalid
	}
	files := map[string]File{}
	for _, f := range doc.Opened.Manifest.Files {
		files[f.ID] = f
	}
	f, ok := files[r.File]
	if !ok || !f.Content.Valid() || f.Content.VersionID != r.Version {
		return File{}, ErrInvalid
	}
	for _, purpose := range []string{"keyframe", "image", "storyboard"} {
		if purpose == "image" {
			if id := str(sh["image_file_id"]); id != "" {
				if id == r.File {
					return f, nil
				}
				return File{}, ErrInvalid
			}
			continue
		}
		selected, match := false, false
		for _, raw := range listOf(sh["selected_versions"]) {
			sel := objectOf(raw)
			if str(sel["purpose"]) != purpose {
				continue
			}
			selected = true
			v := uniqueDramaObject(sh["versions"], str(sel["version_key"]))
			if str(v["purpose"]) != purpose || str(v["segment_key"]) != str(sel["segment_key"]) {
				return File{}, ErrInvalid
			}
			var main, preview []contentObject
			for _, entry := range listOf(v["file_refs"]) {
				ref := objectOf(entry)
				switch str(ref["purpose"]) {
				case "image", purpose:
					main = append(main, ref)
				case "preview":
					preview = append(preview, ref)
				}
			}
			if len(main) == 0 {
				main = preview
			}
			if len(main) == 0 {
				return File{}, ErrInvalid
			}
			for _, ref := range main {
				record, ok := files[str(ref["file_id"])]
				if !ok || !contentEqual(ref["content_ref"], record.Content) {
					return File{}, ErrInvalid
				}
				if record.ID == r.File {
					match = true
				}
			}
		}
		if selected {
			if match {
				return f, nil
			}
			return File{}, ErrInvalid
		}
	}
	return File{}, ErrInvalid
}

func (s *Service) inspectShot(ctx context.Context, p Principal, r shotInput) (any, error) {
	if !ValidID(r.Project) || !ValidID(r.Revision) || !ValidID(r.File) || !ValidID(r.Version) || r.Episode == "" || r.Scene == "" || r.Shot == "" {
		return nil, ErrInvalid
	}
	if err := checkEditingScope(ctx, s.db, p, r.Project, r.Revision); err != nil {
		return nil, err
	}
	doc, err := s.publicationDocument(ctx, p, r.Project, r.Revision)
	if err != nil {
		return nil, err
	}
	file, err := r.resolve(doc)
	if err != nil {
		return nil, err
	}
	meta, err := s.content.Metadata(ctx, p, file.Content, Access{ProjectID: r.Project, RevisionID: r.Revision})
	if err != nil {
		return nil, err
	}
	if meta.ContentRef != file.Content || meta.OrganizationID != p.OrganizationID || meta.Size <= 0 {
		return nil, ErrInvalid
	}
	mt, _, err := mime.ParseMediaType(meta.MIME)
	if err != nil {
		return nil, ErrInvalid
	}
	if err = checkEditingScope(ctx, s.db, p, r.Project, r.Revision); err != nil {
		return nil, err
	}
	return map[string]any{"target": r, "mime": mt, "size": meta.Size}, nil
}
