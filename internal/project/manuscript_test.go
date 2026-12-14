package project

import (
	"github.com/verdantflarehub/verdantflare-app-project/internal/strictjson"
	"strings"
	"testing"
)

func TestManuscriptOnlyAddressesDedicatedSource(t *testing.T) {
	ep := contentObject{"key": "one", "script_file_id": id(2)}
	ep2 := contentObject{"key": "two", "script_file_id": id(3)}
	person := contentObject{"key": "hero", "kind": "character", "definition_refs": []any{contentObject{"file_id": id(4)}}}
	d := contentObject{"script_file_id": id(1), "episodes": []any{ep, ep2}, "globals": []any{person}}
	m := Manifest{EntryDocumentID: id(10), ProjectID: id(11)}
	for i, role := range []string{"script", "script", "script", "character_bio"} {
		m.Files = append(m.Files, File{ID: id(i + 1), Path: role + id(i) + ".md", Role: role, Content: ContentRef{StoreID: id(50), ArtifactID: id(51), VersionID: id(52 + i)}})
	}
	doc := publicationDocument{Root: contentObject{"ai_short_drama": d}, Opened: OpenResult{Result: Result{Manifest: m}}}
	check := func(kind, key string, want int) {
		t.Helper()
		edit := dramaTextEdit{Kind: kind, Key: key, Text: "替换后的原稿"}
		file, e := edit.manuscriptFile(doc)
		if want == 0 {
			if e == nil {
				t.Fatal("ambiguous target accepted", kind, key)
			}
			return
		}
		if e != nil || file.ID != id(want) {
			t.Fatal("wrong source", kind, key, e)
		}
		r := dramaEditRequest{ProjectID: id(11), ExpectedRevisionID: id(20), CommitID: id(21)}
		r.Changes.Text = edit
		v := ContentVersion{MIME: "text/markdown", ContentRef: file.Content, Size: 78450}
		c, e := manuscriptChange(r, file, v)
		if e != nil || c.ProjectID != r.ProjectID || c.ExpectedRevisionID != r.ExpectedRevisionID || c.CommitID != r.CommitID || len(*c.Changes.UpsertFiles) != 1 {
			t.Fatal("incorrect commit")
		}
		f := (*c.Changes.UpsertFiles)[0]
		if f.ID != file.ID || f.Role != file.Role || f.Path != file.Path || f.MIME != v.MIME || *f.Text != edit.Text {
			t.Fatal("source identity lost")
		}
		for _, mutate := range []func(*ContentVersion){func(v *ContentVersion) { v.MIME = "application/json" }, func(v *ContentVersion) { v.Size = manuscriptLimit + 1 }, func(v *ContentVersion) { v.VersionID = id(99) }} {
			wrong := v
			mutate(&wrong)
			if _, e = manuscriptChange(r, file, wrong); e == nil {
				t.Fatal("unexpected metadata accepted")
			}
		}
	}
	check("screenplay", "full", 1)
	check("episode_script", "one", 2)
	check("episode_script", "two", 3)
	check("biography", "hero", 4)
	check("screenplay", "one", 0)
	check("episode_script", "unknown", 0)
	check("biography", "one", 0)
	person["versions"] = []any{contentObject{"file_refs": []any{contentObject{"file_id": id(4)}}}}
	check("biography", "hero", 0)
	delete(person, "versions")
	ep2["script_file_id"] = id(2)
	check("episode_script", "one", 0)
	ep2["script_file_id"] = id(1)
	check("episode_script", "two", 0)
	ep["script_file_id"] = id(4)
	check("episode_script", "one", 0)
	person["definition_refs"] = []any{contentObject{"file_id": id(4), "anchor": "part"}}
	check("biography", "hero", 0)
	person["definition_refs"] = []any{contentObject{"file_id": id(4)}}
	d["globals"] = []any{person, contentObject{"key": "other", "definition_refs": person["definition_refs"]}}
	check("biography", "hero", 0)
	doc.Opened.Manifest.DomainDocuments = []DomainDocument{{Type: "project-content", FileID: id(1)}}
	check("screenplay", "full", 0)
}
func TestManuscriptRejectsDirectFileFields(t *testing.T) {
	var req dramaEditRequest
	raw := `{"project_id":"` + id(1) + `","expected_revision_id":"` + id(2) + `","commit_id":"` + id(3) + `","changes":{"set_drama_text":{"kind":"episode_script","key":"one","text":"开门"}}}`
	if strictjson.Decode(strings.NewReader(raw), 2048, &req) != nil || !req.Changes.Text.manuscript() {
		t.Fatal("rejected request")
	}
	for _, field := range []string{"file_id", "content_ref", "path", "mime"} {
		var changed dramaEditRequest
		if strictjson.Decode(strings.NewReader(strings.Replace(raw, `"text":`, `"`+field+`":"change","text":`, 1)), 2048, &changed) == nil {
			t.Fatal("unexpected field", field)
		}
	}
}

func manuscriptFixture(t *testing.T) (publicationFixture, File, dramaEditRequest) {
	t.Helper()
	f := newPublicationFixture(t)
	file := File{ID: newID(), Path: "scripts/main.md", Role: "script", Content: ContentRef{StoreID: id(100), ArtifactID: newID(), VersionID: newID()}}
	f.source.Manifest.Files = append(f.source.Manifest.Files, file)
	f.data[file.Content] = []byte("日出。")
	objectOf(f.root["ai_short_drama"])["script_file_id"] = file.ID
	req := dramaEditRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID, CommitID: newID()}
	req.Changes.Text = dramaTextEdit{Kind: "screenplay", Key: "full", Text: strings.Repeat("海上日出。\n", 6000)}
	return f, file, req
}

func TestManuscriptPlanPreservesOtherFiles(t *testing.T) {
	f, file, req := manuscriptFixture(t)
	if err := ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
		t.Fatalf("synthetic manuscript: %v", err)
	}
	commit, err := manuscriptChange(req, file, ContentVersion{ContentRef: file.Content, MIME: "text/markdown", Size: 9})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := changedWithInlineLimit(f.source.Manifest, commit, manuscriptLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Writes) != 1 || plan.Writes[0].Text != req.Changes.Text.Text || plan.Writes[0].FileID != file.ID {
		t.Fatal("wrong text write")
	}
	for i, old := range f.source.Manifest.Files {
		if old.ID != file.ID && old != plan.Manifest.Files[i] {
			t.Fatal("unrelated file changed")
		}
	}
}
