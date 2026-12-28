//go:build integration

package project

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCrewCurrentShotBeforeClaimAndReturn(t *testing.T) {
	s := newCrewTestService(t)
	ctx := t.Context()
	owner := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID(), ReviewOrigin: "human_interactive"}
	created, err := s.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "雨夜", Category: "ai_short_drama", ProductionFormat: "series", EntryPath: "brief.md", EntryText: "接绳"})
	if err != nil {
		t.Fatal(err)
	}
	projectID := created.ProjectID
	worker := owner
	worker.SubjectID = newID()
	worker.ReviewOrigin = ""
	collector := worker
	collector.SubjectID = newID()
	for _, p := range []Principal{worker, collector} {
		if _, err = s.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: projectID, SubjectID: p.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	m, _, err := revision(ctx, s.db, owner.OrganizationID, projectID, created.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("2", 64)
	assign := CrewAssignment{Kind: "crew", Worker: worker.SubjectID, Collector: collector.SubjectID, Revision: created.RevisionID, TargetKind: "shot", TargetKey: "SH003", EpisodeKey: "E2", SceneKey: "S1", Brief: "接绳", Budget: 90, LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Inputs: []CrewFile{{FileID: m.Files[0].ID, VersionID: m.Files[0].Content.VersionID, Purpose: "source"}}}
	dispatch := func() CrewRequest {
		req := CrewRequest{ProjectID: projectID, TaskID: newID(), Event: newID(), Action: "dispatch", Assignment: &assign}
		res, e := s.CrewTask(ctx, owner, req)
		if e != nil {
			t.Fatal("dispatch", e)
		}
		return CrewRequest{ProjectID: projectID, TaskID: req.TaskID, Event: newID(), Generation: res.(crewReceipt).Generation, Action: "claim", LeaseToken: token}
	}
	first, second := dispatch(), dispatch()
	edit := func(rev, key string) string {
		text := "风灯保持亮着"
		changes := []WorkbenchChange{{Object: key, Field: "board", Action: "edit", Value: &text}}
		next, e := s.DashboardEdit(ctx, owner, CommitRequest{ProjectID: projectID, ExpectedRevisionID: rev, CommitID: newID(), Changes: &Changes{Workbench: &changes}})
		if e != nil {
			t.Fatal("edit", e)
		}
		return next.RevisionID
	}
	head := edit(created.RevisionID, "shot/E1/S1/SH003")
	if _, err = s.CrewTask(ctx, worker, first); err != nil {
		t.Fatal("unrelated edit", err)
	}
	head = edit(head, "shot/E2/S1/SH003")
	if _, err = s.CrewTask(ctx, worker, second); !errors.Is(err, ErrConflict) {
		t.Fatal("stale claim", err)
	}
	first.Event, first.Action, first.Submission = newID(), "submit", &CrewSubmission{Kind: "progress", Note: "old"}
	if _, err = s.CrewTask(ctx, worker, first); !errors.Is(err, ErrConflict) {
		t.Fatal("stale return", err)
	}
	list, err := s.CrewTaskList(ctx, owner, CrewTaskListRequest{ProjectID: projectID, IncludeProduction: true})
	if err != nil {
		t.Fatal(err)
	}
	rows := list.(map[string]any)["items"].([]CrewTaskSummary)
	if len(rows) != 2 {
		t.Fatal("missing history")
	}
	for _, row := range rows {
		if row.ProductionRevision != "" || len(row.InputFiles) > 0 {
			t.Fatal("stale task advertised as current")
		}
	}
	assign.Revision = head
	if _, err = s.CrewTask(ctx, worker, dispatch()); err != nil {
		t.Fatal("current claim", err)
	}
}

func TestCrewRangePreservesShotChoices(t *testing.T) {
	s := newCrewTestService(t)
	ctx := t.Context()
	owner := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID(), ReviewOrigin: "human_interactive"}
	created, err := s.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "渡口", Category: "ai_short_drama", ProductionFormat: "series", EntryPath: "brief.md", EntryText: "回头"})
	if err != nil {
		t.Fatal(err)
	}
	const object = "range/E1/S1/SH003/SH004"
	const original = "shot/E1/S1/SH003"
	action, order, note := "接住绳子再回头", `["SH003","SH004"]`, "绳断才灭"
	write := func(rev string, ops []WorkbenchChange) CommitRequest {
		return CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: rev, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	}
	one := write(created.RevisionID, []WorkbenchChange{{Object: original, Field: "board", Action: "edit", Value: &action}})
	shot, err := s.DashboardEdit(ctx, owner, one)
	if err != nil {
		t.Fatal(err)
	}
	both := write(shot.RevisionID, []WorkbenchChange{{Object: object, Field: "order", Action: "edit", Value: &order}, {Object: object, Field: "requirement", Action: "edit", Value: &note}})
	result, err := s.DashboardEdit(ctx, owner, both)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.DashboardEdit(ctx, owner, both)
	if err != nil || retry.RevisionID != result.RevisionID {
		t.Fatal("original receipt not recovered", err)
	}
	m, _, err := revision(ctx, s.db, owner.OrganizationID, created.ProjectID, result.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	w, err := readWorkbench(m)
	if err != nil || w[original]["board"].Version != one.CommitID || w[original]["board"].Value != action || w[object]["order"].Value != order || w[object]["requirement"].Value != note || !w[object]["requirement"].Human {
		t.Fatal("unexpected range or shot changes", err)
	}
	stale := write(shot.RevisionID, *both.Changes.Workbench)
	if _, err = s.DashboardEdit(ctx, owner, stale); !errors.Is(err, ErrConflict) {
		t.Fatal("stale range accepted", err)
	}
}

