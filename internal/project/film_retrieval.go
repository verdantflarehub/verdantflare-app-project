package project

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The pilot affects only numbered cards. Keep the pre-existing lexical fallback
// for other roles, including craft examples which have no professional ID.
func filmPilot(role string) bool {
	switch role {
	case "crew-acting", "crew-lighting", "crew-set", "crew-continuity", "crew-videoedit":
		return true
	}
	return false
}

// A complete, unique label is more specific than a generic topic within
// the same role ("衣服接不上" vs "接不上"). Never use an approximate match here.
func exactFilmLabel(q filmQuery, role string) (filmMethod, bool) {
	query := strings.Trim(strings.TrimSpace(q.Problem), "。，？！?!")
	var found filmMethod
	for _, m := range filmIndex.Roles[role] {
		if m.Retrieval == nil || m.Retrieval.Stage == nil {
			continue
		}
		if query == m.Title || slices.Contains(filmLabels(m), query) {
			if found.ID != "" {
				return filmMethod{}, false
			}
			found = m
		}
	}
	return found, found.ID != ""
}

func filmRule(id string) *filmTopic {
	for i := range filmTopics {
		if filmTopics[i].id == id {
			return &filmTopics[i]
		}
	}
	return nil
}

func filmCard(id string) (filmMethod, bool) {
	for _, m := range filmIndex.Roles[roleOf(id)] {
		if m.ID == id && id != "" {
			return m, true
		}
	}
	return filmMethod{}, false
}

var (
	guideQuote           = regexp.MustCompile(`“[^”]*”|「[^」]*」|"[^"]*"`)
	guideDone            = regexp.MustCompile(`已解决|已修好|已经解决|不用再改|不再需要|无需再改|已处理`)
	guideClause          = regexp.MustCompile(`[，,。；;！？!?\n]+|但是|但要|而是|改为`)
	guideReject          = regexp.MustCompile(`((不是要|不是让)(他|她|它|角色|演员|人物|主角)?|不需要|不要|不再|不用|不许|无需|不必|不做|不改|禁止|拒用|排除|取消|别|不)(让|再|做|调整|改|动|用|去|加|给|出现|改变|安排|处理|保留|表现|检查|核对|考虑|调|查|拍|演|任何|这个|这项|方法|的|\s)*$`)
	guideKeep            = regexp.MustCompile(`^(保持不变|别动|不动|不改|不变|不用改|已定|锁定|已锁|照旧|维持原样|已经锁|保持原样)`)
	guideCopy            = regexp.MustCompile(`照录|照抄|原样抄|原话抄|逐字抄|[只仅](要|需)?(翻译|转写|转录|抄写|抄下|抄录)`)
	guideSpeech          = regexp.MustCompile(`(说|问|回答|喊|写|台词|原话)(了|道|的是|是)?[：:]?\s*\x00\s*$`)
	guideEntireRejection = regexp.MustCompile("^" + guideReject.String())
)

// A rejected or locked label alone is not evidence for any other method.
// Mixed requests go through the per-card checks below.
func guideOnlyConstraint(q filmQuery) bool {
	s := strings.Trim(strings.TrimSpace(q.Problem), "。，？！?!")
	locked := s == strings.Trim(strings.TrimSpace(q.Locked), "。，？！?!")
	if s == "" || !locked && !hasAny(s, "不", "别", "禁止", "拒用", "取消", "排除", "无需") {
		return false
	}
	for role, rows := range filmIndex.Roles {
		if !filmPilot(role) {
			continue
		}
		for _, m := range rows {
			if m.Retrieval == nil || m.Retrieval.Stage == nil {
				continue
			}
			for _, term := range append(filmLabels(m), m.Title) {
				prefix, ok := strings.CutSuffix(s, term)
				if ok && (locked && prefix == "" || guideEntireRejection.MatchString(prefix)) {
					return true
				}
			}
		}
	}
	return false
}

