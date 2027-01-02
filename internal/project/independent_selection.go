package project

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Only a single interactive edit may promote an archived personal preview.
// Attachment, suggestions, crew decisions and ordinary drafts keep their own paths.
func (s *Service) selectPersonalClip(ctx context.Context, tx pgx.Tx, p Principal, m Manifest, req CommitRequest) (preparePlan, error) {
	op := (*req.Changes.Workbench)[0]
	w, err := readWorkbench(m)
	if err != nil {
		return preparePlan{}, err
	}
	row := w[op.Object]
	choice := row["selected"]
	if err := choice.apply(m, op, req.CommitID, true); err != nil {
		return preparePlan{}, err
	}
	if _, ok := crewDocument(m); !ok || shotFrameKey(m.Category, op.Object) == "" || row["generation"].CandidateInputs[choice.FileVersion] == "" || m.Category == "video" {
		return prepareWorkbench(true)(m, req)
	}
	if *req.Changes != (Changes{Workbench: req.Changes.Workbench}) || req.Manifest != nil || len(req.Reselected) != 0 || p.ReviewOrigin != "human_interactive" {
		return preparePlan{}, ErrForbidden
	}
	file, ok := personalCandidate(m, w, op.Object, choice)
	if !ok {
		return preparePlan{}, ErrConflict
	}
	version, err := s.independentShot(ctx, tx, p, m, req.ExpectedRevisionID, op.Object)
	if err != nil {
		return preparePlan{}, err
	}
	if version == "" {
		return preparePlan{}, ErrConflict
	}
	v, err := s.cachedMetadata(ctx, p, file.Content, Access{ProjectID: req.ProjectID, RevisionID: req.ExpectedRevisionID})
	if err != nil {
		return preparePlan{}, err
	}
	run := RunRef{ServiceID: v.Source.ServiceID, RunID: v.Source.RunID}
	if !ownShotOutput(v, p, m.ProjectID, file.Content) || !slices.Contains(m.RunRefs, run) {
		return preparePlan{}, ErrForbidden
	}
	opened := OpenResult{Result: Result{ProjectID: m.ProjectID, Manifest: m, RevisionID: req.ExpectedRevisionID}}
	doc, err := s.readTypedDocument(ctx, p, opened, m.Category)
	if err != nil {
		return preparePlan{}, err
	}
	if err := registerPersonalClip(m.Category, objectOf(doc.Root[m.Category]), op.Object, file.ID, req.CommitID, run); err != nil {
		return preparePlan{}, err
	}
	expanded, err := doc.commit(req.CommitID)
	if err != nil {
		return preparePlan{}, err
	}
	plan, err := changedWithInlineLimit(m, expanded, MaxManifestBytes)
	if err != nil {
		return preparePlan{}, err
	}
	row["selected"] = choice
	plan.Manifest.Extensions = maps.Clone(m.Extensions)
	plan.Manifest.Extensions[workbenchKey], err = json.Marshal(w)
	return plan, err
}

func ownShotOutput(v ContentVersion, p Principal, project string, ref ContentRef) bool {
	src := v.Source
	return v.SchemaVersion == 2 && v.ContentRef == ref && v.OrganizationID == p.OrganizationID && v.CreatedBy == p.SubjectID &&
		src.ProjectID == project && src.Kind == "task_output" && (src.ServiceID == "video" || src.ServiceID == "video-mcp") && src.RunID != "" &&
		(v.MIME == "video/mp4" || v.MIME == "video/webm") && v.Size > 0 && validCrewDigest(v.SHA256)
}

func personalCandidate(m Manifest, w workbench, object string, choice workField) (File, bool) {
	row := w[object]
	gen := row["generation"]
	stamp := independentInputs(m, w, object)
	if !choice.Human || row["selected"].Value != "" || !gen.Human || stamp == "" || gen.CandidateInputs[choice.FileVersion] != stamp ||
		!slices.Contains(gen.VerifiedOutputs, choice.FileVersion) {
		return File{}, false
	}
	var file File
	for _, f := range m.Files {
		if f.Content.VersionID != choice.FileVersion {
			continue
		}
		if f.ID != choice.Value || file.ID != "" || !f.Content.Valid() {
			return File{}, false
		}
		file = f
	}
	return file, file.ID != ""
}

func registerPersonalClip(category string, root contentObject, object, file, key string, run RunRef) error {
	shot, _ := frameTarget(category, root, shotFrameKey(category, object))
	if shot == nil {
		return ErrConflict
	}
	switch category {
	case "creative_video":
		for _, raw := range listOf(root["takes"]) {
			t := objectOf(raw)
			if t["file_id"] == file || t["key"] == key || (t["shot_key"] == shot["key"] && t["status"] == "selected") {
				return ErrConflict
			}
		}
		shot["take_keys"] = append(listOf(shot["take_keys"]), key)
		root["takes"] = append(listOf(root["takes"]), contentObject{"key": key, "shot_key": shot["key"], "status": "selected", "file_id": file,
			"run_ref": contentObject{"service_id": run.ServiceID, "run_id": run.RunID}})
	case "ai_short_drama":
		if str(shot["selected_result_file_id"]) != "" || len(listOf(shot["versions"])) != 0 {
			return ErrConflict
		}
		for _, owner := range dramaOwners(root) {
			if hasString(owner["result_file_ids"], file) {
				return ErrConflict
			}
		}
		shot["result_file_ids"] = append(listOf(shot["result_file_ids"]), file)
		shot["selected_result_file_id"] = file
	default:
		return ErrInvalid
	}
	return nil
}

// Director and MCP saves must carry the user's shot choice forward.
func protectPersonalSelection(w workbench, category string, root contentObject) error {
	for object, row := range w {
		pin := row["selected"]
		if !strings.HasPrefix(object, "shot/") || !pin.Human || pin.FileVersion == "" ||
			!strings.Contains(row["generation"].CandidateInputs[pin.FileVersion], "|"+object+"|") {
			continue
		}
		shot, _ := frameTarget(category, root, shotFrameKey(category, object))
		if shot == nil {
			return ErrForbidden
		}
		if category == "ai_short_drama" {
			if shot["selected_result_file_id"] != pin.Value {
				return ErrForbidden
			}
		} else if category == "creative_video" && !slices.ContainsFunc(listOf(root["takes"]), func(raw any) bool {
			t := objectOf(raw)
			return t["shot_key"] == shot["key"] && t["file_id"] == pin.Value && t["status"] == "selected"
		}) {
			return ErrForbidden
		}
	}
	return nil
}
