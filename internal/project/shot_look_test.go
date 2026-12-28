package project

import (
	"context"
	"errors"
	"testing"
)

func lookFixture(t *testing.T) publicationFixture {
	f := newPublicationFixture(t)
	d := objectOf(f.root["ai_short_drama"])
	g := contentObject{"key": "hero", "name": "船工", "kind": "character", "states": []any{
		contentObject{"key": "child", "name": "童年", "marks": []any{}, "definition_refs": []any{}},
		contentObject{"key": "day", "name": "常服", "marks": []any{}, "definition_refs": []any{}},
		contentObject{"key": "dark", "name": "夜行装", "marks": []any{}, "definition_refs": []any{}},
	}}
	d["globals"] = append(listOf(d["globals"]), g)
	for _, ep := range []string{"E1", "E2"} {
		d["episodes"] = append(listOf(d["episodes"]), contentObject{"key": ep, "title": ep, "scenes": []any{
			contentObject{"key": "S1", "title": "船舷", "shots": []any{contentObject{"key": "SH003", "title": "接绳"}, contentObject{"key": "SH004", "title": "灯灭"}}},
		}})
	}
	d["usages"] = []any{
		contentObject{"key": "old", "global_key": "hero", "state_key": "child", "target": contentObject{"episode_key": "E1"}},
		contentObject{"key": "shared", "global_key": "hero", "state_key": "day", "target": contentObject{"episode_key": "E2", "scene_key": "S1"}},
	}
	if err := ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
		t.Fatal(err)
	}
	return f
}
func TestShotLookBoundaries(t *testing.T) {
	f := lookFixture(t)
	d := objectOf(f.root["ai_short_drama"])
	before := publicationJSON(t, d)
	here := lookShot{"E2", "S1", "SH003"}
	next := lookShot{"E2", "S1", "SH004"}
	op := shotLook{Material: "hero", State: "dark", Shots: []lookShot{here}}
	for _, bad := range []shotLook{
		{Material: "hall", State: "night", Shots: op.Shots},
		{Material: "hero", State: "missing", Shots: op.Shots},
		{Material: "hero", State: "day", Version: "v1", Shots: op.Shots},
		{Material: "hero", State: "day", Shots: []lookShot{here, here}},
		{Material: "hero", State: "day", Shots: []lookShot{here, {"E2", "S2", "SH003"}}},
		{Material: "hero", State: "day", Shots: []lookShot{here, {"E1", "S1", "SH003"}}},
	} {
		if bad.apply(d, id(100)) == nil || string(before) != string(publicationJSON(t, d)) {
			t.Fatal("invalid or mixed scope edited original", bad)
		}
	}
	if err := op.apply(d, id(100)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
		t.Fatal(err)
	}
	row := objectOf(listOf(d["usages"])[2])
	if row["human"] != true || row["state_key"] != "dark" || lookLocation(row) != (lookScope{"hero", "E2", "S1", "SH003"}) {
		t.Fatal(row)
	}
	if err := protectShotLooks(nil, d); !errors.Is(err, ErrForbidden) {
		t.Fatal("agent created a human entry")
	}
	if err := protectShotLooks(d, nil); !errors.Is(err, ErrForbidden) {
		t.Fatal("agent dropped a human entry")
	}
	if err := protectShotLooks(d, d); err != nil {
		t.Fatal(err)
	}
	copy := lookFixture(t)
	after := objectOf(copy.root["ai_short_drama"])
	if err := op.apply(after, id(100)); err != nil {
		t.Fatal(err)
	}
	uniqueDramaObject(uniqueDramaObject(after["globals"], "hero")["states"], "dark")["name"] = "改名"
	if err := protectShotLooks(d, after); !errors.Is(err, ErrForbidden) {
		t.Fatal("pinned state replaced")
	}
	op.Shots = []lookShot{next, here}
	if !errors.Is(op.apply(d, id(101)), ErrConflict) || len(listOf(d["usages"])) != 3 {
		t.Fatal("lost exception")
	}
	op.Shots = []lookShot{here}
	op.State = "day"
	if err := op.apply(d, id(102)); err != nil {
		t.Fatal(err)
	}
	if listOf(d["usages"])[2].(contentObject)["key"] != row["key"] {
		t.Fatal("identity changed")
	}
	d["usages"] = append(listOf(d["usages"]), contentObject{"key": "other", "global_key": "hero", "target": row["target"]})
	if ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest) == nil {
		t.Fatal("duplicate pin")
	}
	if _, err := (&Service{}).dashboardShotLook(context.Background(), f.principal, shotLookRequest{}); !errors.Is(err, ErrForbidden) {
		t.Fatal("trusted agent")
	}
}
func TestShotLookMultipleAndSegments(t *testing.T) {
	d := objectOf(lookFixture(t).root["ai_short_drama"])
	op := shotLook{Material: "hero", State: "dark", Shots: []lookShot{{"E2", "S1", "SH003"}, {"E2", "S1", "SH004"}}}
	if err := op.apply(d, id(101)); err != nil {
		t.Fatal(err)
	}
	rows := listOf(d["usages"])
	if len(rows) != 4 || objectOf(rows[0])["state_key"] != "child" || objectOf(rows[1])["state_key"] != "day" {
		t.Fatal("changed inherited state")
	}
	objectOf(rows[3])["segment"] = contentObject{"key": "S"}
	op.Shots = op.Shots[1:]
	if !errors.Is(op.apply(d, id(102)), ErrConflict) {
		t.Fatal("segment overwritten")
	}
}

func TestShotLookKeepsCharacterAppearanceCover(t *testing.T) {
	original, local := id(11), id(12)
	files := map[string]File{original: {Path: "portrait.jpg"}, local: {Path: "costume.png"}}
	version := "look_01900000000070008000000000000001"
	g := contentObject{"kind": "character", "file_ids": []any{original}, "versions": []any{contentObject{
		"key": version, "state_key": "day", "file_refs": []any{contentObject{"file_id": local, "purpose": "image"}},
	}}}
	if got := dramaCharacterCoverFileID(g, files); got != original {
		t.Fatal("shot costume replaced shared portrait")
	}
	delete(g, "file_ids")
	if got := dramaCharacterCoverFileID(g, files); got != "" {
		t.Fatal("used a shot-only version for a missing cover")
	}
	g["selected_versions"] = []any{contentObject{"version_key": version, "state_key": "day", "purpose": "image"}}
	if got := dramaCharacterCoverFileID(g, files); got != local {
		t.Fatal("ignored explicit global selection")
	}
}
