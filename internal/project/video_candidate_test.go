package project

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestVideoCandidate(t *testing.T) {
	p, r, m := filmExample(t)
	c := videoCandidate{Project: r.Project, Expected: r.Expected, Operation: newID(), Task: "vec-20261224000000-0001", Direction: "advertisement", Frames: 243, Media: ContentRef{newID(), newID(), newID()}, Hash: strings.Repeat("b", 64)}
	v := ContentVersion{ContentRef: c.Media, OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: c.Hash, Size: 99, MIME: "video/mp4", Source: Source{Kind: "task_output", ServiceID: "video", ProjectID: c.Project, RunID: c.Task}}
	if err := c.checkVersion(p, v); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*ContentVersion){
		func(v *ContentVersion) { v.CreatedBy = newID() }, func(v *ContentVersion) { v.Source.RunID = "other" },
		func(v *ContentVersion) { v.Source.ProjectID = newID() }, func(v *ContentVersion) { v.OrganizationID = newID() },
		func(v *ContentVersion) { v.SHA256 = strings.Repeat("a", 64) }, func(v *ContentVersion) { v.Source.Kind = "user_import" },
		func(v *ContentVersion) { v.ContentRef.VersionID = newID() }, func(v *ContentVersion) { v.MIME = "image/png" },
	} {
		bad := v
		change(&bad)
		if !errors.Is(c.checkVersion(p, bad), ErrForbidden) {
			t.Fatal("accepted wrong source")
		}
	}
	req := CommitRequest{ProjectID: r.Project, ExpectedRevisionID: r.Expected, CommitID: c.Operation}
	for _, service := range []string{"", "video", "video-mcp", "video-engine-cluster"} {
		before := m
		before.RunRefs = []RunRef{{"image", "image-1"}}
		if service != "" {
			before.RunRefs = append(before.RunRefs, RunRef{service, c.Task})
		}
		plan, err := c.plan(before, req)
		if err != nil {
			t.Fatal(err)
		}
		got := plan.Manifest
		if len(got.RunRefs) != 2 || len(got.Files) != 3 || len(plan.Writes) != 1 || len(got.Selections) != 0 || got.Files[0] != m.Files[0] || got.Files[1].Content != c.Media {
			t.Fatal("incorrect manifest")
		}
		got.Files[2].Content = ContentRef{newID(), newID(), newID()}
		if err = got.Validate(); err != nil {
			t.Fatal(err)
		}
		var d contentObject
		if err = json.Unmarshal([]byte(plan.Writes[0].Text), &d); err != nil {
			t.Fatal(err)
		}
		work := objectOf(d["creative_video"])
		take := objectOf(listOf(work["takes"])[0])
		if take["status"] != "candidate" || take["file_id"] != got.Files[1].ID || len(listOf(work["packages"])) != 0 || len(listOf(work["reviews"])) != 0 {
			t.Fatal("incorrect candidate")
		}
		if _, err = c.plan(got, req); !errors.Is(err, ErrConflict) {
			t.Fatal("duplicate accepted")
		}
	}
	for _, change := range []func(*Manifest){
		func(m *Manifest) { m.Category = "video" }, func(m *Manifest) { m.DomainDocuments = []DomainDocument{{Type: "project-content", FileID: newID()}} },
		func(m *Manifest) { m.RunRefs = []RunRef{{"video", "another"}} }, func(m *Manifest) { m.Selections = []Selection{{}} },
		func(m *Manifest) { m.Files = append(m.Files, File{Path: "Old.mp4"}) },
	} {
		other := m
		change(&other)
		if _, err := c.plan(other, req); !errors.Is(err, ErrConflict) {
			t.Fatal("overwrote existing work")
		}
	}
}
