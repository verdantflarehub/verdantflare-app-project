package project

import (
	"encoding/json"
	"errors"
	"path"
	"strings"
	"testing"
)

func guideAnswer(t *testing.T, q filmQuery) map[string]any {
	t.Helper()
	out, err := filmAnswer(Principal{}, q, "offline")
	if err != nil {
		t.Fatal(err)
	}
	return out.(map[string]any)
}

func TestFilmPilotEntries(t *testing.T) {
	regular, dedicated := 0, 0
	for role, rows := range filmIndex.Roles {
		for _, m := range rows {
			if !filmPilot(role) || m.ID == "" {
				if m.Retrieval != nil {
					t.Fatal("unexpected pilot", role, m.ID)
				}
				continue
			}
			h := m.Retrieval
			if h == nil || h.Entry == "" {
				t.Fatal("missing entry", m.ID)
			}
			q := filmQuery{Problem: "搭景，查断点，按编号复核", Role: role, Method: m.ID}
			if h.Stage != nil {
				q.Stage = stageForCrew(role)
			}
			out := guideAnswer(t, q)
			entry, ok := out["entry"].(filmEntry)
			if !ok || path.Base(entry.Source) != h.Entry || entry.Text == "" || out["method"].(filmMethod).ID != m.ID {
				t.Fatal("entry drift", m.ID, out)
			}
			raw, err := json.Marshal(out)
			if err != nil || strings.Contains(string(raw), "retrieval") || strings.Contains(string(raw), "\"aliases\"") {
				t.Fatal("exposed search data", m.ID)
			}
			if h.Stage == nil {
				dedicated++
				if role != "crew-set" || out["dedicated"] != true || out["ref"] != nil || out["handoff"] != nil || !(strings.HasPrefix(h.Entry, "03.") || strings.HasPrefix(h.Entry, "04.")) {
					t.Fatal(m.ID)
				}
				q.Stage = "frame"
				for _, pick := range filmPlanFor(filmQuery{Stage: "plan", Problem: m.Title}) {
					if pick.Method == m.ID {
						t.Fatal("dedicated auto dispatch", m.ID)
					}
				}
			} else {
				regular++
				if out["ref"] == nil || out["handoff"] == nil || *h.Stage != q.Stage {
					t.Fatal(m.ID)
				}
				q.Stage = "shoot"
			}
			if v := guideAnswer(t, q); v["matched"] != false || v["ref"] != nil {
				t.Fatal("wrong stage", m.ID)
			}
		}
	}
	if regular != 157 || dedicated != 7 {
		t.Fatal(regular, dedicated)
	}
}

func TestFilmPilotPlanReadback(t *testing.T) {
	for _, c := range []struct{ problem, method, entry string }{
		{"她仍很紧张，别让嘴唇绷得那么紧。", "crew.acting.nervousness", "01."},
		{"她转头时灯没动，哪一侧脸该从亮处转到暗处？", "crew.lighting.turn", "01."},
		{"反过来拍会多看到一面墙，哪部分还没有实景依据？", "crew.set.reverse", "02."},
		{"拍了三条，按条次记清楚每次开头和结尾右手在哪，先不要选片。", "crew.continuity.state", "02."},
		{"跑过柱子后箭头指到了旁边的选手，字幕标记该跟谁？", "crew.videoedit.pointer", "01."},
	} {
		q := filmQuery{Problem: c.problem, Stage: "plan"}
		picks := guideAnswer(t, q)["tasks"].([]filmSuggestion)
		if len(picks) != 2 || picks[0].Method != c.method || picks[0].Routine || !picks[1].Routine || picks[1].Method != "crew.shot.reach" {
			t.Errorf("%s: %+v", c.problem, picks)
			continue
		}
		q.Stage = picks[0].Stage
		for _, mode := range []string{"stage", "role", "number"} {
			if mode == "role" {
				q.Role = picks[0].Role
			}
			if mode == "number" {
				q.Method = c.method
			}
			v := guideAnswer(t, q)
			if v["matched"] != true || v["method"].(filmMethod).ID != c.method || !strings.HasPrefix(path.Base(v["entry"].(filmEntry).Source), c.entry) {
				t.Errorf("%s %s: %v", mode, c.method, v)
			}
		}
	}
	if picks := filmPlanFor(filmQuery{Stage: "plan", Problem: "一镜到底。"}); len(picks) != 1 || picks[0].Routine {
		t.Fatal("explicit reach is not routine", picks)
	}
}

