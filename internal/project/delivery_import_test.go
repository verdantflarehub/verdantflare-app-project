package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDeliveryImportPreservesSelectionAndScope(t *testing.T) {
	root, m := dramaFixture(t)
	doc := publicationDocument{Root: root, File: m.Files[0], Opened: OpenResult{Result: Result{ProjectID: m.ProjectID, RevisionID: newID(), Manifest: m}}}
	r := deliveryImport{ProjectID: m.ProjectID, Revision: doc.Opened.RevisionID, Commit: newID(), Episode: "ep01", Kind: "edit", Filename: "剪辑工程.xml", Ref: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}, SHA256: strings.Repeat("a", 64)}
	for _, change := range []func(*deliveryImport){
		func(v *deliveryImport) { v.Episode = "absent" }, func(v *deliveryImport) { v.Filename = "../wrong" }, func(v *deliveryImport) { v.Filename = "nested/name" },
		func(v *deliveryImport) { v.ProjectID = newID() }, func(v *deliveryImport) { v.Revision = newID() }, func(v *deliveryImport) { v.Kind = "approval" },
	} {
		bad := r
		change(&bad)
		if _, _, err := bad.attach(doc); err == nil {
			t.Fatal("accepted invalid delivery scope")
		}
	}
	for i := 0; i < 2; i++ {
		r.Commit = newID()
		req, f, err := r.attach(doc)
		if err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, f)
		if _, err = decodeDramaContent([]byte(*(*req.Changes.UpsertFiles)[0].Text), m); err != nil {
			t.Fatal(err)
		}
		entries := listOf(objectOf(root["ai_short_drama"])["deliverables"])
		last := objectOf(entries[len(entries)-1])
		if last["episode_key"] != "ep01" || last["review"] != nil || last["delivery_record_file_ids"] != nil || listOf(last["file_ids"])[0] != f.ID || len(m.Selections) != 1 {
			t.Fatal("overwrote selection or forged delivery")
		}
		if _, _, err = r.attach(doc); err == nil {
			t.Fatal("re-added existing output")
		}
	}
	if m.Files[len(m.Files)-1].Path == m.Files[len(m.Files)-2].Path {
		t.Fatal("same filename replaced original")
	}
}
func TestDeliveryReceiptBelongsToHumanAndProject(t *testing.T) {
	p := Principal{SubjectID: newID(), OrganizationID: newID(), RequestID: newID()}
	r := deliveryImport{ProjectID: newID(), SHA256: strings.Repeat("e", 64), Ref: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}
	v := ContentVersion{ContentRef: r.Ref, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: r.SHA256, Size: 10, SchemaVersion: 2, Source: Source{Kind: "user_import", ProjectID: r.ProjectID}}
	if !r.receipt(v, p) {
		t.Fatal("valid receipt rejected")
	}
	for _, change := range []func(*ContentVersion){
		func(v *ContentVersion) { v.Source.ProjectID = newID() }, func(v *ContentVersion) { v.Source.Kind = "task_output" }, func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.SHA256 = "" }, func(v *ContentVersion) { v.Size = 0 },
	} {
		bad := v
		change(&bad)
		if r.receipt(bad, p) {
			t.Fatal("wrong receipt")
		}
	}
	if _, err := (&Service{}).importDelivery(t.Context(), p, r); err != ErrForbidden {
		t.Fatal("agent cannot declare human upload")
	}
}

func TestEpisodeMasterReusesOnlyItsSelectedOriginal(t *testing.T) {
	ref := ContentRef{newID(), newID(), newID()}
	run := RunRef{ServiceID: "video", RunID: "test-run"}
	v := ContentVersion{ContentRef: ref, Source: Source{ServiceID: run.ServiceID, RunID: run.RunID}}
	file := File{ID: newID(), Role: "candidate", Content: ref, Path: "workbench/candidate/original.mp4"}
	shot := contentObject{"key": "SH003", "selected_result_file_id": file.ID, "result_file_ids": []any{file.ID}}
	scene := contentObject{"key": "S1", "shots": []any{shot}}
	episode := contentObject{"key": "E1", "scenes": []any{scene}}
	body := contentObject{"episodes": []any{episode}}
	const object = "shot/E1/S1/SH003"
	board := workbench{object: {
		"selected":   {Human: true, workValue: workValue{Value: file.ID, FileVersion: ref.VersionID}},
		"generation": {CandidateInputs: map[string]string{ref.VersionID: "input|" + object + "|version"}},
	}}
	encoded, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	doc := publicationDocument{Root: contentObject{"ai_short_drama": body}}
	m := &doc.Opened.Manifest
	m.Files = []File{file}
	m.RunRefs = []RunRef{run}
	m.Extensions = map[string]json.RawMessage{workbenchKey: encoded}
	req := deliveryImport{Episode: "E1"}
	if !req.selectedOriginal(doc, v) {
		t.Fatal("selected original refused")
	}
	other := deliveryImport{Episode: "E2"}
	if other.selectedOriginal(doc, v) {
		t.Fatal("wrong episode")
	}
	m.RunRefs = nil
	if req.selectedOriginal(doc, v) {
		t.Fatal("missing run")
	}
	m.RunRefs = []RunRef{run}
	shot["review"] = contentObject{"state": "rejected"}
	if req.selectedOriginal(doc, v) {
		t.Fatal("rejected shot")
	}
	delete(shot, "review")
	commit := newID()
	master := File{ID: newID(), Role: "deliverable", Content: ref, Path: "deliverables/master/" + commit + "/成片.mp4"}
	m.Files = append(m.Files, master)
	if req.selectedOriginal(doc, v) {
		t.Fatal("unregistered duplicate")
	}
	entry := contentObject{"key": "upload_" + strings.ReplaceAll(commit, "-", ""), "episode_key": "E1", "file_ids": []any{master.ID}}
	body["deliverables"] = []any{entry}
	if !req.selectedOriginal(doc, v) {
		t.Fatal("master hid the selected original")
	}
	entry["episode_key"] = "E2"
	if req.selectedOriginal(doc, v) {
		t.Fatal("cross-episode alias")
	}
	entry["episode_key"] = "E1"
	shot["selected_result_file_id"] = master.ID
	if req.selectedOriginal(doc, v) {
		t.Fatal("master used as shot")
	}
}
