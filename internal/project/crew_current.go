package project

import (
	"context"
	"strings"
)

// A pinned media file can still exist after a user has changed the shot.
// Recheck effective inputs, not just the presence of the original file.
// Loading a new candidate or recording progress is not an input change.
func crewWorkCurrent(a CrewAssignment, before, after Manifest, selectedTake bool) bool {
	if before.Category != after.Category || before.ProjectID != after.ProjectID {
		return false
	}
	old, err := readWorkbench(before)
	if err != nil {
		return false
	}
	next, err := readWorkbench(after)
	if err != nil {
		return false
	}
	scope := "shot/" + a.TargetKey
	if before.Category == "video" {
		scope = "board/" + a.TargetKey
	}
	if before.Category == "ai_short_drama" {
		if a.SceneKey == "" || a.EpisodeKey == "" {
			return contentEqual(old, next)
		}
		scope = strings.Join([]string{"shot", a.EpisodeKey, a.SceneKey, a.TargetKey}, "/")
	}
	for _, key := range []string{"main", scope, mvAudioObject} {
		for _, field := range []string{"requirement", "direction", "plan", "priority", "first", "prompt", "reference", "selected", "scene", "brief", "cast", "board", "camera", "lighting", "sound", "retake"} {
			// A request for the next take does not undo a past selection.
			if selectedTake && key == scope && field == "retake" {
				continue
			}
			x, y := old[key][field], next[key][field]
			if x.Version != y.Version || x.workValue != y.workValue || x.Human != y.Human {
				return false
			}
		}
	}
	return true
}

func crewDocument(m Manifest) (ContentRef, bool) {
	for _, d := range m.DomainDocuments {
		if d.Type != "project-content" {
			continue
		}
		for _, f := range m.Files {
			if f.ID == d.FileID {
				return f.Content, f.Content.Valid()
			}
		}
		return ContentRef{}, false
	}
	return ContentRef{}, true
}

// Compare the state and fixed version used by this appearance. Unchosen
// alternatives (including looks for other ages) must not interrupt a take.
func crewMaterial(g, u contentObject) contentObject {
	if g == nil {
		return nil
	}
	out := contentObject{}
	for _, k := range []string{"key", "kind", "name", "description", "definition_refs", "asset_id", "asset_version_id", "reference_file_ids", "file_ids", "input_global_keys", "character_source", "music_source"} {
		out[k] = g[k]
	}
	state := str(u["state_key"])
	if setup := str(u["setup_key"]); setup != "" {
		item := uniqueDramaObject(g["setups"], setup)
		out["setup"] = item
		if state == "" {
			state = str(item["state_key"])
		}
	}
	if state != "" {
		out["state"] = uniqueDramaObject(g["states"], state)
	}
	if key := str(u["version_key"]); key != "" {
		out["fixed"] = uniqueDramaObject(g["versions"], key)
	} else {
		for _, raw := range listOf(g["selected_versions"]) {
			v := objectOf(raw)
			// A manual text-only choice and an unspecified age do not inherit a new default.
			if (g["kind"] == "character" || g["kind"] == "wardrobe") && v["purpose"] == "image" && (u["human"] == true || state == "") {
				continue
			}
			if k := str(v["state_key"]); state != "" && k != "" && k != state {
				continue
			}
			key := str(v["version_key"])
			out["selected/"+key] = []any{v, uniqueDramaObject(g["versions"], key)}
		}
	}
	return out
}

