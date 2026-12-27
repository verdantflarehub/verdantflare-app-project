package project

import "testing"

func TestMusicUsesKeepPreviousMix(t *testing.T) {
	id, old, current := newID(), newID(), newID()
	ref := contentObject{"store_id": newID(), "artifact_id": newID(), "version_id": newID()}
	source := func(project, rev string) contentObject {
		return contentObject{"kind": "project_file", "project_id": project, "revision_id": rev, "file_id": newID(), "content_ref": ref}
	}
	previous := source(id, old)
	work := contentObject{"music_source": source(id, current),
		"edits":    []any{contentObject{"key": "first", "music_source": previous}, contentObject{"key": "second", "music_source": source(newID(), old)}},
		"packages": []any{contentObject{"edit_key": "second"}, contentObject{"key": "pack", "edit_key": "first", "variant_key": "v", "state": "delivered"}, contentObject{"key": "trial", "edit_key": "first", "state": "candidate"}}}
	u := videoMusicUses(work, id, nil)
	if len(u) != 4 || u[0].Kind != "brief" || u[0].RevisionID != current || u[1].Kind != "edit" || u[1].Key != "first" || u[1].Number != 1 || u[2].Kind != "package" || u[2].Key != "pack" || u[2].Variant != "v" || u[2].State != "delivered" || u[2].Number != 1 || u[3].State != "candidate" {
		t.Fatal(u)
	}
	for _, use := range u[1:] {
		if use.RevisionID != old || use.FileID != previous["file_id"] || use.Content == nil || *use.Content != exportRef(ref) {
			t.Fatal("wrong mix", use)
		}
	}
}
