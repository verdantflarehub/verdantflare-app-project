package project

import (
	"encoding/json"
	"regexp"
)

var bindingKey = regexp.MustCompile(`^(material/[A-Za-z0-9_-]{1,256}(/[A-Za-z0-9_-]{1,256})?|(file|cast|board|shot|song|mv)/[A-Za-z0-9_-]{1,256})$`)

// An explicit attachment must resolve to one object in this revision, never a
// similarly named object in another work. Unscoped legacy references remain valid.
func checkAssetTargets(m Manifest, data []byte) error {
	wanted := map[string]int{}
	for _, ref := range m.AssetRefs {
		if ref.Target != "" {
			wanted[ref.Target] = 0
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	add := func(key string) {
		if _, ok := wanted[key]; ok {
			wanted[key]++
		}
	}
	for _, file := range m.Files {
		add("file/" + file.ID)
	}
	type item struct {
		Key    string `json:"key"`
		States []struct {
			Key string `json:"key"`
		} `json:"states"`
	}
	type body struct {
		Globals []item `json:"globals"`
		Cast    []item `json:"cast"`
		Boards  []item `json:"storyboards"`
		Shots   []item `json:"shots"`
		Songs   []item `json:"songs"`
		MVs     []item `json:"mvs"`
	}
	if len(data) > 0 {
		var root map[string]json.RawMessage
		if json.Unmarshal(data, &root) != nil {
			return ErrInvalid
		}
		var work body
		if raw, ok := root[m.Category]; ok && json.Unmarshal(raw, &work) != nil {
			return ErrInvalid
		}
		switch m.Category {
		case "ai_short_drama":
			for _, g := range work.Globals {
				add("material/" + g.Key)
				for _, st := range g.States {
					add("material/" + g.Key + "/" + st.Key)
				}
			}
		case "video":
			for _, v := range work.Cast {
				add("cast/" + v.Key)
			}
			for _, v := range work.Boards {
				add("board/" + v.Key)
			}
		case "creative_video":
			for _, v := range work.Shots {
				add("shot/" + v.Key)
			}
		case "music":
			for _, v := range work.Songs {
				add("song/" + v.Key)
			}
			for _, v := range work.MVs {
				add("mv/" + v.Key)
			}
		}
	}
	for _, n := range wanted {
		if n != 1 {
			return ErrInvalid
		}
	}
	return nil
}
