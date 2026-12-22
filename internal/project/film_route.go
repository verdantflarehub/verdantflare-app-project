package project

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// These are questions an agent can delegate, not required roles. Match the
// change the viewer needs to see; never match an asset name or a film title.
type filmTopic struct {
	id, stage, field, question string
	when                       *regexp.Regexp
}

func topic(id, stage, field, question, signal string) filmTopic {
	return filmTopic{id, stage, field, question, regexp.MustCompile(signal)}
}

var filmTopics = []filmTopic{
	topic("crew.story.motive", "story", "intent", "人物凭什么改变决定", "动机|为什么.{0,6}(答应|同意|留下|放弃)|不合情理"),
	topic("crew.acting.reply", "board", "beats", "听到拒绝后怎样继续争取", "被拒.{0,8}争取|还在争取|等.{0,6}兑现|像认输"),
	topic("crew.acting.listening", "board", "beats", "听到哪个信号才反应", "听到.{0,12}(才|反应|愣|抬眼)|提前.{0,3}(笑|反应)|听者反应"),
	topic("crew.character.anchor", "frame", "composition", "哪个角度与定脸图不一致", "脸漂|换了个人|定脸|人物不一致"),
	topic("crew.dialogue.address", "story", "intent", "这句台词说给谁听", "台词.{0,6}对谁|对谁说|说给谁"),
	topic("crew.storyboard.reveal", "board", "beats", "哪一拍才让观众认出答案", "(最后|结尾|拉开|退远|末尾|后来).{0,10}(才|发现|揭示|认出)|提前(泄底|看穿)|揭示时机|先像|误以为"),
	topic("crew.storyboard.result", "board", "beats", "动作结束留下什么可见证据", "(看出|知道|看得出|证明|留下|留住|留下来).{0,14}(过|痕|结果|变化|成功|水膜)|痕迹|没看出.{0,6}(变化|区别)|结果留格"),
	topic("crew.lighting.highlight", "frame", "composition", "亮部还要保住哪些纹理", "过曝|亮部|亮面.{0,6}(白|纹理)|反光.{0,9}(白|刺眼|纹|细节)|白成一片|一片白|高光"),
	topic("crew.lighting.reflection", "frame", "composition", "反射像出现在什么位置", "倒影|镜面反射|反射位置"),
	topic("crew.camera.focus_target", "frame", "composition", "焦点应落在哪个表面", "焦点.{0,8}(错|落|跑|位置)|失焦|虚焦|要清楚|对焦|纹理清晰"),
	topic("crew.camera.layers", "frame", "composition", "前后两层必须同时看见什么", "前后景|前景.{0,8}远景|同时.{0,6}(看|入画)|同框|同一画面"),
	topic("crew.movement.pull", "board", "movement", "退到哪里才刚好带出环境", "拉开|拉远|退远|后拉|镜头.{0,5}(退后|后退|往后|退开|退到)|由近(及|到)远"),
	topic("crew.movement.push", "board", "movement", "推近到哪里就够了", "推进镜头|镜头推进|推近|靠近拍|往前推"),
	topic("crew.movement.arrive", "board", "movement", "移动到哪一点停下", "跟过了|跟过落点|运镜.{0,8}停|移到哪.{0,4}停"),
	topic("crew.editing.hold", "review", "beats", "源镜中可读的变化在剪后消失了吗", "剪后|剪完|剪掉|切得太快|剪得太短|切早了"),
	topic("crew.continuity.phase", "review", "beats", "同一动作是否接了两次", "又跳了一次|动作重复|放手.{0,6}又按|接不上"),
	topic("crew.sound.offscreen", "board", "intent", "观众先从哪里听见画外信号", "画外声|先听见|声音先到"),
	topic("crew.shot.first", "shoot", "beats", "第一拍的动作还来得及发生吗", "首帧冲突|起始画面|起势|(首帧|首图|第一帧).{0,18}(已|能不能|能否|还能|之前|开始|首次|起步|出现|接上)|已经.{0,4}(完成|发生|做到)"),
	topic("crew.shot.interval", "shoot", "beats", "分段时间有无空隙或重叠", "时段|帧区间|时间分配|各段时长|区间连续"),
	topic("crew.shot.reach", "shoot", "beats", "从开头到结尾能否连续完成", "首尾|连续完成|从开头到结尾|一镜到底"),
}

type filmSuggestion struct {
	Role     string `json:"role"`
	Stage    string `json:"stage"`
	Field    string `json:"field"`
	Question string `json:"question"`
	Method   string `json:"method_id,omitempty"`
	Routine  bool   `json:"routine,omitempty"`
}

