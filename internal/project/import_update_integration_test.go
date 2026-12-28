//go:build integration

package project

import (
	"errors"
	"strings"
	"testing"
)

func TestImportedWAVRevisionRecovery(t *testing.T) {
	ctx := t.Context()
	f, a, _, restart := setupPublicationIntegration(t)
	p := f.principal
	svc := restart()
	wire := newEntryWire(t, svc)
	var base Result
	if status, e := wire.call(p, "project.create", CreateRequest{CommitID: newID(), Name: "test", Category: "creative_video", EntryPath: "brief.md", EntryText: "test"}, true, &base); e != nil || status != 200 {
		t.Fatal("create", status, e)
	}
	pid := base.ProjectID
	var files []FileUpdate
	var refs []ContentRef
	for i, mime := range []string{"image/png", "video/mp4", "audio/wav"} {
		ref := ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}
		refs = append(refs, ref)
		sha := strings.Repeat(string("abc"[i]), 64)
		a.versions[ref] = ContentVersion{SchemaVersion: 2, ContentRef: ref, MIME: mime, Size: 123, CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{Kind: "user_import", ProjectID: pid}, SHA256: sha}
		files = append(files, FileUpdate{Path: "media/" + []string{"pattern.png", "motion.mp4", "silence.wav"}[i], MediaID: "vfa1_" + ref.VersionID, Role: strings.Split(mime, "/")[0], SHA256: sha})
	}
	visual, audio := files[:2], files[2:]
	request := func(rev string, updates []FileUpdate) CommitRequest {
		return CommitRequest{ProjectID: pid, ExpectedRevisionID: rev, CommitID: newID(), Changes: &Changes{UpsertFiles: &updates}}
	}
	var prev Result
	if status, e := wire.call(p, "project.commit", request(base.RevisionID, visual), true, &prev); e != nil || status != 200 {
		t.Fatal("visual", status, e)
	}
	req := request(prev.RevisionID, audio)
	original := a.versions[refs[2]]
	check := func(rev string, n int) {
		t.Helper()
		op, e := restart().Open(ctx, p, pid, rev)
		if e != nil || len(op.Manifest.Files) != n+1 {
			t.Fatal("revision", n, e)
		}
		for i, ref := range refs[:n] {
			seen := 0
			for _, file := range op.Manifest.Files {
				if file.Path == files[i].Path && file.Role == files[i].Role && file.Content == ref {
					seen++
				}
			}
			if seen != 1 {
				t.Fatal("wrong file", i)
			}
		}
	}
	check("", 2)
	for _, bad := range []func(*ContentVersion){
		func(v *ContentVersion) { v.CreatedBy = newID() },
		func(v *ContentVersion) { v.Source.Kind = "task_output" },
		func(v *ContentVersion) { v.Source.RunID = newID() },
		func(v *ContentVersion) { v.MIME = "audio/mpeg" },
		func(v *ContentVersion) { v.SHA256 = strings.Repeat("0", 64) },
		func(v *ContentVersion) { v.Size = 0 },
	} {
		v := original
		bad(&v)
		a.versions[refs[2]] = v
		if _, e := svc.Commit(ctx, p, req); !errors.Is(e, ErrForbidden) {
			t.Fatal("wrong rejection", e)
		}
		check("", 2)
	}
	a.versions[refs[2]] = original
	text := "test"
	for _, mutate := range []func(*FileUpdate){
		func(f *FileUpdate) { f.Text = &text },
		func(f *FileUpdate) { f.Content = &refs[0] },
		func(f *FileUpdate) { f.MIME = "audio/wav" },
		func(f *FileUpdate) { f.MediaID = refs[2].VersionID },
		func(f *FileUpdate) { f.SHA256 = "" },
	} {
		other, bad := files[0], files[2]
		other.Path = "media/uncommitted.png"
		mutate(&bad)
		if _, e := svc.Commit(ctx, p, request(prev.RevisionID, []FileUpdate{other, bad})); !errors.Is(e, ErrInvalid) {
			t.Fatal("mixed batch", e)
		}
		check("", 2)
	}
	var saved Result
	if status, e := wire.call(p, "project.commit", req, true, &saved); e != nil || status != 200 {
		t.Fatal("wav", status, e)
	}
	again, e := restart().Commit(ctx, p, req)
	if e != nil || again.RevisionID != saved.RevisionID {
		t.Fatal("retry", e)
	}
	if _, e = restart().Commit(ctx, p, request(prev.RevisionID, audio)); e == nil {
		t.Fatal("stale revision")
	}
	check(prev.RevisionID, 2)
	check(saved.RevisionID, 3)
	check("", 3)
	var count int
	if e := svc.db.QueryRow(ctx, "select count(*) from studio.project_revisions where project_id=$1", pid).Scan(&count); e != nil || count != 3 {
		t.Fatal("version count", count, e)
	}
}
