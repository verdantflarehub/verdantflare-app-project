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
