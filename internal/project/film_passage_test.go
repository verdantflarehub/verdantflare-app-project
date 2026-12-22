package project

import (
	"path"
	"strings"
	"testing"
)

func TestFilmEntryReading(t *testing.T) {
	for _, tc := range [][3]string{
		{"crew-acting", "查原文：失望", "所盼"},
		{"crew-lighting", "日景窗边对话怎么布光？", "窗边对话"},
		{"crew-lighting", "封闭室内怎么打光？", "封闭室内"},
		{"crew-set", "查入口 02：绕柱后所见背墙", "绕柱后所见背墙"},
		{"crew-continuity", "查入口 02：实际只触杯沿", "实际只触杯沿"},
		{"crew-videoedit", "查原文：手指盖错", "手指盖错"},
		{"crew-movement", "请读案例：运镜单练｜固定机位", "保持机身位置"},
	} {
		out := guideAnswer(t, filmQuery{Role: tc[0], Stage: stageForCrew(tc[0]), Problem: tc[1]})
		m, ok := out["method"].(filmMethod)
		if !ok || m.ID != "" || !strings.Contains(m.Text, tc[2]) || out["ref"] == nil || out["version"] != filmIndex.Version {
			t.Errorf("unresolved passage %v: %s", tc, m.Title)
		}
	}
	for _, q := range []filmQuery{
		{Role: "crew-acting", Stage: "frame", Problem: "查原文：失望"},
		{Role: "crew-acting", Locked: "crew.acting.disappointment", Problem: "查原文：人物在意的是什么"},
		{Role: "crew-acting", Locked: "失望", Problem: "查原文：失望"},
		{Role: "crew-acting", Problem: "查入口 02：失望"},
		{Role: "crew-acting", Problem: "查原文：不要失望"},
		{Role: "crew-acting", Problem: "只按原话抄下来“查原文：失望”"},
		{Role: "crew-acting", Problem: "查原文：第4节测试答案"},
		{Role: "crew-lighting", Problem: "查原文：低位桌灯"},
		{Role: "crew-lighting", Problem: "窗边对话和封闭室内怎么布光？"},
		{Role: "crew-lighting", Problem: "原样沿用，查原文：写实日景与窗边对话"},
		{Role: "crew-continuity", Problem: "查入口 01：指定练习按对应方法第 4 节核原题"},
		{Role: "crew-set", Problem: "查入口：沿同一空间基准"},
		{Role: "crew-set", Problem: "查入口 03：沿同一空间基准"},
		{Role: "crew-set", Problem: "查入口 04：沿同一空间基准"},
		{Role: "crew-set", Problem: "查入口 99：沿同一空间基准"},
		{Role: "crew-movement", Problem: "禁止运镜，想改成推近"},
		{Role: "crew-movement", Problem: "请读案例：运镜单练｜固定机位", Locked: "crew.movement.locked"},
	} {
		if out := guideAnswer(t, q); out["matched"] != false || out["ref"] != nil {
			t.Errorf("unexpected lookup for %+v: %v", q, out["role"])
		}
	}
	for id, question := range map[string]string{"crew.acting.disappointment": "这时要让她显得失望", "crew.movement.locked": "固定机位｜变化是否应完全来自画内"} {
		if m, _, ok := filmLookup(filmQuery{Role: roleOf(id), Stage: "board", Problem: question}); !ok || m.ID != id {
			t.Errorf("lost normal card for %s: %s", question, m.Title)
		}
	}
}

func TestFilmRepeatedEntryReference(t *testing.T) {
	p, req, _ := filmExample(t)
	q := filmQuery{Project: req.Project, Revision: req.Expected, Role: "crew-character", Stage: "frame"}
	seen := map[string]bool{}
	var hash string
	for _, entry := range []string{"04", "05", "06", "07"} {
		q.Problem = "查入口 " + entry + "：只核一项身份或外观依据"
		answer := readFilmGuide(t, p, q)
		m, ok := answer["method"].(filmMethod)
		ref, _ := answer["ref"].(string)
		if !ok || !strings.HasPrefix(path.Base(m.Source), entry+".") || ref == "" || seen[ref] || hash != "" && hash != m.SHA {
			t.Fatalf("ambiguous entry %s", entry)
		}
		if linked, ok := answer["entry"].(filmEntry); ok && linked.Source != m.Source {
			t.Fatalf("borrowed handoff for %s", entry)
		}
		seen[ref], hash = true, m.SHA
		decision := filmDecision{Role: q.Role, Ref: ref}
		if got, ok := referencedMethod("test", p, req, decision); !ok || got.Source != m.Source || got.SHA != hash {
			t.Fatalf("source changed for %s", entry)
		}
		stale := req
		stale.Expected = id(70)
		if _, ok := referencedMethod("test", p, stale, decision); ok {
			t.Fatal("reused reference on a different revision")
		}
	}
	// Older callers only signed the content hash. Preserve their original source.
	first, ok := referencedMethod("test", p, req, filmDecision{Role: q.Role, Ref: filmMAC("test", p, req.Project, req.Expected, q.Role, hash)})
	if !ok || !strings.HasPrefix(path.Base(first.Source), "01.") {
		t.Fatalf("legacy reference changed: %s", first.Source)
	}
}
