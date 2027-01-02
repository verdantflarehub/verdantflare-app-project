package project

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Only returned for a saved range at a writable head. All reference versions
// and text are resolved here, never supplied by the embedded page.
type IndependentRange struct {
	Object   string   `json:"object"`
	ShotKeys []string `json:"shot_keys"`
	Seconds  int      `json:"seconds"`
	Prompt   string   `json:"prompt"`
	Images   []string `json:"images"`
	Versions string   `json:"versions"`
}

func rangeObject(category, object string) bool {
	return category == "ai_short_drama" && strings.HasPrefix(object, "range/") && strings.Count(object, "/") == 4 && workObject.MatchString(object)
}

func (s *Service) independentRange(ctx context.Context, q queryer, p Principal, m Manifest, revision, object string) (*IndependentRange, error) {
	if !rangeObject(m.Category, object) {
		return nil, ErrInvalid
	}
	w, err := readWorkbench(m)
	if err != nil {
		return nil, err
	}
	root, ok, err := s.readProjectContentDoc(ctx, p, m, revision)
	if !ok || err != nil {
		return nil, err
	}
	spec, commits := rangeSpecification(m, root, w, object, func(ref ContentRef) bool {
		v, e := s.cachedMetadata(ctx, p, ref, Access{ProjectID: m.ProjectID, RevisionID: revision})
		return e == nil && ownImport(v, ref, p, m.ProjectID)
	})
	if spec == nil {
		return nil, nil
	}
	personal, err := ownFrameCommits(ctx, q, p, m.ProjectID, commits)
	if !personal || err != nil {
		return nil, err
	}
	return spec, nil
}

func rangeSpecification(m Manifest, root contentObject, w workbench, object string, imported func(ContentRef) bool) (*IndependentRange, []string) {
	if !rangeObject(m.Category, object) {
		return nil, nil
	}
	k := strings.Split(object, "/")
	doc, ok := crewDocument(m)
	order, note := w[object]["order"], w[object]["requirement"]
	spec := &IndependentRange{Object: object}
	if !ok || !doc.Valid() || !order.Human || !note.Human || strings.TrimSpace(note.Value) == "" ||
		json.Unmarshal([]byte(order.Value), &spec.ShotKeys) != nil || len(spec.ShotKeys) < 2 || spec.ShotKeys[0] != k[3] ||
		spec.ShotKeys[len(spec.ShotKeys)-1] != k[4] {
		return nil, nil
	}
	scope := CrewAssignment{EpisodeKey: k[1], SceneKey: k[2], TargetKey: k[3], ShotKeys: spec.ShotKeys}
	if !scope.rangeOrder(root) {
		return nil, nil
	}
	d := objectOf(root[m.Category])
	files := map[string]File{}
	for _, f := range m.Files {
		files[f.ID] = f
	}
	// Number the first use of each fixed image. Reusing a picture across
	// shots never consumes a second slot or changes its meaning in the text.
	image := func(id string) int {
		f := files[id]
		if !f.Content.Valid() || !guideImage.MatchString(f.Path) || strings.HasPrefix(f.Path, "workbench/mask/") {
			return 0
		}
		if i := slices.Index(spec.Images, f.Content.VersionID); i >= 0 {
			return i + 1
		}
		spec.Images = append(spec.Images, f.Content.VersionID)
		return len(spec.Images)
	}
	var commits []string
	stamps := []string{doc.VersionID, order.Version, note.Version}
	lines := []string{"按以下顺序拍成一条连续视频。共同要求：" + note.Value}
	var seconds float64
	for _, key := range spec.ShotKeys {
		scope.TargetKey = key
		obj := strings.Join([]string{"shot", k[1], k[2], key}, "/")
		pin, ok := independentFrame(m, d, obj, w, imported)
		if !ok {
			return nil, nil
		}
		n := image(pin.Value)
		if n == 0 {
			return nil, nil
		}
		commits = append(commits, pin.Version)
		shot := frameShot(d, shotFrameKey(m.Category, obj))
		duration, _ := shot["duration_seconds"].(float64)
		seconds += duration
		lines = append(lines, fmt.Sprintf("%s（%g 秒，参考图 %d）", key, duration, n))
		row := w[obj]
		if ref := row["reference"]; ref.Value != "" && ref.workValue != pin.workValue {
			return nil, nil
		}
		for _, part := range []struct{ field, label string }{
			{"requirement", "要求"}, {"prompt", "拍摄"}, {"scene", "场次"}, {"cast", "出场"}, {"board", "动作"}, {"camera", "镜头"}, {"lighting", "灯光"}, {"sound", "对白与声音"}, {"retake", "补拍"},
		} {
			f, exists := row[part.field]
			stamps = append(stamps, f.Version)
			text := f.Value
			if !exists && part.field == "board" {
				text = str(shot["overview"])
				if text == "" {
					text = str(shot["title"])
				}
			}
			if strings.TrimSpace(text) != "" {
				lines = append(lines, part.label+"："+text)
			}
		}
		for _, seg := range listOf(shot["segments"]) {
			lines = append(lines, str(objectOf(seg)["label"]))
		}
		for _, raw := range listOf(shot["reference_file_ids"]) {
			idx := image(str(raw))
			if idx == 0 {
				return nil, nil
			}
			lines = append(lines, fmt.Sprintf("本镜参考图 %d", idx))
		}
		inputs := crewDramaInputs(root, scope)
		looks := map[[2]string][2]string{}
		for _, raw := range listOf(d["usages"]) {
			u := objectOf(raw)
			if inputs["usage/"+str(u["key"])] == nil {
				continue
			}
			g := uniqueDramaObject(d["globals"], str(u["global_key"]))
			state, version := str(u["state_key"]), str(u["version_key"])
			if g == nil {
				return nil, nil
			}
			if version == "" && state != "" && u["human"] != true {
				version = defaultLookVersion(g, state)
			}
			if g["kind"] == "character" || g["kind"] == "wardrobe" {
				slot := [2]string{str(u["global_key"]), str(objectOf(u["segment"])["label"])}
				choice := [2]string{state, version}
				if previous, exists := looks[slot]; exists && previous != choice {
					return nil, nil
				}
				looks[slot] = choice
			}
			label := strings.TrimSpace(strings.Join([]string{str(g["name"]), str(uniqueDramaObject(g["states"], state)["name"]), str(objectOf(u["segment"])["label"]), str(u["description"])}, " "))
			if version != "" {
				v := uniqueDramaObject(g["versions"], version)
				if v == nil || str(v["state_key"]) != state || objectOf(v["review"])["state"] == "rejected" {
					return nil, nil
				}
				label += " " + str(v["label"])
				for _, input := range listOf(v["file_refs"]) {
					ref := objectOf(input)
					if ref["purpose"] != "image" {
						continue
					}
					id := str(ref["file_id"])
					idx := image(id)
					if idx == 0 || !contentEqual(ref["content_ref"], files[id].Content) {
						return nil, nil
					}
					label += fmt.Sprintf(" 参考图 %d", idx)
				}
			}
			lines = append(lines, label)
		}
	}
	spec.Seconds = int(math.Round(seconds))
	if spec.Seconds <= 0 || math.Abs(float64(spec.Seconds)-seconds) >= 0.0000005 {
		return nil, nil
	}
	spec.Prompt = strings.Join(lines, "\n")
	spec.Versions, _ = digest([]any{spec, commits, stamps})
	return spec, commits
}
