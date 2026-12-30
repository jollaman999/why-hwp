package spell

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pattern is a rule that needs more than a fixed form. fix returns what to
// put in place of the match. ok, when set, looks at
// the text before and after the match.
type pattern struct {
	id    string
	level Level
	why   string
	re    *regexp.Regexp
	fix   func(m string) string
	ok    func(before, m, after string) bool
}

func (p *pattern) find(s string, out []Finding) []Finding {
	for at := 0; at < len(s); {
		loc := p.re.FindStringIndex(s[at:])
		if loc == nil {
			break
		}
		start, end := at+loc[0], at+loc[1]
		_, size := utf8.DecodeRuneInString(s[start:])
		m := s[start:end]
		if strings.HasPrefix(p.id, "space-") && inTitle(s, start) {
			at = start + size
			continue
		}
		if p.ok != nil && !p.ok(s[:start], m, s[end:]) {
			at = start + size
			continue
		}
		f := Finding{Level: p.level, Rule: p.id, Start: start, End: end, Wrong: m, Why: p.why}
		if p.fix != nil {
			f.Right = p.fix(m)
		}
		out = append(out, f)
		at = end
	}
	return out
}

func rx(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// swap returns a fix that replaces old by new once.
func swap(old, new string) func(string) string {
	return func(m string) string { return strings.Replace(m, old, new, 1) }
}

// insertBefore returns a fix that puts a space before the last tail.
func insertBefore(tail string) func(string) string {
	return func(m string) string {
		i := strings.LastIndex(m, tail)
		return m[:i] + " " + m[i:]
	}
}

func next(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }
func prev(s string) rune { r, _ := utf8.DecodeLastRuneInString(s); return r }

// wordEnd reports whether no Hangul follows.
func wordEnd(_, _, after string) bool { return !isHangul(next(after)) }

// wordStart reports whether no Hangul comes before.
func wordStart(before, _, _ string) bool { return !endsHangul(before) }

// followedBy returns a check that the word ends or goes on with one of the
// syllables of list.
func followedBy(list string) func(string, string, string) bool {
	return func(_, _, after string) bool {
		r := next(after)
		return !isHangul(r) || strings.ContainsRune(list, r)
	}
}

// Syllables that end a verb in the form that goes before 수, 때 and the
// like. Syllables that also end nouns before 수 (술수, 필수, 실수, 일수,
// 날수, 열수, 살수) are left out.
const adnominal = `할될갈볼줄을알들쓸낼킬릴칠질풀올놀늘뀔둘길`

const (
	bound = "맞춤법 제42항: 의존 명사는 띄어 씀"
	josa  = "맞춤법 제41항: 조사는 앞말에 붙여 씀"
)

// rateNouns are the nouns ending in a consonant other than ㄴ that 률 is
// put to.
const rateNouns = `성공|합격|불합격|출석|참석|취업|실업|수익|이익|순이익|달성|완성|가입|응답|사망|출생|상승|하락|증감|성장|이용|사용|활용|적용|가동|작동|불량|검출|정답|재생|압축|손실|습득|획득|탈락|이탈|해결|발생|보급|공급|집행|이행|수행|실행|시행|진행|수용|투입|발급|채용|고용|적중|시청|통합|충족|반영|인용|배당|지급|체납|환급|탑승|입학|진학|재학|등록|접속|접종|감염|개통|폐업|창업|득점|경쟁|확|능|승|법`

var patterns = []pattern{
	{
		id: "yul", level: Error, why: "맞춤법 제11항 붙임 1: 모음이나 ㄴ 받침 뒤에서는 '율'",
		re: rx(`[가-힣]률`), fix: swap("률", "율"),
		ok: func(_, m, _ string) bool { f := final(next(m)); return f == finalNone || f == finalNieun },
	},
	{
		id: "ryul", level: Error, why: "맞춤법 제11항: ㄴ이 아닌 받침 뒤에서는 '률'",
		re: rx(`(?:` + rateNouns + `)율`), fix: swap("율", "률"),
		ok: func(before, m, after string) bool {
			return followedBy("은이을과의로도만에")(before, m, after)
		},
	},
	{
		id: "dwae-end", level: Check, why: "문장을 끝내는 꼴은 '되어'가 준 '돼'",
		re: rx(`되[.?!]`), fix: swap("되", "돼"),
		ok: func(before, _, _ string) bool { return hasHangul(before) },
	},
	{
		id: "an", level: Error, why: "'안'은 '아니', '않'은 '아니하-'의 준말",
		re: rx(`않 [가-힣]`), fix: swap("않", "안"),
		ok: func(before, _, _ string) bool {
			// 하지 않 는다 is a stray space in 하지 않는다.
			return !endsHangul(before) && !strings.HasSuffix(strings.TrimRight(before, " "), "지")
		},
	},
	{
		id: "space-an", level: Error, why: "맞춤법 제2항: 부정의 '안'은 띄어 씀",
		re: rx(`안(?:하[다고는지며면여]|한다|할|함|했|합니|해[서도요])`), fix: swap("안", "안 "), ok: wordStart,
	},
	{
		id: "space-an", level: Error, why: "맞춤법 제2항: 금지를 뜻하는 '-면 안 되다'의 '안'은 띄어 씀",
		re: rx(`(?:[하되으지오가우주리치시기]면|서는|[해아어여져돼]선) 안(?:되|된|될|돼|됩|됐|됨)`), fix: swap("안", "안 "),
	},
	{
		id: "space-su", level: Error, why: bound,
		re: rx(`[` + adnominal + `]수 ?(?:있|없)`), fix: spaceSu, ok: notSuNoun,
	},
	{
		id: "space-su", level: Error, why: bound,
		re: rx(`[` + adnominal + `] 수(?:있|없)`), fix: spaceSu,
		ok: func(_, m, after string) bool { return !strings.HasSuffix(m, "없") || next(after) != '이' },
	},
	{
		id: "space-su", level: Error, why: "맞춤법 제41항, 제42항: '수'는 띄고 조사 '밖에'는 붙임",
		re:  rx(`[` + adnominal + `] ?수 ?밖에`),
		fix: func(m string) string { return string(next(m)) + " 수밖에" },
		ok: func(before, m, after string) bool {
			return m != string(next(m))+" 수밖에" && notSuNoun(before, m, after)
		},
	},
	{
		id: "space-geot", level: Error, why: bound,
		re: rx(`[는던할될된을]것`), fix: insertBefore("것"),
		ok: followedBy("은이을도과만으에입인들처같보"),
	},
	{
		id: "space-ttaemun", level: Error, why: bound,
		re: rx(`[가-힣]때문(?:에|이|인|입|임)`), fix: insertBefore("때문"),
	},
	{
		id: "space-ttae", level: Error, why: bound,
		re: rx(`[할될갈볼을]때`), fix: insertBefore("때"),
		ok: func(before, m, after string) bool {
			return notNounHal(before, m) && followedBy("에의는마부까만도가를와")(before, m, after)
		},
	},
	{
		id: "space-ttae", level: Error, why: bound,
		re:  rx(`[할될갈볼을]때 까지`),
		fix: func(m string) string { return string(next(m)) + " 때까지" },
		ok:  func(before, m, _ string) bool { return notNounHal(before, m) },
	},
	{
		id: "space-mankeum", level: Error, why: "맞춤법 제42항: 꾸미는 말 뒤의 '만큼', '뿐'은 띄어 씀",
		re: rx(`(?:[는할될된]|[있없했었았]을)(?:만큼|뿐)`),
		fix: func(m string) string {
			if strings.HasSuffix(m, "뿐") {
				return insertBefore("뿐")(m)
			}
			return insertBefore("만큼")(m)
		},
		ok: func(before, m, after string) bool {
			// -ㄹ뿐더러 is an ending.
			return notNounHal(before, m) && next(after) != '더'
		},
	},
	{
		id: "space-ji", level: Check, why: "맞춤법 제42항: 지난 동안을 뜻하는 '지'는 띄어 씀",
		re: rx(`[한된난]지 ?(?:[0-9]+|몇|한|두|세|수) ?(?:년|개월|달|일|주|시간|분)`), fix: swap("지", " 지"),
		ok: func(before, _, _ string) bool { return endsHangul(before) },
	},
	{
		id: "space-jul", level: Error, why: bound,
		re: rx(`[할될는]줄(?:은|을|도|만)? ?(?:[알아안]|모[르른를]|몰)`), fix: swap("줄", " 줄"),
		ok: func(before, m, _ string) bool { return notNounHal(before, m) },
	},
	{
		id: "space-jung", level: Error, why: bound,
		re: rx(`(?:진행|운영|개발|검토|추진|사용|작업|준비|시행|공사|회의|근무|수행|구축|협의|조사|연구|이용|운행|통화|수리|점검|실행|처리|하는|되는)중`), fix: insertBefore("중"),
		ok: followedBy("인이에입"),
	},
	{
		id: "space-mit", level: Error, why: "맞춤법 제45항: 두 말을 이어 주는 '및'은 띄어 씀",
		re: rx(`[가-힣)]?및[가-힣]|[가-힣)]및`),
		fix: func(m string) string {
			return strings.TrimSpace(strings.Replace(m, "및", " 및 ", 1))
		},
	},
	{
		id: "join-ji", level: Error, why: "의문을 나타내는 '-는지', '-ㄹ지'는 어미라 붙여 씀",
		re: rx(`[가-힣]는 지 |[할될] 지 (?:여부|모[르른를]|몰)`), fix: swap(" 지", "지"),
	},
	{
		id: "join-ppun", level: Error, why: josa,
		re: rx(`것 뿐`), fix: swap(" ", ""),
	},
	{
		// A paragraph's text leaves out equations and pictures, so a
		// particle may follow one of them: only sure pairs are errors.
		id: "join-josa", level: Error, why: josa,
		re:  rx(`로 부터|에서 (?:부터|처럼)|[때끝] 까지|[것거] 처럼|[0-9](?:년|월|일|시|인|명|개|회) (?:까지|부터)`),
		fix: swap(" ", ""), ok: wordEnd,
	},
	{
		id: "join-josa", level: Check, why: josa,
		re: rx(`[가-힣] (?:까지|부터|처럼|로부터)`), fix: swap(" ", ""), ok: wordEnd,
	},
	{
		id: "yeyo", level: Check, why: "받침 없는 말 뒤는 '예요', 있는 말 뒤는 '이에요'",
		re: rx(`[가-힣]이예요|[가-힣]에요`),
		fix: func(m string) string {
			if strings.HasSuffix(m, "이예요") {
				return strings.Replace(m, "이예요", "이에요", 1)
			}
			return strings.Replace(m, "에요", "예요", 1)
		},
		ok: func(_, m, _ string) bool {
			r := next(m)
			if strings.HasSuffix(m, "이예요") {
				return final(r) != finalNone
			}
			return final(r) == finalNone && r != '이' && r != '니'
		},
	},
	{
		id: "gareuki", level: Check, why: "없는 표기. 방향이면 '가리키다', 지식이면 '가르치다'",
		re: rx(`가르[키켜켰킨킬킴]`),
	},
	{
		id: "deonji", level: Check, why: "고르는 뜻이면 '-든지', 지난 일이면 '-던지'",
		re:  rx(`[가-힣]던지 ?[가-힣]{0,4} ?[가-힣]던지`),
		fix: func(m string) string { return strings.ReplaceAll(m, "던지", "든지") },
	},
	{
		id: "double-josa", level: Error, why: "조사가 겹침",
		re: rx(`를를|을를|에서에서|으로으로|에게에게`), fix: firstHalf, ok: afterWord,
	},
	{
		id: "double-josa", level: Check, why: "조사가 겹침",
		re: rx(`를 를|을 를|를 을|에서 에서|으로 으로|에게 에게|까지 까지|부터 부터|은 는|는 은`), fix: firstHalf, ok: afterWord,
	},
	{
		id: "punct", level: Error, why: "문장 부호가 겹침",
		re: rx(`,, ?|，，`), fix: func(m string) string { return strings.Replace(strings.Replace(m, ",,", ",", 1), "，，", "，", 1) },
		ok: func(before, _, after string) bool {
			return endsHangul(before) && next(after) != ',' && next(after) != '，'
		},
	},
	{
		id: "punct", level: Check, why: "문장 부호가 겹침",
		re: rx(`\.\.|,\.`), fix: func(m string) string { return "." },
		ok: func(before, _, after string) bool {
			r := next(after)
			return endsHangul(before) && (after == "" || unicode.IsSpace(r))
		},
	},
	{
		id: "punct-space", level: Error, why: "문장 부호는 앞말에 붙여 씀",
		re: rx(`[다요까] +[.?!]`), fix: func(m string) string { return strings.ReplaceAll(m, " ", "") },
		ok: func(_, _, after string) bool { return after == "" || unicode.IsSpace(next(after)) },
	},
	{
		id: "punct-space", level: Check, why: "문장 부호는 앞말에 붙여 씀",
		re: rx(`[가-힣] +,`), fix: func(m string) string { return strings.ReplaceAll(m, " ", "") },
	},
}

// inTitle reports whether at lies between the brackets that go around the
// name of a law. Older laws have names without spaces, which stay so.
func inTitle(s string, at int) bool {
	open := strings.LastIndexAny(s[:at], "「｢")
	return open >= 0 && !strings.ContainsAny(s[open:at], "」｣") && strings.ContainsAny(s[at:], "」｣")
}

// firstHalf keeps the first of two particles.
func firstHalf(m string) string {
	r := []rune(strings.ReplaceAll(m, " ", ""))
	return string(r[:len(r)/2])
}

// afterWord reports whether a particle ends a word.
func afterWord(before, _, after string) bool {
	return endsHangul(before) && !isHangul(next(after))
}

func spaceSu(m string) string {
	rest := strings.ReplaceAll(m, " ", "")
	r, size := utf8.DecodeRuneInString(rest)
	rest = strings.TrimPrefix(rest[size:], "수")
	return string(r) + " 수 " + rest
}

// notSuNoun keeps nouns that end in the syllables of 갈수, 줄수 and the like
// from being split: 갈수록 is an ending.
func notSuNoun(before, m, after string) bool {
	return notNounHal(before, m) && next(after) != '록'
}

// notNounHal reports whether a match that starts with 할 is not the end of a
// noun such as 역할, 분할 or 관할.
func notNounHal(before, m string) bool {
	return next(m) != '할' || !strings.ContainsRune("역분관", prev(before)) || !endsHangul(before)
}

// connectives are words whose repetition is always a slip.
var connectives = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`그리고 하지만 그러나 또는 또한 따라서 그래서 그러므로 및 있는 없는 하는 되는 위한 대한 통한 관한 따른 위해 대해 통해 의해 때문에`) {
		connectives[w] = true
	}
}

