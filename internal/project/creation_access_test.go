package project

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPersonalCreationHintRequiresVerifiedAuthority(t *testing.T) {
	for _, tc := range []struct {
		primary bool
		values  []string
		want    bool
	}{
		{true, []string{"1"}, true}, {false, []string{"1"}, false}, {true, nil, false},
		{true, []string{"true"}, false}, {true, []string{"1", "1"}, false},
	} {
		h := http.Header{}
		for _, v := range tc.values {
			h.Add("X-VF-Group-Admin", v)
		}
		if allowPersonalCreation(tc.primary, h) != tc.want {
			t.Fatal("wrong personal project creation authority")
		}
	}
	data, err := json.Marshal(ListResult{Items: []ListItem{}})
	if err != nil || strings.Contains(string(data), "can_create_personal") {
		t.Fatal("unexpected permission in ordinary list")
	}
}
