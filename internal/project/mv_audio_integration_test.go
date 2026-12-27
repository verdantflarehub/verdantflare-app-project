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
	draft := newID()
	for _, tc := range []struct {
		name, object, key string
		registered        bool
	}{
		{"catalog", "song/one", "one", true},
		{"first", "main", "main", false},
		{"album", "draft/" + draft, draft, false},
		{"named", "song/outro", "outro", false},
	} {
		t.Run(tc.name, func(t *testing.T) { checkMVAudioSwitch(t, tc.object, tc.key, tc.registered) })
	}
}
func checkMVAudioSwitch(t *testing.T, object, songKey string, registered bool) {
	fixture := newPublicationFixture(t)
	drama := objectOf(fixture.root["ai_short_drama"])
	drama["episodes"] = []any{contentObject{"key": "ep01", "title": "第一集", "scenes": []any{}}}
	cueID := newID()
	cue := dramaTextEdit{Kind: "score", Key: "score_" + strings.ReplaceAll(cueID, "-", ""), Episode: "ep01", Text: "片尾"}
	if err := cue.addScore(drama, cueID); err != nil {
		t.Fatal(err)
	}
	f, content, _, restart := setupPublicationSource(t, fixture)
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
	if registered {
		song = commitProjectContent(t, s, p, song.ProjectID, song.RevisionID, song.Manifest, contentObject{
			"schema_version": 1, "kind": "project-content", "category": "music", "music": contentObject{"songs": []any{contentObject{"key": "one", "title": "片尾"}}},
		})
	}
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
	// The drama deliberately links A after the music project has advanced to B.
	score := scoreSourceRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID, CommitID: newID()}
	score.Changes.Source = &scoreSource{Key: cue.Key, ProjectID: first.ProjectID, RevisionID: first.RevisionID, SongKey: songKey}
	linked := verifyScoreLink(t, wire, p, score, restart)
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
	var episode OpenResult
	call("open", OpenRequest{ProjectID: f.source.ProjectID}, &episode)
	if episode.RevisionID != linked.RevisionID || episode.ParentRevisionID != f.source.RevisionID {
		t.Fatal("changed score revision")
	}
	if !bytes.Equal(content.bytes[f.source.Manifest.Files[0].Content], publicationJSON(t, f.root)) {
		t.Fatal("original drama changed")
	}
	uniqueDramaObject(drama["globals"], cue.Key)["music_source"] = contentObject{"project_id": first.ProjectID, "revision_id": first.RevisionID, "song_key": songKey}
	if !bytes.Equal(content.bytes[episode.Manifest.Files[0].Content], publicationJSON(t, f.root)) {
		t.Fatal("wrong cue, episode or source")
	}
	var plain, scored ListResult
	call("list", ListRequest{Category: "ai_short_drama"}, &plain)
	if len(plain.Items) != 1 || plain.Items[0].MusicUses != nil {
		t.Fatal("unscoped request")
	}
	scope := ListRequest{Category: "ai_short_drama", IncludeMusicUsesOf: song.ProjectID}
	call("list", scope, &scored)
	if len(scored.Items) != 1 || scored.Items[0].ProjectID != episode.ProjectID || scored.Items[0].MusicUses == nil || len(*scored.Items[0].MusicUses) != 1 {
		t.Fatal("missing cue")
	}
	u := (*scored.Items[0].MusicUses)[0]
	if u.Kind != "score" || u.RevisionID != first.RevisionID || u.SongKey != songKey || u.Key != cue.Key || u.Name != "片尾" || len(u.Episodes) != 1 || u.Episodes[0] != "第一集" {
		t.Fatal("wrong score usage")
	}
	video := ListRequest{Category: "creative_video", IncludeMusicUsesOf: song.ProjectID, Limit: 2}
	for _, count := range []int{2, 1} {
		var page ListResult
		if status, err := wire.call(p, "project.list", video, false, &page); err != nil || status != 200 || len(page.Items) != count || (page.NextCursor == "") != (count == 1) {
			t.Fatal("video page", status, err)
		}
		for _, item := range page.Items {
			if item.MusicUses == nil || len(*item.MusicUses) != 0 || item.SourceWork == nil || item.SourceWork.ProjectID != song.ProjectID || item.ProjectID <= video.Cursor {
				t.Fatal("duplicate or missing MV source")
			}
		}
		video.Cursor = page.NextCursor
	}
	deleted := true
	for _, bad := range []ListRequest{{IncludeMusicUsesOf: song.ProjectID}, {Category: "ai_short_drama", IncludeMusicUsesOf: film.ProjectID}, {Category: "creative_video", Deleted: &deleted, IncludeMusicUsesOf: song.ProjectID}} {
		if _, err := s.List(ctx, p, bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid scope", err)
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
	score.ExpectedRevisionID = linked.RevisionID
	score.CommitID = newID()
	score.Changes.Source.RevisionID = song.RevisionID
	content.fail = true
	if _, err := s.dashboardScoreSource(ctx, p, score); !errors.Is(err, ErrDependency) {
		t.Fatal("score interruption", err)
	}
	content.fail = false
	if _, err := s.db.Exec(ctx, "DELETE FROM studio.project_members WHERE organization_id=$1 AND project_id=$2 AND subject_id=$3", p.OrganizationID, song.ProjectID, p.SubjectID); err != nil {
		t.Fatal(err)
	}
	if status, err := wire.call(p, "project.list", scope, false, nil); err != nil || status != 403 {
		t.Fatal("revoked usage", status, err)
	}
	if _, err := s.dashboardMVAudio(ctx, p, req); !errors.Is(err, ErrForbidden) {
		t.Fatal("revoked", err)
	}
	if _, err := restart().resume(ctx, p, score.ProjectID, score.CommitID); !errors.Is(err, ErrForbidden) {
		t.Fatal("link resumed after revocation", err)
	}
	if _, err := s.dashboardScoreSource(ctx, p, score); !errors.Is(err, ErrForbidden) {
		t.Fatal("score source revoked", err)
	}
	call("open", OpenRequest{ProjectID: f.source.ProjectID}, &episode)
	if episode.RevisionID != linked.RevisionID {
		t.Fatal("revoked song replaced cue")
	}
	var unchanged OpenResult
	call("open", OpenRequest{ProjectID: other.ProjectID}, &unchanged)
	if unchanged.RevisionID != other.RevisionID {
		t.Fatal("changed other film")
	}
}

func verifyScoreLink(t *testing.T, wire *entryWire, p Principal, score scoreSourceRequest, restart func() *Service) Result {
	t.Helper()
	ctx := t.Context()
	src := *score.Changes.Source
	for _, change := range []func(*scoreSource){
		func(a *scoreSource) { a.Key = "hall" },
		func(a *scoreSource) { a.SongKey = "absent" },
		func(a *scoreSource) { a.RevisionID = score.ExpectedRevisionID },
		func(a *scoreSource) { a.ProjectID = score.ProjectID },
	} {
		bad := src
		change(&bad)
		r := score
		r.Changes.Source = &bad
		if status, err := wire.call(p, "project.edit", r, false, nil); err != nil || (status != 400 && status != 404) {
			t.Fatal("invalid source", status, err)
		}
	}
	mixed := map[string]any{"project_id": score.ProjectID, "expected_revision_id": score.ExpectedRevisionID, "commit_id": score.CommitID, "changes": map[string]any{"set_score_source": src, "set_metadata": map[string]string{"name": "other"}}}
	if status, err := wire.call(p, "project.edit", mixed, false, nil); err != nil || status != 400 {
		t.Fatal("mixed edit", status, err)
	}
	var linked Result
	if status, err := wire.call(p, "project.edit", score, false, &linked); err != nil || status != 200 {
		t.Fatal("link", status, err)
	}
	replay, err := restart().dashboardScoreSource(ctx, p, score)
	if err != nil || replay.RevisionID != linked.RevisionID {
		t.Fatal("link replay", err)
	}
	var state CommitStatus
	if status, err := wire.call(p, "project.commit_status", StatusRequest{ProjectID: score.ProjectID, CommitID: score.CommitID}, true, &state); err != nil || status != 200 {
		t.Fatal("score receipt", status, err)
	}
	hash, _ := digest(score)
	if state.State != "committed" || state.RequestHash != hash || state.Result == nil || state.Result.RevisionID != linked.RevisionID {
		t.Fatal("wrong score receipt")
	}
	if len(publicationJSON(t, score)) > 512 {
		t.Fatal("score payload too large")
	}
	score.CommitID = newID()
	if _, err := restart().dashboardScoreSource(ctx, p, score); !errors.Is(err, ErrConflict) {
		t.Fatal("stale score", err)
	}
	return linked
}
