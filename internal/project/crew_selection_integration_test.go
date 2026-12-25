//go:build integration

package project

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func testCrewChoices(t *testing.T, s *Service, owner, worker, collector Principal, project, rev string, a, b, baseline CrewFile) CrewRequest {
	ctx := context.Background()
	token := strings.Repeat("3", 64)
	base := CrewRequest{ProjectID: project, TaskID: newID()}
	req := func(action string) CrewRequest { r := base; r.Action = action; r.Event = newID(); return r }
	call := func(p Principal, r CrewRequest, want error) crewReceipt {
		t.Helper()
		if r.Action == "claim" || r.Action == "submit" {
			r.LeaseToken = token
		}
		out, err := s.CrewTask(ctx, p, r)
		if !errors.Is(err, want) {
			t.Fatalf("%s got %v want %v", r.Action, err, want)
		}
		if want != nil {
			return crewReceipt{}
		}
		return out.(crewReceipt)
	}
	dispatch := req("dispatch")
	dispatch.Assignment = &CrewAssignment{LeaseSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Revision: rev, Worker: worker.SubjectID, Collector: collector.SubjectID, Kind: "crew", Human: true, Budget: 60, Brief: "select A or B"}
	base.Generation = call(owner, dispatch, nil).Generation
	call(worker, req("claim"), nil)
	submit := func(x CrewSubmission) string {
		r := req("submit")
		r.Submission = &x
		call(worker, r, nil)
		return r.Event
	}
	qc := func(id, verdict string) string {
		return submit(CrewSubmission{Kind: "qc", Candidate: id, Verdict: verdict, Note: "review"})
	}
	pick := func(id, prev string) CrewRequest {
		r := req("select")
		r.Submission = &CrewSubmission{Kind: "selection", Candidate: id, Previous: prev}
		return r
	}
	human := owner
	human.ReviewOrigin = "human_interactive"
	old := submit(CrewSubmission{Kind: "candidate", File: &baseline})
	qc(old, "pass")
	bad := submit(CrewSubmission{Kind: "candidate", File: &a})
	qc(bad, "pass")
	qc(bad, "revise")
	ca := submit(CrewSubmission{Kind: "candidate", File: &a})
	qa := qc(ca, "pass")
	cb := submit(CrewSubmission{Kind: "candidate", File: &b})
	qb := qc(cb, "pass")
	call(human, pick(bad, ""), ErrConflict)
	first := pick(ca, "")
	first.Submission.Note = "approved"
	call(owner, first, ErrForbidden)
	call(worker, first, ErrForbidden)
	first.Submission.Note = ""
	decider := newID()
	setRole := func(role string) {
		t.Helper()
		if _, e := s.ChangeMember(ctx, owner, MemberChangeRequest{ProjectID: project, SubjectID: decider, ChangeID: newID(), Role: role}); e != nil {
			t.Fatal(e)
		}
	}
	setRole("editor")
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	proof := crewReview{Organization: owner.OrganizationID, Project: project, Task: base.TaskID, Generation: base.Generation,
		Event: first.Event, Candidate: ca, QC: qa, File: a.FileID, Version: a.VersionID, Recorder: owner.SubjectID, Decider: decider,
		Conversation: "conversation", Presentation: "options", Reply: "response-a", ReplyDigest: fmt.Sprintf("%x", sha256.Sum256([]byte("A"))), Expires: time.Now().Add(time.Minute).Unix()}
	sign := func(v crewReview) string {
		raw, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		enc := base64.RawURLEncoding
		body := enc.EncodeToString(raw)
		return body + "." + enc.EncodeToString(ed25519.Sign(priv, []byte(crewReviewPrefix+body)))
	}
	first.Submission.ReviewProof = sign(proof)
	call(owner, first, ErrForbidden)
	if err = s.ConfigureCrewReview(base64.StdEncoding.EncodeToString(pub)); err != nil {
		t.Fatal(err)
	}
	defer s.ConfigureCrewReview("")
	for _, mutate := range []func(*crewReview){
		func(v *crewReview) { v.QC = qb }, func(v *crewReview) { v.Decider = worker.SubjectID }, func(v *crewReview) { v.Version = b.VersionID },
		func(v *crewReview) { v.Project = newID() }, func(v *crewReview) { v.Expires = 1 }, func(v *crewReview) { v.Recorder = worker.SubjectID },
	} {
		v := proof
		mutate(&v)
		first.Submission.ReviewProof = sign(v)
		call(owner, first, ErrForbidden)
	}
	first.Submission.ReviewProof = sign(proof)
	setRole("reader")
	call(owner, first, ErrForbidden)
	setRole("editor")
	receipt := call(owner, first, nil)
	sel := receipt.Selection
	if sel == nil || sel.File != a || sel.QC != qa || sel.Revision != rev || sel.Reply != proof.Reply || sel.Origin != "verified_reply" || sel.Decider != decider || sel.Recorder != owner.SubjectID {
		t.Fatal(sel)
	}
	readerStatus, e := s.CrewTask(ctx, worker, CrewRequest{Action: "status", TaskID: base.TaskID, ProjectID: project, LeaseToken: token})
	if e != nil {
		t.Fatal(e)
	}
	readerJSON, e := json.Marshal(readerStatus)
	if e != nil || strings.Contains(string(readerJSON), "response-a") || strings.Contains(string(readerJSON), decider) {
		t.Fatal("worker received private approval metadata")
	}
	call(human, pick(cb, ""), ErrConflict)
	call(human, pick(cb, ca), ErrConflict)
	duplicate := pick(cb, first.Event)
	v := proof
	v.Event = duplicate.Event
	v.Previous = first.Event
	v.Candidate = cb
	v.QC = qb
	v.File = b.FileID
	v.Version = b.VersionID
	duplicate.Submission.ReviewProof = sign(v)
	call(owner, duplicate, ErrConflict)
	// Model a pre-upgrade task row with only selected_event_id. The immutable
	// decision event remains the source of the compare-and-swap token.
	if _, err = s.db.Exec(ctx, "UPDATE studio.project_crew_tasks SET state=state-'selection'-'selection_event_id' WHERE organization_id=$1 AND project_id=$2 AND task_id=$3", owner.OrganizationID, project, base.TaskID); err != nil {
		t.Fatal(err)
	}
	legacy, e := s.CrewTask(ctx, owner, CrewRequest{ProjectID: project, TaskID: base.TaskID, Action: "status"})
	if e != nil || legacy.(map[string]any)["state"].(CrewState).SelectionEvent != first.Event {
		t.Fatal("missing legacy pointer", e)
	}
	// Two writers read the same prior decision. Only one may replace it.
	done := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.CrewTask(ctx, human, pick(cb, first.Event)); done <- err }()
	}
	x, y := <-done, <-done
	if !((x == nil && errors.Is(y, ErrConflict)) || (y == nil && errors.Is(x, ErrConflict))) {
		t.Fatalf("concurrent changes: %v / %v", x, y)
	}
	replay := call(owner, first, nil)
	if replay.Selection == nil || replay.Selection.Event != first.Event {
		t.Fatal("lost original decision")
	}
	status, err := s.CrewTask(ctx, owner, CrewRequest{ProjectID: project, TaskID: base.TaskID, Action: "status"})
	if err != nil {
		t.Fatal(err)
	}
	st := status.(map[string]any)["state"].(CrewState)
	if st.Selection == nil || st.Selection.Previous != first.Event || st.Selection.File != b || st.Selected != cb || st.QC != qb || st.SelectionEvent == first.Event {
		t.Fatal(st.Selection)
	}
	if st.Selection.Origin != "human_interactive" || st.Selection.Decider != owner.SubjectID {
		t.Fatal("lost interactive origin")
	}
	raw, err := json.Marshal(status)
	if err != nil || strings.Contains(string(raw), "review_proof") {
		t.Fatal("leaked proof")
	}
	var count int
	if err = s.db.QueryRow(ctx, "SELECT count(*) FROM studio.project_crew_events WHERE organization_id=$1 AND project_id=$2 AND task_id=$3 AND action='select'", owner.OrganizationID, project, base.TaskID).Scan(&count); err != nil || count != 2 {
		t.Fatal(err, count)
	}
	return pick(old, st.SelectionEvent)
}
