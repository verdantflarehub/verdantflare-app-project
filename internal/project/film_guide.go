package project

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed film_guides.json
var filmSource []byte

//go:embed film_tools.json
var filmSchemas []byte

type filmMethod struct {
	ID             string         `json:"id,omitempty"`
	Title          string         `json:"title"`
	Source         string         `json:"source"`
	Text           string         `json:"text"`
	SHA            string         `json:"sha256"`
	Retrieval      *filmRetrieval `json:"retrieval,omitempty"`
	distinctSource bool           // Internal only. Another entry in this role has the same text.
}

// Internal index hints are never part of the selected method or its signed excerpt.
type filmRetrieval struct {
	Entry   string   `json:"entry"`
	Stage   *string  `json:"stage"`
	Aliases []string `json:"aliases"`
	Exclude []string `json:"exclude"`
}

type filmEntry struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

var filmIndex struct {
	MethodEntries map[string]string       `json:"method_entries"`
	Guidance      []filmGuidance          `json:"guidance"`
	Details       map[string]filmSections `json:"details"`
	Entries       map[string][]filmEntry  `json:"entries"`
	Handoffs      map[string]string       `json:"handoffs"`
	Version       string                  `json:"version"`
	Roles         map[string][]filmMethod `json:"roles"`
}

func init() {
	if json.Unmarshal(filmSource, &filmIndex) != nil || len(filmIndex.Version) != 40 {
		panic("invalid built-in film knowledge")
	}
	for _, g := range filmIndex.Guidance {
		if !g.valid() {
			panic("invalid film guidance")
		}
	}
	for role, rows := range filmIndex.Roles {
		first := make(map[string]string)
		for i, m := range rows {
			if prior := first[m.SHA]; prior == "" {
				first[m.SHA] = m.Source
			} else if prior != m.Source {
				rows[i].distinctSource = true
			}
			sum := sha256.Sum256([]byte(m.Text))
			if !strings.HasPrefix(m.Source, "skills/verdantflare-"+role+"/") || hex.EncodeToString(sum[:]) != m.SHA {
				panic("inconsistent film source")
			}
		}
	}
}

type filmQuery struct {
	productionFormat string // From the authorized revision only.
	Stage            string `json:"stage,omitempty"`
	Locked           string `json:"locked,omitempty"`
	Method           string `json:"method_id,omitempty"`
	Project          string `json:"project_id"`
	Revision         string `json:"revision"`
	Role             string `json:"role,omitempty"`
	Problem          string `json:"problem"`
}

