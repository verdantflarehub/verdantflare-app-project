package project

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// One image draft per appearance. State and parent version are saved with
// the instruction, never inferred from the newest unselected result.
func lookObject(key string) bool {
	return strings.HasPrefix(key, "look/") && strings.Count(key, "/") == 4 && workObject.MatchString(key)
}
func dramaImage(key string) bool { return frameObject(key) || lookObject(key) }
func lookOwner(d contentObject, key string) contentObject {
	if !lookObject(key) {
		return nil
	}
	k := strings.Split(key, "/")
	if frameShot(d, strings.Join([]string{"frame", k[1], k[2], k[3]}, "/")) == nil {
		return nil
	}
	g := uniqueDramaObject(d["globals"], k[4])
	if g["kind"] != "character" && g["kind"] != "wardrobe" {
		return nil
	}
	return g
}

var shotLookKey = regexp.MustCompile("^look_[a-f0-9]{32}$")

func lookOriginal(g contentObject, m Manifest, state, version string) (string, error) {
	if uniqueDramaObject(g["states"], state) == nil {
		return "", ErrConflict
	}
	images := map[string]bool{}
	for _, file := range m.Files {
		if guideImage.MatchString(file.Path) && !strings.HasPrefix(file.Path, "workbench/mask/") {
			images[file.ID] = true
		}
	}
	selected := map[string]bool{}
	for _, item := range listOf(g["selected_versions"]) {
		sel := objectOf(item)
		if sel["state_key"] == state {
			selected[str(sel["version_key"])] = true
		}
	}
	hasSharedVersion := false
	for _, item := range listOf(g["versions"]) {
		v := objectOf(item)
		k := str(v["key"])
		hasSharedVersion = hasSharedVersion || !shotLookKey.MatchString(k)
		if v["state_key"] != state || objectOf(v["review"])["state"] == "rejected" || (version != "" && k != version) || (version == "" && !selected[k]) {
			continue
		}
		for _, ref := range listOf(v["file_refs"]) {
			if id := str(objectOf(ref)["file_id"]); images[id] {
				return id, nil
			}
		}
		if version != "" {
			return "", nil
		}
	}
	if version != "" {
		return "", ErrConflict
	}
	// Only legacy single-state material has an unambiguous unscoped picture.
	if len(listOf(g["states"])) == 1 && !hasSharedVersion {
		for _, key := range []string{"file_ids", "reference_file_ids"} {
			for _, id := range listOf(g[key]) {
				if images[str(id)] {
					return str(id), nil
				}
			}
		}
	}
	return "", nil
}

// Register a new production version and pin only the requested appearances
// in the same commit. This never sets a review decision or global selection.
func (edit *shotLook) addImage(d contentObject, doc publicationDocument, commit string) error {
	op := edit.Image
	if !lookObject(op.Object) || !ValidID(op.File) || !ValidID(op.Version) || len(edit.Shots) == 0 {
		return ErrInvalid
	}
	k := strings.Split(op.Object, "/")
	if k[4] != edit.Material {
		return ErrInvalid
	}

	g := lookOwner(d, op.Object)
	m := doc.Opened.Manifest
	original, err := lookOriginal(g, m, edit.State, edit.Version)
	if err != nil || original == op.File {
		return ErrConflict
	}
	w, err := readWorkbench(m)
	if err != nil {
		return err
	}
	row := w[op.Object]
	var file File
	for _, f := range m.Files {
		if f.ID == op.File && f.Content.VersionID == op.Version && guideImage.MatchString(f.Path) && !strings.HasPrefix(f.Path, "workbench/mask/") {
			file = f
		}
	}
	if file.ID == "" || !previewSelectable(m, w, op.Object, workField{workValue: workValue{Value: op.File, FileVersion: op.Version}}) {
		return ErrConflict
	}
	basis, note := doc.Opened.RevisionID, "采用项目图片"
	if _, generated := row["generation"].CandidateInputs[op.Version]; generated {
		var receipt previewReceipt
		if json.Unmarshal([]byte(row["generation"].Value), &receipt) != nil || !ValidID(receipt.Revision) || (receipt.Status != "completed" && receipt.Status != "succeeded") ||
			row["candidate"].Value != op.File || row["candidate"].FileVersion != op.Version ||
			row["look_state"].Value != edit.State || row["look_version"].Value != edit.Version ||
			row["source"].Value != doc.File.Content.VersionID || row["reference"].Value != original {
			return ErrConflict
		}
		found := false
		for _, output := range receipt.Outputs {
			if output.ID == "vfa1_"+op.Version {
				found = true
			}
		}
		if !found {
			return ErrConflict
		}
		basis, note = receipt.Revision, row["prompt"].Value
	} else if strings.HasPrefix(file.Path, "workbench/candidate/") {
		return ErrConflict
	}
	versions := listOf(g["versions"])
	key := "look_" + strings.ReplaceAll(commit, "-", "")
	state := uniqueDramaObject(g["states"], edit.State)
	v := contentObject{"key": key, "label": fmt.Sprintf("%s · 造型 %d", str(state["name"]), len(versions)+1), "state_key": edit.State,
		"basis_revision_id": basis, "change_note": note, "generation_record_file_ids": []any{}, "review": contentObject{"state": "unreviewed"},
		"file_refs": []any{contentObject{"file_id": file.ID, "content_ref": file.Content, "purpose": "image"}}}
	if edit.Version != "" {
		v["parent_version_key"] = edit.Version
	}
	g["versions"] = append(versions, v)
	edit.Version = key
	return nil
}
