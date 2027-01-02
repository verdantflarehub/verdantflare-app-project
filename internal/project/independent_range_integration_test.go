//go:build integration

package project

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestIndependentRangeMCP(t *testing.T) {
	ctx := t.Context()
	f := newPublicationFixture(t)
	m := &f.source.Manifest
	m.Files[1].Path = "boards/night.png"
	m.Files[2].Path = "boards/light.png"
	var shots []any
	for i, key := range []string{"A", "B", "C"} {
		shots = append(shots, contentObject{"key": key, "title": key, "image_file_id": m.Files[1+i%2].ID, "duration_seconds": 4, "review": contentObject{"state": "unreviewed"}})
	}
	d := objectOf(f.root["ai_short_drama"])
	d["episodes"] = []any{contentObject{"key": "E1", "title": "夜渡", "scenes": []any{contentObject{"key": "S1", "title": "江边", "shots": shots}}}}
	f, content, _, start := setupPublicationSource(t, f)
	s := start()
	wire := newEntryWire(t, s)
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	pid, head := f.source.ProjectID, f.source.RevisionID
	const object = "range/E1/S1/A/C"
	open := func(key string) *IndependentRange {
		t.Helper()
		var out OpenResult
		p.RequestID = newID()
		status, err := wire.call(p, "project.open", OpenRequest{ProjectID: pid, ShotObject: key}, true, &out)
		if err != nil || status != 200 || out.RevisionID != head || len(out.IndependentShots) != 0 {
			t.Fatal("open range", status, err)
		}
		return out.IndependentRange
	}
	edit := func(ops ...WorkbenchChange) error {
		out, e := s.DashboardEdit(ctx, p, CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if e == nil {
			head = out.RevisionID
		}
		return e
	}
	field := func(name, value string) WorkbenchChange {
		return WorkbenchChange{Object: object, Field: name, Value: &value, Action: "edit"}
	}
	tail := field("sound", "别回头")
	tail.Object = "shot/E1/S1/C"
	if e := edit(field("order", `["A","B","C"]`), field("requirement", "一镜到底"), tail); e != nil {
		t.Fatal(e)
	}
	for i, key := range []string{"A", "B", "C"} {
		if open(object) != nil {
			t.Fatal("missing board accepted", i)
		}
		img := m.Files[1+i%2]
		req := frameRequest{Project: pid, Expected: head, Commit: newID()}
		req.Changes.Frame = &frameChoice{"frame/E1/S1/" + key, img.ID, img.Content.VersionID}
		out, e := s.dashboardFrame(ctx, p, req)
		if e != nil {
			t.Fatal("confirm original", e)
		}
		head = out.RevisionID
	}
	spec := open(object)
	if spec == nil || spec.Object != object || spec.Seconds != 12 || !validCrewDigest(spec.Versions) || !slices.Equal(spec.ShotKeys, []string{"A", "B", "C"}) ||
		!slices.Equal(spec.Images, []string{m.Files[1].Content.VersionID, m.Files[2].Content.VersionID}) || !strings.Contains(spec.Prompt, "别回头") ||
		!strings.Contains(spec.Prompt, "C（4 秒，参考图 1）") {
		t.Fatalf("range: %+v", spec)
	}
	for _, key := range []string{"", "range/E1/S1/C/A", "range/E2/S1/A/C", "range/E1/S2/A/C"} {
		if open(key) != nil {
			t.Fatal("wrong range", key)
		}
	}
	source := head
	ref := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + ref.VersionID
	task := "video_task_" + strings.Repeat("a", 32)
	sha := strings.Repeat("a", 64)
	content.versions[ref] = ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "video/mp4", SHA256: sha, CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: pid, Kind: "task_output", RunID: task, ServiceID: "video"}}
	content.bytes[ref] = []byte("candidate")
	receipt := func(stamp string) WorkbenchChange {
		return field("generation", filmJSON(contentObject{"revision": source, "versions": stamp, "taskId": task, "status": "succeeded", "outputs": []any{contentObject{"artifactId": media, "sha256": sha}}}))
	}
	attach := WorkbenchChange{Object: object, Field: "candidate", Action: "attach", Value: &media, SHA256: sha, TaskID: task}
	if e := edit(receipt(strings.Repeat("e", 64))); e != nil {
		t.Fatal(e)
	}
	if e := edit(attach); !errors.Is(e, ErrForbidden) {
		t.Fatal("forged range", e)
	}
	opened, err := s.Open(ctx, p, pid, head)
	if err != nil {
		t.Fatal(err)
	}
	board, _ := readWorkbench(opened.Manifest)
	reorder := field("order", `["A","C"]`)
	reorder.Base = board[object]["order"].Version
	if e := edit(reorder); !errors.Is(e, ErrConflict) {
		t.Fatal("remapped history", e)
	}
	doc, _, err := s.readProjectContentDoc(ctx, p, opened.Manifest, head)
	if err != nil {
		t.Fatal(err)
	}
	body := objectOf(doc["ai_short_drama"])
	check := func(want bool) {
		t.Helper()
		got, _ := rangeSpecification(opened.Manifest, doc, board, object, nil)
		if (got != nil) != want {
			t.Fatal("unexpected range eligibility", want)
		}
	}
	check(true)
	body["globals"] = []any{contentObject{"kind": "character", "key": "hero", "name": "船夫", "states": []any{contentObject{"key": "day"}, contentObject{"key": "night"}}}}
	usage := func(key, state string) contentObject {
		return contentObject{"key": key, "global_key": "hero", "state_key": state, "target": contentObject{"episode_key": "E1", "scene_key": "S1", "shot_key": "B"}}
	}
	other := usage("second", "night")
	body["usages"] = []any{usage("first", "day"), other}
	check(false)
	other["segment"] = contentObject{"label": "转身后"}
	check(true)
	other["version_key"] = "missing"
	check(false)
	delete(other, "version_key")
	middle := frameShot(body, "frame/E1/S1/B")
	middle["review"] = contentObject{"state": "approved"}
	check(false)
	generation := receipt(spec.Versions)
	generation.Base = board[object]["generation"].Version
	if e := edit(generation); e != nil {
		t.Fatal(e)
	}
	if open(object).Versions != spec.Versions {
		t.Fatal("saving receipt changed inputs")
	}
	note := field("requirement", "停在岸边")
	note.Base = board[object]["requirement"].Version
	if e := edit(note); e != nil {
		t.Fatal(e)
	}
	if open(object).Versions == spec.Versions {
		t.Fatal("changed prompt still current")
	}
	if e := edit(attach); e != nil {
		t.Fatal("recover from original source", e)
	}
	opened, err = s.Open(ctx, p, pid, head)
	if err != nil {
		t.Fatal(err)
	}
	board, _ = readWorkbench(opened.Manifest)
	if board[object]["generation"].CandidateInputs[ref.VersionID] != spec.Versions || board[object]["candidate"].FileVersion != ref.VersionID ||
		board[object]["selected"].Value != "" || board[tail.Object]["candidate"].Value != "" {
		t.Fatal("lost or duplicated range candidate")
	}
}
