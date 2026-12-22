//go:build integration

package project

import (
	"testing"

	"github.com/verdantflarehub/verdantflare-app-project/internal/coordination"
	"github.com/verdantflarehub/verdantflare-app-project/internal/testdb"
	"github.com/verdantflarehub/verdantflare-app-project/migrations"
)

// Exercise strict JSON decoding, a real Project revision and MCP receipts.
// No image, video, provider credentials or production server are needed.
func TestFilmPaperMCP(t *testing.T) {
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
	call := func(tool string, args, out any) {
		t.Helper()
		p.RequestID = newID()
		if status, e := w.call(p, "project."+tool, args, true, out); status != 200 || e != nil {
			t.Fatalf("%s: %d %v", tool, status, e)
		}
	}
	var c Result
	call("create", CreateRequest{CommitID: newID(), Name: "Paper", Category: "creative_video", EntryPath: "brief.md", EntryText: "# A wave"}, &c)
	writes := content.writeCount()
	input := map[string]any{"project_id": c.ProjectID, "revision": c.RevisionID, "stage": "plan", "problem": "从近处的叶脉拉远，最后才发现整片森林。"}
	var plan struct {
		Tasks []filmSuggestion `json:"tasks"`
	}
	call("skill_guide", input, &plan)
	if len(plan.Tasks) != 3 || plan.Tasks[0].Role != "crew-storyboard" || plan.Tasks[1].Role != "crew-movement" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	input["stage"] = "shoot"
	input["problem"] = "首尾能否连续完成？"
	var guide struct {
		Role, Ref string
		Method    filmMethod
	}
	call("skill_guide", input, &guide)
	if guide.Method.ID != "crew.shot.reach" || guide.Ref == "" {
		t.Fatal("no signed method")
	}
	var result struct {
		Phase   string
		Used    []filmUsage
		Shot    filmShot
		Planned int `json:"planned_frames"`
	}
	shot := filmShot{Schema: "vf.shot.nature/1", ShotID: "S01", Duration: 15, Intent: "揭示尺度", Composition: "纹路居中", Movement: "缓慢后拉", Beats: []filmBeat{{"B1", 0, 360, "叶子的边缘逐渐出现。"}}, Decisions: []filmDecision{{Role: guide.Role, Ref: guide.Ref, Field: "beats", Beat: "B1", Reason: "校对连续变化"}}}
	op := filmApply{Project: c.ProjectID, Expected: c.RevisionID, Operation: newID(), Action: "rehearse", Reason: "只排演", Shot: &shot}
	call("production_apply", op, &result)
	if result.Phase != "rehearsal" || result.Planned != 360 || len(result.Used) != 1 || result.Used[0].Beat != "B1" || result.Used[0].Method != guide.Method.ID || result.Shot.Decisions != nil {
		t.Fatal("bad rehearsal receipt")
	}
	var state filmResult
	call("production_read", filmRead{Project: c.ProjectID}, &state)
	if state.State != nil || c.RevisionID != state.Revision || writes != content.writeCount() {
		t.Fatal("rehearsal wrote to production")
	}
	input["revision"] = newID()
	if status, _ := w.call(p, "project.skill_guide", input, true, nil); status != 409 {
		t.Fatalf("stale lookup: %d", status)
	}
	input["revision"] = c.RevisionID
	p.SubjectID = newID()
	if status, _ := w.call(p, "project.skill_guide", input, true, nil); status != 403 && status != 404 {
		t.Fatalf("non-member: %d", status)
	}
}
