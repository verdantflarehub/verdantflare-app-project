//go:build integration

package project

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestWorkbenchMedia(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { checkWorkbenchMedia(t, "") })
	t.Run("order", func(t *testing.T) { checkWorkbenchMedia(t, "image_order_"+strings.Repeat("c", 32)) })
}

func checkWorkbenchMedia(t *testing.T, order string) {
	f, content, _, restart := setupPublicationIntegration(t)
	s := restart()
	ctx := t.Context()
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	wire := newEntryWire(t, s)
	var project Result
	if status, e := wire.call(p, "project.create", CreateRequest{CommitID: newID(), Name: "图像", Category: "image", ProductionFormat: "poster", EntryPath: "brief.md", EntryText: "图片"}, true, &project); e != nil || status != 200 {
		t.Fatal(status, e)
	}
	ref := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + ref.VersionID
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: 120, MIME: "image/png", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: strings.Repeat("a", 64), Source: Source{ProjectID: project.ProjectID, Kind: "user_import"}}
	op := []WorkbenchChange{{Object: "main", Field: "reference", Action: "attach", Value: &media, SHA256: v.SHA256}}
	r := CommitRequest{ProjectID: project.ProjectID, ExpectedRevisionID: project.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &op}}
	other := v
	other.CreatedBy = newID()
	content.versions[ref] = other
	if _, err := s.DashboardEdit(ctx, p, r); !errors.Is(err, ErrForbidden) {
		t.Fatal("wrong owner", err)
	}
	content.versions[ref] = v
	if _, err := s.Commit(ctx, p, r); !errors.Is(err, ErrForbidden) {
		t.Fatal("machine attached", err)
	}
	saved, err := s.DashboardEdit(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	if replay, e := restart().DashboardEdit(ctx, p, r); e != nil || replay.RevisionID != saved.RevisionID {
		t.Fatal("replay", e)
	}
	w, _ := readWorkbench(saved.Manifest)
	if len(saved.Manifest.Files) != 2 || w["main"]["reference"].FileVersion != ref.VersionID {
		t.Fatal("reference missing")
	}
	ref.VersionID = newID()
	media = "vfa1_" + ref.VersionID
	v.ContentRef = ref
	v.Source.Kind = "task_output"
	v.Source.ServiceID = "image"
	v.Source.RunID = "imgtask-1234567890123456"
	content.versions[ref] = v
	op[0].Field = "selected"
	op[0].TaskID = "other"
	r.ExpectedRevisionID = saved.RevisionID
	r.CommitID = newID()
	if _, e := s.DashboardEdit(ctx, p, r); !errors.Is(e, ErrForbidden) {
		t.Fatal("different task", e)
	}
	op[0].TaskID = v.Source.RunID
	if _, e := s.DashboardEdit(ctx, p, r); !errors.Is(e, ErrConflict) {
		t.Fatal("missing task basis", e)
	}
	edit := func(parent Result, key, field, value, base string) Result {
		t.Helper()
		changes := []WorkbenchChange{{Object: key, Field: field, Action: "edit", Value: &value, Base: base}}
		out, e := s.DashboardEdit(ctx, p, CommitRequest{ProjectID: project.ProjectID, ExpectedRevisionID: parent.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &changes}})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	basis := edit(saved, "main", "prompt", "初稿", "")
	b, _ := readWorkbench(basis.Manifest)
	if order != "" {
		v.Source.RunID = order
		content.versions[ref] = v
	}
	second := v
	second.ContentRef = ContentRef{newID(), newID(), newID()}
	second.SHA256 = strings.Repeat("b", 64)
	secondMedia := "vfa1_" + second.VersionID
	content.versions[second.ContentRef] = second
	task := op[0].TaskID
	receipt, _ := json.Marshal(map[string]any{
		"orderId": order, "revision": basis.RevisionID, "versions": generationInputs("image", b["main"]),
		"status": "completed", "taskId": op[0].TaskID, "outputs": []map[string]string{{"artifactId": media, "sha256": v.SHA256}, {"artifactId": secondMedia, "sha256": second.SHA256}},
	})
	recorded := edit(basis, "main", "generation", string(receipt), "")
	otherObject := edit(recorded, "draft/another", "prompt", "其他画面", "")
	op[0].Field = "candidate"
	r.ExpectedRevisionID = otherObject.RevisionID
	r.CommitID = newID()
	if order != "" {
		wrong := v
		wrong.Source.RunID = "image_order_" + strings.Repeat("d", 32)
		content.versions[ref] = wrong
		if _, e := s.DashboardEdit(ctx, p, r); !errors.Is(e, ErrForbidden) {
			t.Fatal("wrong order", e)
		}
		content.versions[ref] = v
		r.CommitID = newID()
	}
	archived, e := s.DashboardEdit(ctx, p, r)
	if e != nil {
		t.Fatal(e)
	}
	archivedBoard, _ := readWorkbench(archived.Manifest)
	candidate := archivedBoard["main"]["candidate"]
	if candidate.FileVersion != ref.VersionID {
		t.Fatal("wrong candidate")
	}
	op[0] = WorkbenchChange{Object: "main", Field: "selected", Action: "edit", Value: &candidate.Value}
	r.ExpectedRevisionID = archived.RevisionID
	r.CommitID = newID()
	adopted, err := s.DashboardEdit(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	w, _ = readWorkbench(adopted.Manifest)
	if len(adopted.Manifest.Files) != 3 || len(adopted.Manifest.RunRefs) != 1 || w["main"]["selected"].FileVersion != ref.VersionID {
		t.Fatal("lost task or selected file")
	}
	// Looking at the sibling archives it without replacing the human choice.
	op[0] = WorkbenchChange{Object: "main", Field: "candidate", Action: "attach", Base: candidate.Version, Value: &secondMedia, SHA256: second.SHA256, TaskID: task}
	r.ExpectedRevisionID, r.CommitID = adopted.RevisionID, newID()
	both, err := restart().DashboardEdit(ctx, p, r)
	if err != nil {
		t.Fatal("second archive", err)
	}
	current, _ := readWorkbench(both.Manifest)
	otherCandidate := current["main"]["candidate"]
	if otherCandidate.FileVersion != second.VersionID || current["main"]["selected"].FileVersion != ref.VersionID {
		t.Fatal("view changed selection")
	}
	op[0] = WorkbenchChange{Object: "main", Field: "selected", Action: "edit", Base: w["main"]["selected"].Version, Value: &otherCandidate.Value}
	r.ExpectedRevisionID, r.CommitID = both.RevisionID, newID()
	p.RequestID = newID()
	if status, e := wire.call(p, "project.commit", r, true, nil); status != 403 || e != nil {
		t.Fatal("machine selected sibling", status, e)
	}
	r.CommitID = newID()
	switched, err := restart().DashboardEdit(ctx, p, r)
	if err != nil {
		t.Fatal("switch to second", err)
	}
	reopen := func(rev, want string) map[string]workField {
		t.Helper()
		var opened OpenResult
		p.RequestID = newID()
		if status, e := wire.call(p, "project.open", OpenRequest{ProjectID: project.ProjectID, RevisionID: rev}, true, &opened); status != 200 || e != nil {
			t.Fatal("reopen", status, e)
		}
		data, e := readWorkbench(opened.Manifest)
		row := data["main"]
		if e != nil || row["selected"].FileVersion != want || len(row["generation"].CandidateInputs) != 2 || len(opened.Manifest.Files) != 4 || len(opened.Manifest.RunRefs) != 1 {
			t.Fatal("lost selection or originals", e)
		}
		return row
	}
	after := reopen("", second.VersionID)
	reopen(both.RevisionID, ref.VersionID)
	restored := edit(switched, "main", "selected", candidate.Value, after["selected"].Version)
	reopen("", ref.VersionID)
	w, _ = readWorkbench(restored.Manifest)
	revised := edit(restored, "main", "prompt", "修改构图", b["main"]["prompt"].Version)
	op[0].Base = w["main"]["selected"].Version
	r.ExpectedRevisionID = revised.RevisionID
	r.CommitID = newID()
	if _, e := s.DashboardEdit(ctx, p, r); !errors.Is(e, ErrConflict) {
		t.Fatal("obsolete result selected", e)
	}
	// A new receipt cannot claim the same two versions merely by listing them.
	replacement := strings.Replace(string(receipt), task, "imgtask-0000000000000000", 1)
	next := edit(revised, "main", "generation", replacement, w["main"]["generation"].Version)
	if len(reopen(next.RevisionID, ref.VersionID)["generation"].VerifiedOutputs) != 0 {
		t.Fatal("inherited verification from previous receipt")
	}

}

func TestWorkbenchScriptPreviewMCP(t *testing.T) {
	f, _, _, restart := setupPublicationIntegration(t)
	s := restart()
	p := f.principal
	calls := 0
	s.rewriter = &textRewriter{org: p.OrganizationID, model: "test", endpoint: "https://example.invalid/v1", client: &http.Client{Transport: rewriteTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		input, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(input), "故事大纲") || strings.Contains(string(input), "另一稿的台词") {
			t.Fatal("scope")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"试写结果"}}]}`))}, nil
	})}}
	wire := newEntryWire(t, s)
	call := func(tool string, args, out any, want int) {
		t.Helper()
		p.RequestID = newID()
		status, err := wire.call(p, "project."+tool, args, true, out)
		if status != want || err != nil {
			t.Fatal(tool, status, err)
		}
	}
	var created, saved Result
	call("create", CreateRequest{CommitID: newID(), Name: "试写", Category: "script", ProductionFormat: "batch", EntryPath: "brief.md", EntryText: "文字"}, &created, 200)
	a, b, c := "故事大纲", "第二稿", "另一稿的台词"
	ops := []WorkbenchChange{{Object: "main", Field: "outline", Action: "draft", Value: &a}, {Object: "draft/two", Field: "title", Action: "draft", Value: &b}, {Object: "draft/three", Field: "prompt", Action: "draft", Value: &c}}
	call("commit", CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: created.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}, &saved, 200)
	req := rewriteRequest{ProjectID: saved.ProjectID, Revision: saved.RevisionID, Operation: newID(), Instruction: "写第一场"}
	req.Target.Kind = "script_draft"
	req.Target.Key = "draft/two"
	var preview struct{ Text string }
	call("drama_rewrite", req, &preview, 200)
	if preview.Text != "试写结果" || calls != 1 {
		t.Fatal("missing preview")
	}
	var opened OpenResult
	call("open", OpenRequest{ProjectID: created.ProjectID}, &opened, 200)
	if opened.RevisionID != saved.RevisionID {
		t.Fatal("preview mutated draft")
	}
	req.Revision = created.RevisionID
	call("drama_rewrite", req, nil, 409)
	if calls != 1 {
		t.Fatal("stale model request")
	}
	group := "draft/" + newID() + "/story/"
	first, second := group+"01", group+"02"
	content := "试写结果"
	ops = []WorkbenchChange{{Object: first, Field: "outline", Action: "draft", Value: &a}, {Object: first, Field: "scenes", Action: "draft", Value: &content}, {Object: second, Field: "outline", Action: "draft", Value: &a}}
	var batch Result
	call("commit", CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: saved.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}, &batch, 200)
	req.Target.Kind = "script_outline"
	req.Target.Key = second
	req.Operation, req.Revision = newID(), batch.RevisionID
	call("drama_rewrite", req, nil, 422)
	ops = []WorkbenchChange{{Object: second, Field: "scenes", Action: "draft", Value: &content}}
	attempt := CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: batch.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	call("commit", attempt, nil, 422)
	call("open", OpenRequest{ProjectID: created.ProjectID}, &opened, 200)
	if opened.RevisionID != batch.RevisionID || calls != 2 {
		t.Fatal("duplicate mutated batch or reissued model request")
	}
	content = "结局不同的新方案"
	attempt.CommitID = newID()
	call("commit", attempt, &saved, 200)

}

func TestWorkbenchFinalHandoffMCP(t *testing.T) {
	f, _, _, restart := setupPublicationIntegration(t)
	s := restart()
	p := f.principal
	wire := newEntryWire(t, s)
	call := func(name string, args, out any) {
		t.Helper()
		p.RequestID = newID()
		if status, e := wire.call(p, "project."+name, args, true, out); e != nil || status != 200 {
			t.Fatal(name, status, e)
		}
	}
	var script Result
	call("create", CreateRequest{CommitID: newID(), Name: "独立稿", Category: "script", ProductionFormat: "original", EntryPath: "review.md", EntryText: "故事"}, &script)
	text := "正文第一版"
	ops := []WorkbenchChange{{Object: "main", Action: "draft", Field: "prompt", Value: &text}}
	draft := CommitRequest{ProjectID: script.ProjectID, ExpectedRevisionID: script.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	call("commit", draft, &script)
	ops = []WorkbenchChange{{Object: "main", Action: "edit", Field: "final", Value: &draft.CommitID}}
	approval := CommitRequest{ProjectID: script.ProjectID, ExpectedRevisionID: script.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	if _, err := s.DashboardEdit(t.Context(), p, approval); !errors.Is(err, ErrForbidden) {
		t.Fatal("human origin required", err)
	}
	p.ReviewOrigin = "human_interactive"
	final, err := s.DashboardEdit(t.Context(), p, approval)
	if err != nil {
		t.Fatal(err)
	}
	source := SourceWork{ProjectID: script.ProjectID, RevisionID: final.RevisionID, Object: "main"}
	create := CreateRequest{CommitID: newID(), Category: "ai_short_drama", Name: "影视项目", EntryPath: "review.md", EntryText: "试拍", ProductionFormat: "film", SourceWork: &source}
	var film, replay Result
	call("create", create, &film)
	call("create", create, &replay)
	if film.ProjectID != replay.ProjectID || film.RevisionID != replay.RevisionID {
		t.Fatal("duplicate handoff")
	}
	var page struct {
		Items []ListItem `json:"items"`
	}
	call("list", ListRequest{Category: "ai_short_drama", Limit: 100}, &page)
	for _, item := range page.Items {
		if item.ProjectID == film.ProjectID && item.SourceWork != nil && *item.SourceWork == source {
			return
		}
	}
	t.Fatal("fixed source missing on list")
}

func TestImportedMVTrackAdmission(t *testing.T) {
	f, content, _, restart := setupPublicationIntegration(t)
	s := restart()
	ctx, p := t.Context(), f.principal
	p.ReviewOrigin = "human_interactive"
	wire := newEntryWire(t, s)
	var movie Result
	if status, e := wire.call(p, "project.create", CreateRequest{CommitID: newID(), Name: "片", Category: "creative_video", ProductionFormat: "mv", EntryPath: "brief.md", EntryText: "片"}, true, &movie); e != nil || status != 200 {
		t.Fatal(status, e)
	}
	ref := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + ref.VersionID
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: 128, MIME: "image/png", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: strings.Repeat("b", 64), Source: Source{ProjectID: movie.ProjectID, Kind: "user_import"}}
	ops := []WorkbenchChange{{Object: mvAudioObject, Field: "reference", Action: "attach", Value: &media, SHA256: v.SHA256}}
	r := CommitRequest{ProjectID: movie.ProjectID, ExpectedRevisionID: movie.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	content.versions[ref] = v
	if _, err := s.DashboardEdit(ctx, p, r); !errors.Is(err, ErrInvalid) {
		t.Fatal("image accepted as MV audio", err)
	}
	v.MIME = "audio/wav"
	content.versions[ref] = v
	r.CommitID = newID()
	saved, err := s.DashboardEdit(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	track, err := importedTrack(saved.Manifest)
	if err != nil || track.FileVersion != ref.VersionID {
		t.Fatal(err, track)
	}
	source := contentObject{"kind": "project_file", "project_id": movie.ProjectID, "revision_id": saved.RevisionID, "file_id": track.Value,
		"content_ref": contentObject{"store_id": ref.StoreID, "artifact_id": ref.ArtifactID, "version_id": ref.VersionID}}
	if err := s.checkCreativeMusicSource(ctx, p, saved.Manifest, source, false); err != nil {
		t.Fatal(err)
	}
	if err := s.checkCreativeMusicSource(ctx, p, saved.Manifest, source, true); err != nil {
		t.Fatal(err)
	}
	source["revision_id"] = movie.RevisionID
	if err := s.checkCreativeMusicSource(ctx, p, saved.Manifest, source, true); err == nil {
		t.Fatal("source drift")
	}
}

func TestFirstShotSuggestionCommitAndReplay(t *testing.T) {
	f, _, _, restart := setupPublicationIntegration(t)
	s := restart()
	ctx := t.Context()
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	wire := newEntryWire(t, s)
	var project Result
	if status, e := wire.call(p, "project.create", CreateRequest{CommitID: newID(), Name: "雨夜", Category: "ai_short_drama", ProductionFormat: "series", EntryPath: "brief.md", EntryText: "接绳"}, true, &project); e != nil || status != 200 {
		t.Fatal(status, e)
	}
	req := func(rev string, changes ...WorkbenchChange) CommitRequest {
		return CommitRequest{ProjectID: project.ProjectID, ExpectedRevisionID: rev, CommitID: newID(), Changes: &Changes{Workbench: &changes}}
	}
	const a, b, other = "shot/E2/S1/SH003", "shot/E2/S1/SH002", "shot/E1/S1/SH003"
	one, empty := "1", ""
	initial := req(project.RevisionID,
		WorkbenchChange{Object: a, Field: "first", Action: "edit", Value: &empty},
		WorkbenchChange{Object: b, Field: "first", Action: "edit", Value: &one},
		WorkbenchChange{Object: other, Field: "first", Action: "edit", Value: &one})
	saved, err := s.DashboardEdit(ctx, p, initial)
	if err != nil {
		t.Fatal(err)
	}
	var proposed Result
	suggest := req(saved.RevisionID, WorkbenchChange{Object: a, Field: "first", Action: "suggest", Value: &one, Base: initial.CommitID, Reason: "拍摄接点", Impact: "首拍换镜"})
	p.RequestID = newID()
	if status, e := wire.call(p, "project.commit", suggest, true, &proposed); e != nil || status != 200 {
		t.Fatal(status, e)
	}
	accept := WorkbenchChange{Object: a, Field: "first", Action: "adopt", Base: initial.CommitID, Suggestion: suggest.CommitID}
	if _, err := s.DashboardEdit(ctx, p, req(proposed.RevisionID, accept)); !errors.Is(err, ErrConflict) {
		t.Fatal("second first shot", err)
	}
	swap := req(proposed.RevisionID, accept, WorkbenchChange{Object: b, Field: "first", Action: "edit", Base: initial.CommitID, Value: &empty})
	result, err := s.DashboardEdit(ctx, p, swap)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := restart().DashboardEdit(ctx, p, swap)
	if err != nil || result.RevisionID != replay.RevisionID {
		t.Fatal("replay", err)
	}
	w, err := readWorkbench(replay.Manifest)
	if err != nil || w[a]["first"].Value != "1" || w[b]["first"].Value != "" || w[other]["first"].Value != "1" || w[other]["first"].Version != initial.CommitID || len(w[a]["first"].Suggestions) != 0 {
		t.Fatal("wrong first after reload", err)
	}
}

// Simulate another editor saving between the manifest read and Open's
// final membership/head check without relying on goroutine timing.
type changeDuringManifestRead struct {
	*integrationArtifact
	target ContentRef
	change func()
}

func (a *changeDuringManifestRead) Read(ctx context.Context, p Principal, ref ContentRef, access Access, max int64) ([]byte, error) {
	data, err := a.integrationArtifact.Read(ctx, p, ref, access, max)
	if err == nil && ref == a.target && a.change != nil {
		change := a.change
		a.change = nil
		change()
	}
	return data, err
}

func TestWorkbenchProductionReadWithSavedDocument(t *testing.T) {
	f, content, _, restart := setupPublicationIntegration(t)
	s := restart()
	wire := newEntryWire(t, s)
	owner := f.principal
	call := func(actor Principal, tool string, args any, status int, out any) {
		t.Helper()
		actor.RequestID = newID()
		got, err := wire.call(actor, "project."+tool, args, true, out)
		if err != nil || got != status {
			t.Fatalf("%s: HTTP %d, want %d: %v", tool, got, status, err)
		}
	}
	var project Result
	call(owner, "create", CreateRequest{CommitID: newID(), Name: "开场", Category: "creative_video", ProductionFormat: "ad", EntryPath: "brief.md", EntryText: "试排"}, 200, &project)
	read := filmRead{project.ProjectID}
	check := func(revision string) {
		t.Helper()
		var result map[string]json.RawMessage
		call(owner, "production_read", read, 200, &result)
		if string(result["production"]) != "null" || string(result["project_id"]) != `"`+project.ProjectID+`"` || string(result["revision"]) != `"`+revision+`"` {
			t.Fatal("expected an explicit empty production at the requested project's current revision")
		}
	}
	check(project.RevisionID)
	root, _ := creativeFixture(t)
	objectOf(root["creative_video"])["direction"] = "advertisement"
	text := string(dramaBytes(t, root))
	file := FileUpdate{ID: newID(), Path: "project-content.json", Role: "domain", Text: &text, MIME: "application/json"}
	edit := CommitRequest{ProjectID: project.ProjectID, ExpectedRevisionID: project.RevisionID, CommitID: newID(), Changes: &Changes{
		UpsertFiles: &[]FileUpdate{file}, DomainDocuments: &[]DomainDocument{{Type: "project-content", FileID: file.ID}},
	}}
	var saved Result
	t.Setenv("PROJECT_CONTENT_CACHE_DIR", t.TempDir())
	reader := restart()
	reader.content = &changeDuringManifestRead{integrationArtifact: content, target: project.ManifestRef, change: func() {
		var err error
		saved, err = s.DashboardEdit(t.Context(), owner, edit)
		if err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := reader.loadProduction(t.Context(), owner, project.ProjectID, true); !errors.Is(err, ErrConflict) || saved.RevisionID == "" {
		t.Fatal("mixed two project revisions during progress read", err)
	}
	check(saved.RevisionID)
	other := owner
	other.SubjectID = newID()
	call(other, "production_read", read, 403, nil)
	op := filmApply{Project: project.ProjectID, Expected: saved.RevisionID, Operation: newID(), Action: "sequence", Reason: "检查原稿保护",
		Sequence: &filmSequence{Script: "海面", Preparation: "岸边", Shots: []filmBoard{{"A", "潮起", 120}, {"B", "潮落", 120}}}}
	call(owner, "production_apply", op, 409, nil)
	check(saved.RevisionID)
	latest, err := restart().Open(t.Context(), owner, project.ProjectID, "")
	if err != nil || latest.RevisionID != saved.RevisionID || latest.ManifestRef != saved.ManifestRef || latest.ProductionPhase != "" {
		t.Fatal("query or rejected shoot changed the saved project", err)
	}
}

func TestDirectorTraceMCP(t *testing.T) {
	f, _, _, restart := setupPublicationIntegration(t)
	wire := newEntryWire(t, restart())
	p := f.principal
	call := func(name string, in, out any) {
		t.Helper()
		p.RequestID = newID()
		status, err := wire.call(p, "project."+name, in, true, out)
		if status != 200 || err != nil {
			t.Fatal(name, status, err)
		}
	}
	event := directorEvent{Shot: "SH003", Take: "A", Role: "director-drama", Step: "recommended", Plan: strings.Repeat("b", 64)}
	text := filmJSON(directorBatch{Version: "1.0.0", Events: []directorEvent{event}})
	commit := newID()
	up := []FileUpdate{{Path: traceDir + commit + ".json", Role: "document", MIME: "application/json", Text: &text}}
	var saved Result
	call("commit", CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: f.source.RevisionID, CommitID: commit, Changes: &Changes{UpsertFiles: &up}}, &saved)
	var result struct {
		Records  []traceRow `json:"records"`
		Evidence string     `json:"evidence"`
	}
	call("director_trace_list", TraceQuery{ProjectID: f.source.ProjectID, Shot: event.Shot}, &result)
	if result.Evidence != "client_report_only" || len(result.Records) != 1 || result.Records[0].Revision != saved.RevisionID || len(result.Records[0].Report.Events) != 1 || result.Records[0].Report.Events[0] != event {
		t.Fatal("report not bound to the committed revision")
	}
}

// Exercise both interruptions independently: a lost preview and a lost save.
// Only the loopback provider owns the idempotency cache, not Project.
func TestScriptRewriteAndSaveRecovery(t *testing.T) {
	f, _, _, restart := setupPublicationIntegration(t)
	p := f.principal
	var mu sync.Mutex
	var calls int
	results := map[string]string{}
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		raw, err := io.ReadAll(r.Body)
		key := r.Header.Get("Idempotency-Key")
		if err != nil || len(key) != 64 || r.URL.Path != "/v1/chat/completions" || !strings.Contains(string(raw), "本批大纲") || strings.Contains(string(raw), "另一稿正文") {
			t.Error("wrong rewrite scope or missing operation key")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if results[key] == "" {
			results[key] = "第七稿原文"
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": results[key]}}}})
	}))
	t.Cleanup(provider.Close)
	connect := func() *entryWire {
		t.Helper()
		svc := restart()
		config := map[string]string{"PROJECT_REWRITE_ENABLED": "true", "PROJECT_REWRITE_ORIGIN": provider.URL,
			"PROJECT_REWRITE_MODEL": "test", "PROJECT_REWRITE_TOKEN": newID(), "PROJECT_REWRITE_ORGANIZATION_ID": p.OrganizationID}
		if err := svc.ConfigureRewriter(func(k string) string { return config[k] }, entryToken); err != nil {
			t.Fatal(err)
		}
		svc.rewriter.client.Transport = provider.Client().Transport
		return newEntryWire(t, svc)
	}
	wire := connect()
	call := func(name string, in any, mcp bool, out any, want int) {
		t.Helper()
		p.RequestID = newID()
		status, err := wire.call(p, "project."+name, in, mcp, out)
		if err != nil || status != want {
			t.Fatalf("%s status %d, want %d, err %v", name, status, want, err)
		}
	}
	lose := func(name string, in any, mcp bool) {
		t.Helper()
		p.RequestID = newID()
		wire.dropNext.Store(true)
		if _, err := wire.call(p, "project."+name, in, mcp, nil); err == nil || wire.dropStatus.Load() != 200 {
			t.Fatalf("expected %s response loss after success, got %d", name, wire.dropStatus.Load())
		}
		wire.server.Close()
		wire = connect()
	}
	var created, batch Result
	call("create", CreateRequest{CommitID: newID(), Name: "试写恢复", Category: "script", ProductionFormat: "batch", EntryPath: "brief.md", EntryText: "测试"}, true, &created, 200)
	prefix := "draft/" + newID() + "/script/"
	outline, other := "本批大纲", "另一稿正文"
	ops := []WorkbenchChange{{Object: prefix + "06", Field: "prompt", Action: "draft", Value: &other}, {Object: prefix + "07", Field: "outline", Action: "draft", Value: &outline}}
	call("commit", CommitRequest{ProjectID: created.ProjectID, ExpectedRevisionID: created.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &ops}}, true, &batch, 200)
	req := rewriteRequest{ProjectID: batch.ProjectID, Revision: batch.RevisionID, Operation: newID(), Instruction: "第 7 稿。站长视角"}
	req.Target.Kind, req.Target.Key = "script_draft", prefix+"07"
	lose("drama_rewrite", req, false)
	var preview struct {
		Text      string
		Operation string `json:"operation_id"`
	}
	call("drama_rewrite", req, true, &preview, 200)
	if preview.Text != "第七稿原文" || preview.Operation != req.Operation {
		t.Fatal("wrong recovered preview")
	}
	draft := []WorkbenchChange{{Object: req.Target.Key, Field: "prompt", Action: "draft", Value: &preview.Text}}
	save := CommitRequest{ProjectID: batch.ProjectID, ExpectedRevisionID: batch.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &draft}}
	lose("commit", save, true)
	var receipt CommitStatus
	call("commit_status", StatusRequest{ProjectID: batch.ProjectID, CommitID: save.CommitID}, false, &receipt, 200)
	if receipt.State != "committed" || receipt.Result == nil {
		t.Fatal("missing commit receipt")
	}
	var opened OpenResult
	call("open", OpenRequest{ProjectID: batch.ProjectID}, true, &opened, 200)
	board, err := readWorkbench(opened.Manifest)
	if err != nil || opened.RevisionID != receipt.Result.RevisionID || board[prefix+"06"]["prompt"].Value != other || board[req.Target.Key]["prompt"].Value != preview.Text {
		t.Fatal("recovery did not preserve both drafts")
	}
	call("drama_rewrite", req, true, nil, 409)
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 || len(results) != 1 {
		t.Fatalf("provider calls %d, distinct operations %d", calls, len(results))
	}
}

// The host has recovered the original Music request. Losing Project's archive
// response must not require another song, or select it for an MV.
func TestMusicWorkbenchRecoveredOriginal(t *testing.T) {
	f, content, _, restart := setupPublicationIntegration(t)
	p, ctx := f.principal, t.Context()
	p.ReviewOrigin = "human_interactive"
	call := func(tool string, args, out any, want int) {
		t.Helper()
		p.RequestID = newID()
		if status, err := newEntryWire(t, restart()).call(p, "project."+tool, args, true, out); status != want || err != nil {
			t.Fatal(tool, status, err)
		}
	}
	var song Result
	call("create", CreateRequest{CommitID: newID(), Name: "曲目", Category: "music", ProductionFormat: "song", EntryPath: "brief.md", EntryText: "测试"}, &song, 200)
	save := func(changes ...WorkbenchChange) CommitRequest {
		t.Helper()
		req := CommitRequest{CommitID: newID(), ProjectID: song.ProjectID, ExpectedRevisionID: song.RevisionID, Changes: &Changes{Workbench: &changes}}
		saved, err := restart().DashboardEdit(ctx, p, req)
		if err != nil {
			t.Fatal(err)
		}
		song = saved
		return req
	}
	prompt, lyrics := "test", "test input"
	basis := save(WorkbenchChange{Object: "main", Field: "prompt", Action: "edit", Value: &prompt}, WorkbenchChange{Object: "main", Field: "lyrics", Action: "edit", Value: &lyrics})
	task := "task_123456789abc"
	ref := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + ref.VersionID
	v := ContentVersion{SchemaVersion: 2, ContentRef: ref, Size: 100, MIME: "audio/wav", OrganizationID: p.OrganizationID, CreatedBy: p.SubjectID, SHA256: strings.Repeat("b", 64), Source: Source{Kind: "task_output", ProjectID: song.ProjectID, ServiceID: "music", RunID: task}}
	content.versions[ref] = v
	receipt, _ := json.Marshal(map[string]any{"taskId": task, "intentId": newID(), "model": "Music3 · 60 秒", "revision": song.RevisionID,
		"versions": basis.CommitID + "|||" + basis.CommitID + "|||", "status": "completed", "outputs": []map[string]string{{"artifactId": media, "sha256": v.SHA256}}})
	raw := string(receipt)
	save(WorkbenchChange{Object: "main", Field: "generation", Action: "edit", Value: &raw})
	archive := save(WorkbenchChange{Object: "main", Field: "candidate", Action: "attach", TaskID: task, Value: &media, SHA256: v.SHA256})
	var status CommitStatus
	call("commit_status", StatusRequest{ProjectID: song.ProjectID, CommitID: archive.CommitID}, &status, 200)
	if status.State != "committed" || status.Result == nil || status.Result.RevisionID != song.RevisionID {
		t.Fatal("archive receipt missing")
	}
	if replay, e := restart().DashboardEdit(ctx, p, archive); e != nil || replay.RevisionID != song.RevisionID {
		t.Fatal("archive replay", e)
	}
	var opened OpenResult
	call("open", OpenRequest{ProjectID: song.ProjectID}, &opened, 200)
	board, err := readWorkbench(opened.Manifest)
	row := board["main"]
	candidate := row["candidate"]
	if err != nil || row["selected"].Value != "" || candidate.FileVersion != ref.VersionID || len(opened.Manifest.Files) != 2 || len(opened.Manifest.RunRefs) != 1 || opened.Manifest.RunRefs[0].RunID != task {
		t.Fatal("unexpected song archive", err)
	}
	source := SourceWork{ProjectID: song.ProjectID, RevisionID: song.RevisionID, Object: "main"}
	mv := CreateRequest{CommitID: newID(), Category: "creative_video", ProductionFormat: "mv", Name: "歌曲排练", EntryPath: "brief.md", EntryText: "测试", SourceWork: &source}
	call("create", mv, nil, 409)
	save(WorkbenchChange{Object: "main", Field: "selected", Action: "edit", Value: &candidate.Value})
	source.RevisionID = song.RevisionID
	mv.CommitID = newID()
	var film Result
	call("create", mv, &film, 200)
	var pinned SourceWork
	if json.Unmarshal(film.Manifest.Extensions[sourceWorkKey], &pinned) != nil || pinned != source {
		t.Fatal("wrong song revision")
	}
}