// Only the tail of this two-shot take uses the day coat. A change in its
// definition must not invalidate the explicitly dressed first shot.
func TestCrewLookInputsMCP(t *testing.T) {
	fixture := frameFixture(t)
	m := &fixture.source.Manifest
	frame := m.Files[len(m.Files)-1]
	add := func(path string) File {
		file := File{ID: newID(), Path: path, Role: "reference", Content: ContentRef{newID(), newID(), newID()}}
		m.Files = append(m.Files, file)
		fixture.data[file.Content] = []byte("fixture")
		return file
	}
	note, picture := add("costume/day.md"), add("costume/blue.png")
	d := objectOf(fixture.root["ai_short_drama"])
	d["globals"] = append(listOf(d["globals"]), actorForLook("boatman", "船工"), actorForLook("passenger", "旅客"))
	d["usages"] = append(listOf(d["usages"]), contentObject{"key": "aboard", "global_key": "boatman", "state_key": "day", "target": contentObject{"episode_key": "E2"}})
	coat := uniqueDramaObject(d["globals"], "hero")
	coat["kind"] = "wardrobe"
	uniqueDramaObject(coat["states"], "day")["definition_refs"] = []any{contentObject{"file_id": note.ID}}
	for _, k := range []string{"SH003", "SH004"} {
		frameShot(d, "frame/E2/S1/"+k)["duration_seconds"] = 4
	}
	first, last := lookShot{"E2", "S1", "SH003"}, lookShot{"E2", "S1", "SH004"}
	if err := (shotLook{Material: "hero", State: "dark", Shots: []lookShot{first}}).apply(d, newID()); err != nil {
		t.Fatal(err)
	}
	f, _, _, start := setupPublicationSource(t, fixture)
	s := start()
	wire := newEntryWire(t, s)
	ctx, owner := t.Context(), f.principal
	pid := f.source.ProjectID
	human, worker, collector := owner, owner, owner
	human.ReviewOrigin = "human_interactive"
	worker.SubjectID, collector.SubjectID = newID(), newID()
	for _, actor := range []Principal{worker, collector} {
		if _, err := s.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: pid, SubjectID: actor.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	field := func(name, value string) WorkbenchChange {
		return WorkbenchChange{Object: "range/E2/S1/SH003/SH004", Field: name, Action: "edit", Value: &value}
	}
	ops := []WorkbenchChange{field("order", `["SH003","SH004"]`), field("requirement", "接绳后灯灭")}
	current, err := s.DashboardEdit(ctx, human, CommitRequest{ProjectID: pid, CommitID: newID(), ExpectedRevisionID: f.source.RevisionID, Changes: &Changes{Workbench: &ops}})
	if err != nil {
		t.Fatal(err)
	}
	call := func(p Principal, tool string, in, out any) {
		t.Helper()
		p.RequestID = newID()
		if code, err := wire.call(p, tool, in, true, out); code != 200 || err != nil {
			t.Fatal(tool, code, err)
		}
	}
	send := func(shot string, inputs ...File) CrewRequest {
		t.Helper()
		token := strings.Repeat("b", 64)
		a := CrewAssignment{Kind: "crew", Stage: "shooting", Human: true, TargetKind: "shot", TargetKey: shot, EpisodeKey: "E2", SceneKey: "S1", Revision: current.RevisionID, Brief: "接绳", Worker: worker.SubjectID, Collector: collector.SubjectID, Budget: 120, LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token)))}
		if shot == "" {
			a.TargetKey, a.TargetKind, a.ShotKeys = first.Shot, "shot_range", []string{first.Shot, last.Shot}
		}
		for _, file := range inputs {
			a.Inputs = append(a.Inputs, CrewFile{FileID: file.ID, VersionID: file.Content.VersionID, Purpose: "参考"})
		}
		r := CrewRequest{ProjectID: pid, TaskID: newID(), Event: newID(), Action: "dispatch", Assignment: &a}
		var receipt crewReceipt
		call(owner, "project.crew_task", r, &receipt)
		return CrewRequest{ProjectID: pid, TaskID: r.TaskID, Event: newID(), Generation: receipt.Generation, Action: "claim", LeaseToken: token}
	}
	expectStale := func(req CrewRequest) {
		t.Helper()
		worker.RequestID = newID()
		if code, e := wire.call(worker, "project.crew_task", req, true, nil); code != 409 || e != nil {
			t.Errorf("superseded %s: status=%d err=%v", req.Action, code, e)
		}
	}
	// The fixed frame is unchanged. The referenced definition belongs to the
	// appearance in the project document, not the assignment's file list.
	unaffected, tail, pair := send(first.Shot, frame), send(last.Shot, frame), send("", frame)
	call(worker, "project.crew_task", pair, &crewReceipt{})
	changed := "深蓝衣襟"
	updates := []FileUpdate{{ID: note.ID, Path: note.Path, Role: note.Role, MIME: "text/markdown", Text: &changed}}
	before, _ := crewDocument(current.Manifest)
	current, err = s.Commit(ctx, owner, CommitRequest{ProjectID: pid, CommitID: newID(), ExpectedRevisionID: current.RevisionID, Changes: &Changes{UpsertFiles: &updates}})
	if err != nil {
		t.Fatal("update definition", err)
	}
	if after, _ := crewDocument(current.Manifest); before != after || crewFileVersions(current.Manifest)[note.ID] == note.Content.VersionID {
		t.Fatal("expected same document and changed definition")
	}
	expectStale(tail)
	pair.Action, pair.Event, pair.Submission = "submit", newID(), &CrewSubmission{Kind: "progress", Note: "旧服装"}
	expectStale(pair)
	list := func() []CrewTaskSummary {
		t.Helper()
		var page struct {
			Items []CrewTaskSummary `json:"items"`
		}
		call(owner, "project.crew_task_list", CrewTaskListRequest{ProjectID: pid, IncludeProduction: true}, &page)
		return page.Items
	}
	rows := list()
	if len(rows) != 3 {
		t.Fatal("missing original tasks")
	}
	for _, row := range rows {
		if row.TaskID == unaffected.TaskID {
			if row.ProductionRevision != current.RevisionID || len(row.InputFiles) != 1 {
				t.Fatal("wrong costume scope")
			}
		} else if row.ProductionRevision != "" || len(row.InputFiles) > 0 {
			t.Fatal("superseded costume still current")
		}
	}
	waiting := send("", frame)
	choice := shotLookRequest{ProjectID: pid, ExpectedRevisionID: current.RevisionID, CommitID: newID()}
	choice.Changes.Look = &shotLook{Material: "hero", State: "day", Shots: []lookShot{last}, Image: &frameChoice{"look/E2/S1/SH004/hero", picture.ID, picture.Content.VersionID}}
	current, err = s.dashboardShotLook(ctx, human, choice)
	if err != nil {
		t.Fatal("adopt", err)
	}
	expectStale(waiting)
	call(worker, "project.crew_task", unaffected, &crewReceipt{})
	fresh := send("", frame, picture)
	call(worker, "project.crew_task", fresh, &crewReceipt{})
	for _, actor := range []Principal{worker, collector} {
		var opened OpenResult
		call(actor, "project.open", OpenRequest{ProjectID: pid}, &opened)
		doc, e := s.readDramaRevision(ctx, actor, opened.Manifest, opened.RevisionID)
		if e != nil || opened.CanWrite || opened.RevisionID != current.RevisionID {
			t.Fatal("read", e)
		}
		key := "look_" + strings.ReplaceAll(choice.CommitID, "-", "")
		v := uniqueDramaObject(uniqueDramaObject(doc["globals"], "hero")["versions"], key)
		found := false
		for _, raw := range listOf(doc["usages"]) {
			u := objectOf(raw)
			if loc := lookLocation(u); loc.episode == "E2" && loc.shot == last.Shot && u["human"] == true && u["version_key"] == key {
				found = true
			}
		}
		if !found || len(listOf(v["file_refs"])) != 1 || !contentEqual(objectOf(listOf(v["file_refs"])[0])["content_ref"], picture.Content) {
			t.Fatal("missing current shot picture")
		}
	}
	rows = list()
	if len(rows) != 5 {
		t.Fatal("history")
	}
	for _, row := range rows {
		switch row.TaskID {
		case fresh.TaskID:
			if row.ProductionRevision != current.RevisionID || len(row.InputFiles) != 2 || row.InputFiles[1].VersionID != picture.Content.VersionID {
				t.Fatal("missing new input")
			}
		case unaffected.TaskID:
			if row.ProductionRevision != current.RevisionID || len(row.InputFiles) != 1 {
				t.Fatal("manual exception lost")
			}
		default:
			if row.ProductionRevision != "" || len(row.InputFiles) != 0 {
				t.Error("stale input still executable")
			}
		}
	}

	// The inherited boatman is replaced only in the tail. Previously valid
	// range work must stop even though the frame and coat have not changed.
	nextFirst := send(first.Shot, frame)
	oldTail := send(last.Shot, frame, picture)
	choice.ExpectedRevisionID, choice.CommitID = current.RevisionID, newID()
	choice.Changes.Look = &shotLook{Material: "passenger", Replaces: "boatman", State: "day", Shots: []lookShot{last}}
	current, err = s.dashboardShotLook(ctx, human, choice)
	if err != nil {
		t.Fatal("recast", err)
	}
	expectStale(oldTail)
	fresh.Action, fresh.Event, fresh.Submission = "submit", newID(), &CrewSubmission{Kind: "progress", Note: "原人物"}
	expectStale(fresh)
	call(worker, "project.crew_task", nextFirst, &crewReceipt{})
	recast := send("", frame, picture)
	call(worker, "project.crew_task", recast, &crewReceipt{})
	for _, actor := range []Principal{worker, collector} {
		var opened OpenResult
		call(actor, "project.open", OpenRequest{ProjectID: pid}, &opened)
		doc, e := s.readDramaRevision(ctx, actor, opened.Manifest, opened.RevisionID)
		if e != nil || opened.RevisionID != current.RevisionID {
			t.Fatal("read recast", e)
		}
		inputs := func(shot lookShot) contentObject {
			return crewDramaInputs(contentObject{"ai_short_drama": doc}, CrewAssignment{EpisodeKey: shot.Episode, SceneKey: shot.Scene, TargetKey: shot.Shot})
		}
		key := "usage/look_" + strings.ReplaceAll(choice.CommitID, "-", "") + "_0"
		tail, head := inputs(last), inputs(first)
		use := listOf(tail[key])
		if len(use) != 2 || objectOf(use[1])["key"] != "passenger" || tail["usage/aboard"] != nil || head["usage/aboard"] == nil || head[key] != nil {
			t.Fatal("incorrect cast after re-read")
		}
	}
}
