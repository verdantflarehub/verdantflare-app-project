package project

import (
	"regexp"
	"slices"
	"strings"
)

// An object appearing in a brief does not establish what to do with it.
// Require both the subject and a decision the card can actually answer.
// The card supplies the question. Stage and handoff come from its owner.
type filmAssignment struct {
	id, field         string
	subject, decision *regexp.Regexp
}

func assignment(id, field, subject, decision string) filmAssignment {
	return filmAssignment{"crew." + id, field, regexp.MustCompile(subject), regexp.MustCompile(decision)}
}

var filmAssignments = []filmAssignment{
	assignment("story.gap", "intent", "观众|读者|旁观者|目击|知情", "(谁|他|她|角色|人物|人|对方|主角|男主|女主|配角).{0,10}(凭什么|能|应该|是否|会不会|怎么|可能).{0,5}(知道|得知|知情|看见|听到)|谁.{0,5}(知道|不知|知情)|凭什么.{0,4}(知道|知情|得知)|信息差"),
	assignment("screenwriting.external", "beats", "心理|内心|心里|情绪描写|心境|心情|剧本.{0,8}(慌|后悔|难过|紧张)", "演出|演不出|能演|可演|直接演|动作化|外化|(可见|看得见|能看到|能拍|能看见|可拍|拍得到).{0,5}(行为|动作|举动)|(改成|换成|改为).{0,6}(行为|动作|举动)"),
	assignment("screenwriting.cascade", "intent", "删.{0,6}(句|台词|对白)|(句|台词|对白).{0,6}删|去掉.{0,4}(句|对白|台词)", "后文|后续|后面|下文|后场|前后|连带|受影响|跟着改"),
	assignment("directing.coverage", "composition", "遮住|被遮|挡住|没拍全|漏拍|没拍到|拍不清|看不清|看不见|被裁掉", "补.{0,7}(机位|视角|角度|反打|侧拍|特写)|换.{0,5}(机位|角度)"),
	assignment("directing.fallback", "beats", "长镜|一镜到底|连续长拍", "保底|备[用选份]|补拍|接不回|断了.{0,5}接|拍不下来|拍不成|失败|兜底"),
	assignment("storyboard.frameuse", "composition", "草图|图.{0,6}(核对|核验|验收)|核(验|对)用图|引导图|身份图|定脸图|过程图|参考图|尾帧|示意图", "首图|首帧|开头|起幅|起始帧|第一帧|实际输入|入模图|作为输入"),
	assignment("character.turn", "composition", "(正脸|侧脸|背面|背影|脸侧|背身).{0,7}转|转(头|身|脸).{0,6}(面|脸)|人物转|角色转", "(缺|补|漏|少|覆盖).{0,9}(角度|视角|侧面|参考|视图)|哪些.{0,4}(参考图|角度)"),
	assignment("style.hierarchy", "composition", "色调|主色|基调|色彩|配色|暖色|冷色|[红黄蓝绿紫橙]色", "点缀|主次|占比|喧宾夺主|视觉重心|抢眼|抢走|抢戏"),
	assignment("style.grain", "composition", "胶片颗粒|画面颗粒|颗粒感|颗粒尺度|颗粒噪点", "统一|粗细|大小|细腻|尺度|匹配|不一致|变粗|变细"),
	assignment("props.transfer", "beats", "换手|交给|交到|递给|递到|手递|接过|转交|交接物|手中传", "接方|交方|接稳|松手|松开|先放|握住|拿着|谁拿|谁接|归谁|支撑|放手|易手"),
	assignment("props.level", "composition", "喝|倒出|倒掉|喝掉|洒了|吃了|消耗|用掉|液面", "还剩|剩下|剩余|余量|液位|水位|还该有|剩多少|还有多少|减少多少|又满"),
	assignment("costume.wet", "composition", "衣|袖|外套|裙|裤|鞋|帽子|下摆|面料|布料|围巾", "湿痕|湿到|湿的范围|湿了|湿透|干湿|潮湿|水渍|水迹|淋湿|哪里.{0,3}干"),
	assignment("costume.reveal", "composition", "衣袖|袖(口|沿|子|长|边)|长袖", "挡住|遮住|遮挡|盖住|露出|露到|看得见|看不见|被挡|净空"),
	assignment("dialogue.focus", "beats", "哪一?(个|些)(字|词|音)|字词|语句|台词|这句|对白|句子|词语|句意|意思", "读重|重读|强调哪|重音.{0,6}(落|放|移|改|选)|哪个.{0,4}强调|语意重音"),
	assignment("dialogue.name", "intent", "地名|人名|专名|名字|姓氏|品牌名|路名|译名|姓名|多音字", "读音|读法|发音|念错|念法|该念|怎么念|怎么读|如何读|正音"),
	assignment("sound.duck", "intent", "配乐|音乐|环境声|音效|伴奏|背景声|噪声", "(盖|压|淹|干扰|遮).{0,7}(对白|人声|台词|字|唱词)|(台词|人声|对白|字|唱词).{0,14}(不清|压住|盖住|听不见|淹没|掩盖|遮住|被淹|被遮|听清|清晰度)|对白避让"),
	assignment("choreography.support", "beats", "重心|承重|重量|支撑脚|支撑腿|卸重", "换脚|换方向|换向|抬脚|起步|哪只脚|哪条腿|先迈|落脚|迈步|迈出|哪边先"),
	assignment("choreography.canon", "beats", "舞者|队员|多人|群舞|[两三四五六七八九数几0-9]个?人", "(顺序|轮流|传递|依次|先后|错[开拍]|接力).{0,16}(拍|间隔|时差|时间|多长)|晚.{0,3}拍|错拍传递"),
	assignment("shot.bound", "intent", "参考|上传|预览|素材图|人物图|角色图|参考图", "实际.{0,9}(模型|请求|投送|入模|送入|使用|用了)|送进.{0,3}模型|传给模型|入模.{0,5}(图片|哪|核对)|请求.{0,6}(包含|使用|带上|用了)"),
	assignment("happywanmotion.overlap", "beats", "两段|前后段|分段|相邻段|上段|下段|动作|舞段|原曲", "重复|相同|交叠|重叠|多跳|接缝|拼接"),
	assignment("happywanmotion.matte", "composition", "白模|底模|蒙版|轮廓边|衣物|袖口|头发|换装", "残留|漏出|露出|没去掉|白模边|残影|留白|白边|毛边"),
	assignment("magimotion.interval", "beats", "白模|原舞|舞者|队员|多人", "几帧|哪段|区间|时长|异常段|有效段|可用段|重叠时间|连续可用|受影响"),
	assignment("magimotion.binding", "composition", "真人|实拍|造型|服装|定妆|衣服|发型", "队形|换位|切镜|切后|绑定|对应|串人|认人|错人|换人|跟错"),
}

