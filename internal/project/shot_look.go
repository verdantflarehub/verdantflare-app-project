package project

import (
	"context"
	"fmt"
	"strings"
)

// A human choice belongs to one material at one shot, never to a shot number alone.
type lookScope struct{ material, episode, scene, shot string }

func lookLocation(u contentObject) lookScope {
	t := objectOf(u["target"])
	return lookScope{str(u["global_key"]), str(t["episode_key"]), str(t["scene_key"]), str(t["shot_key"])}
}

func checkLookScopes(usages, globals map[string]contentObject) error {
	counts := map[lookScope]int{}
	for _, u := range usages {
		loc := lookLocation(u)
		counts[loc]++
		if old := str(u["replaces_global_key"]); old != "" {
			if u["human"] != true || old == loc.material || globals[old]["kind"] != "character" || globals[loc.material]["kind"] != "character" {
				return contentError("usages/"+str(u["key"]), "expected a manual character replacement")
			}
			loc.material = old
			counts[loc]++
		}
	}
	for _, u := range usages {
		if u["human"] != true {
			continue
		}
		loc := lookLocation(u)
		kind := str(globals[loc.material]["kind"])
		if (kind != "character" && kind != "wardrobe") || loc.scene == "" || loc.shot == "" || str(u["state_key"]) == "" ||
			u["segment"] != nil || u["setup_key"] != nil || u["camera_key"] != nil || counts[loc] != 1 ||
			(str(u["replaces_global_key"]) != "" && counts[lookScope{str(u["replaces_global_key"]), loc.episode, loc.scene, loc.shot}] != 1) {
			return contentError("usages/"+str(u["key"]), "expected one unambiguous shot appearance")
		}
	}
	return nil
}

func protectShotLooks(previous, next contentObject) error {
	// The same actor can edit interactively and invoke an agent. The calling channel
	// decides whether the actor may change the choice or only carry it forward.
	before, _ := indexObjects(previous["usages"], "usages")
	after, _ := indexObjects(next["usages"], "usages")
	for key, u := range after {
		if u["human"] == true && before[key]["human"] != true {
			return ErrForbidden
		}
	}
	var oldMaterials, newMaterials map[string]contentObject
	seen := map[[2]string]bool{}
	for key, u := range before {
		if u["human"] != true {
			continue
		}
		if !contentEqual(u, after[key]) {
			return ErrForbidden
		}
		if oldMaterials == nil {
			oldMaterials, _ = indexObjects(previous["globals"], "globals")
			newMaterials, _ = indexObjects(next["globals"], "globals")
		}
		material, state := str(u["global_key"]), str(u["state_key"])
		pair := [2]string{material, state}
		if seen[pair] {
			continue
		}
		seen[pair] = true
		old, now := oldMaterials[material], newMaterials[material]
		if old["kind"] != now["kind"] || !contentEqual(uniqueDramaObject(old["states"], state), uniqueDramaObject(now["states"], state)) {
			return ErrForbidden
		}
	}
	return nil
}

type lookShot struct {
	Episode string `json:"episode"`
	Scene   string `json:"scene"`
	Shot    string `json:"shot"`
}
type shotLook struct {
	Image    *frameChoice `json:"image,omitempty"`
	Default  bool         `json:"default,omitempty"`
	Reuse    string       `json:"reuse,omitempty"`
	Material string       `json:"material"`
	Replaces string       `json:"replaces,omitempty"`
	Origin   *lookShot    `json:"origin,omitempty"`
	State    string       `json:"state"`
	Version  string       `json:"version,omitempty"`
	Shots    []lookShot   `json:"shots"`
}
type shotLookRequest struct {
	ProjectID          string `json:"project_id"`
	ExpectedRevisionID string `json:"expected_revision_id"`
	CommitID           string `json:"commit_id"`
	Changes            struct {
		Look *shotLook `json:"set_shot_look"`
	} `json:"changes"`
}

func (s *Service) dashboardShotLook(ctx context.Context, p Principal, r shotLookRequest) (Result, error) {
	if p.ReviewOrigin != "human_interactive" {
		return Result{}, ErrForbidden
	}
	if !ValidID(r.ProjectID) || !ValidID(r.ExpectedRevisionID) || !ValidID(r.CommitID) || r.Changes.Look == nil {
		return Result{}, ErrInvalid
	}
	if err := writable(ctx, s.db, p, r.ProjectID); err != nil {
		return Result{}, err
	}
	doc, err := s.publicationDocument(ctx, p, r.ProjectID, r.ExpectedRevisionID)
	if err != nil {
		return Result{}, err
	}
	edit := *r.Changes.Look
	drama := objectOf(doc.Root["ai_short_drama"])
	if edit.Default {
		return s.adoptDefaultLook(ctx, p, r, doc, edit)
	}
	if edit.Reuse != "" || edit.Image != nil && defaultLookObject(edit.Image.Object) {
		return Result{}, ErrInvalid
	}
	if edit.Image != nil {
		if err := edit.addImage(drama, doc, r.CommitID); err != nil {
			return Result{}, err
		}
	}
	if err = edit.apply(drama, r.CommitID); err != nil {
		return Result{}, err
	}
	return s.commitDramaEdit(ctx, p, doc, r.CommitID, r)
}

