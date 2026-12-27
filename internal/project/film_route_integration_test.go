//go:build integration

package project

import (
	"strings"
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
	// Consult the pinned source through MCP. Only the caller's selected
	// decisions are used. Neither reading nor rehearsal may change the draft.
	var decisions []filmDecision
	for _, read := range [][4]string{
		{"director-film", "story", "怎么按场次目标审稿", "按场次目标"},
		{"director-film", "review", "返修时如何落实创作者的修改要求", "不得用旧方案"},
		{"director-film", "shoot", "双人同框的正式拍摄怎么审", "未过审不得投送视频"},
		{"crew-shot", "shoot", "转头或抬眼要正式关键帧吗", "未过审不得投送视频"},
		{"crew-lighting", "frame", "商品试光与真实颜色", "实物色样"},
		{"craft-acting", "consult", "人物目标与行动手段有冲突，如何取舍", "阻力与代价"},
	} {
		var found struct {
			Role, Ref, Version string
			Method             filmMethod
		}
		q := filmQuery{Project: c.ProjectID, Revision: c.RevisionID, Role: read[0], Stage: read[1], Problem: read[2]}
		call("skill_guide", q, &found)
		if found.Version != filmIndex.Version || found.Ref == "" || found.Role != q.Role || found.Method.ID != "" || !strings.Contains(found.Method.Text, read[3]) {
			t.Fatalf("missing judgment for %s: %s", q.Role, found.Method.Title)
		}
		if q.Role == "crew-shot" {
			decisions = append(decisions, filmDecision{Role: q.Role, Ref: found.Ref, Field: "beats", Beat: "B1", Reason: "核对本镜是否触发关键帧前置条件"})
		}
	}
	var enriched struct {
		Ref    string
		Method filmMethod
		Detail map[string]string
	}
	call("skill_guide", filmQuery{Project: c.ProjectID, Revision: c.RevisionID, Stage: "shoot", Method: guide.Method.ID, Problem: "请查工作流"}, &enriched)
	if enriched.Ref != guide.Ref || enriched.Method != guide.Method || enriched.Detail["source"] != guide.Method.Source || enriched.Detail["section"] != "2. 工作流" {
		t.Fatal("lost original citation")
	}
	op.Operation = newID()
	shot.Decisions = append(shot.Decisions, decisions...)
	call("production_apply", op, &result)
	if len(result.Used) != 2 || result.Used[1].Method != "" || result.Used[1].Source != "skills/verdantflare-crew-shot/SKILL.md" || result.Used[1].Reason != decisions[0].Reason {
		t.Fatal("adoption did not match selection")
	}
	// The same paragraph occurs in several Set entrypoints. The reply
	// and the rehearsal receipt must both identify the selected one.
	var excerpt struct {
		Ref    string
		Method filmMethod
		Entry  filmEntry
	}
	call("skill_guide", filmQuery{Project: c.ProjectID, Revision: c.RevisionID, Role: "crew-set", Stage: "frame", Problem: "查入口 02：沿同一空间基准，交一处位置关系与复测办法"}, &excerpt)
	if excerpt.Ref == "" || excerpt.Method.ID != "" || excerpt.Entry.Source != excerpt.Method.Source || !strings.HasSuffix(excerpt.Method.Source, "/02.blindspot-and-look.entrypoint.md") {
		t.Fatal("wrong source for repeated excerpt")
	}
	shot.Decisions[1] = filmDecision{Role: "crew-set", Ref: excerpt.Ref, Field: "composition", Reason: "复核遮挡位置关系"}
	op.Operation = newID()
	result.Used = nil
	call("production_apply", op, &result)
	if len(result.Used) != 2 || result.Used[1].Source != excerpt.Method.Source || result.Used[1].Method != "" {
		t.Fatal("lost excerpt source during rehearsal")
	}
	// Ask without a role or number and follow the returned stages and
	// references. A keyframe decision uses the second board entrypoint.
	for _, tc := range [][3]string{
		{"草图仅供验收，哪张可以当作首帧？", "crew.storyboard.frameuse", "/02.keyframe.entrypoint.md"},
		{"选用 MagiMotion 真人阶段，换位后怎么对应服装？", "crew.magimotion.binding", "/02.live.entrypoint.md"},
	} {
		q := filmQuery{Project: c.ProjectID, Revision: c.RevisionID, Stage: "plan", Problem: tc[0]}
		plan.Tasks = nil
		call("skill_guide", q, &plan)
		if len(plan.Tasks) == 0 || plan.Tasks[0].Routine {
			t.Fatal("missing assignment", tc[1])
		}
		pick := plan.Tasks[0]
		q.Role, q.Stage, q.Method = pick.Role, pick.Stage, pick.Method
		var selected struct {
			Ref    string
			Method filmMethod
			Entry  filmEntry
		}
		call("skill_guide", q, &selected)
		if selected.Ref == "" || selected.Method.ID != tc[1] || !strings.HasSuffix(selected.Entry.Source, tc[2]) {
			t.Fatalf("wrong assigned card %s %s", selected.Method.ID, selected.Entry.Source)
		}
		shot.Decisions[1] = filmDecision{Role: q.Role, Ref: selected.Ref, Field: pick.Field, Reason: "确认排演可引用该项判断"}
		result.Used = nil
		op.Operation = newID()
		call("production_apply", op, &result)
		if len(result.Used) != 2 || result.Used[1].Method != tc[1] || result.Used[1].Source != selected.Method.Source || result.Used[1].Position != pick.Field {
			t.Fatal("plan did not reach the selected rehearsal position", tc[1])
		}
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
