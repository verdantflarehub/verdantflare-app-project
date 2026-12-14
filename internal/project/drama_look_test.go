package project

import (
	"strings"
	"testing"
)

func TestLookStateIsScopedAndNeverClonesAssets(t *testing.T) {
	f := newPublicationFixture(t)
	d := objectOf(f.root["ai_short_drama"])
	first := contentObject{"key": "young", "name": "11岁", "definition_refs": []any{}, "marks": []any{}}
	person := contentObject{"key": "hero", "kind": "character", "name": "主角", "description": "人物小传", "states": []any{first}}
	d["globals"] = append(listOf(d["globals"]), person)
	commit := id(42)
	apply := func(kind, state, mark, text string, want bool) {
		t.Helper()
		e := dramaTextEdit{Key: "hero", Kind: kind, State: state, Mark: mark, Text: text}
		before := string(publicationJSON(t, d))
		if err := e.editLook(d, commit); (err == nil) != want {
			t.Fatal(kind, state, err)
		}
		if !want && string(publicationJSON(t, d)) != before {
			t.Fatal("failed edit mutated source")
		}
	}
	apply("new_look", "", "", "22岁", true)
	key := "look_" + strings.ReplaceAll(commit, "-", "")
	apply("new_look", "", "", "11岁", false)
	apply("new_look", "young", "", "7岁", false)
	apply("look_note", key, "", "发髻高束", true)
	apply("look_note", key, "", "不能重复", false)
	apply("state_mark", "young", "look_note", "错误形象", false)
	apply("state_mark", key, "look_note", "发髻低束", true)
	apply("state_name", key, "", "11岁", false)
	apply("state_name", key, "", "22岁 · 冬装", true)
	if person["description"] != "人物小传" || first["name"] != "11岁" || len(listOf(first["marks"])) != 0 || len(listOf(person["states"])) != 2 {
		t.Fatal("other state changed")
	}
	if err := ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
		t.Fatalf("look schema: %v", err)
	}
}

// Keep the same receipt fixture as the dashboard recovery test.
func TestLookDashboardDigest(t *testing.T) {
	req := dramaEditRequest{ProjectID: "01900000-0000-7000-8000-000000000001", ExpectedRevisionID: "01900000-0000-7000-8000-000000000002", CommitID: "01900000-0000-7000-8000-000000000003"}
	req.Changes.Text = dramaTextEdit{Kind: "state_mark", State: "young", Mark: "fringe", Key: "lead", Text: "短发<&>"}
	got, err := digest(req)
	if err != nil || got != "58e9dbf6b1495780ef4a310c553635e048211b2272f12c4b290e83a1beca660e" {
		t.Fatal("look receipt changed", err)
	}
}