func TestFilmPilotBoundaries(t *testing.T) {
	for _, c := range []struct{ problem, locked, method string }{
		{"原样续拍，保留高光。", "", "crew.lighting.highlight"},
		{"不要高光，换成柔光。", "", "crew.lighting.highlight"},
		{"高光已解决，只看台词。", "", "crew.lighting.highlight"},
		{"他说“高光过曝”，照录原话。", "", "crew.lighting.highlight"},
		{"只查进度，动作重复。", "", "crew.continuity.phase"},
		{"反过来拍看看布局。", "反过来拍已确定", "crew.set.reverse"},
		{"画面白成一片。", "高光已定", "crew.lighting.highlight"},
		{"调灯，保住亮部纹理。", "crew.lighting.highlight", "crew.lighting.highlight"},
		{"只是气氛紧张。", "", "crew.acting.nervousness"},
		{"固定字幕箭头指错。", "", "crew.videoedit.pointer"},
		{"编舞重复动作重复。", "", "crew.continuity.phase"},
	} {
		q := filmQuery{Problem: c.problem, Locked: c.locked, Stage: "plan"}
		for _, v := range filmPlanFor(q) {
			if v.Method == c.method {
				t.Errorf("suggested excluded %s: %s", v.Method, c.problem)
			}
		}
		q.Role = roleOf(c.method)
		q.Stage = stageForCrew(q.Role)
		for _, id := range []string{"", c.method} {
			q.Method = id
			if v := guideAnswer(t, q); v["matched"] == true && v["method"].(filmMethod).ID == c.method {
				t.Errorf("accepted %s: %s", c.method, c.problem)
			}
		}
	}
	for _, q := range []filmQuery{
		{Role: "crew-lighting", Problem: "没有别的事。"},
		{Role: "crew-acting", Problem: "只看进度"},
		{Role: "crew-set", Problem: "缺背面", Stage: "board"},
		{Role: "crew-set", Problem: "查场景", Method: "crew.acting.joy"},
		{Role: "crew-videoedit", Problem: "场记已经确认，按原样", Method: "crew.videoedit.missing"},
		{Role: "crew-acting", Problem: "表演节拍，只有岗位说明", Stage: "consult"},
	} {
		if v := guideAnswer(t, q); v["matched"] != false || v["ref"] != nil {
			t.Errorf("unexpected match %+v", q)
		}
	}
	for _, c := range []struct{ problem, id string }{
		{"固定字幕不动，另一个箭头指错。", "crew.videoedit.pointer"},
		{"不要重帧，移动标注要回到原人。", "crew.videoedit.pointer"},
		{"不是气氛紧张，演员很紧张。", "crew.acting.nervousness"},
		{"原来的高光已解决，反打后光线换边。", "crew.lighting.reverse"},
	} {
		q := filmQuery{Problem: c.problem, Role: roleOf(c.id)}
		if m, _, ok := filmLookup(q); !ok || m.ID != c.id {
			t.Errorf("lost independent request %s: %s", c.problem, m.ID)
		}
	}
}

