//go:build integration

package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// Real Project HTTP, MCP, revision storage and restart recovery. The media
// metadata and external transports come from setupPublicationIntegration.
func TestMVAudioSwitchSingleFilm(t *testing.T) {
	f, content, _, restart := setupPublicationIntegration(t)
	s := restart()
	ctx, p := t.Context(), f.principal
	p.ReviewOrigin = "human_interactive"
	wire := newEntryWire(t, s)
	call := func(name string, args, out any) {
		t.Helper()
		p.RequestID = newID()
		if status, err := wire.call(p, "project."+name, args, true, out); err != nil || status != 200 {
			t.Fatal(name, status, err)
		}
	}
	var song Result
	call("create", CreateRequest{CommitID: newID(), Name: "同曲", Category: "music", ProductionFormat: "song", EntryPath: "song.md", EntryText: "旋律"}, &song)
	const object = "song/one"
	edit := func(op WorkbenchChange) {
		t.Helper()
		board, _ := readWorkbench(song.Manifest)
		op.Base = board[object][op.Field].Version
		next, err := s.DashboardEdit(ctx, p, CommitRequest{ProjectID: song.ProjectID, ExpectedRevisionID: song.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &[]WorkbenchChange{op}}})
		if err != nil {
			t.Fatal(op.Field, err)
		}
		song = next
	}
	choose := func() {
		t.Helper()
		ref := ContentRef{newID(), newID(), newID()}
		v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: 120, MIME: "audio/wav", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: strings.Repeat("c", 64), Source: Source{ProjectID: song.ProjectID, Kind: "user_import"}}
		content.versions[ref] = v
		media := "vfa1_" + ref.VersionID
		edit(WorkbenchChange{Object: object, Field: "reference", Action: "attach", Value: &media, SHA256: v.SHA256})
		board, _ := readWorkbench(song.Manifest)
		file := board[object]["reference"].Value
		edit(WorkbenchChange{Object: object, Field: "selected", Action: "edit", Value: &file})
	}
	choose()
	first := song
	makeFilm := func() Result {
		t.Helper()
		var film Result
		call("create", CreateRequest{CommitID: newID(), Name: "同名", Category: "creative_video", ProductionFormat: "mv", EntryPath: "brief.md", EntryText: "拍摄", SourceWork: &SourceWork{first.ProjectID, first.RevisionID, object}}, &film)
		return film
	}
	film, other, noDoc := makeFilm(), makeFilm(), makeFilm()
	choose()
	a := mvAudioChange{song.ProjectID, object, first.RevisionID, song.RevisionID}
	original, err := a.selected(first.Manifest, first.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := creativeFixture(t)
	objectOf(root["creative_video"])["music_source"] = original
	body := string(dramaBytes(t, root))
	fid := newID()
	brief, err := s.DashboardEdit(ctx, p, CommitRequest{ProjectID: film.ProjectID, ExpectedRevisionID: film.RevisionID, CommitID: newID(), Changes: &Changes{
		UpsertFiles:     &[]FileUpdate{{ID: fid, Path: "project-content.json", Role: "domain", MIME: "application/json", Text: &body}},
		DomainDocuments: &[]DomainDocument{{Type: "project-content", FileID: fid}},
	}})
	if err != nil {
		t.Fatal("brief", err)
	}
	req := mvAudioRequest{ProjectID: brief.ProjectID, ExpectedRevisionID: brief.RevisionID, CommitID: newID()}
	req.Changes.Audio = &a
	if status, err := wire.call(p, "project.edit", req, false, nil); err != nil || status != 403 {
		t.Fatal("agent", status, err)
	}
	b, _ := json.Marshal(req)
	submit := func() (*http.Response, error) {
		r, err := http.NewRequest("POST", wire.server.URL+"/internal/v1/project/edit", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		for key, v := range map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + entryToken, "X-Organization-Id": p.OrganizationID, "X-User-Id": p.SubjectID, "X-Request-Id": newID(), "X-Review-Origin": "human_interactive"} {
			r.Header.Set(key, v)
		}
		return wire.server.Client().Do(r)
	}
	content.fail = true
	if _, err := s.dashboardMVAudio(ctx, p, req); !errors.Is(err, ErrDependency) {
		t.Fatal("interruption", err)
	}
	content.fail = false
	s = restart()
	wire = newEntryWire(t, s)
	res, err := submit()
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var updated Result
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&updated) != nil {
		t.Fatal("resume", res.StatusCode)
	}
	replay, err := s.dashboardMVAudio(ctx, p, req)
	if err != nil || replay.RevisionID != updated.RevisionID {
		t.Fatal("replay", err)
	}
	var state CommitStatus
	call("commit_status", StatusRequest{ProjectID: film.ProjectID, CommitID: req.CommitID}, &state)
	hash, _ := digest(req)
	if state.State != "committed" || state.RequestHash != hash || state.Result == nil || state.Result.RevisionID != updated.RevisionID {
		t.Fatal("receipt")
	}
	for _, row := range []struct {
		film  Result
		rev   string
		music string
	}{{updated, "", a.To}, {brief, brief.RevisionID, a.From}, {other, "", a.From}} {
		var opened OpenResult
		call("open", OpenRequest{ProjectID: row.film.ProjectID, RevisionID: row.rev}, &opened)
		var link SourceWork
		if opened.RevisionID != row.film.RevisionID || json.Unmarshal(opened.Manifest.Extensions[sourceWorkKey], &link) != nil || link.RevisionID != row.music || link.Object != object {
			t.Fatal("wrong MV or revision")
		}
		if row.film.ProjectID == brief.ProjectID {
			work, err := s.readCreativeRevision(ctx, p, opened.Manifest, opened.RevisionID)
			if err != nil || objectOf(work["music_source"])["revision_id"] != row.music {
				t.Fatal("wrong brief", err)
			}
		}
	}
	req.ProjectID = noDoc.ProjectID
	req.ExpectedRevisionID = noDoc.RevisionID
	req.CommitID = newID()
	if next, err := s.dashboardMVAudio(ctx, p, req); err != nil || len(next.Manifest.DomainDocuments) != 0 {
		t.Fatal("no brief", err)
	}
	req.ProjectID = other.ProjectID
	req.ExpectedRevisionID = other.RevisionID
	req.CommitID = newID()
	choose()
	if _, err := s.dashboardMVAudio(ctx, p, req); !errors.Is(err, ErrConflict) {
		t.Fatal("song changed after comparison", err)
	}
	a.To = song.RevisionID
	req.CommitID = newID()
	if _, err := s.db.Exec(ctx, "DELETE FROM studio.project_members WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3", p.OrganizationID, song.ProjectID, p.SubjectID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.dashboardMVAudio(ctx, p, req); !errors.Is(err, ErrForbidden) {
		t.Fatal("revoked", err)
	}
	var unchanged OpenResult
	call("open", OpenRequest{ProjectID: other.ProjectID}, &unchanged)
	if unchanged.RevisionID != other.RevisionID {
		t.Fatal("changed other film")
	}
}
