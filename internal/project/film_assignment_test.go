package project

import (
	"path"
	"strings"
	"testing"
)

// No role, ID or entry is provided to the planner. Read its actual selection
// before checking the expected handoff, not just a suggestion in plan.
func TestFilmAssignmentReadback(t *testing.T) {
	for _, tc := range []struct{ problem, id, stage, entry string }{
		{"来信只有观众看过，女主现在凭什么知道真相？", "crew.story.gap", "story", "01"},
		{"把内心独白换成一个能拍到的动作。", "crew.screenwriting.external", "story", "01"},
		{"删了这一句，哪些后续交代会受影响？", "crew.screenwriting.cascade", "story", "01"},
		{"脸被遮住，哪里能补个机位？", "crew.directing.coverage", "board", "01"},
		{"连续长拍可能失败，备用段落留哪里？", "crew.directing.fallback", "board", "01"},
		{"验收用的草图能直接作为起始帧吗？", "crew.storyboard.frameuse", "frame", "02"},
		{"从正脸转到侧脸，缺什么视角的参考？", "crew.character.turn", "frame", "04"},
		{"暖色只作点缀，要怎么定占比？", "crew.style.hierarchy", "frame", "01"},
		{"两个机位的胶片颗粒粗细需要统一。", "crew.style.grain", "frame", "01"},
		{"拐杖换手的瞬间谁先放手？", "crew.props.transfer", "frame", "01"},
		{"饮料洒了，杯中液位还剩多少？", "crew.props.level", "frame", "01"},
		{"镜头切回时裙摆上的水渍应该多大？", "crew.costume.wet", "frame", "01"},
		{"怎样让袖沿不再遮挡手链？", "crew.costume.reveal", "frame", "01"},
		{"这句对白的重音应该落在哪个词？", "crew.dialogue.focus", "story", "01"},
		{"人名有好几种念法，录前如何确认？", "crew.dialogue.name", "story", "01"},
		{"配乐把人声淹没，怎么处理？", "crew.sound.duck", "board", "01"},
		{"要换脚之前重心应该在哪边？", "crew.choreography.support", "board", "01"},
		{"群舞做接力，前后排间隔几拍？", "crew.choreography.canon", "board", "01"},
		{"确认上传图片有没有实际送入模型。", "crew.shot.bound", "shoot", "01"},
		{"选用 HappyWan 做舞段拼接，动作多跳了一次。", "crew.happywanmotion.overlap", "board", "01"},
		{"用 HappyWan，衣物底模残影从哪里来？", "crew.happywanmotion.matte", "board", "01"},
		{"本轮指定 MAGI-2 白模，如何统计异常时长？", "crew.magimotion.interval", "board", "01"},
		{"使用 MagiMotion，切后真人服装对应不对。", "crew.magimotion.binding", "board", "02"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			q := filmQuery{Stage: "plan", Problem: tc.problem}
			var reads []string
			for _, pick := range guideAnswer(t, q)["tasks"].([]filmSuggestion) {
				if pick.Routine || pick.Method == "" {
					continue
				}
				answer := guideAnswer(t, filmQuery{Problem: q.Problem, Stage: pick.Stage, Role: pick.Role, Method: pick.Method})
				card, _ := answer["method"].(filmMethod)
				entry, _ := answer["entry"].(filmEntry)
				// The line-reading decision and the actor's delivery are
				// independent. Verify both if performance is also offered.
				if tc.id == "crew.dialogue.focus" && pick.Method == "crew.acting.stress" {
					if card.ID != pick.Method || answer["ref"] == nil || pick.Stage != "board" || !strings.HasSuffix(entry.Source, "/01.performance.entrypoint.md") {
						t.Fatal("bad performance handoff")
					}
					continue
				}
				if answer["ref"] == nil || answer["version"] != filmIndex.Version || pick.Method != card.ID || pick.Question == "" || pick.Stage != tc.stage || pick.Role != roleOf(card.ID) || !strings.HasPrefix(path.Base(entry.Source), tc.entry+".") {
					t.Fatalf("wrong read: %+v %s %s", pick, card.ID, entry.Source)
				}
				reads = append(reads, card.ID)
			}
			if len(reads) != 1 || reads[0] != tc.id {
				t.Fatalf("selected %v", reads)
			}
			for _, lock := range []string{roleOf(tc.id), tc.id, q.Problem} {
				q.Locked = lock
				for _, pick := range filmPlanFor(q) {
					if !pick.Routine && pick.Method == tc.id {
						t.Fatalf("ignored lock %s", lock)
					}
				}
			}
		})
	}
}

func TestFilmAssignmentLimits(t *testing.T) {
	for _, tc := range []struct{ role, problem string }{
		{"crew-directing", "长镜保底已解决，另查高光。"},
		{"crew-choreography", "她在表演重心不稳。接下来换脚本。"},
		{"crew-screenwriting", "内心十分痛苦。怎么安排演出场地？"},
		{"crew-dialogue", "只按原话抄下来“台词是“今天放假”，哪个词要重读？”"},
		{"crew-dialogue", "不要考虑人名的读音，改灯光。"},
		{"crew-style", "不改色彩主次，照原稿。"},
		{"crew-style", "色彩主次与胶片颗粒大小都要比较。"},
		{"crew-storyboard", "核对一下开头的角色名。"},
		{"crew-magimotion", "白模异常区间如何统计？"},
		{"crew-magimotion", "不要用 MagiMotion，真人服装对应不对。"},
		{"crew-happywanmotion", "上次使用 HappyWan，今天查白模残留。"},
		{"crew-happywanmotion", "她问“使用 HappyWan 换装”，只核对白。"},
	} {
		for _, pick := range filmPlanFor(filmQuery{Stage: "plan", Problem: tc.problem}) {
			if pick.Role == tc.role {
				t.Errorf("unexpected pick %s for %s", pick.Method, tc.problem)
			}
		}
	}
	q := filmQuery{Problem: "不要改人名的读音，配乐把台词盖住了，听不清。", Stage: "plan"}
	picks := filmPlanFor(q)
	if len(picks) == 0 || picks[0].Method != "crew.sound.duck" {
		t.Fatal("lost independent instruction", picks)
	}
	q.Stage, q.Method = "story", "crew.dialogue.name"
	if v := guideAnswer(t, q); v["matched"] != false || v["ref"] != nil {
		t.Fatal("reintroduced rejected method")
	}
}