var (
	noMove      = regexp.MustCompile(`固定(机位|镜头|画面)|机位(不动|已锁|锁定)|镜头(不动|别动)|(不要|禁止)(运镜|移动镜头)|锁死机位`)
	negativeCue = regexp.MustCompile(`(不需要|不要|不用|禁止|不|别再|无需|不能|不得|不许|别)(再|去|把镜头|镜头|继续|做|用|往前|缓慢|慢慢|任何)*$`)
	reuseCue    = regexp.MustCompile(`原样(续|重|再|拍)|原封不动|不改(镜头稿|原稿|构图和动作)|照原稿|仅重试|只重试`)
	consultCue  = regexp.MustCompile(`两难|难以兼顾|顾此失彼|二选一|反复.{0,8}(失败|仍|还是)|再试.{0,8}还是|不可补拍|不能补拍|无法补救|会.{0,14}(却|又会|但是|但|还是会)|一.{1,6}就.{0,6}(丢|看不|过曝|消失|认不出)|取舍|冲突`)
)

func filmPositive(s string) string {
	return strings.NewReplacer("要不要", "是否", "能不能", "是否", "可不可以", "是否").Replace(s)
}
func matchesChange(re *regexp.Regexp, s string) bool {
	for _, at := range re.FindAllStringIndex(s, -1) {
		if !negativeCue.MatchString(strings.TrimSpace(s[:at[0]])) {
			return true
		}
	}
	return false
}
func filmDirector(s string) string {
	switch {
	case strings.Contains(s, "广告") || strings.Contains(s, "商品卖点"):
		return "director-commercial"
	case strings.Contains(s, "解说") || strings.Contains(s, "口播"):
		return "director-explainer"
	case strings.Contains(s, "舞蹈"):
		return "director-dance"
	case strings.Contains(strings.ToLower(s), "mv") || strings.Contains(s, "音乐短片"):
		return "director-mv"
	case strings.Contains(s, "短剧"):
		return "director-drama"
	}
	return "director-film"
}
func issueExpert(s string) (string, string) {
	// Frozen composition is context, not a request to arbitrate a camera move.
	s = noMove.ReplaceAllString(s, "")
	switch {
	case hasAny(s, "拉远", "拉开", "退远", "退后", "后拉", "贴近", "取景", "景别", "转焦", "机位", "构图", "出画", "推近"):
		if hasAny(s, "转焦", "焦点") {
			return "craft-camera", "转焦有没有丢戏"
		}
		if hasAny(s, "退远", "拉开", "退后", "后拉", "拉远") {
			return "craft-camera", "局部动作何时退远"
		}
		return "craft-camera", "用同一取景显示变化"
	case hasAny(s, "反光", "过曝", "高光", "亮部", "光线", "材质"):
		return "craft-lighting", "材质读不出来先查光"
	case hasAny(s, "听到", "反应", "表情", "低头", "演早", "争取"):
		return "craft-acting", "反应从哪一刻开始"
	case hasAny(s, "对白", "动机", "台词", "因果"):
		return "craft-dialogue", ""
	case hasAny(s, "音轨", "声音", "声源"):
		return "craft-sound", ""
	case hasAny(s, "切点", "剪后", "剪辑", "连戏"):
		return "craft-editing", ""
	case hasAny(s, "节拍", "舞台", "重拍点"):
		return "craft-stage", ""
	case hasAny(s, "定脸", "脸漂", "人物不一致"):
		return "craft-character", ""
	}
	return "", ""
}
func hasAny(s string, keys ...string) bool {
	for _, k := range keys {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}
func roleOf(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) < 3 {
		return ""
	}
	return parts[0] + "-" + parts[1]
}
func stageForCrew(role string) string {
	switch role {
	case "crew-shot":
		return "shoot"
	case "crew-story", "crew-screenwriting", "crew-dialogue":
		return "story"
	case "crew-camera", "crew-set", "crew-character", "crew-lighting", "crew-props", "crew-style", "crew-costume":
		return "frame"
	case "crew-editing", "crew-continuity", "crew-videoedit":
		return "review"
	default:
		return "board"
	}
}
func filmPlanFor(q filmQuery) []filmSuggestion {
	q.Problem = guideIntent(q.Problem)
	s := filmPositive(q.Problem)
	if s == "" || guideReadOnly(s) || guideOnlyConstraint(q) || guideNotRequest.MatchString(s) {
		return []filmSuggestion{}
	}
	request := assignmentText(s)
	assignments, recognized := assignmentsFor(q, request)
	fixed := matchesChange(noMove, s) || noMove.MatchString(q.Locked)
	seen := map[string]bool{}
	var out []filmSuggestion
	if !reuseCue.MatchString(s) {
		for _, t := range filmTopics {
			role := roleOf(t.id)
			if seen[role] || !matchesChange(t.when, s) || len(filmIndex.Roles[role]) == 0 || hasAny(q.Locked, role, t.id) {
				continue
			}
			if role == "crew-movement" && (fixed || (strings.Contains(q.Locked, "推近") && t.id == "crew.movement.push") || (strings.Contains(q.Locked, "拉远") && t.id == "crew.movement.pull")) {
				continue
			}

			if filmPilot(role) {
				if exact, ok := exactFilmLabel(q, role); ok && exact.ID != t.id {
					continue
				}
				card, ok := filmCard(t.id)
				if !ok || !filmPermitted(q, card) {
					continue
				}
			}
			out = append(out, filmSuggestion{Role: role, Stage: t.stage, Field: t.field, Question: t.question, Method: t.id})
			seen[role] = true
			if len(out) == 4 {
				break
			}
		}
		for _, pick := range assignments {
			if len(out) >= 4 {
				break
			}
			if !seen[pick.Role] {
				seen[pick.Role] = true
				out = append(out, pick)
			}
		}
		if matchesChange(consultCue, s) {
			if expert, _ := issueExpert(s); expert != "" && len(filmIndex.Roles[expert]) > 0 {
				out = append(out, filmSuggestion{Role: expert, Stage: "consult", Question: "比较冲突的两种做法，指出会丢掉什么及改选条件"})
			}
		}
	}
	if q.Stage == "plan" && !reuseCue.MatchString(s) {
		// Keep existing non-pilot matches ahead of weaker lexical guesses.
		if len(out) == 0 && !recognized {
			if m, r, ok := filmByText(q); ok {
				out = append(out, filmSuggestion{Role: r, Stage: methodStage(m.ID), Question: "按触发条件核对" + strings.Split(m.Title, "｜")[0], Method: m.ID})
				seen[r] = true
			}
		}
		havePlan := len(out) > 0
		for _, rank := range filmCandidates(q) {
			m := rank.card
			role := roleOf(m.ID)
			if len(out) >= 4 || seen[role] || havePlan && rank.score < 14 {
				continue
			}
			out = append(out, filmSuggestion{Role: role, Stage: *m.Retrieval.Stage, Question: "核对" + m.Title, Method: m.ID})
		}
	}
	if q.Stage == "plan" && !hasAny(q.Locked, "crew-shot", "crew.shot.reach") {
		for _, pick := range out {
			if shotExecution(pick.Method) {
				return out
			}
		}
		out = append(out, filmSuggestion{Role: "crew-shot", Stage: "shoot", Field: "beats", Question: "首尾能否从选定起势连续完成", Method: "crew.shot.reach", Routine: true})
	}
	return out
}

