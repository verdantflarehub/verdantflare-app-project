package project

import (
	"encoding/json"
	"testing"
)

func TestWorkbenchProtection(t *testing.T) {
	m := Manifest{Category: "creative_video", SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "片", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
	m.Files = []File{{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}}}
	read := func() workField {
		t.Helper()
		w, err := readWorkbench(m)
		if err != nil {
			t.Fatal(err)
		}
		return w["shot/SH003"]["lighting"]
	}
	op := func(human bool, want error, ops ...WorkbenchChange) string {
		t.Helper()
		id := newID()
		plan, err := prepareWorkbench(human)(m, CommitRequest{CommitID: id, Changes: &Changes{Workbench: &ops}})
		if err != want {
			t.Fatalf("got %v want %v", err, want)
		}
		if err == nil {
			m = plan.Manifest
		}
		return id
	}
	value := "保留灯光"
	c := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Action: "edit", Value: &value}
	op(false, ErrForbidden, c)
	c.Base = op(true, nil, c)
	value = "熄灯"
	c.Action = "draft"
	op(false, ErrConflict, c)
	c.Action = "suggest"
	c.Reason = "接戏"
	c.Impact = "本镜"
	suggestion := op(false, nil, c)
	if f := read(); !f.Human || f.Value != "保留灯光" || len(f.Suggestions) != 1 {
		t.Fatal(f)
	}
	choice := WorkbenchChange{Object: c.Object, Field: c.Field, Base: c.Base, Suggestion: suggestion, Action: "adopt"}
	op(false, ErrForbidden, choice)
	other := WorkbenchChange{Object: "shot/SH004", Field: "lighting", Action: "edit", Value: &value}
	op(true, nil, other)
	c.Base = op(true, nil, choice)
	if f := read(); f.Value != "熄灯" || len(f.Suggestions) > 0 || !f.Human {
		t.Fatal(f)
	}
	value = "开灯"
	choice.Suggestion = op(false, nil, c)
	value = ""
	edit := WorkbenchChange{Object: c.Object, Field: c.Field, Base: c.Base, Action: "edit", Value: &value}
	choice.Base = op(true, nil, edit)
	op(true, ErrConflict, choice)
	op(false, ErrConflict, c)
	if f := read(); f.Value != "" || !f.Human {
		t.Fatal(f)
	}
	choice.Action = "keep"
	op(true, nil, choice)
	other.Action = "draft"
	other.Base = choice.Base
	op(false, ErrConflict, other)
	old := m
	old.Extensions = nil
	plan, e := changed(m, CommitRequest{Manifest: &old})
	if e != nil || len(plan.Manifest.Extensions[workbenchKey]) == 0 {
		t.Fatal("old client lost workbench", e)
	}
	old.Extensions = map[string]json.RawMessage{workbenchKey: json.RawMessage("{}")}
	if _, e = changed(m, CommitRequest{Manifest: &old}); e != ErrForbidden {
		t.Fatal("manifest override", e)
	}
	edit.Field = "reference"
	edit.Base = ""
	value = newID()
	op(true, ErrInvalid, edit)
	value = m.EntryDocumentID
	op(true, ErrInvalid, edit, edit)
	op(true, nil, edit)
	w, _ := readWorkbench(m)
	if w[c.Object]["reference"].FileVersion != m.Files[0].Content.VersionID {
		t.Fatal("floating reference")
	}
}

