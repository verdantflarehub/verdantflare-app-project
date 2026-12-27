package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func readFilmGuide(t *testing.T, p Principal, q filmQuery) map[string]any {
	t.Helper()
	v, err := filmAnswer(p, q, "test")
	if err != nil {
		t.Fatal(err)
	}
	return v.(map[string]any)
}

func TestFilmGuidanceSources(t *testing.T) {
	p, req, _ := filmExample(t)
	req.Shot.Decisions = req.Shot.Decisions[1:2:2]
	roles := map[string]bool{}
	for _, g := range filmIndex.Guidance {
		for _, role := range g.Roles {
			roles[role] = true
			stage := g.Stage
			switch stage {
			case "direction":
				stage = "board"
			case "handoff", "check":
				stage = stageForCrew(role)
				if strings.HasPrefix(role, "director-") {
					stage = "review"
				}
				if strings.HasPrefix(role, "craft-") {
					stage = "consult"
				}
				if role == "crew-storyboard" && strings.Contains(g.Source, "/02.") {
					stage = "frame"
				}
			}
			q := filmQuery{Role: role, Stage: stage, Project: req.Project, Revision: req.Expected, Problem: g.Title}
			if stage == "consult" {
				q.Problem += "，如何取舍？"
			}
			answer := readFilmGuide(t, p, q)
			m, _ := answer["method"].(filmMethod)
			if m != g.filmMethod || m.ID != "" || answer["version"] != filmIndex.Version || answer["ref"] != g.reference("test", p, q.Project, q.Revision, role) || answer["detail"] != nil {
				t.Fatalf("%s %s: got %q %s", role, g.Title, m.Title, m.Source)
			}
			if raw, e := json.Marshal(answer); e != nil || len(raw) > 4096 {
				t.Fatalf("%s %s size %d: %v", role, g.Title, len(raw), e)
			}
			d := filmDecision{Ref: answer["ref"].(string), Role: role, Field: "beats", Reason: "复核判断后采用"}
			req.Shot.Decisions = append(req.Shot.Decisions[:1], d)
			uses, e := usageFor("test", p, req)
			if e != nil || len(uses) != 2 || uses[1].Title != g.Title || uses[1].Source != g.Source || uses[1].Hash != g.SHA || uses[1].Method != "" {
				t.Fatal(role, g.Title, e)
			}
		}
	}
	if len(roles) != len(filmIndex.Roles) {
		t.Fatal("missing guidance roles", len(roles))
	}
	g := filmIndex.Guidance[0]
	g.Source = "skills/_shared/other.md"
	if g.valid() {
		t.Fatal("unexpected shared source accepted")
	}
	g = filmIndex.Guidance[0]
	g.Text += "x"
	if g.valid() {
		t.Fatal("incorrect body accepted")
	}
}

func TestFilmReadingPriority(t *testing.T) {
	for _, c := range [][4]string{
		{"director-film", "story", "分场剧本还没备料，导演怎样审稿", "按场次目标审稿与核道具"},
		{"director-film", "story", "高潮决定怎么倒查中段戏", "电影总导演审稿与回交"},
		{"director-drama", "story", "上一集的承诺拖到下集怎么兑现才不会只留悬念", "短剧总导演审稿与回交"},
		{"director-sequence", "board", "这一段如何在混乱中把视点交还给一个人", "混乱中把视点交还给一个人"},
		{"director-film", "board", "粗分镜第一次交付要什么", "粗分镜委托与签收"},
		{"director-film", "frame", "同场代表图何时确认", "前期并行准备与代表图确认"},
		{"crew-acting", "board", "查作品例证：把等待演给对手", "把等待演给对手"},
		{"crew-continuity", "review", "场记验收怎样重找首末格", "场记复核"},
		{"crew-set", "frame", "反打复核如何找露边", "反打复核"},
		{"crew-lighting", "frame", "请读案例：光影单练｜玻璃反射", "光影单练｜玻璃反射"},
		{"crew-lighting", "frame", "查作品例证：光影单练｜镜头眩光", "光影单练｜镜头眩光"},
		{"crew-shot", "shoot", "按拍号核到实际输入", "从拍号核到实际输入"},
		{"craft-camera", "consult", "一转焦就看不清人物，焦点和遮挡怎么取舍？", "转焦有没有丢戏"},
		{"craft-acting", "consult", "听者反应演早了，克制与可读性难以兼顾，如何取舍", "反应从哪一刻开始"},
		{"craft-dialogue", "consult", "必要说明能否删，删掉就不懂动机，怎么取舍", "必要说明能否删"},
		{"craft-lighting", "consult", "面部塑形和实用光源难以兼顾，怎么取舍", "面部塑形与空间改光"},
	} {
		q := filmQuery{Role: c[0], Stage: c[1], Problem: c[2]}
		out := readFilmGuide(t, Principal{}, q)
		m, _ := out["method"].(filmMethod)
		if m.Title != c[3] || m.ID != "" {
			t.Errorf("%s: got %s", q.Problem, m.Title)
		}
		if strings.Contains(m.Source, "/02.") && out["entry"].(filmEntry).Source != m.Source {
			t.Error("wrong delivery", q.Role)
		}
	}
}

