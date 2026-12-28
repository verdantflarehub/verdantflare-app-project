package project

import (
	"encoding/json"
	"testing"
)

func TestCrewAppearanceUsesScopedCurrentContent(t *testing.T) {
	var root contentObject
	if err := json.Unmarshal([]byte(`{"ai_short_drama":{"episodes":[{"key":"e","scenes":[{"key":"s","shots":[{"key":"a","overview":"rope"},{"key":"b"}]}]}],"globals":[{"key":"actor","kind":"character","states":[{"key":"coat","name":"blue"}]}],"usages":[{"key":"default","global_key":"actor","target":{"episode_key":"e","scene_key":"s"}},{"key":"here","global_key":"actor","target":{"episode_key":"e","scene_key":"s","shot_key":"a"},"state_key":"coat"},{"key":"elsewhere","global_key":"actor","target":{"episode_key":"other","scene_key":"s","shot_key":"a"}}]}}`), &root); err != nil {
		t.Fatal(err)
	}
	a := CrewAssignment{EpisodeKey: "e", SceneKey: "s", TargetKey: "a"}
	snapshot := func() string {
		v := crewDramaInputs(root, a)
		if v == nil {
			t.Fatal("missing shot")
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	before := snapshot()
	drama := objectOf(root["ai_short_drama"])
	uniqueDramaObject(drama["usages"], "elsewhere")["state_key"] = "unrelated"
	if before != snapshot() {
		t.Fatal("same shot key in another episode")
	}
	uniqueDramaObject(drama["usages"], "default")["state_key"] = "other"
	if before != snapshot() {
		t.Fatal("inherited look overrode shot choice")
	}
	g := uniqueDramaObject(drama["globals"], "actor")
	g["versions"] = []any{contentObject{"key": "candidate", "label": "not selected"}}
	if before != snapshot() {
		t.Fatal("unselected candidate invalidated a shot")
	}
	uniqueDramaObject(g["states"], "coat")["name"] = "dark blue"
	if before == snapshot() {
		t.Fatal("missed change to the current look")
	}
	before = snapshot()
	uniqueDramaObject(drama["usages"], "here")["state_key"] = "jacket"
	if before == snapshot() {
		t.Fatal("ignored a new costume")
	}
	before = snapshot()
	uniqueDramaObject(drama["globals"], "actor")["description"] = "new identity"
	if before == snapshot() {
		t.Fatal("ignored a change to an associated role")
	}
}
