package project

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFilmKnowledgeCoverage(t *testing.T) {
	ids := map[string]bool{}
	entries := 0
	for role, rows := range filmIndex.Roles {
		if strings.HasPrefix(role, "crew-") {
			if filmIndex.Handoffs[role] == "" || len(filmIndex.Entries[role]) == 0 {
				t.Fatal("missing handoff", role)
			}
			entries += len(filmIndex.Entries[role])
		}
		for _, m := range rows {
			if m.ID == "" {
				continue
			}
			if ids[m.ID] || roleOf(m.ID) != role || !strings.Contains(m.Source, "/references/methods/") || !strings.Contains(m.Text, "代价与例外：") {
				t.Fatal("bad method", m.ID)
			}
			ids[m.ID] = true
			got, r, ok := filmLookup(filmQuery{Method: m.ID, Problem: "按编号复核"})
			if !ok || got.SHA != m.SHA || r != role {
				t.Fatal("inaccessible", m.ID)
			}
		}
	}
	if len(ids) < 466 || entries < 27 || len(filmIndex.Handoffs) < 22 {
		t.Fatal(len(ids), entries)
	}
	for _, v := range filmTopics {
		if !ids[v.id] {
			t.Fatal("stale route", v.id)
		}
	}
}

func TestFilmBriefWithoutRole(t *testing.T) {
	cases := []struct{ problem, locked, want string }{
		{"沿用原图固定机位，只调整时间分配。", "", "crew.shot.interval"},
		{"雨停后仍要看出它来过，水印和屋檐同时入画。", "", "crew.storyboard.result crew.camera.layers crew.shot.reach"},
		{"先像山峰，最后才认出只是块石头。缓缓拉远，但一拉远就认不出轮廓，如何取舍？", "", "crew.storyboard.reveal crew.movement.pull craft-camera crew.shot.reach"},
		{"反光刺眼，别推近。", "", "crew.lighting.highlight crew.shot.reach"},
		{"不要推近。", "", "crew.shot.reach"},
		{"要不要推近？", "", "crew.movement.push crew.shot.reach"},
		{"要不要推近？", "机位已锁", "crew.shot.reach"},
		{"原样续拍，保留原来的倒影和拉远。", "", "crew.shot.reach"},
		{"固定机位，高光和材质难以兼顾，如何取舍？", "", "crew.lighting.highlight craft-lighting crew.shot.reach"},
		{"被拒后还在争取，低头又像认输，如何取舍？", "", "crew.acting.reply craft-acting crew.shot.reach"},
		{"画面毛躁，没有电影感。", "", "crew.shot.reach"},
		{"只查进度。", "", ""},
	}
	for _, c := range cases {
		var got []string
		for _, item := range filmPlanFor(filmQuery{Problem: c.problem, Stage: "plan", Locked: c.locked}) {
			if item.Method != "" {
				got = append(got, item.Method)
			} else {
				got = append(got, item.Role)
			}
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s got %v want %s", c.problem, got, c.want)
		}
	}
	for _, q := range []filmQuery{
		{Problem: "不要推近", Stage: "board"}, {Problem: "没有电影感", Stage: "consult"},
		{Problem: "镜头是什么", Method: "crew.movement.push", Locked: "固定机位"},
		{Problem: "虚构方法", Method: "crew.shot.absent"}, {Problem: "xyzabc", Stage: "shoot"},
	} {
		if _, _, ok := filmLookup(q); ok {
			t.Errorf("should abstain: %+v", q)
		}
	}
}

func TestFilmDurationExecutionAndRehearsal(t *testing.T) {
	p, r, m := filmExample(t)
	s := r.Shot
	s.Duration = 15
	s.Beats[1].End = 360
	s.Decisions = s.Decisions[1:2]
	r.Receipt = testFilmReceipt(t, p, r)
	st, e := makeFilm(p, "test", r, nil)
	if e != nil || st.Request["duration_seconds"] != 15 || len(st.Used) != 1 {
		t.Fatal("valid single-role draft", e)
	}
	d := newFilmDocument(st, m)
	if objectOf(listOf(objectOf(d["creative_video"])["shots"])[0])["planned_frames"] != 360 {
		t.Fatal("planned frames")
	}
	s.Decisions[0].Beat = "B1"
	d2 := s.Decisions[0]
	d2.Beat = "B2"
	s.Decisions = append(s.Decisions, d2)
	r.Receipt = testFilmReceipt(t, p, r)
	if _, e = makeFilm(p, "test", r, nil); e != nil {
		t.Fatal("same role, different beats", e)
	}
	for _, mutate := range []func(*filmApply){
		func(op *filmApply) { op.Shot.Decisions[1].Beat = "B1" },
		func(op *filmApply) { op.Shot.Decisions[1].Beat = "B3" },
		func(op *filmApply) { op.Shot.Decisions[1].Field = "intent" },
		func(op *filmApply) { op.Shot.Duration = 16 },
		func(op *filmApply) { op.Shot.Duration = 6 },
		func(op *filmApply) { op.Shot.Beats[1].Start++ },
		func(op *filmApply) { op.Shot.Check = nil },
		func(op *filmApply) { op.Shot.Check.Compatible = false },
		func(op *filmApply) { op.Shot.Movement = "固定机位同时推近。" },
		func(op *filmApply) { op.Expected = newID() },
	} {
		var changed filmApply
		data, _ := json.Marshal(r)
		if e = json.Unmarshal(data, &changed); e != nil {
			t.Fatal(e)
		}
		mutate(&changed)
		if _, e = makeFilm(p, "test", changed, nil); e == nil {
			t.Fatal("unexpected pass")
		}
	}
	_, all, _ := filmExample(t)
	all.Receipt = testFilmReceipt(t, p, all)
	all.Shot.Check.Compatible = false
	if _, e = makeFilm(p, "test", all, nil); !errors.Is(e, ErrNotReady) {
		t.Fatal("all roles cannot waive the start check")
	}
	r.Action = "rehearse"
	r.Receipt = ""
	if _, e = rehearseFilm(p, "test", r); e == nil {
		t.Fatal("accepted live frame in a rehearsal")
	}
	s.Frame = filmFrame{}
	s.Check = nil
	result, e := rehearseFilm(p, "test", r)
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(result)
	for _, unwanted := range []string{"input_digest", "image_task_id", "attempt", "approval", "ref\"", "decisions", "idempotency_key"} {
		if strings.Contains(string(encoded), unwanted) {
			t.Error("leaked submission data", unwanted)
		}
	}
	if _, e = makeFilm(p, "test", r, nil); e == nil {
		t.Fatal("accepted rehearsal as preview")
	}
}
