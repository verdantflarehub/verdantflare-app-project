//go:build integration

package project

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
	"slices"
	"strings"
	"testing"
	"time"
)

func newCrewTestService(t *testing.T) *Service {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrations.CheckCrewTask(ctx, db); err != nil {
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
	return svc
}

func TestCrewGenerationRecoveryAndSelection(t *testing.T) {
	ctx := context.Background()
	svc := newCrewTestService(t)
	db := svc.db
	owner := Principal{OrganizationID: id(30), SubjectID: id(31), RequestID: newID()}
	created, err := svc.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "Crew test", Category: "image", EntryPath: "brief.md", EntryText: "# Brief"})
	if err != nil {
		t.Fatal(err)
	}
	var projectID string
	if err = db.QueryRow(ctx, "SELECT project_id::text FROM studio.project_revisions WHERE revision_id=$1", created.RevisionID).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	worker := owner
	worker.SubjectID = newID()
	replacement := owner
	replacement.SubjectID = newID()
	collector := owner
	collector.SubjectID = newID()
	for _, p := range []Principal{worker, replacement, collector} {
		if _, err = svc.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: projectID, SubjectID: p.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	m, _, err := revision(ctx, db, owner.OrganizationID, projectID, created.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	file := CrewFile{FileID: m.Files[0].ID, VersionID: m.Files[0].Content.VersionID, Purpose: "baseline"}
	token := strings.Repeat("1", 64)
	nextToken := strings.Repeat("2", 64)
	assignment := CrewAssignment{LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Worker: worker.SubjectID, Collector: collector.SubjectID, Revision: created.RevisionID, Kind: "crew", Brief: "Keep character identity", Inputs: []CrewFile{file}, Human: true, Budget: 60}
	base := CrewRequest{ProjectID: projectID, TaskID: newID()}
	req := func(action string) CrewRequest { r := base; r.Action = action; r.Event = newID(); return r }
	call := func(p Principal, r CrewRequest, want error) crewReceipt {
		t.Helper()
		if r.Action == "claim" || r.Action == "submit" || r.Action == "pause" {
			if p.SubjectID == worker.SubjectID {
				r.LeaseToken = token
			} else {
				r.LeaseToken = nextToken
			}
		}
		res, e := svc.CrewTask(ctx, p, r)
		if !errors.Is(e, want) {
			t.Fatalf("%s got %v want %v", r.Action, e, want)
		}
		if want != nil {
			return crewReceipt{}
		}
		return res.(crewReceipt)
	}
	r := req("dispatch")
	r.Assignment = &assignment
	first := call(owner, r, nil)
	base.Generation = first.Generation
	plain, err := svc.CrewTaskList(ctx, owner, CrewTaskListRequest{ProjectID: projectID})
	if err != nil {
		t.Fatal(err)
	}
	legacy := plain.(map[string]any)
	if len(legacy["items"].([]CrewTaskSummary)) != 0 || legacy["head_revision_id"] != nil {
		t.Fatal("default task query changed")
	}
	full, err := svc.CrewTaskList(ctx, owner, CrewTaskListRequest{ProjectID: projectID, IncludeProduction: true})
	if err != nil {
		t.Fatal(err)
	}
	result := full.(map[string]any)
	rows := result["items"].([]CrewTaskSummary)
	if result["project_id"] != projectID || result["head_revision_id"] != created.RevisionID || len(rows) != 1 || rows[0].Generation != first.Generation ||
		len(rows[0].InputFiles) != 1 || rows[0].InputFiles[0] != (CrewFile{FileID: file.FileID, VersionID: file.VersionID}) {
		t.Fatal("input binding missing or changed")
	}

	call(worker, req("claim"), nil)
	run := req("submit")
	const nativeRun = "video_task_715c8798634a44b4b95fed500686ae49"
	run.Submission = &CrewSubmission{Kind: "run", Service: "video", Run: nativeRun, Timeout: 60}
	call(worker, run, nil)
	call(worker, run, nil)
	t.Run("external wait and resumed work keep independent clocks", func(t *testing.T) {
		status := func() map[string]any {
			t.Helper()
			v, err := svc.CrewTask(ctx, owner, CrewRequest{Action: "status", ProjectID: projectID, TaskID: base.TaskID})
			if err != nil {
				t.Fatal(err)
			}
			return v.(map[string]any)
		}
		readClock := func(key string) int64 { return status()[key].(int64) }
		progress := req("submit")
		progress.Submission = &CrewSubmission{Kind: "progress", Note: "Independent work while the video renders"}
		call(worker, progress, nil)
		wait := req("submit")
		wait.Submission = &CrewSubmission{Kind: "wait_external", Service: "image", Run: nativeRun}
		call(worker, wait, ErrForbidden)
		wait.Submission.Service = "video"
		first := call(worker, wait, nil)
		if first.Phase != "waiting_external" {
			t.Fatalf("phase %s", first.Phase)
		}
		call(worker, wait, nil)
		paused := status()
		a := paused["active_ms"].(int64)
		w := paused["external_wait_ms"].(int64)
		time.Sleep(300 * time.Millisecond)
		later := status()
		state := later["state"].(CrewState)
		if state.Wait == nil || state.Wait.Run != nativeRun || state.Wait.Service != "video" || later["active_ms"] != a || later["external_wait_ms"].(int64)-w < 250 {
			t.Fatalf("wait clocks or binding inconsistent")
		}
		t.Logf("pure wait: active +%d ms, external wait +%d ms", later["active_ms"].(int64)-a, later["external_wait_ms"].(int64)-w)
		progress.Event = newID()
		call(worker, progress, ErrConflict)
		call(owner, req("resume"), ErrConflict)
		call(worker, req("claim"), nil)
		resumed := status()
		time.Sleep(50 * time.Millisecond)
		if readClock("external_wait_ms") != resumed["external_wait_ms"] || readClock("active_ms") <= a {
			t.Fatal("clocks after resuming work")
		}
		call(worker, progress, nil)
	})
	sameID := req("submit")
	sameID.Submission = &CrewSubmission{Kind: "run", Service: "image", Run: nativeRun, Timeout: 60}
	call(worker, sameID, nil)
	duplicate := req("submit")
	duplicate.Submission = run.Submission
	call(worker, duplicate, ErrConflict)
	takeA, takeB := "first take", "replacement take"
	changes := []FileUpdate{
		{Path: "takes/a.txt", Role: "candidate", MIME: "text/plain", Text: &takeA},
		{Path: "takes/b.txt", Role: "candidate", MIME: "text/plain", Text: &takeB},
	}
	delivered, err := svc.Commit(ctx, owner, CommitRequest{ProjectID: projectID, CommitID: newID(), ExpectedRevisionID: created.RevisionID, Changes: &Changes{UpsertFiles: &changes}})
	if err != nil {
		t.Fatal(err)
	}
	deliveries, _, err := revision(ctx, db, owner.OrganizationID, projectID, delivered.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	takes := map[string]CrewFile{}
	for _, f := range deliveries.Files {
		takes[f.Path] = CrewFile{FileID: f.ID, VersionID: f.Content.VersionID}
	}
	originalTake, replacementTake := takes["takes/a.txt"], takes["takes/b.txt"]
	if !ValidID(originalTake.VersionID) || !ValidID(replacementTake.VersionID) || originalTake.VersionID == replacementTake.VersionID {
		t.Fatal("two distinct project file versions required")
	}
	var staleSelection CrewRequest
	t.Run("select older take and replace it", func(t *testing.T) {
		staleSelection = testCrewChoices(t, svc, owner, worker, collector, projectID, delivered.RevisionID, originalTake, replacementTake, file)
	})
	assignment.Revision = delivered.RevisionID
	assignment.Worker = replacement.SubjectID
	assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(nextToken)))
	r = req("reassign")
	r.Assignment = &assignment
	next := call(owner, r, nil)
	stale := req("submit")
	stale.Submission = &CrewSubmission{Kind: "progress", Note: "old run done"}
	call(worker, stale, ErrForbidden)
	late := req("recover")
	late.Submission = &CrewSubmission{Kind: "result", Service: "audio", Run: nativeRun, File: &originalTake}
	call(collector, late, ErrForbidden)
	late.Submission.Service = "video"
	call(worker, late, ErrForbidden)
	base.Generation = next.Generation
	call(worker, req("claim"), ErrForbidden)
	claim := req("claim")
	claim.LeaseToken = nextToken
	concurrent := make(chan error, 2)
	for i := 0; i < 2; i++ {
		competing := claim
		competing.Event = newID()
		go func() { _, e := svc.CrewTask(ctx, replacement, competing); concurrent <- e }()
	}
	accepted, conflicted := 0, 0
	for i := 0; i < 2; i++ {
		e := <-concurrent
		if e == nil {
			accepted++
		} else if errors.Is(e, ErrConflict) {
			conflicted++
		} else {
			t.Fatal(e)
		}
	}
	if accepted != 1 || conflicted != 1 {
		t.Fatalf("concurrent claims accepted=%d conflicts=%d", accepted, conflicted)
	}
	wrongLease := req("status")
	wrongLease.LeaseToken = token
	if _, e := svc.CrewTask(ctx, replacement, wrongLease); !errors.Is(e, ErrForbidden) {
		t.Fatal("previous lease accepted under current subject", e)
	}

	call(replacement, req("pause"), nil)
	call(owner, req("resume"), nil)
	candidate := req("submit")
	candidate.Submission = &CrewSubmission{Kind: "candidate", File: &replacementTake, Inputs: assignment.Inputs}
	fastRun := req("submit")
	fastRun.Submission = &CrewSubmission{Kind: "run", Run: newID(), Timeout: 1}
	call(replacement, fastRun, nil)
	call(replacement, candidate, ErrInvalid)
	time.Sleep(1100 * time.Millisecond)
	candidate.Submission.Run = fastRun.Submission.Run
	call(replacement, candidate, ErrConflict)
	timedOut := req("recover")
	timedOut.Submission = &CrewSubmission{Kind: "result", Run: fastRun.Submission.Run, File: &file}
	call(collector, timedOut, nil)
	newRun := req("submit")
	newRun.Submission = &CrewSubmission{Kind: "run", Service: "video", Run: nativeRun, Timeout: 60}
	call(replacement, newRun, nil)
	candidate.Submission.Run = newRun.Submission.Run
	candidate.Submission.Service = "image"
	call(replacement, candidate, ErrForbidden)
	candidate.Submission.Service = "video"
	if receipt := call(replacement, candidate, nil); receipt.OutputRevision != delivered.RevisionID {
		t.Fatal("candidate receipt lost the delivery revision", receipt)
	}
	selectReq := req("select")
	selectReq.Submission = &CrewSubmission{Kind: "selection", Candidate: candidate.Event}
	call(owner, selectReq, ErrConflict)
	qc := req("submit")
	qc.Submission = &CrewSubmission{Kind: "qc", Candidate: candidate.Event, Verdict: "pass", Note: "same identity observed"}
	call(replacement, qc, nil)
	call(owner, selectReq, ErrForbidden)
	owner.ReviewOrigin = "human_interactive"
	call(owner, selectReq, nil)

	t.Run("late callback after selection preserves replacement take", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			receipt := call(collector, late, nil)
			if receipt.Generation != first.Generation || receipt.Event != late.Event || receipt.OutputRevision != delivered.RevisionID {
				t.Fatal("late receipt changed", receipt)
			}
		}
		replayed := late
		replayed.Event = newID()
		call(collector, replayed, ErrConflict)
		result, err := svc.CrewTask(ctx, owner, req("status"))
		if err != nil {
			t.Fatal(err)
		}
		status := result.(map[string]any)
		state := status["state"].(CrewState)
		if state.Generation != next.Generation || state.Selected != candidate.Event || state.QC != qc.Event || state.Phase != "selected" {
			t.Fatal("selected replacement lost", state)
		}
		oldResults, chosen := 0, 0
		for _, raw := range status["events"].([]json.RawMessage) {
			var event struct {
				ID         string         `json:"event_id"`
				Generation string         `json:"generation"`
				Submission CrewSubmission `json:"submission"`
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				t.Fatal(err)
			}
			if event.ID == state.Selected {
				chosen++
				if event.Generation != next.Generation || event.Submission.File == nil || *event.Submission.File != replacementTake {
					t.Fatal("selected event points to wrong take", event)
				}
			}
			if event.Generation == first.Generation && event.Submission.Kind == "result" {
				oldResults++
				if event.ID != late.Event || event.Submission.File == nil || *event.Submission.File != originalTake {
					t.Fatal("old attachment mismatch", event)
				}
			}
		}
		if oldResults != 1 || chosen != 1 {
			t.Fatalf("old attachments %d, selected results %d", oldResults, chosen)
		}
	})
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM studio.project_crew_events WHERE task_id=$1 AND action='recover'", base.TaskID).Scan(&count); err != nil || count != 2 {
		t.Fatal("callback count", count, err)
	}
	t.Run("distinct fixed delivery from the same late run", func(t *testing.T) {
		second := late
		second.Event = newID()
		payload := *late.Submission
		payload.File = &replacementTake
		second.Submission = &payload
		call(collector, second, nil)
		call(collector, second, nil)
		second.Event = newID()
		call(collector, second, ErrConflict)
	})

	t.Run("expiry and reassignment preserve waiting time", func(t *testing.T) {
		base = CrewRequest{ProjectID: projectID, TaskID: newID()}
		assignment.Worker = worker.SubjectID
		assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
		dispatch := req("dispatch")
		dispatch.Assignment = &assignment
		base.Generation = call(owner, dispatch, nil).Generation
		call(worker, req("claim"), nil)
		r := req("submit")
		r.Submission = &CrewSubmission{Kind: "run", Run: newID(), Timeout: 1}
		call(worker, r, nil)
		wait := req("submit")
		wait.Submission = &CrewSubmission{Kind: "wait_external", Run: r.Submission.Run}
		call(worker, wait, nil)
		time.Sleep(1100 * time.Millisecond)
		late := req("recover")
		late.Submission = &CrewSubmission{Kind: "result", Run: r.Submission.Run, File: &originalTake}
		call(collector, late, nil)
		reopened, err := svc.CrewTask(ctx, worker, CrewRequest{Action: "status", ProjectID: projectID, TaskID: base.TaskID, LeaseToken: token})
		if err != nil {
			t.Fatal(err)
		}
		view := reopened.(map[string]any)
		external := view["external_wait_ms"].(int64)
		active := view["active_ms"].(int64)
		if external < 1000 || view["state"].(CrewState).Wait.Run != r.Submission.Run {
			t.Fatal("waiting run missing on reopen")
		}
		oldGeneration := base.Generation
		assignment.Worker = replacement.SubjectID
		assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(nextToken)))
		r = req("reassign")
		r.Assignment = &assignment
		base.Generation = call(owner, r, nil).Generation
		stale := req("claim")
		stale.Generation = oldGeneration
		call(worker, stale, ErrForbidden)
		result, err := svc.CrewTask(ctx, owner, req("status"))
		if err != nil {
			t.Fatal(err)
		}
		assigned := result.(map[string]any)
		if assigned["active_ms"] != active || assigned["external_wait_ms"].(int64) < external || assigned["state"].(CrewState).Wait != nil {
			t.Fatal("reassignment lost accrued clock")
		}
		call(replacement, req("claim"), nil)
		r = req("submit")
		r.Submission = &CrewSubmission{Kind: "run", Run: newID(), Timeout: 60}
		call(replacement, r, nil)
		wait = req("submit")
		wait.Submission = &CrewSubmission{Kind: "wait_external", Run: r.Submission.Run}
		call(replacement, wait, nil)
		call(owner, req("cancel"), nil)
		a, err := svc.CrewTask(ctx, owner, req("status"))
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
		b, err := svc.CrewTask(ctx, owner, req("status"))
		if err != nil {
			t.Fatal(err)
		}
		end := b.(map[string]any)
		if end["state"].(CrewState).Wait != nil || end["external_wait_ms"] != a.(map[string]any)["external_wait_ms"] || end["state"].(CrewState).Phase != "cancelled" {
			t.Fatal("cancel failed to stop waiting clock")
		}
	})
	t.Run("same task budget survives shrinking, extending and cancellation", func(t *testing.T) {
		base = CrewRequest{ProjectID: projectID, TaskID: newID()}
		status := func() map[string]any {
			r := base
			r.Action = "status"
			result, err := svc.CrewTask(ctx, owner, r)
			if err != nil {
				t.Fatal(err)
			}
			return result.(map[string]any)
		}
		setBudget := func(action string, total int64, lease string) {
			assignment.Budget = total
			assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(lease)))
			r := req(action)
			r.Assignment = &assignment
			base.Generation = call(owner, r, nil).Generation
		}
		setBudget("dispatch", 10, nextToken)
		call(replacement, req("claim"), nil)
		time.Sleep(1100 * time.Millisecond)
		call(replacement, req("pause"), nil)
		used := status()["active_ms"].(int64)
		if used < 1000 || used >= 10000 {
			t.Fatalf("paused clock counted %d ms", used)
		}

		nextToken = strings.Repeat("3", 64)
		setBudget("reassign", 1, nextToken)
		limited := status()
		if limited["remaining_ms"] != int64(0) || limited["active_ms"] != used || limited["timed_out"] != true {
			t.Fatalf("shrinking lost work or granted time: %v ms used, %v ms left", limited["active_ms"], limited["remaining_ms"])
		}
		call(replacement, req("claim"), ErrConflict)

		nextToken = strings.Repeat("4", 64)
		setBudget("reassign", 10, nextToken)
		if got := status()["remaining_ms"]; got != 10000-used {
			t.Fatalf("extended balance %v, already used %d", got, used)
		}
		call(replacement, req("claim"), nil)
		time.Sleep(20 * time.Millisecond)
		base.Generation = call(owner, req("cancel"), nil).Generation
		cancelled := status()
		var budgets []int64
		for _, raw := range cancelled["events"].([]json.RawMessage) {
			var event struct {
				Action string
				Budget *int64 `json:"execution_seconds"`
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				t.Fatal(err)
			}
			if event.Action == "dispatch" || event.Action == "reassign" {
				if event.Budget == nil {
					t.Fatalf("%s event missing its execution budget", event.Action)
				}
				budgets = append(budgets, *event.Budget)
			} else if event.Budget != nil {
				t.Fatalf("unexpected execution budget on %s", event.Action)
			}
		}
		if !slices.Equal(budgets, []int64{10, 1, 10}) {
			t.Fatalf("execution budgets after cancellation: %v", budgets)
		}
		total := cancelled["active_ms"].(int64)
		if total <= used || cancelled["remaining_ms"] != 10000-total {
			t.Fatalf("last working interval missing at cancellation: %d -> %d", used, total)
		}
		if got := status()["active_ms"]; got != total {
			t.Fatalf("cancelled clock kept running: %v", got)
		}

		// Exercise an old cancelled state: prior intervals exist only in the
		// event table. Its discarded pre-cancellation balance is untrustworthy.
		if _, err := db.Exec(ctx, "UPDATE studio.project_crew_tasks SET state=state-'active_ms_at_checkpoint' WHERE task_id=$1", base.TaskID); err != nil {
			t.Fatal(err)
		}
		recovered := status()["active_ms"].(int64)
		if recovered < 1000 || recovered >= 10000 {
			t.Fatalf("legacy history recovered %d ms", recovered)
		}
		nextToken = strings.Repeat("5", 64)
		setBudget("reassign", 12, nextToken)
		if status()["remaining_ms"] != 12000-recovered {
			t.Fatal("legacy time disappeared after reassignment")
		}

		// A legacy worker started with this whole generation's fresh budget.
		// Reading its old record repeatedly must always derive the same deadline.
		nextToken = strings.Repeat("6", 64)
		budget := recovered/1000 + 1
		setBudget("reassign", budget, nextToken)
		call(replacement, req("claim"), nil)
		if _, err := db.Exec(ctx, `UPDATE studio.project_crew_tasks
			SET state=jsonb_set(state-'active_ms_at_checkpoint','{remaining_ms}',to_jsonb($2::bigint))
			WHERE task_id=$1`, base.TaskID, budget*1000); err != nil {
			t.Fatal(err)
		}
		legacyBalance := status()["remaining_ms"].(int64)
		time.Sleep(time.Duration(legacyBalance+30) * time.Millisecond)
		firstExpired := status()
		svc, err = NewService(ctx, db, svc.content, svc.assets, svc.coord)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
		reopened := status()
		if firstExpired["active_ms"] != budget*1000 || reopened["active_ms"] != firstExpired["active_ms"] || reopened["remaining_ms"] != int64(0) {
			t.Fatalf("legacy expired clock changed on reload: first=%v reopened=%v", firstExpired["active_ms"], reopened["active_ms"])
		}
		nextToken = strings.Repeat("7", 64)
		setBudget("reassign", budget+2, nextToken)
		if got := status()["remaining_ms"]; got != int64(2000) {
			t.Fatalf("legacy overtime charged on extension: %v ms left", got)
		}

	})
	t.Run("pause for human review after an input is superseded", func(t *testing.T) {
		base = CrewRequest{ProjectID: projectID, TaskID: newID()}
		nextToken = strings.Repeat("7", 64)
		assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(nextToken)))
		assignment.Budget = 60
		order := req("dispatch")
		order.Assignment = &assignment
		base.Generation = call(owner, order, nil).Generation
		call(replacement, req("claim"), nil)

		brief := "# Revised by director"
		updates := []FileUpdate{{ID: file.FileID, Path: "brief.md", Role: m.Files[0].Role, MIME: "text/markdown", Text: &brief}}
		revised, err := svc.Commit(ctx, owner, CommitRequest{ProjectID: projectID, ExpectedRevisionID: delivered.RevisionID, CommitID: newID(), Changes: &Changes{UpsertFiles: &updates}})
		if err != nil {
			t.Fatal(err)
		}
		if staleSelection.Event != "" {
			// The older candidate passed QC, but this commit replaced its exact file version.
			call(owner, staleSelection, ErrConflict)
		}
		call(replacement, req("pause"), nil)
		status := func() map[string]any {
			query := base
			query.Action = "status"
			status, err := svc.CrewTask(ctx, owner, query)
			if err != nil {
				t.Fatal(err)
			}
			return status.(map[string]any)
		}
		paused := status()
		call(owner, req("resume"), ErrConflict)
		newRun := req("submit")
		newRun.Submission = &CrewSubmission{Kind: "run", Run: newID(), Timeout: 5}
		call(replacement, newRun, ErrConflict)
		time.Sleep(60 * time.Millisecond)
		still := status()
		if still["state"].(CrewState).Phase != "waiting_human" || still["active_ms"] != paused["active_ms"] || still["remaining_ms"] != paused["remaining_ms"] {
			t.Fatal("stale input kept consuming active time")
		}
		for _, updated := range revised.Manifest.Files {
			if updated.ID == file.FileID {
				assignment.Inputs = []CrewFile{{FileID: updated.ID, VersionID: updated.Content.VersionID, Purpose: file.Purpose}}
			}
		}
		if assignment.Inputs[0].VersionID == file.VersionID {
			t.Fatal("input version did not change")
		}
		assignment.Revision = revised.RevisionID
		nextToken = strings.Repeat("8", 64)
		assignment.LeaseSHA = fmt.Sprintf("%x", sha256.Sum256([]byte(nextToken)))
		rebind := req("reassign")
		rebind.Assignment = &assignment
		base.Generation = call(owner, rebind, nil).Generation
		call(replacement, req("claim"), nil)
		current := status()
		found := make(map[string]CrewFile)
		for _, raw := range current["events"].([]json.RawMessage) {
			var event struct {
				Action     string
				Generation string
				Revision   string `json:"input_revision_id"`
				Inputs     []CrewFile
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				t.Fatal(err)
			}
			if event.Action != "dispatch" && event.Action != "reassign" {
				continue
			}
			wantRevision, wantInput := delivered.RevisionID, file
			if event.Action == "reassign" {
				wantRevision, wantInput = revised.RevisionID, assignment.Inputs[0]
			}
			if event.Revision != wantRevision || len(event.Inputs) != 1 || event.Inputs[0] != wantInput {
				t.Fatalf("%s history lost assigned revision or fixed input", event.Action)
			}
			found[event.Generation] = event.Inputs[0]
		}
		if len(found) != 2 || found[base.Generation] != assignment.Inputs[0] {
			t.Fatal("could not distinguish old and active assignment inputs")
		}
		readerQuery := CrewRequest{Action: "status", ProjectID: projectID, TaskID: base.TaskID,
			Generation: base.Generation, LeaseToken: nextToken}
		readerStatus, err := svc.CrewTask(ctx, replacement, readerQuery)
		if err != nil {
			t.Fatal(err)
		}
		for _, raw := range readerStatus.(map[string]any)["events"].([]json.RawMessage) {
			var event struct {
				Generation string
				Inputs     []CrewFile
				Revision   string `json:"input_revision_id"`
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				t.Fatal(err)
			}
			if event.Generation != base.Generation || event.Inputs != nil || event.Revision != "" {
				t.Fatal("unexpected director history in worker event")
			}
		}
		newRun.Generation = base.Generation
		call(replacement, newRun, nil)
		t.Logf("frozen active_ms=%v remaining_ms=%v; new attempt accepted after rebinding", still["active_ms"], still["remaining_ms"])
	})
}
