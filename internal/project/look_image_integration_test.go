//go:build integration

package project

import (
	"errors"
	"strings"
	"testing"
)

func TestLookImage(t *testing.T) {
	for _, kind := range []string{"character", "wardrobe"} {
		t.Run(kind, func(t *testing.T) {
			fixture := frameFixture(t)
			hero := uniqueDramaObject(objectOf(fixture.root["ai_short_drama"])["globals"], "hero")
			hero["kind"] = kind
			f, mem, _, start := setupPublicationSource(t, fixture)
			s := start()
			p := f.principal
			p.ReviewOrigin = "human_interactive"
			ctx := t.Context()
			head, pid := f.source.RevisionID, f.source.ProjectID
			object := "look/E2/S1/SH003/hero"
			request := func(ops ...WorkbenchChange) CommitRequest {
				return CommitRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID(), Changes: &Changes{Workbench: &ops}}
			}
			field := func(key, value, base string) WorkbenchChange {
				return WorkbenchChange{Object: object, Field: key, Action: "edit", Base: base, Value: &value}
			}
			save := func(r CommitRequest) map[string]workField {
				t.Helper()
				res, err := s.DashboardEdit(ctx, p, r)
				if err != nil {
					t.Fatal(err)
				}
				head = res.RevisionID
				w, _ := readWorkbench(res.Manifest)
				return w[object]
			}
			prompt := func(state, version, file, doc, base string) CommitRequest {
				return request(field("source", doc, base), field("prompt", "外套改成深蓝", base), field("reference", file, base), field("look_state", state, base), field("look_version", version, base))
			}
			doc := f.source.Manifest.Files[0].Content.VersionID
			req := prompt("day", "", "", doc, "")
			if _, e := s.Commit(ctx, p, req); !errors.Is(e, ErrForbidden) {
				t.Fatal("ordinary agent changed appearance", e)
			}
			for _, bad := range []CommitRequest{prompt("unknown", "", "", doc, ""), prompt("day", "unknown", "", doc, ""), prompt("day", "", f.source.Manifest.Files[1].ID, doc, "")} {
				if _, e := s.DashboardEdit(ctx, p, bad); !errors.Is(e, ErrConflict) {
					t.Fatal("invalid appearance", e)
				}
			}
			row := save(req)
			basis := head
			ref := ContentRef{newID(), newID(), newID()}
			task := "imgtask-1234567890abcdef"
			media := "vfa1_" + ref.VersionID
			v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "image/png", SHA256: strings.Repeat("a", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: pid, Kind: "task_output", RunID: task, ServiceID: "image"}}
			mem.versions[ref], mem.bytes[ref] = v, []byte("candidate")
			receipt := filmJSON(contentObject{"revision": basis, "versions": generationInputs("ai_short_drama", row), "taskId": task, "status": "completed", "outputs": []any{contentObject{"artifactId": media, "sha256": v.SHA256}}})
			save(request(field("generation", receipt, "")))
			pic := save(request(WorkbenchChange{Object: object, Field: "candidate", Action: "attach", Value: &media, SHA256: v.SHA256, TaskID: task}))["candidate"]
			choice := func(state string, shots ...lookShot) shotLookRequest {
				r := shotLookRequest{ProjectID: pid, ExpectedRevisionID: head, CommitID: newID()}
				r.Changes.Look = &shotLook{Material: "hero", State: state, Shots: shots, Image: &frameChoice{object, pic.Value, pic.FileVersion}}
				return r
			}
			here, next, child := lookShot{"E2", "S1", "SH003"}, lookShot{"E2", "S1", "SH004"}, lookShot{"E1", "S1", "SH003"}
			for _, bad := range []shotLookRequest{choice("child", here), choice("day", child), choice("day", here, child)} {
				if _, e := s.dashboardShotLook(ctx, p, bad); !errors.Is(e, ErrConflict) {
					t.Fatal("wrong state or unrelated appearance", e)
				}
			}
			use := choice("day", here, next)
			got, e := s.dashboardShotLook(ctx, p, use)
			if e != nil {
				t.Fatal("adopt", e)
			}
			if replay, e := start().dashboardShotLook(ctx, p, use); e != nil || replay.RevisionID != got.RevisionID {
				t.Fatal("lost response", e)
			}
			head = got.RevisionID
			d, e := s.readDramaRevision(ctx, p, got.Manifest, head)
			if e != nil {
				t.Fatal(e)
			}
			g := uniqueDramaObject(d["globals"], "hero")
			list := listOf(g["versions"])
			if len(list) != 1 || len(listOf(g["selected_versions"])) != 0 || len(listOf(d["usages"])) != 4 {
				t.Fatal("wrong scope")
			}
			version := objectOf(list[0])
			if version["basis_revision_id"] != basis || version["state_key"] != "day" || objectOf(version["review"])["state"] != "unreviewed" || outputIDs(version, "image")[0] != pic.Value {
				t.Fatal("wrong version")
			}
			for _, raw := range listOf(d["usages"])[2:] {
				u := objectOf(raw)
				if u["human"] != true || u["version_key"] != version["key"] || lookLocation(u).episode != "E2" {
					t.Fatal("unbound version")
				}
			}
			// The crew must see only the adopted shot-level version, while
			// the same-numbered shot in the other episode stays current.
			for _, target := range []lookShot{here, next, child} {
				a := CrewAssignment{Revision: basis, TargetKind: "shot", EpisodeKey: target.Episode, SceneKey: target.Scene, TargetKey: target.Shot}
				var check crewInputCheck
				current, err := check.current(s, ctx, s.db, p, a, head, got.Manifest)
				if err != nil || current != (target == child) {
					t.Fatal("wrong crew scope", target, err)
				}
			}
			if _, e := s.dashboardShotLook(ctx, p, choice("day", here)); !errors.Is(e, ErrConflict) {
				t.Fatal("reapplied stale version", e)
			}
			current, _ := crewDocument(got.Manifest)
			if _, e := s.DashboardEdit(ctx, p, prompt("child", str(version["key"]), pic.Value, current.VersionID, req.CommitID)); !errors.Is(e, ErrConflict) {
				t.Fatal("used adult result for child", e)
			}
			save(prompt("day", str(version["key"]), pic.Value, current.VersionID, req.CommitID))
			// Adding an unrelated shot cannot overwrite an explicit choice.
			op := shotLook{Material: "hero", State: "dark", Image: &frameChoice{Object: "look/E2/S1/SH004/hero"}, Shots: []lookShot{here}}
			if !errors.Is(op.apply(d, newID()), ErrConflict) {
				t.Fatal("replaced a single manual exception")
			}
		})
	}
}

func TestLookOriginalRetainsLegacyDefault(t *testing.T) {
	file := File{ID: newID(), Path: "old.png"}
	g := contentObject{"states": []any{contentObject{"key": "day"}}, "file_ids": []any{file.ID},
		"versions": []any{contentObject{"key": "look_" + strings.Repeat("a", 32), "state_key": "day"}}}
	if got, e := lookOriginal(g, Manifest{Files: []File{file}}, "day", ""); e != nil || got != file.ID {
		t.Fatal("shot version replaced shared default", e)
	}
}
