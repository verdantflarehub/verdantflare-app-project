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
	for _, scenario := range []string{"adopt", "changed", "board", "newTask"} {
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
			row := save(brief(original, ""))[object]
			basis := row["source"].Version
			ref := ContentRef{newID(), newID(), newID()}
			task := "imgtask-1234567890abcdef"
			media := "vfa1_" + ref.VersionID
			v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "image/png", SHA256: strings.Repeat("a", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: f.source.ProjectID, Kind: "task_output", RunID: task, ServiceID: "image"}}
			content.versions[ref] = v
			content.bytes[ref] = []byte("candidate")
			receipt := filmJSON(contentObject{"revision": head, "versions": generationInputs("ai_short_drama", row), "taskId": task, "status": "completed", "outputs": []any{contentObject{"artifactId": media, "sha256": v.SHA256}}})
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
			if scenario != "adopt" {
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
		})
	}
}