func TestFilmPilotTiesAndDedicatedUsage(t *testing.T) {
	q := filmQuery{Problem: "表演是喜悦还是悲伤", Role: "crew-acting"}
	if v := guideAnswer(t, q); v["matched"] != false || v["ref"] != nil {
		t.Fatal("ambiguous methods")
	}
	q.Stage = "plan"
	q.Role = ""
	first := filmPlanFor(q)
	if len(first) != 3 || first[0].Method == first[1].Method {
		t.Fatal(first)
	}
	for i := 0; i < 5; i++ {
		got := filmPlanFor(q)
		if len(got) != len(first) || got[0] != first[0] || got[1] != first[1] {
			t.Fatal("unstable options")
		}
	}
	p, req, _ := filmExample(t)
	m, _ := filmCard("crew.set.holdout")
	req.Shot.Decisions = append(req.Shot.Decisions, filmDecision{Role: "crew-set", Ref: filmMAC("test", p, req.Project, req.Expected, "crew-set", m.SHA), Field: "composition", Reason: "仅用于引用隔离检查"})
	if _, e := usageFor("test", p, req); !errors.Is(e, ErrForbidden) {
		t.Fatal("dedicated method reached single shot", e)
	}
}

func TestFilmPilotLabelsAndConstraints(t *testing.T) {
	for role, rows := range filmIndex.Roles {
		for _, m := range rows {
			h := m.Retrieval
			if h == nil || h.Stage == nil {
				continue
			}
			if len(h.Aliases) == 0 {
				t.Fatal("missing aliases", m.ID)
			}
			for _, s := range append([]string{m.Title}, h.Aliases...) {
				q := filmQuery{Problem: s, Role: role}
				if got, _, ok := filmLookup(q); !ok || got.ID != m.ID {
					t.Errorf("label %s expected %s got %s", s, m.ID, got.ID)
				}
				for _, constraint := range []filmQuery{
					{Problem: "只按原话抄下来“" + s + "”"},
					{Problem: s, Locked: s},
					{Problem: "不要" + s},
				} {
					constraint.Stage = "plan"
					if v := filmPlanFor(constraint); len(v) != 0 {
						t.Errorf("constraint generated tasks %s: %+v", constraint.Problem, v)
					}
					constraint.Stage = ""
					if _, _, ok := filmLookup(constraint); ok {
						t.Errorf("constraint selected a method %s", constraint.Problem)
					}
					constraint.Method = m.ID
					if _, _, ok := filmLookup(constraint); ok {
						t.Errorf("constraint accepted an ID %s", m.ID)
					}
				}
			}
		}
	}
	// Preserve an independent instruction and its original stage.
	q := filmQuery{Problem: "只抄写“拉开以后，才发现高光过曝”，另查动作重复。", Stage: "plan"}
	got := filmPlanFor(q)
	if len(got) != 2 || got[0].Method != "crew.continuity.phase" || !got[1].Routine {
		t.Fatal(got)
	}
}

func TestFilmPilotTitleAndReference(t *testing.T) {
	p, req, _ := filmExample(t)
	q := filmQuery{Project: req.Project, Revision: req.Expected, Role: "crew-continuity", Stage: "review"}
	for _, prefix := range []string{"", "不用调灯，", "别调整剪点，"} {
		q.Problem = prefix + "检查这段对应的第一格和最后一格各在哪里。"
		m, _, ok := filmLookup(q)
		if !ok || m.ID != "crew.continuity.range" {
			t.Fatal("lost title evidence", q.Problem, m.ID)
		}
	}
	v, err := filmAnswer(p, q, "test")
	if err != nil {
		t.Fatal(err)
	}
	ref := v.(map[string]any)["ref"].(string)
	req.Shot.Decisions = append(req.Shot.Decisions, filmDecision{Role: q.Role, Ref: ref, Field: "beats", Beat: "B1", Reason: "复核原条次覆盖区间"})
	uses, err := usageFor("test", p, req)
	if err != nil || len(uses) == 0 || uses[len(uses)-1].Method != "crew.continuity.range" {
		t.Fatal(uses, err)
	}
	q.Revision = id(40)
	v, err = filmAnswer(p, q, "test")
	if err != nil {
		t.Fatal(err)
	}
	req.Shot.Decisions[len(req.Shot.Decisions)-1].Ref = v.(map[string]any)["ref"].(string)
	if _, err = usageFor("test", p, req); !errors.Is(err, ErrForbidden) {
		t.Fatal("reference crossed revisions", err)
	}
}
