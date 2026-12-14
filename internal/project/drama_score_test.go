package project

import (
	"errors"
	"strings"
	"testing"
)

func TestScoreCreatesOnlyScopedRequirements(t *testing.T) {
	commit := id(42)
	for _, scope := range []struct {
		ep, scene string
		valid     bool
	}{
		{"", "", true}, {"one", "", true}, {"one", "door", true}, {"", "door", false}, {"two", "door", false}, {"other", "", false},
	} {
		f := newPublicationFixture(t)
		d := objectOf(f.root["ai_short_drama"])
		d["episodes"] = []any{contentObject{"key": "one", "title": "首集", "scenes": []any{contentObject{"key": "door", "title": "门口", "shots": []any{}}}}, contentObject{"key": "two", "title": "次集", "scenes": []any{}}}
		edit := dramaTextEdit{Kind: "score", Key: "score_" + strings.ReplaceAll(commit, "-", ""), Episode: scope.ep, Scene: scope.scene, Text: "归来"}
		before := len(listOf(d["globals"]))
		if edit.addScore(d, id(41)) == nil {
			t.Fatal("forged score key")
		}
		err := edit.addScore(d, commit)
		if !scope.valid {
			if err == nil || len(listOf(d["globals"])) != before {
				t.Fatal("invalid target changed content")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = ValidateDramaContent(publicationJSON(t, f.root), f.source.Manifest); err != nil {
			t.Fatalf("scope %v: %v", scope, err)
		}
		if !errors.Is(edit.addScore(d, commit), ErrConflict) {
			t.Fatal("duplicate cue")
		}
		if len(listOf(d["globals"])) != before+1 || (len(listOf(d["usages"])) == 1) != (scope.ep != "") {
			t.Fatal("incorrect targets")
		}
	}
}