// The professional method number is stable. For older examples, bind the
// actual excerpt, never the ambiguous display title “岗位方法”.
func filmLookup(q filmQuery) (filmMethod, string, bool) {
	q.Problem = guideIntent(q.Problem)
	if q.Problem == "" || guideReadOnly(q.Problem) || guideOnlyConstraint(q) || guideNotRequest.MatchString(q.Problem) || reuseCue.MatchString(q.Problem) {
		return filmMethod{}, q.Role, false
	}
	if q.Method != "" {
		if q.Stage == "consult" || guideAskTests.MatchString(q.Problem) || positiveReading(q.Problem) == "" {
			return filmMethod{}, "", false
		}
		role := roleOf(q.Method)
		if role == "crew-movement" && q.Method != "crew.movement.locked" && blockedMethod(q) {
			return filmMethod{}, role, false
		}
		if q.Locked != "" && hasAny(q.Locked, q.Method, role) {
			return filmMethod{}, role, false
		}
		if q.Role != "" && role != q.Role {
			return filmMethod{}, "", false
		}
		m, ok := filmCard(q.Method)
		if !ok || !filmPilot(role) {
			return m, role, ok && !declinedAssignment(q, m)
		}
		return m, role, filmPermitted(q, m)
	}
	if q.Role != "" {
		if positiveReading(q.Problem) == "" || dedicatedSetReading(q) {
			return filmMethod{}, q.Role, false
		}
		if q.Stage == "consult" && (!strings.HasPrefix(q.Role, "craft-") || !expertQuestion(q.Problem)) {
			return filmMethod{}, q.Role, false
		}
		if strings.HasPrefix(q.Role, "craft-") && q.Stage != "" && q.Stage != "consult" || q.Locked != "" && strings.Contains(q.Locked, q.Role) {
			return filmMethod{}, q.Role, false
		}
		if filmPilot(q.Role) {
			if exact, ok := exactFilmLabel(q, q.Role); ok {
				return exact, q.Role, filmPermitted(q, exact)
			}
		}
		if m, handled := entryReading(q); handled {
			return m, q.Role, m.Text != ""
		}
		if q.Role == "crew-movement" && (q.Stage == "" || q.Stage == "board") {
			if m, ok := filmCard("crew.movement.locked"); ok && q.Problem == m.Title && !hasAny(q.Locked, m.ID, m.Title) {
				return m, q.Role, true
			}
		}
		if q.Role != "crew-movement" || !blocksMotion(q) {
			if m, ok := filmReading(q); ok {
				return m, q.Role, true
			}
		}
		if guideAskTests.MatchString(q.Problem) {
			return filmMethod{}, q.Role, false
		}
		if q.Stage != "consult" && strings.HasPrefix(q.Role, "crew-") {
			for _, pick := range filmPlanFor(q) {
				if pick.Role == q.Role && (q.Stage == "" || q.Stage == pick.Stage) && pick.Method != "" {
					q.Method = pick.Method
					return filmLookup(q)
				}
			}
		}
		if q.Role == "crew-movement" && blocksMotion(q) {
			return filmMethod{}, q.Role, false
		}
		if filmPilot(q.Role) {
			return filmBestCandidate(q)
		}
		if _, recognized := assignmentsFor(q, assignmentText(q.Problem)); recognized {
			return filmMethod{}, q.Role, false
		}
		m, ok := findMethod(q.Role, q.Problem)
		if ok && m.ID != "" && declinedAssignment(q, m) {
			return filmMethod{}, q.Role, false
		}
		return m, q.Role, ok
	}
	if q.Stage == "consult" {
		if !expertQuestion(q.Problem) || guideAskTests.MatchString(q.Problem) {
			return filmMethod{}, "", false
		}
		role, title := issueExpert(q.Problem)
		q.Role = role
		if blockedReading(q) {
			return filmMethod{}, role, false
		}
		if m, ok := filmReading(q); ok {
			return m, role, true
		}
		if title == "" {
			title = q.Problem
		}
		m, ok := findMethod(role, title)
		return m, role, ok
	}
	for _, pick := range filmPlanFor(q) {
		if pick.Method == "" || q.Stage != "" && q.Stage != pick.Stage {
			continue
		}
		for _, m := range filmIndex.Roles[pick.Role] {
			if m.ID == pick.Method {
				return m, pick.Role, true
			}
		}
	}
	if _, recognized := assignmentsFor(q, assignmentText(q.Problem)); recognized {
		return filmMethod{}, "", false
	}
	if m, r, ok := filmByText(q); ok {
		return m, r, true
	}
	return filmBestCandidate(q)
}

