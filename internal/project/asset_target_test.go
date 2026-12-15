package project

import (
	"encoding/json"
	"testing"
)

func TestScopedAssetReplacementAndValidation(t *testing.T) {
	a := AssetRef{AssetID: newID(), VersionID: newID(), Purpose: "造型", Target: "material/lead/night"}
	b := a
	b.Target = "material/lead/day"
	c := a
	c.Target = ""
	m := Manifest{Category: "ai_short_drama", AssetRefs: []AssetRef{a, b, c}}
	request := UseAssetRequest{AssetID: a.AssetID, VersionID: newID(), Purpose: a.Purpose, Target: a.Target}
	refs := *useAssetCommit(m, request).Changes.AssetRefs
	if len(refs) != 3 || refs[0] != b || refs[1] != c || refs[2].VersionID != request.VersionID || refs[2].Target != a.Target {
		t.Fatal("replacement crossed scope")
	}
	request.Target = ""
	refs = *useAssetCommit(m, request).Changes.AssetRefs
	if len(refs) != 3 || refs[0] != a || refs[1] != b {
		t.Fatal("legacy call erased bound asset")
	}
	data := []byte(`{"ai_short_drama":{"globals":[{"key":"lead","states":[{"key":"night"},{"key":"day"}]}]}}`)
	if checkAssetTargets(m, data) != nil {
		t.Fatal("valid state rejected")
	}
	m.AssetRefs[0].Target = "material/other/night"
	if checkAssetTargets(m, data) == nil {
		t.Fatal("invalid target accepted")
	}
}
func TestProjectProductionFormats(t *testing.T) {
	for _, f := range []string{"film", "short_drama", "series", "short_film", ""} {
		req := CreateRequest{CommitID: newID(), Name: "示例", Category: "ai_short_drama", ProductionFormat: f, EntryPath: "review.md", EntryText: "说明"}
		plan, err := initial(req, newID())
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if f != "" && (json.Unmarshal(plan.Manifest.Extensions[productionFormatKey], &got) != nil || got != f) {
			t.Fatal("format lost")
		}
		req.Category = "video"
		if _, err = initial(req, newID()); f != "" && err == nil {
			t.Fatal("unexpected format for creative video")
		}
	}
}
