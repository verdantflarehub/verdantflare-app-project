//go:build integration

package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Production writes via MCP. Crew readers submit only receipts. The artifact
// fixture supplies the fixed version that a video service has already produced.
func TestDramaTakeMCP(t *testing.T) {
	ctx := t.Context()
	f := newPublicationFixture(t)
	scene := func(k string) any {
		return contentObject{"key": k, "title": k, "shots": []any{contentObject{
			"key": "SH003", "title": "借水", "overview": "葫芦留在老人手中", "duration_seconds": 6, "review": contentObject{"state": "unreviewed"}}}}
	}
	objectOf(f.root["ai_short_drama"])["episodes"] = []any{contentObject{"key": "E01", "title": "第一集", "scenes": []any{scene("S1"), scene("S2"), scene("S3"), scene("S4")}}}
	const pending = "vec-20261228075351-0106"
	refPending := RunRef{"video", pending}
	f.source.Manifest.RunRefs = []RunRef{refPending}
	dramaOwners(objectOf(f.root["ai_short_drama"]))["episodes/E01/scenes/S4/shots/SH003"]["run_ref"] = refPending
	// A third scene already has an explicitly chosen and reviewed take.
	const oldPath = "episodes/E01/scenes/S3/shots/SH003"
	oldShot := dramaOwners(objectOf(f.root["ai_short_drama"]))[oldPath]
	oldFile := File{ID: newID(), Path: "takes/original.mp4", Role: "video", Content: ContentRef{newID(), newID(), newID()}}
	f.data[oldFile.Content] = []byte("previous synthetic video")
	f.source.Manifest.Files = append(f.source.Manifest.Files, oldFile)
	f.source.Manifest.Selections = append(f.source.Manifest.Selections, Selection{Purpose: "drama/" + oldPath + "/shot_video/whole", FileIDs: []string{oldFile.ID}})
	oldReview := contentObject{"state": "approved", "record_file_id": id(14)}
	oldShot["versions"] = []any{contentObject{"key": "original", "label": "旧版", "purpose": "shot_video", "basis_revision_id": f.source.RevisionID,
		"change_note": "原剪辑使用", "change_record_file_id": id(12), "generation_record_file_ids": []any{}, "review": oldReview,
		"file_refs": []any{contentObject{"file_id": oldFile.ID, "content_ref": oldFile.Content, "purpose": "video"}}}}
	oldShot["selected_versions"] = []any{contentObject{"purpose": "shot_video", "version_key": "original"}}
	oldShot["result_file_ids"] = []any{oldFile.ID}
	oldShot["selected_result_file_id"], oldShot["review"] = oldFile.ID, oldReview
	fixture, mem, _, start := setupPublicationSource(t, f)
	s := start()
	resolver := importVersions{Artifact: mem, data: map[string]ContentVersion{}}
	s.content = resolver
	wire := newEntryWire(t, s)
	p := fixture.principal
	pid, base := fixture.source.ProjectID, fixture.source.RevisionID
	worker, collector := p, p
	worker.SubjectID, collector.SubjectID = newID(), newID()
	for _, member := range []Principal{worker, collector} {
		if _, err := s.ChangeMember(ctx, p, MemberChangeRequest{ProjectID: pid, SubjectID: member.SubjectID, ChangeID: newID(), Role: "reader"}); err != nil {
			t.Fatal(err)
		}
	}
	call := func(actor Principal, tool string, args, out any) {
		t.Helper()
		actor.RequestID = newID()
		status, err := wire.call(actor, "project."+tool, args, true, out)
		if err != nil || status != 200 {
			t.Fatalf("%s: %d %v", tool, status, err)
		}
	}
	input := fixture.source.Manifest.Files[1]
	inputs := []CrewFile{{FileID: input.ID, VersionID: input.Content.VersionID, Purpose: "画面参考"}}
	dispatch := func(head, scene, run string) CrewRequest {
		t.Helper()
		lease := strings.Repeat("b", 64)
		a := CrewAssignment{Kind: "crew", Stage: "shooting", TargetKind: "shot", TargetKey: "SH003", EpisodeKey: "E01", SceneKey: scene,
			Worker: worker.SubjectID, Collector: collector.SubjectID, LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(lease))), Revision: head,
			Brief: "保持葫芦的位置", Inputs: inputs, Human: true, Budget: 600}
		var res crewReceipt
		r := CrewRequest{ProjectID: pid, TaskID: newID(), Action: "dispatch", Event: newID(), Assignment: &a}
		call(p, "crew_task", r, &res)
		r = CrewRequest{ProjectID: pid, TaskID: r.TaskID, Generation: res.Generation, Action: "claim", Event: newID(), LeaseToken: lease}
		call(worker, "crew_task", r, &res)
		r.Action, r.Event, r.Submission = "submit", newID(), &CrewSubmission{Kind: "run", Service: "video", Run: run, Timeout: 300}
		call(worker, "crew_task", r, &res)
		return r
	}
	makeResult := func(head, run string) (CommitRequest, ContentVersion) {
		data := []byte("synthetic MP4 metadata fixture")
		v := ContentVersion{SchemaVersion: 2, ContentRef: ContentRef{newID(), newID(), newID()}, MIME: "video/mp4", Size: int64(len(data)),
			SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, CreatedAt: time.Now().UTC(),
			Source: Source{Kind: "task_output", ProjectID: pid, ServiceID: "video", RunID: run}}
		media := "vfa1_" + v.VersionID
		mem.versions[v.ContentRef] = v
		mem.bytes[v.ContentRef] = data
		resolver.data[media] = v
		updates := []FileUpdate{{Path: "takes/S1-" + v.VersionID + ".mp4", Role: "video", MediaID: media, SHA256: v.SHA256}}
		return CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{UpsertFiles: &updates}}, v
	}
	reject := func(actor Principal, req CommitRequest, expected error) {
		t.Helper()
		if _, err := s.Commit(ctx, actor, req); !errors.Is(err, expected) {
			t.Fatalf("want %v got %v", expected, err)
		}
	}
	edit := func(head, scene string) string {
		t.Helper()
		human := p
		human.ReviewOrigin = "human_interactive"
		note := "保留手写要求"
		ops := []WorkbenchChange{{Object: "shot/E01/" + scene + "/SH003", Field: "board", Action: "edit", Value: &note}}
		out, err := s.DashboardEdit(ctx, human, CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if err != nil {
			t.Fatal(err)
		}
		return out.RevisionID
	}
	const run = "vec-20261228075351-0101"
	req, early := makeResult(base, run)
	reject(p, req, ErrConflict)
	job := dispatch(base, "S2", run)
	early.CreatedAt = time.Unix(1, 0)
	resolver.data["vfa1_"+early.VersionID] = early
	reject(p, req, ErrConflict)
	req, v := makeResult(base, run)
	reject(worker, req, ErrForbidden)
	for _, change := range []func(*ContentVersion){
		func(c *ContentVersion) { c.OrganizationID = newID() },
		func(c *ContentVersion) { c.CreatedBy = worker.SubjectID },
		func(c *ContentVersion) { c.Source.ProjectID = newID() },
		func(c *ContentVersion) { c.Source.ServiceID = "image" },
		func(c *ContentVersion) { c.SHA256 = strings.Repeat("a", 64) },
		func(c *ContentVersion) { c.VersionID = newID() },
	} {
		invalid := v
		change(&invalid)
		resolver.data["vfa1_"+v.VersionID] = invalid
		reject(p, req, ErrForbidden)
	}
	resolver.data["vfa1_"+v.VersionID] = v
	mixed := req
	mixed.Changes = &Changes{UpsertFiles: req.Changes.UpsertFiles, Selections: &[]Selection{}}
	reject(p, mixed, ErrForbidden)
	// CAS after an unrelated change must not lose the original inputs.
	head := edit(base, "S1")
	reject(p, req, ErrConflict)
	req.CommitID, req.ExpectedRevisionID = newID(), head
	wire.dropNext.Store(true)
	p.RequestID = newID()
	if _, err := wire.call(p, "project.commit", req, true, nil); err == nil || wire.dropStatus.Load() != 200 {
		t.Fatalf("lost response: %d %v", wire.dropStatus.Load(), err)
	}
	// A restarted service can recover and replay with no media resolver.
	restarted := start()
	restarted.content = struct{ Artifact }{mem}
	wire = newEntryWire(t, restarted)
	var st CommitStatus
	call(p, "commit_status", StatusRequest{ProjectID: pid, CommitID: req.CommitID}, &st)
	if st.State != "committed" || st.Result == nil {
		t.Fatal("missing archive", st.State)
	}
	var replay Result
	call(p, "commit", req, &replay)
	if replay.RevisionID != st.Result.RevisionID || len(replay.Invalidated) != 0 {
		t.Fatal("duplicate or invalidated selection")
	}
	var opened OpenResult
	call(p, "open", OpenRequest{ProjectID: pid}, &opened)
	head = opened.RevisionID
	if head != replay.RevisionID || len(opened.Manifest.Files) != len(fixture.source.Manifest.Files)+2 || !slices.Contains(opened.Manifest.RunRefs, RunRef{"video", run}) {
		t.Fatal("archive incomplete")
	}
	var dashboard OpenResult
	p.RequestID = newID()
	if status, err := wire.call(p, "project.open", OpenRequest{ProjectID: pid}, false, &dashboard); status != 200 || err != nil || head != dashboard.RevisionID || !contentEqual(opened.Manifest, dashboard.Manifest) {
		t.Fatal("inconsistent open", status, err)
	}
	d, err := s.readDramaRevision(ctx, p, opened.Manifest, head)
	if err != nil {
		t.Fatal(err)
	}
	owners := dramaOwners(d)
	target := owners["episodes/E01/scenes/S2/shots/SH003"]
	wrong := owners["episodes/E01/scenes/S1/shots/SH003"]
	if wrong == nil || len(listOf(wrong["versions"])) != 0 || len(listOf(target["versions"])) != 1 ||
		len(listOf(target["selected_versions"])) != 0 || str(target["selected_result_file_id"]) != "" || target["overview"] != "葫芦留在老人手中" {
		t.Fatal("incorrect placement or automatic selection")
	}
	version := objectOf(listOf(target["versions"])[0])
	ref := objectOf(listOf(version["file_refs"])[0])
	file := CrewFile{FileID: str(ref["file_id"]), VersionID: v.VersionID}
	if !crewRefs([]CrewFile{file}, opened.Manifest) || !hasString(target["result_file_ids"], file.FileID) || version["basis_revision_id"] != base ||
		version["purpose"] != "shot_video" || objectOf(version["review"])["state"] != "unreviewed" || objectOf(target["run_ref"])["run_id"] != run {
		t.Fatal("bad version")
	}
	var record contentObject
	for _, f := range opened.Manifest.Files {
		if f.ID == version["change_record_file_id"] {
			if f.Role != "record" || f.Path != fmt.Sprintf("Candidates/video/%x.json", sha256.Sum256([]byte(run))) {
				t.Fatal("cannot locate the record by original task")
			}
			if err := json.Unmarshal(mem.bytes[f.Content], &record); err != nil {
				t.Fatal(err)
			}
		}
	}
	if record["task_id"] != job.TaskID || record["generation"] != job.Generation || record["run_event_id"] != job.Event ||
		record["sha256"] != v.SHA256 || record["version_id"] != v.VersionID {
		t.Fatal("missing provenance")
	}
	job.Submission = &CrewSubmission{Kind: "candidate", File: &file, Inputs: inputs, Service: "video", Run: run}
	job.Event = newID()
	var receipt crewReceipt
	call(worker, "crew_task", job, &receipt)
	if receipt.OutputRevision != head {
		t.Fatal("candidate did not resolve to archived take")
	}
	req.CommitID, req.ExpectedRevisionID = newID(), head
	reject(p, req, ErrConflict)
	other, _ := makeResult(head, run)
	reject(p, other, ErrConflict)
	t.Run("ambiguous_run", func(t *testing.T) {
		const dup = "vec-20261228075351-0102"
		dispatch(head, "S1", dup)
		dispatch(head, "S2", dup)
		q, _ := makeResult(head, dup)
		reject(p, q, ErrConflict)
	})
	t.Run("pending_run", func(t *testing.T) {
		req, _ := makeResult(head, pending)
		reject(p, req, ErrConflict)
		dispatch(head, "S4", pending)
		req, _ = makeResult(head, pending)
		out, err := s.Commit(ctx, p, req)
		if err != nil {
			t.Fatal(err)
		}
		head = out.RevisionID
		if !slices.Equal(out.Manifest.RunRefs, opened.Manifest.RunRefs) {
			t.Fatal("duplicated pending task")
		}
	})
	t.Run("keep_review_and_selection", func(t *testing.T) {
		// Two shoots start from the same reviewed shot. The second one
		// returns first and loses its receipt while the earlier one finishes.
		const first, last = "vec-20261228075351-0107", "vec-20261228075351-0108"
		previousWire := wire
		defer func() { wire = previousWire }()
		wire = newEntryWire(t, s)
		basis := head
		earlyJob := dispatch(basis, "S3", first)
		lateJob := dispatch(basis, "S3", last)
		b, vb := makeResult(basis, last)
		a, va := makeResult(basis, first)
		if va.SHA256 != vb.SHA256 || va.SHA256 != v.SHA256 {
			t.Fatal("fixture must reuse bytes under different tasks")
		}
		wire.dropNext.Store(true)
		p.RequestID = newID()
		if _, err := wire.call(p, "project.commit", b, true, nil); err == nil || wire.dropStatus.Load() != 200 {
			t.Fatalf("lost response: %d %v", wire.dropStatus.Load(), err)
		}
		reject(p, a, ErrConflict)
		var prior OpenResult
		call(p, "open", OpenRequest{ProjectID: pid}, &prior)
		a.CommitID, a.ExpectedRevisionID = newID(), prior.RevisionID
		var saved Result
		call(p, "commit", a, &saved)
		head = saved.RevisionID

		// Neither recovery nor replay should need the media resolver.
		wire = previousWire
		for _, test := range []struct {
			request  CommitRequest
			revision string
		}{{b, prior.RevisionID}, {a, head}} {
			var status CommitStatus
			call(p, "commit_status", StatusRequest{ProjectID: pid, CommitID: test.request.CommitID}, &status)
			var replay Result
			call(p, "commit", test.request, &replay)
			if status.State != "committed" || status.Result == nil || status.Result.RevisionID != test.revision || replay.RevisionID != test.revision {
				t.Fatal("recovered another take")
			}
		}
		var current OpenResult
		call(p, "open", OpenRequest{ProjectID: pid}, &current)
		d, err := s.readDramaRevision(ctx, p, current.Manifest, head)
		if err != nil {
			t.Fatal(err)
		}
		shot := dramaOwners(d)[oldPath]
		versions := listOf(shot["versions"])
		if current.RevisionID != head || len(versions) != 3 || len(listOf(shot["result_file_ids"])) != 3 ||
			!contentEqual(shot["selected_versions"], oldShot["selected_versions"]) ||
			!contentEqual(shot["review"], oldReview) || shot["selected_result_file_id"] != oldFile.ID ||
			!contentEqual(current.Manifest.Selections, fixture.source.Manifest.Selections) {
			t.Fatal("replay changed the shot or its selection")
		}
		for i, want := range []struct {
			job   CrewRequest
			media ContentVersion
		}{{lateJob, vb}, {earlyJob, va}} {
			version := objectOf(versions[1+i])
			var rec contentObject
			for _, f := range current.Manifest.Files {
				if f.ID == version["change_record_file_id"] {
					if err := json.Unmarshal(mem.bytes[f.Content], &rec); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(listOf(version["file_refs"])) != 1 {
				t.Fatal("expected one primary video per take")
			}
			ref := objectOf(listOf(version["file_refs"])[0])
			if rec["task_id"] != want.job.TaskID || rec["run_event_id"] != want.job.Event ||
				objectOf(rec["run_ref"])["run_id"] != want.media.Source.RunID || rec["version_id"] != want.media.VersionID ||
				version["basis_revision_id"] != basis || objectOf(version["review"])["state"] != "unreviewed" ||
				!contentEqual(ref["content_ref"], want.media.ContentRef) || ref["file_id"] != listOf(shot["result_file_ids"])[1+i] {
				t.Fatal("wrong source or review for returned take", i)
			}
		}
	})
	t.Run("revision_retry_after_new_take", func(t *testing.T) {
		human := p
		human.ReviewOrigin = "human_interactive"
		submit := func(x CrewSubmission) string {
			t.Helper()
			r := job
			r.Event, r.Submission = newID(), &x
			var result crewReceipt
			call(worker, "crew_task", r, &result)
			return result.Event
		}
		pass := func(candidate string) string {
			return submit(CrewSubmission{Kind: "qc", Candidate: candidate, Verdict: "pass", Note: "已复核"})
		}
		pass(job.Event)
		revision := CrewRequest{ProjectID: pid, TaskID: job.TaskID, Generation: job.Generation,
			Action: "revise", ExpectedRevision: head, Event: newID(),
			Submission: &CrewSubmission{Kind: "revision", Candidate: job.Event, Note: "保留葫芦的位置"}}
		original, err := s.CrewTask(ctx, human, revision)
		if err != nil || original.(crewReceipt).Phase != "working" {
			t.Fatal("return for revision", err)
		}

		const next = "vec-20261228075351-0109"
		submit(CrewSubmission{Kind: "run", Service: "video", Run: next, Timeout: 300})
		update, media := makeResult(head, next)
		var saved Result
		producer := newEntryWire(t, s)
		if code, err := producer.call(p, "project.commit", update, true, &saved); err != nil || code != 200 {
			t.Fatal("archive retake", code, err)
		}
		head = saved.RevisionID
		var retake CrewFile
		for _, f := range saved.Manifest.Files {
			if f.Content == media.ContentRef {
				retake = CrewFile{FileID: f.ID, VersionID: media.VersionID}
			}
		}
		candidate := submit(CrewSubmission{Kind: "candidate", File: &retake, Inputs: inputs, Service: "video", Run: next})
		selectTake := func(id string) (any, error) {
			return restarted.CrewTask(ctx, human, CrewRequest{ProjectID: pid, TaskID: job.TaskID, Generation: job.Generation,
				Action: "select", Event: newID(), ExpectedRevision: head, Submission: &CrewSubmission{Kind: "selection", Candidate: id}})
		}
		if _, err := selectTake(candidate); !errors.Is(err, ErrConflict) {
			t.Fatal("retake inherited previous QC", err)
		}
		qc := pass(candidate)
		// The original response was lost. Replay against the newer project
		// head must only return the original receipt, never revise this take.
		if retry, err := restarted.CrewTask(ctx, human, revision); err != nil || retry != original {
			t.Fatal("revision retry", err)
		}
		if _, err := selectTake(job.Event); !errors.Is(err, ErrConflict) {
			t.Fatal("revised candidate still eligible", err)
		}
		result, err := selectTake(candidate)
		if err != nil {
			t.Fatal(err)
		}
		sel := result.(crewReceipt).Selection
		if sel == nil || sel.Candidate != candidate || sel.QC != qc || sel.File != retake || sel.Revision != head {
			t.Fatal("selection did not pin the new take and its own QC")
		}
	})
	t.Run("deleted_target", func(t *testing.T) {
		const next = "vec-20261228075351-0105"
		dispatch(head, "S1", next)
		doc, err := s.publicationDocument(ctx, p, pid, head)
		if err != nil {
			t.Fatal(err)
		}
		ep := uniqueDramaObject(objectOf(doc.Root["ai_short_drama"])["episodes"], "E01")
		uniqueDramaObject(ep["scenes"], "S1")["shots"] = []any{}
		update, err := doc.commit(newID())
		if err != nil {
			t.Fatal(err)
		}
		out, err := s.commit(ctx, p, update, true)
		if err != nil {
			t.Fatal(err)
		}
		head = out.RevisionID
		q, _ := makeResult(head, next)
		reject(p, q, ErrConflict)
	})
	t.Run("changed_target", func(t *testing.T) {
		const next = "vec-20261228075351-0103"
		dispatch(head, "S2", next)
		edited := edit(head, "S2")
		q, _ := makeResult(edited, next)
		reject(p, q, ErrConflict)
		after, e := s.Open(ctx, p, pid, "")
		if e != nil || after.RevisionID != edited {
			t.Fatal("changed shot overwritten", e)
		}
	})
}
