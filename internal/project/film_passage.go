package project

import (
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The optional two-digit selector names an entry in this role's pinned
// index. No filesystem paths or extra tool parameters are accepted.
var (
	filmReadPrefix    = regexp.MustCompile(`^请?(查阅|查看|查|回读|读|核对|找|取)?(入口\s*([0-9]{2})?\s*(原文)?|原文)([：:]|\s+)\s*`)
	filmListPrefix    = regexp.MustCompile(`^([-*]|[0-9]+\.)\s+`)
	filmLightQuestion = regexp.MustCompile(`(如何|怎样|怎么|该用|建议|方案|做法).{0,8}(布光|用光|打光|灯光|光位|照明)|(布光|用光|打光|灯光|光位|照明).{0,6}(如何|怎样|怎么|方案|做法|建议)`)
)

func passageWords(s string) string {
	s = filmListPrefix.ReplaceAllString(strings.TrimSpace(s), "")
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "**", "")), "")
}

// For pilots the retrieval table determines which entries are for ordinary
// shots. In particular, scene 03/04 require dedicated delivery.
func ordinaryEntry(role, source string) bool {
	if !filmPilot(role) {
		return true
	}
	file := path.Base(source)
	for _, card := range filmIndex.Roles[role] {
		if h := card.Retrieval; h != nil && h.Stage != nil && h.Entry == file {
			return true
		}
	}
	return false
}

// Short citations require an explicit request and a unique hit. Only a
// complete topic name may be shorter than four characters.
func passageMatch(text, words string, explicit bool) bool {
	if utf8.RuneCountInString(words) >= 16 && strings.HasPrefix(text, words) {
		return true
	}
	if !explicit {
		return false
	}
	topic, _, ok := strings.Cut(text, "。")
	return ok && topic == words || utf8.RuneCountInString(words) >= 4 && strings.Contains(text, words)
}

// Only a named scene and a positive lighting question may select a setup
// without a literal citation. Delivery checklists use a colon after the label.
func lightingSetup(s, line string) bool {
	title, rest, ok := strings.Cut(strings.TrimPrefix(line, "- **"), "** ")
	if !ok || rest == "" || !strings.HasPrefix(line, "- **") {
		return false
	}
	title, _, _ = strings.Cut(title, "（")
	for _, name := range strings.Split(title, "与") {
		if utf8.RuneCountInString(name) >= 4 {
			if yes, no := explicitSignal(s, name); yes && !no {
				return true
			}
		}
	}
	return false
}

func passageAllowed(q filmQuery, m filmMethod) bool {
	if blockedReading(q) || blockedPilotReading(q) || strings.Contains(q.Locked, m.Title) || guideAskTests.MatchString(m.Text) {
		return false
	}
	if strings.HasPrefix(q.Role, "crew-") && q.Stage != "" {
		stage := stageForCrew(q.Role)
		if q.Role == "crew-storyboard" && strings.HasPrefix(path.Base(m.Source), "02.") {
			stage = "frame"
		}
		if q.Stage != stage {
			return false
		}
	}
	if q.Role == "crew-movement" && blocksMotion(q) {
		// The cited rule itself may discuss keeping the camera fixed.
		// A separate lock never authorizes a different moving example.
		if !noMove.MatchString(m.Text) || hasAny(q.Problem+" "+q.Locked, "禁止运镜", "不要运镜", "不要移动镜头", "禁止移动镜头", "crew.movement.locked") {
			return false
		}
		if q.Locked != "" && !strings.HasSuffix(m.Title, "｜固定机位") {
			return false
		}
	}
	// An excerpt from the middle of a topic may omit the topic name. A
	// card locked by number is still locked when the caller quotes its text.
	if filmPilot(q.Role) {
		topic, _, _ := strings.Cut(passageWords(m.Text), "。")
		for _, card := range filmIndex.Roles[q.Role] {
			if card.Retrieval != nil && strings.HasPrefix(card.Title, topic+"｜") {
				return filmPermitted(q, card)
			}
		}
	}
	return true
}

// The second result distinguishes an unresolved citation from an ordinary
// request. A failed citation must never silently select an execution card.
func entryReading(q filmQuery) (filmMethod, bool) {
	s := strings.TrimSpace(q.Problem)
	prefix := filmReadPrefix.FindStringSubmatch(s)
	explicit := prefix != nil
	motion := q.Role == "crew-movement"
	if !explicit && !filmPilot(q.Role) && !(motion && blocksMotion(q)) {
		return filmMethod{}, false
	}
	number := ""
	if explicit {
		number = prefix[3]
		s = strings.Trim(strings.TrimSpace(s[len(prefix[0]):]), "“”「」\"")
		if s == "" || s == q.Locked || guideRefusal.MatchString(s) || guideDone.MatchString(s) || guideAskTests.MatchString(s) {
			return filmMethod{}, true
		}
	}
	words := passageWords(s)
	var setup string
	if !explicit && q.Role == "crew-lighting" && filmLightQuestion.MatchString(s) {
		if request := positiveReading(guideQuote.ReplaceAllString(s, " ")); filmLightQuestion.MatchString(request) {
			setup = request
		}
	}
	if !explicit && !motion && setup == "" && utf8.RuneCountInString(words) < 16 {
		return filmMethod{}, false
	}
	var matched filmMethod
	for _, m := range filmIndex.Roles[q.Role] {
		if m.ID != "" || number != "" && !strings.HasPrefix(path.Base(m.Source), number+".") {
			continue
		}
		fixed := motion && strings.HasSuffix(m.Title, "｜固定机位")
		entry := strings.HasSuffix(m.Source, ".entrypoint.md")
		if !entry && !fixed {
			// A copied job description is not a request for a production method.
			if m.Title == "岗位职责" && utf8.RuneCountInString(words) >= 16 && strings.HasPrefix(passageWords(m.Text), words) {
				return filmMethod{}, true
			}
			continue
		}
		byTitle := fixed && (s == m.Title || strings.HasSuffix(s, "："+m.Title) || strings.HasSuffix(s, ":"+m.Title))
		if !byTitle && !passageMatch(passageWords(m.Text), words, explicit) && !(setup != "" && lightingSetup(setup, m.Text)) {
			continue
		}
		if matched.Text != "" || !ordinaryEntry(q.Role, m.Source) || strings.HasPrefix(m.Text, "**") && strings.HasSuffix(m.Text, "**") {
			return filmMethod{}, true
		}
		matched = m
	}
	if matched.Text == "" {
		return filmMethod{}, explicit
	}
	if !passageAllowed(q, matched) {
		return filmMethod{}, true
	}
	return matched, true
}
