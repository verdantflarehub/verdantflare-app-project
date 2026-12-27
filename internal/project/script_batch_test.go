package project

import (
	"testing"
)

func TestScriptBatchCopies(t *testing.T) {
	group := "draft/" + newID() + "/script/"
	a, b := group+"01", group+"02"
	m := Manifest{Category: "script", SchemaVersion: 1, Kind: "project", ProjectID: newID(), Name: "剧本", Status: "draft", EntryDocumentID: newID(), Selections: []Selection{}, DomainDocuments: []DomainDocument{}, AssetRefs: []AssetRef{}, RunRefs: []RunRef{}}
	m.Files = []File{{ID: m.EntryDocumentID, Path: "brief.md", Role: "review", Content: ContentRef{newID(), newID(), newID()}}}
	draft := func(k, v string) WorkbenchChange {
		return WorkbenchChange{Object: k, Field: "prompt", Action: "draft", Value: &v}
	}
	save := func(human bool, ops ...WorkbenchChange) error {
		plan, e := prepareWorkbench(human)(m, CommitRequest{CommitID: newID(), Changes: &Changes{Workbench: &ops}})
		if e == nil {
			m = plan.Manifest
		}
		return e
	}
	original := "《雨夜》\n第一场 夜站台\n小林把票递给小陈。\n小林：留下。\n小陈：不，末班车来了。"
	renamed := "标题：末班车\n第一场  夜站台\n阿明把票递给小鹿。\n阿明: 留下。\n小鹿：不，末班车来了。"
	if err := save(false, draft(a, original), draft(b, renamed)); err == nil || err.Error() != "DUPLICATE_SCRIPT_DRAFT" {
		t.Fatalf("duplicate pair: %v", err)
	}
	if err := save(false, draft(a, original)); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{original, renamed, "《雨夜》\n第一场 夜站台\n小林把票递给小陈。\n小林：留下。\n小陈：不，末班车来了。\n"} {
		err := save(false, draft(b, v))
		if err == nil || err.Error() != "DUPLICATE_SCRIPT_DRAFT" {
			t.Fatalf("duplicate: %v", err)
		}
		if status, _ := httpFailure(err); status != 422 {
			t.Fatal(status)
		}
	}
	if err := save(false, draft(b, renamed+"\n小鹿下车。"), draft("draft/"+newID()+"/script/01", original)); err != nil {
		t.Fatal(err)
	}
	edit := draft(group+"03", original)
	edit.Action = "edit"
	if err := save(true, edit); err != nil {
		t.Fatal(err)
	}
}

func TestScriptBatchFrozenSource(t *testing.T) {
	key := "draft/" + newID() + "/story/04"
	w := workbench{"main": {"idea": {workValue: workValue{Value: "新故事"}}}, key: {"outline": {workValue: workValue{Value: "固定大纲"}}}}
	r := rewriteRequest{}
	r.Target.Kind = "script_outline"
	r.Target.Key = key
	if text, e := scriptSource(w, r); e != nil || text != "{\"outline\":\"固定大纲\"}" {
		t.Fatal(text, e)
	}
}
