//go:build integration

package project

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// Exercise the JSON-RPC handlers on loopback with the isolated crew fixture.
// No Studio credentials, external executors or model services are involved.
func TestCrewOpinionReassignmentMCP(t *testing.T) {
	ctx := t.Context()
	svc := newCrewTestService(t)
	wire := newEntryWire(t, svc)
	owner := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	project, err := svc.Create(ctx, owner, CreateRequest{CommitID: newID(), Name: "Craft assignment", Category: "creative_video", EntryPath: "brief.md", EntryText: "# Brief"})
	if err != nil {
		t.Fatal(err)
	}
	worker, collector := owner, owner
	worker.SubjectID, collector.SubjectID = newID(), newID()
	for _, member := range []Principal{worker, collector} {
		if _, err = svc.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: project.ProjectID, SubjectID: member.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	task := newID()
	call := func(p Principal, tool string, args any, mcp bool, want int, dst any) {
		t.Helper()
		p.RequestID = newID()
		code, e := wire.call(p, "project."+tool, args, mcp, dst)
		if code != want || e != nil {
			t.Fatalf("%s mcp=%t status=%d want=%d err=%v", tool, mcp, code, want, e)
		}
	}
	generation := ""
	command := func(action string) CrewRequest {
		return CrewRequest{ProjectID: project.ProjectID, TaskID: task, Action: action, Event: newID(), Generation: generation}
	}
	send := func(p Principal, r CrewRequest) crewReceipt {
		t.Helper()
		var got crewReceipt
		call(p, "crew_task", r, true, 200, &got)
		if got.Event != r.Event || !ValidID(got.Generation) {
			t.Fatal("missing event receipt")
		}
		return got
	}
	assign := func(episode, scene, shot, token string) {
		t.Helper()
		action := "dispatch"
		if generation != "" {
			action = "reassign"
		}
		req := command(action)
		req.Assignment = &CrewAssignment{
			Kind: "craft", Worker: worker.SubjectID, Collector: collector.SubjectID,
			LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))),
			Revision: project.RevisionID, Inputs: []CrewFile{}, Brief: "检查接戏",
			EpisodeKey: episode, SceneKey: scene, TargetKind: "shot", TargetKey: shot, Budget: 60,
		}
		if episode != "" {
			file := project.Manifest.Files[0]
			req.Assignment.Specialists = []string{"continuity"}
			req.Assignment.Inputs = []CrewFile{{FileID: file.ID, VersionID: file.Content.VersionID}}
			call(owner, "crew_task", req, true, 400, nil)
			req.Event = newID()
			req.Assignment.Inputs[0].Purpose = "剧本"
		}
		receipt := send(owner, req)
		if receipt.Phase != "assigned" || generation == receipt.Generation || send(owner, req).Generation != receipt.Generation {
			t.Fatal("unexpected assignment or replay")
		}
		generation = receipt.Generation
	}
	reply := func(note, token string) {
		t.Helper()
		req := command("claim")
		req.LeaseToken = token
		if send(worker, req).Phase != "working" {
			t.Fatal("claim")
		}
		req = command("submit")
		req.LeaseToken = token
		req.Submission = &CrewSubmission{Kind: "opinion", Note: note}
		send(worker, req)
		send(worker, req)
	}
	check := func(shot, note, source string) {
		t.Helper()
		for _, mcp := range []bool{true, false} {
			for _, production := range []bool{false, true} {
				var page struct{ Items []CrewTaskSummary }
				call(owner, "crew_task_list", CrewTaskListRequest{ProjectID: project.ProjectID, IncludeProduction: production}, mcp, 200, &page)
				if len(page.Items) != 1 || page.Items[0].TaskID != task || page.Items[0].TargetKey != shot || page.Items[0].Generation != generation {
					t.Fatal("wrong task or shot")
				}
				row := page.Items[0]
				if production && row.EpisodeKey != "" && (len(row.Specialists) != 1 || row.Specialists[0] != "continuity" ||
					len(row.InputFiles) != 1 || row.InputFiles[0].FileID != project.Manifest.Files[0].ID ||
					row.InputFiles[0].VersionID != project.Manifest.Files[0].Content.VersionID) {
					t.Fatal("missing continuity scope or pinned input")
				}
				op := row.Opinion
				if note == "" || production && source != generation {
					if op != nil {
						t.Errorf("another shot's opinion attached to %s (mcp=%t production=%t)", shot, mcp, production)
					}
				} else if op == nil || op.Note != note || op.Generation != source {
					t.Error("missing opinion or wrong source generation")
				}
			}
		}
	}
	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	assign("", "", "SH003", first)
	g3 := generation
	reply("第三镜保留风灯", first)
	check("SH003", "第三镜保留风灯", g3)
	late := command("submit")
	late.LeaseToken = first
	late.Submission = &CrewSubmission{Kind: "opinion", Note: "迟回"}
	assign("", "", "SH004", second)
	call(worker, "crew_task", late, true, 403, nil)
	check("SH004", "", "")
	reply("第四镜接绳", second)
	check("SH004", "第四镜接绳", generation)
	req := CrewTaskOpinionsRequest{ProjectID: project.ProjectID, TaskID: task, Limit: 1}
	call(collector, "crew_task_opinions", req, true, 403, nil)
	for _, mcp := range []bool{true, false} {
		req.Cursor = ""
		expected := map[string]string{g3: "第三镜保留风灯", generation: "第四镜接绳"}
		for i := 0; i < 2; i++ {
			var page struct {
				Items []CrewOpinionEvent
				Next  string `json:"next_cursor"`
			}
			call(owner, "crew_task_opinions", req, mcp, 200, &page)
			if len(page.Items) != 1 || page.Items[0].Note == "" || page.Items[0].Note != expected[page.Items[0].Generation] || (i == 0) != (page.Next != "") {
				t.Fatal("lost, duplicated or misbound historical opinion")
			}
			delete(expected, page.Items[0].Generation)
			req.Cursor = page.Next
		}
	}

	// Moving back only restores advice for the original shot, and never
	// treats that historical opinion as a new production result.
	assign("", "", "SH003", strings.Repeat("c", 64))
	check("SH003", "第三镜保留风灯", g3)
	scoped := strings.Repeat("d", 64)
	assign("E1", "S1", "SH003", scoped)
	check("SH003", "", "")
	reply("第一集第一场", scoped)
	check("SH003", "第一集第一场", generation)
	assign("E2", "S1", "SH003", strings.Repeat("e", 64))
	check("SH003", "", "")
	assign("E1", "S2", "SH003", strings.Repeat("f", 64))
	check("SH003", "", "")
}
