package project

import (
	"strings"
	"testing"
)

func TestDramaTextEditScope(t *testing.T) {
	first := contentObject{"key": "one", "overview": "原文"}
	second := contentObject{"key": "one", "overview": "另一集"}
	episode := func(id string, shot contentObject) contentObject {
		return contentObject{"key": id, "scenes": []any{contentObject{"key": "dock", "shots": []any{shot}}}}
	}
	drama := contentObject{"episodes": []any{episode("a", first), episode("b", second)}, "other": strings.Repeat("x", 2<<20)}
	edit := dramaTextEdit{Kind: "shot", Episode: "b", Scene: "dock", Key: "one", Text: "已修改"}
	if err := edit.apply(drama); err != nil || first["overview"] != "原文" || second["overview"] != "已修改" || len(str(drama["other"])) != 2<<20 {
		t.Fatal("wrong shot or dropped content", err)
	}
	for _, invalid := range []dramaTextEdit{edit, {Kind: "shot", Episode: "a", Scene: "missing", Key: "one", Text: "误改"}, {Kind: "material", Episode: "a", Key: "one", Text: "误改"}, {Kind: "review", Key: "one", Text: "误改"}} {
		if invalid.apply(drama) == nil {
			t.Fatalf("accepted invalid change %q", invalid.Kind)
		}
	}
	drama["globals"] = []any{contentObject{"key": "actor"}, contentObject{"key": "actor"}}
	if (dramaTextEdit{Kind: "material", Key: "actor", Text: "形象"}).apply(drama) == nil {
		t.Fatal("ambiguous name")
	}
}