var (
	assignmentBreak  = regexp.MustCompile("[。；;！？!?\n]+")
	assignmentReject = regexp.MustCompile("^(请|只|这次|本轮|我|先|暂时|暂|也|并|就|现在)*(别|不改|不做|不考虑|不调整|不用|不想|不必|不需要|禁止|不让|拒绝|不是要|不是让|保留原|仅保留|跳过|不要|不再|取消|不许|无需|拒用|排除)|保持不变|已经锁定|不要再改|不作调整|别动|不用动|不做改动|维持原样|已锁定|不需要再")
	experimentChoice = regexp.MustCompile("^(请|这次|本次|本轮|明确|继续|我们|我|就|要|改为|仅|只|决定|确认|想|现在|仍然|还是|\\s)*(指定|选用|使用|采用|启用|选择|用|按|执行|继续|做|跑)\\s*(本次|这个|实验|原来的|该|旧版|原版|旧的|原|\\s)*$")
	experimentNames  = map[string]*regexp.Regexp{
		"crew-happywanmotion": regexp.MustCompile("(?i)(verdantflare-(crew|exam)-)?happywan(motion)?\\b"),
		"crew-magimotion":     regexp.MustCompile("(?i)(verdantflare-(crew|exam)-)?(magimotion|magi-2)\\b"),
	}
)