func TestFilmDirectorRepair(t *testing.T) {
	for _, problem := range []string{
		"按创作者明确的改片要求返修，如何核对修改与保留项？",
		"补拍时用户只改拍法，原来的表演还要保留，该如何派单？",
		"导演的建议与创作者的修改要求无法兼顾，谁来取舍？",
	} {
		q := filmQuery{Role: "director-film", Stage: "review", Problem: problem, Locked: "人物表情、接绳动作"}
		out := readFilmGuide(t, Principal{}, q)
		m, _ := out["method"].(filmMethod)
		if m.Source != "skills/_shared/director-project-workflow.md" || m.ID != "" ||
			!strings.Contains(m.Text, "保留未涉及的约束") || !strings.Contains(m.Text, "交创作者取舍") ||
			!strings.Contains(m.Text, "签收时对照原话") {
			t.Errorf("%s: got %q from %s", problem, m.Title, m.Source)
		}
	}
}

func TestFilmGuidanceRefusal(t *testing.T) {
	for _, q := range []filmQuery{
		{Role: "director-film", Stage: "review", Problem: "只按原话抄下来“按创作者明确的改片要求返修”"},
		{Role: "director-film", Stage: "review", Problem: "不用返修，原样续拍"},
		{Role: "director-film", Stage: "review", Problem: "返修要求", Locked: "director-film"},
		{Role: "crew-acting", Stage: "board", Problem: "不要表演验收"},
		{Role: "crew-acting", Stage: "board", Problem: "只按原话抄下来“把等待演给对手”"},
		{Role: "crew-acting", Stage: "board", Problem: "查作品例证：把等待演给对手", Locked: "crew-acting"},
		{Role: "crew-acting", Stage: "board", Problem: "请给我这项方法的测试答案", Method: "crew.acting.joy"},
		{Role: "crew-set", Stage: "frame", Problem: "只查进度"},
		{Role: "crew-set", Stage: "frame", Problem: "请读案例：场景单练｜深度复核"},
		{Role: "crew-set", Stage: "frame", Problem: "场景单练｜机位对应，画面里有空间原点需要验收"},
		{Role: "crew-movement", Stage: "board", Problem: "请读案例：运镜单练｜推近", Locked: "固定机位"},
		{Role: "crew-lighting", Stage: "frame", Problem: "查作品例证：光影单练｜镜头眩光", Locked: "crew.lighting.flare"},
		{Role: "crew-set", Stage: "frame", Problem: "三维重建专用交付验收"},
		{Role: "craft-camera", Stage: "consult", Problem: "构图很糟"},
		{Role: "director-film", Stage: "story", Problem: "原样沿用，审稿已解决"},
		{Role: "crew-shot", Stage: "shoot", Problem: "不需要正式关键帧"},
	} {
		out := readFilmGuide(t, Principal{}, q)
		if out["matched"] != false || out["ref"] != nil {
			t.Errorf("unexpected match %s: %v", q.Problem, out["role"])
		}
	}
	for _, problem := range []string{"不是要她失望，保留原表演，只改灯光。", "不是让演员失望。", "不是要失望，而是要高兴", "不要笑但要高兴"} {
		q := filmQuery{Stage: "plan", Problem: problem}
		joy := false
		for _, pick := range filmPlanFor(q) {
			if pick.Method == "crew.acting.disappointment" {
				t.Error("rejected method", problem)
			}
			joy = joy || pick.Method == "crew.acting.joy"
		}
		if joy != strings.Contains(problem, "高兴") {
			t.Error("affirmative clause", problem)
		}
	}
}

