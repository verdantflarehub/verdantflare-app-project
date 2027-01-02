//go:build integration

package project

import (
	"errors"
	"strings"
	"testing"
)

func frameFixture(t *testing.T) publicationFixture {
	f := lookFixture(t)
	img := File{ID: newID(), Role: "reference", Path: "boards/original.png", Content: ContentRef{newID(), newID(), newID()}}
	f.source.Manifest.Files = append(f.source.Manifest.Files, img)
	f.data[img.Content] = []byte("original")
	d := objectOf(f.root["ai_short_drama"])
	for _, ep := range []string{"E1", "E2"} {
		frameShot(d, "frame/"+ep+"/S1/SH003")["image_file_id"] = img.ID
	}
	if err := ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFrameCandidate(t *testing.T) {
	for _, scenario := range []string{"adopt", "changed", "board", "newTask", "redraw", "continue", "batch", "batchChanged"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			f, content, _, start := setupPublicationSource(t, frameFixture(t))
			p := f.principal
			p.ReviewOrigin = "human_interactive"
			s := start()
			head := f.source.RevisionID
			object := "frame/E2/S1/SH003"
			d := objectOf(f.root["ai_short_drama"])
			original := str(frameShot(d, object)["image_file_id"])
			doc := f.source.Manifest.Files[0]
			request := func(ops ...WorkbenchChange) CommitRequest {
				return CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
			}
			save := func(r CommitRequest) workbench {
				t.Helper()
				result, e := s.DashboardEdit(ctx, p, r)
				if e != nil {
					t.Fatal(e)
				}
				head = result.RevisionID
				w, e := readWorkbench(result.Manifest)
				if e != nil {
					t.Fatal(e)
				}
				return w
			}
			field := func(name, value, base string) WorkbenchChange {
				return WorkbenchChange{Object: object, Field: name, Action: "edit", Value: &value, Base: base}
			}
			brief := func(file, base string) CommitRequest {
				return request(field("source", doc.Content.VersionID, base), field("prompt", "风灯移到右侧", base), field("reference", file, base))
			}
			if _, e := s.DashboardEdit(ctx, p, brief(f.source.Manifest.Files[1].ID, "")); !errors.Is(e, ErrConflict) {
				t.Fatal("wrong original", e)
			}
			if _, e := s.Commit(ctx, p, brief(original, "")); !errors.Is(e, ErrForbidden) {
				t.Fatal("agent changed prompt", e)
			}
			if _, e := s.DashboardEdit(ctx, p, request(field("generation", "{}", ""))); !errors.Is(e, ErrConflict) {
				t.Fatal("orphan task", e)
			}
			baseFile := original
			if scenario == "redraw" {
				baseFile = ""
			}
			row := save(brief(baseFile, ""))[object]
			basis := row["source"].Version
			ref := ContentRef{newID(), newID(), newID()}
			task := "imgtask-1234567890abcdef"
			media := "vfa1_" + ref.VersionID
			v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "image/png", SHA256: strings.Repeat("a", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "task_output", RunID: task, ServiceID: "image"}}
			content.versions[ref] = v
			content.bytes[ref] = []byte("candidate")
			outputs := []any{contentObject{"artifactId": media, "sha256": v.SHA256}}
			second := v
			if strings.HasPrefix(scenario, "batch") {
				second.ContentRef = ContentRef{newID(), newID(), newID()}
				second.SHA256 = strings.Repeat("b", 64)
				content.versions[second.ContentRef] = second
				content.bytes[second.ContentRef] = []byte("alternate")
				outputs = append(outputs, contentObject{"artifactId": "vfa1_" + second.VersionID, "sha256": second.SHA256})
			}
			receipt := filmJSON(contentObject{"revision": head, "versions": generationInputs("ai_short_drama", row), "taskId": task, "status": "completed", "outputs": outputs})
			if scenario == "changed" {
				save(brief(original, basis))
			}
			genVersion := save(request(field("generation", receipt, "")))[object]["generation"].Version
			op := WorkbenchChange{Object: object, Field: "candidate", Action: "attach", Value: &media, SHA256: v.SHA256, TaskID: task}
			bad := op
			bad.Field = "selected"
			if _, e := s.DashboardEdit(ctx, p, request(bad)); !errors.Is(e, ErrForbidden) {
				t.Fatal("skipped comparison", e)
			}
			attach := request(op)
			candidate := save(attach)[object]["candidate"]
			if candidate.FileVersion != ref.VersionID {
				t.Fatal("lost candidate")
			}
			if replay, e := start().DashboardEdit(ctx, p, attach); e != nil || replay.RevisionID != head {
				t.Fatal("duplicate archive", e)
			}
			update := func(file string) CommitRequest {
				frameShot(d, object)["image_file_id"] = file
				delete(f.root, "overview")
				body := filmJSON(f.root)
				files := []FileUpdate{{ID: doc.ID, Role: doc.Role, Path: doc.Path, MIME: "application/json", Text: &body}}
				return CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{UpsertFiles: &files}}
			}
			chosen := update(candidate.Value)
			agent := f.principal
			if _, e := s.Commit(ctx, agent, chosen); !errors.Is(e, ErrForbidden) {
				t.Fatal("machine selected", e)
			}
			switch scenario {
			case "batch", "batchChanged":
				alt := "vfa1_" + second.VersionID
				op.Base, op.Value, op.SHA256 = candidate.Version, &alt, second.SHA256
				row = save(request(op))[object]
				if scenario == "batchChanged" {
					save(brief(original, basis))
				}
				wrong := frameRequest{Project: f.source.ProjectID, Expected: head, Commit: newID()}
				wrong.Changes.Frame = &frameChoice{"frame/E1/S1/SH003", candidate.Value, ref.VersionID}
				if _, e := s.dashboardFrame(ctx, p, wrong); !errors.Is(e, ErrConflict) {
					t.Fatal("cross episode", e)
				}
			case "continue":
				first := candidate
				other := brief(first.Value, "")
				for i := range *other.Changes.Workbench {
					(*other.Changes.Workbench)[i].Object = "frame/E1/S1/SH003"
				}
				if _, e := s.DashboardEdit(ctx, p, other); !errors.Is(e, ErrConflict) {
					t.Fatal("cross shot", e)
				}
				row = save(brief(first.Value, basis))[object]
				ref = ContentRef{newID(), newID(), newID()}
				task = "imgtask-0123456789abcdef"
				media = "vfa1_" + ref.VersionID
				v.ContentRef = ref
				v.Source.RunID = task
				content.versions[ref] = v
				content.bytes[ref] = []byte("candidate")
				receipt = filmJSON(contentObject{"revision": head, "versions": generationInputs("ai_short_drama", row), "taskId": task, "status": "completed", "outputs": []any{contentObject{"artifactId": media, "sha256": v.SHA256}}})
				save(request(field("generation", receipt, genVersion)))
				op.TaskID = task
				op.Value = &media
				op.Base = first.Version
				row = save(request(op))[object]
				candidate = row["candidate"]
				if len(row["generation"].CandidateInputs) != 2 || candidate.Value == first.Value {
					t.Fatal("lost earlier image")
				}

			case "board":
				note := field("board", "改为近景", "")
				note.Object = "shot/E2/S1/SH003"
				save(request(note))
			case "newTask":
				gen := field("generation", strings.Replace(receipt, "completed", "running", 1), genVersion)
				save(request(gen))
			}
			adopt := frameRequest{Project: f.source.ProjectID, Expected: head, Commit: newID()}
			adopt.Changes.Frame = &frameChoice{object, candidate.Value, ref.VersionID}
			if _, e := s.dashboardFrame(ctx, agent, adopt); !errors.Is(e, ErrForbidden) {
				t.Fatal("machine adopted", e)
			}
			out, e := s.dashboardFrame(ctx, p, adopt)
			if scenario != "adopt" && scenario != "redraw" && scenario != "continue" && scenario != "batch" {
				if !errors.Is(e, ErrConflict) {
					t.Fatal("obsolete candidate", e)
				}
				return
			}
			if e != nil {
				t.Fatal("adopt", e)
			}
			if replay, err := start().dashboardFrame(ctx, p, adopt); err != nil || replay.RevisionID != out.RevisionID {
				t.Fatal("frame replay", err)
			}
			head = out.RevisionID
			if scenario == "batch" {
				for _, pick := range []workField{row["candidate"], candidate} {
					adopt.Expected, adopt.Commit = head, newID()
					adopt.Changes.Frame = &frameChoice{object, pick.Value, pick.FileVersion}
					out, e = start().dashboardFrame(ctx, p, adopt)
					if e != nil {
						t.Fatal("switch verified sibling", e)
					}
					head = out.RevisionID
					saved, e := readWorkbench(out.Manifest)
					if e != nil || saved[object]["adopted"].workValue != pick.workValue {
						t.Fatal("wrong adoption", e)
					}
				}
			}
			got, e := s.readDramaRevision(ctx, p, out.Manifest, head)
			if e != nil || frameShot(got, object)["image_file_id"] != candidate.Value || frameShot(got, "frame/E1/S1/SH003")["image_file_id"] != original {
				t.Fatal("changed wrong shot", e)
			}
			frameShot(d, object)["selected_versions"] = []any{contentObject{"purpose": "keyframe"}}
			if !errors.Is(protectFrameEdits(got, d, out.Manifest), ErrForbidden) {
				t.Fatal("machine masked frame")
			}
			delete(frameShot(d, object), "selected_versions")
			if _, e = s.Commit(ctx, agent, update(original)); !errors.Is(e, ErrForbidden) {
				t.Fatal("overwrote adoption", e)
			}
			if scenario == "batch" {
				frameShot(d, object)["title"] = "改过的镜头"
				edited, err := s.Commit(ctx, agent, update(candidate.Value))
				if err != nil {
					t.Fatal("edit while keeping adoption", err)
				}
				adopt.Expected, adopt.Commit = edited.RevisionID, newID()
				adopt.Changes.Frame = &frameChoice{object, row["candidate"].Value, second.VersionID}
				if _, e = s.dashboardFrame(ctx, p, adopt); !errors.Is(e, ErrConflict) {
					t.Fatal("sibling after document change", e)
				}
			}
		})
	}
}

