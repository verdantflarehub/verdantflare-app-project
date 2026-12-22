package project

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// These are explicitly requested readings. They never participate in plan,
// method ID ranking, or the execution check for a single shot.
type filmGuidance struct {
	filmMethod
	Roles []string `json:"roles"`
	Stage string   `json:"stage"`
	Cues  []string `json:"cues"`
}

type filmSections struct {
	Workflow string `json:"workflow"`
	Rule     string `json:"rule"`
}

func (g filmGuidance) valid() bool {
	sum := sha256.Sum256([]byte(g.Text))
	if g.ID != "" || g.Title == "" || g.Text == "" || g.SHA != hex.EncodeToString(sum[:]) || utf8.RuneCountInString(g.Text) > 640 ||
		len(g.Roles) == 0 || len(g.Cues) == 0 || strings.Contains(g.Source, "..") {
		return false
	}
	for _, role := range g.Roles {
		if len(filmIndex.Roles[role]) == 0 {
			return false
		}
		switch g.Source {
		case "skills/verdantflare-" + role + "/SKILL.md":
			if (role != "director-film" && role != "crew-shot") || g.Stage != "shoot" {
				return false
			}
		case "skills/_shared/crew-task.md":
			if !strings.HasPrefix(role, "director-") && !(strings.HasPrefix(role, "crew-") && g.Stage == "handoff") {
				return false
			}
		case "skills/_shared/director-project-workflow.md":
			if !strings.HasPrefix(role, "director-") {
				return false
			}
		default:
			if !strings.HasPrefix(g.Source, "skills/verdantflare-"+role+"/references/") {
				return false
			}
		}
	}
	return true
}

// The same paragraph may already appear in a legacy example. Bind the
// selected source and title as well as its text so adoption is unambiguous.
func (g filmGuidance) reference(key string, p Principal, project, revision, role string) string {
	return filmMAC(key, p, project, revision, role, "guide\n"+g.Source+"\n"+g.Title+"\n"+g.SHA)
}

func (g filmGuidance) allows(role, stage string) bool {
	if !slices.Contains(g.Roles, role) {
		return false
	}
	if stage == "" && !strings.HasSuffix(g.Source, "/SKILL.md") {
		return true
	}
	switch g.Stage {
	case "check":
		switch {
		case strings.HasPrefix(role, "craft-"):
			return stage == "consult"
		case strings.HasPrefix(role, "director-"):
			return stage == "review"
		case strings.HasPrefix(g.Source, "skills/verdantflare-crew-storyboard/references/02."):
			return stage == "frame"
		default:
			return stage == stageForCrew(role)
		}
	case "handoff":
		return stage == stageForCrew(role)
	case "direction":
		return stage == "story" || stage == "board"
	default:
		return stage == g.Stage
	}
}

var (
	guideRefusal     = regexp.MustCompile(`^(请|这次|本轮)?(不是要|不是让|不要|不用|不必|无需|拒用|排除|禁止|取消|不再|别再)`)
	guideAskExpert   = regexp.MustCompile(`取舍|诊断|改选|备选|比较方案|方案.{0,8}代价|如何区分|怎么区分|怎样区分|争议|两种.{0,8}(方案|做法|拍法)|该选|还是.{1,18}[?？]`)
	guideNotRequest  = regexp.MustCompile(`只抄|仅抄|照搬原话|复制原话|只把.{0,48}抄|只想.{0,18}(进度|播放链接)|原样沿用|不再处理`)
	guideAskWorkflow = regexp.MustCompile(`工作流|操作步骤|执行步骤|分步做法|怎么实施`)
	guideAskRule     = regexp.MustCompile(`规则|禁忌|限制条件|改选条件|适用边界`)
	guideAskVerify   = regexp.MustCompile(`复核|复查|验收|如何验证|怎么验证|如何检查|怎么检查`)
	guideAskTests    = regexp.MustCompile(`测试答案|答案库|测试题|原题|换题|第[四4]节|测试用例`)
)

