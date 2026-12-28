package project

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type importVersions struct {
	Artifact
	data map[string]ContentVersion
}

func (m importVersions) ResolveDeliveryMedia(_ context.Context, _ Principal, _, id string) (ContentVersion, error) {
	v, ok := m.data[id]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}

func TestImportedFilesInRevision(t *testing.T) {
	p := Principal{SubjectID: newID(), OrganizationID: newID(), RequestID: newID()}
	pid := newID()
	refs := importVersions{data: map[string]ContentVersion{}}
	svc := Service{content: refs}
	files := []FileUpdate{}
	for i, mime := range []string{"image/webp", "image/webp", "video/mp4", "video/mp4", "audio/wav"} {
		ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
		v := ContentVersion{SchemaVersion: 2, ContentRef: ref, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID,
			Source: Source{Kind: "user_import", ProjectID: pid}, Size: 1024, MIME: mime, SHA256: strings.Repeat(string("abcde"[i]), 64)}
		id := "vfa1_" + ref.VersionID
		refs.data[id] = v
		files = append(files, FileUpdate{Path: []string{"I3.webp", "I4.webp", "original.mp4", "silent.mp4", "silence.wav"}[i], Role: strings.Split(mime, "/")[0], MediaID: id, SHA256: v.SHA256})
	}
	r := CommitRequest{ProjectID: pid, ExpectedRevisionID: newID(), CommitID: newID(), Changes: &Changes{UpsertFiles: &files}}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeCommit(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, take, err := svc.resolveMediaUpdates(t.Context(), p, decoded)
	if err != nil {
		t.Fatal(err)
	}
	if take != nil {
		t.Fatal("import misclassified as generated")
	}
	for i, f := range *out.Changes.UpsertFiles {
		if f.Content == nil || *f.Content != refs.data[files[i].MediaID].ContentRef || f.MediaID != "" || f.SHA256 != "" {
			t.Fatal("bad binding", i)
		}
	}
	after, _ := json.Marshal(decoded)
	if string(after) != string(raw) {
		t.Fatal("idempotency input changed")
	}
	for _, f := range files {
		original := refs.data[f.MediaID]
		for _, bad := range []func(*ContentVersion){
			func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.OrganizationID = newID() },
			func(v *ContentVersion) { v.Source.ProjectID = newID() }, func(v *ContentVersion) { v.VersionID = newID() },
			func(v *ContentVersion) { v.Source.RunID = "fake" }, func(v *ContentVersion) { v.Source.Kind = "user_edit" },
			func(v *ContentVersion) { v.SHA256 = strings.Repeat("0", 64) }, func(v *ContentVersion) { v.Size = 0 },
			func(v *ContentVersion) {
				if f.Role == "video" {
					v.MIME = "image/webp"
				} else {
					v.MIME = "video/mp4"
				}
			},
		} {
			v := original
			bad(&v)
			refs.data[f.MediaID] = v
			if _, _, e := svc.resolveMediaUpdates(t.Context(), p, decoded); !errors.Is(e, ErrForbidden) {
				t.Fatal("invalid import accepted", e)
			}
		}
		refs.data[f.MediaID] = original
	}
	files[0].Content = &ContentRef{}
	if _, _, e := svc.resolveMediaUpdates(t.Context(), p, r); !errors.Is(e, ErrInvalid) {
		t.Fatal("mixed identity", e)
	}
}
