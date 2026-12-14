package project

import (
	"strings"
	"testing"
)

func TestDeliveryImportPreservesSelectionAndScope(t *testing.T) {
	root, m := dramaFixture(t)
	doc := publicationDocument{Root: root, File: m.Files[0], Opened: OpenResult{Result: Result{ProjectID: m.ProjectID, RevisionID: newID(), Manifest: m}}}
	r := deliveryImport{ProjectID: m.ProjectID, Revision: doc.Opened.RevisionID, Commit: newID(), Episode: "ep01", Kind: "edit", Filename: "剪辑工程.xml", Ref: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}, SHA256: strings.Repeat("a", 64)}
	for _, change := range []func(*deliveryImport){
		func(v *deliveryImport) { v.Episode = "absent" }, func(v *deliveryImport) { v.Filename = "../wrong" }, func(v *deliveryImport) { v.Filename = "nested/name" },
		func(v *deliveryImport) { v.ProjectID = newID() }, func(v *deliveryImport) { v.Revision = newID() }, func(v *deliveryImport) { v.Kind = "approval" },
	} {
		bad := r
		change(&bad)
		if _, _, err := bad.attach(doc); err == nil {
			t.Fatal("accepted invalid delivery scope")
		}
	}
	for i := 0; i < 2; i++ {
		r.Commit = newID()
		req, f, err := r.attach(doc)
		if err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, f)
		if _, err = decodeDramaContent([]byte(*(*req.Changes.UpsertFiles)[0].Text), m); err != nil {
			t.Fatal(err)
		}
		entries := listOf(objectOf(root["ai_short_drama"])["deliverables"])
		last := objectOf(entries[len(entries)-1])
		if last["episode_key"] != "ep01" || last["review"] != nil || last["delivery_record_file_ids"] != nil || listOf(last["file_ids"])[0] != f.ID || len(m.Selections) != 1 {
			t.Fatal("overwrote selection or forged delivery")
		}
		if _, _, err = r.attach(doc); err == nil {
			t.Fatal("re-added existing output")
		}
	}
	if m.Files[len(m.Files)-1].Path == m.Files[len(m.Files)-2].Path {
		t.Fatal("same filename replaced original")
	}
}
func TestDeliveryReceiptBelongsToHumanAndProject(t *testing.T) {
	p := Principal{SubjectID: newID(), OrganizationID: newID(), RequestID: newID()}
	r := deliveryImport{ProjectID: newID(), SHA256: strings.Repeat("e", 64), Ref: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}
	v := ContentVersion{ContentRef: r.Ref, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: r.SHA256, Size: 10, SchemaVersion: 2, Source: Source{Kind: "user_import", ProjectID: r.ProjectID}}
	if !r.receipt(v, p) {
		t.Fatal("valid receipt rejected")
	}
	for _, change := range []func(*ContentVersion){
		func(v *ContentVersion) { v.Source.ProjectID = newID() }, func(v *ContentVersion) { v.Source.Kind = "task_output" }, func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.SHA256 = "" }, func(v *ContentVersion) { v.Size = 0 },
	} {
		bad := v
		change(&bad)
		if r.receipt(bad, p) {
			t.Fatal("wrong receipt")
		}
	}
	if _, err := (&Service{}).importDelivery(t.Context(), p, r); err != ErrForbidden {
		t.Fatal("agent cannot declare human upload")
	}
}