func expertQuestion(s string) bool {
	return matchesChange(consultCue, s) || matchesChange(guideAskExpert, s)
}

func blockedReading(q filmQuery) bool {
	s := q.Problem
	return reuseCue.MatchString(s) || guideNotRequest.MatchString(s) || guideReadOnly(s) || positiveReading(s) == "" ||
		q.Locked != "" && (s == q.Locked || q.Role != "" && strings.Contains(q.Locked, q.Role) || q.Method != "" && strings.Contains(q.Locked, q.Method))
}

// Never fall through from an explicitly named specialist delivery to an
// unrelated everyday Set card, even if the quoted example has scene terms.
func dedicatedSetReading(q filmQuery) bool {
	if q.Role != "crew-set" {
		return false
	}
	if hasAny(q.Problem, "三维重建", "三维场景", "世界重建", "专用交付", "专项交付", "AAA", "holdout", "03.", "04.") {
		return true
	}
	for _, m := range filmIndex.Roles[q.Role] {
		if m.Retrieval != nil && m.Retrieval.Stage == nil && hasAny(q.Problem, filmLabels(m)...) {
			return true
		}
	}
	return false
}

// A negative mention, a lock or an exclusion must not turn into an
// alternative unsigned method through the reading branch.
func blockedPilotReading(q filmQuery) bool {
	if !filmPilot(q.Role) {
		return false
	}
	for _, m := range filmIndex.Roles[q.Role] {
		if m.Retrieval == nil {
			continue
		}
		labels := filmLabels(m)
		if hasAny(q.Problem, labels...) && !filmPermitted(q, m) {
			return true
		}
	}
	return false
}

// A drill can carry the exact name of a numbered card. Enforce that
// card's restrictions even if the query only asks for its example. An
// exclusion on another card (e.g. haze vs flare) does not veto this one.
func permittedExample(q filmQuery, title string) bool {
	_, name, drill := strings.Cut(title, "｜")
	if !drill {
		return true
	}
	for _, card := range filmIndex.Roles[q.Role] {
		if card.Retrieval != nil && strings.HasPrefix(card.Title, name+"｜") {
			return card.Retrieval.Stage != nil && filmPermitted(q, card)
		}
	}
	return true
}

// An explicit citation should survive the addition of new stage rules. Only
// look for exact example titles or a substantial verbatim passage. A pilot
// can cite a named example, never a generic entry or a specialist delivery.
func citedPassage(q filmQuery) (filmMethod, bool) {
	pilot := filmPilot(q.Role)
	if pilot && q.Stage != "" && q.Stage != stageForCrew(q.Role) {
		return filmMethod{}, false
	}
	var match filmMethod
	best := 0
	for _, m := range filmIndex.Roles[q.Role] {
		if m.ID != "" || q.Locked != "" && strings.Contains(q.Locked, m.Title) {
			continue
		}
		example := strings.HasSuffix(m.Source, "/scene-examples.md")
		if pilot && !example {
			continue
		}
		// Prefer the longest common opening, since multiple workflows may
		// begin with the very same sentence. A consultation may start with
		// the user's conflict, followed by the citation.
		prefix := []rune(m.Text)
		if len(prefix) >= 16 {
			if pos := strings.Index(q.Problem, string(prefix[:16])); pos >= 0 {
				length := 0
				for _, r := range q.Problem[pos:] {
					if length == len(prefix) || prefix[length] != r {
						break
					}
					length++
				}
				if length > best {
					best, match = length, m
				}
			}
		}
		if example && utf8.RuneCountInString(m.Title) >= 4 {
			if yes, no := explicitSignal(q.Problem, m.Title); yes && !no && utf8.RuneCountInString(m.Title) > best {
				best, match = utf8.RuneCountInString(m.Title), m
			}
		}
	}
	return match, best > 0 && (!pilot || permittedExample(q, match.Title))
}

