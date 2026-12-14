//go:build integration

package project

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

func TestCraftTaskListIsScopedAndRedacted(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, db, &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: map[ContentRef][]byte{}}, integrationAssets{}, &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}})
	if err != nil {
		t.Fatal(err)
	}
	owner := Principal{OrganizationID: id(330), SubjectID: id(331), RequestID: newID()}
	created, err := svc.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "Craft list", Category: "creative_video", EntryPath: "brief.md", EntryText: "# Brief"})
	if err != nil {
		t.Fatal(err)
	}
	var projectID string
	if err = db.QueryRow(ctx, "SELECT project_id::text FROM studio.project_revisions WHERE revision_id=$1", created.RevisionID).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	worker := owner
	worker.SubjectID = newID()
	collector := owner
	collector.SubjectID = newID()
	for _, member := range []Principal{worker, collector} {
		if _, err = svc.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: projectID, SubjectID: member.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	token := strings.Repeat("a", 64)
	makeTask := func(target string) string {
		t.Helper()
		taskID := newID()
		assignment := CrewAssignment{LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Worker: worker.SubjectID,
			Collector: collector.SubjectID, Revision: created.RevisionID, Kind: "craft", Brief: "检查航向", TargetKind: "shot", TargetKey: target,
			Inputs: []CrewFile{}, Human: false, Budget: 60}
		res, callErr := svc.CrewTask(ctx, owner, CrewRequest{ProjectID: projectID, TaskID: taskID, Action: "dispatch", Event: newID(), Assignment: &assignment})
		if callErr != nil {
			t.Fatal(callErr)
		}
		generation := res.(crewReceipt).Generation
		if _, callErr = svc.CrewTask(ctx, worker, CrewRequest{ProjectID: projectID, TaskID: taskID, Action: "claim", Event: newID(), Generation: generation, LeaseToken: token}); callErr != nil {
			t.Fatal(callErr)
		}
		if _, callErr = svc.CrewTask(ctx, worker, CrewRequest{ProjectID: projectID, TaskID: taskID, Action: "submit", Event: newID(), Generation: generation, LeaseToken: token, Submission: &CrewSubmission{Kind: "opinion", Note: "第 2 镜屏幕方向应继续顺流"}}); callErr != nil {
			t.Fatal(callErr)
		}
		return taskID
	}
	t.Run("production revision note survives resubmission", func(t *testing.T) {
		taskID := newID()
		actor := owner
		actor.ReviewOrigin = "human_interactive"
		generation := ""
		run := func(p Principal, req CrewRequest) crewReceipt {
			t.Helper()
			req.TaskID, req.ProjectID, req.Generation = taskID, projectID, generation
			if req.Event == "" {
				req.Event = newID()
			}
			if p.SubjectID == worker.SubjectID {
				req.LeaseToken = token
			}
			result, e := svc.CrewTask(ctx, p, req)
			if e != nil {
				t.Fatal(req.Action, e)
			}
			return result.(crewReceipt)
		}
		generation = run(owner, CrewRequest{Action: "dispatch", Assignment: &CrewAssignment{
			LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Worker: worker.SubjectID, Collector: collector.SubjectID,
			Revision: created.RevisionID, Kind: "crew", Brief: "核对镜头", TargetKind: "shot", TargetKey: "s1", EpisodeKey: "e1", SceneKey: "c1",
			Inputs: []CrewFile{}, Human: true, Budget: 60}}).Generation
		run(worker, CrewRequest{Action: "claim"})
		file := created.Manifest.Files[0]
		submit := func(sub CrewSubmission) string {
			return run(worker, CrewRequest{Action: "submit", Submission: &sub}).Event
		}
		propose := func() string {
			event := submit(CrewSubmission{Kind: "candidate", File: &CrewFile{FileID: file.ID, VersionID: file.Content.VersionID}})
			submit(CrewSubmission{Kind: "qc", Candidate: event, Note: "通过", Verdict: "pass"})
			return event
		}
		first := propose()
		req := CrewRequest{Action: "revise", ExpectedRevision: created.RevisionID, Event: newID(), Submission: &CrewSubmission{Kind: "revision", Candidate: first, Note: "缩短片尾"}}
		run(actor, req)
		submit(CrewSubmission{Kind: "progress", Note: "调整中"})
		next := propose()
		run(actor, req)
		list, e := svc.CrewTaskList(ctx, actor, CrewTaskListRequest{ProjectID: projectID, IncludeProduction: true})
		if e != nil {
			t.Fatal(e)
		}
		for _, row := range list.(map[string]any)["items"].([]CrewTaskSummary) {
			if row.TaskID != taskID {
				continue
			}
			if row.CandidateID != next || row.LastRevisionNote != "缩短片尾" || row.LastRevisionAt == nil || row.Progress != "调整中" || row.Opinion != nil || row.ProductionRevision != created.RevisionID {
				t.Fatal("lost current generation feedback or candidate")
			}
			if run(actor, CrewRequest{Action: "select", ExpectedRevision: created.RevisionID, Submission: &CrewSubmission{Kind: "selection", Candidate: next}}).Phase != "selected" {
				t.Fatal("selection")
			}
			latest, e := svc.CrewTaskList(ctx, actor, CrewTaskListRequest{ProjectID: projectID, IncludeProduction: true})
			if e != nil {
				t.Fatal(e)
			}
			for _, adopted := range latest.(map[string]any)["items"].([]CrewTaskSummary) {
				if adopted.TaskID != taskID {
					continue
				}
				if adopted.SelectedID != next || adopted.SelectedFile == nil || adopted.SelectedFile.FileID != file.ID || adopted.CandidateID != "" || adopted.Phase != "selected" {
					t.Fatal("selection did not survive reopening")
				}
				return
			}
			t.Fatal("selection missing")
		}
		t.Fatal("missing production task")
	})

	firstTaskID := makeTask("S02")
	makeTask("S03")
	first, err := svc.CrewTaskList(ctx, owner, CrewTaskListRequest{ProjectID: projectID, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	page := first.(map[string]any)
	items := page["items"].([]CrewTaskSummary)
	if len(items) != 1 || items[0].TargetKind != "shot" || items[0].Opinion == nil || items[0].Opinion.Note == "" {
		t.Fatalf("unexpected first page: %+v", items)
	}
	second, err := svc.CrewTaskList(ctx, owner, CrewTaskListRequest{ProjectID: projectID, Limit: 1, Cursor: page["next_cursor"].(string)})
	if err != nil || len(second.(map[string]any)["items"].([]CrewTaskSummary)) != 1 {
		t.Fatalf("pagination failed: %v %+v", err, second)
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"lease_sha256", "worker_id", "collector_id", token} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("list exposed %s", secret)
		}
	}
	opinions, err := svc.CrewTaskOpinions(ctx, owner, CrewTaskOpinionsRequest{ProjectID: projectID, TaskID: firstTaskID})
	if err != nil {
		t.Fatal(err)
	}
	history := opinions.(map[string]any)["items"].([]CrewOpinionEvent)
	if len(history) != 1 || history[0].Note != "第 2 镜屏幕方向应继续顺流" {
		t.Fatalf("wrong opinion history: %+v", history)
	}
	encoded, err = json.Marshal(opinions)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"lease_sha256", "worker_id", "collector_id", token} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("opinion history exposed %s", secret)
		}
	}
	stranger := owner
	stranger.SubjectID = newID()
	if _, err = svc.CrewTaskList(ctx, stranger, CrewTaskListRequest{ProjectID: projectID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-member read: %v", err)
	}
	if _, err = svc.CrewTaskOpinions(ctx, stranger, CrewTaskOpinionsRequest{ProjectID: projectID, TaskID: firstTaskID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-member opinion read: %v", err)
	}
	other, err := svc.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "Other project", Category: "creative_video", EntryPath: "brief.md", EntryText: "# Other"})
	if err != nil {
		t.Fatal(err)
	}
	var otherProjectID string
	if err = db.QueryRow(ctx, "SELECT project_id::text FROM studio.project_revisions WHERE revision_id=$1", other.RevisionID).Scan(&otherProjectID); err != nil {
		t.Fatal(err)
	}
	foreign, err := svc.CrewTaskOpinions(ctx, owner, CrewTaskOpinionsRequest{ProjectID: otherProjectID, TaskID: firstTaskID})
	if err != nil {
		t.Fatal(err)
	}
	if got := foreign.(map[string]any)["items"].([]CrewOpinionEvent); len(got) != 0 {
		t.Fatalf("cross-project opinion leaked: %+v", got)
	}
}
