package project

import (
	"strings"
	"testing"
)

func TestPersonalClipOriginAndInputs(t *testing.T) {
	p := Principal{SubjectID: newID(), OrganizationID: newID()}
	ref := ContentRef{newID(), newID(), newID()}
	f := File{ID: newID(), Role: "candidate", Path: "test.mp4", Content: ref}
	doc := File{ID: newID(), Role: "document", Content: ContentRef{newID(), newID(), newID()}}
	m := Manifest{ProjectID: newID(), Category: "creative_video", Files: []File{doc, f}, DomainDocuments: []DomainDocument{{Type: "project-content", FileID: doc.ID}}}
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, MIME: "video/mp4", Size: 42, SHA256: strings.Repeat("a", 64), Source: Source{ProjectID: m.ProjectID, Kind: "task_output", ServiceID: "video", RunID: "video_task_" + strings.Repeat("b", 32)}}
	if !ownShotOutput(v, p, m.ProjectID, ref) {
		t.Fatal("own original")
	}
	for _, change := range []func(*ContentVersion){
		func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.OrganizationID = newID() }, func(v *ContentVersion) { v.Source.ProjectID = newID() },
		func(v *ContentVersion) { v.Source.Kind = "user_import" }, func(v *ContentVersion) { v.MIME = "image/png" }, func(v *ContentVersion) { v.Source.ServiceID = "image" },
		func(v *ContentVersion) { v.VersionID = newID() }, func(v *ContentVersion) { v.Source.RunID = "" }, func(v *ContentVersion) { v.SHA256 = "" }} {
		other := v
		change(&other)
		if ownShotOutput(other, p, m.ProjectID, ref) {
			t.Fatal("accepted different original")
		}
	}
	key := "shot/A"
	row := map[string]workField{"prompt": {Version: newID(), Human: true, workValue: workValue{Value: "走向镜头"}}}
	w := workbench{key: row, "frame/A": {"adopted": {Human: true, Version: newID(), workValue: workValue{Value: newID(), FileVersion: newID()}}}}
	choice := workField{Human: true, Version: newID(), workValue: workValue{Value: f.ID, FileVersion: ref.VersionID}}
	row["generation"] = workField{Human: true, CandidateInputs: map[string]string{ref.VersionID: independentInputs(m, w, key)}, VerifiedOutputs: []string{ref.VersionID}}
	if got, ok := personalCandidate(m, w, key, choice); !ok || got.ID != f.ID {
		t.Fatal("missing candidate")
	}
	row["selected"] = choice
	if _, ok := personalCandidate(m, w, key, choice); ok {
		t.Fatal("overwrote a choice")
	}
	delete(row, "selected")
	m.Files[0].Content.VersionID = newID()
	if _, ok := personalCandidate(m, w, key, choice); ok {
		t.Fatal("accepted stale input")
	}
}

func TestPersonalSelectionUsesOriginalCreativeShot(t *testing.T) {
	doc, m := creativeFixture(t)
	film := objectOf(doc["creative_video"])
	film["shots"] = []any{contentObject{"key": "A", "take_keys": []any{}, "planned_frames": 144}}
	run := RunRef{ServiceID: "video", RunID: "video_task_" + strings.Repeat("a", 32)}
	m.RunRefs = []RunRef{run}
	file := m.Files[0].ID
	id := newID()
	if e := registerPersonalClip(m.Category, film, "shot/A", file, id, run); e != nil {
		t.Fatal(e)
	}
	if _, e := creativeShape(dramaBytes(t, doc), m); e != nil {
		t.Fatal(e)
	}
	if e := registerPersonalClip(m.Category, film, "shot/A", file, newID(), run); e == nil {
		t.Fatal("duplicate")
	}
	if e := registerPersonalClip(m.Category, film, "shot/A", newID(), newID(), run); e == nil {
		t.Fatal("overwrote selection")
	}
	if e := creativeNewEditTakes(contentObject{"takes": film["takes"], "edits": []any{contentObject{"key": "cut", "items": []any{contentObject{"take_key": id}}}}}, nil); e != nil {
		t.Fatal(e)
	}
}