func filmMAC(key string, p Principal, project, revision, role, hash string) string {
	mac := hmac.New(sha256.New, []byte(key))
	for _, s := range []string{"vf-guide/1", p.OrganizationID, p.SubjectID, project, revision, filmIndex.Version, role, hash} {
		mac.Write([]byte(s))
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// The original reference names the first occurrence of a text within
// its role. Keep it valid, and bind other occurrences to their own source.
func (m filmMethod) referenceBasis() string {
	if m.distinctSource {
		return "entry\n" + m.Source + "\n" + m.SHA
	}
	return m.SHA
}

func findMethod(role, problem string) (filmMethod, bool) {
	rows := filmIndex.Roles[role]
	query := []rune(strings.TrimSpace(problem))
	var best filmMethod
	top := 0
	if len(query) < 2 || len(query) > 240 {
		return best, false
	}
	for _, m := range rows {
		score := 0
		if strings.Contains(problem, m.Title) && m.Title != "岗位方法" {
			score += 100
		}
		seen := map[string]bool{}
		for j := 1; j < len(query); j++ {
			part := string(query[j-1 : j+1])
			if seen[part] {
				continue
			}
			seen[part] = true
			if strings.Contains(m.Title, part) {
				score += 4
			}
			if strings.Contains(m.Text, part) {
				score++
			}
		}
		if score > top {
			best = m
			top = score
		}
	}
	return best, top >= 2
}
func (s *Service) filmGuide(ctx context.Context, p Principal, q filmQuery, key string) (any, error) {
	if !ValidID(q.Project) || !ValidID(q.Revision) || !validText(q.Problem) || utf8.RuneCountInString(q.Problem) > 240 || utf8.RuneCountInString(strings.TrimSpace(q.Problem)) < 2 || utf8.RuneCountInString(q.Locked) > 240 || (q.Role != "" && len(filmIndex.Roles[q.Role]) == 0) {
		return nil, ErrInvalid
	}
	open, e := s.Open(ctx, p, q.Project, "")
	if e != nil {
		return nil, e
	}
	if q.Revision != open.HeadRevisionID {
		return nil, ErrConflict
	}
	if q.Stage == "plan" {
		if raw := open.Manifest.Extensions[productionFormatKey]; len(raw) > 0 {
			if err := json.Unmarshal(raw, &q.productionFormat); err != nil {
				return nil, ErrInvalid
			}
		}
	}
	return filmAnswer(p, q, key)
}

// The plan request is explicit. Use the project's production format so
// incidental words in a shot description cannot change its director.
func projectPlanDirector(q filmQuery) string {
	request := strings.ToLower(strings.Join(strings.Fields(q.Problem), ""))
	for _, director := range []struct{ title, id string }{
		{"舞蹈总导演", "director-dance"}, {"音乐mv导演", "director-mv"}, {"mv导演", "director-mv"},
		{"广告总导演", "director-commercial"}, {"解说与口播短视频总导演", "director-explainer"},
		{"短剧总导演", "director-drama"}, {"电影总导演", "director-film"},
	} {
		for _, prefix := range []string{"", "请", "委托", "指定", "由"} {
			if strings.HasPrefix(request, prefix+director.title) {
				return director.id
			}
		}
	}
	switch q.productionFormat {
	case "dance":
		return "director-dance"
	case "mv":
		return "director-mv"
	case "ad":
		return "director-commercial"
	case "talk":
		return "director-explainer"
	case "short_drama":
		return "director-drama"
	case "film", "short_film", "series":
		return "director-film"
	}
	return filmDirector(q.Problem)
}

func filmAnswer(p Principal, q filmQuery, key string) (any, error) {
	switch q.Stage {
	case "plan":
		if q.Role != "" || q.Method != "" {
			return nil, ErrInvalid
		}
		return map[string]any{"director": projectPlanDirector(q), "tasks": filmPlanFor(q), "version": filmIndex.Version}, nil
	case "", "story", "board", "frame", "shoot", "review", "consult":
	default:
		return nil, ErrInvalid
	}
	m, role, ok := filmLookup(q)
	if !ok {
		return map[string]any{"matched": false, "role": q.Role}, nil
	}
	hints := m.Retrieval
	m.Retrieval = nil
	out := map[string]any{"matched": true, "role": role, "method": m, "version": filmIndex.Version}
	// Numbered cards with multiple possible handoffs use the original
	// method link. An explicit frame review may apply a board decision
	// to a keyframe, preserving the existing frame-specific handoff.
	entryName := filmIndex.MethodEntries[m.ID]
	if role == "crew-storyboard" && q.Stage == "frame" {
		entryName = ""
	}
	if hints != nil {
		entryName = hints.Entry
	}
	if entryName != "" {
		source := "skills/verdantflare-" + role + "/references/" + entryName
		for _, entry := range filmIndex.Entries[role] {
			if entry.Source == source {
				out["entry"] = entry
				break
			}
		}
		if out["entry"] == nil {
			return map[string]any{"matched": false, "role": role}, nil
		}
		if hints != nil && hints.Stage == nil {
			out["dedicated"] = true
			return out, nil
		}
	}
	out["ref"] = filmMAC(key, p, q.Project, q.Revision, role, m.referenceBasis())
	if m.ID == "" {
		for _, g := range filmIndex.Guidance {
			if g.SHA == m.SHA && g.Source == m.Source && g.Title == m.Title && g.allows(role, q.Stage) {
				out["ref"] = g.reference(key, p, q.Project, q.Revision, role)
				break
			}
		}
	} else if detail := requestedDetail(q, m); detail != nil {
		out["detail"] = detail
	}
	if handoff := filmIndex.Handoffs[role]; handoff != "" {
		out["handoff"] = handoff
		if entryName != "" {
			return out, nil
		}
		for _, entry := range filmIndex.Entries[role] {
			if m.Source == entry.Source {
				out["entry"] = entry
				return out, nil
			}
		}
		// Some entrypoints have no shot handoff. Never borrow the next
		// file's instructions to fill a missing entry for a quoted passage.
		if m.ID == "" && m.Title == "岗位方法" && strings.HasSuffix(m.Source, ".entrypoint.md") {
			return out, nil
		}
		for _, entry := range filmIndex.Entries[role] {
			if role == "crew-storyboard" && (q.Stage == "frame") != strings.Contains(entry.Source, "keyframe") {
				continue
			}
			if _, ok := out["entry"]; !ok || strings.Contains(q.Problem, strings.Split(entry.Text, "，")[0]) {
				out["entry"] = entry
			}
		}
	}
	return out, nil
}

type filmDecision struct {
	Beat   string `json:"beat_id,omitempty"`
	Role   string `json:"role"`
	Ref    string `json:"ref"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}
type filmUsage struct {
	Method   string `json:"method_id,omitempty"`
	Beat     string `json:"beat_id,omitempty"`
	Role     string `json:"role"`
	Source   string `json:"source"`
	Title    string `json:"title"`
	Hash     string `json:"sha256"`
	Position string `json:"field"`
	Reason   string `json:"reason"`
}

func referencedMethod(key string, p Principal, r filmApply, d filmDecision) (filmMethod, bool) {
	for _, m := range filmIndex.Roles[d.Role] {
		if m.Retrieval != nil && m.Retrieval.Stage == nil {
			continue
		}
		if hmac.Equal([]byte(d.Ref), []byte(filmMAC(key, p, r.Project, r.Expected, d.Role, m.referenceBasis()))) {
			return m, true
		}
	}
	for _, g := range filmIndex.Guidance {
		if slices.Contains(g.Roles, d.Role) && hmac.Equal([]byte(d.Ref), []byte(g.reference(key, p, r.Project, r.Expected, d.Role))) {
			return g.filmMethod, true
		}
	}
	return filmMethod{}, false
}

// A reference audit can be delegated to Shot, but it cannot satisfy
// rehearsal's requirement for an executable action.
func shotExecution(id string) bool {
	switch id {
	case "crew.shot.first", "crew.shot.reach", "crew.shot.interval", "crew.shot.visible", "crew.shot.stop", "crew.shot.order", "crew.shot.priority":
		return true
	}
	return false
}

func usageFor(key string, p Principal, r filmApply) ([]filmUsage, error) {
	if n := len(r.Shot.Decisions); n < 1 || n > 10 {
		return nil, ErrInvalid
	}
	var out []filmUsage
	execution := false
	seen := map[[3]string]bool{}
	for _, d := range r.Shot.Decisions {
		if !validText(d.Reason) || utf8.RuneCountInString(d.Reason) < 3 {
			return nil, ErrInvalid
		}
		switch d.Field {
		case "composition", "movement", "intent":
			if d.Beat != "" {
				return nil, ErrInvalid
			}
		case "beats":
			if d.Beat != "" {
				found := false
				for _, b := range r.Shot.Beats {
					if d.Beat == b.ID {
						found = true
						break
					}
				}
				if !found {
					return nil, ErrInvalid
				}
			}
		default:
			return nil, ErrInvalid
		}
		m, ok := referencedMethod(key, p, r, d)
		if !ok {
			return nil, ErrForbidden
		}
		property := [3]string{d.Ref, d.Field, d.Beat}
		if seen[property] {
			return nil, ErrInvalid
		}
		seen[property] = true
		if d.Role == "crew-shot" && (d.Field == "beats" || d.Field == "movement") {
			if shotExecution(m.ID) || strings.HasSuffix(m.Source, "/scene-examples.md") && m.Title == "一个镜头只写当下能发生的变化" {
				execution = true
			}
		}
		out = append(out, filmUsage{Method: m.ID, Beat: d.Beat, Role: d.Role, Source: m.Source, Title: m.Title, Hash: m.SHA, Position: d.Field, Reason: d.Reason})
	}
	if !execution {
		return nil, ErrNotReady
	}
	return out, nil
}
