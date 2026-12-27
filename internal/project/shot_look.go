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
		counts[lookLocation(u)]++
	}
	for _, u := range usages {
		if u["human"] != true {
			continue
		}
		loc := lookLocation(u)
		kind := str(globals[loc.material]["kind"])
		if (kind != "character" && kind != "wardrobe") || loc.scene == "" || loc.shot == "" || str(u["state_key"]) == "" ||
			u["segment"] != nil || u["setup_key"] != nil || u["camera_key"] != nil || counts[loc] != 1 {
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
	Material string     `json:"material"`
	State    string     `json:"state"`
	Version  string     `json:"version,omitempty"`
	Shots    []lookShot `json:"shots"`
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
	if err = r.Changes.Look.apply(objectOf(doc.Root["ai_short_drama"]), r.CommitID); err != nil {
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
	existing := map[lookShot][]int{}
	for i, row := range uses {
		scope := lookLocation(objectOf(row))
		if scope.material == edit.Material {
			k := lookShot{scope.episode, scope.scene, scope.shot}
			existing[k] = append(existing[k], i)
		}
	}
	// Keep the original array and objects untouched until all targets have passed.
	next := append([]any(nil), uses...)
	var baseline [2]string
	for i, shot := range edit.Shots {
		if !available[shot] {
			return ErrInvalid
		}
		delete(available, shot)
		exact := existing[shot]
		rows := exact
		if len(rows) == 0 {
			rows = existing[lookShot{shot.Episode, shot.Scene, ""}]
		}
		if len(rows) == 0 {
			rows = existing[lookShot{Episode: shot.Episode}]
		}
		if len(rows) > 1 {
			return ErrConflict
		}
		var prior contentObject
		if len(rows) == 1 {
			prior = objectOf(uses[rows[0]])
		}
		if prior["segment"] != nil || prior["setup_key"] != nil || prior["camera_key"] != nil {
			return ErrConflict
		}
		if len(edit.Shots) > 1 {
			old := [2]string{str(prior["state_key"]), str(prior["version_key"])}
			if prior == nil || prior["human"] == true || (i > 0 && old != baseline) {
				return ErrConflict
			}
			baseline = old
		}
		row := contentObject{"global_key": edit.Material, "target": contentObject{"episode_key": shot.Episode, "scene_key": shot.Scene, "shot_key": shot.Shot}, "state_key": edit.State, "human": true}
		if edit.Version != "" {
			row["version_key"] = edit.Version
		}
		if len(exact) == 1 {
			row["key"] = prior["key"]
			if v, ok := prior["description"]; ok {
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
