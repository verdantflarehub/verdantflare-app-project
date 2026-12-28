//go:build integration

package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Exercise MCP and the dashboard service against PostgreSQL. Media and project
// members are fixtures; this does not dispatch a model or use real accounts.
func TestCrewRangeMCP(t *testing.T) {
	ctx := t.Context()
	fixture := newPublicationFixture(t)
	var shots []any
	for _, k := range []string{"A", "B", "C"} {
		shots = append(shots, contentObject{"key": k, "title": k, "duration_seconds": 4, "review": contentObject{"state": "unreviewed"}})
	}
	objectOf(fixture.root["ai_short_drama"])["episodes"] = []any{contentObject{"key": "E1", "title": "第一集", "scenes": []any{contentObject{"key": "S1", "title": "码头", "shots": shots}}}}
	f, mem, _, start := setupPublicationSource(t, fixture)
	s := start()
	media := &cutArtifacts{integrationArtifact: mem}
	s.content = media
	_, noFFmpeg := exec.LookPath("ffmpeg")
	_, noProbe := exec.LookPath("ffprobe")
	synthetic := func(color string) []byte {
		t.Helper()
		if noFFmpeg != nil || noProbe != nil {
			return []byte("fixture " + color)
		}
		path := filepath.Join(t.TempDir(), "take.mp4")
		cmd := exec.Command("ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c="+color+":s=80x48:r=24:d=10", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo:d=10", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", path)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
		data, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	wire := newEntryWire(t, s)
	p := f.principal
	pid, head := f.source.ProjectID, f.source.RevisionID
	human := p
	human.ReviewOrigin = "human_interactive"
	worker, collector := p, p
	worker.SubjectID, collector.SubjectID = newID(), newID()
	for _, member := range []Principal{worker, collector} {
		if _, err := s.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: pid, SubjectID: member.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(ops ...WorkbenchChange) {
		t.Helper()
		result, err := s.DashboardEdit(ctx, human, CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if err != nil {
			t.Fatal("edit", err)
		}
		head = result.RevisionID
	}
	field := func(object, name, value string) WorkbenchChange {
		return WorkbenchChange{Object: object, Field: name, Action: "edit", Value: &value}
	}
	edit(field("range/E1/S1/A/B", "order", `["A","B"]`), field("range/E1/S1/A/B", "requirement", "向右"), field("range/E1/S1/B/C", "order", `["B","C"]`), field("range/E1/S1/B/C", "requirement", "转身"))
	send := func(actor Principal, r CrewRequest) crewReceipt {
		t.Helper()
		var receipt crewReceipt
		actor.RequestID = newID()
		status, err := wire.call(actor, "project.crew_task", r, true, &receipt)
		if err != nil || status != 200 || receipt.Event != r.Event {
			t.Fatalf("%s %#v status=%d err=%v", r.Action, r.Submission, status, err)
		}
		return receipt
	}
	list := func(task string) CrewTaskSummary {
		t.Helper()
		var page struct {
			Items []CrewTaskSummary `json:"items"`
		}
		p.RequestID = newID()
		status, err := wire.call(p, "project.crew_task_list", CrewTaskListRequest{ProjectID: pid, IncludeProduction: true}, true, &page)
		if status != 200 || err != nil {
			t.Fatal(status, err)
		}
		for _, row := range page.Items {
			if row.TaskID == task {
				return row
			}
		}
		t.Fatal("missing task")
		return CrewTaskSummary{}
	}
	expect := func(actor Principal, r CrewRequest, want error) {
		t.Helper()
		if _, err := s.CrewTask(ctx, actor, r); !errors.Is(err, want) {
			t.Fatalf("%s got %v want %v", r.Action, err, want)
		}
	}
	input := f.source.Manifest.Files[1]
	inputs := []CrewFile{{FileID: input.ID, VersionID: input.Content.VersionID, Purpose: "布光"}}
	token := strings.Repeat("b", 64)
	dispatch := func(first, last string) CrewRequest {
		t.Helper()
		r := CrewRequest{ProjectID: pid, TaskID: newID(), Action: "dispatch", Event: newID(), Assignment: &CrewAssignment{
			Stage: "shooting", EpisodeKey: "E1", SceneKey: "S1", TargetKind: "shot_range", TargetKey: first, ShotKeys: []string{first, last},
			Worker: worker.SubjectID, Collector: collector.SubjectID, LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Revision: head, Kind: "crew", Brief: "合拍", Inputs: inputs, Human: true, Budget: 600}}
		if last == "" {
			r.Assignment.TargetKind = "shot"
			r.Assignment.ShotKeys = nil
			r.Assignment.Brief = "补拍"
		}
		if first == "A" && last == "C" {
			expect(p, r, ErrConflict)
			return r
		}
		return CrewRequest{ProjectID: pid, TaskID: r.TaskID, Action: "claim", Event: newID(), Generation: send(p, r).Generation, LeaseToken: token}
	}
	dispatch("A", "C")
	archive := func(run, color string, single bool) (CrewFile, ContentRef) {
		t.Helper()
		ref := ContentRef{newID(), newID(), newID()}
		data := synthetic(color)
		mem.bytes[ref] = data
		mem.versions[ref] = ContentVersion{SchemaVersion: 2, ContentRef: ref, CreatedAt: time.Now().UTC(), MIME: "video/mp4", Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, Source: Source{Kind: "task_output", ProjectID: pid, ServiceID: "video", RunID: run}}
		up := []FileUpdate{{Path: "takes/" + run + ".mp4", Role: "output", Content: &ref}}
		if single {
			v := mem.versions[ref]
			up[0] = FileUpdate{Path: up[0].Path, Role: "video", MediaID: "vfa1_" + v.VersionID, SHA256: v.SHA256}
		}
		result, err := s.Commit(ctx, p, CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{UpsertFiles: &up}})
		if err != nil {
			t.Fatal("video", err)
		}
		head = result.RevisionID
		file := CrewFile{VersionID: ref.VersionID}
		for _, v := range result.Manifest.Files {
			if v.Content == ref {
				file.FileID = v.ID
			}
		}
		return file, ref
	}
	deliver := func(first, last string) CrewRequest {
		t.Helper()
		r := dispatch(first, last)
		send(worker, r)
		r.Action = "submit"
		sub := func(x CrewSubmission) string {
			t.Helper()
			r.Submission = &x
			r.Event = newID()
			return send(worker, r).Event
		}
		run := newID()
		sub(CrewSubmission{Kind: "run", Service: "video", Run: run, Timeout: 300})
		file, ref := archive(run, map[string]string{"A": "red", "B": "blue", "C": "green"}[first], last == "")
		x := CrewSubmission{Kind: "candidate", File: &file, Inputs: inputs, Service: "video", Run: run}
		r.Submission = &x
		r.Event = newID()
		v := mem.versions[ref]
		v.Source.RunID = newID()
		mem.versions[ref] = v
		expect(worker, r, ErrConflict)
		v.Source.RunID = run
		mem.versions[ref] = v
		candidate := sub(x)
		r.Event = newID()
		expect(worker, r, ErrConflict)
		if list(r.TaskID).CandidateID != "" {
			t.Fatal("candidate before QC")
		}
		sub(CrewSubmission{Kind: "qc", Candidate: candidate, Note: "连续", Verdict: "pass"})
		if item := list(r.TaskID); item.CandidateID != candidate || last != "" && !slices.Equal(item.ShotKeys, []string{first, last}) {
			t.Fatal("missing range")
		}
		return CrewRequest{ProjectID: pid, ExpectedRevision: head, TaskID: r.TaskID, Generation: r.Generation, Action: "select", Event: newID(), Submission: &CrewSubmission{Kind: "selection", Candidate: candidate}}
	}
	t.Run("single_wrong_source", func(t *testing.T) {
		previous := newID()
		existing, _ := archive(previous, "brown", false)
		r := dispatch("C", "")
		send(worker, r)
		r.Action, r.Event = "submit", newID()
		r.Submission = &CrewSubmission{Kind: "run", Service: "video", Run: newID(), Timeout: 300}
		send(worker, r)
		registered := r.Submission.Run
		r.Event, r.Submission = newID(), &CrewSubmission{Kind: "run", Service: "video", Run: previous, Timeout: 300}
		send(worker, r)
		r.Event, r.Submission = newID(), &CrewSubmission{Kind: "candidate", Service: "video", Run: previous, Inputs: inputs, File: &existing}
		if _, err := s.CrewTask(ctx, worker, r); !errors.Is(err, ErrConflict) {
			t.Fatal("pre-existing take accepted", err)
		}
		file, _ := archive(newID(), "yellow", false)
		r.Event = newID()
		r.Submission = &CrewSubmission{Kind: "candidate", Service: "video", Run: registered, File: &file, Inputs: inputs}
		expect(worker, r, ErrConflict)
	})
	t.Run("run_ownership", func(t *testing.T) {
		combined, single := dispatch("A", "B"), dispatch("C", "")
		send(worker, combined)
		send(worker, single)
		submit := func(r CrewRequest, x CrewSubmission) CrewRequest {
			r.Action, r.Event, r.Submission = "submit", newID(), &x
			return r
		}
		reject := func(actor Principal, r CrewRequest, why string) {
			t.Helper()
			actor.RequestID = newID()
			if status, err := wire.call(actor, "project.crew_task", r, true, nil); status != 409 {
				t.Errorf("%s: status %d, %v", why, status, err)
			}
		}
		run := CrewSubmission{Kind: "run", Run: newID(), Service: "video", Timeout: 300}
		send(worker, submit(combined, run))
		send(worker, submit(single, run))
		file, _ := archive(run.Run, "black", false)
		x := CrewSubmission{Kind: "candidate", Service: "video", Run: run.Run, Inputs: inputs, File: &file}
		reject(worker, submit(combined, x), "two registrations before output: range")
		reject(worker, submit(single, x), "two registrations before output: shot")

		// Both jobs predate the file. Only the range registered this run in time.
		run.Run = newID()
		send(worker, submit(combined, run))
		output, ref := archive(run.Run, "white", false)
		send(worker, submit(single, run))
		x.Run, x.File = run.Run, &output
		reject(worker, submit(single, x), "late registration claimed another take")
		// Use a distinct output so candidate deduplication cannot hide a bad recovery.
		other := CrewSubmission{Kind: "run", Run: newID(), Service: "video", Timeout: 300}
		send(worker, submit(combined, other))
		late, _ := archive(other.Run, "gray", false)
		send(worker, submit(single, other))
		send(p, CrewRequest{ProjectID: pid, TaskID: single.TaskID, Generation: single.Generation, Action: "cancel", Event: newID()})
		reject(collector, CrewRequest{ProjectID: pid, TaskID: single.TaskID, Generation: single.Generation, Action: "recover", Event: newID(),
			Submission: &CrewSubmission{Kind: "result", Service: "video", Run: other.Run, File: &late}}, "late registration recovered another take")
		good := submit(combined, x)
		candidate := send(worker, good).Event
		send(worker, submit(combined, CrewSubmission{Kind: "qc", Candidate: candidate, Verdict: "pass", Note: "连续"}))
		pick := CrewRequest{ProjectID: pid, TaskID: combined.TaskID, Generation: combined.Generation, Action: "select", ExpectedRevision: head, Event: newID(),
			Submission: &CrewSubmission{Kind: "selection", Candidate: candidate}}
		// A previous QC cannot replace source verification at selection time.
		original := mem.versions[ref]
		wrong := original
		wrong.CreatedAt = time.Unix(1, 0)
		mem.versions[ref] = wrong
		expect(human, pick, ErrConflict)
		mem.versions[ref] = original
		expect(human, pick, nil)
		if send(worker, good).Event != candidate || list(combined.TaskID).SelectionEvent != pick.Event {
			t.Fatal("original take lost after late registration")
		}
		expect(human, CrewRequest{ProjectID: pid, TaskID: combined.TaskID, Generation: combined.Generation, Action: "restore_shots", ExpectedRevision: head, Event: newID(),
			Submission: &CrewSubmission{Kind: "restore", Candidate: candidate, Previous: pick.Event}}, nil)
	})
	t.Run("recover_after_new_selection", func(t *testing.T) {
		old := dispatch("C", "")
		send(worker, old)
		original := newID()
		old.Action, old.Event = "submit", newID()
		old.Submission = &CrewSubmission{Kind: "run", Service: "video", Run: original, Timeout: 300}
		send(worker, old)
		another := CrewSubmission{Kind: "run", Service: "video", Run: newID(), Timeout: 300}
		old.Event, old.Submission = newID(), &another
		send(worker, old)
		// The same task now belongs to another target. The late file must
		// only appear on the original generation, even after a lost reply.
		lease := strings.Repeat("d", 64)
		next := CrewRequest{ProjectID: pid, TaskID: old.TaskID, Generation: old.Generation, Event: newID(), Action: "reassign",
			Assignment: &CrewAssignment{Stage: "shooting", EpisodeKey: "E1", SceneKey: "S1", TargetKind: "shot_range", TargetKey: "A", ShotKeys: []string{"A", "B"},
				Worker: worker.SubjectID, Collector: collector.SubjectID, LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(lease))),
				Revision: head, Kind: "crew", Brief: "合拍", Inputs: inputs, Human: true, Budget: 600}}
		r := CrewRequest{ProjectID: pid, TaskID: old.TaskID, Generation: send(p, next).Generation, Event: newID(), Action: "claim", LeaseToken: lease}
		send(worker, r)
		// Same task ID, different generation. The current range cannot
		// claim the previous single shot even if it registers the run too.
		previous, _ := archive(another.Run, "navy", true)
		r.Action, r.Event, r.Submission = "submit", newID(), &another
		send(worker, r)
		r.Event, r.Submission = newID(), &CrewSubmission{Kind: "candidate", Service: "video", Run: another.Run, Inputs: inputs, File: &previous}
		expect(worker, r, ErrConflict)
		current := newID()
		r.Action, r.Event, r.Submission = "submit", newID(), &CrewSubmission{Kind: "run", Service: "video", Run: current, Timeout: 300}
		send(worker, r)
		now, ref := archive(current, "orange", false)
		r.Event, r.Submission = newID(), &CrewSubmission{Kind: "candidate", Service: "video", Run: current, Inputs: inputs, File: &now}
		candidate := send(worker, r).Event
		r.Event, r.Submission = newID(), &CrewSubmission{Kind: "qc", Candidate: candidate, Note: "连续", Verdict: "pass"}
		send(worker, r)
		late := CrewRequest{ProjectID: pid, TaskID: old.TaskID, Generation: old.Generation, Event: newID(), Action: "recover",
			Submission: &CrewSubmission{Kind: "result", Service: "video", Run: original, File: &now}}
		if _, err := s.CrewTask(ctx, collector, late); !errors.Is(err, ErrConflict) {
			t.Errorf("wrong recovery: %v", err)
		}
		selectNow := CrewRequest{ProjectID: pid, TaskID: r.TaskID, Generation: r.Generation, ExpectedRevision: head, Event: newID(), Action: "select",
			Submission: &CrewSubmission{Kind: "selection", Candidate: candidate}}
		v := mem.versions[ref]
		v.Source.RunID = original
		mem.versions[ref] = v
		if _, err := s.CrewTask(ctx, human, selectNow); !errors.Is(err, ErrConflict) {
			t.Errorf("wrong selection: %v", err)
		}
		v.Source.RunID = current
		mem.versions[ref] = v
		expect(human, selectNow, nil)
		file, _ := archive(original, "purple", true)
		late.Event, late.Submission.File = newID(), &file
		expect(worker, late, ErrForbidden)
		collector.RequestID = newID()
		wire.dropNext.Store(true)
		if _, err := wire.call(collector, "project.crew_task", late, true, nil); err == nil || wire.dropStatus.Load() != 200 {
			t.Fatalf("lost reply after recovery: %v status %d", err, wire.dropStatus.Load())
		}
		output := head
		edit(field("shot/E1/S1/C", "lighting", "改为黄昏"))
		reopened := newEntryWire(t, start())
		read := func(actor Principal, name string, query, result any) {
			t.Helper()
			actor.RequestID = newID()
			if status, err := reopened.call(actor, "project."+name, query, true, result); err != nil || status != 200 {
				t.Fatalf("%s after restart: %d %v", name, status, err)
			}
		}
		var got crewReceipt
		read(collector, "crew_task", late, &got)
		if got.OutputRevision != output || got.Generation != old.Generation || got.Phase != "recovered" {
			t.Fatal("lost original recovery receipt")
		}
		var opened OpenResult
		read(p, "open", OpenRequest{ProjectID: pid, RevisionID: got.OutputRevision}, &opened)
		if opened.HeadRevisionID != head || opened.RevisionID != output || !crewRefs([]CrewFile{file}, opened.Manifest) {
			t.Fatal("missing fixed source")
		}
		query := CrewRequest{ProjectID: pid, TaskID: r.TaskID, Action: "status"}
		var history struct {
			Events []struct {
				CrewAssignment
				Generation string
				Action     string
				Receipt    crewReceipt
				Submission CrewSubmission
			}
		}
		read(p, "crew_task", query, &history)
		var dispatches, recovered int
		for _, e := range history.Events {
			switch e.Action {
			case "dispatch", "reassign":
				dispatches++
				if e.EpisodeKey != "E1" || e.SceneKey != "S1" || e.LeaseSHA != "" || e.Worker != "" || e.Collector != "" {
					t.Fatal("invalid director history")
				}
				if e.Generation == old.Generation && (e.TargetKey != "C" || e.TargetKind != "shot" || e.ShotKeys != nil) ||
					e.Generation == r.Generation && (e.TargetKind != "shot_range" || !slices.Equal(e.ShotKeys, []string{"A", "B"})) {
					t.Fatal("wrong historical target")
				}
			case "recover":
				recovered++
				if e.Generation != old.Generation || e.Receipt.Event != late.Event || e.Receipt.OutputRevision != output ||
					e.Submission.File == nil || *e.Submission.File != file {
					t.Fatal("misplaced late result")
				}
			}
		}
		if dispatches != 2 || recovered != 1 {
			t.Fatal("wrong number of dispatches or late files")
		}
		query.Generation, query.LeaseToken = r.Generation, lease
		history.Events = nil
		read(worker, "crew_task", query, &history)
		if len(history.Events) == 0 {
			t.Fatal("missing current worker history")
		}
		for _, e := range history.Events {
			if e.Generation != r.Generation || e.TargetKey != "" || e.ShotKeys != nil {
				t.Fatal("worker received director history")
			}
		}
		late.Event = newID()
		expect(collector, late, ErrConflict)
		item := list(r.TaskID)
		if item.Generation != r.Generation || item.SelectionEvent != selectNow.Event || item.SelectedFile == nil || *item.SelectedFile != now || item.SelectedID != candidate {
			t.Fatal("recovery disturbed selected take")
		}
		restore := selectNow
		restore.Action, restore.ExpectedRevision, restore.Event = "restore_shots", head, newID()
		restore.Submission = &CrewSubmission{Kind: "restore", Candidate: candidate, Previous: selectNow.Event}
		expect(human, restore, nil)
	})
	beforeEdit := deliver("C", "")
	expect(human, beforeEdit, nil)
	previousTake := list(beforeEdit.TaskID).SelectedFile
	pendingClaim := dispatch("C", "")
	pendingChoice := deliver("C", "")
	edit(field("shot/E1/S1/C", "retake", "保留渡口的逆光"))
	if row := list(beforeEdit.TaskID); row.SelectedFile == nil || previousTake == nil || *row.SelectedFile != *previousTake || row.ProductionRevision != head || row.SelectedID != beforeEdit.Submission.Candidate {
		t.Fatal("retake instructions hid the selected original")
	}
	expect(worker, pendingClaim, ErrConflict)
	pendingChoice.ExpectedRevision = head
	expect(human, pendingChoice, ErrConflict)
	if row := list(pendingChoice.TaskID); row.CandidateFile != nil || row.ProductionRevision != "" {
		t.Fatal("stale unselected take still available")
	}
	edit(field("shot/E1/S1/C", "camera", "机位移到渡口"))
	if list(beforeEdit.TaskID).SelectedFile != nil {
		t.Fatal("old choice survived changed camera")
	}
	a, b := deliver("A", "B"), deliver("B", "C")
	a.ExpectedRevision = head
	expect(p, a, ErrForbidden)
	expect(human, a, nil)
	expect(human, b, ErrConflict)
	var exported *filmApply
	t.Run("cut", func(t *testing.T) {
		if noFFmpeg != nil || noProbe != nil {
			t.Skip("FFmpeg unavailable")
		}
		// C already has a late take. Only another take bound to C can
		// follow the A+B range, never a loose video from the project.
		alternative := deliver("C", "")
		unselected := list(alternative.TaskID).CandidateFile
		c := deliver("C", "")
		single := list(c.TaskID).CandidateFile
		if single == nil || unselected == nil || previousTake == nil {
			t.Fatal("missing selected single")
		}
		call := func(tool string, in, out any, want int) {
			t.Helper()
			p.RequestID = newID()
			status, e := wire.call(p, "project."+tool, in, true, out)
			if e != nil || status != want {
				t.Fatalf("%s: %d want %d err=%v", tool, status, want, e)
			}
		}
		guide := func(role, q, reason string) *filmDecision {
			var answer struct{ Role, Ref string }
			call("skill_guide", filmQuery{Project: pid, Revision: head, Role: role, Stage: "review", Problem: q}, &answer, 200)
			return &filmDecision{Role: role, Field: "clips", Reason: reason, Ref: answer.Ref}
		}
		selected := list(a.TaskID)
		op := filmApply{Project: pid, Expected: head, Operation: newID(), Action: "cut", TargetFrames: 288, Reason: "甲乙合拍后接丙",
			Edit:       guide("crew-editing", "如何选择动作衔接的剪点，避免剪后动作重复？", "合拍保留八秒再接下一镜四秒"),
			Director:   guide("director-drama", "剪辑时如何让两次揭示各解决一个问题？", "先交代方向再交代转身"),
			DramaClips: []dramaClip{{"E1", "S1", "A", "vfa1_" + selected.SelectedFile.VersionID, 0, 192}, {"E1", "S1", "B", "vfa1_" + single.VersionID, 24, 120}}}
		call("production_apply", op, nil, 409)
		op.Operation = newID()
		op.DramaClips[1].Shot = "C"
		op.DramaClips[1].Artifact = "vfa1_" + previousTake.VersionID
		call("production_apply", op, nil, 409)
		op.Operation = newID()
		op.DramaClips[1].Artifact = "vfa1_" + single.VersionID
		// QC is not selection. Once selected, only the chosen take can
		// follow the range, even if another one passed the same checks.
		call("production_apply", op, nil, 409)
		expect(human, c, nil)
		op.Operation = newID()
		op.DramaClips[1].Artifact = "vfa1_" + unselected.VersionID
		call("production_apply", op, nil, 409)
		alternative.ExpectedRevision = head
		expect(human, alternative, nil)
		op.Operation = newID()
		op.DramaClips[1].Artifact = "vfa1_" + single.VersionID
		call("production_apply", op, nil, 409)
		expect(human, CrewRequest{ProjectID: pid, Action: "cancel", TaskID: alternative.TaskID, Generation: alternative.Generation, Event: newID()}, nil)
		if media.exports != 0 {
			t.Fatal("unselected take reached renderer")
		}
		beforeCut, err := s.Open(ctx, p, pid, head)
		if err != nil {
			t.Fatal(err)
		}
		work, err := readWorkbench(beforeCut.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		request := field("shot/E1/S1/C", "retake", "保留渡口的逆光，改为远景")
		request.Base = work[request.Object][request.Field].Version
		edit(request)
		op.Expected, op.Operation = head, newID()
		op.Director = guide("director-drama", "剪辑时如何让两次揭示各解决一个问题？", "先交代方向再交代转身")
		op.Edit = guide("crew-editing", "如何选择动作衔接的剪点，避免剪后动作重复？", "合拍保留八秒再接下一镜四秒")
		var got filmResult
		call("production_apply", op, &got, 200)
		if media.exports != 1 || got.Revision == "" || got.Revision == head {
			t.Fatal("missing export")
		}
		exported = &op
		head = got.Revision
		a.ExpectedRevision, b.ExpectedRevision = head, head
		opened, e := s.Open(ctx, p, pid, head)
		if e != nil {
			t.Fatal(e)
		}
		var timeline contentObject
		for _, f := range opened.Manifest.Files {
			if strings.HasSuffix(f.Path, "timeline.json") {
				if e := json.Unmarshal(mem.bytes[f.Content], &timeline); e != nil {
					t.Fatal(e)
				}
			}
		}
		items := listOf(timeline["items"])
		if len(items) != 2 || objectOf(items[0])["selection_event_id"] != a.Event || !slices.Equal(listOf(objectOf(items[0])["shot_keys"]), []any{"A", "B"}) || objectOf(items[1])["timeline_in_frame"] != float64(192) || objectOf(items[1])["selection_event_id"] != c.Event || objectOf(items[1])["shot_keys"] != nil {
			t.Fatal("range missing from timeline")
		}
	})
	originalHead := head
	var stale spliceRequest
	if exported != nil {
		t.Run("single_retake", func(t *testing.T) {
			shot := deliver("B", "")
			expect(human, shot, nil)
			file := list(shot.TaskID).SelectedFile
			if file == nil {
				t.Fatal("missing selected retake")
			}
			r := spliceRequest{Project: pid, Expected: head, Commit: newID()}
			op := shotSplice{Edit: exported.Operation, Selection: a.Event, Task: shot.TaskID, Candidate: shot.Submission.Candidate, File: file.FileID, Version: file.VersionID, In: 146, Out: 192}
			r.Changes.Splice = &op
			if _, e := s.dashboardSplice(ctx, p, r); !errors.Is(e, ErrForbidden) {
				t.Fatal("agent edit", e)
			}
			for i, bad := range []shotSplice{op, op, op, op, op} {
				invalid := r
				invalid.Commit = newID()
				switch i {
				case 0:
					bad.Selection = newID()
				case 1:
					bad.Version = newID()
				case 2:
					bad.Out++
				case 3:
					bad.In = 0
				case 4:
					bad.Candidate = newID()
				}
				invalid.Changes.Splice = &bad
				if _, e := s.dashboardSplice(ctx, human, invalid); !errors.Is(e, ErrInvalid) && !errors.Is(e, ErrConflict) {
					t.Fatal("unsafe edit", i, e)
				}
			}
			if media.exports != 1 {
				t.Fatal("exported invalid splice")
			}
			handler, e := s.HTTPHandler(entryToken)
			if e != nil {
				t.Fatal(e)
			}
			post := func(origin string, want int) Result {
				t.Helper()
				req := httptest.NewRequest("POST", "/internal/v1/project/edit", bytes.NewReader(publicationJSON(t, r)))
				for k, v := range map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + entryToken, "X-Organization-Id": p.OrganizationID, "X-User-Id": p.SubjectID, "X-Request-Id": newID(), "X-Review-Origin": origin} {
					req.Header.Set(k, v)
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				if w.Code != want {
					t.Fatalf("edit: got %d want %d", w.Code, want)
				}
				var out Result
				if want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
					t.Fatal("invalid edit receipt")
				}
				return out
			}
			post("agent", 403)
			result := post("human_interactive", 200)
			head = result.RevisionID
			if replay, e := s.dashboardSplice(ctx, human, r); e != nil || replay.RevisionID != head || media.exports != 2 {
				t.Fatal("duplicate export", e)
			}
			saved, e := s.Status(ctx, human, pid, r.Commit)
			hash, _ := digest(r)
			if e != nil || saved.State != "committed" || saved.RequestHash != hash {
				t.Fatal("readback", e)
			}
			if list(a.TaskID).SelectionEvent != a.Event || list(shot.TaskID).SelectedFile == nil {
				t.Fatal("selection changed")
			}
			var films int
			for _, f := range result.Manifest.Files {
				if !strings.HasSuffix(f.Path, "/film.mp4") {
					continue
				}
				films++
				if !strings.Contains(f.Path, r.Commit) {
					continue
				}
				path := filepath.Join(t.TempDir(), "new.mp4")
				if e := os.WriteFile(path, mem.bytes[f.Content], 0600); e != nil {
					t.Fatal(e)
				}
				info, e := probeFilmMedia(ctx, path)
				if e != nil || info.Frames != 288 || info.Samples != 576000 {
					t.Fatal("duration", info, e)
				}
				pixels, e := exec.Command("ffmpeg", "-v", "error", "-i", path, "-vf", "scale=1:1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
				if e != nil || len(pixels) != 288*3 {
					t.Fatal("decode", e)
				}
				for i := range 288 {
					rgb := pixels[3*i : 3*i+3]
					color := 0
					if i >= 192 {
						color = 1
					} else if i >= 146 {
						color = 2
					}
					if rgb[color] < 100 || rgb[(color+1)%3] > 40 || rgb[(color+2)%3] > 40 {
						t.Fatalf("wrong frame %d %v", i, rgb)
					}
				}
			}
			if films != 2 {
				t.Fatal("original overwritten")
			}
			stale = r
			stale.Commit = newID()
			stale.Expected = head
		})
		a.ExpectedRevision, b.ExpectedRevision = head, head
	}
	restore := a
	restore.Action, restore.Event = "restore_shots", newID()
	restore.Submission = &CrewSubmission{Kind: "restore", Candidate: a.Submission.Candidate, Previous: newID()}
	expect(human, restore, ErrConflict)
	restore.Submission.Previous = a.Event
	expect(p, restore, ErrForbidden)
	expect(human, restore, nil)
	expect(human, restore, nil)
	if stale.Commit != "" {
		if _, e := s.dashboardSplice(ctx, human, stale); !errors.Is(e, ErrConflict) {
			t.Fatal("restored range", e)
		}
	}
	if list(a.TaskID).CandidateID == "" {
		t.Fatal("lost restored video")
	}
	if exported != nil {
		var replay filmResult
		p.RequestID = newID()
		status, err := wire.call(p, "project.production_apply", *exported, true, &replay)
		if err != nil || status != 200 || replay.Revision != originalHead || media.exports != 2 {
			t.Fatal("original cut after restore", status, err)
		}
		tx, err := s.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cut := filmCut{DramaClips: exported.DramaClips}
		takes := []filmTake{{Ref: ContentRef{VersionID: list(a.TaskID).CandidateFile.VersionID}}, {}}
		err = cut.bindRanges(ctx, tx, p.OrganizationID, f.source.Manifest, f.root, takes)
		tx.Rollback(ctx)
		if !errors.Is(err, ErrConflict) {
			t.Fatal("restored source treated as single", err)
		}
	}
	if exported != nil {
		// C's new brief invalidates the unselected B+C job, not the chosen C take.
		expect(human, b, ErrConflict)
		b = deliver("B", "C")
	}
	expect(human, b, nil)
	replacement := deliver("B", "C")
	expect(human, replacement, ErrConflict)
	replacement.Submission.Previous = b.Event
	candidate := replacement.Submission.Candidate
	replacement.Submission.Candidate = newID()
	expect(human, replacement, ErrConflict)
	if list(b.TaskID).SelectionEvent != b.Event {
		t.Fatal("failed replacement removed selection")
	}
	replacement.Submission.Candidate = candidate
	expect(human, replacement, nil)
	expect(human, replacement, nil)
	if list(b.TaskID).SelectedID != "" || list(replacement.TaskID).SelectionEvent != replacement.Event {
		t.Fatal("replacement was not atomic")
	}
	b = replacement
	t.Run("retake_keeps_selected_range", func(t *testing.T) {
		before := list(b.TaskID)
		waiting := dispatch("B", "C")
		pending := deliver("B", "C")
		edit(field("shot/E1/S1/B", "retake", "只补接绳的手部动作"))
		// Requests for the next take cannot invalidate the existing decision.
		// Reopen from persisted state, without relying on the original reader.
		original := wire
		defer func() { wire = original }()
		wire = newEntryWire(t, start())
		got := list(b.TaskID)
		if got.InputsChanged || got.SelectionEvent != b.Event || got.SelectedID != before.SelectedID ||
			got.SelectedFile == nil || before.SelectedFile == nil || *got.SelectedFile != *before.SelectedFile ||
			got.ProductionRevision != head || len(got.InputFiles) != len(inputs) {
			t.Error("retake text invalidated the selected range")
		}
		expect(worker, waiting, ErrConflict)
		pending.ExpectedRevision = head
		pending.Submission.Previous = b.Event
		expect(human, pending, ErrConflict)
		if row := list(pending.TaskID); row.CandidateFile != nil || row.ProductionRevision != "" {
			t.Error("unselected range survived a new retake request")
		}
	})
	claim := dispatch("B", "C")
	edit(field("shot/E1/S1/C", "board", "先转身"))
	expect(worker, claim, ErrConflict)
	item := list(b.TaskID)
	if item.SelectionEvent != b.Event || !item.InputsChanged || item.SelectedFile == nil {
		t.Fatal("selected take disappeared after edit")
	}
	expect(human, CrewRequest{ProjectID: pid, TaskID: b.TaskID, Generation: b.Generation, Action: "cancel", Event: newID()}, ErrConflict)
	restore = b
	restore.Action, restore.Event, restore.ExpectedRevision = "restore_shots", newID(), head
	restore.Submission = &CrewSubmission{Kind: "restore", Candidate: b.Submission.Candidate, Previous: b.Event}
	expect(human, restore, nil)
	b.ExpectedRevision, b.Event = head, newID()
	expect(human, b, ErrConflict)
	if item := list(b.TaskID); item.SelectedID != "" || item.CandidateID != "" {
		t.Fatal("restored stale take actionable")
	}
}