func TestWorkbenchFormsAndSources(t *testing.T) {
	count := 0
	for category, formats := range productionFormats {
		for _, form := range formats {
			req := CreateRequest{CommitID: newID(), Category: category, ProductionFormat: form, EntryPath: "review.md", Name: form}
			plan, e := initial(req, newID())
			if e != nil {
				t.Fatal(category, form, e)
			}
			if string(plan.Manifest.Extensions[productionFormatKey]) != `"`+form+`"` {
				t.Fatal("missing format", form)
			}
			req.Category = "character"
			if _, e = initial(req, newID()); e != ErrInvalid {
				t.Fatal("invalid pair", form)
			}
			count++
		}
	}
	if count != 18 {
		t.Fatal(count)
	}
	m := Manifest{ProjectID: newID(), Category: "script", Extensions: map[string]json.RawMessage{}}
	source := &SourceWork{ProjectID: m.ProjectID, RevisionID: newID(), Object: "main"}
	req := CreateRequest{SourceWork: source, Category: "ai_short_drama"}
	body := "开场。选中的两句。结尾。"
	version := newID()
	row := map[string]workField{"prompt": {workValue: workValue{Value: body}, Version: version}}
	data := workbench{"main": row}
	assertSource := func(want error) {
		t.Helper()
		m.Extensions[workbenchKey], _ = json.Marshal(data)
		if got := validateSourceWork(m, req); got != want {
			t.Fatalf("source %v, want %v", got, want)
		}
	}
	assertSource(ErrConflict)
	row["final"] = workField{Human: true, Version: newID(), workValue: workValue{Value: version}}
	assertSource(nil)
	var r rewriteRequest
	r.Target.Kind = "script_polish"
	r.Target.Key = "main"
	r.Target.Excerpt = "选中的两句。"
	if text, e := scriptSource(data, r); e != nil || text != `{"body":"选中的两句。"}` {
		t.Fatal(e, text)
	}
	r.Target.Excerpt = "另一稿"
	if _, e := scriptSource(data, r); e != ErrConflict {
		t.Fatal("excerpt not in draft", e)
	}
	row["prompt"] = workField{workValue: workValue{Value: body}, Version: newID()}
	assertSource(ErrConflict)
	m.Category = "music"
	req.Category = "creative_video"
	req.ProductionFormat = "mv"
	f := File{ID: newID(), Content: ContentRef{newID(), newID(), newID()}}
	m.Files = []File{f}
	row["selected"] = workField{Human: true, Version: newID(), workValue: workValue{Value: f.ID, FileVersion: f.Content.VersionID}}
	assertSource(nil)
	if e := checkWorkbenchFiles(m, m, nil); e != nil {
		t.Fatal(e)
	}
	if e := checkWorkbenchFiles(m, m, map[string]bool{f.ID: true}); e != ErrConflict {
		t.Fatal("replaced pinned audio", e)
	}
	req.ProductionFormat = "dance"
	assertSource(ErrInvalid)
	req.ProductionFormat = "mv"
	m.Files[0].Content.VersionID = newID()
	assertSource(ErrConflict)
	if e := checkWorkbenchFiles(m, m, nil); e != ErrConflict {
		t.Fatal("floating audio", e)
	}
}

func TestWorkbenchKeepSuppressesOnlyTheSameAlternativeOnThisDraft(t *testing.T) {
	m := Manifest{}
	base := newID()
	f := workField{Version: base, Human: true, workValue: workValue{Value: "风灯保持亮着"}}
	suggest := func(text, reason string) string {
		t.Helper()
		id := newID()
		op := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: f.Version, Action: "suggest", Value: &text, Reason: reason, Impact: "接点"}
		if err := f.apply(m, op, id, false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := suggest("熄灯", "接戏")
	suggest("熄灯", "重新排本场")
	second := suggest("调暗", "过渡")
	if len(f.Suggestions) != 2 {
		t.Fatal("duplicate pending choice", f)
	}
	choice := WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: base, Action: "keep", Suggestion: first}
	if err := f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	f = workField{}
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "另一轮建议")
	if f.Value != "风灯保持亮着" || f.Version != base || len(f.Suggestions) != 1 || f.Suggestions[0].ID != second {
		t.Fatal("keeping a choice changed the draft or repeated the proposal", f)
	}
	choice.Action = "adopt"
	choice.Suggestion = second
	if err = f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "新稿")
	if f.Value != "调暗" || len(f.Suggestions) != 1 || f.Suggestions[0].Base != f.Version {
		t.Fatal(f)
	}
	choice.Base = f.Version
	choice.Action = "keep"
	choice.Suggestion = f.Suggestions[0].ID
	if err = f.apply(m, choice, newID(), true); err != nil {
		t.Fatal(err)
	}
	updated := "露刀后再停一拍"
	if err = f.apply(m, WorkbenchChange{Object: "shot/SH003", Field: "lighting", Base: f.Version, Action: "edit", Value: &updated}, newID(), true); err != nil {
		t.Fatal(err)
	}
	suggest("熄灯", "重新考虑")
	if len(f.Suggestions) != 1 || f.Value != updated {
		t.Fatal(f)
	}
}