// Open vocabulary fallback across the numbered methods. A title/trigger match
// must beat background nouns in unrelated instructions. Abstain on a tie.
func blockedMethod(q filmQuery) bool {
	s := filmPositive(q.Problem + " " + q.Locked)
	if matchesChange(noMove, s) {
		return true
	}
	for _, topic := range filmTopics {
		if topic.id == q.Method && topic.when.MatchString(s) {
			return topic.when.MatchString(q.Locked) || !matchesChange(topic.when, s)
		}
	}
	return blocksMotion(q)
}
func blocksMotion(q filmQuery) bool {
	s := filmPositive(q.Problem + " " + q.Locked)
	return matchesChange(noMove, s) || hasAny(s, "不推", "不要推", "别推", "不要拉", "不要移", "禁止运镜", "不用推", "不许推", "不需要推", "不要再推", "不要缓慢推")
}
func filmByText(q filmQuery) (filmMethod, string, bool) {
	s := assignmentText(q.Problem)
	if s == "" {
		return filmMethod{}, "", false
	}
	var best filmMethod
	var role string
	top := 0
	runes := []rune(s)
	terms := map[string]bool{}
	for i := 2; i < len(runes); i++ {
		terms[string(runes[i-2:i+1])] = true
	}
	for r, rows := range filmIndex.Roles {
		if filmPilot(r) || !experimentAllowed(r, s) {
			continue
		}
		if r == "crew-movement" && blocksMotion(q) {
			continue
		}
		for _, m := range rows {
			if m.ID == "" || q.Stage != "" && q.Stage != "plan" && q.Stage != methodStage(m.ID) || lockedPick(q, m) {
				continue
			}
			name, _, _ := strings.Cut(m.Title, "｜")
			trigger, _, _ := strings.Cut(m.Text, "判断：")
			score := 0
			if utf8.RuneCountInString(name) >= 3 && strings.Contains(s, name) {
				score = 100
			}
			for word := range terms {
				if strings.Contains(m.Title, word) {
					score += 4
				}
				if strings.Contains(trigger, word) {
					score++
				}
			}
			if score > top {
				top, role, best = score, r, m
			} else if score == top && role != "" {
				role = ""
			}
		}
	}
	return best, role, role != "" && top >= 6
}
