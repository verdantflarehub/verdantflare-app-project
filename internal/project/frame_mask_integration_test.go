//go:build integration

package project

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

func setupFrameSelection(t *testing.T) (*Service, *cutArtifacts, publicationFixture, Result) {
	t.Helper()
	ctx := t.Context()
	f, mem, _, start := setupPublicationSource(t, frameFixture(t))
	s := start()
	storage := &cutArtifacts{integrationArtifact: mem}
	s.content = storage
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	object := "frame/E2/S1/SH003"
	files := f.source.Manifest.Files
	src := files[len(files)-1]
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	mem.bytes[src.Content] = raw.Bytes()
	mem.versions[src.Content] = ContentVersion{SchemaVersion: 2, ContentRef: src.Content, MIME: "image/png", Size: int64(raw.Len()), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "user_import"}}
	head := f.source.RevisionID
	request := func(ops ...WorkbenchChange) CommitRequest {
		return CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	}
	guide := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + guide.VersionID
	var replacement bytes.Buffer
	if err := png.Encode(&replacement, image.NewGray(image.Rect(0, 0, 64, 36))); err != nil {
		t.Fatal(err)
	}
	v := ContentVersion{ContentRef: guide, SchemaVersion: 2, Size: int64(replacement.Len()), MIME: "image/png", SHA256: fmt.Sprintf("%x", sha256.Sum256(replacement.Bytes())), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "user_import"}}
	mem.versions[guide] = v
	mem.bytes[guide] = replacement.Bytes()
	uploaded, err := s.DashboardEdit(ctx, p, request(WorkbenchChange{Object: object, Field: "upload", Action: "attach", Value: &media, SHA256: v.SHA256}))
	if err != nil {
		t.Fatal(err)
	}
	return s, storage, f, uploaded
}

func selectionInput(f publicationFixture, uploaded Result, head, region, base string) CommitRequest {
	object := "frame/E2/S1/SH003"
	files := f.source.Manifest.Files
	src := files[len(files)-1]
	w, _ := readWorkbench(uploaded.Manifest)
	var ops []WorkbenchChange
	for field, value := range map[string]string{"prompt": "换灯罩", "source": files[0].Content.VersionID, "reference": src.ID, "guide": w[object]["upload"].Value, "region": region} {
		ops = append(ops, WorkbenchChange{Object: object, Field: field, Action: "edit", Value: &value, Base: base})
	}
	return CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
}