// Do not treat quoted dialogue, a resolved issue, or an old experiment
// mentioned for context as an instruction to try it.
func assignmentText(s string) string {
	// Adjacent clauses can describe one decision, but do not pair
	// an object in one sentence with an unrelated change in another.
	var sentences []string
	for _, sentence := range assignmentBreak.Split(maskCopiedQuotes(s), -1) {
		var parts []string
		for _, part := range guideClause.Split(filmPositive(strings.ToLower(sentence)), -1) {
			part = strings.TrimSpace(part)
			if part != "" && !guideDone.MatchString(part) && !assignmentReject.MatchString(part) {
				parts = append(parts, part)
			}
		}
		if len(parts) > 0 {
			sentences = append(sentences, strings.Join(parts, "，"))
		}
	}
	return strings.Join(sentences, "。")
}

func experimentAllowed(role, request string) bool {
	name := experimentNames[role]
	if name == nil {
		return true
	}
	for _, part := range guideClause.Split(request, -1) {
		at := name.FindStringIndex(part)
		if at != nil && experimentChoice.MatchString(part[:at[0]]) {
			return true
		}
	}
	return false
}

func methodStage(id string) string {
	role := roleOf(id)
	if role == "crew-storyboard" && strings.HasPrefix(filmIndex.MethodEntries[id], "02.") {
		return "frame"
	}
	return stageForCrew(role)
}

func (a filmAssignment) matches(text string) bool {
	for part := range strings.SplitSeq(text, "。") {
		if a.subject.MatchString(part) && a.decision.MatchString(part) {
			return true
		}
	}
	return false
}

// A rejected assignment must not come back through an explicit follow-up
// while an unrelated clause is still positive.
func declinedAssignment(q filmQuery, m filmMethod) bool {
	raw := strings.ToLower(maskCopiedQuotes(q.Problem))
	request := assignmentText(raw)
	name, _, _ := strings.Cut(m.Title, "｜")
	role := roleOf(m.ID)
	if lockedPick(q, m) {
		return true
	}
	if exp := experimentNames[role]; exp != nil && exp.MatchString(raw) && !experimentAllowed(role, request) {
		return true
	}
	for _, a := range filmAssignments {
		if a.id != m.ID {
			continue
		}
		if a.matches(q.Locked) || strings.Contains(raw, name) && !strings.Contains(request, name) {
			return true
		}
		if a.matches(request) {
			return false
		}
		if a.matches(raw) {
			return true
		}
	}
	return guideDone.MatchString(raw)
}

func lockedPick(q filmQuery, m filmMethod) bool {
	role := roleOf(m.ID)
	name, _, _ := strings.Cut(m.Title, "｜")
	return q.Locked != "" && (hasAny(q.Locked, m.ID, role, name) || strings.TrimSpace(q.Problem) == strings.TrimSpace(q.Locked))
}

// Conflicting tasks in the same role need clarification. Keep a stable
// order across roles and never resolve a tie by map iteration.
func assignmentsFor(q filmQuery, request string) ([]filmSuggestion, bool) {
	recognized := false
	var out []filmSuggestion
	counts := map[string]int{}
	for _, a := range filmAssignments {
		role := roleOf(a.id)
		if q.Role != "" && q.Role != role || !a.matches(request) {
			continue
		}
		if !experimentAllowed(role, request) {
			continue
		}
		recognized = true
		m, ok := filmCard(a.id)
		if !ok || declinedAssignment(q, m) {
			continue
		}
		_, question, ok := strings.Cut(m.Title, "｜")
		if !ok {
			continue
		}
		// A suggested position is not an instruction to paste a card
		// into the prompt. Keep verification and mix notes upstream.
		switch m.ID {
		case "crew.dialogue.focus":
			question += "？保留原词，确认读法后在对应拍写明可听的重读，核对提示预览"
		case "crew.dialogue.name":
			question += "？仅记核音依据，确认后交录音和剪辑，不写入生成提示"
		case "crew.sound.duck":
			question += "？只交混音避让区间和恢复点，不写入生成提示"
		case "crew.shot.bound":
			question += "？核对实际请求的参考绑定，不把核查记录写进画面"
		}
		counts[role]++
		out = append(out, filmSuggestion{Role: role, Stage: methodStage(m.ID), Field: a.field, Question: question, Method: m.ID})
	}
	return slices.DeleteFunc(out, func(v filmSuggestion) bool { return counts[v.Role] > 1 }), recognized
}