func (edit shotLook) apply(d contentObject, commit string) error {
	g := uniqueDramaObject(d["globals"], edit.Material)
	if (g["kind"] != "character" && g["kind"] != "wardrobe") || uniqueDramaObject(g["states"], edit.State) == nil ||
		len(edit.Shots) == 0 || len(edit.Shots) > 10000 {
		return ErrInvalid
	}
	if edit.Version != "" {
		v := uniqueDramaObject(g["versions"], edit.Version)
		if v["state_key"] != edit.State || objectOf(v["review"])["state"] == "rejected" {
			return ErrInvalid
		}
	}
	available := map[lookShot]bool{}
	for _, e := range listOf(d["episodes"]) {
		for _, sc := range listOf(objectOf(e)["scenes"]) {
			for _, sh := range listOf(objectOf(sc)["shots"]) {
				available[lookShot{str(objectOf(e)["key"]), str(objectOf(sc)["key"]), str(objectOf(sh)["key"])}] = true
			}
		}
	}
	uses := listOf(d["usages"])
	source := edit.Material
	if edit.Replaces != "" {
		if edit.Image != nil || edit.Replaces == edit.Material || g["kind"] != "character" || uniqueDramaObject(d["globals"], edit.Replaces)["kind"] != "character" {
			return ErrInvalid
		}
		source = edit.Replaces
	}
	existing := map[lookScope][]int{}
	hidden := map[lookScope]string{}
	for i, row := range uses {
		u := objectOf(row)
		loc := lookLocation(u)
		existing[loc] = append(existing[loc], i)
		if old := str(u["replaces_global_key"]); old != "" {
			hidden[lookScope{old, loc.episode, loc.scene, loc.shot}] = loc.material
		}
	}
	// Resolve without modifying shared episode or scene appearances.
	resolve := func(loc lookScope) []int {
		if hidden[loc] != "" {
			return nil
		}
		if rows := existing[loc]; len(rows) > 0 {
			return rows
		}
		loc.shot = ""
		if rows := existing[loc]; len(rows) > 0 {
			return rows
		}
		loc.scene = ""
		return existing[loc]
	}
	next := append([]any(nil), uses...)
	bulk := len(edit.Shots) > 1 || edit.Origin != nil
	origin := edit.Origin
	var baseline [2]string
	if edit.Image != nil {
		if !lookObject(edit.Image.Object) || defaultLookObject(edit.Image.Object) || origin != nil {
			return ErrInvalid
		}
		k := strings.Split(edit.Image.Object, "/")
		here := lookShot{k[1], k[2], k[3]}
		bulk = bulk || edit.Shots[0] != here
		origin = &here
	}
	if bulk && origin != nil {
		if !available[*origin] {
			return ErrInvalid
		}
		rows := resolve(lookScope{source, origin.Episode, origin.Scene, origin.Shot})
		if len(rows) != 1 {
			return ErrConflict
		}
		u := objectOf(uses[rows[0]])
		if u["segment"] != nil {
			return ErrConflict
		}
		baseline = [2]string{str(u["state_key"]), str(u["version_key"])}
	}
	for i, shot := range edit.Shots {
		if !available[shot] {
			return ErrInvalid
		}
		delete(available, shot)
		loc := lookScope{source, shot.Episode, shot.Scene, shot.Shot}
		if hidden[loc] != "" {
			return ErrConflict
		}
		exact := existing[loc]
		rows := resolve(loc)
		if len(rows) > 1 {
			return ErrConflict
		}
		var prior contentObject
		if len(rows) == 1 {
			prior = objectOf(uses[rows[0]])
		}
		original := str(prior["replaces_global_key"])
		if edit.Replaces != "" {
			target := lookScope{edit.Material, shot.Episode, shot.Scene, shot.Shot}
			if prior == nil || len(resolve(target)) != 0 || (hidden[target] != "" && hidden[target] != source) {
				return ErrConflict
			}
			if original == "" {
				original = source
			} else if len(resolve(lookScope{source, shot.Episode, shot.Scene, ""})) > 0 {
				// A new scene appearance for the stand-in would resurface.
				return ErrConflict
			}
		}
		if prior["segment"] != nil || prior["setup_key"] != nil || prior["camera_key"] != nil {
			return ErrConflict
		}
		if bulk {
			old := [2]string{str(prior["state_key"]), str(prior["version_key"])}
			if prior == nil || prior["human"] == true || ((i > 0 || origin != nil) && old != baseline) {
				return ErrConflict
			}
			baseline = old
		}
		row := contentObject{"global_key": edit.Material, "target": contentObject{"episode_key": shot.Episode, "scene_key": shot.Scene, "shot_key": shot.Shot}, "state_key": edit.State, "human": true}
		if edit.Version != "" {
			row["version_key"] = edit.Version
		}
		if original != "" && original != edit.Material {
			row["replaces_global_key"] = original
		}
		if len(exact) == 1 {
			row["key"] = prior["key"]
			if v, ok := prior["description"]; ok && edit.Replaces == "" {
				row["description"] = v
			}
			next[exact[0]] = row
		} else {
			row["key"] = fmt.Sprintf("look_%s_%d", strings.ReplaceAll(commit, "-", ""), i)
			next = append(next, row)
		}
	}
	if len(next) > 10000 {
		return ErrInvalid
	}
	d["usages"] = next
	return nil
}