func positiveReading(problem string) string {
	var keep []string
	for _, part := range guideClause.Split(filmPositive(problem), -1) {
		part = strings.TrimSpace(part)
		if part != "" && !guideRefusal.MatchString(part) && !guideDone.MatchString(part) {
			keep = append(keep, part)
		}
	}
	return strings.Join(keep, "，")
}

// An explicit procedure title can contain a shorter example title. Resolve
// that ambiguity in favour of the complete title, then try the original text.
func filmReading(q filmQuery) (filmMethod, bool) {
	if blockedReading(q) || blockedPilotReading(q) {
		return filmMethod{}, false
	}
	g, found := requestedGuidance(q)
	if found && strings.Contains(q.Problem, g.Title) {
		return g.filmMethod, true
	}
	if m, ok := citedPassage(q); ok {
		return m, true
	}
	return g.filmMethod, found
}

func requestedGuidance(q filmQuery) (filmGuidance, bool) {
	if q.Role == "" || q.Method != "" || guideAskTests.MatchString(q.Problem) {
		return filmGuidance{}, false
	}
	s := positiveReading(guideQuote.ReplaceAllString(q.Problem, " "))
	if s == "" {
		return filmGuidance{}, false
	}

	craft := strings.HasPrefix(q.Role, "craft-")
	if craft && (q.Stage != "consult" || !expertQuestion(q.Problem)) {
		return filmGuidance{}, false
	}
	var selected filmGuidance
	best := 0
	tied := false
	for _, g := range filmIndex.Guidance {
		if !g.allows(q.Role, q.Stage) || strings.Contains(q.Locked, g.Title) {
			continue
		}
		// An exact passage title or a positive stage cue outranks a general example.
		score := 0
		if yes, no := explicitSignal(q.Problem, g.Title); yes && !no && !guideRefusal.MatchString(q.Problem) {
			score = 100
		}
		for _, term := range g.Cues {
			if yes, no := explicitSignal(s, term); yes && !no && !strings.Contains(q.Locked, term) {
				score = max(score, 10+utf8.RuneCountInString(term))
			}
		}
		// Specific instructions outrank the primary entry's generic acceptance cue.
		if score > 0 && g.Stage == "check" && g.Title == "交接复核与验收" && score < 100 {
			score = 1
		}
		if score > best {
			selected, best, tied = g, score, false
		} else if score == best && score > 0 {
			tied = true
		}
	}
	// A single short topic word is weak evidence. Keep a more specific
	// example if the question also identifies its subject.
	if best == 12 && !strings.HasPrefix(q.Role, "crew-") {
		if m, ok := findMethod(q.Role, s); ok && strings.HasSuffix(m.Source, "/scene-examples.md") {
			hits := 0
			for term := range filmPairs(m.Title) {
				if strings.Contains(s, term) {
					hits++
				}
			}
			if hits >= 2 {
				return filmGuidance{}, false
			}
		}
	}
	return selected, best > 0 && !tied
}

// Only enrich a deliberate follow-up on the selected number. Do not replace
// the signed method or attach the answer key to a production response.
func requestedDetail(q filmQuery, m filmMethod) map[string]string {
	role := roleOf(m.ID)
	if q.Method == "" || q.Method != m.ID || blockedReading(q) || guideAskTests.MatchString(q.Problem) {
		return nil
	}
	if q.Stage != "" && q.Stage != stageForCrew(role) && !(q.Stage == "frame" && role == "crew-storyboard") {
		return nil
	}
	sections, ok := filmIndex.Details[m.ID]
	if !ok {
		return nil
	}
	problem := positiveReading(guideQuote.ReplaceAllString(q.Problem, " "))
	var name, text string
	switch {
	case matchesChange(guideAskWorkflow, problem):
		name, text = "2. 工作流", sections.Workflow
	case matchesChange(guideAskRule, problem), matchesChange(guideAskVerify, problem):
		name, text = "3. 规则", sections.Rule
	default:
		return nil
	}
	if text == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(text))
	return map[string]string{"section": name, "source": m.Source, "text": text, "sha256": hex.EncodeToString(sum[:])}
}
