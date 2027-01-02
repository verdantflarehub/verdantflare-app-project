package project

import (
	"context"
	"strings"
)

// A storyboard is a creative input. Only a human's pinned choice on this
// exact shot can supply the picture for a personal video generation.
func shotFrameKey(category, object string) string {
	prefix := "shot/"
	if category == "video" {
		prefix = "board/"
	}
	key, ok := strings.CutPrefix(object, prefix)
	frame := "frame/" + key
	if !ok || !imageScope(category, frame) {
		return ""
	}
	return frame
}

func independentFrame(m Manifest, root contentObject, object string, w workbench, imported func(ContentRef) bool) (workField, bool) {
	frame := shotFrameKey(m.Category, object)
	pin := w[frame]["adopted"]
	if frame == "" || !pin.Human || !ValidID(pin.Version) || !ValidID(pin.FileVersion) || !ValidID(pin.Value) {
		return workField{}, false
	}
	shot, field := frameTarget(m.Category, root, frame)
	if shot == nil || shot[field] != pin.Value || shot["run_ref"] != nil || str(shot["selected_result_file_id"]) != "" ||
		!frameBase(m, frameInput(m.Category, shot), w[frame], pin) {
		return workField{}, false
	}
	if review := shot["review"]; review != nil && !contentEqual(review, contentObject{"state": "unreviewed"}) {
		return workField{}, false
	}
	for _, key := range []string{"versions", "selected_versions", "generation_record_file_ids"} {
		if len(listOf(shot[key])) != 0 {
			return workField{}, false
		}
	}
	for _, file := range m.Files {
		if strings.HasPrefix(file.Path, "Production/") {
			return workField{}, false
		}
	}
	ref, err := pinnedValue(m, "reference", pin.Value)
	return pin, err == nil && pin.workValue == ref && personalTakes(m, root, shot, w[object], imported)
}

// A user import is a viewing option, never a substitute for the adopted
// storyboard. All takes must be unreviewed imports from the current author.
func personalTakes(m Manifest, root, shot contentObject, row map[string]workField, imported func(ContentRef) bool) bool {
	ids := listOf(shot["result_file_ids"])
	keys := listOf(shot["take_keys"])
	if len(ids) == 0 && len(keys) == 0 {
		return true
	}
	if imported == nil || row["selected"].Value != "" {
		return false
	}
	if m.Category == "creative_video" {
		if len(ids) != 0 {
			return false
		}
		takes, err := indexObjects(root["takes"], "takes")
		if err != nil {
			return false
		}
		members := map[string]bool{}
		for _, key := range keys {
			take := takes[str(key)]
			if take == nil || members[str(key)] || take["shot_key"] != shot["key"] || take["status"] != "candidate" || take["run_ref"] != nil {
				return false
			}
			members[str(key)] = true
			ids = append(ids, take["file_id"])
		}
		for _, edit := range listOf(root["edits"]) {
			for _, item := range listOf(objectOf(edit)["items"]) {
				if members[str(objectOf(item)["take_key"])] {
					return false
				}
			}
		}
	} else if len(keys) != 0 {
		return false
	}
	refs := map[string]ContentRef{}
	for _, raw := range ids {
		id := str(raw)
		if _, exists := refs[id]; exists || !ValidID(id) {
			return false
		}
		refs[id] = ContentRef{}
	}
	for _, selection := range m.Selections {
		for _, id := range selection.FileIDs {
			if _, used := refs[id]; used {
				return false
			}
		}
	}
	for _, f := range m.Files {
		if _, ok := refs[f.ID]; ok {
			if (f.Role != "reference" && f.Role != "video") || !strings.HasSuffix(strings.ToLower(f.Path), ".mp4") {
				return false
			}
			refs[f.ID] = f.Content
		}
	}
	for _, ref := range refs {
		if !ref.Valid() || !imported(ref) {
			return false
		}
	}
	return true
}

func ownImport(v ContentVersion, ref ContentRef, p Principal, project string) bool {
	return v.SchemaVersion == 2 && v.ContentRef == ref && v.CreatedBy == p.SubjectID &&
		v.OrganizationID == p.OrganizationID && v.Source == (Source{Kind: "user_import", ProjectID: project}) &&
		v.MIME == "video/mp4" && v.Size > 0 && validCrewDigest(v.SHA256)
}

// Do not infer personal work from an absent phase on a later revision.
// Reading the catalog, quoting and submitting use this same check. Repeat
// it under the project lock before recording an original as a candidate.
func (s *Service) independentShot(ctx context.Context, q queryer, p Principal, m Manifest, revisionID, object string) (string, error) {
	w, err := readWorkbench(m)
	if err != nil {
		return "", err
	}
	if !w[shotFrameKey(m.Category, object)]["adopted"].Human {
		return "", nil
	}
	root, err := s.readFrameRevision(ctx, p, m, revisionID)
	if err != nil {
		return "", err
	}
	pin, ok := independentFrame(m, root, object, w, func(ref ContentRef) bool {
		v, err := s.cachedMetadata(ctx, p, ref, Access{ProjectID: m.ProjectID, RevisionID: revisionID})
		return err == nil && ownImport(v, ref, p, m.ProjectID)
	})
	if !ok {
		return "", nil
	}
	personal, err := ownFrameCommits(ctx, q, p, m.ProjectID, []string{pin.Version})
	if err != nil || !personal {
		return "", err
	}
	return pin.FileVersion, nil
}

func independentInputs(m Manifest, w workbench, object string) string {
	doc, ok := crewDocument(m)
	pin := w[shotFrameKey(m.Category, object)]["adopted"]
	row := w[object]
	if !ok || !doc.Valid() || !pin.Human || !ValidID(pin.FileVersion) || !ValidID(pin.Version) || !row["prompt"].Human ||
		(row["reference"].Value != "" && row["reference"].workValue != pin.workValue) {
		return ""
	}
	return strings.Join([]string{previewInputsFor(m, row), object, doc.VersionID, pin.Version, pin.FileVersion}, "|")
}

func ownFrameCommits(ctx context.Context, q queryer, p Principal, project string, commits []string) (bool, error) {
	var personal bool
	err := q.QueryRow(ctx, `SELECT (SELECT count(DISTINCT commit_id) FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2
  AND commit_id=ANY($3::uuid[]) AND created_by=$4 AND state='committed')=cardinality($3::uuid[])
  AND NOT EXISTS (SELECT 1 FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2
  AND state='committed' AND (plan ? 'film' OR plan ? 'director_trace'))
  AND NOT EXISTS (SELECT 1 FROM studio.project_crew_tasks WHERE organization_id=$1 AND project_id=$2)`,
		p.OrganizationID, project, commits, p.SubjectID).Scan(&personal)
	return personal, err
}
