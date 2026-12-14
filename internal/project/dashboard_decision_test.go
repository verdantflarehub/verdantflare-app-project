package project

import (
	"fmt"
	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
	"strings"
	"testing"
)

func TestDashboardDecisionWire(t *testing.T) {
	for _, c := range []struct {
		action, kind, note string
		ok                 bool
	}{
		{"select", "selection", "", true}, {"select", "selection", `,"note":""`, false},
		{"revise", "revision", "", false}, {"revise", "revision", `,"note":"  "`, false}, {"revise", "revision", `,"note":"收短片尾"`, true},
	} {
		body := fmt.Sprintf(`{"project_id":"%s","expected_revision_id":"%s","task_id":"%s","generation":"%s","action":"%s","event_id":"%s","submission":{"kind":"%s","candidate_event_id":"%s"%s}}`, id(1), id(2), id(3), id(4), c.action, id(5), c.kind, id(6), c.note)
		var r CrewRequest
		ok := strictjson.Decode(strings.NewReader(body), 8192, &r) == nil && r.dashboardDecision(Principal{ReviewOrigin: "human_interactive"})
		if ok != c.ok {
			t.Errorf("decision %s %q: %v", c.action, c.note, ok)
		}
	}
}
func TestProductionRevisionBinding(t *testing.T) {
	a := CrewAssignment{Revision: id(1), Kind: "crew", TargetKind: "shot", TargetKey: "s"}
	v := crewVersions{id(3): id(4)}
	if !a.matchesProductionHead(id(1), v) || a.matchesProductionHead(id(2), v) {
		t.Fatal("unscoped revision")
	}
	a.EpisodeKey, a.SceneKey = "e", "c"
	if a.matchesProductionHead(id(2), v) {
		t.Fatal("no pinned inputs")
	}
	a.Inputs = []CrewFile{{FileID: id(3), VersionID: id(4)}}
	if !a.matchesProductionHead(id(2), v) {
		t.Fatal("unchanged inputs")
	}
	a.SceneKey = ""
	if a.matchesProductionHead(id(2), v) {
		t.Fatal("missing scene")
	}
	a.SceneKey = "c"
	v[id(3)] = id(5)
	if a.matchesProductionHead(id(2), v) {
		t.Fatal("replacement input")
	}
}

func TestWorkFileOnlyExposesCurrentApprovedBinding(t *testing.T) {
	file := &CrewFile{FileID: id(1), VersionID: id(2), Purpose: "internal"}
	st := CrewState{Assignment: CrewAssignment{Kind: "crew", TargetKind: "shot"}, Phase: "selected", QC: id(3), Selected: id(4), Candidate: id(4)}
	var out CrewTaskSummary
	out.bindWorkFile(st, file)
	if out.SelectedFile == nil || out.SelectedID != id(4) || out.SelectedFile.Purpose != "" || out.CandidateID != "" {
		t.Fatal("selected asset binding")
	}
	for _, mutate := range []func(*CrewState){func(s *CrewState) { s.QC = "" }, func(s *CrewState) { s.Selected = id(5) }, func(s *CrewState) { s.Assignment.Kind = "craft" }, func(s *CrewState) { s.Phase = "cancelled" }} {
		state := st
		mutate(&state)
		var summary CrewTaskSummary
		summary.bindWorkFile(state, file)
		if summary.SelectedFile != nil || summary.CandidateFile != nil {
			t.Fatal("mismatched work file exposed")
		}
	}
}

func TestTaskListInputBindingAndPageBudget(t *testing.T) {
	a := CrewAssignment{Revision: id(1), Kind: "crew", TargetKind: "shot", TargetKey: "s", Inputs: []CrewFile{
		{FileID: id(3), VersionID: id(4), Purpose: "private"}, {FileID: id(5), VersionID: id(6)},
	}}
	versions := crewVersions{id(3): id(4), id(5): id(6)}
	var item CrewTaskSummary
	item.bindInputs(a, id(1), versions)
	if len(item.InputFiles) != 2 || item.InputFiles[0].Purpose != "" || item.InputFiles[1].FileID != id(5) {
		t.Fatal("input metadata")
	}
	item.bindInputs(a, id(2), versions)
	if len(item.InputFiles) != 0 {
		t.Fatal("unscoped input")
	}
	a.EpisodeKey, a.SceneKey = "e", "c"
	item.bindInputs(a, id(2), versions)
	if len(item.InputFiles) != 2 {
		t.Fatal("pinned inputs missing")
	}
	versions[id(5)] = id(8)
	item.bindInputs(a, id(1), versions)
	if len(item.InputFiles) != 0 {
		t.Fatal("mixed versions")
	}
	count := 128
	tasks := make([]CrewTaskSummary, 9)
	for i := range tasks {
		tasks[i].InputCount = &count
	}
	if productionLimit(tasks, 100) != 4 || productionLimit(tasks, 2) != 2 || productionLimit(tasks[4:], 100) != 4 {
		t.Fatal("partial task or cursor")
	}
}