// Only project content relevant to this episode, scene and shot travels with
// an assignment. A same-numbered shot in another episode must not block it.
func crewDramaInputs(root contentObject, a CrewAssignment) contentObject {
	d := objectOf(root["ai_short_drama"])
	ep := uniqueDramaObject(d["episodes"], a.EpisodeKey)
	scene := uniqueDramaObject(ep["scenes"], a.SceneKey)
	shot := uniqueDramaObject(scene["shots"], a.TargetKey)
	if a.EpisodeKey == "" || a.SceneKey == "" || shot == nil {
		return nil
	}
	refs := contentObject{}
	out := contentObject{"project_script_file_id": d["script_file_id"], "script_file_id": ep["script_file_id"], "episode": ep["overview"], "scene": scene["overview"], "definitions": scene["definition_refs"]}
	for _, field := range []string{"title", "overview", "script_anchor", "duration_seconds", "segments", "image_file_id", "reference_file_ids", "selected_versions", "selected_result_file_id", "definition_refs", "continuity_keys"} {
		out[field] = shot[field]
	}
	for _, v := range listOf(shot["selected_versions"]) {
		k := str(objectOf(v)["version_key"])
		out["selected/"+k] = uniqueDramaObject(shot["versions"], k)
	}
	for _, v := range listOf(shot["continuity_keys"]) {
		out["continuity/"+str(v)] = uniqueDramaObject(d["continuity"], str(v))
	}
	// Resolve inherited appearance choices with the same precedence as shotUses.
	type usage struct {
		row      contentObject
		material string
		level    int
	}
	var rows []usage
	most := map[string]int{}
	hidden := map[string]bool{}
	for _, item := range listOf(d["usages"]) {
		u := objectOf(item)
		loc := lookLocation(u)
		if loc.episode != a.EpisodeKey || loc.scene != "" && loc.scene != a.SceneKey || loc.shot != "" && loc.shot != a.TargetKey {
			continue
		}
		if old := str(u["replaces_global_key"]); old != "" {
			hidden[old] = true
		}
		if _, exists := refs[loc.material]; !exists {
			refs[loc.material] = uniqueDramaObject(d["globals"], loc.material)
		}
		kind := str(objectOf(refs[loc.material])["kind"])
		level := 0
		if (kind == "character" || kind == "wardrobe") && u["segment"] == nil {
			level = 1
			if loc.scene != "" {
				level = 2
			}
			if loc.shot != "" {
				level = 3
			}
			most[loc.material] = max(most[loc.material], level)
		}
		rows = append(rows, usage{u, loc.material, level})
	}
	for _, r := range rows {
		if !hidden[r.material] && (r.level == 0 || r.level == most[r.material]) {
			out["usage/"+str(r.row["key"])] = []any{r.row, crewMaterial(objectOf(refs[r.material]), r.row)}
		}
	}
	return out
}

// Scoped to one call, one project and one head. Keep only the last source
// revision so a long history cannot retain a page of large project documents.
type crewInputCheck struct {
	source        string
	manifest      Manifest
	before, after contentObject
	unchanged     map[string]File
}

// A definition, reference or script may be updated under the same file ID
// without rewriting project-content. Reuse the document's file validation on
// just the active shot. Appending a candidate does not change any prior file.
func unchangedCrewFiles(old, current Manifest) map[string]File {
	files := make(map[string]File, len(current.Files))
	for _, f := range current.Files {
		files[f.ID] = f
	}
	changed := false
	for _, f := range old.Files {
		if next, ok := files[f.ID]; !ok || next.Content != f.Content {
			delete(files, f.ID)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return files
}

func (check *crewInputCheck) current(s *Service, ctx context.Context, q queryer, p Principal, a CrewAssignment, head string, current Manifest) (bool, error) {
	return check.matches(s, ctx, q, p, a, head, current, false)
}

// Only read back an existing decision here. Dispatch, submission and selection
// always use current(), which checks the complete brief.
func (check *crewInputCheck) selectedTake(s *Service, ctx context.Context, q queryer, p Principal, a CrewAssignment, head string, current Manifest) (bool, error) {
	selected := current.Category == "ai_short_drama" && a.Kind == "crew" && a.Stage == "shooting" && a.shotJob()
	return check.matches(s, ctx, q, p, a, head, current, selected)
}

func (check *crewInputCheck) matches(s *Service, ctx context.Context, q queryer, p Principal, a CrewAssignment, head string, current Manifest, selectedTake bool) (bool, error) {
	if a.TargetKind == "shot_range" {
		return check.rangeCurrent(s, ctx, q, p, a, head, current, selectedTake)
	}
	if a.TargetKind != "shot" || a.Revision == head {
		return true, nil
	}
	if check.source != a.Revision || check.source == "" {
		old, _, err := revision(ctx, q, p.OrganizationID, current.ProjectID, a.Revision)
		if err != nil {
			return false, err
		}
		check.source, check.manifest, check.before = a.Revision, old, nil
		if current.Category == "ai_short_drama" {
			check.unchanged = unchangedCrewFiles(old, current)
		}
	}
	old := check.manifest
	if !crewWorkCurrent(a, old, current, selectedTake) {
		return false, nil
	}
	x, ok := crewDocument(old)
	y, valid := crewDocument(current)
	if !ok || !valid {
		return false, nil
	}
	if x == y && (!x.Valid() || check.unchanged == nil) {
		return true, nil
	}
	if current.Category != "ai_short_drama" || !x.Valid() || !y.Valid() {
		return false, nil
	}
	if check.before == nil {
		before, ok, err := s.readProjectContentDoc(ctx, p, old, a.Revision)
		if err != nil || !ok {
			return false, err
		}
		check.before = before
	}
	base := crewDramaInputs(check.before, a)
	if base == nil || (check.unchanged != nil && checkCurrentFiles(base, check.unchanged, "shot") != nil) {
		return false, nil
	}
	if x == y {
		return true, nil
	}
	if check.after == nil {
		after, ok, err := s.readProjectContentDoc(ctx, p, current, head)
		if err != nil || !ok {
			return false, err
		}
		check.after = after
	}
	return contentEqual(base, crewDramaInputs(check.after, a)), nil
}