// A copied line may itself contain quoted dialogue. Mask the outer range
// before splitting on punctuation, keeping independent instructions intact.
func maskCopiedQuotes(s string) string {
	var out strings.Builder
	var closing []rune
	pairs := map[rune]rune{'“': '”', '「': '」', '"': '"', '‘': '’', '『': '』'}
	for _, r := range s {
		if n := len(closing); n > 0 && r == closing[n-1] {
			closing = closing[:n-1]
			continue
		}
		if end, open := pairs[r]; open {
			if len(closing) == 0 {
				out.WriteByte(0)
			}
			closing = append(closing, end)
		} else if len(closing) == 0 {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// A phrase to copy is data, including for the legacy topic and text paths.
// Keep independent instructions outside the quotation and the copying clause.
func guideIntent(s string) string {
	if !guideCopy.MatchString(s) {
		return s
	}
	// Mask quoted punctuation before splitting. A speech attribution does
	// not become a separate request when its quoted content is removed.
	masked := maskCopiedQuotes(s)
	if !guideCopy.MatchString(masked) {
		return s
	}
	var keep []string
	for _, part := range guideClause.Split(masked, -1) {
		if guideCopy.MatchString(part) || guideSpeech.MatchString(part) {
			continue
		}
		if body := strings.TrimSpace(strings.ReplaceAll(part, "\x00", " ")); body != "" {
			keep = append(keep, body)
		}
	}
	return strings.Join(keep, "，")
}

// A lock on one deliverable should not absorb a change in another clause.
func explicitSignal(s, word string) (hit, refused bool) {
	if word == "" {
		return false, false
	}
	for {
		left, right, ok := strings.Cut(s, word)
		if !ok {
			return
		}
		if guideReject.MatchString(strings.TrimSpace(left)) || guideKeep.MatchString(strings.TrimSpace(right)) {
			refused = true
		} else {
			hit = true
		}
		s = right
	}
}

func guideReadOnly(s string) bool {
	return hasAny(s, "只查进度", "查一下进度", "查看进度", "只看进度", "只找回", "只要播放链接")
}

func guideParts(s string) []string {
	return guideClause.Split(filmPositive(guideQuote.ReplaceAllString(strings.ToLower(s), " ")), -1)
}

func containsExclusion(s string, h *filmRetrieval) bool {
	if h == nil {
		return false
	}
	for _, x := range h.Exclude {
		if ok, _ := explicitSignal(s, x); ok {
			return true
		}
	}
	return false
}

func filmLabels(m filmMethod) []string {
	short, _, _ := strings.Cut(m.Title, "｜")
	labels := []string{m.ID, short}
	if m.Retrieval != nil {
		labels = append(labels, m.Retrieval.Aliases...)
	}
	return labels
}

// Explicit numbers select a method, never override a blocked delivery.
// For an exclusion in one clause, another clause must independently support the card.
func filmPermitted(q filmQuery, m filmMethod) bool {
	t := filmRule(m.ID)
	if m.ID == "" || reuseCue.MatchString(q.Problem) || guideReadOnly(q.Problem) {
		return false
	}
	if h := m.Retrieval; h != nil {
		if h.Stage == nil && (q.Method != m.ID || q.Stage != "") {
			return false
		}
		if h.Stage != nil && *h.Stage != stageForCrew(roleOf(m.ID)) {
			return false
		}
	}
	if q.Stage != "" && q.Stage != "plan" && q.Stage != stageForCrew(roleOf(m.ID)) {
		return false
	}
	labels := filmLabels(m)
	if q.Locked != "" && (hasAny(q.Locked, labels...) || t != nil && t.when.MatchString(q.Locked) || strings.Contains(q.Locked, roleOf(m.ID))) {
		return false
	}
	positive, refused := false, false
	for _, part := range guideParts(q.Problem) {
		excluded := containsExclusion(part, m.Retrieval)
		if excluded || guideDone.MatchString(part) {
			refused = refused || excluded || hasAny(part, labels...) || t != nil && t.when.MatchString(part)
			continue
		}
		local, negative := false, false
		for _, label := range labels {
			ok, no := explicitSignal(part, label)
			local = local || ok
			negative = negative || no
		}
		if t != nil {
			for _, word := range t.when.FindAllString(part, -1) {
				ok, no := explicitSignal(part, word)
				local = local || ok
				negative = negative || no
			}
		}
		positive = positive || local && !negative
		refused = refused || negative
	}
	return positive || !refused && (t == nil || !t.when.MatchString(q.Problem))
}

type filmRank struct {
	card  filmMethod
	score int
}

// Long aliases that are split by ordinary modifiers can still contribute.
// Require either a complete phrase or independent matching character pairs.
// Never count overlaps in examples, instructions, or the list of exceptions.
func filmPairs(s string) map[string]bool {
	terms := make(map[string]bool)
	var prev rune
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			prev = 0
			continue
		}
		if prev != 0 {
			terms[string([]rune{prev, r})] = true
		}
		prev = r
	}
	return terms
}

// Preserve the former trigram evidence in a long question title even when
// aliases use professional shorthand. Overlapping windows count only once.
func filmTitleEvidence(s, title string) bool {
	r := []rune(s)
	first := ""
	for i := 0; i+3 <= len(r); i++ {
		word := string(r[i : i+3])
		if word == first || !strings.Contains(title, word) {
			continue
		}
		if first != "" {
			return true
		}
		first = word
		i += 2
	}
	return false
}

func filmEvidence(m filmMethod, parts []string) int {
	_, title, _ := strings.Cut(m.Title, "｜")
	_, body, _ := strings.Cut(m.Text, "触发：")
	trigger, body, _ := strings.Cut(body, "\n判断：")
	judgement, _, _ := strings.Cut(body, "\n")
	labels := filmLabels(m)
	best := 0
	supportFromTitle := false
	pairs := map[string]bool{}
	for _, s := range parts {
		if s == "" || guideDone.MatchString(s) || containsExclusion(s, m.Retrieval) {
			continue
		}
		negative := false
		for _, word := range labels {
			yes, no := explicitSignal(s, word)
			if yes && (utf8.RuneCountInString(word) >= 2 || s == word || s == m.Title) {
				best = max(best, 12+utf8.RuneCountInString(word))
			}
			negative = negative || no
		}
		if negative {
			continue
		}
		if filmTitleEvidence(s, title) {
			supportFromTitle = true
		}
		for pair := range filmPairs(s) {
			pairs[pair] = true
		}
	}
	// Count each piece of evidence once even when the title repeats the question.
	support, anchors := 0, 0
	words := strings.Join(labels[1:], " ")
	for p := range pairs {
		// Grammatical fragments and generic quantities cannot identify a craft.
		switch p {
		case "一个", "两个", "个人", "同一", "是否", "怎么", "怎样", "哪一", "这个", "那个", "哪个", "还是", "已经", "对不", "不齐", "最后", "第一", "已有", "内容", "交接":
			continue
		}
		switch {
		case strings.Contains(words, p):
			anchors++
			support += 4
		case strings.Contains(trigger, p):
			support += 2
		case strings.Contains(title, p) || strings.Contains(judgement, p):
			support++
		default:
			continue
		}
	}
	if best > 0 {
		return best + min(support, 10)
	}
	if supportFromTitle {
		return max(9, min(support, 16))
	}
	if (anchors < 2 && support < 9) || (anchors == 0 && support < 12) {
		return 0
	}

	return min(support, 16)
}

func filmCandidates(q filmQuery) []filmRank {
	if reuseCue.MatchString(q.Problem) || guideReadOnly(q.Problem) {
		return nil
	}
	parts := guideParts(q.Problem)
	var ranks []filmRank
	for role, rows := range filmIndex.Roles {
		if !filmPilot(role) || q.Role != "" && q.Role != role || q.Stage != "" && q.Stage != "plan" && q.Stage != stageForCrew(role) {
			continue
		}
		for _, m := range rows {
			if m.ID == "" || m.Retrieval == nil || m.Retrieval.Stage == nil {
				continue
			}
			score := filmEvidence(m, parts)
			if score > 0 && filmPermitted(q, m) {
				ranks = append(ranks, filmRank{m, score})
			}
		}
	}
	sort.Slice(ranks, func(i, j int) bool {
		if ranks[i].score != ranks[j].score {
			return ranks[i].score > ranks[j].score
		}
		return ranks[i].card.ID < ranks[j].card.ID
	})
	// Send only close alternatives. A tie is never resolved by map or file order.
	n := 0
	for n < len(ranks) && ranks[n].score >= ranks[0].score-1 {
		n++
	}
	if n > 3 {
		return nil
	}
	return ranks[:n]
}

func filmBestCandidate(q filmQuery) (filmMethod, string, bool) {
	ranks := filmCandidates(q)
	if len(ranks) == 0 {
		return filmMethod{}, q.Role, false
	}
	m := ranks[0].card
	if len(ranks) > 1 {
		return filmMethod{}, roleOf(m.ID), false
	}
	return m, roleOf(m.ID), true
}
