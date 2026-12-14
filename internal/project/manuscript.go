package project

import (
	"context"
	"mime"
	"strings"
	"unicode/utf8"
)

const manuscriptLimit = 128 << 10

func (e dramaTextEdit) manuscript() bool {
	return e.Kind == "screenplay" || e.Kind == "episode_script" || e.Kind == "biography"
}

// The browser only supplies an owner key. Never take a path, content ref,
// MIME type or file identifier from a text editing request.
func (e dramaTextEdit) manuscriptFile(doc publicationDocument) (File, error) {
	if !e.manuscript() || e.Episode != "" || e.Scene != "" || e.Key == "" || strings.TrimSpace(e.Text) == "" || len(e.Text) > manuscriptLimit || !utf8.ValidString(e.Text) || strings.IndexByte(e.Text, 0) >= 0 {
		return File{}, ErrInvalid
	}
	d := objectOf(doc.Root["ai_short_drama"])
	var id string
	role := "script"
	switch e.Kind {
	case "screenplay":
		if e.Key != "full" {
			return File{}, ErrInvalid
		}
		id = str(d["script_file_id"])
	case "episode_script":
		episodes := d["episodes"]
		ep := uniqueDramaObject(episodes, e.Key)
		id = str(ep["script_file_id"])
		if id == str(d["script_file_id"]) {
			return File{}, ErrInvalid
		}
		for _, raw := range listOf(episodes) {
			other := objectOf(raw)
			if str(other["key"]) != e.Key && str(other["script_file_id"]) == id {
				return File{}, ErrInvalid
			}
		}
	case "biography":
		role = "character_bio"
		owner := uniqueDramaObject(d["globals"], e.Key)
		refs := listOf(owner["definition_refs"])
		if str(owner["kind"]) != "character" || len(refs) != 1 {
			return File{}, ErrInvalid
		}
		ref := objectOf(refs[0])
		if str(ref["anchor"]) != "" {
			return File{}, ErrInvalid
		}
		id = str(ref["file_id"])
		for _, raw := range listOf(d["globals"]) {
			other := objectOf(raw)
			if str(other["key"]) == e.Key {
				continue
			}
			for _, v := range listOf(other["definition_refs"]) {
				if str(objectOf(v)["file_id"]) == id {
					return File{}, ErrInvalid
				}
			}
		}
	}
	m := doc.Opened.Manifest
	if !ValidID(id) || id == m.EntryDocumentID {
		return File{}, ErrInvalid
	}
	// A version's immutable file reference must survive later text edits.
	for _, owner := range dramaOwners(d) {
		for _, version := range listOf(owner["versions"]) {
			for _, pinned := range outputIDs(objectOf(version), "") {
				if pinned == id {
					return File{}, ErrInvalid
				}
			}
		}
	}
	for _, ref := range m.DomainDocuments {
		if ref.FileID == id {
			return File{}, ErrInvalid
		}
	}
	var found File
	for _, f := range m.Files {
		if f.ID != id {
			continue
		}
		if found.ID != "" || f.Role != role || !f.Content.Valid() {
			return File{}, ErrInvalid
		}
		found = f
	}
	if found.ID == "" {
		return File{}, ErrInvalid
	}
	return found, nil
}

func manuscriptChange(r dramaEditRequest, file File, meta ContentVersion) (CommitRequest, error) {
	mt, _, err := mime.ParseMediaType(meta.MIME)
	if err != nil || (mt != "text/markdown" && mt != "text/plain") || meta.ContentRef != file.Content || meta.Size < 0 || meta.Size > manuscriptLimit {
		return CommitRequest{}, ErrInvalid
	}
	updates := []FileUpdate{{ID: file.ID, Path: file.Path, Role: file.Role, MIME: meta.MIME, Text: &r.Changes.Text.Text}}
	return CommitRequest{ProjectID: r.ProjectID, ExpectedRevisionID: r.ExpectedRevisionID, CommitID: r.CommitID, Changes: &Changes{UpsertFiles: &updates}}, nil
}
func (s *Service) editManuscript(ctx context.Context, p Principal, r dramaEditRequest, doc publicationDocument) (Result, error) {
	file, err := r.Changes.Text.manuscriptFile(doc)
	if err != nil {
		return Result{}, err
	}
	access := Access{ProjectID: r.ProjectID, RevisionID: r.ExpectedRevisionID}
	meta, err := s.content.Metadata(ctx, p, file.Content, access)
	if err != nil {
		return Result{}, err
	}
	if meta.OrganizationID != p.OrganizationID {
		return Result{}, ErrForbidden
	}
	expanded, err := manuscriptChange(r, file, meta)
	if err != nil {
		return Result{}, err
	}
	return s.commitPrepared(ctx, p, expanded, r, false, func(previous Manifest, request CommitRequest) (preparePlan, error) {
		if previous.ProjectID != r.ProjectID || previous.Category != "ai_short_drama" {
			return preparePlan{}, ErrInvalid
		}
		for _, f := range previous.Files {
			if f == file {
				return changedWithInlineLimit(previous, request, manuscriptLimit)
			}
		}
		return preparePlan{}, ErrConflict
	})
}