func TestFrameSelection(t *testing.T) {
	s, storage, f, uploaded := setupFrameSelection(t)
	ctx, p := t.Context(), f.principal
	p.ReviewOrigin = "human_interactive"
	object := "frame/E2/S1/SH003"
	head := uploaded.RevisionID
	input := func(region, base string) CommitRequest { return selectionInput(f, uploaded, head, region, base) }
	for _, bad := range []frameRegion{{40, 30, 0, 0, 0, 2}, {40, 30, 0, 0, 40, 30}, {40, 30, -1, 0, 1, 1}, {40, 30, 38, 20, 3, 2}, {40, 31, 1, 1, 5, 6}, {1 << 30, 1 << 30, 1, 1, 5, 6}} {
		if _, err := s.DashboardEdit(ctx, p, input(filmJSON(bad), "")); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	for _, bad := range []string{`{"width":40,"height":30,"w":5,"h":5}`, `{"width":40,"height":30,"x":0,"y":0,"w":2,"h":2,"x":1}`} {
		if _, err := parseFrameRegion(bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted incomplete or duplicate coordinates")
		}
	}
	if storage.exports != 0 {
		t.Fatal("invalid mask written")
	}
	good := input(filmJSON(frameRegion{40, 30, 11, 3, 7, 15}), "")
	got, err := s.DashboardEdit(ctx, p, good)
	if err != nil {
		t.Fatal(err)
	}
	head = got.RevisionID
	if again, e := s.DashboardEdit(ctx, p, good); e != nil || again.RevisionID != head || storage.exports != 1 {
		t.Fatal("duplicate mask", e)
	}
	w, _ := readWorkbench(got.Manifest)
	field := w[object]["mask"]
	if !field.Human || field.Version != good.CommitID || !ValidID(field.FileVersion) {
		t.Fatal("mask not pinned")
	}
	file := got.Manifest.Files[len(got.Manifest.Files)-1]
	if file.ID != field.Value || file.Content.VersionID != field.FileVersion {
		t.Fatal("wrong mask")
	}
	result, err := png.Decode(bytes.NewReader(storage.bytes[file.Content]))
	if err != nil {
		t.Fatal(err)
	}
	gray, ok := result.(*image.Gray)
	if !ok || gray.Bounds() != image.Rect(0, 0, 40, 30) {
		t.Fatal("not a source sized grayscale PNG")
	}
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			var expected uint8
			if x >= 11 && x < 18 && y >= 3 && y < 18 {
				expected = 255
			}
			if gray.GrayAt(x, y).Y != expected {
				t.Fatal("wrong selection", x, y)
			}
		}
	}
	choice := frameRequest{Project: f.source.ProjectID, Expected: head, Commit: newID()}
	choice.Changes.Frame = &frameChoice{object, file.ID, file.Content.VersionID}
	if _, e := s.dashboardFrame(ctx, p, choice); !errors.Is(e, ErrConflict) {
		t.Fatal("mask used as frame", e)
	}
	out, e := s.DashboardEdit(ctx, p, input("", good.CommitID))
	if e != nil {
		t.Fatal(e)
	}
	d := objectOf(f.root["ai_short_drama"])
	frameShot(d, "frame/E1/S1/SH003")["image_file_id"] = file.ID
	if !errors.Is(protectFrameEdits(nil, d, out.Manifest), ErrForbidden) {
		t.Fatal("director reused cleared mask on another shot")
	}
	board, _ := readWorkbench(out.Manifest)
	if board[object]["mask"].Value != "" || storage.exports != 1 || generationInputs("ai_short_drama", board[object]) == generationInputs("ai_short_drama", w[object]) {
		t.Fatal("clear left stale mask")
	}
}

