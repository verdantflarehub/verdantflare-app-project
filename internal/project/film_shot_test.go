package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func filmExample(t *testing.T) (Principal, filmApply, Manifest) {
	t.Helper()
	p := Principal{OrganizationID: id(1), SubjectID: id(2), RequestID: id(3)}
	f := filmFrame{"imgtask-123", ContentRef{id(4), id(5), id(6)}, strings.Repeat("a", 64), "imp_abc", "art_abc"}
	q := filmApply{Project: id(7), Expected: id(8), Operation: id(9), Action: "draft", Reason: "首镜", Shot: &filmShot{
		Check: &filmStartCheck{State: "Drop above water", Compatible: true}, Schema: "vf.shot.nature/1", ShotID: "S01", Intent: "水落下后静下来", Frame: f, Composition: "One leaf.", Movement: "Locked camera.", Beats: []filmBeat{{"B1", 0, 72, "A droplet falls."}, {"B2", 72, 144, "Ripples spread."}},
	}}
	for _, pair := range [][3]string{{"director-film", "第一次改变观众判断的动作", "intent"}, {"crew-shot", "一个镜头只写当下能发生的变化", "beats"}, {"crew-movement", "让速度有参照，让停下有落点", "movement"}, {"crew-camera", "两层人物", "composition"}, {"craft-camera", "转焦有没有丢戏", "movement"}} {
		m, ok := findMethod(pair[0], pair[1])
		if !ok {
			t.Fatal(pair)
		}
		q.Shot.Decisions = append(q.Shot.Decisions, filmDecision{Role: pair[0], Ref: filmMAC("test", p, q.Project, q.Expected, pair[0], m.SHA), Field: pair[2], Reason: "方法核验示例"})
	}
	m := Manifest{SchemaVersion: 1, Kind: "project", ProjectID: q.Project, Name: "Rain", Category: "creative_video", Status: "draft", EntryDocumentID: id(10), Files: []File{{id(10), "Brief.md", "review", f.Ref}}, Selections: []Selection{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}, DomainDocuments: []DomainDocument{}}
	return p, q, m
}
func TestFilmGuards(t *testing.T) {
	p, r, _ := filmExample(t)
	r.Receipt = testFilmReceipt(t, p, r)
	st, e := makeFilm(p, "test", r, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := findMethod("crew-shot", "xyzabc"); ok {
		t.Fatal("invented match")
	}
	if len(st.Used) != 5 || !strings.HasPrefix(st.Request["prompt"].(string), "<Picture 1> One leaf.") || strings.Contains(st.Request["prompt"].(string), "方法") {
		t.Fatal("invalid composition")
	}
	for _, fn := range []func(*Principal, *filmApply){
		func(p *Principal, r *filmApply) { p.SubjectID = id(99) },
		func(p *Principal, r *filmApply) { r.Expected = id(99) },
		func(p *Principal, r *filmApply) { r.Shot.Beats[1].Start = 73 },
		func(p *Principal, r *filmApply) { r.Shot.Frame.Hash = "bad" },
		func(p *Principal, r *filmApply) { r.Shot.Decisions = r.Shot.Decisions[2:] },
	} {
		p, r, _ := filmExample(t)
		r.Receipt = testFilmReceipt(t, p, r)
		fn(&p, &r)
		if _, e = makeFilm(p, "test", r, nil); e == nil {
			t.Fatal("unsafe draft")
		}
	}
	r.Action = "approve"
	r.Receipt = ""
	r.Shot = nil
	if _, e = makeFilm(p, "test", r, &st); e == nil {
		t.Fatal("missing digest")
	}
	r.Hash = st.Digest
	if _, e = makeFilm(p, "test", r, &st); e != nil {
		t.Fatal(e)
	}
}
func TestFilmArchiveRevision(t *testing.T) {
	p, r, m := filmExample(t)
	var doc contentObject
	var prior *filmState
	var docID string
	for i := 0; i < 2; i++ {
		r.Receipt = testFilmReceipt(t, p, r)
		st, e := makeFilm(p, "test", r, prior)
		if e != nil {
			t.Fatal(e)
		}
		req := CommitRequest{ProjectID: r.Project, ExpectedRevisionID: r.Expected, CommitID: r.Operation}
		for _, phase := range []string{"preview", "approved", "submitted", "archived"} {
			st.Phase = phase
			if phase == "archived" {
				st.Task = "vec-" + r.Operation
				st.Media = &ContentRef{id(13), id(14), id(15)}
			}
			plan, e := filmPlan(m, req, st, doc, docID)
			if e != nil {
				t.Fatal(phase, e)
			}
			m = plan.Manifest
			docID = m.DomainDocuments[0].FileID
			for _, w := range plan.Writes {
				for n, f := range m.Files {
					if w.FileID == f.ID {
						m.Files[n].Content = ContentRef{newID(), newID(), newID()}
					}
				}
				if w.FileID == docID {
					if e = json.Unmarshal([]byte(w.Text), &doc); e != nil {
						t.Fatal(e)
					}
				}
			}
			if e = m.Validate(); e != nil {
				t.Fatal(phase, e)
			}
		}
		prior = &st
		r.Operation = newID()
		r.Parent = st.Draft
		r.Shot.Movement = "Tilt down then stop."
	}
	if len(listOf(objectOf(doc["creative_video"])["takes"])) != 2 {
		t.Fatal("lost take")
	}
	r.Shot.Frame.Hash = strings.Repeat("b", 64)
	if _, e := makeFilm(p, "test", r, prior); e == nil {
		t.Fatal("changed first frame")
	}
}

func TestEmptyProductionReadAndWrite(t *testing.T) {
	_, _, m := filmExample(t)
	if !allowsEmptyProduction(m, true) || !allowsEmptyProduction(m, false) {
		t.Fatal("new project must be readable and able to start a shoot")
	}
	m.DomainDocuments = []DomainDocument{{Type: "project-content", FileID: id(11)}}
	m.Files = append(m.Files, File{ID: id(11), Path: "project-content.json", Role: "domain"})
	if !allowsEmptyProduction(m, true) || allowsEmptyProduction(m, false) {
		t.Fatal("a saved project must be readable without admitting a new shoot")
	}
	m.Files = append(m.Files, File{ID: id(12), Path: "Production/S1/Shot.yaml"})
	for _, docs := range [][]DomainDocument{m.DomainDocuments, nil} {
		m.DomainDocuments = docs
		if allowsEmptyProduction(m, true) || allowsEmptyProduction(m, false) {
			t.Fatal("missing official record for existing shooting files")
		}
	}
}
