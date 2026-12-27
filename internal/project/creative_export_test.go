package project

import (
	"encoding/json"
	"testing"
)

func TestCreativeExportScope(t *testing.T) {
	m := Manifest{Category: "creative_video", DomainDocuments: []DomainDocument{{Type: "project-content", FileID: newID()}}}
	x := &CreativeExport{"cut-1", "original"}
	request := CommitRequest{ProjectID: newID(), CommitID: newID(), ExpectedRevisionID: newID(), Changes: &Changes{CreativeExport: x}}
	plan, err := prepareExport(m, request)
	if err != nil || plan.Export.Document != m.DomainDocuments[0].FileID || !ValidID(plan.Export.File) {
		t.Fatal(err)
	}
	for _, bad := range []CreativeExport{{"../shot", "original"}, {"cut-1", "unknown"}, {"", "square"}} {
		request.Changes = &Changes{CreativeExport: &bad}
		if _, err := prepareExport(m, request); err == nil {
			t.Fatal("accepted invalid export")
		}
	}
	request.Changes = &Changes{CreativeExport: x, Metadata: &MetadataChange{}}
	if _, err := prepareExport(m, request); err == nil {
		t.Fatal("accepted other writes")
	}
	request.Changes = &Changes{CreativeExport: x}
	m.Category = "ai_short_drama"
	if _, err := prepareExport(m, request); err == nil {
		t.Fatal("cross-category")
	}
}

func TestCreativeExportHistory(t *testing.T) {
	root, m := creativeFixture(t)
	ref := ContentRef{newID(), newID(), newID()}
	m.Files[0].Content = ref
	work := objectOf(root["creative_video"])
	file := m.Files[0].ID
	work["shots"] = []any{contentObject{"key": "source-1", "take_keys": []string{"A"}, "planned_frames": 75}}
	work["takes"] = []any{contentObject{"key": "A", "status": "rejected", "run_ref": nil, "file_id": file, "shot_key": "source-1"}}
	fixed := contentObject{"file_id": file, "basis_revision_id": newID(), "content_ref": ref}
	clip := contentObject{"take_key": "A", "media_ref": fixed, "source_in_frame": 5, "source_out_frame": 25, "timeline_in_frame": 0}
	work["edits"] = []any{contentObject{"key": "cut-1", "parent_key": nil, "project_file_id": nil, "fps": contentObject{"num": 25, "den": 1}, "items": []any{clip}, "state": "rough"}}
	var doc contentObject
	if err := json.Unmarshal(dramaBytes(t, root), &doc); err != nil {
		t.Fatal(err)
	}
	w := objectOf(doc["creative_video"])
	id := newID()
	tl, err := exportTimelineFor(m, w, "cut-1", id)
	if err != nil || tl.frames != 20 || tl.refs["A"] != ref {
		t.Fatal(err)
	}
	record := commitRecord{CommitID: id, Plan: preparePlan{Manifest: m, Export: &exportPlan{CreativeExport: CreativeExport{"cut-1", "portrait"}, File: newID(), Document: newID(), Write: newID()}}}
	if err = finishExport(&record, doc, filmMediaInfo{Width: 720, Height: 1280, Frames: tl.frames}, tl.rate, ContentRef{newID(), newID(), newID()}); err != nil {
		t.Fatal(err)
	}
	if !contentEqual(work["edits"], w["edits"]) || objectOf(listOf(w["packages"])[0])["state"] != "candidate" {
		t.Fatal("mutated the edit or advanced a decision")
	}
	if _, err = exportTimelineFor(m, w, "cut-1", id); err == nil {
		t.Fatal("duplicate package key")
	}
	m.Files[0].Content.VersionID = newID()
	if _, err = exportTimelineFor(m, w, "cut-1", newID()); err == nil {
		t.Fatal("replacement input")
	}
}
