//go:build integration

package project

import (
	"errors"
	"strings"
	"testing"
)

func TestPersonalClipSelection(t *testing.T) {
	for _, category := range []string{"creative_video", "ai_short_drama"} {
		for _, scenario := range []string{"select", "changed", "nextReceipt"} {
			t.Run(category+"/"+scenario, func(t *testing.T) {
				ctx := t.Context()
				f := frameFixture(t)
				m := &f.source.Manifest
				img := m.Files[len(m.Files)-1]
				object, other := "shot/E2/S1/SH003", "shot/E1/S1/SH003"
				if category == "creative_video" {
					m.Category, m.Selections = category, []Selection{}
					object, other = "shot/A", "shot/B"
					f.root, _ = creativeFixture(t)
					film := objectOf(f.root[category])
					film["shots"] = []any{contentObject{"key": "A", "storyboard_file_id": img.ID, "planned_frames": 144, "take_keys": []any{}}, contentObject{"key": "B", "storyboard_file_id": img.ID, "planned_frames": 144, "take_keys": []any{}}}
					film["sequences"] = []any{contentObject{"key": "scene", "shot_keys": []any{"A", "B"}}}
				}
				f, content, _, start := setupPublicationSource(t, f)
				s := start()
				p := f.principal
				p.ReviewOrigin = "human_interactive"
				frame := frameRequest{Project: f.source.ProjectID, Expected: f.source.RevisionID, Commit: newID()}
				frame.Changes.Frame = &frameChoice{shotFrameKey(category, object), img.ID, img.Content.VersionID}
				head, err := s.dashboardFrame(ctx, p, frame)
				if err != nil {
					t.Fatal("frame", err)
				}
				request := func(field, value, base string) CommitRequest {
					return CommitRequest{ProjectID: head.ProjectID, ExpectedRevisionID: head.RevisionID, CommitID: newID(), Changes: &Changes{Workbench: &[]WorkbenchChange{{Object: object, Field: field, Action: "edit", Value: &value, Base: base}}}}
				}
				apply := func(req CommitRequest) workbench {
					t.Helper()
					out, e := s.DashboardEdit(ctx, p, req)
					if e != nil {
						t.Fatal(e)
					}
					head = out
					w, e := readWorkbench(head.Manifest)
					if e != nil {
						t.Fatal(e)
					}
					return w
				}
				w := apply(request("prompt", "灯笼缓慢升起", ""))
				task := "video_task_" + strings.Repeat("a", 32)
				ref := ContentRef{newID(), newID(), newID()}
				media := "vfa1_" + ref.VersionID
				v := ContentVersion{ContentRef: ref, SchemaVersion: 2, Size: 9, MIME: "video/mp4", SHA256: strings.Repeat("b", 64), CreatedBy: p.SubjectID, OrganizationID: p.OrganizationID, Source: Source{ProjectID: head.ProjectID, Kind: "task_output", RunID: task, ServiceID: "video"}}
				content.versions[ref] = v
				content.bytes[ref] = []byte("candidate")
				receipt := filmJSON(contentObject{"revision": head.RevisionID, "versions": independentInputs(head.Manifest, w, object), "taskId": task, "status": "succeeded", "outputs": []any{contentObject{"artifactId": media, "sha256": v.SHA256}}})
				apply(request("generation", receipt, ""))
				attach := request("candidate", media, "")
				op := &(*attach.Changes.Workbench)[0]
				op.Action, op.TaskID, op.SHA256 = "attach", task, v.SHA256
				w = apply(attach)
				row := w[object]
				file := row["candidate"].Value
				if file == "" || row["selected"].Human {
					t.Fatal("archive selected a take")
				}
				choose := request("selected", file, "")
				if scenario != "select" {
					if scenario == "changed" {
						apply(request("prompt", "换一个动作", row["prompt"].Version))
					} else {
						apply(request("generation", "{}", row["generation"].Version))
					}
					choose.ExpectedRevisionID = head.RevisionID
					if _, e := s.DashboardEdit(ctx, p, choose); !errors.Is(e, ErrConflict) {
						t.Fatal("stale candidate", e)
					}
					return
				}
				agent := p
				agent.ReviewOrigin = "mcp"
				if _, e := s.DashboardEdit(ctx, agent, choose); !errors.Is(e, ErrForbidden) {
					t.Fatal("nonhuman pick", e)
				}
				wrong := request("selected", file, "")
				(*wrong.Changes.Workbench)[0].Object = other
				if _, e := s.DashboardEdit(ctx, p, wrong); !errors.Is(e, ErrConflict) {
					t.Fatal("wrong shot", e)
				}
				master := deliveryImport{ProjectID: head.ProjectID, Revision: head.RevisionID, Commit: newID(), MediaID: media, SHA256: v.SHA256, Filename: "清晨.mp4", Kind: "master", Episode: "E2"}
				if category == "ai_short_drama" {
					if _, err := s.importDelivery(ctx, p, master); !errors.Is(err, ErrTargetMismatch) {
						t.Fatal("unselected", err)
					}
				}
				w = apply(choose)
				if pin := w[object]["selected"]; !pin.Human || pin.FileVersion != ref.VersionID || pin.Version != choose.CommitID {
					t.Fatal("lost fixed choice")
				}
				replay, e := start().DashboardEdit(ctx, p, choose)
				if e != nil || replay.RevisionID != head.RevisionID {
					t.Fatal("replay", e)
				}
				root, e := s.readFrameRevision(ctx, p, head.Manifest, head.RevisionID)
				if e != nil {
					t.Fatal("read", e)
				}
				if e := protectPersonalSelection(w, category, root); e != nil {
					t.Fatal("original choice", e)
				}
				shot, _ := frameTarget(category, root, shotFrameKey(category, object))
				neighbor, _ := frameTarget(category, root, shotFrameKey(category, other))
				if category == "creative_video" {
					if !hasString(shot["take_keys"], choose.CommitID) || len(listOf(neighbor["take_keys"])) != 0 || len(listOf(root["edits"])) != 0 {
						t.Fatal("wrong take")
					}
					objectOf(listOf(root["takes"])[0])["status"] = "rejected"
				} else {
					if shot["selected_result_file_id"] != file || !hasString(shot["result_file_ids"], file) || hasString(neighbor["result_file_ids"], file) || len(listOf(shot["versions"])) != 0 {
						t.Fatal("wrong projection")
					}
					master.Revision, master.Commit = head.RevisionID, newID()
					for _, change := range []func(*deliveryImport){
						func(r *deliveryImport) { r.Episode = "" },
						func(r *deliveryImport) { r.Kind = "edit" },
						func(r *deliveryImport) { r.SHA256 = strings.Repeat("a", 64) },
						func(r *deliveryImport) { r.MediaID, r.Ref = "", ref },
					} {
						bad := master
						change(&bad)
						if _, err := s.importDelivery(ctx, p, bad); !errors.Is(err, ErrForbidden) {
							t.Fatal("wrong scope or source", err)
						}
					}
					if _, err := s.importDelivery(ctx, agent, master); !errors.Is(err, ErrForbidden) {
						t.Fatal("nonhuman master", err)
					}
					otherEpisode := master
					otherEpisode.Episode = "E1"
					if _, err := s.importDelivery(ctx, p, otherEpisode); !errors.Is(err, ErrTargetMismatch) {
						t.Fatal("same shot in another episode", err)
					}
					for i := 0; i < 2; i++ {
						master.Revision, master.Commit = head.RevisionID, newID()
						head, err = s.importDelivery(ctx, p, master)
						if err != nil {
							t.Fatal("selected master", err)
						}
						again, err := start().importDelivery(ctx, p, master)
						if err != nil || again.RevisionID != head.RevisionID {
							t.Fatal("master replay", err)
						}
						doc, err := s.publicationDocument(ctx, p, master.ProjectID, head.RevisionID)
						if err != nil {
							t.Fatal(err)
						}
						body := objectOf(doc.Root[category])
						entries := listOf(body["deliverables"])
						last := objectOf(entries[len(entries)-1])
						if last["episode_key"] != "E2" || last["delivery_record_file_ids"] != nil || last["review"] != nil || !contentEqual(body["episodes"], root["episodes"]) {
							t.Fatal("changed selection or fabricated delivery")
						}
						clip := dramaClip{Episode: "E2", Scene: "S1", Shot: "SH003"}
						if source, err := dramaSource(dramaOwners(body), clip, head.Manifest, ref, ""); err != nil || source != file {
							t.Fatal("master hid shot source", err)
						}
					}
					delete(shot, "selected_result_file_id")
				}
				if !errors.Is(protectPersonalSelection(w, category, root), ErrForbidden) {
					t.Fatal("silent replacement")
				}
			})
		}
	}
}
