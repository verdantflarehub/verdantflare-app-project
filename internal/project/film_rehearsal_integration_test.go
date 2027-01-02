//go:build integration

package project

import (
	"strings"
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

// HTTP and MCP use the real revision and prepared commits. Only the image
// metadata and content transport are fixtures. No media service is called.
func TestFilmProofHTTP(t *testing.T) {
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	ctx := t.Context()
	db := testdb.New(t)
	if err := migrations.ApplyFresh(ctx, db, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.ActivateFresh(ctx, db); err != nil {
		t.Fatal(err)
	}
	content := &entryArtifact{integrationArtifact: &integrationArtifact{versions: map[ContentRef]ContentVersion{}, bytes: map[ContentRef][]byte{}}}
	store, err := coordination.NewStore(db, "project", 1, AuthorizeReservation)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewService(ctx, db, content, integrationAssets{}, &coordination.Engine{Store: store, Peers: map[string]coordination.Peer{"world": &integrationPeer{}}})
	if err != nil {
		t.Fatal(err)
	}
	w := newEntryWire(t, s)
	p := Principal{OrganizationID: newID(), SubjectID: newID(), RequestID: newID()}
	call := func(tool string, in, out any, status int) {
		t.Helper()
		p.RequestID = newID()
		got, err := w.call(p, "project."+tool, in, tool != "production_resolve", out)
		if got != status || err != nil {
			t.Fatalf("%s: got %d want %d: %v", tool, got, status, err)
		}
	}
	var project Result
	call("create", CreateRequest{CommitID: newID(), Name: "Receipt", Category: "creative_video", EntryPath: "brief.md", EntryText: "# Handoff"}, &project, 200)
	writes := content.writeCount()
	var guide struct{ Role, Ref string }
	call("skill_guide", filmQuery{Project: project.ProjectID, Revision: project.RevisionID, Method: "crew.shot.reach", Problem: "核对交接首尾动作"}, &guide, 200)
	shot := filmShot{Schema: "vf.shot.nature/1", ShotID: "S01", Intent: "接稳后松手", Composition: "两人的手和钥匙同框。", Movement: "固定机位。", Beats: []filmBeat{{"B1", 0, 48, "她递出钥匙。"}, {"B2", 48, 144, "对方握稳后她才松手。"}}, Decisions: []filmDecision{{Role: guide.Role, Ref: guide.Ref, Field: "beats", Beat: "B2", Reason: "核对先接稳后松手"}}}
	op := filmApply{Project: project.ProjectID, Expected: project.RevisionID, Operation: newID(), Action: "rehearse", Reason: "核对预定动作", Shot: &shot}
	var rehearsal struct {
		Receipt string `json:"rehearsal_receipt"`
		Prompt  string `json:"prompt_preview"`
	}
	call("production_apply", op, &rehearsal, 200)
	if rehearsal.Receipt == "" || !strings.Contains(rehearsal.Prompt, shot.Beats[1].Action) || strings.Contains(rehearsal.Prompt, shot.Intent) {
		t.Fatal("invalid rehearsal")
	}
	op.Action, op.Operation, op.Reason = "draft", newID(), "补首图"
	_, fixture, _ := filmExample(t)
	shot.Frame, shot.Check = fixture.Shot.Frame, fixture.Shot.Check
	f := shot.Frame
	content.versions[f.Ref] = ContentVersion{ContentRef: f.Ref, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, MIME: "image/png", SHA256: f.Hash, Size: 64, Source: Source{ProjectID: op.Project, Kind: "task_output", ServiceID: "image", RunID: f.Image}}
	call("production_apply", op, nil, 400)
	shot.Frame.Artifact = "vfa1_" + f.Ref.VersionID
	shot.Frame.Ref = ContentRef{}
	shot.Frame.Import = ""
	call("production_apply", op, nil, 409)
	op.Receipt = rehearsal.Receipt
	shot.Beats[1].Action = "她先松手，钥匙落地。"
	call("production_apply", op, nil, 409)
	shot.Beats[1].Action = "对方握稳后她才松手。"
	shot.Beats[0].End, shot.Beats[1].Start = 49, 49
	call("production_apply", op, nil, 409)
	shot.Beats[0].End, shot.Beats[1].Start = 48, 48
	if writes != content.writeCount() {
		t.Fatal("wrote rejected draft")
	}
	var draft filmResult
	call("production_apply", op, &draft, 200)
	if draft.State == nil || draft.State.Shot.Frame.Artifact != "vfa1_"+f.Ref.VersionID || draft.State.Shot.Frame.Ref.Valid() || draft.State.Phase != "preview" || strings.Contains(filmJSON(draft), op.Receipt) {
		t.Fatal("bad public preview")
	}
	saved, err := s.Open(ctx, p, op.Project, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	foundShot := false
	for _, file := range saved.Manifest.Files {
		if file.Path == "Production/"+shot.ShotID+"/"+op.Operation+"/Shot.yaml" {
			foundShot = true
			data, err := content.Read(ctx, p, file.Content, Access{}, 1<<20)
			if err != nil || string(data) != filmJSON(draft.State.Shot) || !strings.Contains(string(data), shot.Beats[1].Action) || strings.Contains(string(data), op.Receipt) {
				t.Fatal("wrong saved shot", err)
			}
		}
	}
	if !foundShot {
		t.Fatal("no Shot.yaml")
	}
	// A project-level task reference cannot act as a shot receipt. The same
	// rule applies when an older client sends the entire manifest back.
	checkProgress := func(phase, revision, attempt string) {
		t.Helper()
		before := content.writeCount()
		runs := []RunRef{{ServiceID: "image", RunID: f.Image}, {ServiceID: "video", RunID: "vec-20270102000100-9999"}}
		change := CommitRequest{ProjectID: op.Project, ExpectedRevisionID: revision, CommitID: newID(), Changes: &Changes{RunRefs: &runs}}
		call("commit", change, nil, 409)
		var head OpenResult
		call("open", filmRead{Project: op.Project}, &head, 200)
		if head.HeadRevisionID != revision || head.ProductionPhase != phase {
			t.Fatal("ordinary commit displaced", phase)
		}
		head.Manifest.RunRefs = runs
		call("commit", CommitRequest{ProjectID: op.Project, ExpectedRevisionID: revision, CommitID: newID(), Manifest: &head.Manifest}, nil, 409)
		var progress filmResult
		call("production_read", filmRead{Project: op.Project}, &progress, 200)
		if progress.Revision != revision || progress.State == nil || progress.State.Phase != phase || progress.State.Attempt != attempt || content.writeCount() != before {
			t.Fatal("lost or rewrote formal shoot", phase)
		}
	}
	checkProgress("preview", draft.Revision, "")
	writes = content.writeCount()
	var replay filmResult
	call("production_apply", op, &replay, 200)
	if replay.Revision != draft.Revision || writes != content.writeCount() {
		t.Fatal("draft replay wrote twice")
	}
	changed := op
	changed.Receipt = ""
	call("production_apply", changed, nil, 409)
	changed.Operation = newID()
	changed.Expected = draft.Revision
	changed.Parent = draft.State.Draft
	changed.Receipt = op.Receipt
	call("production_apply", changed, nil, 403)
	approval := filmApply{Project: op.Project, Expected: draft.Revision, Operation: newID(), Action: "approve", Reason: "确认已核动作", Hash: draft.State.Digest}
	// Keep the visible preview and approval arguments unchanged. Alter only
	// the separately stored rehearsal digest in the disposable database.
	setProof := func(hash string) {
		t.Helper()
		tag, err := db.Exec(ctx, "UPDATE studio.project_commits SET plan=jsonb_set(plan,'{film_rehearsal}',to_jsonb($1::text)) WHERE organization_id=$2 AND project_id=$3 AND commit_id=$4", hash, p.OrganizationID, op.Project, op.Operation)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("fixture", err)
		}
	}
	setProof(strings.Repeat("0", 64))
	call("production_apply", approval, nil, 409)
	if content.writeCount() != writes {
		t.Fatal("wrote rejected approval")
	}
	setProof(receiptHash(op.Receipt))
	var approved filmResult
	call("production_apply", approval, &approved, 200)
	if approved.State == nil || approved.State.Phase != "approved" {
		t.Fatal("approval failed")
	}
	checkProgress("approved", approved.Revision, approval.Operation)
	resolve := filmResolve{Project: op.Project, Attempt: approval.Operation}
	var resolved filmResult
	call("production_resolve", resolve, &resolved, 200)
	if resolved.State == nil || resolved.State.Digest != draft.State.Digest || resolved.State.Request["prompt"] != "<Picture 1> "+rehearsal.Prompt {
		t.Fatal("wrong approved text")
	}
	writes = content.writeCount()
	call("production_apply", approval, &replay, 200)
	if replay.Revision != approved.Revision || writes != content.writeCount() {
		t.Fatal("approval replay wrote twice")
	}
	// Fault injection in the disposable test database only. Keep the old
	// approval digest and method claims intact while changing the action.
	setAction := func(action string) {
		t.Helper()
		tag, err := db.Exec(ctx, "UPDATE studio.project_commits SET plan=jsonb_set(plan,'{film,shot,beats,1,action}',to_jsonb($1::text)) WHERE organization_id=$2 AND project_id=$3 AND commit_id=$4", action, p.OrganizationID, op.Project, approval.Operation)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("fixture", err)
		}
	}
	setAction("changed")
	call("production_resolve", resolve, nil, 409)
	call("production_read", filmRead{Project: op.Project}, &replay, 200)
	if replay.Revision != approved.Revision || content.writeCount() != writes {
		t.Fatal("read or refused resolve changed current revision")
	}
	setAction(shot.Beats[1].Action)
	call("production_resolve", resolve, &resolved, 200)
	event := filmEvent{Project: op.Project, Attempt: approval.Operation, Operation: newID(), Phase: "submitted", Task: "vec-20270102000100-1234"}
	if _, err := s.filmReport(ctx, p, event); err != nil {
		t.Fatal(err)
	}
	call("production_read", filmRead{Project: op.Project}, &replay, 200)
	checkProgress("submitted", replay.Revision, approval.Operation)
	media := ContentRef{newID(), newID(), newID()}
	event.Operation, event.Phase, event.Media, event.Hash = newID(), "archived", &media, strings.Repeat("b", 64)
	content.versions[media] = ContentVersion{ContentRef: media, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, MIME: "video/mp4", SHA256: event.Hash, Size: 256, Source: Source{ProjectID: op.Project, Kind: "task_output", ServiceID: "video", RunID: event.Task}}
	if _, err := s.filmReport(ctx, p, event); err != nil {
		t.Fatal(err)
	}
	var final OpenResult
	call("open", filmRead{Project: op.Project}, &final, 200)
	if final.ProductionPhase != "archived" || len(final.Manifest.RunRefs) != 1 || final.Manifest.RunRefs[0].RunID != event.Task {
		t.Fatal("only the accepted task should be archived")
	}
}

// Ordinary task references remain writable before a film starts, and on dramas.
func TestFilmPlanAndOrdinaryCommits(t *testing.T) {
	fixture, _, _, restart := setupPublicationIntegration(t)
	w := newEntryWire(t, restart())
	p := fixture.principal
	call := func(tool string, args, out any, want int) {
		t.Helper()
		p.RequestID = newID()
		if got, err := w.call(p, "project."+tool, args, true, out); got != want || err != nil {
			t.Fatalf("%s: got %d want %d: %v", tool, got, want, err)
		}
	}
	for _, category := range []string{"ai_short_drama", "creative_video"} {
		var base, saved Result
		call("create", CreateRequest{CommitID: newID(), Name: "海岸", Category: category, EntryPath: "brief.md", EntryText: "清晨"}, &base, 200)
		req := CommitRequest{ProjectID: base.ProjectID, ExpectedRevisionID: base.RevisionID, CommitID: newID(), Changes: &Changes{RunRefs: &[]RunRef{{ServiceID: "image", RunID: "imgtask-123"}}}}
		call("commit", req, &saved, 200)
		if len(saved.Manifest.RunRefs) != 1 || saved.RevisionID == base.RevisionID {
			t.Fatal("lost task reference", category)
		}
		if category == "ai_short_drama" {
			continue
		}
		op := filmApply{Project: base.ProjectID, Expected: saved.RevisionID, Operation: newID(), Action: "sequence", Reason: "确认镜序", Sequence: &filmSequence{Script: "潮汐", Preparation: "海岸", Shots: []filmBoard{{"A", "潮起", 120}, {"B", "潮落", 120}}}}
		var planned filmResult
		call("production_apply", op, &planned, 200)
		var replay Result
		call("commit", req, &replay, 200)
		if replay.RevisionID != saved.RevisionID {
			t.Fatal("lost prior commit receipt")
		}
		change := req
		change.ExpectedRevisionID, change.CommitID = planned.Revision, newID()
		change.Changes = &Changes{RunRefs: &[]RunRef{}}
		call("commit", change, nil, 409)
		var current filmResult
		call("production_read", filmRead{Project: base.ProjectID}, &current, 200)
		if current.Revision != planned.Revision || current.State == nil || current.State.Phase != "planned" {
			t.Fatal("plan no longer current")
		}
	}
}
