package project

import (
	"strings"
	"unicode/utf8"
)

func (e dramaTextEdit) lookEdit() bool {
	switch e.Kind {
	case "new_look", "state_name", "state_mark", "look_note":
		return true
	}
	return false
}
func (e dramaTextEdit) editLook(d contentObject, commit string) error {
	if !e.lookEdit() || !ValidID(commit) || e.Key == "" || e.Scene != "" || e.Episode != "" ||
		strings.TrimSpace(e.Text) == "" || len(e.Text) > 128<<10 || strings.ContainsRune(e.Text, 0) || !utf8.ValidString(e.Text) {
		return ErrInvalid
	}
	owner := uniqueDramaObject(d["globals"], e.Key)
	switch str(owner["kind"]) {
	case "character", "wardrobe", "location", "prop", "sound", "music":
	default:
		return ErrInvalid
	}
	states := listOf(owner["states"])
	if e.Kind == "new_look" || e.Kind == "state_name" {
		if e.Mark != "" || e.Text != strings.TrimSpace(e.Text) || strings.ContainsAny(e.Text, "\r\n") || utf8.RuneCountInString(e.Text) > 120 {
			return ErrInvalid
		}
		for _, raw := range states {
			if strings.EqualFold(strings.TrimSpace(str(objectOf(raw)["name"])), e.Text) {
				return ErrConflict
			}
		}
	}
	if e.Kind == "new_look" {
		if owner["kind"] != "character" || e.State != "" {
			return ErrInvalid
		}
		key := "look_" + strings.ReplaceAll(commit, "-", "")
		for _, raw := range states {
			if objectOf(raw)["key"] == key {
				return ErrConflict
			}
		}
		owner["states"] = append(states, contentObject{"key": key, "name": e.Text, "definition_refs": []any{}, "marks": []any{}})
		return nil
	}
	state := uniqueDramaObject(owner["states"], e.State)
	if state == nil || e.State == "" {
		return ErrInvalid
	}
	switch e.Kind {
	case "state_name":
		state["name"] = e.Text
	case "look_note":
		if owner["kind"] != "character" || e.Mark != "" {
			return ErrInvalid
		}
		marks := listOf(state["marks"])
		for _, raw := range marks {
			m := objectOf(raw)
			if m["key"] == "look_note" || m["kind"] == "造型设定" && m["part"] == "整体" && m["side"] == "不区分" {
				return ErrConflict
			}
		}
		state["marks"] = append(marks, contentObject{"key": "look_note", "kind": "造型设定", "part": "整体", "side": "不区分", "description": e.Text, "reference_refs": []any{}})
	case "state_mark":
		mark := uniqueDramaObject(state["marks"], e.Mark)
		if mark == nil || e.Mark == "" || mark["description"] == e.Text {
			return ErrInvalid
		}
		mark["description"] = e.Text
	}
	return nil
}
