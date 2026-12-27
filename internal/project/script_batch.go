package project

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var errDuplicateDraft = errors.New("DUPLICATE_SCRIPT_DRAFT")

// Match only the stable keys created by batchDrafts. Older drafts may still
// rely on main for their outline and characters.
func scriptBatch(key string) string {
	parts := strings.Split(key, "/")
	if len(parts) != 4 || parts[0] != "draft" || !ValidID(parts[1]) ||
		(parts[2] != "script" && parts[2] != "story") || len(parts[3]) != 2 ||
		parts[3] < "01" || parts[3] > "20" || parts[3][1] < '0' || parts[3][1] > '9' {
		return ""
	}
	return key[:len(key)-2]
}

var draftSpeaker = regexp.MustCompile(`^([\pL·]{1,16}):\s*\S`)
var draftTitle = regexp.MustCompile(`^(《[^》]+》|#{1,2}\s+.+|(片名|剧名|标题)\s*:.+)$`)

// Compare a copy, never edit the manuscript. Recognize title-only changes
// and consistent changes to speaker names, including mentions in action lines.
// Keep the actual dialogue, actions, punctuation and speaker order.
func draftBody(text string) string {
	lines := strings.Split(strings.TrimSpace(norm.NFKC.String(text)), "\n")
	if len(lines) > 1 && draftTitle.MatchString(strings.TrimSpace(lines[0])) {
		lines = lines[1:]
	}
	var names []string
	seen := map[string]bool{}
	for _, line := range lines {
		m := draftSpeaker.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || seen[m[1]] {
			continue
		}
		switch m[1] {
		case "地点", "时间", "场景", "人物", "动作", "旁白", "冲突", "转折", "结局", "开场", "大纲", "分场", "场次":
			continue
		}
		seen[m[1]] = true
		names = append(names, m[1], "\x00"+strconv.Itoa(len(names)/2)+"\x00")
		if len(seen) >= 64 {
			break
		}
	}
	body := strings.Join(lines, "\n")
	if len(names) > 0 {
		body = strings.NewReplacer(names...).Replace(body)
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, body)
}

func duplicateDraft(w workbench, key, field, text string) bool {
	if field != "prompt" && field != "scenes" {
		return false
	}
	prefix := scriptBatch(key)
	if prefix == "" || field == "scenes" && !strings.HasSuffix(prefix, "/story/") {
		return false
	}
	var body string
	for other, row := range w {
		if other == key || !strings.HasPrefix(other, prefix) || scriptBatch(other) != prefix || row[field].Value == "" {
			continue
		}
		if body == "" {
			body = draftBody(text)
		}
		if body != "" && body == draftBody(row[field].Value) {
			return true
		}
	}
	return false
}