func TestFrameUploadAndGuide(t *testing.T) {
	ctx := t.Context()
	f, content, _, start := setupPublicationSource(t, frameFixture(t))
	s := start()
	p := f.principal
	p.ReviewOrigin = "human_interactive"
	project, head := f.source.ProjectID, f.source.RevisionID
	object := "frame/E2/S1/SH003"
	original := str(frameShot(objectOf(f.root["ai_short_drama"]), object)["image_file_id"])
	ref := ContentRef{newID(), newID(), newID()}
	media := "vfa1_" + ref.VersionID
	v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 7, MIME: "image/webp", SHA256: strings.Repeat("b", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: project, Kind: "user_import"}}
	content.versions[ref] = v
	content.bytes[ref] = []byte("webp...")
	request := func(ops ...WorkbenchChange) CommitRequest {
		return CommitRequest{ProjectID: project, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
	}
	save := func(r CommitRequest) map[string]workField {
		t.Helper()
		result, err := s.DashboardEdit(ctx, p, r)
		if err != nil {
			t.Fatal(err)
		}
		head = result.RevisionID
		w, err := readWorkbench(result.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		return w[object]
	}
	op := WorkbenchChange{Object: object, Field: "upload", Action: "attach", Value: &media, SHA256: v.SHA256}
	for _, patch := range []func(*WorkbenchChange){
		func(c *WorkbenchChange) { c.Object = "frame/E2/S1/missing" },
		func(c *WorkbenchChange) { c.Object = "main" },
		func(c *WorkbenchChange) { c.SHA256 = strings.Repeat("c", 64) },
		func(c *WorkbenchChange) { c.TaskID = "imgtask-1234567890abcdef" },
		func(c *WorkbenchChange) { c.Field = "reference" },
	} {
		bad := op
		patch(&bad)
		if _, e := s.DashboardEdit(ctx, p, request(bad)); e == nil {
			t.Fatal("bad upload", bad)
		}
	}
	v.MIME = "video/mp4"
	content.versions[ref] = v
	if _, e := s.DashboardEdit(ctx, p, request(op)); e == nil {
		t.Fatal("accepted video")
	}
	v.MIME = "image/webp"
	content.versions[ref] = v
	attach := request(op)
	uploaded := save(attach)["upload"]
	if uploaded.FileVersion != ref.VersionID || !uploaded.Human {
		t.Fatal("wrong original")
	}
	if got, e := start().DashboardEdit(ctx, p, attach); e != nil || got.RevisionID != head {
		t.Fatal("duplicate upload", e)
	}
	doc := f.source.Manifest.Files[0].Content.VersionID
	input := func(guide, base string) []WorkbenchChange {
		fields := []WorkbenchChange{}
		for key, value := range map[string]string{"source": doc, "reference": original, "prompt": "风灯换成参考图的颜色", "guide": guide} {
			fields = append(fields, WorkbenchChange{Object: object, Field: key, Action: "edit", Value: &value, Base: base})
		}
		return fields
	}
	if _, e := s.DashboardEdit(ctx, p, request(input(original, "")...)); e == nil {
		t.Fatal("duplicate source")
	}
	r := request(input(uploaded.Value, "")...)
	guided := save(r)
	if guided["reference"].Value != original || guided["guide"].FileVersion != ref.VersionID {
		t.Fatal("guide replaced source")
	}
	clear := save(request(input("", r.CommitID)...))
	if clear["guide"].Value != "" || generationInputs("ai_short_drama", guided) == generationInputs("ai_short_drama", clear) {
		t.Fatal("stale inputs")
	}
	before, e := s.Open(ctx, p, project, head)
	if e != nil {
		t.Fatal(e)
	}
	d, e := s.readDramaRevision(ctx, p, before.Manifest, head)
	if e != nil || frameShot(d, object)["image_file_id"] != original {
		t.Fatal("upload applied automatically", e)
	}
	choice := frameRequest{Project: project, Expected: head, Commit: newID()}
	choice.Changes.Frame = &frameChoice{object, uploaded.Value, ref.VersionID}
	after, e := s.dashboardFrame(ctx, p, choice)
	if e != nil {
		t.Fatal(e)
	}
	d, e = s.readDramaRevision(ctx, p, after.Manifest, after.RevisionID)
	if e != nil || frameShot(d, object)["image_file_id"] != uploaded.Value || frameShot(d, "frame/E1/S1/SH003")["image_file_id"] != original {
		t.Fatal("adopted wrong image", e)
	}
}

// Exercise both single-film document shapes through the same dashboard
// writes, including a second edit whose source is the first candidate.
func TestFilmBoard(t *testing.T) {
	for _, category := range []string{"creative_video", "video"} {
		t.Run(category, func(t *testing.T) {
			ctx := t.Context()
			f := newPublicationFixture(t)
			m := &f.source.Manifest
			m.Category = category
			m.Selections = []Selection{}
			m.Files[1].Path = "boards/original.png"
			m.Files[2].Path = "boards/other.png"
			a, b := m.Files[1], m.Files[2]
			if category == "creative_video" {
				f.root, _ = creativeFixture(t)
				film := objectOf(f.root[category])
				film["shots"] = []any{
					contentObject{"key": "A", "storyboard_file_id": a.ID, "planned_frames": 96, "take_keys": []any{}},
					contentObject{"key": "B", "storyboard_file_id": b.ID, "planned_frames": 120, "take_keys": []any{}},
				}
				film["sequences"] = []any{contentObject{"key": "seq", "shot_keys": []any{"A", "B"}}}
			} else {
				f.root = contentObject{"schema_version": 1, "kind": "project-content", "category": "video", "video": contentObject{"storyboards": []any{
					contentObject{"key": "A", "title": "One", "image_file_id": a.ID}, contentObject{"key": "B", "title": "Two", "image_file_id": b.ID},
				}}}
			}
			f, content, _, start := setupPublicationSource(t, f)
			s := start()
			p := f.principal
			p.ReviewOrigin = "human_interactive"
			const object = "frame/A"
			head := f.source.RevisionID
			row := map[string]workField{}
			op := func(field, value string) WorkbenchChange {
				return WorkbenchChange{Object: object, Field: field, Action: "edit", Value: &value, Base: row[field].Version}
			}
			edit := func(ops ...WorkbenchChange) error {
				r := CommitRequest{ProjectID: f.source.ProjectID, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
				result, e := s.DashboardEdit(ctx, p, r)
				if e != nil {
					return e
				}
				w, e := readWorkbench(result.Manifest)
				head, row = result.RevisionID, w[object]
				return e
			}
			prepare := func(file string) error {
				return edit(op("reference", file), op("prompt", "调整天色"), op("source", m.Files[0].Content.VersionID))
			}
			if err := prepare(b.ID); !errors.Is(err, ErrConflict) {
				t.Fatal("foreign board", err)
			}
			source := a.ID
			for i, task := range []string{"imgtask-1234567890abcdef", "imgtask-2234567890abcdef"} {
				if err := prepare(source); err != nil {
					t.Fatal("prepare", i, err)
				}
				ref := ContentRef{newID(), newID(), newID()}
				media := "vfa1_" + ref.VersionID
				v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "image/png", SHA256: strings.Repeat("a", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "task_output", RunID: task, ServiceID: "image"}}
				content.versions[ref] = v
				content.bytes[ref] = []byte("candidate")
				receipt := filmJSON(contentObject{"revision": head, "versions": generationInputs(category, row), "taskId": task, "status": "completed", "outputs": []any{contentObject{"artifactId": media, "sha256": v.SHA256}}})
				if err := edit(op("generation", receipt)); err != nil {
					t.Fatal("receipt", i, err)
				}
				attach := op("candidate", media)
				attach.Action, attach.SHA256, attach.TaskID = "attach", v.SHA256, task
				if err := edit(attach); err != nil {
					t.Fatal("candidate", i, err)
				}
				source = row["candidate"].Value
			}
			req := frameRequest{Project: f.source.ProjectID, Expected: head, Commit: newID()}
			req.Changes.Frame = &frameChoice{object, b.ID, b.Content.VersionID}
			if _, err := s.dashboardFrame(ctx, p, req); !errors.Is(err, ErrConflict) {
				t.Fatal("foreign choice", err)
			}
			req.Commit = newID()
			req.Changes.Frame = &frameChoice{object, source, row["candidate"].FileVersion}
			result, err := s.dashboardFrame(ctx, p, req)
			if err != nil {
				t.Fatal("adopt", err)
			}
			if again, e := start().dashboardFrame(ctx, p, req); e != nil || again.RevisionID != result.RevisionID {
				t.Fatal("replay", e)
			}
			body, e := s.readFrameRevision(ctx, p, result.Manifest, result.RevisionID)
			if e != nil {
				t.Fatal(e)
			}
			shot, field := frameTarget(category, body, object)
			other, _ := frameTarget(category, body, "frame/B")
			if shot[field] != source || other[field] != b.ID {
				t.Fatal("wrong shot")
			}
			overwrite := func() error {
				return protectFilmFrames(result.Manifest, result.Manifest, publicationJSON(t, contentObject{category: body}))
			}
			if err := overwrite(); err != nil {
				t.Fatal("preserved choice", err)
			}
			shot[field] = a.ID
			if err := overwrite(); !errors.Is(err, ErrForbidden) {
				t.Fatal("director overwrote user", err)
			}
		})
	}
}

// A board can arrive with the script, before anyone confirms a shooting image.
// Confirmation should not replace that document, even for a large screenplay.
func TestConfirmOriginalFrame(t *testing.T) {
	for _, category := range []string{"ai_short_drama", "creative_video", "video"} {
		t.Run(category, func(t *testing.T) {
			ctx := t.Context()
			f := frameFixture(t)
			m := &f.source.Manifest
			img := m.Files[len(m.Files)-1]
			object, other := "shot/E2/S1/SH003", "shot/E1/S1/SH003"
			if category != "ai_short_drama" {
				m.Category, m.Selections = category, []Selection{}
				if category == "creative_video" {
					object, other = "shot/A", "shot/B"
					f.root, _ = creativeFixture(t)
					film := objectOf(f.root[category])
					film["shots"] = []any{contentObject{"key": "A", "storyboard_file_id": img.ID, "planned_frames": 96, "take_keys": []any{}}, contentObject{"key": "B", "storyboard_file_id": img.ID, "planned_frames": 120, "take_keys": []any{}}}
					film["sequences"] = []any{contentObject{"key": "seq", "shot_keys": []any{"A", "B"}}}
				} else {
					object, other = "board/A", "board/B"
					f.root = contentObject{"schema_version": 1, "kind": "project-content", "category": "video", "video": contentObject{"storyboards": []any{contentObject{"key": "A", "title": "One", "image_file_id": img.ID}, contentObject{"key": "B", "title": "Two", "image_file_id": img.ID}}}}
				}
			}
			f, _, _, start := setupPublicationSource(t, f)
			s := start()
			p := f.principal
			p.ReviewOrigin = "human_interactive"
			key := shotFrameKey(category, object)
			req := frameRequest{Project: f.source.ProjectID, Expected: f.source.RevisionID, Commit: newID()}
			req.Changes.Frame = &frameChoice{key, img.ID, newID()}
			if _, err := s.dashboardFrame(ctx, p, req); !errors.Is(err, ErrConflict) {
				t.Fatal("wrong version", err)
			}
			req.Changes.Frame.Version = img.Content.VersionID
			agent := p
			agent.ReviewOrigin = "mcp"
			if _, err := s.dashboardFrame(ctx, agent, req); !errors.Is(err, ErrForbidden) {
				t.Fatal("automatic adoption", err)
			}
			out, err := s.dashboardFrame(ctx, p, req)
			if err != nil {
				t.Fatal("confirm original", err)
			}
			if !contentEqual(out.Manifest.Files, m.Files) || !contentEqual(out.Manifest.Selections, m.Selections) {
				t.Fatal("changed document, assets or selections")
			}
			if again, err := start().dashboardFrame(ctx, p, req); err != nil || again.RevisionID != out.RevisionID {
				t.Fatal("replay", err)
			}
			for shot, want := range map[string]string{object: img.Content.VersionID, other: ""} {
				if got, err := s.independentShot(ctx, s.db, p, out.Manifest, out.RevisionID, shot); err != nil || got != want {
					t.Fatal("wrong shot", shot, err)
				}
			}
			req.Expected, req.Commit = out.RevisionID, newID()
			if _, err := s.dashboardFrame(ctx, p, req); !errors.Is(err, ErrConflict) {
				t.Fatal("duplicate confirmation", err)
			}
		})
	}
}
