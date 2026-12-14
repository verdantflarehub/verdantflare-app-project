package project

import "testing"

func TestShotInputResolvesOnlyFixedSelectedFrame(t *testing.T) {
	r := shotInput{Project: id(1), Revision: id(2), Episode: "ep", Scene: "sc", Shot: "sh", File: id(4), Version: id(6)}
	frame := File{ID: id(4), Content: ContentRef{StoreID: id(3), ArtifactID: id(5), VersionID: id(6)}}
	other := File{ID: id(8), Content: ContentRef{StoreID: id(3), ArtifactID: id(9), VersionID: id(10)}}
	ref := contentObject{"purpose": "image", "file_id": frame.ID, "content_ref": frame.Content}
	version := contentObject{"purpose": "keyframe", "key": "f", "file_refs": []any{ref}, "segment_key": "a"}
	chosen := contentObject{"purpose": "keyframe", "version_key": "f", "segment_key": "a"}
	shot := contentObject{"key": "sh", "versions": []any{version}, "selected_versions": []any{chosen}, "image_file_id": other.ID}
	scene := contentObject{"key": "sc", "shots": []any{shot}}
	ep := contentObject{"key": "ep", "scenes": []any{scene}}
	doc := publicationDocument{Opened: OpenResult{HeadRevisionID: r.Revision, Result: Result{ProjectID: r.Project, RevisionID: r.Revision, Manifest: Manifest{Files: []File{frame, other}}}}, Root: contentObject{"ai_short_drama": contentObject{"episodes": []any{ep}}}}
	check := func(in shotInput, want bool) {
		t.Helper()
		f, e := in.resolve(doc)
		if (e == nil) != want || want && f.ID != in.File {
			t.Fatal("incorrect frame access")
		}
	}
	check(r, true)
	for _, mutate := range []func(*shotInput){func(a *shotInput) { a.Episode = "else" }, func(a *shotInput) { a.Scene = "other" }, func(a *shotInput) { a.Shot = "other" }, func(a *shotInput) { a.Revision = id(13) }, func(a *shotInput) { a.Version = id(14) }, func(a *shotInput) { a.Project = id(15) }} {
		bad := r
		mutate(&bad)
		check(bad, false)
	}
	alt := r
	alt.File, alt.Version = other.ID, other.Content.VersionID
	check(alt, false)
	chosen["segment_key"] = "b"
	check(r, false)
	chosen["segment_key"] = "a"
	ref["content_ref"] = other.Content
	check(r, false)
	delete(shot, "selected_versions")
	check(alt, true)
	check(r, false)
	delete(shot, "image_file_id")
	check(alt, false)
}
