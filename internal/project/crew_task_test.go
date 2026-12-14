package project

import (
	"testing"
	"time"
)

func TestCrewExternalWaitProjection(t *testing.T) {
	deadline := time.Unix(1800000000, 0)
	st := CrewState{Phase: "waiting_external", Wait: &crewExternalWait{Deadline: deadline}, RemainingMS: 1500}
	if st.waitOverdue(deadline.Add(-time.Second)) || !st.waitOverdue(deadline) || st.remaining(deadline.Add(time.Hour)) != 1500 {
		t.Fatal("external deadline changed the active budget")
	}
	st.Phase = "working"
	if st.waitOverdue(deadline) {
		t.Fatal("old wait still visible")
	}
	head := id(1)
	a := CrewAssignment{Revision: head, Kind: "crew", TargetKind: "shot", TargetKey: "s"}
	run := RunRef{ServiceID: "video", RunID: "sample"}
	registered := map[RunRef]int{run: 1}
	check := func(ref RunRef, expected bool) {
		t.Helper()
		item := CrewTaskSummary{Phase: "waiting_external", Generation: id(2)}
		item.bindWaitingRun(ref, registered, head, a, crewVersions{id(5): id(6)})
		if (item.WaitingRun != nil) != expected || expected && *item.WaitingRun != run {
			t.Fatal("wrong task projection")
		}
	}
	check(run, true)
	check(RunRef{ServiceID: "image", RunID: "sample"}, false)
	registered[run] = 2
	check(run, false)
	registered[run] = 1
	a.Revision = id(3)
	check(run, false)
	a.EpisodeKey, a.SceneKey = "ep", "scene"
	a.Inputs = []CrewFile{{FileID: id(5), VersionID: id(6)}}
	check(run, true)
	a.Inputs[0].VersionID = id(7)
	check(run, false)
}

func TestCrewClockPausesAndExhausts(t *testing.T) {
	start := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	st := CrewState{Phase: "working", Started: start, RemainingMS: 4500}
	if st.remaining(start.Add(time.Second)) != 3500 || st.remaining(start.Add(time.Minute)) != 0 {
		t.Fatal("execution clock")
	}
	st.RemainingMS = st.remaining(start.Add(time.Second))
	st.Phase = "waiting_human"
	if st.remaining(start.Add(24*time.Hour)) != 3500 {
		t.Fatal("human wait consumed execution time")
	}
	st.Phase = "working"
	st.Started = start.Add(24 * time.Hour)
	if st.remaining(st.Started.Add(2*time.Second)) != 1500 {
		t.Fatal("restart reset budget")
	}
}
func TestCrewSubmissionAndVersionLimits(t *testing.T) {
	file := CrewFile{FileID: id(2), VersionID: id(3)}
	if (CrewSubmission{Kind: "opinion", File: &file}).valid("submit") {
		t.Fatal("opinion carried candidate file")
	}
	if !(CrewSubmission{Kind: "result", Run: id(4), File: &file}).valid("recover") {
		t.Fatal("late callback fields rejected")
	}
	m := Manifest{Files: []File{{ID: file.FileID, Content: ContentRef{VersionID: id(4)}}}}
	if crewRefs([]CrewFile{file}, m) {
		t.Fatal("replaced input matched")
	}
	m.Files[0].Content.VersionID = file.VersionID
	if !crewRefs([]CrewFile{file}, m) {
		t.Fatal("pinned input missing")
	}
}

func TestDashboardDecisionScope(t *testing.T) {
	id := "01900000-0000-7000-8000-000000000001"
	actor := Principal{ReviewOrigin: "human_interactive"}
	r := CrewRequest{Action: "revise", ExpectedRevision: id, Submission: &CrewSubmission{Kind: "revision", Candidate: id, Note: "对白稍慢"}}
	if !r.dashboardDecision(actor) || r.dashboardDecision(Principal{ReviewOrigin: "agent"}) {
		t.Fatal("interactive decision scope")
	}
	r.Submission.Note = " "
	if r.dashboardDecision(actor) {
		t.Fatal("empty feedback")
	}
	r.Action = "select"
	r.Submission = &CrewSubmission{Kind: "selection", Candidate: id}
	if !r.dashboardDecision(actor) {
		t.Fatal("approve")
	}
	for _, action := range []string{"claim", "cancel", "status", "dispatch", "resume", "recover", "submit"} {
		r.Action = action
		if r.dashboardDecision(actor) {
			t.Fatal(action)
		}
	}
}

func TestProductionAssignmentScope(t *testing.T) {
	if !(CrewAssignment{}).validProductionScope() {
		t.Fatal("legacy dispatch")
	}
	valid := CrewAssignment{Stage: "shooting", Specialists: []string{"camera", "lighting"}, TargetKind: "shot", EpisodeKey: "ep", SceneKey: "sc"}
	if !valid.validProductionScope() {
		t.Fatal("parallel work")
	}
	for _, invalid := range []CrewAssignment{{Stage: "unknown"}, {Specialists: []string{"private-name"}}, {Specialists: []string{"set", "set"}}, {SceneKey: "scene", TargetKind: "shot"}, {EpisodeKey: "episode", TargetKind: "edit"}} {
		if invalid.validProductionScope() {
			t.Fatal("invalid public scope")
		}
	}
}
