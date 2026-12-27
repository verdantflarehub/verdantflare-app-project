package project

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestMVAudioChangeUsesOnlySameSongAndHumanChoice(t *testing.T) {
	a := mvAudioChange{newID(), "song/one", newID(), newID()}
	req := mvAudioRequest{ProjectID: newID(), ExpectedRevisionID: newID(), CommitID: newID()}
	req.Changes.Audio = &a
	if _, err := new(Service).dashboardMVAudio(t.Context(), Principal{}, req); !errors.Is(err, ErrForbidden) {
		t.Fatal("machine edit", err)
	}
	data, _ := json.Marshal(req)
	if _, err := decodeCommit(data); err == nil {
		t.Fatal("ordinary commit accepted interactive replacement")
	}
	ref, _ := json.Marshal(SourceWork{a.ProjectID, a.From, a.Object})
	m := Manifest{Category: "creative_video", Extensions: map[string]json.RawMessage{productionFormatKey: json.RawMessage(`"mv"`), sourceWorkKey: ref}}
	if !a.matches(m) {
		t.Fatal("missing handoff")
	}
	for _, bad := range []mvAudioChange{{newID(), a.Object, a.From, a.To}, {a.ProjectID, "song/two", a.From, a.To}, {a.ProjectID, a.Object, newID(), a.To}} {
		if bad.matches(m) {
			t.Fatal("drifted source")
		}
	}
	f := File{ID: newID(), Content: ContentRef{newID(), newID(), newID()}}
	origin := Manifest{ProjectID: a.ProjectID, Category: "music", Files: []File{f}, Extensions: map[string]json.RawMessage{}}
	field := workField{Human: true, Version: newID(), workValue: workValue{Value: f.ID, FileVersion: f.Content.VersionID}}
	for _, test := range []struct {
		human   bool
		version string
		ok      bool
	}{{true, f.Content.VersionID, true}, {false, f.Content.VersionID, false}, {true, newID(), false}} {
		field.Human = test.human
		field.FileVersion = test.version
		origin.Extensions[workbenchKey], _ = json.Marshal(workbench{a.Object: {"selected": field}})
		got, err := a.selected(origin, a.To)
		if (err == nil) != test.ok || test.ok && (got["revision_id"] != a.To || exportRef(got["content_ref"]) != f.Content) {
			t.Fatal(got, err)
		}
	}
}

func TestMVAudioReplacementPreservesEditsAndEvidence(t *testing.T) {
	before := contentObject{"kind": "project_file", "project_id": newID(), "revision_id": newID(), "file_id": newID(), "content_ref": contentObject{"store_id": newID(), "artifact_id": newID(), "version_id": newID()}}
	after := contentObject{"kind": "project_file", "project_id": before["project_id"], "revision_id": newID(), "file_id": newID(), "content_ref": contentObject{"store_id": newID(), "artifact_id": newID(), "version_id": newID()}}
	root, _ := creativeFixture(t)
	work := objectOf(root["creative_video"])
	work["music_source"] = before
	work["edits"] = []any{contentObject{"key": "cut", "music_source": before}}
	work["rights"] = []any{contentObject{"subject_key": creativeMusicRightKey(before)}}
	work["packages"] = []any{contentObject{"edit_key": "cut", "state": "delivered"}}
	data, _ := json.Marshal(root)
	if _, err := replaceBriefAudio(data, after, before); err == nil {
		t.Fatal("stale brief accepted")
	}
	next, err := replaceBriefAudio(data, before, after)
	if err != nil {
		t.Fatal(err)
	}
	var got contentObject
	if json.Unmarshal([]byte(next), &got) != nil {
		t.Fatal("bad output")
	}
	work["music_source"] = after
	if !contentEqual(got, root) {
		t.Fatal("other content changed")
	}
}

func TestMVAudioLegacyCandidatePinnedOnFirstSwitch(t *testing.T) {
	source := SourceWork{newID(), newID(), "song/one"}
	original := source.RevisionID
	m := Manifest{Category: "creative_video", Extensions: map[string]json.RawMessage{}}
	m.Extensions[sourceWorkKey], _ = json.Marshal(source)
	row := map[string]workField{"prompt": {Version: newID()}}
	choice := workField{workValue: workValue{Value: newID(), FileVersion: newID()}}
	row["generation"] = workField{CandidateInputs: map[string]string{choice.FileVersion: generationInputs(m.Category, row)}}
	board := workbench{"main": row}
	m.Extensions[workbenchKey], _ = json.Marshal(board)
	if !previewSelectable(m, board, "main", choice) {
		t.Fatal("lost original verified candidate")
	}
	for i := 0; i < 2; i++ {
		if err := pinLegacyMix(&m, source.RevisionID); err != nil {
			t.Fatal(err)
		}
		source.RevisionID = newID()
		m.Extensions[sourceWorkKey], _ = json.Marshal(source)
		next, err := readWorkbench(m)
		if err != nil || previewSelectable(m, next, "main", choice) || next["main"]["generation"].CandidateInputs[choice.FileVersion] != generationInputs(m.Category, row)+"|"+original {
			t.Fatal("candidate rebound", err)
		}
	}
}

func TestScoreSongRejectsAmbiguousAndStaleWorkbenchAudio(t *testing.T) {
	file := File{ID: newID(), Content: ContentRef{newID(), newID(), newID()}}
	m := Manifest{ProjectID: newID(), Category: "music", Files: []File{file}, Extensions: map[string]json.RawMessage{}}
	src := scoreSource{ProjectID: m.ProjectID, RevisionID: newID(), SongKey: "main"}
	pick := workField{Human: true, Version: newID(), workValue: workValue{Value: file.ID, FileVersion: file.Content.VersionID}}
	check := func(w workbench, valid bool) {
		t.Helper()
		m.Extensions[workbenchKey], _ = json.Marshal(w)
		got, err := src.workbenchAudio(m)
		if (err == nil) != valid || valid && got["file_id"] != file.ID {
			t.Fatal("score selection mismatch", err)
		}
	}
	check(workbench{"main": {"selected": pick}}, true)
	check(workbench{"main": {"selected": pick}, "song/main": {"selected": pick}}, false)
	check(workbench{"main": {"candidate": pick}}, false)
	pick.Human = false
	check(workbench{"main": {"selected": pick}}, false)
	pick.Human = true
	pick.FileVersion = newID()
	check(workbench{"main": {"selected": pick}}, false)
}
