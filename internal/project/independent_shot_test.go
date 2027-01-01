package project

import (
	"encoding/json"
	"testing"
)

func TestIndependentShotRequiresPersonalFixedBoardAndNoProduction(t *testing.T) {
	for category, object := range map[string]string{"creative_video": "shot/S2", "ai_short_drama": "shot/E/C/S2", "video": "board/S2"} {
		t.Run(category, func(t *testing.T) {
			img := File{ID: newID(), Path: "own.png", Content: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}
			doc := File{ID: newID(), Path: "project-content.json", Content: ContentRef{StoreID: newID(), ArtifactID: newID(), VersionID: newID()}}
			m := Manifest{Category: category, Files: []File{img, doc}, DomainDocuments: []DomainDocument{{Type: "project-content", FileID: doc.ID}}}
			shot := contentObject{"key": "S2", "image_file_id": img.ID, "storyboard_file_id": img.ID}
			shots := []any{shot}
			root := contentObject{"shots": shots, "storyboards": shots, "episodes": []any{contentObject{"key": "E", "scenes": []any{contentObject{"key": "C", "shots": shots}}}}}
			frame := shotFrameKey(category, object)
			pin := workField{Human: true, Version: newID(), workValue: workValue{Value: img.ID, FileVersion: img.Content.VersionID}}
			w := workbench{frame: {"adopted": pin}, object: {"prompt": {Human: true, Version: newID(), workValue: workValue{Value: "提灯"}}}}
			if _, ok := independentFrame(m, root, object, w); !ok {
				t.Fatal("missing personal shot")
			}
			for _, other := range []string{"main", "draft/S2", "shot/E/B/S2", "shot/S1", "board/E/C/S2"} {
				if _, ok := independentFrame(m, root, other, w); ok {
					t.Fatal(other)
				}
			}
			for _, k := range []string{"versions", "selected_versions", "take_keys", "result_file_ids", "run_ref"} {
				shot[k] = []any{"existing"}
				if _, ok := independentFrame(m, root, object, w); ok {
					t.Fatal(k)
				}
				delete(shot, k)
			}
			for _, change := range []func(*workField){func(f *workField) { f.Human = false }, func(f *workField) { f.FileVersion = newID() }, func(f *workField) { f.Value = newID() }} {
				bad := pin
				change(&bad)
				w[frame]["adopted"] = bad
				if _, ok := independentFrame(m, root, object, w); ok {
					t.Fatal("invalid adoption")
				}
			}
			w[frame]["adopted"] = pin
			original, head := newID(), newID()
			media := "vfa1_" + newID()
			op := WorkbenchChange{Object: object, Field: "candidate", Action: "attach", Value: &media, TaskID: "video1", SHA256: "sum"}
			stamp := independentInputs(m, w, object)
			if stamp == "" {
				t.Fatal("empty stamp")
			}
			source := Source{Kind: "task_output", ServiceID: "video", RunID: op.TaskID}
			load := func(id string) (Manifest, error) {
				saved := w
				if id == head {
					receipt, _ := json.Marshal(map[string]any{"taskId": op.TaskID, "revision": original, "versions": stamp, "status": "completed", "outputs": []map[string]string{{"artifactId": media, "sha256": "sum"}}})
					saved = workbench{object: {"generation": {Human: true, workValue: workValue{Value: string(receipt)}}}}
				}
				raw, _ := json.Marshal(saved)
				m.Extensions = map[string]json.RawMessage{workbenchKey: raw}
				return m, nil
			}
			if got, err := resolvePreviewInputs(head, op, source, load); err != nil || got != stamp {
				t.Fatal(err)
			}
			op.Field = "selected"
			if _, err := resolvePreviewInputs(head, op, source, load); err == nil {
				t.Fatal("auto select")
			}
			op.Field = "candidate"
			pin.Version = newID()
			w[frame]["adopted"] = pin
			if _, err := resolvePreviewInputs(head, op, source, load); err == nil {
				t.Fatal("reused another pin")
			}
		})
	}
}