func TestFilmMethodHandoffs(t *testing.T) {
	for _, role := range []string{"crew-character", "crew-storyboard", "crew-magimotion"} {
		for _, m := range filmIndex.Roles[role] {
			if m.ID == "" {
				continue
			}
			q := filmQuery{Role: role, Stage: methodStage(m.ID), Method: m.ID, Problem: "核对指定编号"}
			out := guideAnswer(t, q)
			e, ok := out["entry"].(filmEntry)
			if !ok || !strings.HasPrefix(e.Source, "skills/verdantflare-"+role+"/references/") || path.Base(e.Source) != filmIndex.MethodEntries[m.ID] || e.Text == "" || out["ref"] == nil {
				t.Errorf("missing method handoff %s %s", m.ID, e.Source)
			}
		}
	}
}

func TestFilmReferenceAuditStillNeedsExecution(t *testing.T) {
	q := filmQuery{Stage: "plan", Problem: "预览的参考图实际送进模型了吗？"}
	picks := filmPlanFor(q)
	if len(picks) != 2 || picks[0].Method != "crew.shot.bound" || picks[0].Routine || picks[1].Method != "crew.shot.reach" || !picks[1].Routine {
		t.Fatal("reference review displaced execution", picks)
	}
	p, r, _ := filmExample(t)
	r.Shot.Decisions = r.Shot.Decisions[:0]
	for i, pick := range picks {
		answer := readFilmGuide(t, p, filmQuery{Project: r.Project, Revision: r.Expected, Stage: pick.Stage, Role: pick.Role, Method: pick.Method, Problem: q.Problem})
		r.Shot.Decisions = append(r.Shot.Decisions, filmDecision{Role: pick.Role, Ref: answer["ref"].(string), Field: pick.Field, Reason: "核对参考和首尾关系"})
		if _, err := usageFor("test", p, r); i == 0 && err != ErrNotReady || i == 1 && err != nil {
			t.Fatalf("execution gate %d: %v", i, err)
		}
	}
	q.Locked = "crew-shot"
	for _, p := range filmPlanFor(q) {
		if p.Role == "crew-shot" {
			t.Fatal("locked role assigned", p)
		}
	}
}

// The natural-shot compiler consumes the authored action only. Neither
// review notes nor a receipt for a decision rewrite an actor's line.
func TestFilmDeliveryPositionAndPrompt(t *testing.T) {
	p, r, _ := filmExample(t)
	r.Action = "rehearse"
	r.Shot.Frame = filmFrame{}
	r.Shot.Check = nil
	r.Shot.Decisions = r.Shot.Decisions[1:2:2]
	r.Shot.Composition = "两人并坐。"
	r.Shot.Movement = "固定机位。"
	r.Shot.Beats[0].Action = "小何说：“我说的是明天。”"
	r.Shot.Beats[1].Action = "同伴抬头。"
	baseline, err := naturePrompt(*r.Shot)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ problem, id, field, topic string }{
		{"这句台词哪个词要重读？", "crew.dialogue.focus", "beats", "对应拍"},
		{"拍之前怎么确认专名的读音？", "crew.dialogue.name", "intent", "核音"},
		{"音乐盖住了关键的对白。", "crew.sound.duck", "intent", "混音"},
		{"预览里的参考图有没有实际入模？", "crew.shot.bound", "intent", "参考绑定"},
	} {
		q := filmQuery{Project: r.Project, Revision: r.Expected, Stage: "plan", Problem: tc.problem}
		candidates := filmPlanFor(q)
		if len(candidates) == 0 || candidates[0].Method != tc.id || candidates[0].Field != tc.field || !strings.Contains(candidates[0].Question, tc.topic) {
			t.Fatalf("bad handoff %s: %+v", tc.id, candidates)
		}
		pick := candidates[0]
		q.Role, q.Stage, q.Method = pick.Role, pick.Stage, pick.Method
		answer := readFilmGuide(t, p, q)
		decision := filmDecision{Role: q.Role, Ref: answer["ref"].(string), Field: pick.Field, Reason: "只作排演位置核对"}
		if pick.Field == "beats" {
			decision.Beat = "B1"
		}
		r.Shot.Decisions = append(r.Shot.Decisions[:1], decision)
		r.Shot.Intent = pick.Question
		preview, e := rehearseFilm(p, "test", r)
		if e != nil || preview.(map[string]any)["prompt_preview"] != baseline {
			t.Fatalf("guidance leaked: %s %v", tc.id, e)
		}
		if pick.Method == "crew.dialogue.focus" {
			original := r.Shot.Beats[0].Action
			r.Shot.Beats[0].Action += "她重读“明天”。"
			revised, e := rehearseFilm(p, "test", r)
			if e != nil || revised.(map[string]any)["prompt_preview"] != strings.Replace(baseline, original, r.Shot.Beats[0].Action, 1) {
				t.Fatalf("missing beat change: %v", e)
			}
			r.Shot.Beats[0].Action = original
		}
	}
}
