package project

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

//go:embed film_guides.json
var filmSource []byte

//go:embed film_tools.json
var filmSchemas []byte

type filmMethod struct {
	Title  string `json:"title"`
	Source string `json:"source"`
	Text   string `json:"text"`
	SHA    string `json:"sha256"`
}

var filmIndex struct {
	Version string                  `json:"version"`
	Roles   map[string][]filmMethod `json:"roles"`
}

func init() {
	if json.Unmarshal(filmSource, &filmIndex) != nil || len(filmIndex.Version) != 40 {
		panic("invalid built-in film knowledge")
	}
	for role, rows := range filmIndex.Roles {
		for _, m := range rows {
			sum := sha256.Sum256([]byte(m.Text))
			if !strings.HasPrefix(m.Source, "skills/verdantflare-"+role+"/") || hex.EncodeToString(sum[:]) != m.SHA {
				panic("inconsistent film source")
			}
		}
	}
}

type filmQuery struct {
	Project  string `json:"project_id"`
	Revision string `json:"revision"`
	Role     string `json:"role"`
	Problem  string `json:"problem"`
}

func filmMAC(key string, p Principal, project, revision, role, hash string) string {
	mac := hmac.New(sha256.New, []byte(key))
	for _, s := range []string{"vf-guide/1", p.OrganizationID, p.SubjectID, project, revision, filmIndex.Version, role, hash} {
		mac.Write([]byte(s))
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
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
	if !ValidID(q.Project) || !ValidID(q.Revision) || !validText(q.Problem) || len(filmIndex.Roles[q.Role]) == 0 {
		return nil, ErrInvalid
	}
	open, e := s.Open(ctx, p, q.Project, "")
	if e != nil {
		return nil, e
	}
	if q.Revision != open.HeadRevisionID {
		return nil, ErrConflict
	}
	m, ok := findMethod(q.Role, q.Problem)
	if !ok {
		return map[string]any{"matched": false, "role": q.Role}, nil
	}
	return map[string]any{"matched": true, "role": q.Role, "method": m, "version": filmIndex.Version, "ref": filmMAC(key, p, q.Project, q.Revision, q.Role, m.SHA)}, nil
}

type filmDecision struct {
	Role   string `json:"role"`
	Ref    string `json:"ref"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}
type filmUsage struct {
	Role     string `json:"role"`
	Source   string `json:"source"`
	Title    string `json:"title"`
	Hash     string `json:"sha256"`
	Position string `json:"field"`
	Reason   string `json:"reason"`
}

func usageFor(key string, p Principal, r filmApply) ([]filmUsage, error) {
	needs := map[string]bool{"director-film": true, "crew-camera": true, "crew-shot": true}
	if n := len(r.Shot.Decisions); n < 3 || n > 10 {
		return nil, ErrInvalid
	}
	var out []filmUsage
	seen := map[string]bool{}
	for _, d := range r.Shot.Decisions {
		if seen[d.Role] || !validText(d.Reason) || utf8.RuneCountInString(d.Reason) < 3 {
			return nil, ErrInvalid
		}
		switch d.Field {
		case "composition", "movement", "beats", "intent":
		default:
			return nil, ErrInvalid
		}
		for _, m := range filmIndex.Roles[d.Role] {
			if hmac.Equal([]byte(d.Ref), []byte(filmMAC(key, p, r.Project, r.Expected, d.Role, m.SHA))) {
				out = append(out, filmUsage{d.Role, m.Source, m.Title, m.SHA, d.Field, d.Reason})
				delete(needs, d.Role)
				seen[d.Role] = true
				break
			}
		}
		if !seen[d.Role] {
			return nil, ErrForbidden
		}
	}
	if len(needs) > 0 {
		return nil, ErrNotReady
	}
	return out, nil
}
