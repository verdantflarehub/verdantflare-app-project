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

func independentFrame(m Manifest, root contentObject, object string, w workbench) (workField, bool) {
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
	for _, key := range []string{"versions", "selected_versions", "take_keys", "result_file_ids"} {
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
	return pin, err == nil && pin.workValue == ref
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
	pin, ok := independentFrame(m, root, object, w)
	if !ok {
		return "", nil
	}
	var personal bool
	err = q.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2
  AND commit_id=$3 AND created_by=$4 AND state='committed')
  AND NOT EXISTS (SELECT 1 FROM studio.project_commits WHERE organization_id=$1 AND project_id=$2
  AND state='committed' AND (plan ? 'film' OR plan ? 'director_trace'))
  AND NOT EXISTS (SELECT 1 FROM studio.project_crew_tasks WHERE organization_id=$1 AND project_id=$2)`,
		p.OrganizationID, m.ProjectID, pin.Version, p.SubjectID).Scan(&personal)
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
