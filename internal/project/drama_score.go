package project

import (
	"strings"
	"unicode/utf8"
)

// A cue is a music requirement belonging to this drama, not an approved
// recording. A subsequent music_source binds a fixed song to this cue.
func (edit dramaTextEdit) addScore(d contentObject, commit string) error {
	if d == nil || edit.Kind != "score" || !ValidID(commit) || edit.Key != "score_"+strings.ReplaceAll(commit, "-", "") ||
		edit.Text == "" || strings.TrimSpace(edit.Text) != edit.Text || utf8.RuneCountInString(edit.Text) > 120 ||
		strings.ContainsAny(edit.Text, "\x00\n\r") || !utf8.ValidString(edit.Text) || (edit.Episode == "" && edit.Scene != "") {
		return ErrInvalid
	}
	usageKey := "use_" + edit.Key
	for _, key := range []string{"globals", "usages"} {
		for _, v := range listOf(d[key]) {
			existing := str(objectOf(v)["key"])
			if existing == edit.Key || existing == usageKey {
				return ErrConflict
			}
		}
	}
	if edit.Episode != "" {
		ep := uniqueDramaObject(d["episodes"], edit.Episode)
		if ep == nil {
			return ErrInvalid
		}
		target := contentObject{"episode_key": edit.Episode}
		if edit.Scene != "" {
			if uniqueDramaObject(ep["scenes"], edit.Scene) == nil {
				return ErrInvalid
			}
			target["scene_key"] = edit.Scene
		}
		d["usages"] = append(listOf(d["usages"]), contentObject{"key": usageKey, "global_key": edit.Key, "target": target})
	}
	d["globals"] = append(listOf(d["globals"]), contentObject{"key": edit.Key, "name": edit.Text, "kind": "music", "file_ids": []any{}, "reference_file_ids": []any{}, "definition_refs": []any{}, "input_global_keys": []any{}, "states": []any{}, "versions": []any{}, "selected_versions": []any{}, "generation_record_file_ids": []any{}, "review": contentObject{"state": "unreviewed"}, "definition_review": contentObject{"state": "unreviewed"}})
	return nil
}