// stressed are words that are often said twice on purpose.
const stressed = " 매우 아주 정말 너무 진짜 하나 조금씩 조금 천천히 점점 빨리 다시 자꾸 계속 "

// repeated finds a word typed twice in a row. Repetition is also a way of
// stressing (매우 매우) and tables repeat words, so only connectives and
// endings are errors.
func repeated(s string, out []Finding) []Finding {
	start, end := -1, -1 // the word before
	for i := 0; i < len(s); {
		if s[i] == ' ' {
			i++
			continue
		}
		j := i + strings.IndexByte(s[i:]+" ", ' ')
		w := s[i:j]
		bare := strings.TrimRight(w, ".,;:!?)")
		if start >= 0 && i == end+1 && s[start:end] == bare && allHangul(bare) && !strings.Contains(stressed, " "+bare+" ") && (utf8.RuneCountInString(bare) > 1 || connectives[bare]) {
			f := Finding{Level: Check, Rule: "double-word", Start: start, End: i + len(bare), Wrong: s[start : i+len(bare)], Right: bare, Why: "같은 말이 겹침"}
			if connectives[bare] {
				f.Level = Error
			}
			out = append(out, f)
		}
		start, end = i, j
		i = j
	}
	return out
}

func allHangul(s string) bool {
	for _, r := range s {
		if !isHangul(r) {
			return false
		}
	}
	return s != ""
}