// A pending change is not the shot. Once adopted, even a still-readable
// original must no longer qualify the old job for a claim or a return.
func TestCrewFrameSelection(t *testing.T) {
	s, _, f, uploaded := setupFrameSelection(t)
	wire := newEntryWire(t, s)
	ctx, p := t.Context(), f.principal
	pid := f.source.ProjectID
	human := p
	human.ReviewOrigin = "human_interactive"
	worker, collector := p, p
	worker.SubjectID, collector.SubjectID = newID(), newID()
	for _, u := range []Principal{worker, collector} {
		if _, e := s.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: pid, SubjectID: u.SubjectID, ChangeID: newID(), Role: "reader"}); e != nil {
			t.Fatal(e)
		}
	}
	call := func(actor Principal, name string, req, out any) {
		t.Helper()
		actor.RequestID = newID()
		if status, e := wire.call(actor, name, req, true, out); status != 200 || e != nil {
			t.Fatal(name, status, e)
		}
	}
	dispatch := func(episode string, current Result) CrewRequest {
		t.Helper()
		// Resolve the shot from the actual document at this revision.
		d, e := s.readDramaRevision(ctx, p, current.Manifest, current.RevisionID)
		if e != nil {
			t.Fatal(e)
		}
		img := str(frameShot(d, "frame/"+episode+"/S1/SH003")["image_file_id"])
		v := crewFileVersions(current.Manifest)[img]
		if !ValidID(v) {
			t.Fatal("missing source")
		}
		token := strings.Repeat("d", 64)
		req := CrewRequest{ProjectID: pid, TaskID: newID(), Event: newID(), Action: "dispatch", Assignment: &CrewAssignment{
			Kind: "crew", Stage: "shooting", Human: true, EpisodeKey: episode, SceneKey: "S1", TargetKind: "shot", TargetKey: "SH003",
			Worker: worker.SubjectID, Collector: collector.SubjectID, Revision: current.RevisionID, Brief: "接绳", Budget: 120,
			LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Inputs: []CrewFile{{FileID: img, VersionID: v, Purpose: "分镜图"}},
		}}
		var receipt crewReceipt
		call(p, "project.crew_task", req, &receipt)
		return CrewRequest{ProjectID: pid, TaskID: req.TaskID, Event: newID(), Generation: receipt.Generation, Action: "claim", LeaseToken: token}
	}
	readShot := func(reader Principal, revisionID string, want workField) {
		t.Helper()
		var opened OpenResult
		call(reader, "project.open", OpenRequest{ProjectID: pid}, &opened)
		if opened.CanWrite || opened.RevisionID != revisionID || opened.HeadRevisionID != revisionID {
			t.Fatal("reader did not open the current revision")
		}
		d, err := s.readDramaRevision(ctx, reader, opened.Manifest, opened.RevisionID)
		if err != nil {
			t.Fatal(err)
		}
		img := str(frameShot(d, "frame/E2/S1/SH003")["image_file_id"])
		if img != want.Value || crewFileVersions(opened.Manifest)[img] != want.FileVersion {
			t.Fatal("reader saw a different frame")
		}
	}
	active, waiting, other := dispatch("E2", uploaded), dispatch("E2", uploaded), dispatch("E1", uploaded)
	draft, e := s.DashboardEdit(ctx, human, selectionInput(f, uploaded, uploaded.RevisionID, filmJSON(frameRegion{40, 30, 2, 2, 5, 5}), ""))
	if e != nil {
		t.Fatal(e)
	}
	call(worker, "project.crew_task", active, &crewReceipt{})
	w, _ := readWorkbench(draft.Manifest)
	object := "frame/E2/S1/SH003"
	readShot(worker, draft.RevisionID, w[object]["reference"])
	image := w[object]["upload"]
	change := frameRequest{Project: pid, Expected: draft.RevisionID, Commit: newID()}
	change.Changes.Frame = &frameChoice{object, image.Value, image.FileVersion}
	adopted, e := s.dashboardFrame(ctx, human, change)
	if e != nil {
		t.Fatal(e)
	}
	active.Action, active.Event, active.Submission = "submit", newID(), &CrewSubmission{Kind: "progress", Note: "旧图交回"}
	for _, req := range []CrewRequest{active, waiting} {
		if _, e := s.CrewTask(ctx, worker, req); !errors.Is(e, ErrConflict) {
			t.Fatal("old frame", req.Action, e)
		}
	}
	call(worker, "project.crew_task", other, &crewReceipt{})
	fresh := dispatch("E2", adopted)
	call(worker, "project.crew_task", fresh, &crewReceipt{})
	readShot(worker, adopted.RevisionID, image)
	readShot(collector, adopted.RevisionID, image)
	var page struct {
		Items []CrewTaskSummary `json:"items"`
	}
	call(p, "project.crew_task_list", CrewTaskListRequest{ProjectID: pid, IncludeProduction: true}, &page)
	if len(page.Items) != 4 {
		t.Fatal("lost history")
	}
	for _, row := range page.Items {
		switch row.TaskID {
		case active.TaskID, waiting.TaskID:
			if row.ProductionRevision != "" || len(row.InputFiles) > 0 {
				t.Fatal("old frame still current")
			}
		case fresh.TaskID, other.TaskID:
			want := image
			if row.TaskID == other.TaskID {
				want = w[object]["reference"]
			}
			if row.ProductionRevision != adopted.RevisionID || len(row.InputFiles) != 1 || row.InputFiles[0].FileID != want.Value || row.InputFiles[0].VersionID != want.FileVersion {
				t.Fatal("wrong input after adoption")
			}
		default:
			t.Fatal("unknown task")
		}
	}
}