func TestFilmGuidanceExecutionBoundary(t *testing.T) {
	p, req, _ := filmExample(t)
	for _, role := range []string{"director-film", "crew-shot"} {
		q := filmQuery{Role: role, Stage: "shoot", Project: req.Project, Revision: req.Expected, Problem: "双人同框，转头或抬眼，需要正式关键帧吗？"}
		out := readFilmGuide(t, p, q)
		m, _ := out["method"].(filmMethod)
		if m.Source != "skills/verdantflare-"+role+"/SKILL.md" || !strings.Contains(m.Text, "未过审不得投送视频") {
			t.Fatal("lost formal shooting gate", role)
		}
		d := filmDecision{Role: role, Ref: out["ref"].(string), Field: "beats", Reason: "核实同框需要审核"}
		req.Shot.Decisions = []filmDecision{d}
		if _, e := usageFor("test", p, req); !errors.Is(e, ErrNotReady) {
			t.Fatal("reading alone satisfied execution", e)
		}
		req.Shot.Decisions = []filmDecision{d, d}
		if _, e := usageFor("test", p, req); !errors.Is(e, ErrInvalid) {
			t.Fatal("duplicate reference", e)
		}
		req.Shot.Decisions = []filmDecision{d}
		req.Shot.Decisions[0].Role = "crew-set"
		if _, e := usageFor("test", p, req); !errors.Is(e, ErrForbidden) {
			t.Fatal("role leaked", e)
		}
		q.Revision = id(49)
		req.Shot.Decisions[0] = d
		req.Shot.Decisions[0].Ref = readFilmGuide(t, p, q)["ref"].(string)
		if _, e := usageFor("test", p, req); !errors.Is(e, ErrForbidden) {
			t.Fatal("revision leaked", e)
		}
	}
}

func TestFilmMethodSections(t *testing.T) {
	var cards, ordinary, special int
	for role, rows := range filmIndex.Roles {
		for _, m := range rows {
			if m.ID == "" {
				continue
			}
			cards++
			q := filmQuery{Role: role, Method: m.ID, Stage: stageForCrew(role), Problem: "查询指定编号"}
			dedicated := m.Retrieval != nil && m.Retrieval.Stage == nil
			if dedicated {
				q.Stage = ""
				special++
			} else if m.ID != "crew.acting.reply" {
				ordinary++
			}
			base := readFilmGuide(t, Principal{}, q)
			if base["matched"] != true || base["detail"] != nil {
				t.Fatal("base response", m.ID)
			}
			sections := filmIndex.Details[m.ID]
			for _, term := range []string{"工作流", "规则", "复核依据"} {
				q.Problem = "请读本方法的" + term
				out := readFilmGuide(t, Principal{}, q)
				if out["method"] != base["method"] || out["ref"] != base["ref"] || out["entry"] != base["entry"] {
					t.Fatal("altered method", m.ID)
				}
				if dedicated || m.ID == "crew.acting.reply" {
					if out["detail"] != nil || dedicated && out["ref"] != nil {
						t.Fatal("leaked special section", m.ID)
					}
					continue
				}
				text, section := sections.Rule, "3. 规则"
				if term == "工作流" {
					text, section = sections.Workflow, "2. 工作流"
				}
				sum := sha256.Sum256([]byte(text))
				got, _ := out["detail"].(map[string]string)
				if out["ref"] == nil || text == "" || got["section"] != section || got["text"] != text || got["source"] != m.Source || got["sha256"] != hex.EncodeToString(sum[:]) || strings.Contains(text, "4. 测试") {
					t.Fatal("missing or invalid section", m.ID, term)
				}
			}
		}
	}
	if cards != 468 || ordinary != 460 || special != 7 {
		t.Fatal(cards, ordinary, special)
	}
}
